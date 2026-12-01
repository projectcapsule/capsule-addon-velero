// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/duration"
	"sigs.k8s.io/yaml"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

const none = "<none>"

func newTable(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
}

func row(w io.Writer, allNamespaces bool, namespace string, cells ...string) {
	if allNamespaces {
		cells = append([]string{namespace}, cells...)
	}

	_, _ = fmt.Fprintln(w, strings.Join(cells, "\t"))
}

func header(w io.Writer, allNamespaces bool, cells ...string) {
	row(w, allNamespaces, "NAMESPACE", cells...)
}

func orNone(v string) string {
	if v == "" {
		return none
	}

	return v
}

func age(t metav1.Time, now time.Time) string {
	if t.IsZero() {
		return none
	}

	return duration.HumanDuration(now.Sub(t.Time))
}

// timeUntil renders a point in time relative to now: "3d" in the future, "expired" in the past.
func timeUntil(t *metav1.Time, now time.Time) string {
	if t == nil || t.IsZero() {
		return none
	}

	if !t.After(now) {
		return "expired"
	}

	return duration.HumanDuration(t.Sub(now))
}

func timestamp(t *metav1.Time) string {
	if t == nil || t.IsZero() {
		return none
	}

	return t.UTC().Format(time.RFC3339)
}

// PrintBackups prints TenantBackups as a table.
func PrintBackups(w io.Writer, items []v1alpha1.TenantBackup, allNamespaces bool, now time.Time) error {
	tw := newTable(w)
	header(tw, allNamespaces, "NAME", "PHASE", "ORIGIN", "ITEMS", "ERRORS", "WARNINGS", "EXPIRES", "AGE")

	for i := range items {
		b := &items[i]
		row(tw, allNamespaces, b.Namespace,
			b.Name,
			orNone(string(b.Status.Phase)),
			orNone(string(b.Status.Origin)),
			fmt.Sprintf("%d/%d", b.Status.ItemsBackedUp, b.Status.TotalItems),
			strconv.Itoa(b.Status.Errors),
			strconv.Itoa(b.Status.Warnings),
			timeUntil(b.Status.Expiration, now),
			age(b.CreationTimestamp, now),
		)
	}

	return tw.Flush()
}

// PrintSchedules prints TenantSchedules as a table.
func PrintSchedules(w io.Writer, items []v1alpha1.TenantSchedule, allNamespaces bool, now time.Time) error {
	tw := newTable(w)
	header(tw, allNamespaces, "NAME", "SCHEDULE", "PHASE", "PAUSED", "LAST BACKUP", "AGE")

	for i := range items {
		s := &items[i]

		last := none
		if s.Status.LastBackup != nil {
			last = age(*s.Status.LastBackup, now)
		}

		row(tw, allNamespaces, s.Namespace,
			s.Name,
			s.Spec.Schedule,
			orNone(string(s.Status.Phase)),
			strconv.FormatBool(s.Spec.Paused),
			last,
			age(s.CreationTimestamp, now),
		)
	}

	return tw.Flush()
}

// RestoreSourceString renders the source of a restore.
func RestoreSourceString(r *v1alpha1.TenantRestore) string {
	switch src := r.Spec.Source; {
	case src.Backup != nil:
		ns := src.Backup.Namespace
		if ns == "" {
			ns = r.Namespace
		}

		return "backup " + ns + "/" + src.Backup.Name
	case src.Transfer != nil:
		return "transfer " + src.Transfer.Namespace + "/" + src.Transfer.Name
	default:
		return none
	}
}

// PrintRestores prints TenantRestores as a table.
func PrintRestores(w io.Writer, items []v1alpha1.TenantRestore, allNamespaces bool, now time.Time) error {
	tw := newTable(w)
	header(tw, allNamespaces, "NAME", "PHASE", "SOURCE", "CONFLICTS", "ERRORS", "WARNINGS", "AGE")

	for i := range items {
		r := &items[i]

		conflicts := none
		if r.Status.DryRun != nil {
			conflicts = strconv.Itoa(r.Status.DryRun.ConflictCount)
		}

		row(tw, allNamespaces, r.Namespace,
			r.Name,
			orNone(string(r.Status.Phase)),
			RestoreSourceString(r),
			conflicts,
			strconv.Itoa(r.Status.Errors),
			strconv.Itoa(r.Status.Warnings),
			age(r.CreationTimestamp, now),
		)
	}

	return tw.Flush()
}

