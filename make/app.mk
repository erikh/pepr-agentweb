# Application build and deploy targets

.PHONY: npm-install build-operator build-runner build load-images \
        deploy-crd deploy-operator deploy undeploy create-secret

npm-install: ## Install npm dependencies
	npm ci

build-operator: ## Build operator container image
	podman build -f Dockerfile.operator -t promptrequest-operator:dev .

build-runner: ## Build runner container image
	podman build -f Dockerfile.runner -t promptrequest-runner:dev .

build: build-operator build-runner ## Build all container images

load-images: build ## Load images into kind cluster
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

deploy-operator: deploy-crd load-images ## Deploy the operator
	$(KUBECTL) apply -f manifests/operator.yaml
	$(KUBECTL) rollout restart deployment/promptrequest-operator 2>/dev/null || true

deploy: deploy-operator ## Deploy everything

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
