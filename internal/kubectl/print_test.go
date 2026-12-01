// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/kubectl"
)

var now = time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) metav1.Time { return metav1.NewTime(now.Add(d)) }

func atPtr(d time.Duration) *metav1.Time {
	t := at(d)

	return &t
}

// fields splits printed lines into whitespace-separated cells.
func fields(out string) [][]string {
	var rows [][]string

	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		rows = append(rows, strings.Fields(line))
	}

	return rows
}

func TestPrintBackups(t *testing.T) {
	t.Parallel()

	items := []v1alpha1.TenantBackup{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "acme-prod", CreationTimestamp: at(-2 * time.Hour)},
			Status: v1alpha1.TenantBackupStatus{
				Phase: v1alpha1.BackupPhaseCompleted, Origin: v1alpha1.BackupOriginSchedule,
				ItemsBackedUp: 42, TotalItems: 42, Warnings: 1, Expiration: atPtr(72 * time.Hour),
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "fresh", Namespace: "acme-dev", CreationTimestamp: at(-time.Minute)},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "old", Namespace: "acme-dev", CreationTimestamp: at(-800 * time.Hour)},
			Status:     v1alpha1.TenantBackupStatus{Phase: v1alpha1.BackupPhaseFailed, Errors: 3, Expiration: atPtr(-time.Hour)},
		},
	}

	var buf bytes.Buffer
	if err := kubectl.PrintBackups(&buf, items, false, now); err != nil {
		t.Fatal(err)
	}

	rows := fields(buf.String())
	want := [][]string{
		{"NAME", "PHASE", "ORIGIN", "ITEMS", "ERRORS", "WARNINGS", "EXPIRES", "AGE"},
		{"nightly", "Completed", "Schedule", "42/42", "0", "1", "3d", "120m"},
		{"fresh", "<none>", "<none>", "0/0", "0", "0", "<none>", "60s"},
		{"old", "Failed", "<none>", "0/0", "3", "0", "expired", "33d"},
	}

	assertRows(t, rows, want)

	buf.Reset()

	if err := kubectl.PrintBackups(&buf, items[:1], true, now); err != nil {
		t.Fatal(err)
	}

	rows = fields(buf.String())
	if rows[0][0] != "NAMESPACE" || rows[1][0] != "acme-prod" {
		t.Fatalf("--all-namespaces must prefix the namespace: %v", rows)
	}
}

func TestPrintRestores(t *testing.T) {
	t.Parallel()

	items := []v1alpha1.TenantRestore{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r1", Namespace: "acme-dev", CreationTimestamp: at(-5 * time.Minute)},
			Spec:       v1alpha1.TenantRestoreSpec{Source: v1alpha1.RestoreSource{Backup: &v1alpha1.BackupReference{Name: "nightly", Namespace: "acme-prod"}}},
			Status: v1alpha1.TenantRestoreStatus{
				Phase:  v1alpha1.RestorePhaseDryRunCompleted,
				DryRun: &v1alpha1.DryRunReport{Items: 10, ConflictCount: 4},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r2", Namespace: "beta-prod", CreationTimestamp: at(-time.Hour)},
			Spec:       v1alpha1.TenantRestoreSpec{Source: v1alpha1.RestoreSource{Transfer: &v1alpha1.TransferReference{Name: "to-beta", Namespace: "acme-prod"}}},
			Status:     v1alpha1.TenantRestoreStatus{Phase: v1alpha1.RestorePhaseCompleted, Warnings: 2},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "r3", Namespace: "acme-dev", CreationTimestamp: at(-time.Second)},
			Spec:       v1alpha1.TenantRestoreSpec{Source: v1alpha1.RestoreSource{Backup: &v1alpha1.BackupReference{Name: "local"}}},
		},
	}

	var buf bytes.Buffer
	if err := kubectl.PrintRestores(&buf, items, false, now); err != nil {
		t.Fatal(err)
	}

	want := [][]string{
		{"NAME", "PHASE", "SOURCE", "CONFLICTS", "ERRORS", "WARNINGS", "AGE"},
		{"r1", "DryRunCompleted", "backup", "acme-prod/nightly", "4", "0", "0", "5m"},
		{"r2", "Completed", "transfer", "acme-prod/to-beta", "<none>", "0", "2", "60m"},
		{"r3", "<none>", "backup", "acme-dev/local", "<none>", "0", "0", "1s"},
	}

	assertRows(t, fields(buf.String()), want)
}

func TestPrintSchedulesAndTransfers(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	err := kubectl.PrintSchedules(&buf, []v1alpha1.TenantSchedule{{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "acme-prod", CreationTimestamp: at(-48 * time.Hour)},
		Spec:       v1alpha1.TenantScheduleSpec{Schedule: "@daily"},
		Status:     v1alpha1.TenantScheduleStatus{Phase: v1alpha1.SchedulePhaseEnabled, LastBackup: atPtr(-10 * time.Hour)},
	}}, false, now)
	if err != nil {
		t.Fatal(err)
	}

	assertRows(t, fields(buf.String()), [][]string{
		{"NAME", "SCHEDULE", "PHASE", "PAUSED", "LAST", "BACKUP", "AGE"},
		{"nightly", "@daily", "Enabled", "false", "10h", "2d"},
	})

	buf.Reset()

	err = kubectl.PrintTransfers(&buf, []v1alpha1.TenantBackupTransfer{{
		ObjectMeta: metav1.ObjectMeta{Name: "to-beta", Namespace: "acme-prod", CreationTimestamp: at(-time.Hour)},
		Spec:       v1alpha1.TenantBackupTransferSpec{BackupName: "nightly", TargetTenant: "beta"},
		Status:     v1alpha1.TenantBackupTransferStatus{Phase: v1alpha1.TransferPhaseOffered, ExpiresAt: atPtr(167 * time.Hour)},
	}}, false, now)
	if err != nil {
		t.Fatal(err)
	}

	assertRows(t, fields(buf.String()), [][]string{
		{"NAME", "BACKUP", "TARGET", "TENANT", "SECRETS", "PHASE", "ACCEPTED", "EXPIRES", "AGE"},
		{"to-beta", "nightly", "beta", "excluded", "Offered", "0", "6d23h", "60m"},
	})
}

