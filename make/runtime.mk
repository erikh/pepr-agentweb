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

runtime-ready: ## Ensure podman is ready for kind
ifeq ($(UNAME_S),Darwin)
	@if ! podman machine info &>/dev/null || ! podman machine inspect --format '{{.State}}' 2>/dev/null | grep -q running; then \
		echo "==> Starting podman machine..."; \
		podman machine init --now 2>/dev/null || podman machine start; \
	else \
		echo "==> Podman machine is running"; \
	fi
else
	@if [ "$$(id -u)" -ne 0 ]; then \
		echo "ERROR: must run as root (sudo make)" >&2; exit 1; \
	fi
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
