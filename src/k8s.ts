import https from "node:https";
import * as k8s from "@kubernetes/client-node";
import {
  API_GROUP,
  API_VERSION,
  PLURAL,
  RUNNER_IMAGE,
  LLM_SECRET_NAME,
  DEFAULT_NAMESPACE,
  type PromptRequest,
  type PromptRequestSpec,
  type PromptRequestStatus,
} from "./types.js";

let kc: k8s.KubeConfig;
let customApi: k8s.CustomObjectsApi;
let batchApi: k8s.BatchV1Api;
let objectApi: k8s.KubernetesObjectApi;

export function loadConfig(inCluster = false) {
  kc = new k8s.KubeConfig();
  if (inCluster) {
    kc.loadFromCluster();
  } else {
    kc.loadFromDefault();
  }
  customApi = kc.makeApiClient(k8s.CustomObjectsApi);
  batchApi = kc.makeApiClient(k8s.BatchV1Api);
  objectApi = k8s.KubernetesObjectApi.makeApiClient(kc);
}

export async function createPromptRequest(
  spec: PromptRequestSpec,
  namespace = DEFAULT_NAMESPACE,
): Promise<PromptRequest> {
  const name = `prompt-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  const body = {
    apiVersion: `${API_GROUP}/${API_VERSION}`,
    kind: "PromptRequest",
    metadata: { name, namespace },
    spec,
    status: { phase: "Pending" },
  };
  const res = await customApi.createNamespacedCustomObject({
    group: API_GROUP,
    version: API_VERSION,
    namespace,
    plural: PLURAL,
    body,
  });
  return res as unknown as PromptRequest;
}

export async function getPromptRequest(
  name: string,
  namespace = DEFAULT_NAMESPACE,
): Promise<PromptRequest> {
  const res = await customApi.getNamespacedCustomObject({
    group: API_GROUP,
    version: API_VERSION,
    namespace,
    plural: PLURAL,
    name,
  });
  return res as unknown as PromptRequest;
}

export async function listPromptRequests(
  namespace = DEFAULT_NAMESPACE,
): Promise<PromptRequest[]> {
  const res = await customApi.listNamespacedCustomObject({
    group: API_GROUP,
    version: API_VERSION,
    namespace,
    plural: PLURAL,
  });
  return (res as any).items as PromptRequest[];
}

export async function patchStatus(
  name: string,
  status: Partial<PromptRequestStatus>,
  namespace = DEFAULT_NAMESPACE,
) {
  const cluster = kc.getCurrentCluster();
  const url = `${cluster!.server}/apis/${API_GROUP}/${API_VERSION}/namespaces/${namespace}/${PLURAL}/${name}/status`;
  const reqOpts: https.RequestOptions = {};
  await kc.applyToHTTPSOptions(reqOpts);

  const body = JSON.stringify({ status });

  return new Promise<void>((resolve, reject) => {
    const req = https.request(
      url,
      {
        method: "PATCH",
        ...reqOpts,
        headers: {
          ...reqOpts.headers,
          "Content-Type": "application/merge-patch+json",
          "Content-Length": Buffer.byteLength(body),
        },
      },
      (res) => {
        let data = "";
        res.on("data", (chunk) => (data += chunk));
        res.on("end", () => {
          if (res.statusCode && res.statusCode >= 200 && res.statusCode < 300) {
            resolve();
          } else {
            reject(new Error(`patchStatus ${res.statusCode}: ${data}`));
          }
        });
      },
    );
    req.on("error", reject);
    req.write(body);
    req.end();
  });
}

export async function createJob(pr: PromptRequest) {
  const ns = pr.metadata.namespace;
  const jobName = `prompt-${pr.metadata.name.slice(0, 40)}-${Math.random().toString(36).slice(2, 6)}`;

  const job: k8s.V1Job = {
    metadata: {
      name: jobName,
      namespace: ns,
      labels: { "pepr.io/promptrequest": pr.metadata.name },
      ownerReferences: pr.metadata.uid
        ? [
            {
              apiVersion: `${API_GROUP}/${API_VERSION}`,
              kind: "PromptRequest",
              name: pr.metadata.name,
              uid: pr.metadata.uid,
            },
          ]
        : undefined,
    },
    spec: {
      backoffLimit: 1,
      template: {
        metadata: { labels: { "pepr.io/promptrequest": pr.metadata.name } },
        spec: {
          restartPolicy: "Never",
          serviceAccountName: "promptrequest-runner",
          containers: [
            {
              name: "runner",
              image: RUNNER_IMAGE,
              env: [
                { name: "PROMPT_REQUEST_NAME", value: pr.metadata.name },
                { name: "PROMPT_REQUEST_NAMESPACE", value: ns },
                { name: "PROMPT", value: pr.spec.prompt },
                { name: "PROVIDERS", value: pr.spec.providers.join(",") },
              ],
              envFrom: [{ secretRef: { name: LLM_SECRET_NAME, optional: true } }],
            },
          ],
        },
      },
    },
  };

  await batchApi.createNamespacedJob({ namespace: ns, body: job });
  return jobName;
}

export function watch(
  namespace: string,
  resourceVersion: string,
  onEvent: (type: string, obj: PromptRequest) => void,
  onError: (err: unknown) => void,
) {
  const watch = new k8s.Watch(kc);
  const path = `/apis/${API_GROUP}/${API_VERSION}/namespaces/${namespace}/${PLURAL}`;
  return watch.watch(path, { resourceVersion }, onEvent, onError);
}
