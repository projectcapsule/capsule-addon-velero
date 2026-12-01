// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Command manager runs the capsule-velero controller and admission webhooks.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	goruntime "runtime"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/authz"
	"github.com/projectcapsule/capsule-addon-velero/internal/controllers"
	"github.com/projectcapsule/capsule-addon-velero/internal/version"
	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	var (
		metricsAddr, probeAddr, certDir, controllerUsername string
		webhookPort, maxConcurrentReconciles                int
		leaderElect                                         bool
	)

	fs := flag.NewFlagSet("manager", flag.ContinueOnError)
	opts := zap.Options{}
	opts.BindFlags(fs)
	fs.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "The address the metrics endpoint binds to.")
	fs.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	fs.BoolVar(&leaderElect, "leader-elect", false, "Enable leader election.")
	fs.IntVar(&webhookPort, "webhook-port", 9443, "The port the admission webhooks listen on.")
	fs.StringVar(&certDir, "webhook-cert-dir", "/tmp/k8s-webhook-server/serving-certs", "The directory holding the webhook serving certificate.")
	fs.IntVar(&maxConcurrentReconciles, "max-concurrent-reconciles", 4, "Concurrent reconciliations of backups, schedules and restores.")
	fs.StringVar(&controllerUsername, "controller-username", defaultControllerUsername(),
		"Identity of the controller ServiceAccount, allowed to create mirrored backups.")

	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	setupLog := ctrl.Log.WithName("setup")
	repo, sha, date := version.BuildInfo()
	setupLog.Info("starting capsule-velero", "version", version.GitTag, "commit", sha, "repository", repo, "date", date,
		"go", goruntime.Version(), "platform", goruntime.GOOS+"/"+goruntime.GOARCH)

	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		clientgoscheme.AddToScheme,
		capsulev1beta2.AddToScheme,
		velerov1.AddToScheme,
		v1alpha1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			return err
		}
	}

	cfg := ctrl.GetConfigOrDie()

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         leaderElect,
		LeaderElectionID:       "capsule-addon-velero.clastix.io",
		WebhookServer:          webhook.NewServer(webhook.Options{Port: webhookPort, CertDir: certDir}),
		Client: client.Options{Cache: &client.CacheOptions{
			// Secrets and Pods are read on demand: caching those of thousands of namespaces is wasteful.
			DisableFor: []client.Object{&corev1.Secret{}, &corev1.Pod{}},
		}},
	})
	if err != nil {
		return fmt.Errorf("unable to create the manager: %w", err)
	}

	ctx := ctrl.SetupSignalHandler()

	if err = registerIndexes(ctx, mgr); err != nil {
		return err
	}

	authorizer := &authz.SubjectAccessReviewer{Client: mgr.GetClient()}

	env := controllers.Env{
		Client:       mgr.GetClient(),
		Recorder:     mgr.GetEventRecorder("capsule-velero"),
		Authorizer:   authorizer,
		Impersonator: controllers.NewRESTImpersonator(cfg, scheme, mgr.GetRESTMapper()),

		MaxConcurrentReconciles: maxConcurrentReconciles,
	}

	for name, r := range map[string]interface{ SetupWithManager(mgr ctrl.Manager) error }{
		"tenantbackuppolicy":   &controllers.TenantPolicyReconciler{Env: env},
		"veleroinstance":       &controllers.VeleroInstanceReconciler{Env: env},
		"tenantbackup":         &controllers.TenantBackupReconciler{Env: env},
		"tenantschedule":       &controllers.TenantScheduleReconciler{Env: env},
		"catalog":              &controllers.CatalogReconciler{Env: env},
		"tenantbackuptransfer": &controllers.TransferReconciler{Env: env},
		"tenantrestore": &controllers.TenantRestoreReconciler{
			Env:     env,
			Mapper:  mgr.GetRESTMapper(),
			Fetcher: &controllers.HTTPResourceListFetcher{},
		},
	} {
		if err = r.SetupWithManager(mgr); err != nil {
			return fmt.Errorf("unable to set up controller %s: %w", name, err)
		}
	}

	whEnv := webhooks.Env{
		Client:             mgr.GetClient(),
		Decoder:            admission.NewDecoder(scheme),
		Authorizer:         authorizer,
		ControllerUsername: controllerUsername,
	}

	server := mgr.GetWebhookServer()
	for path, h := range map[string]admission.Handler{
		webhooks.PathRequester:      &webhooks.RequesterMutator{Env: whEnv},
		webhooks.PathMetadata:       &webhooks.MetadataValidator{Env: whEnv},
		webhooks.PathTenantBackup:   &webhooks.TenantBackupValidator{Env: whEnv},
		webhooks.PathTenantSchedule: &webhooks.TenantScheduleValidator{Env: whEnv},
		webhooks.PathTenantRestore:  &webhooks.TenantRestoreValidator{Env: whEnv},
		webhooks.PathTransfer:       &webhooks.TransferValidator{Env: whEnv},
		webhooks.PathTenantPolicy:   &webhooks.TenantPolicyValidator{Env: whEnv},
		webhooks.PathHooks:          &webhooks.HooksValidator{Env: whEnv},
	} {
		server.Register(path, &webhook.Admission{Handler: h})
	}

	if err = mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		return err
	}

	if err = mgr.AddReadyzCheck("readyz", server.StartedChecker()); err != nil {
		return err
	}

	setupLog.Info("starting manager")

	return mgr.Start(ctx)
}

func registerIndexes(ctx context.Context, mgr ctrl.Manager) error {
	indexer := mgr.GetFieldIndexer()

	if err := indexer.IndexField(ctx, &v1alpha1.TenantBackupPolicy{}, controllers.IndexPolicyInstance, func(o client.Object) []string {
		if p, ok := o.(*v1alpha1.TenantBackupPolicy); ok && p.Status.Instance != "" {
			return []string{p.Status.Instance}
		}

		return nil
	}); err != nil {
		return err
	}

	return indexer.IndexField(ctx, &v1alpha1.TenantBackupPolicy{}, controllers.IndexPolicyClass, func(o client.Object) []string {
		if p, ok := o.(*v1alpha1.TenantBackupPolicy); ok {
			return []string{p.Spec.ClassName}
		}

		return nil
	})
}

func defaultControllerUsername() string {
	ns, sa := os.Getenv("POD_NAMESPACE"), os.Getenv("SERVICE_ACCOUNT_NAME")
	if ns == "" || sa == "" {
		return ""
	}

	return "system:serviceaccount:" + ns + ":" + sa
}
