// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	"github.com/vmware-tanzu/velero/pkg/plugin/velero"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/projectcapsule/capsule-addon-velero/internal/classify"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
)

// RestoreAction is the RestoreItemAction enforcing the Tenant scope of a restore, item by item,
// and applying the StorageClass and registry mappings of the restore.
type RestoreAction struct {
	log      logrus.FieldLogger
	lookup   NamespaceLookup
	admitter Admitter
}

// NewRestoreAction builds a RestoreAction.
func NewRestoreAction(log logrus.FieldLogger, lookup NamespaceLookup, admitter Admitter) *RestoreAction {
	return &RestoreAction{log: log, lookup: lookup, admitter: admitter}
}

// Name implements RestoreItemAction v2.
func (a *RestoreAction) Name() string {
	return RestoreActionName
}

// AppliesTo implements RestoreItemAction v2: every resource is checked.
func (a *RestoreAction) AppliesTo() (velero.ResourceSelector, error) {
	return velero.ResourceSelector{}, nil
}

// Execute implements RestoreItemAction v2.
// Velero runs restore actions before remapping the namespace: the item still carries the backed up one.
func (a *RestoreAction) Execute(input *velero.RestoreItemActionExecuteInput) (*velero.RestoreItemActionExecuteOutput, error) {
	restore := input.Restore

	tenant, ok := restore.GetLabels()[meta.TenantLabel]
	if !ok {
		// Not started by the addon: a platform administrator operation.
		return velero.NewRestoreItemActionExecuteOutput(input.Item), nil
	}

	u := (&unstructured.Unstructured{Object: input.Item.UnstructuredContent()}).DeepCopy()

	// Velero strips owner references from the item before the actions run:
	// classify the pristine backed up version.
	pristine := u
	if input.ItemFromBackup != nil {
		pristine = &unstructured.Unstructured{Object: input.ItemFromBackup.UnstructuredContent()}
	}

	log := a.log.WithFields(logrus.Fields{
		"tenant":    tenant,
		"restore":   restore.GetName(),
		"kind":      u.GetKind(),
		"namespace": u.GetNamespace(),
		"name":      u.GetName(),
	})
	scope := meta.ParseScope(restore.GetAnnotations()[meta.ScopeAnnotation])

	if u.GetNamespace() == "" {
		return a.clusterScoped(u, restore, scope, tenant, log)
	}

	target := targetNamespace(restore, u.GetNamespace())
	if err := inScope(a.lookup, scope, target, tenant); err != nil {
		return nil, fmt.Errorf("refusing to restore %s %s/%s into %s: %w", u.GetKind(), u.GetNamespace(), u.GetName(), target, err)
	}

	if reason := classify.Regenerated(pristine); reason != classify.None {
		log.WithField("reason", string(reason)).Info("Skipping item regenerated automatically")

		return velero.NewRestoreItemActionExecuteOutput(u).WithoutRestore(), nil
	}

	if classify.IsSecret(u) && restore.GetAnnotations()[meta.ExcludeSecretsAnnotation] == "true" {
		log.Info("Skipping Secret excluded from the restore")

		return velero.NewRestoreItemActionExecuteOutput(u).WithoutRestore(), nil
	}

	if err := checkRestoreHooks(restore, u); err != nil {
		return nil, fmt.Errorf("refusing to restore Pod %s/%s: %w", u.GetNamespace(), u.GetName(), err)
	}

	if err := applyMappings(u, restore); err != nil {
		return nil, err
	}

	// Principle 4: a restore grants no extra right. The item is created by Velero only if the
	// requester could create it, in its target namespace, under the rules of a manual creation.
	requester, err := meta.GetRequester(restore)
	if err != nil {
		return nil, fmt.Errorf("refusing to restore %s %s/%s: %w", u.GetKind(), u.GetNamespace(), u.GetName(), err)
	}

	candidate := u.DeepCopy()
	candidate.SetNamespace(target)

	if err = admit(a.admitter, requester, candidate); err != nil {
		return nil, err
	}

	return velero.NewRestoreItemActionExecuteOutput(u), nil
}

