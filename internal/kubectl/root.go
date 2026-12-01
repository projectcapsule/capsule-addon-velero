// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package kubectl implements the `kubectl capsule-backup` plugin: the everyday
// command-line interface of Tenant users and owners to the capsule-velero API.
// It only talks to the addon API: Tenants never interact with Velero.
package kubectl

import (
	"fmt"
	"io"
	"runtime/debug"
	"time"

	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/cli-runtime/pkg/genericiooptions"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// Options carries the dependencies of every command; tests replace them.
type Options struct {
	ConfigFlags *genericclioptions.ConfigFlags
	Streams     genericiooptions.IOStreams
	Scheme      *runtime.Scheme
	// NewClient builds the client to the cluster.
	NewClient func() (client.Client, error)
	// Namespace returns the namespace from the flags or the kubeconfig.
	Namespace func() (string, error)
	// Now returns the current time, used for ages and expirations.
	Now func() time.Time
	// PollInterval is the polling interval of --wait.
	PollInterval time.Duration
}

// NewScheme returns a scheme holding the addon API.
func NewScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		panic(err)
	}

	return s
}

// NewOptions returns the options used by the real binary.
func NewOptions(streams genericiooptions.IOStreams) *Options {
	o := &Options{
		ConfigFlags:  genericclioptions.NewConfigFlags(true),
		Streams:      streams,
		Scheme:       NewScheme(),
		Now:          time.Now,
		PollInterval: DefaultPollInterval,
	}

	o.NewClient = func() (client.Client, error) {
		cfg, err := o.ConfigFlags.ToRESTConfig()
		if err != nil {
			return nil, err
		}

		return client.New(cfg, client.Options{Scheme: o.Scheme})
	}

	o.Namespace = func() (string, error) {
		ns, _, err := o.ConfigFlags.ToRawKubeConfigLoader().Namespace()

		return ns, err
	}

	return o
}

func (o *Options) out() io.Writer {
	return o.Streams.Out
}

// session resolves the client and the namespace of a command.
func (o *Options) session() (client.Client, string, error) {
	c, err := o.NewClient()
	if err != nil {
		return nil, "", err
	}

	ns, err := o.Namespace()
	if err != nil {
		return nil, "", err
	}

	return c, ns, nil
}

// NewRootCommand returns the `kubectl capsule-backup` command tree.
func NewRootCommand(o *Options) *cobra.Command {
	root := &cobra.Command{
		Use:   "capsule-backup",
		Short: "Back up and restore the namespaces of your Capsule Tenants",
		Long: `kubectl capsule-backup drives the capsule-velero addon: back up namespaces of a Tenant
on demand or on a schedule, restore them (always after a dry run), and transfer
backups between Tenants with the agreement of both owners.`,
		Annotations: map[string]string{
			cobra.CommandDisplayNameAnnotation: "kubectl capsule-backup",
		},
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.SetOut(o.Streams.Out)
	root.SetErr(o.Streams.ErrOut)

	if o.ConfigFlags != nil {
		o.ConfigFlags.AddFlags(root.PersistentFlags())
	}

	root.AddCommand(
		newCreateCommand(o),
		newGetCommand(o),
		newDescribeCommand(o),
		newDeleteCommand(o),
		newVersionCommand(o),
	)

	return root
}

func newVersionCommand(o *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the plugin version",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			info, ok := debug.ReadBuildInfo()
			if !ok {
				_, err := fmt.Fprintln(o.out(), "version: unknown")

				return err
			}

			revision, buildTime, dirty := "unknown", "unknown", false

			for _, s := range info.Settings {
				switch s.Key {
				case "vcs.revision":
					revision = s.Value
				case "vcs.time":
					buildTime = s.Value
				case "vcs.modified":
					dirty = s.Value == "true"
				}
			}

			if dirty {
				revision += ".dirty"
			}

			_, err := fmt.Fprintf(o.out(), "Version:    %s\nModule:     %s\nRevision:   %s\nBuild time: %s\nGo version: %s\n",
				info.Main.Version, info.Main.Path, revision, buildTime, info.GoVersion)

			return err
		},
	}
}
