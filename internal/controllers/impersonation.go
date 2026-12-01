// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"slices"
	"strings"
	"sync"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// Impersonator builds clients acting with the rights of a requester, so that the addon never
// creates or reveals, on behalf of a Tenant, more than what the requester could on its own.
type Impersonator interface {
	Client(r v1alpha1.Requester) (client.Client, error)
	Metadata(r v1alpha1.Requester) (metadata.Interface, error)
}

// maxImpersonatedClients bounds the clients kept for reuse.
const maxImpersonatedClients = 128

type impersonated struct {
	client   client.Client
	metadata metadata.Interface
}

// RESTImpersonator builds impersonating clients from a base REST configuration.
type RESTImpersonator struct {
	Config *rest.Config
	Scheme *runtime.Scheme
	Mapper apimeta.RESTMapper

	mu      sync.Mutex
	clients map[string]*impersonated
}

// NewRESTImpersonator returns an Impersonator using the given configuration.
func NewRESTImpersonator(cfg *rest.Config, scheme *runtime.Scheme, mapper apimeta.RESTMapper) *RESTImpersonator {
	return &RESTImpersonator{Config: cfg, Scheme: scheme, Mapper: mapper, clients: map[string]*impersonated{}}
}

func key(r v1alpha1.Requester) string {
	groups := slices.Clone(r.Groups)
	slices.Sort(groups)

	return r.Username + "\x00" + r.UID + "\x00" + strings.Join(groups, "\x00")
}

// Client implements Impersonator.
func (i *RESTImpersonator) Client(r v1alpha1.Requester) (client.Client, error) {
	c, err := i.get(r)
	if err != nil {
		return nil, err
	}

	return c.client, nil
}

// Metadata implements Impersonator.
func (i *RESTImpersonator) Metadata(r v1alpha1.Requester) (metadata.Interface, error) {
	c, err := i.get(r)
	if err != nil {
		return nil, err
	}

	return c.metadata, nil
}

func (i *RESTImpersonator) get(r v1alpha1.Requester) (*impersonated, error) {
	k := key(r)

	i.mu.Lock()
	defer i.mu.Unlock()

	if c, ok := i.clients[k]; ok {
		return c, nil
	}

	cfg := rest.CopyConfig(i.Config)
	cfg.Impersonate = rest.ImpersonationConfig{UserName: r.Username, UID: r.UID, Groups: r.Groups}

	c, err := client.New(cfg, client.Options{Scheme: i.Scheme, Mapper: i.Mapper})
	if err != nil {
		return nil, err
	}

	m, err := metadata.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}

	if len(i.clients) >= maxImpersonatedClients {
		for k := range i.clients {
			delete(i.clients, k)

			break
		}
	}

	out := &impersonated{client: c, metadata: m}
	i.clients[k] = out

	return out, nil
}
