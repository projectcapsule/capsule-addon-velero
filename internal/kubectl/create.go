// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type waitFlags struct {
	wait    bool
	timeout time.Duration
}

func addWaitFlags(fs *pflag.FlagSet, f *waitFlags) {
	fs.BoolVar(&f.wait, "wait", false, "Wait until the operation reaches a final phase; exit non-zero if it fails")
	fs.DurationVar(&f.timeout, "timeout", DefaultWaitTimeout, "Maximum time to wait with --wait")
}

func addTemplateFlags(fs *pflag.FlagSet, f *TemplateFlags) {
	fs.StringSliceVar(&f.IncludeNamespaces, "include-namespaces", nil, "Namespaces of the Tenant to back up (default: the current namespace)")
	fs.StringVar(&f.TTL, "ttl", "", "Retention of the backup, e.g. 72h (default: the Tenant policy)")
	fs.StringVar(&f.SecretsMode, "secrets-mode", "", "Secrets mode: include, esoOnly or exclude (default: the Tenant policy)")
	fs.StringVar(&f.VolumeMethod, "volume-method", "", "Volume protection: csiDataMover, fileSystem or none (default: the Tenant policy)")
	fs.StringVarP(&f.Selector, "selector", "l", "", "Only back up objects matching this label selector, e.g. app=web")
	fs.StringSliceVar(&f.IncludeResources, "include-resources", nil, "Resources to include, e.g. deployments,configmaps")
	fs.StringSliceVar(&f.ExcludeResources, "exclude-resources", nil, "Resources to exclude")
}

func newCreateCommand(o *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a backup, schedule, restore or transfer",
	}

	cmd.AddCommand(
		newCreateBackupCommand(o),
		newCreateScheduleCommand(o),
		newCreateRestoreCommand(o),
		newCreateTransferCommand(o),
	)

	return cmd
}

func created(o *Options, kind, name string) error {
	_, err := fmt.Fprintf(o.out(), "%s/%s created\n", kind, name)

	return err
}

func newCreateBackupCommand(o *Options) *cobra.Command {
	var (
		f  TemplateFlags
		wf waitFlags
	)

	cmd := &cobra.Command{
		Use:     "backup NAME",
		Aliases: []string{"tb"},
		Short:   "Back up namespaces of the Tenant now",
		Example: `  kubectl capsule-backup create backup before-upgrade -n acme-prod --ttl 72h --wait
  kubectl capsule-backup create backup all-envs -n acme-prod --include-namespaces acme-prod,acme-dev`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ns, err := o.session()
			if err != nil {
				return err
			}

			b, err := BuildBackup(args[0], ns, f)
			if err != nil {
				return err
			}

			if err := c.Create(cmd.Context(), b); err != nil {
				return err
			}

			if err := created(o, kindBackup, b.Name); err != nil || !wf.wait {
				return err
			}

			w := &Waiter{Client: c, Interval: o.PollInterval, Timeout: wf.timeout, Out: o.out()}

			done, err := w.WaitBackup(cmd.Context(), client.ObjectKeyFromObject(b))
			if done != nil && done.Status.Phase != "" {
				if derr := DescribeBackup(o.out(), done, o.Now()); derr != nil {
					return derr
				}
			}

			return err
		},
	}

	addTemplateFlags(cmd.Flags(), &f)
	addWaitFlags(cmd.Flags(), &wf)

	return cmd
}

func newCreateScheduleCommand(o *Options) *cobra.Command {
	var (
		f        TemplateFlags
		schedule string
		paused   bool
	)

	cmd := &cobra.Command{
		Use:     "schedule NAME",
		Aliases: []string{"ts"},
		Short:   "Back up namespaces of the Tenant on a schedule",
		Example: `  kubectl capsule-backup create schedule nightly -n acme-prod --schedule "0 2 * * *" --ttl 168h`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ns, err := o.session()
			if err != nil {
				return err
			}

			s, err := BuildSchedule(args[0], ns, schedule, paused, f)
			if err != nil {
				return err
			}

			if err := c.Create(cmd.Context(), s); err != nil {
				return err
			}

			return created(o, kindSchedule, s.Name)
		},
	}

	cmd.Flags().StringVar(&schedule, "schedule", "", `Cron expression, e.g. "0 2 * * *" or "@every 6h" (required)`)
	cmd.Flags().BoolVar(&paused, "paused", false, "Create the schedule paused")
	addTemplateFlags(cmd.Flags(), &f)

	return cmd
}

