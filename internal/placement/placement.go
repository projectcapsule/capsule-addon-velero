// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package placement spreads Tenants across the shared Velero instances.
package placement

import (
	"errors"
	"slices"

	"k8s.io/apimachinery/pkg/labels"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// ErrNoCapacity is returned when no instance can host a new Tenant.
var ErrNoCapacity = errors.New("no VeleroInstance with free capacity matches the class")

// Pick returns the instance a new Tenant is placed on: among the instances selected by the class,
// not cordoned and with free capacity, the least loaded relative to its capacity.
// Ties are broken by name, so that placement is deterministic.
func Pick(instances []v1alpha1.VeleroInstance, selector labels.Selector, load map[string]int32) (*v1alpha1.VeleroInstance, error) {
	candidates := make([]*v1alpha1.VeleroInstance, 0, len(instances))

	for i := range instances {
		vi := &instances[i]

		if vi.Spec.Cordoned || !vi.DeletionTimestamp.IsZero() {
			continue
		}

		if selector != nil && !selector.Matches(labels.Set(vi.Labels)) {
			continue
		}

		if load[vi.Name] >= capacity(vi) {
			continue
		}

		candidates = append(candidates, vi)
	}

	if len(candidates) == 0 {
		return nil, ErrNoCapacity
	}

	slices.SortFunc(candidates, func(a, b *v1alpha1.VeleroInstance) int {
		// Compare load ratios without floating point: la/ca vs lb/cb.
		la, lb := int64(load[a.Name])*int64(capacity(b)), int64(load[b.Name])*int64(capacity(a))
		switch {
		case la < lb:
			return -1
		case la > lb:
			return 1
		}

		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}

		return 0
	})

	return candidates[0], nil
}

func capacity(vi *v1alpha1.VeleroInstance) int32 {
	if vi.Spec.Capacity <= 0 {
		return 25
	}

	return vi.Spec.Capacity
}