// PrintTransfers prints TenantBackupTransfers as a table.
func PrintTransfers(w io.Writer, items []v1alpha1.TenantBackupTransfer, allNamespaces bool, now time.Time) error {
	tw := newTable(w)
	header(tw, allNamespaces, "NAME", "BACKUP", "TARGET TENANT", "SECRETS", "PHASE", "ACCEPTED", "EXPIRES", "AGE")

	for i := range items {
		t := &items[i]

		secrets := "excluded"
		if t.Spec.IncludeSecrets {
			secrets = "included"
		}

		row(tw, allNamespaces, t.Namespace,
			t.Name,
			t.Spec.BackupName,
			t.Spec.TargetTenant,
			secrets,
			orNone(string(t.Status.Phase)),
			strconv.Itoa(len(t.Status.Acceptances)),
			timeUntil(t.Status.ExpiresAt, now),
			age(t.CreationTimestamp, now),
		)
	}

	return tw.Flush()
}

// PrintObject prints an object, or a list, as yaml or json.
// The type metadata is filled from the scheme, since typed clients drop it.
func PrintObject(w io.Writer, scheme *runtime.Scheme, obj runtime.Object, format string) error {
	if gvks, _, err := scheme.ObjectKinds(obj); err == nil && len(gvks) > 0 {
		obj.GetObjectKind().SetGroupVersionKind(gvks[0])
	}

	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "    ")

		return enc.Encode(obj)
	case "yaml":
		raw, err := yaml.Marshal(obj)
		if err != nil {
			return err
		}

		_, err = w.Write(raw)

		return err
	default:
		return fmt.Errorf("unsupported output format %q: must be one of yaml, json", format)
	}
}

type describer struct {
	tw *tabwriter.Writer
}

func newDescriber(w io.Writer) *describer {
	return &describer{tw: tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)}
}

func (d *describer) field(indent int, name, value string) {
	_, _ = fmt.Fprintf(d.tw, "%s%s:\t%s\n", strings.Repeat("  ", indent), name, value)
}

func (d *describer) section(indent int, name string) {
	_, _ = fmt.Fprintf(d.tw, "%s%s:\n", strings.Repeat("  ", indent), name)
}

// list prints a list nested in a section.
func (d *describer) list(name string, values []string) {
	if len(values) == 0 {
		d.field(1, name, none)

		return
	}

	d.section(1, name)

	for _, v := range values {
		_, _ = fmt.Fprintf(d.tw, "    - %s\n", v)
	}
}

// mapping prints a mapping nested in a section.
func (d *describer) mapping(name string, m map[string]string) {
	if len(m) == 0 {
		d.field(1, name, none)

		return
	}

	d.section(1, name)

	for _, k := range slices.Sorted(maps.Keys(m)) {
		_, _ = fmt.Fprintf(d.tw, "    %s -> %s\n", k, m[k])
	}
}

func (d *describer) conditions(conds []metav1.Condition) {
	if len(conds) == 0 {
		d.field(0, "Conditions", none)

		return
	}

	d.section(0, "Conditions")

	for _, c := range conds {
		msg := c.Reason
		if c.Message != "" {
			msg += ": " + c.Message
		}

		d.field(1, c.Type, string(c.Status)+" "+msg)
	}
}

func (d *describer) flush() error {
	return d.tw.Flush()
}

func durationString(d *metav1.Duration) string {
	if d == nil {
		return "<default>"
	}

	return d.Duration.String()
}

func orDefault(v string) string {
	if v == "" {
		return "<default>"
	}

	return v
}

