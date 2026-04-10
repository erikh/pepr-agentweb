package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	ktypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/pepr-io/promptrequest-operator/internal/types"
)

type Client struct {
	Dynamic dynamic.Interface
	Kube    kubernetes.Interface
}

func NewClient(inCluster bool) (*Client, error) {
	var cfg *rest.Config
	var err error
	if inCluster {
		cfg, err = rest.InClusterConfig()
	} else {
		cfg, err = clientcmd.BuildConfigFromFlags("", clientcmd.RecommendedHomeFile)
	}
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}

	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create dynamic client: %w", err)
	}
	kube, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create kubernetes client: %w", err)
	}
	return &Client{Dynamic: dyn, Kube: kube}, nil
}

func unstructuredToPR(u *unstructured.Unstructured) (types.PromptRequest, error) {
	var pr types.PromptRequest
	data, err := u.MarshalJSON()
	if err != nil {
		return pr, err
	}
	err = json.Unmarshal(data, &pr)
	return pr, err
}

func (c *Client) CreatePromptRequest(ctx context.Context, ns, name, prompt string, providers []string) (types.PromptRequest, error) {
	provs := make([]any, len(providers))
	for i, p := range providers {
		provs[i] = p
	}
	obj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": types.APIGroup + "/" + types.APIVersion,
			"kind":       "PromptRequest",
			"metadata": map[string]any{
				"name":      name,
				"namespace": ns,
			},
			"spec": map[string]any{
				"prompt":    prompt,
				"providers": provs,
			},
		},
	}
	created, err := c.Dynamic.Resource(types.GVR).Namespace(ns).Create(ctx, obj, metav1.CreateOptions{})
	if err != nil {
		return types.PromptRequest{}, err
	}
	return unstructuredToPR(created)
}

func (c *Client) GetPromptRequest(ctx context.Context, ns, name string) (types.PromptRequest, error) {
	got, err := c.Dynamic.Resource(types.GVR).Namespace(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return types.PromptRequest{}, err
	}
	return unstructuredToPR(got)
}

func (c *Client) DeletePromptRequest(ctx context.Context, ns, name string) error {
	return c.Dynamic.Resource(types.GVR).Namespace(ns).Delete(ctx, name, metav1.DeleteOptions{})
}

func (c *Client) ListPromptRequests(ctx context.Context, ns string) ([]types.PromptRequest, error) {
	list, err := c.Dynamic.Resource(types.GVR).Namespace(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	prs := make([]types.PromptRequest, 0, len(list.Items))
	for i := range list.Items {
		pr, err := unstructuredToPR(&list.Items[i])
		if err != nil {
			return nil, err
		}
		prs = append(prs, pr)
	}
	return prs, nil
}

func (c *Client) PatchStatus(ctx context.Context, name, ns string, status types.PromptRequestStatus) error {
	patch, err := json.Marshal(map[string]any{"status": status})
	if err != nil {
		return err
	}
	_, err = c.Dynamic.Resource(types.GVR).Namespace(ns).Patch(
		ctx, name, ktypes.MergePatchType, patch, metav1.PatchOptions{}, "status",
	)
	return err
}

func (c *Client) CreateJob(ctx context.Context, pr types.PromptRequest) (string, error) {
	ns := pr.Metadata.Namespace
	suffix := fmt.Sprintf("%04x", rand.IntN(0x10000))
	nameBase := pr.Metadata.Name
	if len(nameBase) > 40 {
		nameBase = nameBase[:40]
	}
	jobName := fmt.Sprintf("prompt-%s-%s", nameBase, suffix)

	backoffLimit := int32(1)
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: ns,
			Labels:    map[string]string{"pepr.io/promptrequest": pr.Metadata.Name},
		},
		Spec: batchv1.JobSpec{
			BackoffLimit: &backoffLimit,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"pepr.io/promptrequest": pr.Metadata.Name},
				},
				Spec: corev1.PodSpec{
					RestartPolicy:      corev1.RestartPolicyNever,
					ServiceAccountName: "promptrequest-runner",
					Containers: []corev1.Container{{
						Name:  "runner",
						Image: types.RunnerImage(),
						Env: []corev1.EnvVar{
							{Name: "PROMPT_REQUEST_NAME", Value: pr.Metadata.Name},
							{Name: "PROMPT_REQUEST_NAMESPACE", Value: ns},
							{Name: "PROMPT", Value: pr.Spec.Prompt},
							{Name: "PROVIDERS", Value: strings.Join(pr.Spec.Providers, ",")},
						},
						EnvFrom: []corev1.EnvFromSource{{
							SecretRef: &corev1.SecretEnvSource{
								LocalObjectReference: corev1.LocalObjectReference{Name: types.LLMSecretName()},
								Optional:             ptr(true),
							},
						}},
					}},
				},
			},
		},
	}

	if pr.Metadata.UID != "" {
		job.OwnerReferences = []metav1.OwnerReference{{
			APIVersion: types.APIGroup + "/" + types.APIVersion,
			Kind:       "PromptRequest",
			Name:       pr.Metadata.Name,
			UID:        ktypes.UID(pr.Metadata.UID),
		}}
	}

	_, err := c.Kube.BatchV1().Jobs(ns).Create(ctx, job, metav1.CreateOptions{})
	return jobName, err
}

func (c *Client) WatchPromptRequests(ctx context.Context, ns, rv string) (watch.Interface, error) {
	return c.Dynamic.Resource(types.GVR).Namespace(ns).Watch(ctx, metav1.ListOptions{
		ResourceVersion: rv,
	})
}

func ptr[T any](v T) *T { return &v }
