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

CONTROLLER_GEN_VERSION ?= v0.21.0
GOLANGCI_LINT_VERSION  ?= v2.13.2
HELM_VERSION           ?= v4.1.1
KO_VERSION             ?= v0.18.1
YQ_VERSION             ?= v4.44.2
ENVTEST_K8S_VERSION    ?= 1.36.0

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
verify: manifests lint test envtest chart-lint ## Everything CI runs.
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
