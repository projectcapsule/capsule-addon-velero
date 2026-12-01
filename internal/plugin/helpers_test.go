// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/sirupsen/logrus"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

type fakeLookup map[string]metav1.Object

func (f fakeLookup) Get(_ context.Context, name string) (metav1.Object, error) {
	if ns, ok := f[name]; ok {
		return ns, nil
	}

	return nil, fmt.Errorf("namespace %s not found", name)
}

// namespace returns a namespace labelled for one Tenant and owned by another (usually the same).
func namespace(name, labelTenant, ownerTenant string) *metav1.ObjectMeta {
	ns := &metav1.ObjectMeta{Name: name, Labels: map[string]string{}}
	if labelTenant != "" {
		ns.Labels[tenancy.NamespaceTenantLabel] = labelTenant
	}

	if ownerTenant != "" {
		ns.OwnerReferences = []metav1.OwnerReference{{
			APIVersion: "capsule.clastix.io/v1beta2",
			Kind:       "Tenant",
			Name:       ownerTenant,
			UID:        types.UID("uid-" + ownerTenant),
		}}
	}

	return ns
}

// cluster holds the namespaces of two Tenants, acme and beta, plus namespaces failing the independent check.
func cluster() fakeLookup {
	return fakeLookup{
		"acme-prod":     namespace("acme-prod", "acme", "acme"),
		"acme-dev":      namespace("acme-dev", "acme", "acme"),
		"beta-prod":     namespace("beta-prod", "beta", "beta"),
		"acme-relabel":  namespace("acme-relabel", "beta", "acme"),
		"acme-stale":    namespace("acme-stale", "acme", "beta"),
		"acme-orphaned": namespace("acme-orphaned", "acme", ""),
	}
}

func discard() logrus.FieldLogger {
	l := logrus.New()
	l.SetOutput(io.Discard)

	return l
}

func object(apiVersion, kind, namespace, name string, fields map[string]any) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata":   map[string]any{"name": name},
	}}

	if namespace != "" {
		u.SetNamespace(namespace)
	}

	maps.Copy(u.Object, fields)

	return u
}

func secret(namespace string) *unstructured.Unstructured {
	return object("v1", "Secret", namespace, "db", map[string]any{"type": "Opaque"})
}

func acmeBackup(scope []string, modes map[string]v1alpha1.SecretsMode, unrebuildable v1alpha1.UnrebuildableSecretsPolicy) *velerov1.Backup {
	raw, err := json.Marshal(modes)
	if err != nil {
		panic(err)
	}

	return &velerov1.Backup{ObjectMeta: metav1.ObjectMeta{
		Name:      "b",
		Namespace: "velero-a",
		Labels:    map[string]string{meta.TenantLabel: "acme"},
		Annotations: map[string]string{
			meta.ScopeAnnotation:         meta.Scope(scope),
			meta.SecretsModesAnnotation:  string(raw),
			meta.UnrebuildableAnnotation: string(unrebuildable),
		},
	}}
}

func tenantRestore(tenant string, mapping map[string]string, annotations map[string]string) *velerov1.Restore {
	targets := make([]string, 0, len(mapping))
	for _, dst := range mapping {
		targets = append(targets, dst)
	}

	all := map[string]string{
		meta.ScopeAnnotation:     meta.Scope(targets),
		meta.RequesterAnnotation: `{"username":"alice","groups":["projectcapsule.dev"]}`,
	}
	maps.Copy(all, annotations)

	nsMapping := map[string]string{}

	for src, dst := range mapping {
		if src != dst {
			nsMapping[src] = dst
		}
	}

	return &velerov1.Restore{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "r",
			Namespace:   "velero-a",
			Labels:      map[string]string{meta.TenantLabel: tenant},
			Annotations: all,
		},
		Spec: velerov1.RestoreSpec{NamespaceMapping: nsMapping},
	}
}

func skipped(u map[string]any) bool {
	_, ok := (&unstructured.Unstructured{Object: u}).GetAnnotations()[velerov1.SkipFromBackupAnnotation]

	return ok
}

// fakeAdmitter replays admission: it refuses the kinds listed in deny, and reports
// AlreadyExists for the names listed in exist.
type fakeAdmitter struct {
	deny  map[string]bool
	exist map[string]bool
}

func (f fakeAdmitter) Admit(_ context.Context, r v1alpha1.Requester, obj *unstructured.Unstructured) error {
	if r.Username != "alice" {
		return fmt.Errorf("unexpected requester %q", r.Username)
	}

	if f.deny[obj.GetKind()] {
		return apierrors.NewForbidden(schema.GroupResource{Resource: strings.ToLower(obj.GetKind()) + "s"}, obj.GetName(), errors.New("denied by admission"))
	}

	if f.exist[obj.GetName()] {
		return apierrors.NewAlreadyExists(schema.GroupResource{Resource: strings.ToLower(obj.GetKind()) + "s"}, obj.GetName())
	}

	return nil
}