func newCreateRestoreCommand(o *Options) *cobra.Command {
	var (
		f  RestoreFlags
		wf waitFlags
	)

	cmd := &cobra.Command{
		Use:     "restore NAME",
		Aliases: []string{"tr"},
		Short:   "Restore a backup into namespaces of the Tenant, after a dry run",
		Long: `Restore a backup into namespaces of the Tenant.

Every restore is preceded by a dry run listing the objects already present
(conflicts), the namespaces to create and the resources you cannot create.
Use --dry-run to stop after the report, and "describe restore" to read it.`,
		Example: `  kubectl capsule-backup create restore r1 -n acme-prod --from-backup before-upgrade --dry-run --wait
  kubectl capsule-backup create restore r2 -n acme-dev --from-backup nightly-20261103 --backup-namespace acme-prod \
      --namespace-mapping acme-prod:acme-dev --on-conflict Abort --wait
  kubectl capsule-backup create restore r3 -n beta-prod --from-transfer acme-prod/to-beta \
      --namespace-mapping acme-prod:beta-prod`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ns, err := o.session()
			if err != nil {
				return err
			}

			r, err := BuildRestore(args[0], ns, f)
			if err != nil {
				return err
			}

			if err := c.Create(cmd.Context(), r); err != nil {
				return err
			}

			if err := created(o, kindRestore, r.Name); err != nil || !wf.wait {
				return err
			}

			w := &Waiter{Client: c, Interval: o.PollInterval, Timeout: wf.timeout, Out: o.out()}

			done, err := w.WaitRestore(cmd.Context(), client.ObjectKeyFromObject(r))
			if done != nil && done.Status.Phase != "" {
				if derr := DescribeRestore(o.out(), done, o.Now()); derr != nil {
					return derr
				}
			}

			return err
		},
	}

	fs := cmd.Flags()
	fs.StringVar(&f.FromBackup, "from-backup", "", "Name of the TenantBackup to restore")
	fs.StringVar(&f.BackupNamespace, "backup-namespace", "", "Namespace of the TenantBackup (default: the current namespace)")
	fs.StringVar(&f.FromTransfer, "from-transfer", "", "TenantBackupTransfer offered by another Tenant, as NAMESPACE/NAME")
	fs.StringSliceVar(&f.IncludeNamespaces, "include-namespaces", nil, "Backed up namespaces to restore (default: all)")
	fs.StringSliceVar(&f.NamespaceMapping, "namespace-mapping", nil, "Restore a namespace into another one, as source:target[,source:target]")
	fs.StringVar(&f.ExistingResourcePolicy, "existing-resource-policy", "", "Existing objects: none (keep them) or update (overwrite, needs a dedicated role)")
	fs.StringVar(&f.OnConflict, "on-conflict", "", "When the dry run reports conflicts: Proceed or Abort")
	fs.BoolVar(&f.DryRun, "dry-run", false, "Stop after the dry run, without restoring anything")
	fs.StringSliceVar(&f.StorageClassMapping, "storage-class-mapping", nil, "Map StorageClasses, as old:new[,old:new]")
	fs.StringSliceVar(&f.RegistryMapping, "registry-mapping", nil, "Map image registries, as old:new or old=new when registries carry a port")
	fs.BoolVar(&f.NoVolumes, "no-volumes", false, "Do not restore volume contents")
	fs.StringVarP(&f.Selector, "selector", "l", "", "Only restore objects matching this label selector")
	fs.StringSliceVar(&f.IncludeResources, "include-resources", nil, "Resources to restore")
	fs.StringSliceVar(&f.ExcludeResources, "exclude-resources", nil, "Resources not to restore")
	cmd.MarkFlagsMutuallyExclusive("from-backup", "from-transfer")
	addWaitFlags(fs, &wf)

	return cmd
}

func newCreateTransferCommand(o *Options) *cobra.Command {
	var f TransferFlags

	cmd := &cobra.Command{
		Use:     "transfer NAME",
		Aliases: []string{"tbt"},
		Short:   "Offer a backup to another Tenant (Tenant owners only)",
		Long: `Offer a backup to another Tenant.

The transfer happens only when an owner of the receiving Tenant accepts it,
by creating a restore with --from-transfer NAMESPACE/NAME.
Secrets are excluded from transfers unless --include-secrets is set.`,
		Example: `  kubectl capsule-backup create transfer to-beta -n acme-prod --backup nightly-20261103 --to-tenant beta`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ns, err := o.session()
			if err != nil {
				return err
			}

			t, err := BuildTransfer(args[0], ns, f)
			if err != nil {
				return err
			}

			if err := c.Create(cmd.Context(), t); err != nil {
				return err
			}

			return created(o, kindTransfer, t.Name)
		},
	}

	cmd.Flags().StringVar(&f.Backup, "backup", "", "Name of the TenantBackup to offer, in the current namespace (required)")
	cmd.Flags().StringVar(&f.ToTenant, "to-tenant", "", "Tenant the backup is offered to (required)")
	cmd.Flags().BoolVar(&f.IncludeSecrets, "include-secrets", false, "Include Secrets in the transfer")
	cmd.Flags().StringVar(&f.ValidFor, "valid-for", "", "Validity of the offer, e.g. 168h (default: 168h)")

	return cmd
}
