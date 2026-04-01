# Cluster lifecycle and inspection

cluster: runtime-ready $(KIND) $(KUBECTL) ## Create the multi-node kind cluster
	@if $(KIND) get clusters 2>/dev/null | grep -qx "$(CLUSTER_NAME)"; then \
		echo "Cluster '$(CLUSTER_NAME)' already exists. Run 'make delete' first."; \
		exit 1; \
	fi
	$(CURDIR)/make/kind-create.sh $(KIND) $(CLUSTER_NAME) kind-config.yaml 300s
	@$(MAKE) --no-print-directory status
	@$(MAKE) --no-print-directory etcd-health

delete: $(KIND) ## Delete the kind cluster
	$(KIND) delete cluster --name $(CLUSTER_NAME)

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
	@CP_NODE=$$($(KIND) get nodes --name $(CLUSTER_NAME) | grep control-plane | head -1); \
	$(call run-etcdctl,$$CP_NODE) member list -w table

etcd-members: ## Show etcd endpoint status on all control-plane nodes
	@for node in $$($(KIND) get nodes --name $(CLUSTER_NAME) | grep control-plane); do \
		echo "--- $$node ---"; \
		$(call run-etcdctl,$$node) endpoint status -w table; \
	done

clean: delete ## Alias for delete
