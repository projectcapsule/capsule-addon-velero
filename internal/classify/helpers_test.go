// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package classify_test

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type metav1OwnerRef struct {
	APIVersion, Kind, Name string
	UID                    types.UID
}

type ownerRefs []metav1OwnerRef

func (o ownerRefs) refs() []metav1.OwnerReference {
	out := make([]metav1.OwnerReference, 0, len(o))
	for _, r := range o {
		out = append(out, metav1.OwnerReference{APIVersion: r.APIVersion, Kind: r.Kind, Name: r.Name, UID: r.UID})
	}

	return out
}
