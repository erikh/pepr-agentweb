import Anthropic from "@anthropic-ai/sdk";
import OpenAI from "openai";
import { loadConfig, patchStatus } from "./k8s.js";
import type { PromptResult } from "./types.js";

loadConfig(true);

const PROMPT = process.env.PROMPT!;
const PROVIDERS = process.env.PROVIDERS!.split(",");
const PR_NAME = process.env.PROMPT_REQUEST_NAME!;
const PR_NS = process.env.PROMPT_REQUEST_NAMESPACE!;

type ProviderFn = (prompt: string) => Promise<string>;

function makeClaudeClient(): Anthropic {
  // Support both a standard API key and an OAuth access token
  // (Claude Code stores an OAuth token in ~/.claude/.credentials.json)
  if (process.env.ANTHROPIC_API_KEY) {
    return new Anthropic();
  }
  if (process.env.CLAUDE_OAUTH_TOKEN) {
    return new Anthropic({ apiKey: undefined!, authToken: process.env.CLAUDE_OAUTH_TOKEN });
  }
  throw new Error("Set ANTHROPIC_API_KEY or CLAUDE_OAUTH_TOKEN");
}

const providers: Record<string, ProviderFn> = {
  claude: async (prompt) => {
    const client = makeClaudeClient();
    const msg = await client.messages.create({
      model: "claude-sonnet-4-20250514",
      max_tokens: 1024,
      messages: [{ role: "user", content: prompt }],
    });
    return msg.content
      .filter((b): b is Anthropic.TextBlock => b.type === "text")
      .map((b) => b.text)
      .join("\n");
  },

  openai: async (prompt) => {
    const client = new OpenAI();
    const res = await client.chat.completions.create({
      model: "gpt-4o",
      messages: [{ role: "user", content: prompt }],
      max_tokens: 1024,
    });
    return res.choices[0]?.message?.content ?? "";
  },
};

async function run() {
  console.log(`[runner] prompt="${PROMPT.slice(0, 80)}" providers=${PROVIDERS.join(",")}`);
  const results: PromptResult[] = [];

  for (const name of PROVIDERS) {
    const fn = providers[name];
    if (!fn) {
      results.push({ provider: name, error: `unknown provider "${name}"` });
      continue;
    }
    try {
      console.log(`[runner] calling ${name}...`);
      const response = await fn(PROMPT);
      results.push({ provider: name, response });
      console.log(`[runner] ${name} ok (${response.length} chars)`);
    } catch (err: any) {
      const msg = err.message ?? String(err);
      results.push({ provider: name, error: msg });
      console.error(`[runner] ${name} failed:`, msg);
    }
  }

  const allFailed = results.every((r) => r.error);
  await patchStatus(PR_NAME, { phase: allFailed ? "Failed" : "Completed", results }, PR_NS);
  console.log(`[runner] done, phase=${allFailed ? "Failed" : "Completed"}`);
}

run().catch((err) => {
  console.error("[runner] fatal:", err);
  process.exit(1);
});
