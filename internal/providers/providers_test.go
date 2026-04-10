package providers

import (
	"context"
	"strings"
	"testing"
)

func TestFakeProvider(t *testing.T) {
	ctx := context.Background()
	got, err := callFake(ctx, "hello")
	if err != nil {
		t.Fatalf("callFake: %v", err)
	}
	if !strings.Contains(got, "hello") {
		t.Errorf("expected response to contain prompt, got %q", got)
	}
	if !strings.HasPrefix(got, "FAKE:") {
		t.Errorf("expected FAKE: prefix, got %q", got)
	}
}

func TestRegistryHasFake(t *testing.T) {
	fn, ok := Registry["fake"]
	if !ok {
		t.Fatal("fake provider missing from Registry")
	}
	got, err := fn(context.Background(), "ping")
	if err != nil {
		t.Fatalf("fake via registry: %v", err)
	}
	if got != "FAKE: ping" {
		t.Errorf("got %q, want %q", got, "FAKE: ping")
	}
}
