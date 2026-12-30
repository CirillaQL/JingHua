import { expect, test } from "bun:test";
import { messagesIn } from "../src/locales";
import { byFolder, byName, galleryImages, commonTags, contrast, countTags, filterByTags, exportMessage, formatOf, folderIconURL, formatSize, groupTags, hexOf, hsvToRGB, imageURL, inside, parentOf, parseHex, rangeOf, rgbToHSV, sorted, splitTags, taggedMessage, tagPalette, textOn, thumbnailURL } from "../src/model";

const image = (name: string) => ({ path: `/p/${name}`, name, size: 1, modTime: "2026-01-02T03:04:05+01:00" });

// The runtime a MyGo window gives its pages, as far as the model reads it.
const runtime = { locale: "en", platform: "darwin" };
Object.assign(globalThis, { mygo: runtime });

test("names are ordered as the language does", () => {
  const names = () => ["cat", "蓝", "猫", "阿"].map((name) => ({ name })).sort(byName).map((n) => n.name);
  runtime.locale = "zh-Hans";
  expect(names()).toEqual(["阿", "蓝", "猫", "cat"]); // by pinyin
  runtime.locale = "en";
  expect(names()[0]).toBe("cat");
});

test("sorted orders numbers in names by value", () => {
  const listing = {
    path: "/p",
    folders: [{ path: "/p/b", name: "b" }, { path: "/p/A", name: "A" }],
    images: [image("IMG_10.jpg"), image("IMG_2.jpg"), image("img_1.jpg")],
  };
  const got = sorted(listing);
  expect(got.images.map((i) => i.name)).toEqual(["img_1.jpg", "IMG_2.jpg", "IMG_10.jpg"]);
  expect(got.folders.map((f) => f.name)).toEqual(["A", "b"]);
});

test("byFolder keeps the images of a folder together", () => {
  const paths = ["b/IMG_10.jpg", "a10/1.jpg", "b/IMG_2.jpg", "a2/x/3.jpg", "a2/9.jpg"];
  const images = paths.map((p) => ({ ...image(p), name: p.split("/").pop()! }));
  expect(byFolder(images).map((i) => i.path.slice(3))).toEqual([
    "a2/9.jpg",
    "a2/x/3.jpg",
    "a10/1.jpg",
    "b/IMG_2.jpg",
    "b/IMG_10.jpg",
  ]);
});

test("imageURL keeps any path whole", () => {
  const path = "/图片/a b&c#1+2%20?.png";
  for (const [address, at] of [[imageURL, "/"], [thumbnailURL, "/thumbnail"]] as const) {
    const url = new URL(address({ ...image("x"), path }));
    expect(url.pathname).toBe(at);
    expect(url.searchParams.get("path")).toBe(path);
    expect(url.searchParams.get("v")).toBe("2026-01-02T03:04:05+01:00");
  }
});

test("folderIconURL keeps any path whole", () => {
  const path = "/图片/a b&c#1+2%20?";
  const url = new URL(folderIconURL(path));
  expect(url.pathname).toBe("/icon");
  expect(url.searchParams.get("path")).toBe(path);
});

test("image and icon URLs use http://<scheme>.localhost on Windows", () => {
  const img = { ...image("x"), path: "C:\\图片\\a b&c.png" };
  try {
    runtime.platform = "darwin";
    for (const raw of [imageURL(img), thumbnailURL(img), folderIconURL("C:\\图片")]) {
      const url = new URL(raw);
      expect(url.protocol).toBe("local-image:");
      expect(url.host).toBe("localhost");
    }

    runtime.platform = "win32";
    for (const [raw, at, wantPath] of [
      [imageURL(img), "/", img.path],
      [thumbnailURL(img), "/thumbnail", img.path],
      [folderIconURL("C:\\图片"), "/icon", "C:\\图片"],
    ] as const) {
      const url = new URL(raw);
      expect(url.protocol).toBe("http:");
      expect(url.host).toBe("local-image.localhost");
      expect(url.pathname).toBe(at);
      expect(url.searchParams.get("path")).toBe(wantPath);
    }
  } finally {
    runtime.platform = "darwin";
  }
});

