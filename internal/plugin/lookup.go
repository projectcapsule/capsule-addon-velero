// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"fmt"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

// DefaultCacheTTL is how long a namespace read from the API server is trusted.
const DefaultCacheTTL = 30 * time.Second

// lookupTimeout bounds a single namespace read: the plugin API carries no context.
const lookupTimeout = 10 * time.Second

// NamespaceLookup reads namespaces, independently of the annotations set by the controller.
type NamespaceLookup interface {
	Get(ctx context.Context, name string) (metav1.Object, error)
}

// NamespaceGetter fetches a namespace from the API server.
type NamespaceGetter func(ctx context.Context, name string) (metav1.Object, error)

type cacheEntry struct {
	obj     metav1.Object
	expires time.Time
}

// CachedLookup is a NamespaceLookup keeping successful reads for a short time.
// Failed reads are never cached, so that a transient error does not stick.
type CachedLookup struct {
	get NamespaceGetter
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[string]cacheEntry
}

// NewCachedLookup wraps a getter with a TTL cache.
func NewCachedLookup(get NamespaceGetter, ttl time.Duration) *CachedLookup {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}

	return &CachedLookup{get: get, ttl: ttl, now: time.Now, entries: map[string]cacheEntry{}}
}

// Get implements NamespaceLookup.
func (c *CachedLookup) Get(ctx context.Context, name string) (metav1.Object, error) {
	now := c.now()

	c.mu.Lock()
	entry, ok := c.entries[name]
	c.mu.Unlock()

	if ok && now.Before(entry.expires) {
		return entry.obj, nil
	}

	obj, err := c.get(ctx, name)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.entries[name] = cacheEntry{obj: obj, expires: now.Add(c.ttl)}
	c.mu.Unlock()

	return obj, nil
}

// LazyInClusterLookup builds an in-cluster client on first use, with the Velero ServiceAccount.
type LazyInClusterLookup struct {
	once   sync.Once
	err    error
	lookup NamespaceLookup
}

// Init builds the client; it is safe to call it several times.
func (l *LazyInClusterLookup) Init() error {
	l.once.Do(func() {
		cfg, err := rest.InClusterConfig()
		if err != nil {
			l.err = fmt.Errorf("cannot load in-cluster configuration: %w", err)

			return
		}

		cs, err := kubernetes.NewForConfig(cfg)
		if err != nil {
			l.err = fmt.Errorf("cannot build Kubernetes client: %w", err)

			return
		}

		l.lookup = NewCachedLookup(func(ctx context.Context, name string) (metav1.Object, error) {
			return cs.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
		}, DefaultCacheTTL)
	})

	return l.err
}

// Get implements NamespaceLookup.
func (l *LazyInClusterLookup) Get(ctx context.Context, name string) (metav1.Object, error) {
	if err := l.Init(); err != nil {
		return nil, err
	}

	return l.lookup.Get(ctx, name)
}

// verifyNamespace is the independent check of the plugin: the namespace must belong to the
// Tenant according to both the label and the owner reference Capsule sets on it.
func verifyNamespace(lookup NamespaceLookup, namespace, tenant string) error {
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()

	ns, err := lookup.Get(ctx, namespace)
	if err != nil {
		return fmt.Errorf("cannot verify namespace %s belongs to Tenant %s: %w", namespace, tenant, err)
	}

	if got := ns.GetLabels()[tenancy.NamespaceTenantLabel]; got != tenant {
		return fmt.Errorf("namespace %s is labelled for Tenant %q, not %q", namespace, got, tenant)
	}

	if name, _, ok := tenancy.TenantRef(ns); !ok || name != tenant {
		return fmt.Errorf("namespace %s is not owned by Tenant %q", namespace, tenant)
	}

	return nil
}
