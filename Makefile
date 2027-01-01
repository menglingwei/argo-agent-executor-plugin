BINARY := agent-executor-plugin
DOCKER_REPO := ghcr.io/menglingwei/agent-executor-plugin
VERSION ?= v0.1.0
KIND_CLUSTER ?= argo-plugin-test
NAMESPACE ?= argo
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

##@ Docker

docker-build: ## Build Docker image
	docker build -t $(IMAGE) .
	docker tag $(IMAGE) $(DOCKER_REPO):latest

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