test("formatSize", () => {
  expect(formatSize(0)).toBe("0 B");
  expect(formatSize(1023)).toBe("1023 B");
  expect(formatSize(1536)).toBe("1.5 KB");
  expect(formatSize(1024 * 1024 - 1)).toBe("1.0 MB");
  expect(formatSize(5 * 1024 ** 3)).toBe("5.0 GB");
});

test("formatOf", () => {
  expect(formatOf("a.b.jpg")).toBe("JPEG");
  expect(formatOf("a.HEIC")).toBe("HEIC");
});

test("inside", () => {
  expect(inside("/a/b", "/a/b")).toBe(true);
  expect(inside("/a/b/c", "/a/b")).toBe(true);
  expect(inside("/a/bc", "/a/b")).toBe(false);
  expect(inside("/a", "/")).toBe(true);
  expect(inside("C:\\pics\\x", "C:\\pics")).toBe(true);
  expect(inside("C:\\pics2", "C:\\pics")).toBe(false);
});

test("parentOf", () => {
  expect(parentOf("/a/b/c.png")).toBe("/a/b");
  expect(parentOf("/c.png")).toBe("/");
  expect(parentOf("C:\\pics\\c.png")).toBe("C:\\pics");
  expect(parentOf("C:\\c.png")).toBe("C:\\");
});

test("splitTags", () => {
  expect(splitTags(" cat, 猫，long hair、cat,, ")).toEqual(["cat", "猫", "long hair"]);
  expect(splitTags(" ， ")).toEqual([]);
});

test("exportMessage", () => {
  const none = { written: 0, kept: [], failed: [] };
  const all = { written: 1, kept: ["a", "b", "c", "d"], failed: ["e"], error: "no space" };
  const en = messagesIn("en");
  expect(exportMessage(none, en)).toBe("There are no tagged images to export.");
  expect(exportMessage({ ...none, written: 2 }, en)).toBe("2 XMP files exported.");
  expect(exportMessage(all, en).split("\n")).toEqual([
    "1 XMP file exported.",
    "4 images already have XMP files from other programs, which were kept: a, b, c and 1 more",
    "1 export failed (no space): e",
  ]);
  const zh = messagesIn("zh-Hans");
  expect(exportMessage(none, zh)).toBe("没有带 Tag 的图片可导出。");
  expect(exportMessage(all, zh)).toContain("4 张已有其他软件的 XMP，未覆盖：a、b、c 等，另有 1 个");
});

test("images are filtered by any or all of the tags selected", () => {
  const images = ["a", "b", "c", "d"].map(image);
  const tagsOf = { "/p/a": ["cat"], "/p/b": ["cat", "dog"], "/p/c": ["dog"], "/p/other": ["cat"] };
  const names = (tags: string[], mode: "any" | "all") =>
    filterByTags(images, tagsOf, new Set(tags), mode).map((i) => i.name).join("");
  expect(names([], "any")).toBe("abcd");
  expect(names([], "all")).toBe("abcd");
  expect(names(["cat"], "any")).toBe("ab");
  expect(names(["cat", "dog"], "any")).toBe("abc");
  expect(names(["cat", "dog"], "all")).toBe("b");
  expect(names(["cat", "gone"], "any")).toBe("ab");
  expect(names(["cat", "gone"], "all")).toBe("");
  expect([...countTags(images, tagsOf)]).toEqual([["cat", 2], ["dog", 2]]);
});

test("rangeOf goes either way", () => {
  const paths = ["a", "b", "c", "d"];
  expect(rangeOf(paths, "b", "d")).toEqual(["b", "c", "d"]);
  expect(rangeOf(paths, "c", "a")).toEqual(["a", "b", "c"]);
  expect(rangeOf(paths, "b", "b")).toEqual(["b"]);
  expect(rangeOf(paths, "gone", "c")).toEqual(["c"]);
  expect(rangeOf(paths, "a", "gone")).toEqual([]);
});

test("taggedMessage tells what worked and what failed", () => {
  const say = messagesIn("en");
  expect(taggedMessage({ tagged: 3, failed: [] }, say)).toBe("3 images tagged.");
  expect(taggedMessage({ tagged: 1, failed: ["a", "b", "c", "d"], error: "gone" }, say)).toBe(
    "1 image tagged.\n4 images couldn’t be tagged (gone): a, b, c and 1 more",
  );
});

