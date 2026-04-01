package main

import (
	"context"
	"log"
	"os"
	"strings"

	"github.com/pepr-io/promptrequest-operator/internal/k8s"
	"github.com/pepr-io/promptrequest-operator/internal/providers"
	"github.com/pepr-io/promptrequest-operator/internal/types"
)

func main() {
	log.SetFlags(0)

	prompt := os.Getenv("PROMPT")
	providerNames := strings.Split(os.Getenv("PROVIDERS"), ",")
	prName := os.Getenv("PROMPT_REQUEST_NAME")
	prNS := os.Getenv("PROMPT_REQUEST_NAMESPACE")

	if prompt == "" || prName == "" || prNS == "" {
		log.Fatal("[runner] PROMPT, PROMPT_REQUEST_NAME, and PROMPT_REQUEST_NAMESPACE are required")
	}

	client, err := k8s.NewClient(true)
	if err != nil {
		log.Fatalf("[runner] k8s client: %v", err)
	}

	ctx := context.Background()
	truncated := prompt
	if len(truncated) > 80 {
		truncated = truncated[:80]
	}
	log.Printf("[runner] prompt=%q providers=%s", truncated, strings.Join(providerNames, ","))

	var results []types.PromptResult
	for _, name := range providerNames {
		fn, ok := providers.Registry[name]
		if !ok {
			results = append(results, types.PromptResult{Provider: name, Error: "unknown provider"})
			continue
		}
		log.Printf("[runner] calling %s...", name)
		resp, err := fn(ctx, prompt)
		if err != nil {
			log.Printf("[runner] %s failed: %v", name, err)
			results = append(results, types.PromptResult{Provider: name, Error: err.Error()})
			continue
		}
		log.Printf("[runner] %s ok (%d chars)", name, len(resp))
		results = append(results, types.PromptResult{Provider: name, Response: resp})
	}

	allFailed := true
	for _, r := range results {
		if r.Error == "" {
			allFailed = false
			break
		}
	}

	phase := "Completed"
	if allFailed {
		phase = "Failed"
	}

	if err := client.PatchStatus(ctx, prName, prNS, types.PromptRequestStatus{
		Phase:   phase,
		Results: results,
	}); err != nil {
		log.Fatalf("[runner] patch status: %v", err)
	}
	log.Printf("[runner] done, phase=%s", phase)
}
