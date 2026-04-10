# Podman runtime setup
#
# Linux:  must run as root (sudo make). Mounts an ext4 backing over
#         /var/lib/containers when the host uses f2fs (cAdvisor compat).
# macOS:  uses podman machine (runs a Linux VM automatically).

CONTAINER_RT := $(shell command -v podman 2>/dev/null)
ifeq ($(CONTAINER_RT),)
  $(error podman not found)
endif

export KIND_EXPERIMENTAL_PROVIDER=podman
UNAME_S := $(shell uname -s)
STORAGE_SIZE := 60G

# escalate-to-sudo: re-exec the current make target under sudo when we are
# not already root. Linux only (macOS uses rootless podman machine).
#
# We deliberately do NOT use 'sudo -E' or '--preserve-env'. Instead we hand
# sudo an explicit allowlist of variables so the elevated invocation sees a
# predictable, minimal environment. ROOT_ESCALATED is a sentinel that
# prevents recursive escalation if sudo somehow lands us back in the same
# state. SUDO_USER is set automatically by sudo and is what targets like
# write-kubeconfig use to find the calling user's $HOME.
ifeq ($(UNAME_S),Linux)
define escalate-to-sudo
@if [ "$$(id -u)" -ne 0 ]; then \
	if [ -n "$$ROOT_ESCALATED" ]; then \
		echo "ERROR: '$@' needs root but escalation already attempted" >&2; exit 1; \
	fi; \
	echo "==> '$@' needs root for rootful podman; re-running under sudo..." >&2; \
	exec sudo \
		ROOT_ESCALATED=1 \
		HOME="$$HOME" \
		PATH="$$PATH" \
		KIND_EXPERIMENTAL_PROVIDER=podman \
		GODEBUG="$(GODEBUG)" \
		BIN_DIR="$(BIN_DIR)" \
		CLUSTER_NAME="$(CLUSTER_NAME)" \
		KUBECONFIG="$$KUBECONFIG" \
		$(MAKE) $@; \
fi
endef
else
define escalate-to-sudo
@:
endef
endif

runtime-ready: ## Ensure podman is ready for kind
ifeq ($(UNAME_S),Darwin)
	@if ! podman machine info &>/dev/null || ! podman machine inspect --format '{{.State}}' 2>/dev/null | grep -q running; then \
		echo "==> Starting podman machine..."; \
		podman machine init --now 2>/dev/null || podman machine start; \
	else \
		echo "==> Podman machine is running"; \
	fi
else
	$(escalate-to-sudo)
	@STORAGE=/var/lib/containers; \
	FSTYPE=$$(df -T "$$STORAGE" 2>/dev/null | tail -1 | awk '{print $$2}'); \
	if [ "$$FSTYPE" = "f2fs" ] && ! mountpoint -q "$$STORAGE"; then \
		IMG="$${STORAGE}-ext4.img"; \
		echo "==> Host uses f2fs — mounting ext4 backing for podman storage..."; \
		if [ ! -f "$$IMG" ]; then \
			truncate -s $(STORAGE_SIZE) "$$IMG"; \
			mkfs.ext4 -q "$$IMG"; \
		fi; \
		systemctl stop podman.socket podman.service 2>/dev/null || true; \
		mount "$$IMG" "$$STORAGE"; \
	fi
	@systemctl start podman.socket 2>/dev/null || true
	@echo "==> Podman is ready"
endif
