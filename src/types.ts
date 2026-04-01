export const API_GROUP = "pepr.io";
export const API_VERSION = "v1alpha1";
export const PLURAL = "promptrequests";
export const RUNNER_IMAGE = process.env.RUNNER_IMAGE ?? "localhost/promptrequest-runner:dev";
export const LLM_SECRET_NAME = process.env.LLM_SECRET_NAME ?? "llm-api-keys";
export const DEFAULT_NAMESPACE = "default";

export interface PromptRequestSpec {
  prompt: string;
  providers: string[];
}

export interface PromptResult {
  provider: string;
  response?: string;
  error?: string;
}

export interface PromptRequestStatus {
  phase: "Pending" | "Running" | "Completed" | "Failed";
  results?: PromptResult[];
  jobName?: string;
}

export interface PromptRequest {
  apiVersion: string;
  kind: string;
  metadata: { name: string; namespace: string; uid?: string; resourceVersion?: string };
  spec: PromptRequestSpec;
  status?: PromptRequestStatus;
}
