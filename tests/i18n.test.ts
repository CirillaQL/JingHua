import { expect, test } from "bun:test";
import { Glob } from "bun";
import { messagesIn } from "../src/locales";

const root = `${import.meta.dir}/..`;
const read = (path: string) => Bun.file(`${root}/${path}`).text();
const catalog = async (tag: string): Promise<Record<string, unknown>> => JSON.parse(await read(`locales/${tag}.json`));
const keys = (c: object) => Object.keys(c).filter((k) => !k.startsWith("@")).sort();

test("every message is in both languages", async () => {
  expect(keys(await catalog("zh-Hans"))).toEqual(keys(await catalog("en")));
});

test("the page's HTML names messages that take nothing", async () => {
  const en = await catalog("en");
  const used = [...(await read("index.html")).matchAll(/data-t(?:-title|-label)?="(\w+)"/g)].map((m) => m[1]!);
  expect(used.length).toBeGreaterThan(10);
  for (const key of used) {
    expect(en).toHaveProperty(key);
    expect(en[key]).not.toContain("{");
  }
});

test("no text in Chinese is left outside the catalogs", async () => {
  const left: string[] = [];
  const files = ["index.html", "mygo.config.ts"];
  for (const pattern of ["src/*.ts", "*.go", "internal/**/*.go"]) files.push(...new Glob(pattern).scanSync(root));
  for (const file of files) {
    if (file.endsWith("_test.go") || file === "src/locales.ts") continue;
    (await read(file)).split("\n").forEach((line, i) => {
      if (/\p{Script=Han}/u.test(line)) left.push(`${file}:${i + 1}: ${line.trim()}`);
    });
  }
  expect(left).toEqual([]);
});

test("macOS asks for folders in both languages", async () => {
  const names = (s: string) => [...s.matchAll(/^\s*"?(NS\w+UsageDescription)"?\s*[:=]/gm)].map((m) => m[1]!).sort();
  const zh = names(await read("resources/darwin/zh-Hans.lproj/InfoPlist.strings"));
  expect(zh.length).toBe(5);
  expect(zh).toEqual(names(await read("mygo.config.ts")));
});

test("counts take the plural of the language", () => {
  const en = messagesIn("en");
  expect(en.imageCount(1)).toBe("1 image");
  expect(en.imageCount(1234)).toBe("1,234 images");
  expect(en.foldersProblems(2, 1)).toBe("2 ready, 1 needs attention");
  expect(messagesIn("zh-Hans").imageCount(1)).toBe("1 张图片");
});