test("groupTags orders the groups, with the tags of none last", () => {
  const tag = (name: string, group: number) => ({ name, count: 0, group });
  const groups = [{ id: 1, name: "Places" }, { id: 2, name: "Empty" }, { id: 3, name: "Colors" }];
  const got = groupTags([tag("fox", 0), tag("red", 3), tag("Rome", 1), tag("blue", 3)], groups);
  expect(got.map((g) => [g.id, g.name, g.tags.map((t) => t.name).join()])).toEqual([
    [3, "Colors", "blue,red"],
    [1, "Places", "Rome"],
    [0, "", "fox"],
  ]);
  expect(groupTags([], groups)).toEqual([]);
});

test("the page offers the colors that Go gives, each with a name", async () => {
  const go = await Bun.file(`${import.meta.dir}/../internal/catalog/colors.go`).text();
  const palette = /var Palette = .*?\{(.*?)\}/s.exec(go)![1]!;
  expect([...palette.matchAll(/0x[\da-f]{6}/g)].map((m) => Number(m[0]))).toEqual([...tagPalette]);
  for (const locale of ["en", "zh-Hans"]) {
    const say = messagesIn(locale);
    expect(new Set(tagPalette.map((_, i) => say.tagColorName(i))).size).toBe(tagPalette.length);
  }
});

test("colors are read and written in hex", () => {
  expect(hexOf(0x00ff0a)).toBe("#00ff0a");
  expect(parseHex(" #00FF0a ")).toBe(0x00ff0a);
  expect(parseHex("f80")).toBe(0xff8800);
  for (const text of ["", "#", "12", "12345", "#gggggg", "1234567"]) expect(parseHex(text)).toBeUndefined();
});

test("colors go to hue, saturation and brightness, and back", () => {
  expect(rgbToHSV(0xff0000)).toEqual({ h: 0, s: 1, v: 1 });
  expect(rgbToHSV(0x0000ff)).toEqual({ h: 240, s: 1, v: 1 });
  expect(rgbToHSV(0x000000)).toEqual({ h: 0, s: 0, v: 0 });
  expect(hsvToRGB({ h: 120, s: 1, v: 1 })).toBe(0x00ff00);
  for (let c = 0; c <= 0xffffff; c += 9973) expect(hsvToRGB(rgbToHSV(c))).toBe(c);
});

test("text can be read on any color", () => {
  for (let c = 0; c <= 0xffffff; c += 9973) expect(contrast(textOn(c), c)).toBeGreaterThanOrEqual(4.5);
  expect(textOn(0x000000)).toBe(0xffffff);
  expect(contrast(0, 0xffffff)).toBeCloseTo(21);
});

test("common tags are those that every image has", () => {
  const tagsOf = { a: ["cat", "dog", "fox"], b: ["dog", "cat"], c: ["cat"] };
  expect([...commonTags(["a"], tagsOf)]).toEqual(["cat", "dog", "fox"]);
  expect([...commonTags(["a", "b"], tagsOf)].sort()).toEqual(["cat", "dog"]);
  expect([...commonTags(["a", "b", "c"], tagsOf)]).toEqual(["cat"]);
  expect(commonTags(["a", "none"], tagsOf).size).toBe(0);
  expect(commonTags([], tagsOf).size).toBe(0);
});

test("gallery matches a partial filename or tag, ignoring case and outer spaces", () => {
  const a = image("Forest.jpg"), b = image("lake.png"), c = image("other.png");
  const tags = { [b.path]: ["Fog", "FOREST", "湖泊"] };
  expect(galleryImages([a, b, c], tags, "  fOrEs  ", "name")).toEqual([a, b]);
  expect(galleryImages([a, b, c], tags, "湖", "name")).toEqual([b]);
  expect(galleryImages([a, b, c], tags, "  ", "name")).toEqual([a, b, c]);
});

test("gallery sorts by instant or bytes descending without changing source order", () => {
  const a = { ...image("a"), size: 20 };
  const b = { ...image("b"), size: 10, modTime: "2026-01-02T03:02:05Z" };
  const input = [a, b];
  expect(galleryImages(input, {}, "", "modified")).toEqual([b, a]);
  expect(galleryImages(input, {}, "", "size")).toEqual([a, b]);
  expect(input).toEqual([a, b]);
});
