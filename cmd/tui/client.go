package main

import (
	"context"

	"github.com/pepr-io/promptrequest-operator/internal/k8s"
	"github.com/pepr-io/promptrequest-operator/internal/types"
)

// Client is the subset of the Kubernetes API the TUI needs.
// Defined as an interface so tests can substitute a fake.
type Client interface {
	List(ctx context.Context, ns string) ([]types.PromptRequest, error)
	Get(ctx context.Context, ns, name string) (types.PromptRequest, error)
	Create(ctx context.Context, ns, name, prompt string, providers []string) (types.PromptRequest, error)
}

// k8sAdapter wraps the real *k8s.Client to satisfy Client.
type k8sAdapter struct{ c *k8s.Client }

func newK8sAdapter(c *k8s.Client) Client { return &k8sAdapter{c: c} }

func (a *k8sAdapter) List(ctx context.Context, ns string) ([]types.PromptRequest, error) {
	return a.c.ListPromptRequests(ctx, ns)
}

func (a *k8sAdapter) Get(ctx context.Context, ns, name string) (types.PromptRequest, error) {
	return a.c.GetPromptRequest(ctx, ns, name)
}

func (a *k8sAdapter) Create(ctx context.Context, ns, name, prompt string, providers []string) (types.PromptRequest, error) {
	return a.c.CreatePromptRequest(ctx, ns, name, prompt, providers)
}
