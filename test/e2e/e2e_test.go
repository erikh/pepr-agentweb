//go:build e2e

// Package e2e contains end-to-end tests that run against a real Kubernetes
// cluster (the kind cluster created by `make cluster`). They use the user's
// kubeconfig and require the PromptRequest CRD to be installed.
//
// Run with:
//
//	make test-e2e
//	# or directly:
//	go test -tags=e2e -count=1 -v ./test/e2e/...
//
// Tests degrade gracefully:
//   - if the cluster is unreachable, every test fails fast with a clear message
//   - if the CRD is not installed, tests skip
//   - if the operator Deployment is not running, operator-pickup tests skip
//   - the full pipeline test (which makes real LLM calls) only runs when
//     E2E_FULL_PIPELINE=1 is set
package e2e

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/pepr-io/promptrequest-operator/internal/k8s"
	"github.com/pepr-io/promptrequest-operator/internal/types"
)

const (
	e2eNamespace      = "default"
	operatorName      = "promptrequest-operator"
	pickupTimeout     = 90 * time.Second
	pipelineTimeout   = 5 * time.Minute
	pollInterval      = 2 * time.Second
)

func newClient(t *testing.T) *k8s.Client {
	t.Helper()
	c, err := k8s.NewClient(false)
	if err != nil {
		t.Fatalf("create k8s client (is your kubeconfig set up?): %v", err)
	}
	// Probe the API server so we fail fast with a useful error if the cluster
	// is unreachable, instead of hanging in every individual test.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Kube.Discovery().ServerVersion(); err != nil {
		t.Fatalf("cluster unreachable: %v", err)
	}
	_ = ctx
	return c
}

// requireCRD skips the test if the PromptRequest CRD is not installed.
func requireCRD(t *testing.T, c *k8s.Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.ListPromptRequests(ctx, e2eNamespace); err != nil {
		t.Skipf("PromptRequest CRD not reachable (run `make deploy` first): %v", err)
	}
}

// requireOperator skips the test if the operator Deployment is missing or
// has zero ready replicas.
func requireOperator(t *testing.T, c *k8s.Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dep, err := c.Kube.AppsV1().Deployments(e2eNamespace).Get(ctx, operatorName, metav1.GetOptions{})
	if err != nil {
		t.Skipf("operator Deployment not found (run `make deploy`): %v", err)
	}
	if dep.Status.ReadyReplicas < 1 {
		t.Skipf("operator Deployment has 0 ready replicas (status=%+v)", dep.Status)
	}
}

func uniqueName(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}

// cleanupPR registers a t.Cleanup that deletes the PromptRequest, ignoring
// not-found errors.
func cleanupPR(t *testing.T, c *k8s.Client, name string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.DeletePromptRequest(ctx, e2eNamespace, name); err != nil && !apierrors.IsNotFound(err) {
			t.Logf("cleanup: delete %s: %v", name, err)
		}
	})
}

func TestClusterReachable(t *testing.T) {
	c := newClient(t)
	v, err := c.Kube.Discovery().ServerVersion()
	if err != nil {
		t.Fatalf("ServerVersion: %v", err)
	}
	t.Logf("connected to cluster, server version=%s", v.GitVersion)
}

func TestCRDInstalled(t *testing.T) {
	c := newClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.ListPromptRequests(ctx, e2eNamespace); err != nil {
		t.Fatalf("PromptRequest CRD missing or unreachable: %v", err)
	}
}

