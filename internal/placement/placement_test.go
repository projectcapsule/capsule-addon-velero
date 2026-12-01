// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package placement_test

import (
	"errors"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/placement"
)

func instance(name string, capacity int32, cordoned bool, lbls map[string]string) v1alpha1.VeleroInstance {
	return v1alpha1.VeleroInstance{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: lbls},
		Spec:       v1alpha1.VeleroInstanceSpec{Namespace: "velero-" + name, Capacity: capacity, Cordoned: cordoned},
	}
}

func TestPick(t *testing.T) {
	t.Parallel()

	gold := map[string]string{"tier": "gold"}
	instances := []v1alpha1.VeleroInstance{
		instance("a", 25, false, gold),
		instance("b", 25, false, gold),
		instance("c", 50, false, gold),
		instance("d", 25, true, gold),
		instance("e", 25, false, map[string]string{"tier": "silver"}),
	}

	cases := map[string]struct {
		selector labels.Selector
		load     map[string]int32
		want     string
		err      error
	}{
		"empty instances, tie broken by name": {selector: labels.SelectorFromSet(gold), want: "a"},
		"least loaded ratio wins":             {selector: labels.SelectorFromSet(gold), load: map[string]int32{"a": 10, "b": 5, "c": 20}, want: "b"},
		"larger capacity lowers the ratio":    {selector: labels.SelectorFromSet(gold), load: map[string]int32{"a": 10, "b": 10, "c": 18}, want: "c"},
		"full instances are skipped":          {selector: labels.SelectorFromSet(gold), load: map[string]int32{"a": 25, "b": 25, "c": 49}, want: "c"},
		"cordoned and unselected are skipped": {selector: labels.SelectorFromSet(gold), load: map[string]int32{"a": 25, "b": 25, "c": 50}, err: placement.ErrNoCapacity},
		"nil selector selects everything":     {selector: nil, load: map[string]int32{"a": 25, "b": 25, "c": 50}, want: "e"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := placement.Pick(instances, tc.selector, tc.load)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("expected %v, got %v", tc.err, err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got.Name != tc.want {
				t.Fatalf("got %s, want %s", got.Name, tc.want)
			}
		})
	}
}
