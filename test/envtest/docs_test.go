// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package envtest_test

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

var yamlBlock = regexp.MustCompile("(?s)\n[ ]*```yaml\n(.*?)\n[ ]*```\n")

// TestDocumentation creates, as a dry run, every object of this API shown in a YAML block of the documentation:
// the guides must match the CRDs, field by field. The complete manifests of the guides are the examples,
// which TestExamples creates.
func TestDocumentation(t *testing.T) {
	ctx := context.Background()

	var blocks []string

	err := filepath.WalkDir("../../docs/content", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
			return err
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		for i, m := range yamlBlock.FindAllSubmatch(raw, -1) {
			blocks = append(blocks, fmt.Sprintf("%s#%d\n%s", path, i+1, m[1]))
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	checked := 0

	for _, block := range blocks {
		name, body, _ := strings.Cut(block, "\n")

		for doc := range bytes.SplitSeq([]byte(body), []byte("\n---\n")) {
			obj := &unstructured.Unstructured{}
			if err := yaml.Unmarshal(doc, &obj.Object); err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			if !strings.HasPrefix(obj.GetAPIVersion(), "backup.capsule.clastix.io/") {
				continue
			}

			if ns := obj.GetNamespace(); ns != "" {
				if err := k8s.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}); err != nil && !apierrors.IsAlreadyExists(err) {
					t.Fatal(err)
				}
			}

			// Strict field validation: an unknown or misspelled field fails.
			if err := k8s.Create(ctx, obj, strictFieldValidation, client.DryRunAll); err != nil {
				t.Errorf("%s (%s %s): %v", name, obj.GetKind(), obj.GetName(), err)
			}

			checked++
		}
	}

	if checked == 0 {
		t.Fatal("no object of the API found in the documentation")
	}
}
