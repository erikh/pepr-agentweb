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

On Linux, the cluster runs under rootful Podman. You can run these as your
normal user — anything that needs root will warn and re-run itself under
`sudo` automatically.

```bash
# Create the kind cluster (3 control-plane, 2 worker nodes) and write the
# kubeconfig into your ~/.kube/config.
make cluster

# Build images, load them into the cluster, and deploy the operator.
make deploy

# Create the LLM API keys secret (reads ~/.claude/.credentials.json
# automatically, or set ANTHROPIC_API_KEY / OPENAI_API_KEY).
make create-secret
```

Or do all of the above in one shot with `make rebuild`, which also tears
down any existing cluster and drops cached images first.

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

## TUI

A terminal UI is included for browsing and submitting `PromptRequest`s
interactively. It talks directly to the Kubernetes API using your current
kubeconfig (the operator does not need to be reachable from your host — only
the API server does).

```bash
make tui                       # build and run
./bin/promptrequest-tui --namespace default
```

Keys:

- `n` — new prompt (textarea + provider checkboxes)
- `enter` — view details and per-provider results
- `r` — refresh now (the list also auto-refreshes every 3s)
- `j`/`k` — navigate the list
- `tab` / `space` — cycle form fields / toggle a provider
- `ctrl+s` — submit the form
- `esc` / `q` — back / quit

## Testing

There are two layers of tests.

**Unit tests** (`make test`) — fast, hermetic, no cluster required. Run on
every change:

```bash
make test
```

