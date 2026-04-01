# Tool installation

OS   := $(shell uname -s | tr A-Z a-z)
ARCH := $(shell uname -m)
ifeq ($(ARCH),x86_64)
  ARCH := amd64
endif
ifeq ($(ARCH),aarch64)
  ARCH := arm64
endif

$(BIN_DIR):
	mkdir -p $(BIN_DIR)

$(KIND): | $(BIN_DIR)
	curl -fsSL "https://kind.sigs.k8s.io/dl/$(KIND_VERSION)/kind-$(OS)-$(ARCH)" -o $@
	chmod +x $@

$(KUBECTL): | $(BIN_DIR)
	curl -fsSL "https://dl.k8s.io/release/$(KUBECTL_VERSION)/bin/$(OS)/$(ARCH)/kubectl" -o $@
	chmod +x $@

deps: $(KIND) $(KUBECTL) ## Install kind and kubectl
