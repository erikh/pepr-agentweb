- all tests must pass for every change
- tests should be created for every change
- claude.md should be appended with all features
- do not force push, ever 
- sign all commits with gpg
- update readme with all user-facing changes

## Features

- Kubernetes operator that watches `PromptRequest` CRs and dispatches them
  to LLM providers (Claude, OpenAI) via per-request runner Jobs
- Runner with a credential-free `fake` provider for tests, plus
  `OPENAI_BASE_URL` / `OPENAI_MODEL` overrides so the OpenAI provider can
  point at any OpenAI-compatible endpoint (Ollama, vLLM, LiteLLM)
- Bubble Tea TUI (`cmd/tui`) for browsing, submitting, and viewing
  `PromptRequest` results — list view with auto-refresh, detail view,
  and a multi-line create form
- MCP server (`src/mcp-server.ts`) exposing `submit_prompt`, `get_result`,
  `list_prompts` to Claude Code and other MCP clients
- Unit tests for the k8s client (against `client-go`'s fake dynamic
  client), the TUI model, and the providers package
- Live end-to-end tests (`make test-e2e`) that spin up a dedicated kind
  cluster (`promptrequest-e2e`), build and load images, deploy the
  operator, run the full CR → operator → Job → runner → status
  pipeline against the `fake` provider, and tear the cluster down — all
  without touching the user's main `~/.kube/config`
- `make rebuild` for a full delete + recreate + redeploy of the main
  cluster, including a `clean-images` step that drops cached images so
  the rebuild is truly from scratch
- `make write-kubeconfig` to re-export the running cluster's kubeconfig
  into the invoking user's `~/.kube/config` (useful when API server port
  has drifted)
- Auto-sudo escalation for Makefile targets that need rootful Podman:
  targets warn the user, then re-exec themselves under `sudo` with an
  explicit env allowlist (no `-E`/`--preserve-env`). Recipes that need
  this are written as single-shell commands so the escalation applies to
  the entire recipe body, not just the first line
