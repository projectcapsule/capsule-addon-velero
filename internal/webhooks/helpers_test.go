// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	"github.com/projectcapsule/capsule/pkg/api/rbac"
	admissionv1 "k8s.io/api/admission/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/addrcheck"
	"github.com/projectcapsule/capsule-addon-velero/internal/authz"
	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

const (
	controllerUser = "system:serviceaccount:capsule-velero:controller"
	group          = "backup.capsule.clastix.io"
)

func newScheme(t *testing.T) *runtime.Scheme {
	t.Helper()

	s := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{clientgoscheme.AddToScheme, capsulev1beta2.AddToScheme, v1alpha1.AddToScheme} {
		if err := add(s); err != nil {
			t.Fatal(err)
		}
	}

	return s
}

// grant is a right held by a user, as asked through a SubjectAccessReview.
type grant struct {
	user, verb, group, resource, subresource, namespace string
}

// fakeAuthorizer allows exactly the listed grants.
type fakeAuthorizer map[grant]bool

func (f fakeAuthorizer) Allowed(_ context.Context, r v1alpha1.Requester, a authorizationv1.ResourceAttributes) (bool, error) {
	return f[grant{r.Username, a.Verb, a.Group, a.Resource, a.Subresource, a.Namespace}], nil
}

var _ authz.Authorizer = fakeAuthorizer{}

func tenant(name string, owner string, namespaces ...string) *capsulev1beta2.Tenant {
	return &capsulev1beta2.Tenant{
		ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID(name + "-uid")},
		Status: capsulev1beta2.TenantStatus{
			Namespaces: namespaces,
			Owners: rbac.OwnerStatusListSpec{
				{UserSpec: rbac.UserSpec{Kind: rbac.UserOwner, Name: owner}},
			},
		},
	}
}

func tenantNamespace(name, tnt string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name:   name,
		Labels: map[string]string{"capsule.clastix.io/tenant": tnt},
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: "capsule.clastix.io/v1beta2",
			Kind:       "Tenant",
			Name:       tnt,
			UID:        types.UID(tnt + "-uid"),
		}},
	}}
}

func goldClass() *v1alpha1.TenantBackupClass {
	return &v1alpha1.TenantBackupClass{
		ObjectMeta: metav1.ObjectMeta{Name: "gold"},
		Spec: v1alpha1.TenantBackupClassSpec{
			Storage: v1alpha1.StorageBounds{
				AllowedModes: []v1alpha1.StorageMode{v1alpha1.StorageModeS3, v1alpha1.StorageModeBringYourOwn},
				DefaultMode:  v1alpha1.StorageModeS3,
				S3:           &v1alpha1.ObjectStorageTemplate{Provider: "velero.io/aws"},
				Credentials: &v1alpha1.ExternalSecretSource{
					SecretStoreRef: v1alpha1.SecretStoreReference{Name: "openbao"},
					RemoteKey:      "capsule-velero/{{ .Tenant }}/storage",
				},
				BringYourOwn: &v1alpha1.BringYourOwnBounds{Provider: "velero.io/aws"},
			},
			Secrets: v1alpha1.SecretsBounds{
				AllowedModes: []v1alpha1.SecretsMode{v1alpha1.SecretsModeInclude, v1alpha1.SecretsModeESOOnly, v1alpha1.SecretsModeExclude},
				DefaultMode:  v1alpha1.SecretsModeInclude,
			},
			Hooks: v1alpha1.HookBounds{Allowed: true, MaxTimeout: metav1.Duration{Duration: 5 * time.Minute}},
			Scheduling: v1alpha1.SchedulingBounds{
				MinInterval:           metav1.Duration{Duration: time.Hour},
				MaxSchedulesPerTenant: 2,
			},
		},
	}
}

func tenantPolicy(name string, mutate func(*v1alpha1.TenantBackupPolicy)) *v1alpha1.TenantBackupPolicy {
	p := &v1alpha1.TenantBackupPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       v1alpha1.TenantBackupPolicySpec{ClassName: "gold"},
	}

	if mutate != nil {
		mutate(p)
	}

	return p
}

func backup(namespace, name string, phase v1alpha1.BackupPhase, namespaces ...string) *v1alpha1.TenantBackup {
	return &v1alpha1.TenantBackup{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Status: v1alpha1.TenantBackupStatus{
			Phase:        phase,
			Namespaces:   namespaces,
			VeleroBackup: "velero-" + name,
		},
	}
}

