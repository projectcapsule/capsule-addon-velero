// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package plugin implements the Velero plugin of capsule-velero. Running inside the Velero
// server, it is the second barrier of Tenant isolation: every item of a backup or a restore
// started by the addon is checked against the Tenant scope, independently of the controller.
package plugin

import (
	"github.com/sirupsen/logrus"
	"github.com/vmware-tanzu/velero/pkg/plugin/framework/common"
	biav2 "github.com/vmware-tanzu/velero/pkg/plugin/velero/backupitemaction/v2"
	riav2 "github.com/vmware-tanzu/velero/pkg/plugin/velero/restoreitemaction/v2"
)

var (
	_ biav2.BackupItemAction  = &BackupAction{}
	_ riav2.RestoreItemAction = &RestoreAction{}
)

const (
	// BackupActionName is the name of the BackupItemAction.
	BackupActionName = "capsule.clastix.io/backup-scope"
	// RestoreActionName is the name of the RestoreItemAction.
	RestoreActionName = "capsule.clastix.io/restore-scope"
)

// NewBackupActionInitializer returns the initializer registered with the Velero plugin server.
func NewBackupActionInitializer(lookup NamespaceLookup) common.HandlerInitializer {
	return func(log logrus.FieldLogger) (any, error) {
		if err := initLookup(lookup); err != nil {
			return nil, err
		}

		return NewBackupAction(log, lookup), nil
	}
}

// NewRestoreActionInitializer returns the initializer registered with the Velero plugin server.
func NewRestoreActionInitializer(lookup NamespaceLookup, admitter Admitter) common.HandlerInitializer {
	return func(log logrus.FieldLogger) (any, error) {
		if err := initLookup(lookup); err != nil {
			return nil, err
		}

		if err := initLookup(admitter); err != nil {
			return nil, err
		}

		return NewRestoreAction(log, lookup, admitter), nil
	}
}

func initLookup(lookup any) error {
	if l, ok := lookup.(interface{ Init() error }); ok {
		return l.Init()
	}

	return nil
}
