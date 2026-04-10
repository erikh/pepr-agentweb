# Application build and deploy targets

.PHONY: build-operator build-runner build-tui build load-images tui test \
        test-e2e e2e-cluster-up e2e-cluster-down \
        deploy-crd deploy-operator deploy undeploy create-secret

E2E_CLUSTER_NAME := promptrequest-e2e
E2E_KUBECONFIG   := $(CURDIR)/.e2e/kubeconfig

build-operator: ## Build operator container image
	$(escalate-to-sudo)
	podman build -f Dockerfile.operator -t promptrequest-operator:dev .

build-runner: ## Build runner container image
	$(escalate-to-sudo)
	podman build -f Dockerfile.runner -t promptrequest-runner:dev .

build-tui: ## Build TUI binary to ./bin/promptrequest-tui
	@mkdir -p bin
	go build -o bin/promptrequest-tui ./cmd/tui

tui: build-tui ## Build and run the TUI against the current kubeconfig
	./bin/promptrequest-tui

test: ## Run Go unit tests
	go test ./...

test-e2e: ## Run e2e tests in a dedicated kind cluster (set KEEP_E2E_CLUSTER=1 to leave it running)
	@set -e; \
	if [ -z "$$KEEP_E2E_CLUSTER" ]; then \
		trap '$(MAKE) --no-print-directory e2e-cluster-down' EXIT INT TERM; \
	fi; \
	$(MAKE) --no-print-directory e2e-cluster-up; \
	echo "==> running e2e tests against $(E2E_CLUSTER_NAME)"; \
	KUBECONFIG=$(E2E_KUBECONFIG) go test -tags=e2e -count=1 -v ./test/e2e/...

# NOTE: this recipe is intentionally a single shell command joined with `\`.
# `$(escalate-to-sudo)` only re-execs the recipe LINE it appears on; if we
# split this into multiple lines, lines after the escalate would run back
# in the user's context and re-trigger sudo/polkit prompts.
e2e-cluster-up: $(KIND) $(KUBECTL) ## Bring up a dedicated kind cluster + operator for e2e tests
	@if [ "$$(id -u)" -ne 0 ] && [ -z "$$ROOT_ESCALATED" ]; then \
		echo "==> '$@' needs root for rootful podman; re-running under sudo..." >&2; \
		exec sudo \
			ROOT_ESCALATED=1 \
			HOME="$$HOME" \
			PATH="$$PATH" \
			KIND_EXPERIMENTAL_PROVIDER=podman \
			GODEBUG="$(GODEBUG)" \
			BIN_DIR="$(BIN_DIR)" \
			$(MAKE) $@; \
	fi; \
	set -e; \
	$(MAKE) --no-print-directory runtime-ready; \
	mkdir -p $(dir $(E2E_KUBECONFIG)); \
	: > $(E2E_KUBECONFIG); \
	export KUBECONFIG=$(E2E_KUBECONFIG); \
	if $(KIND) get clusters 2>/dev/null | grep -qx "$(E2E_CLUSTER_NAME)"; then \
		echo "==> reusing existing e2e cluster $(E2E_CLUSTER_NAME)"; \
	else \
		echo "==> creating e2e cluster $(E2E_CLUSTER_NAME)"; \
		$(CURDIR)/make/kind-create.sh $(KIND) $(E2E_CLUSTER_NAME) kind-config-e2e.yaml 300s; \
	fi; \
	$(KIND) get kubeconfig --name $(E2E_CLUSTER_NAME) 2>/dev/null > $(E2E_KUBECONFIG); \
	TARGET_USER="$${SUDO_USER:-$$USER}"; \
	chown -R "$$TARGET_USER:$$TARGET_USER" $(dir $(E2E_KUBECONFIG)) || true; \
	echo "==> deploying operator to $(E2E_CLUSTER_NAME)"; \
	KUBECONFIG=$(E2E_KUBECONFIG) CLUSTER_NAME=$(E2E_CLUSTER_NAME) $(MAKE) --no-print-directory deploy; \
	echo "==> creating empty llm-api-keys secret (the fake provider does not need credentials)"; \
	KUBECONFIG=$(E2E_KUBECONFIG) $(KUBECTL) create secret generic llm-api-keys \
		--dry-run=client -o yaml | KUBECONFIG=$(E2E_KUBECONFIG) $(KUBECTL) apply -f -; \
	echo "==> waiting for operator deployment to be ready"; \
	KUBECONFIG=$(E2E_KUBECONFIG) $(KUBECTL) wait --for=condition=Available \
		deployment/promptrequest-operator --timeout=120s

