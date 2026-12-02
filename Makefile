# Copyright 2026 Project Capsule Authors
# SPDX-License-Identifier: Apache-2.0

VERSION ?= $(or $(shell git describe --abbrev=0 --tags 2>/dev/null),v0.0.0-dev)

SHELL = /usr/bin/env bash -o pipefail
.SHELLFLAGS = -ec

MODULE               := github.com/projectcapsule/capsule-addon-velero
CHART                := charts/capsule-addon-velero
CONTAINER_REPOSITORY ?= ghcr.io/projectcapsule/capsule-addon-velero
PLUGIN_REPOSITORY    ?= $(CONTAINER_REPOSITORY)-plugin
REGISTRY             ?= ghcr.io
REGISTRY_USERNAME    ?= $(or $(GITHUB_ACTOR),capsule-addon-velero)
LD_FLAGS             ?= -s -w -X $(MODULE)/internal/version.GitTag=$(VERSION)

LOCALBIN ?= $(shell pwd)/bin
$(LOCALBIN):
	mkdir -p $(LOCALBIN)

CONTROLLER_GEN ?= $(LOCALBIN)/controller-gen
GOLANGCI_LINT  ?= $(LOCALBIN)/golangci-lint
HELM           ?= $(LOCALBIN)/helm
KO             ?= $(LOCALBIN)/ko
YQ             ?= $(LOCALBIN)/yq
SETUP_ENVTEST  ?= $(LOCALBIN)/setup-envtest
CRDOC          ?= $(LOCALBIN)/crdoc
HUGO           ?= $(LOCALBIN)/hugo
LYCHEE         ?= $(LOCALBIN)/lychee
NODE_DIR       ?= $(LOCALBIN)/node-$(NODE_VERSION)

CONTROLLER_GEN_VERSION ?= v0.21.0
GOLANGCI_LINT_VERSION  ?= v2.13.2
HELM_VERSION           ?= v4.1.1
KO_VERSION             ?= v0.18.1
YQ_VERSION             ?= v4.44.2
ENVTEST_K8S_VERSION    ?= 1.36.0

CRDOC_VERSION          ?= v0.6.4
HUGO_VERSION           ?= 0.167.0
LYCHEE_VERSION         ?= v0.24.2
NODE_VERSION           ?= v24.21.0

DOCS          := docs
DOCS_BASE_URL ?= https://velero.addons.projectcapsule.dev/
# The npm scripts of the documentation call hugo, and npm needs node: both come from bin/.
DOCS_PATH     := $(NODE_DIR)/bin:$(LOCALBIN):$(PATH)

# Release archives of the documentation tools, for linux on amd64 or arm64.
GOARCH_LINUX := $(if $(filter aarch64 arm64,$(shell uname -m)),arm64,amd64)

help: ## Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

##@ Development

.PHONY: generate
generate: $(CONTROLLER_GEN) ## Generate the deepcopy functions.
	$(CONTROLLER_GEN) object:headerFile=hack/boilerplate.go.txt paths=./api/...

.PHONY: manifests
manifests: generate $(CONTROLLER_GEN) $(YQ) ## Generate the CRDs and the manager ClusterRole of the chart.
	$(CONTROLLER_GEN) crd paths=./api/... output:crd:artifacts:config=$(CHART)/crds
	$(CONTROLLER_GEN) rbac:roleName=capsule-addon-velero paths=./internal/... output:stdout | $(YQ) '.rules' > $(CHART)/controller-gen/clusterrole.yaml

.PHONY: lint
lint: $(GOLANGCI_LINT) ## Lint the code.
	$(GOLANGCI_LINT) run -c .golangci.yml ./...

.PHONY: test
test: ## Run the unit tests.
	go test -race -count=1 ./internal/...

.PHONY: envtest
envtest: $(SETUP_ENVTEST) ## Validate the API against a real API server (CRDs, defaults, CEL rules).
	KUBEBUILDER_ASSETS="$$($(SETUP_ENVTEST) use $(ENVTEST_K8S_VERSION) -p path --bin-dir $(LOCALBIN))" \
	go test -count=1 ./test/envtest/...

.PHONY: chart-lint
chart-lint: $(HELM) ## Lint and render the Helm chart.
	$(HELM) lint $(CHART)
	$(HELM) template capsule-addon-velero $(CHART) --namespace capsule-system > /dev/null

.PHONY: verify
verify: manifests lint test envtest chart-lint docs-check ## Everything CI runs.
	git diff --exit-code -- api $(CHART)