// DescribeBackup prints a TenantBackup in a human-readable form.
func DescribeBackup(w io.Writer, b *v1alpha1.TenantBackup, now time.Time) error {
	d := newDescriber(w)

	d.field(0, "Name", b.Name)
	d.field(0, "Namespace", b.Namespace)
	d.field(0, "Tenant", orNone(b.Status.Tenant))
	d.field(0, "Phase", orNone(string(b.Status.Phase)))
	d.field(0, "Origin", orNone(string(b.Status.Origin)))
	d.field(0, "Age", age(b.CreationTimestamp, now))

	d.section(0, "Spec")
	d.list("Included namespaces", b.Namespaces())
	d.list("Included resources", b.Spec.IncludedResources)
	d.list("Excluded resources", b.Spec.ExcludedResources)

	selector := none
	if b.Spec.LabelSelector != nil {
		selector = metav1.FormatLabelSelector(b.Spec.LabelSelector)
	}

	d.field(1, "Label selector", selector)
	d.field(1, "TTL", durationString(b.Spec.TTL))
	d.field(1, "Secrets mode", orDefault(string(b.Spec.SecretsMode)))
	d.field(1, "Volume method", orDefault(string(b.Spec.VolumeMethod)))

	d.section(0, "Status")
	d.list("Namespaces in scope", b.Status.Namespaces)

	modes := make(map[string]string, len(b.Status.SecretsModes))
	for ns, m := range b.Status.SecretsModes {
		modes[ns] = string(m)
	}

	d.mapping("Secrets modes", modes)
	d.field(1, "Started", timestamp(b.Status.StartTimestamp))
	d.field(1, "Completed", timestamp(b.Status.CompletionTimestamp))
	d.field(1, "Expires", timestamp(b.Status.Expiration))
	d.field(1, "Items", fmt.Sprintf("%d/%d", b.Status.ItemsBackedUp, b.Status.TotalItems))
	d.field(1, "Warnings", strconv.Itoa(b.Status.Warnings))
	d.field(1, "Errors", strconv.Itoa(b.Status.Errors))
	d.field(1, "Failure reason", orNone(b.Status.FailureReason))
	d.conditions(b.Status.Conditions)

	return d.flush()
}

func objectRefString(o v1alpha1.ObjectReference) string {
	name := o.Name
	if o.Namespace != "" {
		name = o.Namespace + "/" + o.Name
	}

	return o.APIVersion + "/" + o.Kind + " " + name
}

// DescribeRestore prints a TenantRestore in a human-readable form, including its dry-run report.
func DescribeRestore(w io.Writer, r *v1alpha1.TenantRestore, now time.Time) error {
	d := newDescriber(w)

	d.field(0, "Name", r.Name)
	d.field(0, "Namespace", r.Namespace)
	d.field(0, "Tenant", orNone(r.Status.Tenant))
	d.field(0, "Source", RestoreSourceString(r))
	d.field(0, "Source tenant", orNone(r.Status.SourceTenant))
	d.field(0, "Phase", orNone(string(r.Status.Phase)))
	d.field(0, "Age", age(r.CreationTimestamp, now))

	d.section(0, "Spec")
	d.list("Included namespaces", r.Spec.IncludedNamespaces)
	d.mapping("Namespace mapping", r.Spec.NamespaceMapping)
	d.list("Included resources", r.Spec.IncludedResources)
	d.list("Excluded resources", r.Spec.ExcludedResources)
	d.field(1, "Existing resource policy", orDefault(string(r.Spec.ExistingResourcePolicy)))
	d.field(1, "On conflict", orDefault(string(r.Spec.OnConflict)))
	d.field(1, "Dry run only", strconv.FormatBool(r.Spec.DryRun))
	d.field(1, "Restore volumes", strconv.FormatBool(r.Spec.RestoreVolumes == nil || *r.Spec.RestoreVolumes))
	d.mapping("StorageClass mapping", r.Spec.StorageClassMapping)
	d.mapping("Registry mapping", r.Spec.RegistryMapping)

	d.section(0, "Status")
	d.mapping("Effective namespace mapping", r.Status.NamespaceMapping)
	d.field(1, "Started", timestamp(r.Status.StartTimestamp))
	d.field(1, "Completed", timestamp(r.Status.CompletionTimestamp))
	d.field(1, "Warnings", strconv.Itoa(r.Status.Warnings))
	d.field(1, "Errors", strconv.Itoa(r.Status.Errors))
	d.field(1, "Failure reason", orNone(r.Status.FailureReason))

	if dr := r.Status.DryRun; dr == nil {
		d.field(0, "Dry run", "<not run yet>")
	} else {
		d.section(0, "Dry run")
		d.field(1, "Completed", timestamp(&dr.CompletionTimestamp))
		d.field(1, "Items", strconv.Itoa(dr.Items))
		d.field(1, "Conflicts", strconv.Itoa(dr.ConflictCount))

		conflicts := make([]string, 0, len(dr.Conflicts))
		for _, c := range dr.Conflicts {
			conflicts = append(conflicts, objectRefString(c))
		}

		if len(conflicts) > 0 {
			if dr.ConflictCount > len(conflicts) {
				conflicts = append(conflicts, fmt.Sprintf("... and %d more", dr.ConflictCount-len(conflicts)))
			}

			d.list("Conflicting objects", conflicts)
		}

		d.list("Namespaces to create", dr.NamespacesToCreate)
		d.list("Denied resources", dr.DeniedResources)
		d.list("Policy-excluded resources", dr.PolicyExcludedResources)
	}

	d.conditions(r.Status.Conditions)

	return d.flush()
}
