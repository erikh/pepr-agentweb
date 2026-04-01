package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"

	"github.com/pepr-io/promptrequest-operator/internal/k8s"
	"github.com/pepr-io/promptrequest-operator/internal/types"
)

func main() {
	client, err := k8s.NewClient(true)
	if err != nil {
		log.Fatal(err)
	}

	ns := os.Getenv("WATCH_NAMESPACE")
	if ns == "" {
		ns = "default"
	}

	seen := map[string]struct{}{}
	ctx := context.Background()

	handle := func(pr types.PromptRequest) {
		phase := ""
		if pr.Status != nil {
			phase = pr.Status.Phase
		}
		if phase != "" && phase != "Pending" {
			return
		}
		if _, ok := seen[pr.Metadata.Name]; ok {
			return
		}
		seen[pr.Metadata.Name] = struct{}{}

		log.Printf("[operator] processing %s", pr.Metadata.Name)
		jobName, err := client.CreateJob(ctx, pr)
		if err != nil {
			log.Printf("[operator] failed to create job for %s: %v", pr.Metadata.Name, err)
			_ = client.PatchStatus(ctx, pr.Metadata.Name, pr.Metadata.Namespace, types.PromptRequestStatus{
				Phase:   "Failed",
				Results: []types.PromptResult{{Provider: "system", Error: err.Error()}},
			})
			return
		}
		err = client.PatchStatus(ctx, pr.Metadata.Name, pr.Metadata.Namespace, types.PromptRequestStatus{
			Phase:   "Running",
			JobName: jobName,
		})
		if err != nil {
			log.Printf("[operator] failed to patch status for %s: %v", pr.Metadata.Name, err)
			return
		}
		log.Printf("[operator] created job %s for %s", jobName, pr.Metadata.Name)
	}

	for {
		items, err := client.ListPromptRequests(ctx, ns)
		if err != nil {
			log.Printf("[operator] list error: %v, retrying in 5s", err)
			time.Sleep(5 * time.Second)
			continue
		}
		for _, pr := range items {
			handle(pr)
		}

		rv := "0"
		log.Printf("[operator] watching namespace=%s", ns)
		w, err := client.WatchPromptRequests(ctx, ns, rv)
		if err != nil {
			log.Printf("[operator] watch error: %v, retrying in 5s", err)
			time.Sleep(5 * time.Second)
			continue
		}

		for event := range w.ResultChan() {
			if event.Type != watch.Added && event.Type != watch.Modified {
				continue
			}
			u, ok := event.Object.(*unstructured.Unstructured)
			if !ok {
				continue
			}
			var pr types.PromptRequest
			data, err := u.MarshalJSON()
			if err != nil {
				continue
			}
			if err := json.Unmarshal(data, &pr); err != nil {
				continue
			}
			handle(pr)
		}

		log.Println("[operator] watch ended, restarting in 5s")
		time.Sleep(5 * time.Second)
	}
}

func init() {
	// Suppress the default log prefix timestamp since k8s pod logs are already timestamped
	log.SetFlags(0)
	_ = fmt.Sprint() // keep fmt import for error formatting
}