func TestDescribeRestore(t *testing.T) {
	t.Parallel()

	r := &v1alpha1.TenantRestore{
		ObjectMeta: metav1.ObjectMeta{Name: "r1", Namespace: "acme-dev", CreationTimestamp: at(-time.Minute)},
		Spec: v1alpha1.TenantRestoreSpec{
			Source:           v1alpha1.RestoreSource{Backup: &v1alpha1.BackupReference{Name: "nightly", Namespace: "acme-prod"}},
			NamespaceMapping: map[string]string{"acme-prod": "acme-dev"},
			OnConflict:       v1alpha1.ConflictPolicyAbort,
			DryRun:           true,
		},
		Status: v1alpha1.TenantRestoreStatus{
			Phase:         v1alpha1.RestorePhaseFailed,
			Tenant:        "acme",
			SourceTenant:  "acme",
			FailureReason: "dry run reported 3 conflicts and onConflict is Abort",
			DryRun: &v1alpha1.DryRunReport{
				Items:         12,
				ConflictCount: 3,
				Conflicts: []v1alpha1.ObjectReference{
					{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "acme-dev", Name: "web"},
					{APIVersion: "v1", Kind: "ConfigMap", Namespace: "acme-dev", Name: "web-config"},
				},
				NamespacesToCreate:      []string{"acme-dev-2"},
				DeniedResources:         []string{"networkpolicies.networking.k8s.io"},
				PolicyExcludedResources: []string{"secrets"},
				CompletionTimestamp:     at(-30 * time.Second),
			},
		},
	}

	var buf bytes.Buffer
	if err := kubectl.DescribeRestore(&buf, r, now); err != nil {
		t.Fatal(err)
	}

	out := buf.String()

	for _, want := range []string{
		"Source:",
		"backup acme-prod/nightly",
		"Phase:",
		"Failed",
		"acme-prod -> acme-dev",
		"On conflict:",
		"Abort",
		"Dry run only:",
		"Items:",
		"12",
		"Conflicts:",
		"apps/v1/Deployment acme-dev/web",
		"v1/ConfigMap acme-dev/web-config",
		"... and 1 more",
		"Namespaces to create:",
		"- acme-dev-2",
		"Denied resources:",
		"- networkpolicies.networking.k8s.io",
		"Policy-excluded resources:",
		"- secrets",
		"dry run reported 3 conflicts and onConflict is Abort",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("describe output misses %q:\n%s", want, out)
		}
	}

	buf.Reset()
	r.Status = v1alpha1.TenantRestoreStatus{}

	if err := kubectl.DescribeRestore(&buf, r, now); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(buf.String(), "<not run yet>") {
		t.Fatalf("a restore without report must say so:\n%s", buf.String())
	}
}

func TestDescribeBackup(t *testing.T) {
	t.Parallel()

	b := &v1alpha1.TenantBackup{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "acme-prod", CreationTimestamp: at(-time.Hour)},
		Spec:       v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod", "acme-dev"}},
		Status: v1alpha1.TenantBackupStatus{
			Phase:        v1alpha1.BackupPhaseCompleted,
			Tenant:       "acme",
			Namespaces:   []string{"acme-dev", "acme-prod"},
			SecretsModes: map[string]v1alpha1.SecretsMode{"acme-prod": v1alpha1.SecretsModeESOOnly, "acme-dev": v1alpha1.SecretsModeInclude},
			Conditions:   []metav1.Condition{{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: "Completed"}},
		},
	}

	var buf bytes.Buffer
	if err := kubectl.DescribeBackup(&buf, b, now); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"Tenant:", "acme", "acme-prod -> esoOnly", "acme-dev -> include", "TTL:", "<default>", "Ready:", "True Completed"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("describe output misses %q:\n%s", want, buf.String())
		}
	}
}

func TestPrintObject(t *testing.T) {
	t.Parallel()

	b := &v1alpha1.TenantBackup{ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "acme-prod"}}

	var buf bytes.Buffer
	if err := kubectl.PrintObject(&buf, kubectl.NewScheme(), b, "yaml"); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(buf.String(), "apiVersion: backup.capsule.clastix.io/v1alpha1") || !strings.Contains(buf.String(), "kind: TenantBackup") {
		t.Fatalf("yaml output must carry the type metadata:\n%s", buf.String())
	}

	buf.Reset()

	list := &v1alpha1.TenantBackupList{Items: []v1alpha1.TenantBackup{*b}}
	if err := kubectl.PrintObject(&buf, kubectl.NewScheme(), list, "json"); err != nil {
		t.Fatal(err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil || decoded["kind"] != "TenantBackupList" {
		t.Fatalf("unexpected json output (%v):\n%s", err, buf.String())
	}

	if err := kubectl.PrintObject(&buf, kubectl.NewScheme(), b, "wide"); err == nil {
		t.Fatal("unsupported formats must be refused")
	}
}

func assertRows(t *testing.T, got, want [][]string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d:\n%v", len(got), len(want), got)
	}

	for i := range want {
		if strings.Join(got[i], " ") != strings.Join(want[i], " ") {
			t.Errorf("row %d: got %v, want %v", i, got[i], want[i])
		}
	}
}
