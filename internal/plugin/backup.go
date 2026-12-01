// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"encoding/json"
	"fmt"

	"github.com/sirupsen/logrus"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	"github.com/vmware-tanzu/velero/pkg/plugin/velero"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/classify"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
)

// BackupAction is the BackupItemAction enforcing the Tenant scope of a backup, item by item.
type BackupAction struct {
	log    logrus.FieldLogger
	lookup NamespaceLookup
}

// NewBackupAction builds a BackupAction.
func NewBackupAction(log logrus.FieldLogger, lookup NamespaceLookup) *BackupAction {
	return &BackupAction{log: log, lookup: lookup}
}

// Name implements BackupItemAction v2.
func (a *BackupAction) Name() string {
	return BackupActionName
}

// AppliesTo implements BackupItemAction v2: every resource is checked.
func (a *BackupAction) AppliesTo() (velero.ResourceSelector, error) {
	return velero.ResourceSelector{}, nil
}

// Execute implements BackupItemAction v2.
func (a *BackupAction) Execute(
	item runtime.Unstructured,
	backup *velerov1.Backup,
) (runtime.Unstructured, []velero.ResourceIdentifier, string, []velero.ResourceIdentifier, error) {
	tenant, ok := backup.GetLabels()[meta.TenantLabel]
	if !ok {
		// Not started by the addon: a platform administrator operation.
		return item, nil, "", nil, nil
	}

	u := &unstructured.Unstructured{Object: item.UnstructuredContent()}
	log := a.log.WithFields(logrus.Fields{
		"tenant":    tenant,
		"backup":    backup.GetName(),
		"kind":      u.GetKind(),
		"namespace": u.GetNamespace(),
		"name":      u.GetName(),
	})
	scope := meta.ParseScope(backup.GetAnnotations()[meta.ScopeAnnotation])

	if u.GetNamespace() == "" {
		keep, err := a.clusterScoped(u, scope, tenant)
		if err != nil {
			return nil, nil, "", nil, err
		}

		if !keep {
			log.Info("Skipping cluster-scoped item outside of the Tenant scope")

			return skip(u), nil, "", nil, nil
		}

		return item, nil, "", nil, nil
	}

	if err := inScope(a.lookup, scope, u.GetNamespace(), tenant); err != nil {
		return nil, nil, "", nil, fmt.Errorf("refusing to back up %s %s/%s: %w", u.GetKind(), u.GetNamespace(), u.GetName(), err)
	}

	if reason := classify.Regenerated(u); reason != classify.None {
		log.WithField("reason", string(reason)).Info("Skipping item regenerated automatically")

		return skip(u), nil, "", nil, nil
	}

	if !classify.IsSecret(u) {
		return item, nil, "", nil, nil
	}

	mode := secretsMode(backup, u.GetNamespace())

	switch mode {
	case v1alpha1.SecretsModeInclude:
		return item, nil, "", nil, nil
	case v1alpha1.SecretsModeESOOnly:
		if v1alpha1.UnrebuildableSecretsPolicy(backup.GetAnnotations()[meta.UnrebuildableAnnotation]) == v1alpha1.UnrebuildableSecretsDeny {
			return nil, nil, "", nil, fmt.Errorf("secret %s/%s is not managed by ESO: ESO cannot rebuild it (esoOnly mode, unrebuildable secrets denied)", u.GetNamespace(), u.GetName())
		}

		log.Warn("Secret is not managed by ESO: ESO cannot rebuild it, it is not backed up (esoOnly mode)")

		return skip(u), nil, "", nil, nil
	default:
		log.WithField("mode", string(mode)).Debug("Skipping Secret excluded by the Secrets mode")

		return skip(u), nil, "", nil, nil
	}
}

// Progress implements BackupItemAction v2: the action starts no asynchronous operation.
func (a *BackupAction) Progress(string, *velerov1.Backup) (velero.OperationProgress, error) {
	return velero.OperationProgress{Completed: true}, nil
}

// Cancel implements BackupItemAction v2.
func (a *BackupAction) Cancel(string, *velerov1.Backup) error {
	return nil
}

// clusterScoped decides whether a cluster-scoped item, reaching the action as an additional item, is kept.
func (a *BackupAction) clusterScoped(u *unstructured.Unstructured, scope map[string]struct{}, tenant string) (bool, error) {
	gvk := u.GroupVersionKind()

	var namespace string

	switch {
	case gvk.Group == "" && gvk.Kind == "Namespace":
		namespace = u.GetName()
	case gvk.Group == "" && gvk.Kind == kindPersistentVolume:
		namespace, _, _ = unstructured.NestedString(u.Object, fieldSpec, "claimRef", "namespace")
	case gvk.Group == snapshotGroup && gvk.Kind == "VolumeSnapshotContent":
		namespace, _, _ = unstructured.NestedString(u.Object, fieldSpec, "volumeSnapshotRef", "namespace")
	case gvk.Group == snapshotGroup && gvk.Kind == "VolumeSnapshotClass":
		return true, nil
	default:
		return false, nil
	}

	if _, ok := scope[namespace]; !ok || namespace == "" {
		return false, nil
	}

	if err := verifyNamespace(a.lookup, namespace, tenant); err != nil {
		return false, fmt.Errorf("refusing to back up %s %s: %w", gvk.Kind, u.GetName(), err)
	}

	return true, nil
}

const (
	snapshotGroup        = "snapshot.storage.k8s.io"
	kindPersistentVolume = "PersistentVolume"
	fieldSpec            = "spec"
)

// inScope checks a namespace against the scope set by the controller, then independently.
func inScope(lookup NamespaceLookup, scope map[string]struct{}, namespace, tenant string) error {
	if _, ok := scope[namespace]; !ok {
		return fmt.Errorf("namespace %s is outside of the scope of Tenant %s", namespace, tenant)
	}

	return verifyNamespace(lookup, namespace, tenant)
}

// secretsMode returns the mode of a namespace; a missing or invalid annotation excludes Secrets.
func secretsMode(backup *velerov1.Backup, namespace string) v1alpha1.SecretsMode {
	var modes map[string]v1alpha1.SecretsMode

	if err := json.Unmarshal([]byte(backup.GetAnnotations()[meta.SecretsModesAnnotation]), &modes); err != nil {
		return v1alpha1.SecretsModeExclude
	}

	switch m := modes[namespace]; m {
	case v1alpha1.SecretsModeInclude, v1alpha1.SecretsModeESOOnly:
		return m
	default:
		return v1alpha1.SecretsModeExclude
	}
}

// skip marks the item so that Velero leaves it out of the backup.
func skip(u *unstructured.Unstructured) *unstructured.Unstructured {
	out := u.DeepCopy()

	annotations := out.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}

	annotations[velerov1.SkipFromBackupAnnotation] = "true"
	out.SetAnnotations(annotations)

	return out
}
