// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// resource describes how a kind of the addon is listed, fetched and printed.
type resource struct {
	name    string
	kind    string
	aliases []string
	newObj  func() client.Object
	newList func() client.ObjectList
	// single wraps an object into a list of one item.
	single func(client.Object) (client.ObjectList, error)
	table  func(w io.Writer, l client.ObjectList, allNamespaces bool, now time.Time) error
}

// Names of the resources, as typed on the command line and printed in messages.
const (
	resourceBackups   = "backups"
	resourceSchedules = "schedules"
	resourceRestores  = "restores"
	resourceTransfers = "transfers"

	kindBackup   = "tenantbackup"
	kindSchedule = "tenantschedule"
	kindRestore  = "tenantrestore"
	kindTransfer = "tenantbackuptransfer"
)

// as asserts the concrete type of an object.
func as[T any](v any) (T, error) {
	t, ok := v.(T)
	if !ok {
		var zero T

		return zero, fmt.Errorf("unexpected object type %T", v)
	}

	return t, nil
}

var resources = []resource{
	{
		name:    resourceBackups,
		kind:    kindBackup,
		aliases: []string{"backup", "tenantbackups", "tenantbackup", "tb"},
		newObj:  func() client.Object { return &v1alpha1.TenantBackup{} },
		newList: func() client.ObjectList { return &v1alpha1.TenantBackupList{} },
		single: func(o client.Object) (client.ObjectList, error) {
			obj, err := as[*v1alpha1.TenantBackup](o)
			if err != nil {
				return nil, err
			}

			return &v1alpha1.TenantBackupList{Items: []v1alpha1.TenantBackup{*obj}}, nil
		},
		table: func(w io.Writer, l client.ObjectList, all bool, now time.Time) error {
			list, err := as[*v1alpha1.TenantBackupList](l)
			if err != nil {
				return err
			}

			items := list.Items
			slices.SortFunc(items, func(a, b v1alpha1.TenantBackup) int {
				return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
			})

			return PrintBackups(w, items, all, now)
		},
	},
	{
		name:    resourceSchedules,
		kind:    kindSchedule,
		aliases: []string{"schedule", "tenantschedules", "tenantschedule", "ts"},
		newObj:  func() client.Object { return &v1alpha1.TenantSchedule{} },
		newList: func() client.ObjectList { return &v1alpha1.TenantScheduleList{} },
		single: func(o client.Object) (client.ObjectList, error) {
			obj, err := as[*v1alpha1.TenantSchedule](o)
			if err != nil {
				return nil, err
			}

			return &v1alpha1.TenantScheduleList{Items: []v1alpha1.TenantSchedule{*obj}}, nil
		},
		table: func(w io.Writer, l client.ObjectList, all bool, now time.Time) error {
			list, err := as[*v1alpha1.TenantScheduleList](l)
			if err != nil {
				return err
			}

			items := list.Items
			slices.SortFunc(items, func(a, b v1alpha1.TenantSchedule) int {
				return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
			})

			return PrintSchedules(w, items, all, now)
		},
	},
	{
		name:    resourceRestores,
		kind:    kindRestore,
		aliases: []string{"restore", "tenantrestores", "tenantrestore", "tr"},
		newObj:  func() client.Object { return &v1alpha1.TenantRestore{} },
		newList: func() client.ObjectList { return &v1alpha1.TenantRestoreList{} },
		single: func(o client.Object) (client.ObjectList, error) {
			obj, err := as[*v1alpha1.TenantRestore](o)
			if err != nil {
				return nil, err
			}

			return &v1alpha1.TenantRestoreList{Items: []v1alpha1.TenantRestore{*obj}}, nil
		},
		table: func(w io.Writer, l client.ObjectList, all bool, now time.Time) error {
			list, err := as[*v1alpha1.TenantRestoreList](l)
			if err != nil {
				return err
			}

			items := list.Items
			slices.SortFunc(items, func(a, b v1alpha1.TenantRestore) int {
				return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
			})

			return PrintRestores(w, items, all, now)
		},
	},
	{
		name:    resourceTransfers,
		kind:    kindTransfer,
		aliases: []string{"transfer", "tenantbackuptransfers", "tenantbackuptransfer", "tbt"},
		newObj:  func() client.Object { return &v1alpha1.TenantBackupTransfer{} },
		newList: func() client.ObjectList { return &v1alpha1.TenantBackupTransferList{} },
		single: func(o client.Object) (client.ObjectList, error) {
			obj, err := as[*v1alpha1.TenantBackupTransfer](o)
			if err != nil {
				return nil, err
			}

			return &v1alpha1.TenantBackupTransferList{Items: []v1alpha1.TenantBackupTransfer{*obj}}, nil
		},
		table: func(w io.Writer, l client.ObjectList, all bool, now time.Time) error {
			list, err := as[*v1alpha1.TenantBackupTransferList](l)
			if err != nil {
				return err
			}

			items := list.Items
			slices.SortFunc(items, func(a, b v1alpha1.TenantBackupTransfer) int {
				return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
			})

			return PrintTransfers(w, items, all, now)
		},
	},
}

