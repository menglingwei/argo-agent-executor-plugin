BINARY := agent-executor-plugin
DOCKER_REPO := ghcr.io/agentinfralabs/agent-executor-plugin
VERSION ?= v0.3.1
KIND_CLUSTER ?= argo-plugin-test
NAMESPACE ?= argo
PLATFORMS ?= linux/amd64,linux/arm64
REVISION ?= $(shell git rev-parse HEAD)
IMAGE := $(DOCKER_REPO):$(VERSION)

.DEFAULT_GOAL := help

.PHONY: help build test clean lint vet fmt tidy \
        docker-build docker-push docker-build-push \
        kind-load kind-build \
        plugin-configmap plugin-install plugin-deploy

##@ Development

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2}'

build: ## Build binary locally
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/$(BINARY) ./cmd/$(BINARY)

test: ## Run all tests with race detector
	go test -race -count=1 ./...

test-short: ## Run tests skipping slow ones
	go test -short -count=1 ./...

clean: ## Remove build artifacts
	rm -rf bin/

fmt: ## Format Go code
	go fmt ./...

vet: ## Run Go vet
	go vet ./...

lint: fmt vet ## Run all static checks

tidy: ## Tidy and verify go modules
	go mod tidy
	go mod verify

.PHONY: notices
notices: ## Regenerate third-party notices using Python 3 and the Go module cache
	python3 hack/notices.py

##@ Docker

# Keep the build context limited to the module and its vendored dependencies.
define build_image
	set -e; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
		go mod vendor -o "$$tmp/vendor"; \
		cp -R cmd internal Dockerfile go.mod go.sum LICENSE NOTICE THIRD_PARTY_NOTICES.txt licenses "$$tmp"; \
		docker buildx build --build-arg VERSION=$(VERSION) --build-arg REVISION=$(REVISION) \
			-t $(IMAGE) $(1) "$$tmp"
endef

docker-build: ## Build and load the native image
	$(call build_image,--load)
	docker tag $(IMAGE) $(DOCKER_REPO):latest

.PHONY: docker-multi docker-release
docker-multi: ## Load both platforms into a local containerd image store
	$(call build_image,--platform $(PLATFORMS) --load)

docker-release: ## Publish a multi-platform version and commit tag to the registry
	$(call build_image,--platform $(PLATFORMS) --push -t $(DOCKER_REPO):sha-$(shell git rev-parse --short=7 HEAD) $(EXTRA_TAGS))

docker-push: ## Push Docker image to registry
	docker push $(IMAGE)
	docker push $(DOCKER_REPO):latest

docker-build-push: docker-build docker-push ## Build and push Docker image

##@ Kind (local dev)

kind-build: docker-build kind-load ## Build image and load into Kind cluster

kind-load: ## Load Docker image into Kind cluster
	kind load docker-image $(IMAGE) --name $(KIND_CLUSTER)

##@ Kubernetes (ExecutorPlugin)

plugin-configmap: ## Generate ExecutorPlugin ConfigMap from examples/plugin.yaml
	cd examples && argo executor-plugin build .

plugin-install: plugin-configmap ## Install ExecutorPlugin ConfigMap to cluster
	sed 's|^    image: .*|    image: $(IMAGE)|' examples/agent-executor-plugin-configmap.yaml | kubectl -n $(NAMESPACE) apply -f -

plugin-deploy: kind-build plugin-install ## Build, load, and deploy plugin to Kind
	kubectl -n $(NAMESPACE) rollout restart deploy/argo-workflows-workflow-controller
	@echo "Waiting for controller restart..."
	kubectl -n $(NAMESPACE) rollout status deploy/argo-workflows-workflow-controller --timeout=60s
	@sleep 2
	@echo "Checking plugin discovery..."
	kubectl -n $(NAMESPACE) logs deploy/argo-workflows-workflow-controller | grep "Executor plugin added" || echo "Not found yet — check controller logs"

.PHONY: kind-test kind-limits-test
kind-test: ## Run the live LLM, streaming and Eino Workflow (requires MODEL, consumes quota)
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/test.sh

kind-limits-test: ## Check expected deadline and turn failures via a live Workflow (requires MODEL)
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/limits.sh

.PHONY: kind-examples-test
kind-examples-test: ## Verify all examples via live Argo Workflows on Kind (requires MODEL)
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/examples.sh

.PHONY: kind-eino-test
kind-eino-test: ## Verify the four-stage Eino pipeline on Kind with a live model
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/eino.sh

.PHONY: kind-policy-test
kind-policy-test: ## Test temporary deployment limits and Workflow overrides on dedicated Kind (requires MODEL)
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/policy.sh

.PHONY: kind-image-test
kind-image-test: ## Verify image and text requests through a live multimodal MODEL on Kind
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/image.sh

.PHONY: kind-prompt-test
kind-prompt-test: ## Verify system and user instructions with live LLM and Eino Workflows
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/prompts.sh

.PHONY: kind-regression
kind-regression: ## Run all live suites on dedicated Kind (requires MODEL and VISION_MODEL)
	@test -n "$(MODEL)" && test -n "$(VISION_MODEL)" || { echo "Set MODEL and VISION_MODEL"; exit 1; }
	$(MAKE) kind-examples-test
	$(MAKE) kind-prompt-test
	$(MAKE) kind-image-test MODEL="$(VISION_MODEL)"
	$(MAKE) kind-policy-test

.PHONY: kind-truncation-test
kind-truncation-test: ## Check a one-token completion fails on a live model reporting length
	KIND_CLUSTER=$(KIND_CLUSTER) NAMESPACE=$(NAMESPACE) bash testdata/kind/truncation.sh
