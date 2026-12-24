import { expect, test } from "bun:test";
import { defaultKind, formatSampler } from "../src/comfyui";
import { messagesIn } from "../src/locales";

test("formatSampler formats sampler parameters in both languages", () => {
  const s = {
    seed: "9876543210123456789",
    steps: "28",
    cfg: "7.5",
    sampler: "dpmpp_2m",
    scheduler: "karras",
    denoise: "0.85",
  };
  expect(formatSampler(s, messagesIn("en"))).toBe(
    "dpmpp_2m · karras · 28 steps · CFG 7.5 · Seed 9876543210123456789 · Denoise 0.85",
  );
  expect(formatSampler(s, messagesIn("zh-Hans"))).toBe(
    "dpmpp_2m · karras · 28 步 · CFG 7.5 · 种子 9876543210123456789 · 重绘幅度 0.85",
  );
});

test("formatSampler omits default denoise=1 and missing fields", () => {
  const s = { sampler: "euler", steps: "20", denoise: "1" };
  expect(formatSampler(s, messagesIn("en"))).toBe("euler · 20 steps");
  expect(formatSampler({}, messagesIn("en"))).toBe("");
});

test("defaultKind prefers workflow JSON when present", () => {
  expect(defaultKind({ workflowJSON: "{}", promptJSON: "{}" })).toBe("workflow");
  expect(defaultKind({ workflowJSON: "", promptJSON: "{}" })).toBe("prompt");
  expect(defaultKind({})).toBe("prompt");
});
