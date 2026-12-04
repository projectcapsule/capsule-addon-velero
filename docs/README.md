# Documentation

Hugo site using the Doks theme, the same layout as the other Project Capsule addons
(`sops-operator`, `resource-permits`). Content lives in `content/docs/`.

From the repository root:

```shell
task docs:serve     # http://localhost:1313
task docs:generate  # regenerate the API reference from the chart CRDs
task docs:check     # API reference drift, then links at root and subpath URLs
task docs:build     # build into dist/docs
```

The tools (Node.js, Hugo extended, crdoc and lychee) come from Devbox, at the versions of
`devbox.json`: run the tasks in `devbox shell`, or prefix them with `devbox run --`. The npm dependencies are locked in
`package-lock.json` and installed with `npm ci --ignore-scripts`.

Builds default to `https://velero.addons.projectcapsule.dev/`; set `DOCS_BASE_URL`
to build for another host or subpath. The complete manifests of the guides are the
files of `examples/`: they are applied to a real API server by `task envtest`.
