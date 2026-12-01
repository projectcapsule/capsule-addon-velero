// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	dockerHub                  = "docker.io"
	legacyStorageClassAnnotion = "volume.beta.kubernetes.io/storage-class"
)

// MapStorageClass rewrites the StorageClass of PersistentVolumeClaims, PersistentVolumes
// and StatefulSet volume claim templates.
func MapStorageClass(u *unstructured.Unstructured, mapping map[string]string) error {
	if len(mapping) == 0 {
		return nil
	}

	gvk := u.GroupVersionKind()

	switch {
	case gvk.Group == "" && (gvk.Kind == "PersistentVolumeClaim" || gvk.Kind == kindPersistentVolume):
		if err := mapStorageClassField(u.Object, mapping); err != nil {
			return err
		}

		if annotations := u.GetAnnotations(); annotations != nil {
			if to, ok := mapping[annotations[legacyStorageClassAnnotion]]; ok {
				annotations[legacyStorageClassAnnotion] = to
				u.SetAnnotations(annotations)
			}
		}
	case gvk.Group == "apps" && gvk.Kind == "StatefulSet":
		templates, found, err := unstructured.NestedSlice(u.Object, fieldSpec, "volumeClaimTemplates")
		if err != nil || !found {
			return err
		}

		for _, t := range templates {
			if tm, ok := t.(map[string]any); ok {
				if err := mapStorageClassField(tm, mapping); err != nil {
					return err
				}
			}
		}

		return unstructured.SetNestedSlice(u.Object, templates, fieldSpec, "volumeClaimTemplates")
	}

	return nil
}

func mapStorageClassField(obj map[string]any, mapping map[string]string) error {
	from, found, err := unstructured.NestedString(obj, fieldSpec, "storageClassName")
	if err != nil || !found {
		return err
	}

	if to, ok := mapping[from]; ok {
		return unstructured.SetNestedField(obj, to, fieldSpec, "storageClassName")
	}

	return nil
}

// podSpecPath returns where the pod spec of a workload lives.
func podSpecPath(group, kind string) []string {
	switch {
	case group == "" && kind == "Pod":
		return []string{fieldSpec}
	case group == "" && kind == "ReplicationController",
		group == "apps" && (kind == "Deployment" || kind == "StatefulSet" || kind == "DaemonSet" || kind == "ReplicaSet"),
		group == "batch" && kind == "Job":
		return []string{fieldSpec, "template", fieldSpec}
	case group == "batch" && kind == "CronJob":
		return []string{fieldSpec, "jobTemplate", fieldSpec, "template", fieldSpec}
	default:
		return nil
	}
}

// MapRegistries rewrites the image registry of the containers of Pods and workloads.
func MapRegistries(u *unstructured.Unstructured, mapping map[string]string) error {
	if len(mapping) == 0 {
		return nil
	}

	gvk := u.GroupVersionKind()

	path := podSpecPath(gvk.Group, gvk.Kind)
	if path == nil {
		return nil
	}

	spec, found, err := unstructured.NestedMap(u.Object, path...)
	if err != nil {
		return fmt.Errorf("invalid pod spec in %s %s/%s: %w", gvk.Kind, u.GetNamespace(), u.GetName(), err)
	}

	if !found {
		return nil
	}

	for _, key := range []string{"containers", "initContainers", "ephemeralContainers"} {
		containers, ok := spec[key].([]any)
		if !ok {
			continue
		}

		for _, c := range containers {
			container, ok := c.(map[string]any)
			if !ok {
				continue
			}

			if image, ok := container["image"].(string); ok {
				container["image"] = MapImage(image, mapping)
			}
		}
	}

	return unstructured.SetNestedMap(u.Object, spec, path...)
}

// MapImage rewrites the registry of an image reference. The most specific matching registry wins;
// images without an explicit registry are rewritten only by a docker.io mapping.
func MapImage(image string, mapping map[string]string) string {
	registries := make([]string, 0, len(mapping))
	for from := range mapping {
		registries = append(registries, from)
	}

	slices.SortFunc(registries, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})

	for _, from := range registries {
		if rest, ok := strings.CutPrefix(image, strings.TrimSuffix(from, "/")+"/"); ok {
			return strings.TrimSuffix(mapping[from], "/") + "/" + rest
		}
	}

	to, ok := mapping[dockerHub]
	if !ok || hasRegistry(image) {
		return image
	}

	repository := image
	if !strings.Contains(repository, "/") {
		repository = "library/" + repository
	}

	return strings.TrimSuffix(to, "/") + "/" + repository
}

// hasRegistry reports whether the first path component of an image reference is a registry host.
func hasRegistry(image string) bool {
	first, _, found := strings.Cut(image, "/")
	if !found {
		return false
	}

	return strings.ContainsAny(first, ".:") || first == "localhost"
}
