package types

import (
	"os"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	APIGroup   = "pepr.io"
	APIVersion = "v1alpha1"
	Plural     = "promptrequests"
)

var GVR = schema.GroupVersionResource{
	Group:    APIGroup,
	Version:  APIVersion,
	Resource: Plural,
}

func RunnerImage() string {
	if v := os.Getenv("RUNNER_IMAGE"); v != "" {
		return v
	}
	return "localhost/promptrequest-runner:dev"
}

func LLMSecretName() string {
	if v := os.Getenv("LLM_SECRET_NAME"); v != "" {
		return v
	}
	return "llm-api-keys"
}

type PromptRequest struct {
	APIVersion string                `json:"apiVersion"`
	Kind       string                `json:"kind"`
	Metadata   Metadata              `json:"metadata"`
	Spec       PromptRequestSpec     `json:"spec"`
	Status     *PromptRequestStatus  `json:"status,omitempty"`
}

type Metadata struct {
	Name            string `json:"name"`
	Namespace       string `json:"namespace"`
	UID             string `json:"uid,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

type PromptRequestSpec struct {
	Prompt    string   `json:"prompt"`
	Providers []string `json:"providers"`
}

type PromptRequestStatus struct {
	Phase   string         `json:"phase"`
	Results []PromptResult `json:"results,omitempty"`
	JobName string         `json:"jobName,omitempty"`
}

type PromptResult struct {
	Provider string `json:"provider"`
	Response string `json:"response,omitempty"`
	Error    string `json:"error,omitempty"`
}