They cover the k8s client (against `client-go`'s fake dynamic client) and
the TUI's model logic / state transitions.

**End-to-end tests** (`make test-e2e`) — `make test-e2e` is fully
self-contained: it spins up a dedicated kind cluster
(`promptrequest-e2e`), builds and loads the operator/runner images,
deploys the CRD + operator, runs the tests against it, and tears the
cluster down on the way out. Your existing cluster (if any) and your
`~/.kube/config` are not touched — the e2e kubeconfig lives in
`.e2e/kubeconfig` and is removed at the end.

```bash
make test-e2e                    # build → test → tear down
KEEP_E2E_CLUSTER=1 make test-e2e # leave the cluster running for debugging
```

If you keep the cluster around with `KEEP_E2E_CLUSTER=1`, you can
inspect or re-run individual tests against it:

```bash
KUBECONFIG=.e2e/kubeconfig kubectl get pods -A
KUBECONFIG=.e2e/kubeconfig go test -tags=e2e -v -run TestFullPipeline ./test/e2e/...
make e2e-cluster-down            # delete it manually when done
```

The e2e suite verifies:

- the API server is reachable
- the `PromptRequest` CRD is installed
- a CR can be created, fetched, listed, and deleted via the dynamic client
- creating a CR causes the operator to spawn a Job and patch
  `status.phase` away from `Pending` (within 90s)
- the runner actually executes a provider call and writes results back to
  `status.results`, with the response asserted to match expected output

#### How `TestFullPipeline` chooses a provider

To make `make test-e2e` work without any API keys, the runner ships a
built-in `fake` provider that just echoes the prompt back with a `FAKE:`
prefix. The full pipeline test picks providers in this order:

1. If `E2E_PROVIDERS` is set, use that list verbatim.
2. Otherwise, inspect the `llm-api-keys` secret and use any providers
   whose credentials are usable end-to-end (currently
   `ANTHROPIC_API_KEY` → `claude`, `OPENAI_API_KEY` → `openai`).
3. If neither is available, fall back to `[fake]`.

So `make test-e2e` always runs the entire pipeline — no skips, no API
keys required, everything verified locally.

> **Note:** the runner sends `ANTHROPIC_API_KEY` as `x-api-key` against
> the public Anthropic API. Claude Code OAuth tokens (from
> `~/.claude/.credentials.json`) are not accepted there, so the `claude`
> provider is only exercised when a real `ANTHROPIC_API_KEY` is set in
> your environment before running `make create-secret`.

#### Testing against Ollama (or any OpenAI-compatible endpoint)

The `openai` provider honours `OPENAI_BASE_URL`, so you can point it at
[Ollama](https://ollama.com), vLLM, LiteLLM, or any other server speaking
the OpenAI Chat Completions protocol — no real OpenAI key needed.

For example, with Ollama running on the host:

```bash
ollama pull llama3.2
ollama serve   # listens on http://localhost:11434

# Tell the runner to talk to Ollama (kind nodes can reach the host via
# the gateway IP — 10.89.x.1 with rootful podman, or use a Service if
# you'd rather run Ollama in-cluster).
OLLAMA_HOST=http://10.89.5.1:11434/v1
kubectl create secret generic llm-api-keys \
  --from-literal=OPENAI_API_KEY=ollama \
  --from-literal=OPENAI_BASE_URL=$OLLAMA_HOST \
  --dry-run=client -o yaml | kubectl apply -f -

# Use a model Ollama actually has, then run the test:
E2E_PROVIDERS=openai OPENAI_MODEL=llama3.2 make test-e2e
```

The runner's `OPENAI_MODEL` env var overrides the default `gpt-4o`, so
you can point it at whatever model you've pulled.

#### Other knobs

E2E tests degrade gracefully: if the CRD or operator deployment is
missing, the relevant tests skip with a clear message instead of
hanging. After changing any code in `internal/providers` or `cmd/runner`
you must rebuild + reload the runner image so the cluster picks up the
change:

```bash
make load-images   # rebuilds operator and runner, loads into kind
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

Run `make help` for the full list of targets with one-line descriptions:

```bash
make help
```

The targets are organised roughly as follows. On Linux, targets that touch
rootful Podman / kind (anything that builds, loads, creates, or destroys
containers) automatically re-run themselves under `sudo` after warning you,
so you can invoke them as your normal user. The escalation passes an
explicit env allowlist (`HOME`, `PATH`, `KIND_EXPERIMENTAL_PROVIDER`,
`GODEBUG`, `BIN_DIR`, `CLUSTER_NAME`) — `sudo -E` is not used.

**Cluster lifecycle**

| Target | Description |
|--------|-------------|
| `cluster` | Create the multi-node kind cluster and write the kubeconfig to your `~/.kube/config` |
| `delete` (alias `clean`) | Delete the kind cluster |
| `rebuild` | Full rebuild: delete cluster, drop cached images, recreate, redeploy, recreate secret |
| `write-kubeconfig` | Re-export the running cluster's kubeconfig into your `~/.kube/config` (useful when API server port has drifted) |

**Build & deploy**

| Target | Description |
|--------|-------------|
| `build` | Build operator and runner container images |
| `build-operator` / `build-runner` | Build a single image |
| `build-tui` | Build the TUI binary to `./bin/promptrequest-tui` |
| `clean-images` | Remove the locally-built operator and runner images so the next build is fresh |
| `load-images` | Load images into the kind cluster nodes |
| `deploy` | Build images, load into cluster, apply CRD + operator manifest |
| `deploy-crd` / `deploy-operator` | Apply just the CRD or just the operator manifest |
| `undeploy` | Remove the operator and CRD |
| `create-secret` | Create the `llm-api-keys` secret (auto-reads `~/.claude/.credentials.json`) |

**Run & inspect**

| Target | Description |
|--------|-------------|
| `tui` | Build and run the TUI against the current kubeconfig |
| `test` | Run Go unit tests |
| `test-e2e` | Spin up a dedicated kind cluster, run e2e tests against it, tear down |
| `e2e-cluster-up` | Just bring up the dedicated e2e cluster (no test run, no teardown) |
| `e2e-cluster-down` | Delete the dedicated e2e cluster |
| `status` | Show node status |
| `etcd-health` | Show the etcd member list |
| `etcd-members` | Show etcd endpoint status on all control-plane nodes |

**Setup helpers**

| Target | Description |
|--------|-------------|
| `deps` | Install `kind` and `kubectl` into `$BIN_DIR` |
| `runtime-ready` | Ensure podman is ready for kind (mounts ext4 backing on f2fs hosts) |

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