##@ Build

.PHONY: build
build: ## Build the manager, the Velero plugin and the kubectl plugin.
	CGO_ENABLED=0 go build -ldflags="$(LD_FLAGS)" -o $(LOCALBIN)/manager ./cmd/manager
	CGO_ENABLED=0 go build -ldflags="$(LD_FLAGS)" -o $(LOCALBIN)/velero-plugin ./cmd/velero-plugin
	CGO_ENABLED=0 go build -ldflags="$(LD_FLAGS)" -o $(LOCALBIN)/kubectl-capsule_backup ./cmd/kubectl-capsule_backup

# Platforms and per-binary build settings live in .ko.yaml.
KO_BUILD = LD_FLAGS="$(LD_FLAGS)" $(KO) build --bare --tags=$(VERSION)

.PHONY: image
image: $(KO) ## Build the manager image locally.
	KO_DOCKER_REPO=$(CONTAINER_REPOSITORY) $(KO_BUILD) ./cmd/manager --local=true

.PHONY: plugin-image
plugin-image: $(KO) ## Build the Velero plugin image locally.
	KO_DOCKER_REPO=$(PLUGIN_REPOSITORY) $(KO_BUILD) ./cmd/velero-plugin --local=true

.PHONY: push
push: push-manager push-plugin ## Push the manager and plugin images.

# The release workflow sets REGISTRY_PASSWORD: ko logs in, writing the Docker config cosign reads afterwards
# to sign the image and attach its SBOM. Without it, e.g. locally, the existing Docker login is used.
.PHONY: ko-login
ko-login: $(KO)
	if [ -n "$$REGISTRY_PASSWORD" ]; then \
		printf '%s' "$$REGISTRY_PASSWORD" | $(KO) login $(REGISTRY) --username $(REGISTRY_USERNAME) --password-stdin >&2; \
	fi

.PHONY: push-manager
push-manager: $(KO) ko-login ## Push the manager image, printing its reference.
	KO_DOCKER_REPO=$(CONTAINER_REPOSITORY) $(KO_BUILD) ./cmd/manager --push=true

.PHONY: push-plugin
push-plugin: $(KO) ko-login ## Push the Velero plugin image, printing its reference.
	KO_DOCKER_REPO=$(PLUGIN_REPOSITORY) $(KO_BUILD) ./cmd/velero-plugin --push=true

# The release workflow signs the image reference ko prints: keep stdout free of anything else.
.SILENT: $(LOCALBIN) $(KO) ko-login push-manager push-plugin

.PHONY: chart
chart: $(HELM) $(YQ) ## Package the Helm chart for the current version.
	$(YQ) -i ".appVersion = \"$(VERSION)\" | .version = (.appVersion | sub(\"^v\"; \"\"))" $(CHART)/Chart.yaml
	$(HELM) package $(CHART) --destination ./dist

##@ Documentation

.PHONY: docs-install
docs-install: $(NODE_DIR) ## Install the locked Doks theme and asset dependencies.
	cd $(DOCS) && PATH="$(DOCS_PATH)" npm ci --ignore-scripts --no-audit --no-fund

.PHONY: docs-generate
docs-generate: $(CRDOC) ## Generate the API reference of the documentation from the chart CRDs.
	$(CRDOC) --resources $(CHART)/crds --template frontmatter.tmpl --toc $(DOCS)/api-reference.yaml --output $(DOCS)/content/docs/reference/api.md

.PHONY: docs-build
docs-build: docs-install docs-generate $(HUGO) ## Build the documentation into dist/docs.
	cd $(DOCS) && PATH="$(DOCS_PATH)" npm run build -- --baseURL "$(DOCS_BASE_URL)"

.PHONY: docs-serve
docs-serve: docs-install docs-generate $(HUGO) ## Preview the documentation at http://localhost:1313 with live reload.
	cd $(DOCS) && PATH="$(DOCS_PATH)" npm run dev -- --baseURL http://localhost:1313/

