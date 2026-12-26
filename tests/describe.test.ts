import { expect, test } from "bun:test";
import { formatMeta, modelChoices, pickModel, pickPrompt } from "../src/describe";
import { messagesIn } from "../src/locales";
import type { Providers, Prompts } from "../src/mygo";

const providers: Providers = {
  active: "p2",
  providers: [
    { id: "p1", kind: "openai", name: "OpenAI", baseURL: "https://api.openai.com/v1", models: ["gpt-4o", "gpt-4.1"], hasKey: true },
    { id: "p2", kind: "gemini", name: "Gemini", baseURL: "https://generativelanguage.googleapis.com/v1beta", models: ["gemini-2.5-flash"], hasKey: true },
    { id: "p3", kind: "anthropic", name: "Empty", baseURL: "https://api.anthropic.com/v1", models: [], hasKey: false },
  ],
};

test("modelChoices flattens providers with models and skips empty ones", () => {
  expect(modelChoices(providers)).toEqual([
    { providerID: "p1", providerName: "OpenAI", model: "gpt-4o" },
    { providerID: "p1", providerName: "OpenAI", model: "gpt-4.1" },
    { providerID: "p2", providerName: "Gemini", model: "gemini-2.5-flash" },
  ]);
});

test("pickModel prefers valid selection, then active provider, then first available", () => {
  expect(pickModel(providers)).toEqual({
    providerID: "p2",
    providerName: "Gemini",
    model: "gemini-2.5-flash",
  });
  expect(pickModel(providers, { providerID: "p1", model: "gpt-4.1" })).toEqual({
    providerID: "p1",
    providerName: "OpenAI",
    model: "gpt-4.1",
  });
  // Falls back to active when preferred model was removed.
  expect(pickModel(providers, { providerID: "p1", model: "removed" })).toEqual({
    providerID: "p2",
    providerName: "Gemini",
    model: "gemini-2.5-flash",
  });
  // Falls back to first provider with models when active has none.
  expect(pickModel({ ...providers, active: "p3" })).toEqual({
    providerID: "p1",
    providerName: "OpenAI",
    model: "gpt-4o",
  });
  expect(pickModel({ active: "", providers: [] })).toBeUndefined();
});

test("pickPrompt prefers valid selection, allows explicit default, and falls back to active", () => {
  const prompts: Prompts = {
    active: "pr2",
    prompts: [
      { id: "pr1", name: "Short", text: "short" },
      { id: "pr2", name: "Detailed", text: "detailed" },
    ],
  };
  expect(pickPrompt(prompts)).toBe("pr2");
  expect(pickPrompt(prompts, "pr1")).toBe("pr1");
  expect(pickPrompt(prompts, "")).toBe("");
  expect(pickPrompt(prompts, "deleted")).toBe("pr2");
  expect(pickPrompt({ active: "", prompts: [] })).toBe("");
});

test("formatMeta formats provider, model, prompt name, and empty fallback", () => {
  expect(
    formatMeta({ provider: "OpenAI", model: "gpt-4o", promptName: "Detailed" }, messagesIn("en")),
  ).toBe("OpenAI · gpt-4o · Detailed");
  expect(formatMeta({ provider: "Gemini", model: "gemini-2.5-flash" }, messagesIn("zh-Hans"))).toBe(
    "Gemini · gemini-2.5-flash",
  );
  expect(formatMeta({}, messagesIn("en"))).toBe("Default prompt");
  expect(formatMeta({}, messagesIn("zh-Hans"))).toBe("默认提示词");
});
