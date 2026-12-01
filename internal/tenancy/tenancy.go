// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package tenancy resolves the Capsule Tenant of namespaces from authoritative data:
// the Tenant owner reference Capsule sets on namespaces, cross-checked against the Tenant UID.
package tenancy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	capsulemeta "github.com/projectcapsule/capsule/pkg/api/meta"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ErrNotInTenant is returned for namespaces which do not belong to any Tenant.
var ErrNotInTenant = errors.New("namespace does not belong to a Tenant")

// TenantRef returns the Tenant a namespace object points to, through its owner references.
func TenantRef(ns metav1.Object) (string, types.UID, bool) {
	for _, ref := range ns.GetOwnerReferences() {
		if ref.Kind != "Tenant" {
			continue
		}

		group, _, _ := strings.Cut(ref.APIVersion, "/")
		if group != capsulev1beta2.GroupVersion.Group {
			continue
		}

		return ref.Name, ref.UID, true
	}

	return "", "", false
}

// NamespaceMetadata returns an empty metadata-only Namespace, served by a metadata informer.
func NamespaceMetadata() *metav1.PartialObjectMetadata {
	ns := &metav1.PartialObjectMetadata{}
	ns.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Namespace"))

	return ns
}

// TenantOf returns the Tenant owning a namespace.
func TenantOf(ctx context.Context, c client.Reader, namespace string) (*capsulev1beta2.Tenant, error) {
	ns := NamespaceMetadata()
	if err := c.Get(ctx, client.ObjectKey{Name: namespace}, ns); err != nil {
		return nil, err
	}

	return TenantOfNamespace(ctx, c, ns)
}

// TenantOfNamespace returns the Tenant owning a namespace object.
// A stale owner reference, e.g. to a deleted and re-created Tenant, is not trusted.
func TenantOfNamespace(ctx context.Context, c client.Reader, ns metav1.Object) (*capsulev1beta2.Tenant, error) {
	name, uid, ok := TenantRef(ns)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotInTenant, ns.GetName())
	}

	tnt := &capsulev1beta2.Tenant{}
	if err := c.Get(ctx, client.ObjectKey{Name: name}, tnt); err != nil {
		return nil, err
	}

	if tnt.GetUID() != uid {
		return nil, fmt.Errorf("%w: %s points to a previous incarnation of Tenant %s", ErrNotInTenant, ns.GetName(), name)
	}

	return tnt, nil
}

// Namespaces returns the namespaces of a Tenant, sorted.
func Namespaces(tnt *capsulev1beta2.Tenant) []string {
	out := slices.Clone(tnt.Status.Namespaces)

	for _, s := range tnt.Status.Spaces {
		if s != nil {
			out = append(out, s.Name)
		}
	}

	slices.Sort(out)

	return slices.Compact(out)
}

// Contains reports whether the namespace belongs to the Tenant.
func Contains(tnt *capsulev1beta2.Tenant, namespace string) bool {
	if slices.Contains(tnt.Status.Namespaces, namespace) {
		return true
	}

	for _, s := range tnt.Status.Spaces {
		if s != nil && s.Name == namespace {
			return true
		}
	}

	return false
}

// IsOwner reports whether a user is an owner of the Tenant.
func IsOwner(tnt *capsulev1beta2.Tenant, username string, groups []string) bool {
	return tnt.Status.Owners.IsOwner(username, groups)
}

// NamespaceTenantLabel is the label Capsule sets on the namespaces of a Tenant.
const NamespaceTenantLabel = capsulemeta.TenantLabel
