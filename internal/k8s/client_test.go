package k8s

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"

	"github.com/pepr-io/promptrequest-operator/internal/types"
)

// newFakeClient builds a *Client backed by fake dynamic + kube clients with
// the PromptRequest GVR pre-registered.
func newFakeClient() *Client {
	scheme := runtime.NewScheme()
	gvk := schema.GroupVersionKind{Group: types.APIGroup, Version: types.APIVersion, Kind: "PromptRequest"}
	listGVK := schema.GroupVersionKind{Group: types.APIGroup, Version: types.APIVersion, Kind: "PromptRequestList"}
	scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
	scheme.AddKnownTypeWithName(listGVK, &unstructured.UnstructuredList{})

	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{
			types.GVR: "PromptRequestList",
		},
	)
	return &Client{Dynamic: dyn, Kube: kubefake.NewSimpleClientset()}
}

func TestCreatePromptRequest(t *testing.T) {
	c := newFakeClient()
	ctx := context.Background()

	pr, err := c.CreatePromptRequest(ctx, "default", "test-1", "what is 2+2?", []string{"claude", "openai"})
	if err != nil {
		t.Fatalf("CreatePromptRequest: %v", err)
	}
	if pr.Metadata.Name != "test-1" {
		t.Errorf("name = %q, want test-1", pr.Metadata.Name)
	}
	if pr.Metadata.Namespace != "default" {
		t.Errorf("namespace = %q, want default", pr.Metadata.Namespace)
	}
	if pr.Spec.Prompt != "what is 2+2?" {
		t.Errorf("prompt = %q", pr.Spec.Prompt)
	}
	if len(pr.Spec.Providers) != 2 {
		t.Errorf("providers = %v", pr.Spec.Providers)
	}

	got, err := c.GetPromptRequest(ctx, "default", "test-1")
	if err != nil {
		t.Fatalf("GetPromptRequest: %v", err)
	}
	if got.Spec.Prompt != "what is 2+2?" {
		t.Errorf("get returned wrong prompt: %q", got.Spec.Prompt)
	}
}

func TestListPromptRequests(t *testing.T) {
	c := newFakeClient()
	ctx := context.Background()

	for _, tc := range []struct {
		ns, name string
	}{
		{"default", "a"},
		{"default", "b"},
		{"other", "c"},
	} {
		if _, err := c.CreatePromptRequest(ctx, tc.ns, tc.name, "p", []string{"claude"}); err != nil {
			t.Fatalf("seed %s/%s: %v", tc.ns, tc.name, err)
		}
	}

	items, err := c.ListPromptRequests(ctx, "default")
	if err != nil {
		t.Fatalf("ListPromptRequests: %v", err)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items in default ns, got %d", len(items))
	}
}

func TestDeletePromptRequest(t *testing.T) {
	c := newFakeClient()
	ctx := context.Background()
	if _, err := c.CreatePromptRequest(ctx, "default", "p1", "hi", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeletePromptRequest(ctx, "default", "p1"); err != nil {
		t.Fatalf("DeletePromptRequest: %v", err)
	}
	if _, err := c.GetPromptRequest(ctx, "default", "p1"); err == nil {
		t.Fatal("expected get after delete to fail")
	}
}

func TestPatchStatus(t *testing.T) {
	c := newFakeClient()
	ctx := context.Background()
	if _, err := c.CreatePromptRequest(ctx, "default", "p1", "hello", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	err := c.PatchStatus(ctx, "p1", "default", types.PromptRequestStatus{
		Phase:   "Succeeded",
		JobName: "job-1",
		Results: []types.PromptResult{{Provider: "claude", Response: "hi"}},
	})
	if err != nil {
		t.Fatalf("PatchStatus: %v", err)
	}
	got, err := c.GetPromptRequest(ctx, "default", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status == nil || got.Status.Phase != "Succeeded" {
		t.Errorf("expected phase Succeeded, got %+v", got.Status)
	}
	if got.Status.JobName != "job-1" {
		t.Errorf("expected JobName job-1, got %q", got.Status.JobName)
	}
}
