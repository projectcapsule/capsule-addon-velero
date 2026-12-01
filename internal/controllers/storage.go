// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"errors"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/addrcheck"
)

// errStorageMissing means the BackupStorageLocation of the Tenant does not exist: it is not
// provisioned yet, or it was removed because its endpoint no longer passes the address check.
var errStorageMissing = errors.New("the storage location of the Tenant does not exist")

// endpointRefusedError is the refusal of the endpoint of a storage provided by a Tenant.
type endpointRefusedError struct{ err error }

func (e *endpointRefusedError) Error() string { return e.err.Error() }

func (e *endpointRefusedError) Unwrap() error { return e.err }

// checkEndpoint checks the endpoint of a storage provided by a Tenant against the frame of its class.
// It returns an *endpointRefusedError, or an error wrapping addrcheck.ErrUnresolved when the check must be
// run again. Without a frame, e.g. once the class stops allowing such storage, only public
// addresses are accepted.
func (e *Env) checkEndpoint(ctx context.Context, class *v1alpha1.TenantBackupClass, endpoint string) error {
	var allowed, denied []string

	if frame := class.Spec.Storage.BringYourOwn; frame != nil {
		allowed, denied = frame.AllowedCIDRs, frame.DeniedCIDRs
	}

	newChecker := e.NewChecker
	if newChecker == nil {
		newChecker = addrcheck.New
	}

	checker, err := newChecker(allowed, denied)
	if err != nil {
		return &endpointRefusedError{err: err}
	}

	err = checker.CheckEndpoint(ctx, endpoint)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, addrcheck.ErrUnresolved):
		return err
	default:
		return &endpointRefusedError{err: err}
	}
}

// storageWaiting reports whether an error of tenantStorage only means the storage cannot be used yet.
func storageWaiting(err error) bool {
	return errors.Is(err, errStorageMissing) || errors.Is(err, addrcheck.ErrUnresolved)
}

// tenantStorage returns the BackupStorageLocation of the Tenant. The endpoint of a storage provided
// by the Tenant is checked again first, since the addon or Velero is about to connect to it: an
// address accepted at admission may resolve elsewhere since (DNS rebinding).
func (e *Env) tenantStorage(ctx context.Context, tc *TenantContext) (*velerov1.BackupStorageLocation, error) {
	bsl := &velerov1.BackupStorageLocation{}
	if err := e.Client.Get(ctx, client.ObjectKey{Namespace: tc.InstanceNamespace(), Name: tc.StorageLocation()}, bsl); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, errStorageMissing
		}

		return nil, err
	}

	if tc.Policy.Status.StorageMode != v1alpha1.StorageModeBringYourOwn {
		return bsl, nil
	}

	if err := e.checkEndpoint(ctx, tc.Class, bsl.Spec.Config["s3Url"]); err != nil {
		return nil, err
	}

	return bsl, nil
}
