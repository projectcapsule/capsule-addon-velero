// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package authz asks the Kubernetes authorizer whether a requester holds a right,
// including the fine-grained custom verbs of the addon.
package authz

import (
	"context"
	"fmt"
	"sync"

	authorizationv1 "k8s.io/api/authorization/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// Custom verbs of the addon, granted through the unit roles.
const (
	// VerbWiden allows a backup to include more Secrets than the owners' mode.
	VerbWiden = "widen"
	// VerbOverwrite allows a restore to overwrite existing objects.
	VerbOverwrite = "overwrite"
	// VerbAccept allows accepting a backup transferred by another Tenant.
	VerbAccept = "accept"
	// SubresourceSecrets is the virtual subresource guarding the Secrets mode.
	SubresourceSecrets = "secrets"
)

// Group is the API group of the addon resources.
var Group = v1alpha1.GroupVersion.Group

// Authorizer tells whether a requester holds a right.
type Authorizer interface {
	Allowed(ctx context.Context, r v1alpha1.Requester, attrs authorizationv1.ResourceAttributes) (bool, error)
}

// SubjectAccessReviewer asks the API server through SubjectAccessReviews.
type SubjectAccessReviewer struct {
	Client client.Client
}

// Allowed implements Authorizer.
func (s *SubjectAccessReviewer) Allowed(ctx context.Context, r v1alpha1.Requester, attrs authorizationv1.ResourceAttributes) (bool, error) {
	sar := &authorizationv1.SubjectAccessReview{
		Spec: authorizationv1.SubjectAccessReviewSpec{
			ResourceAttributes: &attrs,
			User:               r.Username,
			Groups:             r.Groups,
			UID:                r.UID,
		},
	}

	if err := s.Client.Create(ctx, sar); err != nil {
		return false, fmt.Errorf("subject access review failed: %w", err)
	}

	return sar.Status.Allowed && !sar.Status.Denied, nil
}

// maxParallel bounds the reviews sent at once for a single request.
const maxParallel = 8

// Denied returns the attributes, among the given ones, the requester does not hold.
// Reviews run concurrently, so that admission stays fast for Tenants with many namespaces.
func Denied(ctx context.Context, a Authorizer, r v1alpha1.Requester, attrs []authorizationv1.ResourceAttributes) ([]authorizationv1.ResourceAttributes, error) {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		denied   []authorizationv1.ResourceAttributes
		firstErr error
	)

	sem := make(chan struct{}, maxParallel)
	results := make([]bool, len(attrs))

	for i := range attrs {
		wg.Add(1)

		sem <- struct{}{}

		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			ok, err := a.Allowed(ctx, r, attrs[i])

			mu.Lock()
			defer mu.Unlock()

			if err != nil && firstErr == nil {
				firstErr = err
			}

			results[i] = ok
		}()
	}

	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}

	for i, ok := range results {
		if !ok {
			denied = append(denied, attrs[i])
		}
	}

	return denied, nil
}

// OnNamespaces builds the same attributes for every namespace.
func OnNamespaces(verb, group, resource, subresource string, namespaces []string) []authorizationv1.ResourceAttributes {
	out := make([]authorizationv1.ResourceAttributes, 0, len(namespaces))

	for _, ns := range namespaces {
		out = append(out, authorizationv1.ResourceAttributes{
			Namespace:   ns,
			Verb:        verb,
			Group:       group,
			Resource:    resource,
			Subresource: subresource,
		})
	}

	return out
}

// IsPlatformAdmin reports whether the requester administers the backup service frame.
func IsPlatformAdmin(ctx context.Context, a Authorizer, r v1alpha1.Requester) (bool, error) {
	return a.Allowed(ctx, r, authorizationv1.ResourceAttributes{
		Verb:     "create",
		Group:    Group,
		Resource: "tenantbackupclasses",
	})
}
