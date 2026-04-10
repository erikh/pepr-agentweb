# Cluster lifecycle and inspection

.PHONY: cluster delete rebuild clean-images write-kubeconfig

cluster: $(KIND) $(KUBECTL) ## Create the multi-node kind cluster
	$(escalate-to-sudo)
	@$(MAKE) --no-print-directory runtime-ready
	@if $(KIND) get clusters 2>/dev/null | grep -qx "$(CLUSTER_NAME)"; then \
		echo "Cluster '$(CLUSTER_NAME)' already exists. Run 'make delete' first."; \
		exit 1; \
	fi
	$(CURDIR)/make/kind-create.sh $(KIND) $(CLUSTER_NAME) kind-config.yaml 300s
	@$(MAKE) --no-print-directory write-kubeconfig
	@$(MAKE) --no-print-directory status
	@$(MAKE) --no-print-directory etcd-health

# write-kubeconfig exports the freshly-created cluster's kubeconfig into the
# invoking user's ~/.kube/config. When invoked via sudo we resolve $SUDO_USER
# so the file ends up under the real user's home, owned by them, instead of
# /root/.kube/config. Existing contexts are merged (kind export kubeconfig
# uses kubectl-style merge semantics).
write-kubeconfig: $(KIND) ## Export the cluster's kubeconfig to the invoking user's ~/.kube/config
	$(escalate-to-sudo)
	@TARGET_USER="$${SUDO_USER:-$$USER}"; \
	TARGET_HOME=$$(getent passwd "$$TARGET_USER" | cut -d: -f6); \
	if [ -z "$$TARGET_HOME" ]; then \
		echo "ERROR: cannot resolve home dir for user '$$TARGET_USER'" >&2; exit 1; \
	fi; \
	mkdir -p "$$TARGET_HOME/.kube"; \
	KUBECONFIG="$$TARGET_HOME/.kube/config" $(KIND) export kubeconfig --name $(CLUSTER_NAME); \
	chown -R "$$TARGET_USER:$$TARGET_USER" "$$TARGET_HOME/.kube"; \
	echo "==> wrote kubeconfig to $$TARGET_HOME/.kube/config (context: kind-$(CLUSTER_NAME))"

delete: $(KIND) ## Delete the kind cluster
	$(escalate-to-sudo)
	$(KIND) delete cluster --name $(CLUSTER_NAME)

clean-images: ## Remove locally-built operator and runner images so the next build is fresh
	$(escalate-to-sudo)
	@for img in promptrequest-operator:dev promptrequest-runner:dev; do \
		if $(CONTAINER_RT) image exists "$$img"; then \
			echo "==> removing $$img"; \
			$(CONTAINER_RT) rmi -f "$$img" >/dev/null; \
		fi; \
	done

rebuild: ## Full rebuild: delete cluster, drop cached images, recreate, redeploy, recreate secret
	$(escalate-to-sudo)
	@echo "==> rebuild: tearing down existing cluster (if any)"
	@if $(KIND) get clusters 2>/dev/null | grep -qx "$(CLUSTER_NAME)"; then \
		$(MAKE) --no-print-directory delete; \
	fi
	@echo "==> rebuild: dropping cached container images"
	@$(MAKE) --no-print-directory clean-images
	@echo "==> rebuild: creating cluster"
	@$(MAKE) --no-print-directory cluster
	@echo "==> rebuild: building images and deploying operator"
	@$(MAKE) --no-print-directory deploy
	@echo "==> rebuild: creating LLM API secret"
	@$(MAKE) --no-print-directory create-secret
	@echo "==> rebuild: complete"

status: $(KUBECTL) ## Show node status
	$(KUBECTL) get nodes -o wide

# etcdctl lives inside the etcd container, not the node
define run-etcdctl
$(CONTAINER_RT) exec $1 crictl --runtime-endpoint unix:///run/containerd/containerd.sock \
	exec $$($(CONTAINER_RT) exec $1 crictl --runtime-endpoint unix:///run/containerd/containerd.sock ps -q --name etcd) \
	etcdctl --endpoints=https://127.0.0.1:2379 \
	--cacert=/etc/kubernetes/pki/etcd/ca.crt \
	--cert=/etc/kubernetes/pki/etcd/server.crt \
	--key=/etc/kubernetes/pki/etcd/server.key
endef

etcd-health: ## Show etcd member list
	$(escalate-to-sudo)
	@CP_NODE=$$($(KIND) get nodes --name $(CLUSTER_NAME) | grep control-plane | head -1); \
	$(call run-etcdctl,$$CP_NODE) member list -w table

etcd-members: ## Show etcd endpoint status on all control-plane nodes
	$(escalate-to-sudo)
	@for node in $$($(KIND) get nodes --name $(CLUSTER_NAME) | grep control-plane); do \
		echo "--- $$node ---"; \
		$(call run-etcdctl,$$node) endpoint status -w table; \
	done

clean: delete ## Alias for delete
