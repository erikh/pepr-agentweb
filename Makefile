CLUSTER_NAME   ?= pepr-etcd
KIND_VERSION   ?= v0.27.0
KUBECTL_VERSION?= v1.32.3
BIN_DIR        ?= $(HOME)/.local/bin

KIND           := $(BIN_DIR)/kind
KUBECTL        := $(BIN_DIR)/kubectl

export PATH := $(BIN_DIR):$(PATH)
export GODEBUG := http2client=0
unexport DBUS_SESSION_BUS_ADDRESS XDG_RUNTIME_DIR

.PHONY: all cluster delete status etcd-health etcd-members clean deps help runtime-ready

all: cluster ## Create the cluster (default target)

include make/runtime.mk
include make/tools.mk
include make/cluster.mk
include make/app.mk

help: ## Show this help
	@grep -hE '^[a-zA-Z0-9_-]+:.*##' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'
