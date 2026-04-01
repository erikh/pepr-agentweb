import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { z } from "zod";
import { loadConfig, createPromptRequest, getPromptRequest, listPromptRequests } from "./k8s.js";

loadConfig(false);

const server = new McpServer({
  name: "pepr-prompt",
  version: "0.1.0",
});

server.tool(
  "submit_prompt",
  "Submit a prompt to be processed by multiple LLM providers via Kubernetes",
  {
    prompt: z.string().describe("The prompt/question to send to LLM providers"),
    providers: z
      .array(z.string())
      .default(["claude", "openai"])
      .describe("LLM providers to query (e.g. claude, openai)"),
    namespace: z.string().default("default").describe("Kubernetes namespace"),
  },
  async ({ prompt, providers, namespace }) => {
    const pr = await createPromptRequest({ prompt, providers }, namespace);
    return {
      content: [
        {
          type: "text" as const,
          text: `Created PromptRequest "${pr.metadata.name}" in namespace "${namespace}".\nProviders: ${providers.join(", ")}\nStatus: Pending\n\nUse get_result with name "${pr.metadata.name}" to check results.`,
        },
      ],
    };
  },
);

server.tool(
  "get_result",
  "Get the status and results of a submitted prompt",
  {
    name: z.string().describe("Name of the PromptRequest"),
    namespace: z.string().default("default").describe("Kubernetes namespace"),
  },
  async ({ name, namespace }) => {
    const pr = await getPromptRequest(name, namespace);
    const status = pr.status;
    const phase = status?.phase ?? "Unknown";
    let text = `PromptRequest: ${name}\nPhase: ${phase}\n`;
    if (status?.jobName) text += `Job: ${status.jobName}\n`;
    if (status?.results?.length) {
      text += "\nResults:\n";
      for (const r of status.results) {
        text += `\n--- ${r.provider} ---\n`;
        text += r.error ? `ERROR: ${r.error}\n` : `${r.response}\n`;
      }
    }
    return { content: [{ type: "text" as const, text }] };
  },
);

server.tool(
  "list_prompts",
  "List all submitted prompts and their status",
  {
    namespace: z.string().default("default").describe("Kubernetes namespace"),
  },
  async ({ namespace }) => {
    const items = await listPromptRequests(namespace);
    if (!items.length) {
      return { content: [{ type: "text" as const, text: "No PromptRequests found." }] };
    }
    const lines = items.map(
      (pr) =>
        `${pr.metadata.name}  phase=${pr.status?.phase ?? "Unknown"}  providers=${pr.spec.providers.join(",")}  prompt="${pr.spec.prompt.slice(0, 60)}${pr.spec.prompt.length > 60 ? "..." : ""}"`,
    );
    return { content: [{ type: "text" as const, text: lines.join("\n") }] };
  },
);

const transport = new StdioServerTransport();
await server.connect(transport);