func resourceByName(name string) (resource, bool) {
	for _, r := range resources {
		if r.name == name || slices.Contains(r.aliases, name) {
			return r, true
		}
	}

	return resource{}, false
}

func newGetCommand(o *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get",
		Short: "List backups, schedules, restores or transfers",
	}

	for _, r := range resources {
		var (
			allNamespaces bool
			output        string
		)

		sub := &cobra.Command{
			Use:     r.name + " [NAME]",
			Aliases: r.aliases,
			Short:   "List " + r.name,
			Args:    cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if output != "" && output != "yaml" && output != "json" {
					return fmt.Errorf("unsupported output format %q: must be one of yaml, json", output)
				}

				c, ns, err := o.session()
				if err != nil {
					return err
				}

				if len(args) == 1 {
					if allNamespaces {
						return fmt.Errorf("a NAME cannot be combined with --all-namespaces")
					}

					obj := r.newObj()
					if err := c.Get(cmd.Context(), client.ObjectKey{Namespace: ns, Name: args[0]}, obj); err != nil {
						return err
					}

					if output != "" {
						return PrintObject(o.out(), o.Scheme, obj, output)
					}

					single, err := r.single(obj)
					if err != nil {
						return err
					}

					return r.table(o.out(), single, false, o.Now())
				}

				list := r.newList()

				var opts []client.ListOption
				if !allNamespaces {
					opts = append(opts, client.InNamespace(ns))
				}

				if err := c.List(cmd.Context(), list, opts...); err != nil {
					return err
				}

				if output != "" {
					return PrintObject(o.out(), o.Scheme, list, output)
				}

				return r.table(o.out(), list, allNamespaces, o.Now())
			},
		}

		sub.Flags().BoolVarP(&allNamespaces, "all-namespaces", "A", false, "List across every namespace you can read")
		sub.Flags().StringVarP(&output, "output", "o", "", "Output format: yaml or json (default: table)")
		cmd.AddCommand(sub)
	}

	return cmd
}

func newDescribeCommand(o *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "describe",
		Short: "Show the details of a backup or a restore",
	}

	cmd.AddCommand(&cobra.Command{
		Use:     "backup NAME",
		Aliases: []string{"backups", "tenantbackup", "tb"},
		Short:   "Show the details of a backup",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ns, err := o.session()
			if err != nil {
				return err
			}

			b := &v1alpha1.TenantBackup{}
			if err := c.Get(cmd.Context(), client.ObjectKey{Namespace: ns, Name: args[0]}, b); err != nil {
				return err
			}

			return DescribeBackup(o.out(), b, o.Now())
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:     "restore NAME",
		Aliases: []string{"restores", "tenantrestore", "tr"},
		Short:   "Show the details of a restore, including its dry-run report",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ns, err := o.session()
			if err != nil {
				return err
			}

			r := &v1alpha1.TenantRestore{}
			if err := c.Get(cmd.Context(), client.ObjectKey{Namespace: ns, Name: args[0]}, r); err != nil {
				return err
			}

			return DescribeRestore(o.out(), r, o.Now())
		},
	})

	return cmd
}

func newDeleteCommand(o *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a backup, schedule, restore or transfer",
		Long: `Delete a backup, schedule, restore or transfer.

Deleting a backup destroys its data in the Tenant storage. Deleting a schedule
stops it; the backups it made are kept until their retention expires.`,
	}

	for _, name := range []string{resourceBackups, resourceSchedules, resourceRestores, resourceTransfers} {
		r, _ := resourceByName(name)

		cmd.AddCommand(&cobra.Command{
			Use:     r.aliases[0] + " NAME",
			Aliases: append([]string{r.name}, r.aliases[1:]...),
			Short:   "Delete a " + r.aliases[0],
			Args:    cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				c, ns, err := o.session()
				if err != nil {
					return err
				}

				obj := r.newObj()
				obj.SetNamespace(ns)
				obj.SetName(args[0])

				if err := c.Delete(cmd.Context(), obj); err != nil {
					return err
				}

				_, err = fmt.Fprintf(o.out(), "%s/%s deleted\n", r.kind, args[0])

				return err
			},
		})
	}

	return cmd
}
