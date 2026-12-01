// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"context"
	"testing"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	"github.com/projectcapsule/capsule/pkg/api/rbac"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/metadata"
	metadatafake "k8s.io/client-go/metadata/fake"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/controllers"
	"github.com/projectcapsule/capsule-addon-velero/internal/translate"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()

	s := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{clientgoscheme.AddToScheme, capsulev1beta2.AddToScheme, velerov1.AddToScheme, v1alpha1.AddToScheme} {
		if err := add(s); err != nil {
			t.Fatal(err)
		}
	}

	gv := schema.GroupVersion{Group: translate.ExternalSecretGVK.Group, Version: translate.ExternalSecretGVK.Version}
	s.AddKnownTypeWithName(gv.WithKind(translate.ExternalSecretGVK.Kind), &unstructured.Unstructured{})
	s.AddKnownTypeWithName(gv.WithKind(translate.ExternalSecretGVK.Kind+"List"), &unstructured.UnstructuredList{})

	return s
}

func tenant(name string, owner string, namespaces ...string) *capsulev1beta2.Tenant {
	t := &capsulev1beta2.Tenant{ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID(name + "-uid")}}
	t.Status.Namespaces = namespaces
	t.Status.Owners = rbac.OwnerStatusListSpec{{UserSpec: rbac.UserSpec{Kind: rbac.UserOwner, Name: owner}}}

	return t
}

func tenantNamespace(name, tnt string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name:   name,
		Labels: map[string]string{"capsule.clastix.io/tenant": tnt},
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: "capsule.clastix.io/v1beta2", Kind: "Tenant", Name: tnt, UID: types.UID(tnt + "-uid"),
		}},
	}}
}

func goldClass() *v1alpha1.TenantBackupClass {
	return &v1alpha1.TenantBackupClass{
		ObjectMeta: metav1.ObjectMeta{Name: "gold"},
		Spec: v1alpha1.TenantBackupClassSpec{
			InstanceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"tier": "gold"}},
			Storage: v1alpha1.StorageBounds{
				S3: &v1alpha1.ObjectStorageTemplate{Provider: "velero.io/aws", BucketTemplate: "capsule-{{ .Tenant }}", Config: map[string]string{"region": "regionOne"}},
				Credentials: &v1alpha1.ExternalSecretSource{
					SecretStoreRef: v1alpha1.SecretStoreReference{Kind: "ClusterSecretStore", Name: "openbao"},
					RemoteKey:      "capsule-velero/{{ .Tenant }}/storage",
				},
			},
			Concurrency: v1alpha1.ConcurrencyBounds{MaxOperationsPerTenant: 1},
		},
	}
}

func instance(name string, capacity int32) *v1alpha1.VeleroInstance {
	return &v1alpha1.VeleroInstance{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{"tier": "gold"}},
		Spec:       v1alpha1.VeleroInstanceSpec{Namespace: "velero-" + name, Capacity: capacity, MaxConcurrentOperations: 4},
	}
}

func placedPolicy(tnt, inst string, mutate ...func(*v1alpha1.TenantBackupPolicy)) *v1alpha1.TenantBackupPolicy {
	p := &v1alpha1.TenantBackupPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: tnt},
		Spec:       v1alpha1.TenantBackupPolicySpec{ClassName: "gold"},
	}

	if inst != "" {
		p.Status.Instance = inst
		p.Status.InstanceNamespace = "velero-" + inst
		p.Status.StorageLocation = "capsule-" + tnt
		p.Status.StorageMode = v1alpha1.StorageModeS3
	}

	for _, m := range mutate {
		m(p)
	}

	return p
}

// world is a cluster with two Tenants, acme (alice) and beta (bob), placed on shard "a".
func world() []client.Object {
	return []client.Object{
		tenant("acme", "alice", "acme-dev", "acme-prod"),
		tenant("beta", "bob", "beta-prod"),
		tenantNamespace("acme-prod", "acme"),
		tenantNamespace("acme-dev", "acme"),
		tenantNamespace("beta-prod", "beta"),
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "velero-a"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "velero-b"}},
		goldClass(),
		instance("a", 25),
		instance("b", 25),
		placedPolicy("acme", "a"),
		placedPolicy("beta", "a"),
	}
}

func newClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()

	return fake.NewClientBuilder().
		WithScheme(testScheme(t)).
		WithObjects(objs...).
		WithStatusSubresource(
			&v1alpha1.TenantBackupPolicy{}, &v1alpha1.VeleroInstance{}, &v1alpha1.TenantBackup{},
			&v1alpha1.TenantSchedule{}, &v1alpha1.TenantRestore{}, &v1alpha1.TenantBackupTransfer{},
		).
		WithIndex(&v1alpha1.TenantBackupPolicy{}, controllers.IndexPolicyInstance, func(o client.Object) []string {
			if p := o.(*v1alpha1.TenantBackupPolicy); p.Status.Instance != "" {
				return []string{p.Status.Instance}
			}

			return nil
		}).
		WithIndex(&v1alpha1.TenantBackupPolicy{}, controllers.IndexPolicyClass, func(o client.Object) []string {
			return []string{o.(*v1alpha1.TenantBackupPolicy).Spec.ClassName}
		}).
		Build()
}

// fakeAuthorizer allows the listed "user verb resource/subresource namespace" tuples.
type fakeAuthorizer map[string]bool

func (f fakeAuthorizer) Allowed(_ context.Context, r v1alpha1.Requester, a authorizationv1.ResourceAttributes) (bool, error) {
	res := a.Resource
	if a.Group != "" {
		res += "." + a.Group
	}

	if a.Subresource != "" {
		res += "/" + a.Subresource
	}

	return f[r.Username+" "+a.Verb+" "+res+" "+a.Namespace] || f[r.Username+" * * "+a.Namespace], nil
}

// fakeImpersonator ignores identities: the fake API server has no RBAC.
type fakeImpersonator struct {
	client   client.Client
	metadata metadata.Interface
}

func (f *fakeImpersonator) Client(v1alpha1.Requester) (client.Client, error) { return f.client, nil }

func (f *fakeImpersonator) Metadata(v1alpha1.Requester) (metadata.Interface, error) {
	return f.metadata, nil
}

func newMetadata(t *testing.T, objs ...runtime.Object) metadata.Interface {
	t.Helper()

	s := metadatafake.NewTestScheme()
	if err := metav1.AddMetaToScheme(s); err != nil {
		t.Fatal(err)
	}

	return metadatafake.NewSimpleMetadataClient(s, objs...)
}

func partial(apiVersion, kind, namespace, name string) *metav1.PartialObjectMetadata {
	return &metav1.PartialObjectMetadata{
		TypeMeta:   metav1.TypeMeta{APIVersion: apiVersion, Kind: kind},
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
	}
}

func env(c client.Client, a fakeAuthorizer, md metadata.Interface) controllers.Env {
	return controllers.Env{
		Client:                  c,
		Recorder:                events.NewFakeRecorder(100),
		Authorizer:              a,
		Impersonator:            &fakeImpersonator{client: c, metadata: md},
		MaxConcurrentReconciles: 1,
	}
}

func testMapper() apimeta.RESTMapper {
	m := apimeta.NewDefaultRESTMapper(nil)
	m.Add(schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}, apimeta.RESTScopeNamespace)
	m.Add(schema.GroupVersionKind{Version: "v1", Kind: "Secret"}, apimeta.RESTScopeNamespace)
	m.Add(schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}, apimeta.RESTScopeNamespace)
	m.Add(schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}, apimeta.RESTScopeRoot)

	return m
}

func run(t *testing.T, r reconcile.Reconciler, key client.ObjectKey) ctrl.Result {
	t.Helper()

	res, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: key})
	if err != nil {
		t.Fatalf("reconcile %s: %v", key, err)
	}

	return res
}

func get[T client.Object](t *testing.T, c client.Client, key client.ObjectKey, obj T) T {
	t.Helper()

	if err := c.Get(context.Background(), key, obj); err != nil {
		t.Fatalf("get %s: %v", key, err)
	}

	return obj
}

func requested(obj client.Object, user string) {
	a := obj.GetAnnotations()
	if a == nil {
		a = map[string]string{}
	}

	a["backup.capsule.clastix.io/requester"] = `{"username":"` + user + `"}`
	obj.SetAnnotations(a)
}