// Progress implements RestoreItemAction v2: the action starts no asynchronous operation.
func (a *RestoreAction) Progress(string, *velerov1.Restore) (velero.OperationProgress, error) {
	return velero.OperationProgress{Completed: true}, nil
}

// Cancel implements RestoreItemAction v2.
func (a *RestoreAction) Cancel(string, *velerov1.Restore) error {
	return nil
}

// AreAdditionalItemsReady implements RestoreItemAction v2.
func (a *RestoreAction) AreAdditionalItemsReady([]velero.ResourceIdentifier, *velerov1.Restore) (bool, error) {
	return true, nil
}

func (a *RestoreAction) clusterScoped(
	u *unstructured.Unstructured,
	restore *velerov1.Restore,
	scope map[string]struct{},
	tenant string,
	log logrus.FieldLogger,
) (*velero.RestoreItemActionExecuteOutput, error) {
	gvk := u.GroupVersionKind()
	if gvk.Group != "" || gvk.Kind != kindPersistentVolume {
		log.Info("Skipping cluster-scoped item")

		return velero.NewRestoreItemActionExecuteOutput(u).WithoutRestore(), nil
	}

	claimNamespace, _, _ := unstructured.NestedString(u.Object, fieldSpec, "claimRef", "namespace")
	if claimNamespace == "" {
		log.Info("Skipping PersistentVolume without claim")

		return velero.NewRestoreItemActionExecuteOutput(u).WithoutRestore(), nil
	}

	target := targetNamespace(restore, claimNamespace)
	if err := inScope(a.lookup, scope, target, tenant); err != nil {
		return nil, fmt.Errorf("refusing to restore PersistentVolume %s claimed from %s: %w", u.GetName(), target, err)
	}

	if err := applyMappings(u, restore); err != nil {
		return nil, err
	}

	return velero.NewRestoreItemActionExecuteOutput(u), nil
}

// checkRestoreHooks enforces, on a restored Pod, the hook frame of the Tenant receiving the restore:
// Velero runs restore hooks with its own rights, and init restore hooks inject containers. It is the
// second barrier of the hooks admission webhook, which also sees the Pod when it is replayed as the
// requester. The controller derives the frame from the policy of the Tenant; without it, no hook is
// allowed.
func checkRestoreHooks(restore *velerov1.Restore, u *unstructured.Unstructured) error {
	if gvk := u.GroupVersionKind(); gvk.Group != "" || gvk.Kind != "Pod" {
		return nil
	}

	var frame policy.HookFrame

	if raw, ok := restore.GetAnnotations()[meta.HooksAnnotation]; ok {
		if err := json.Unmarshal([]byte(raw), &frame); err != nil {
			return fmt.Errorf("invalid %s annotation on restore %s: %w", meta.HooksAnnotation, restore.GetName(), err)
		}
	}

	if violations := frame.Violations(u.GetAnnotations(), policy.RestoreHookDomain); len(violations) > 0 {
		return errors.New(strings.Join(violations, "; "))
	}

	return nil
}

func targetNamespace(restore *velerov1.Restore, namespace string) string {
	if target, ok := restore.Spec.NamespaceMapping[namespace]; ok && target != "" {
		return target
	}

	return namespace
}

func applyMappings(u *unstructured.Unstructured, restore *velerov1.Restore) error {
	storageClasses, err := mappingAnnotation(restore, meta.StorageClassMappingAnnotation)
	if err != nil {
		return err
	}

	registries, err := mappingAnnotation(restore, meta.RegistryMappingAnnotation)
	if err != nil {
		return err
	}

	if err := MapStorageClass(u, storageClasses); err != nil {
		return err
	}

	return MapRegistries(u, registries)
}

func mappingAnnotation(restore *velerov1.Restore, key string) (map[string]string, error) {
	raw, ok := restore.GetAnnotations()[key]
	if !ok || raw == "" {
		return map[string]string{}, nil
	}

	var m map[string]string
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("invalid %s annotation on restore %s: %w", key, restore.GetName(), err)
	}

	return m, nil
}
