#!/usr/bin/env bash
# Create a Kind cluster with Podman, working around the DNS issue:
#
# Kind's haproxy LB hostname (CLUSTER-external-load-balancer) is not
# resolvable from inside the kind nodes when using Podman. Podman's
# aardvark-dns only resolves container hostnames from other containers
# on the same network if they were started in the right order, but kind
# nodes use a separate containerd layer that bypasses this.
#
# Fix: inject /etc/hosts entries for the LB into all nodes, and also
# patch the haproxy config to use real IPs (since haproxy also can't
# resolve node hostnames via Docker DNS 127.0.0.11).
#
# On macOS the DNS issue doesn't apply (podman machine provides
# Docker-compatible networking), so we skip the fix.
#
# Usage: kind-create.sh <kind-binary> <cluster-name> <config> <wait>
set -euo pipefail

KIND="$1"; CLUSTER="$2"; CONFIG="$3"; WAIT="$4"
LB="${CLUSTER}-external-load-balancer"

fix_dns_and_lb() {
  # Wait for all containers to be running
  for _ in $(seq 1 120); do
    lb_running=$(podman inspect "$LB" --format '{{.State.Running}}' 2>/dev/null) || { sleep 1; continue; }
    [[ "$lb_running" == "true" ]] || { sleep 1; continue; }

    # Get the LB container's IP
    lb_ip=$(podman inspect "$LB" --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}') || { sleep 1; continue; }
    [[ -n "$lb_ip" ]] || { sleep 1; continue; }

    # Add LB hostname to /etc/hosts on all nodes
    for node in $(podman ps --format '{{.Names}}' | grep "^${CLUSTER}-" | grep -v load-balancer); do
      podman exec "$node" sh -c "echo '${lb_ip} ${LB}' >> /etc/hosts" 2>/dev/null || true
    done
    echo "[fix-dns] Added ${LB} (${lb_ip}) to /etc/hosts on all nodes"

    # Also patch haproxy config to use real IPs (haproxy can't resolve via Docker DNS)
    local lb_pid cfg
    lb_pid=$(podman inspect "$LB" --format '{{.State.Pid}}') || break
    cfg="/proc/${lb_pid}/root/usr/local/etc/haproxy/haproxy.cfg"

    # Wait for kind to write the haproxy config
    for _ in $(seq 1 60); do
      grep -q "resolvers docker" "$cfg" 2>/dev/null && break
      sleep 1
    done

    # Patch haproxy: replace hostnames with IPs
    for node in $(podman ps --format '{{.Names}}' | grep "^${CLUSTER}-control-plane"); do
      local ip
      ip=$(podman inspect "$node" --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}') || continue
      [[ -n "$ip" ]] || continue
      sed -i "s| ${node}:6443| ${ip}:6443|" "$cfg" 2>/dev/null || true
    done
    sed -i 's/ resolvers docker resolve-prefer ipv4//g' "$cfg" 2>/dev/null || true
    sed -i 's/init-addr none/init-addr libc,none/g' "$cfg" 2>/dev/null || true
    podman kill --signal HUP "$LB" >/dev/null 2>&1
    echo "[fix-dns] Patched haproxy with control-plane IPs"

    break
  done
}

if [[ "$(uname -s)" == "Darwin" ]]; then
  exec "$KIND" create cluster --name "$CLUSTER" --config "$CONFIG" --wait "$WAIT"
fi

# Run the DNS/LB fixer in the background
fix_dns_and_lb &
FIXER=$!
trap 'kill $FIXER 2>/dev/null; wait $FIXER 2>/dev/null' EXIT

exec "$KIND" create cluster \
  --name "$CLUSTER" \
  --config "$CONFIG" \
  --wait "$WAIT"
