import { loadConfig, listPromptRequests, patchStatus, createJob, watch } from "./k8s.js";
import type { PromptRequest } from "./types.js";

loadConfig(true);

const NAMESPACE = process.env.WATCH_NAMESPACE ?? "default";
const seen = new Set<string>();

async function handlePromptRequest(pr: PromptRequest) {
  const name = pr.metadata.name;
  const phase = pr.status?.phase;

  if (phase && phase !== "Pending") return;
  if (seen.has(name)) return;
  seen.add(name);

  console.log(`[operator] processing ${name}`);
  try {
    const jobName = await createJob(pr);
    await patchStatus(name, { phase: "Running", jobName }, pr.metadata.namespace);
    console.log(`[operator] created job ${jobName} for ${name}`);
  } catch (err: any) {
    console.error(`[operator] failed to create job for ${name}:`, err.body?.message ?? err.message);
    await patchStatus(name, { phase: "Failed", results: [{ provider: "system", error: String(err.body?.message ?? err.message) }] }, pr.metadata.namespace).catch(() => {});
  }
}

async function startWatch() {
  const items = await listPromptRequests(NAMESPACE);
  let resourceVersion = "0";

  // Process any existing pending items
  for (const pr of items) {
    await handlePromptRequest(pr);
  }

  const doWatch = () => {
    console.log(`[operator] watching namespace=${NAMESPACE} rv=${resourceVersion}`);
    watch(
      NAMESPACE,
      resourceVersion,
      (type, obj) => {
        if (obj.metadata?.resourceVersion) {
          resourceVersion = obj.metadata.resourceVersion;
        }
        if (type === "ADDED" || type === "MODIFIED") {
          handlePromptRequest(obj);
        }
      },
      (err) => {
        console.error("[operator] watch error, restarting in 5s:", err);
        setTimeout(doWatch, 5000);
      },
    );
  };
  doWatch();
}

startWatch().catch((err) => {
  console.error("[operator] fatal:", err);
  process.exit(1);
});