func transfer(namespace, name, backupName, target string, phase v1alpha1.TransferPhase) *v1alpha1.TenantBackupTransfer {
	return &v1alpha1.TenantBackupTransfer{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       v1alpha1.TenantBackupTransferSpec{BackupName: backupName, TargetTenant: target},
		Status:     v1alpha1.TenantBackupTransferStatus{Phase: phase},
	}
}

// fixtures returns the cluster shared by the tests:
//   - Tenant acme (owner alice): acme-prod, acme-dev; policy with esoOnly Secrets and hooks enabled.
//   - Tenant beta (owner bob): beta-prod; policy with hooks disabled.
//   - Tenant gamma (owner carol): gamma-prod; no policy.
//   - Namespace platform, outside Tenants.
func fixtures() []client.Object {
	return []client.Object{
		tenant("acme", "alice", "acme-prod", "acme-dev"),
		tenant("beta", "bob", "beta-prod"),
		tenant("gamma", "carol", "gamma-prod"),
		tenantNamespace("acme-prod", "acme"),
		tenantNamespace("acme-dev", "acme"),
		tenantNamespace("beta-prod", "beta"),
		tenantNamespace("gamma-prod", "gamma"),
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "platform"}},
		goldClass(),
		tenantPolicy("acme", func(p *v1alpha1.TenantBackupPolicy) {
			p.Spec.Secrets.Mode = v1alpha1.SecretsModeESOOnly
			p.Spec.EnableHooks = true
		}),
		tenantPolicy("beta", nil),
		backup("acme-prod", "nightly", v1alpha1.BackupPhaseCompleted, "acme-prod"),
		backup("acme-prod", "running", v1alpha1.BackupPhaseInProgress, "acme-prod"),
		backup("beta-prod", "beta-nightly", v1alpha1.BackupPhaseCompleted, "beta-prod"),
		transfer("acme-prod", "offer-beta", "nightly", "beta", v1alpha1.TransferPhaseOffered),
		transfer("acme-prod", "pending-beta", "nightly", "beta", v1alpha1.TransferPhasePending),
		transfer("acme-prod", "offer-gamma", "nightly", "gamma", v1alpha1.TransferPhaseOffered),
	}
}

func newEnv(t *testing.T, grants []grant, extra ...client.Object) webhooks.Env {
	t.Helper()

	s := newScheme(t)
	authorizer := fakeAuthorizer{}

	for _, g := range grants {
		authorizer[g] = true
	}

	objects := fixtures()
	for _, o := range extra {
		// The fake client mutates the objects it is given: tests share their fixtures.
		objects = append(objects, o.DeepCopyObject().(client.Object))
	}

	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objects...).Build()

	return webhooks.Env{
		Client:             c,
		Decoder:            admission.NewDecoder(s),
		Authorizer:         authorizer,
		ControllerUsername: controllerUser,
	}
}

func raw(t *testing.T, obj any) runtime.RawExtension {
	t.Helper()

	if obj == nil {
		return runtime.RawExtension{}
	}

	data, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}

	return runtime.RawExtension{Raw: data}
}

func request(t *testing.T, op admissionv1.Operation, namespace, name, user string, obj, old any) admission.Request {
	t.Helper()

	return admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{
		UID:       "req",
		Operation: op,
		Namespace: namespace,
		Name:      name,
		UserInfo:  authenticationv1.UserInfo{Username: user, UID: user + "-uid", Groups: []string{"projectcapsule.dev", "system:authenticated"}},
		Object:    raw(t, obj),
		OldObject: raw(t, old),
	}}
}

func assertResponse(t *testing.T, resp admission.Response, allowed bool) {
	t.Helper()

	if resp.Result != nil && resp.Result.Message != "" {
		t.Logf("%s => %s", t.Name(), resp.Result.Message)
	}

	if resp.Allowed != allowed {
		msg := ""
		if resp.Result != nil {
			msg = resp.Result.Message
		}

		t.Fatalf("allowed = %t, want %t (%s)", resp.Allowed, allowed, msg)
	}

	// An errored response is never an expected denial.
	if !allowed && resp.Result != nil && resp.Result.Code >= 500 {
		t.Fatalf("unexpected server error: %s", resp.Result.Message)
	}
}

// staticChecker builds address checkers resolving hosts from a fixed table.
func staticChecker(allowed, denied []string) (*addrcheck.Checker, error) {
	c, err := addrcheck.New(allowed, denied)
	if err != nil {
		return nil, err
	}

	c.Lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "s3.public.example":
			return []netip.Addr{netip.MustParseAddr("8.8.4.4")}, nil
		case "s3.internal.example":
			return []netip.Addr{netip.MustParseAddr("10.0.0.10")}, nil
		default:
			return nil, nil
		}
	}

	return c, nil
}
