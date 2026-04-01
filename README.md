# pepr-prompt-operator

A Kubernetes operator that dispatches prompts to multiple LLM providers (Claude, OpenAI) and collects their responses. Prompts are submitted as `PromptRequest` custom resources; the operator spawns a runner Job for each one, and results are written back to the resource's status.

An MCP server is included so that Claude Code (or any MCP client) can submit and query prompts from the cluster.

## Architecture

```
PromptRequest CR ──► Operator (watch loop)
                          │
                          ├─► Runner Job (calls Claude API)
                          └─► Runner Job (calls OpenAI API)
                                   │
                                   └─► patches PromptRequest/status
```

- **Operator** (`cmd/operator/`) -- watches for new `PromptRequest` resources and creates a Kubernetes Job for each one.
- **Runner** (`cmd/runner/`) -- executes inside the Job, calls the requested LLM providers, and patches the result back into the CR status.
- **MCP server** (`src/mcp-server.ts`) -- exposes `submit_prompt`, `get_result`, and `list_prompts` tools over stdio.

## Prerequisites

- Linux with [Podman](https://podman.io/) (rootful)
- Go 1.26+
- `make`, `curl`, `perl`
- Node.js 22+ (for the MCP server only)

The Makefile will download `kind` and `kubectl` automatically.

## Quick start

```bash
# Create the kind cluster (3 control-plane, 2 worker nodes).
# Must run as root because the cluster uses rootful Podman.
sudo make cluster

# Build images, load them into the cluster, and deploy the operator.
sudo make deploy

# Create the LLM API keys secret (reads ~/.claude/.credentials.json
# automatically, or set ANTHROPIC_API_KEY / OPENAI_API_KEY).
sudo make create-secret
```

## Usage

Submit a prompt:

```yaml
apiVersion: pepr.io/v1alpha1
kind: PromptRequest
metadata:
  name: my-prompt
spec:
  prompt: "Explain monads in one sentence."
  providers:
    - claude
    - openai
```

```bash
kubectl apply -f prompt.yaml
kubectl get promptrequests          # short name: pr
kubectl get pr my-prompt -o yaml    # check status.results
```

## MCP server

The MCP server lets Claude Code interact with the cluster:

```bash
npm ci
npm run mcp-server
```

Tools exposed:

| Tool | Description |
|------|-------------|
| `submit_prompt` | Create a PromptRequest in the cluster |
| `get_result` | Get status and results by name |
| `list_prompts` | List all PromptRequests |

## Makefile targets

| Target | Description |
|--------|-------------|
| `cluster` | Create the multi-node kind cluster |
| `delete` | Delete the kind cluster |
| `deploy` | Build images, load into cluster, apply manifests |
| `undeploy` | Remove operator and CRD |
| `create-secret` | Create the `llm-api-keys` secret |
| `build` | Build operator and runner container images |
| `load-images` | Load images into the kind cluster nodes |
| `status` | Show node status |
| `etcd-health` | Show etcd member list |
| `deps` | Install kind and kubectl |

All targets that touch the cluster require `sudo`.

## Supported providers

| Provider | Env var | Model |
|----------|---------|-------|
| `claude` | `ANTHROPIC_API_KEY` or `CLAUDE_OAUTH_TOKEN` | claude-sonnet-4-20250514 |
| `openai` | `OPENAI_API_KEY` | gpt-4o |

## Project structure

```
cmd/
  operator/main.go      Watch loop + Job creation
  runner/main.go        LLM provider calls + status patch
internal/
  types/types.go        CRD types and constants
  k8s/client.go         Kubernetes client helpers
  providers/providers.go  Claude + OpenAI provider functions
src/
  mcp-server.ts         MCP tool definitions (TypeScript)
  types.ts              CRD types for MCP server
  k8s.ts                Kubernetes client for MCP server
make/
  app.mk                Build, image loading, deploy targets
  cluster.mk            Cluster lifecycle
  kind-create.sh        Kind + Podman workarounds
  runtime.mk            Podman/f2fs storage setup
  tools.mk              kind/kubectl download
manifests/
  crd.yaml              PromptRequest CRD
  operator.yaml         RBAC + Deployment
```
