# Documentation

Hugo site using the Doks theme, the same layout as the other Project Capsule addons
(`sops-operator`, `resource-permits`). Content lives in `content/docs/`.

From the repository root:

```shell
make docs-serve     # http://localhost:1313
make docs-generate  # regenerate the API reference from the chart CRDs
make docs-check     # API reference drift, then links at root and subpath URLs
make docs-build     # build into dist/docs
```

The tools (Node.js, Hugo extended, crdoc and lychee) are downloaded into `bin/` by
the Makefile, at the versions it pins. The npm dependencies are locked in
`package-lock.json` and installed with `npm ci --ignore-scripts`.

Builds default to `https://velero.addons.projectcapsule.dev/`; set `DOCS_BASE_URL`
to build for another host or subpath. The complete manifests of the guides are the
files of `examples/`: they are applied to a real API server by `make envtest`.