# Builds the site at the root of a host and under a subpath (GitHub Pages of the repository),
# then checks every internal link and fragment offline.
.PHONY: docs-check
docs-check: docs-install $(CRDOC) $(HUGO) $(LYCHEE) ## Check the API reference for drift, and the links at root and subpath URLs.
	reference="$$(mktemp)"; trap 'rm -f "$$reference"' EXIT; \
	$(CRDOC) --resources $(CHART)/crds --template frontmatter.tmpl --toc $(DOCS)/api-reference.yaml --output "$$reference"; \
	diff -u $(DOCS)/content/docs/reference/api.md "$$reference" || { echo 'API reference is stale: run make docs-generate.' >&2; exit 1; }
	scratch="$$(mktemp -d)"; trap 'rm -rf "$$scratch"' EXIT; \
	for prefix in '' capsule-addon-velero; do \
		site="$$scratch/$${prefix:-root}"; \
		(cd $(DOCS) && PATH="$(DOCS_PATH)" npm run build -- --baseURL "https://projectcapsule.github.io/$${prefix:+$$prefix/}" --destination "$$site/$$prefix") || exit 1; \
		$(LYCHEE) --offline --include-fragments --index-files index.html --no-progress --root-dir "$$site" \
			--remap "^https://projectcapsule[.]github[.]io/(.*) file://$$site/\$$1" "$$site/$$prefix/**/*.html" || exit 1; \
	done

##@ Tools

$(CONTROLLER_GEN): $(LOCALBIN)
	test -s $@ || GOBIN=$(LOCALBIN) go install sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)

$(GOLANGCI_LINT): $(LOCALBIN)
	test -s $@ || GOBIN=$(LOCALBIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(HELM): $(LOCALBIN)
	test -s $@ || GOBIN=$(LOCALBIN) go install helm.sh/helm/v4/cmd/helm@$(HELM_VERSION)

$(KO): $(LOCALBIN)
	test -s $@ || GOBIN=$(LOCALBIN) go install github.com/google/ko@$(KO_VERSION)

$(YQ): $(LOCALBIN)
	test -s $@ || GOBIN=$(LOCALBIN) go install github.com/mikefarah/yq/v4@$(YQ_VERSION)

$(SETUP_ENVTEST): $(LOCALBIN)
	test -s $@ || GOBIN=$(LOCALBIN) go install sigs.k8s.io/controller-runtime/tools/setup-envtest@latest

$(CRDOC): $(LOCALBIN)
	test -s $@ || GOBIN=$(LOCALBIN) go install fybrik.io/crdoc@$(CRDOC_VERSION)

# The archives below are checked against the checksums published with the release.
$(HUGO): $(LOCALBIN)
	test -s $@ || { \
		archive=hugo_extended_$(HUGO_VERSION)_linux-$(GOARCH_LINUX).tar.gz; \
		base=https://github.com/gohugoio/hugo/releases/download/v$(HUGO_VERSION); \
		tmp="$$(mktemp -d)"; trap 'rm -rf "$$tmp"' EXIT; \
		curl -fsSL --output-dir "$$tmp" -O "$$base/$$archive" -O "$$base/hugo_$(HUGO_VERSION)_checksums.txt" && \
		(cd "$$tmp" && grep " $$archive$$" hugo_$(HUGO_VERSION)_checksums.txt | sha256sum -c - >&2) && \
		tar -xzf "$$tmp/$$archive" -C $(LOCALBIN) hugo; \
	}

$(LYCHEE): $(LOCALBIN)
	test -s $@ || { \
		archive=lychee-$(if $(filter arm64,$(GOARCH_LINUX)),aarch64,x86_64)-unknown-linux-gnu.tar.gz; \
		base=https://github.com/lycheeverse/lychee/releases/download/lychee-$(LYCHEE_VERSION); \
		tmp="$$(mktemp -d)"; trap 'rm -rf "$$tmp"' EXIT; \
		curl -fsSL --output-dir "$$tmp" -O "$$base/$$archive" -O "$$base/$$archive.sha256" && \
		(cd "$$tmp" && sha256sum -c "$$archive.sha256" >&2) && \
		tar -xzf "$$tmp/$$archive" -C $(LOCALBIN) --strip-components=1 --wildcards '*/lychee'; \
	}

$(NODE_DIR): $(LOCALBIN)
	test -d $@ || { \
		archive=node-$(NODE_VERSION)-linux-$(if $(filter arm64,$(GOARCH_LINUX)),arm64,x64).tar.xz; \
		base=https://nodejs.org/dist/$(NODE_VERSION); \
		tmp="$$(mktemp -d)"; trap 'rm -rf "$$tmp"' EXIT; \
		curl -fsSL --output-dir "$$tmp" -O "$$base/$$archive" -O "$$base/SHASUMS256.txt" && \
		(cd "$$tmp" && grep " $$archive$$" SHASUMS256.txt | sha256sum -c - >&2) && \
		mkdir $@ && tar -xJf "$$tmp/$$archive" -C $@ --strip-components=1; \
	}