e2e-cluster-down: $(KIND) ## Delete the dedicated e2e cluster
	@if [ "$$(id -u)" -ne 0 ] && [ -z "$$ROOT_ESCALATED" ]; then \
		echo "==> '$@' needs root for rootful podman; re-running under sudo..." >&2; \
		exec sudo \
			ROOT_ESCALATED=1 \
			HOME="$$HOME" \
			PATH="$$PATH" \
			KIND_EXPERIMENTAL_PROVIDER=podman \
			GODEBUG="$(GODEBUG)" \
			BIN_DIR="$(BIN_DIR)" \
			$(MAKE) $@; \
	fi; \
	set -e; \
	if $(KIND) get clusters 2>/dev/null | grep -qx "$(E2E_CLUSTER_NAME)"; then \
		echo "==> deleting e2e cluster $(E2E_CLUSTER_NAME)"; \
		$(KIND) delete cluster --name $(E2E_CLUSTER_NAME); \
	fi; \
	rm -f $(E2E_KUBECONFIG)

build: ## Build all container images
	$(escalate-to-sudo)
	@$(MAKE) --no-print-directory build-operator
	@$(MAKE) --no-print-directory build-runner

load-images: ## Load images into kind cluster
	$(escalate-to-sudo)
	@$(MAKE) --no-print-directory build
	@for img in promptrequest-operator:dev promptrequest-runner:dev; do \
		tar=$$(mktemp); \
		podman save "$$img" -o "$$tar"; \
		for node in $$($(KIND) get nodes --name $(CLUSTER_NAME) | grep -v load-balancer); do \
			podman cp "$$tar" "$$node:/tmp/_img.tar"; \
			podman exec "$$node" ctr -n k8s.io images import /tmp/_img.tar; \
			podman exec "$$node" rm /tmp/_img.tar; \
		done; \
		rm -f "$$tar"; \
	done
	@echo "==> Images loaded into all nodes"

deploy-crd: ## Apply the PromptRequest CRD
	$(KUBECTL) apply -f manifests/crd.yaml

deploy-operator: ## Deploy the operator
	$(escalate-to-sudo)
	@$(MAKE) --no-print-directory deploy-crd
	@$(MAKE) --no-print-directory load-images
	$(KUBECTL) apply -f manifests/operator.yaml
	$(KUBECTL) rollout restart deployment/promptrequest-operator 2>/dev/null || true

deploy: ## Deploy everything
	$(escalate-to-sudo)
	@$(MAKE) --no-print-directory deploy-operator

undeploy: ## Remove operator and CRD
	$(KUBECTL) delete -f manifests/operator.yaml --ignore-not-found
	$(KUBECTL) delete -f manifests/crd.yaml --ignore-not-found

create-secret: ## Create LLM API keys secret (auto-reads Claude OAuth token from ~/.claude/)
	@CLAUDE_TOKEN="$${CLAUDE_OAUTH_TOKEN:-}"; \
	if [ -z "$$CLAUDE_TOKEN" ] && [ -z "$$ANTHROPIC_API_KEY" ]; then \
		CREDS="$${HOME}/.claude/.credentials.json"; \
		if [ -f "$$CREDS" ]; then \
			CLAUDE_TOKEN=$$(python3 -c "import json; print(json.load(open('$$CREDS'))['claudeAiOauth']['accessToken'])" 2>/dev/null) || true; \
			if [ -n "$$CLAUDE_TOKEN" ]; then \
				echo "==> Read OAuth token from $$CREDS"; \
			fi; \
		fi; \
	fi; \
	if [ -z "$$CLAUDE_TOKEN" ] && [ -z "$$ANTHROPIC_API_KEY" ] && [ -z "$$OPENAI_API_KEY" ]; then \
		echo "ERROR: no credentials found. Set ANTHROPIC_API_KEY, OPENAI_API_KEY, or have ~/.claude/.credentials.json" >&2; exit 1; \
	fi; \
	$(KUBECTL) create secret generic llm-api-keys \
		--from-literal=ANTHROPIC_API_KEY="$${ANTHROPIC_API_KEY:-}" \
		--from-literal=CLAUDE_OAUTH_TOKEN="$${CLAUDE_TOKEN:-}" \
		--from-literal=OPENAI_API_KEY="$${OPENAI_API_KEY:-}" \
		--dry-run=client -o yaml | $(KUBECTL) apply -f -
