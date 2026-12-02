// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package envtest_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

// TestExamples creates every sample manifest: they must match the CRDs, field by field.
func TestExamples(t *testing.T) {
	ctx := context.Background()

	for _, ns := range []string{"acme-prod", "beta-prod"} {
		if err := k8s.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}); err != nil && !apierrors.IsAlreadyExists(err) {
			t.Fatal(err)
		}
	}

	files, err := filepath.Glob("../../examples/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples: %v", err)
	}

	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		for i, doc := range bytes.Split(raw, []byte("\n---\n")) {
			obj := &unstructured.Unstructured{}
			if err := yaml.Unmarshal(doc, &obj.Object); err != nil {
				t.Fatalf("%s #%d: %v", f, i, err)
			}

			if len(obj.Object) == 0 {
				continue
			}

			// Strict field validation: an unknown or misspelled field fails.
			if err := k8s.Create(ctx, obj, strictFieldValidation); err != nil {
				t.Errorf("%s #%d (%s %s): %v", f, i, obj.GetKind(), obj.GetName(), err)
			}
		}
	}
}

// strictFieldValidation makes the API server refuse unknown fields. It must be this option rather than
// CreateOptions.Raw, whose FieldValidation controller-runtime overwrites.
const strictFieldValidation = client.FieldValidation(metav1.FieldValidationStrict)