func TestCreateGetDelete(t *testing.T) {
	c := newClient(t)
	requireCRD(t, c)

	name := uniqueName("e2e-cgd")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pr, err := c.CreatePromptRequest(ctx, e2eNamespace, name, "test prompt", []string{"claude"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	cleanupPR(t, c, name)

	if pr.Metadata.Name != name {
		t.Errorf("name = %q, want %q", pr.Metadata.Name, name)
	}

	got, err := c.GetPromptRequest(ctx, e2eNamespace, name)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Spec.Prompt != "test prompt" {
		t.Errorf("prompt = %q", got.Spec.Prompt)
	}
	if len(got.Spec.Providers) != 1 || got.Spec.Providers[0] != "claude" {
		t.Errorf("providers = %v", got.Spec.Providers)
	}

	items, err := c.ListPromptRequests(ctx, e2eNamespace)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	found := false
	for _, it := range items {
		if it.Metadata.Name == name {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("created PR %q not in list output", name)
	}

	if err := c.DeletePromptRequest(ctx, e2eNamespace, name); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := c.GetPromptRequest(ctx, e2eNamespace, name); err == nil {
		t.Errorf("expected get-after-delete to fail")
	}
}

// TestOperatorPicksUpRequest verifies that creating a PromptRequest causes
// the operator to spawn a Job and patch status.phase off "Pending". It does
// NOT wait for the runner to finish — that's TestFullPipeline's job.
func TestOperatorPicksUpRequest(t *testing.T) {
	c := newClient(t)
	requireCRD(t, c)
	requireOperator(t, c)

	name := uniqueName("e2e-pickup")
	ctx, cancel := context.WithTimeout(context.Background(), pickupTimeout+10*time.Second)
	defer cancel()

	if _, err := c.CreatePromptRequest(ctx, e2eNamespace, name, "what is 2+2?", []string{"claude"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	cleanupPR(t, c, name)

	deadline := time.Now().Add(pickupTimeout)
	for time.Now().Before(deadline) {
		got, err := c.GetPromptRequest(ctx, e2eNamespace, name)
		if err == nil && got.Status != nil && got.Status.Phase != "" && got.Status.Phase != "Pending" {
			t.Logf("operator picked up %s after ~%s: phase=%s job=%s",
				name, time.Since(deadline.Add(-pickupTimeout)).Round(time.Second),
				got.Status.Phase, got.Status.JobName)
			if got.Status.JobName == "" {
				t.Errorf("expected status.jobName to be set, got empty")
			}
			return
		}
		time.Sleep(pollInterval)
	}
	t.Fatalf("timed out after %s waiting for operator to pick up %s", pickupTimeout, name)
}

// availableProviders inspects the llm-api-keys secret and returns the list of
// providers whose credential is actually usable end-to-end. We deliberately
// require a real ANTHROPIC_API_KEY for claude — the runner currently sends
// CLAUDE_OAUTH_TOKEN as a Bearer to api.anthropic.com, which the public API
// rejects with 401, so an OAuth-only setup cannot complete the pipeline.
func availableProviders(t *testing.T, c *k8s.Client) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	secret, err := c.Kube.CoreV1().Secrets(e2eNamespace).Get(ctx, "llm-api-keys", metav1.GetOptions{})
	if err != nil {
		t.Logf("llm-api-keys secret not found: %v", err)
		return nil
	}
	var out []string
	if len(secret.Data["ANTHROPIC_API_KEY"]) > 0 {
		out = append(out, "claude")
	}
	if len(secret.Data["OPENAI_API_KEY"]) > 0 {
		out = append(out, "openai")
	}
	return out
}

// TestFullPipeline waits for the runner to actually call an LLM and write
// results back. By default it auto-detects available providers from the
// llm-api-keys secret and falls back to the credential-free "fake"
// provider when no real keys are present, so it always exercises the
// CR → operator → Job → runner → status pipeline end-to-end.
//
// Set E2E_PROVIDERS=claude,openai (etc.) to override the provider list,
// e.g. when pointing the openai provider at Ollama via OPENAI_BASE_URL.
func TestFullPipeline(t *testing.T) {
	c := newClient(t)
	requireCRD(t, c)
	requireOperator(t, c)

	var providers []string
	if extra := os.Getenv("E2E_PROVIDERS"); extra != "" {
		providers = splitCSV(extra)
	} else {
		providers = availableProviders(t, c)
	}
	if len(providers) == 0 {
		// No real keys configured — fall back to the fake provider so we
		// still exercise the full pipeline. Requires the runner image to
		// have been built/loaded recently enough to know about "fake".
		providers = []string{"fake"}
		t.Logf("no real API keys in llm-api-keys; using fake provider")
	}
	t.Logf("running full pipeline against providers=%v", providers)

	const promptText = "Reply with the single word OK and nothing else."
	name := uniqueName("e2e-full")
	ctx, cancel := context.WithTimeout(context.Background(), pipelineTimeout+30*time.Second)
	defer cancel()

	if _, err := c.CreatePromptRequest(ctx, e2eNamespace, name, promptText, providers); err != nil {
		t.Fatalf("create: %v", err)
	}
	cleanupPR(t, c, name)

	usingFake := len(providers) == 1 && providers[0] == "fake"

	deadline := time.Now().Add(pipelineTimeout)
	var last types.PromptRequest
	for time.Now().Before(deadline) {
		got, err := c.GetPromptRequest(ctx, e2eNamespace, name)
		if err == nil {
			last = got
			if got.Status != nil {
				switch got.Status.Phase {
				case "Completed":
					if len(got.Status.Results) == 0 {
						t.Fatalf("phase=Completed but no results")
					}
					for _, r := range got.Status.Results {
						if r.Error != "" {
							t.Logf("provider=%s ERROR=%s", r.Provider, r.Error)
						} else {
							t.Logf("provider=%s response=%q", r.Provider, r.Response)
						}
					}
					if usingFake {
						// The fake provider echoes the prompt back with a
						// fixed prefix; use that to assert the response
						// actually flowed through the runner.
						r := got.Status.Results[0]
						if r.Error != "" {
							t.Fatalf("fake provider returned error: %s "+
								"(is the runner image up to date? run `make load-images`)", r.Error)
						}
						want := "FAKE: " + promptText
						if r.Response != want {
							t.Fatalf("fake response = %q, want %q "+
								"(is the runner image up to date? run `make load-images`)",
								r.Response, want)
						}
					}
					return
				case "Failed":
					if usingFake {
						t.Fatalf("phase=Failed with fake provider: %+v "+
							"(the runner image likely predates the fake provider; run `make load-images`)",
							got.Status.Results)
					}
					t.Fatalf("phase=Failed: %+v", got.Status.Results)
				}
			}
		}
		time.Sleep(pollInterval)
	}
	t.Fatalf("timed out after %s waiting for pipeline; last status=%+v", pipelineTimeout, last.Status)
}

func splitCSV(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ',' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
