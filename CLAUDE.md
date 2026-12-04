# capsule-addon-velero

Self-service backup and restore for Capsule Tenants on shared Velero instances. `README.md` holds the API, the isolation model and the roles: read it before changing behaviour.

## Isolation model

Every Tenant-isolation rule is enforced by two independent barriers (README, "How isolation is enforced"):

- **First barrier**: admission, `internal/webhooks`.
- **Second barrier**: the controller, `internal/controllers` (scope derived from the Tenant status), and the Velero plugin, `internal/plugin` (every item checked inside Velero).

When a check changes in one barrier, find its counterpart in the other and keep the two independent: each re-derives what it checks instead of trusting the other. `internal/translate` is pure and receives an already-enforced scope; enforcement lives in its callers.

Policy narrows top-down, class → owner policy → request (`internal/policy`): each level only restricts the one above.

## Tooling

Tools come from Devbox (`devbox.json`, locked in `devbox.lock`) and tasks from Task (`Taskfile.yml`), like the other Project Capsule repositories: run `devbox shell`, or `devbox run -- task <name>`. `task` lists the tasks. The environment sets `GOTOOLCHAIN=local` and pins Go, golangci-lint and controller-gen: do not run those from `go install` or another Go version, which changes the lint results and the generated files (controller-gen stamps its version into the CRDs). crdoc and setup-envtest are installed into `.devbox/` by the shell init hook. `prek.toml` defines the git hooks (`task hooks:install`): commits and pull request titles are Conventional Commits (`feat`, `fix`, `docs`, `chore`, `ci`, `test`, `sec`), and zizmor and actionlint check the workflows.

## Generated files

`task manifests` regenerates, from the `api/` types and the `+kubebuilder:rbac` markers in `internal/controllers`:

- `api/v1alpha1/zz_generated.deepcopy.go`
- `charts/capsule-addon-velero/crds/`
- `charts/capsule-addon-velero/controller-gen/clusterrole.yaml`

`task docs:generate` renders the CRDs of the chart into `docs/content/docs/reference/api.md`; `task docs:check` fails when it is stale.

Edit the source, then regenerate. `task verify` fails on any generated diff left behind.

## Tests

- `task test` covers `./internal/...` only.
- `test/envtest` exits 0 silently when `KUBEBUILDER_ASSETS` is unset, so a plain `go test ./...` proves nothing about CRD schemas, defaults or CEL rules. Run `task envtest` after touching `api/`, the chart CRDs or the webhook configuration.
- `examples/` are applied against the envtest API server: keep them valid as the API evolves. So is every YAML block of `docs/content` that declares an object of the API (`test/envtest/docs_test.go`), which the guides rely on.
- Unit tests use the standard `testing` package and controller-runtime's fake client, in external `_test` packages.

`task verify` is the full gate.

## Documentation

`docs/` is a Hugo site with the Doks theme, like the other Project Capsule addons. Pages link with `relref`, and weights are unique across the whole `docs` section because the previous and next links follow them. The guides include the full manifests of `examples/` with the `manifest` shortcode. `task docs:serve` previews it; `task docs:check` builds it at root and subpath URLs and checks every link offline. Devbox provides Node.js, Hugo, crdoc and lychee. `.github/workflows/docs.yml` publishes it to GitHub Pages.

## Code conventions

- Every Go file starts with the header in `hack/boilerplate.go.txt` (goheader linter).
- golangci-lint enables nearly every linter. `task fmt` applies the formatters (gci import groups, gofumpt). Write output through an explicit writer, `fmt.Fprintln(os.Stdout, …)`: forbidigo rejects `fmt.Print*`.

## Release

Pushing a `v*` tag runs `.github/workflows/release.yml`; the chart is published with `peak-scale/github-actions`, like Capsule:

1. Per image, `task image:push:manager` or `task image:push:plugin` pushes it with ko (platforms from `.ko.yaml`, tagged with the git tag); the workflow then generates a CycloneDX SBOM with `cyclonedx-gomod`, signs the image keyless with cosign and attaches the SBOM. The workflow signs the reference the task prints and checks it is one immutable `repo@sha256:…` reference, so these two tasks keep stdout to that single line: anything added to them logs to stderr (`>&2`). They run `registry:login` first, which logs ko in from the `REGISTRY_PASSWORD` the workflow sets: cosign does not log in itself and signs with the Docker config that login writes, so signing fails without it.
2. Once both images exist, the chart is packaged with `version` set to the tag without `v` and `appVersion` to the tag (the image tag), pushed to `oci://ghcr.io/projectcapsule/charts` and signed.
3. The SLSA generator attaches a signed provenance to both images and the chart, from the digests the publish jobs output.

`Chart.yaml` stays at `0.0.0` in git: the release sets its version. `task chart` is the local equivalent.

Workflows reference every action by full commit SHA, with the release tag as a trailing comment: `uses: actions/checkout@<sha> # v7.0.1`. Resolve the SHA from the action's release tag (`git ls-remote https://github.com/<owner>/<action>.git refs/tags/<tag>`, using the `^{}` line for annotated tags). The one exception is `slsa-framework/slsa-github-generator`: it verifies the ref it is called with, so it stays on its release tag, marked `# zizmor: ignore[unpinned-uses]`.

The plugin image is built by ko on a static base with no shell. Started without Velero's go-plugin handshake cookie, the binary copies itself into `/target` (`cmd/velero-plugin/main.go`): that branch is how the Velero init container loads the plugin, so it must survive any refactor of the entrypoint.
