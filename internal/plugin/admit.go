// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// admitTimeout bounds a single admission replay.
const admitTimeout = 15 * time.Second

// Admitter replays the creation of a restored item with the rights of the requester, as a
// server-side dry run: RBAC and every admission rule of the cluster, Capsule's included, apply
// as for a manual creation. What the requester cannot create, the restore does not create.
type Admitter interface {
	Admit(ctx context.Context, requester v1alpha1.Requester, obj *unstructured.Unstructured) error
}

// maxAdmitClients bounds the impersonating clients kept for reuse.
const maxAdmitClients = 64

// InClusterAdmitter is the Admitter of the plugin, built lazily with the Velero ServiceAccount,
// which holds the right to impersonate.
type InClusterAdmitter struct {
	once   sync.Once
	err    error
	config *rest.Config
	mapper *restmapper.DeferredDiscoveryRESTMapper

	mu      sync.Mutex
	clients map[string]dynamic.Interface
}

// Init builds the base configuration; it is safe to call it several times.
func (a *InClusterAdmitter) Init() error {
	a.once.Do(func() {
		cfg, err := rest.InClusterConfig()
		if err != nil {
			a.err = fmt.Errorf("cannot load in-cluster configuration: %w", err)

			return
		}

		dc, err := discovery.NewDiscoveryClientForConfig(cfg)
		if err != nil {
			a.err = fmt.Errorf("cannot build discovery client: %w", err)

			return
		}

		a.config = cfg
		a.mapper = restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(dc))
		a.clients = map[string]dynamic.Interface{}
	})

	return a.err
}

// Admit implements Admitter.
func (a *InClusterAdmitter) Admit(ctx context.Context, r v1alpha1.Requester, obj *unstructured.Unstructured) error {
	if err := a.Init(); err != nil {
		return err
	}

	gvk := obj.GroupVersionKind()

	mapping, err := a.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		a.mapper.Reset()

		if mapping, err = a.mapper.RESTMapping(gvk.GroupKind(), gvk.Version); err != nil {
			return fmt.Errorf("%s is not served by the cluster: %w", gvk, err)
		}
	}

	c, err := a.client(r)
	if err != nil {
		return err
	}

	_, err = c.Resource(mapping.Resource).Namespace(obj.GetNamespace()).Create(ctx, obj, metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}})

	return err
}

// admit replays the creation of an item, ignoring conflicts: existing objects follow the
// existing resource policy of the restore, whose rights the controller checked.
func admit(admitter Admitter, r v1alpha1.Requester, obj *unstructured.Unstructured) error {
	candidate := obj.DeepCopy()
	candidate.SetResourceVersion("")
	candidate.SetUID("")
	candidate.SetGeneration(0)
	candidate.SetCreationTimestamp(metav1.Time{})
	candidate.SetManagedFields(nil)
	unstructured.RemoveNestedField(candidate.Object, "status")

	ctx, cancel := context.WithTimeout(context.Background(), admitTimeout)
	defer cancel()

	err := admitter.Admit(ctx, r, candidate)
	if err == nil || apierrors.IsAlreadyExists(err) {
		return nil
	}

	return fmt.Errorf("%s cannot create %s %s/%s: %w", r.Username, obj.GetKind(), obj.GetNamespace(), obj.GetName(), err)
}

func (a *InClusterAdmitter) client(r v1alpha1.Requester) (dynamic.Interface, error) {
	groups := slices.Clone(r.Groups)
	slices.Sort(groups)
	key := r.Username + "\x00" + r.UID + "\x00" + strings.Join(groups, "\x00")

	a.mu.Lock()
	defer a.mu.Unlock()

	if c, ok := a.clients[key]; ok {
		return c, nil
	}

	cfg := rest.CopyConfig(a.config)
	cfg.Impersonate = rest.ImpersonationConfig{UserName: r.Username, UID: r.UID, Groups: r.Groups}

	c, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}

	if len(a.clients) >= maxAdmitClients {
		clear(a.clients)
	}

	a.clients[key] = c

	return c, nil
}
