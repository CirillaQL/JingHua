// What the browser shows, apart from the page, so that it can be tested.
import { isMyGo, locale, runtime } from "mygo-runtime";
import { messages, type Messages } from "./locales";
import type { ExportResult, Group, Image, Listing, Tag, Tagged } from "./mygo";

let collator: Intl.Collator | undefined;
let collatorLocale = "";

/** byName orders names as people do: IMG_2 before IMG_10. */
export function byName(a: { name: string }, b: { name: string }): number {
  if (!collator || collatorLocale !== locale()) {
    collatorLocale = locale();
    collator = new Intl.Collator(collatorLocale, { numeric: true, sensitivity: "base" });
  }
  return collator.compare(a.name, b.name);
}

export function sorted(listing: Listing): Listing {
  return {
    ...listing,
    folders: [...listing.folders].sort(byName),
    images: [...listing.images].sort(byName),
  };
}

/** byFolder orders images by the folder that holds them, then by name. */
export function byFolder(images: Image[]): Image[] {
  const folders = new Map<string, Image[]>();
  for (const image of images) {
    const dir = parentOf(image.path);
    if (!folders.has(dir)) folders.set(dir, []);
    folders.get(dir)!.push(image);
  }
  return [...folders]
    .map(([name, own]) => ({ name, own: own.sort(byName) }))
    .sort(byName)
    .flatMap((f) => f.own);
}

function localImageOrigin(): string {
  // On Windows, WebView2 serves custom schemes at http://<scheme>.localhost/.
  return isMyGo() && runtime().platform === "win32"
    ? "http://local-image.localhost"
    : "local-image://localhost";
}

/** imageURL is where the app serves image; it changes when the file does. */
export function imageURL(image: Image): string {
  return address("/", image);
}

/** thumbnailURL is where the app serves a small version of image. */
export function thumbnailURL(image: Image): string {
  return address("/thumbnail", image);
}

/** folderIconURL is where the app serves the system's icon of a folder. */
export function folderIconURL(path: string): string {
  return `${localImageOrigin()}/icon?${new URLSearchParams({ path })}`;
}

function address(at: string, image: Image): string {
  const query = new URLSearchParams({ path: image.path, v: image.modTime });
  return `${localImageOrigin()}${at}?${query}`;
}

export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes / 1024;
  let unit = 0;
  // 1023.95 and up would round to 1024.0.
  while (value >= 1023.95 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(1)} ${units[unit]}`;
}

export function formatOf(name: string): string {
  const ext = name.slice(name.lastIndexOf(".") + 1).toUpperCase();
  return ext === "JPG" ? "JPEG" : ext === "TIF" ? "TIFF" : ext;
}

/** inside reports whether path is dir or inside it, on any system. */
export function inside(path: string, dir: string): boolean {
  if (path === dir) return true;
  if (!path.startsWith(dir)) return false;
  return /[\\/]$/.test(dir) || /[\\/]/.test(path.charAt(dir.length));
}

/** parentOf returns the folder that holds path. */
export function parentOf(path: string): string {
  const i = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
  const dir = path.slice(0, i);
  // The root of a disk keeps its separator.
  return dir === "" || /^[A-Za-z]:$/.test(dir) ? path.slice(0, i + 1) : dir;
}

/** TagMode is whether an image needs any of the tags selected, or all. */
export type TagMode = "any" | "all";

/** The colors that new tags get, as Palette in internal/catalog. A color is a
 * number, 0xRRGGBB. */
export const tagPalette: readonly number[] = [
  0xffc3d5, 0xffc6ba, 0xfdcda6, 0xebd69f, 0xd1dfa8, 0xb5e6be,
  0xa0e8d9, 0x9ce6f3, 0xabdfff, 0xc4d6ff, 0xdfcdff, 0xf5c6ef,
];

export const hexOf = (color: number) => `#${color.toString(16).padStart(6, "0")}`;

/** parseHex reads #rrggbb or #rgb, also without the #. */
export function parseHex(text: string): number | undefined {
  const digits = /^\s*#?([\da-f]{6}|[\da-f]{3})\s*$/i.exec(text)?.[1];
  if (!digits) return undefined;
  return parseInt(digits.length === 3 ? digits.replace(/./g, "$&$&") : digits, 16);
}

const channelsOf = (color: number) => [(color >> 16) & 0xff, (color >> 8) & 0xff, color & 0xff] as const;
const ofChannels = (channels: readonly number[]) => channels.reduce((all, c) => all * 256 + Math.round(c), 0);

/** A color by its hue, in degrees, and its saturation and brightness, to 1. */
export type HSV = { h: number; s: number; v: number };

export function hsvToRGB({ h, s, v }: HSV): number {
  const channel = (n: number) => {
    const k = (n + h / 60) % 6;
    return 255 * v * (1 - s * Math.max(0, Math.min(k, 4 - k, 1)));
  };
  return ofChannels([channel(5), channel(3), channel(1)]);
}

export function rgbToHSV(color: number): HSV {
  const [r, g, b] = channelsOf(color);
  const max = Math.max(r, g, b);
  const range = max - Math.min(r, g, b);
  let h = 0;
  if (range) {
    if (max === r) h = (g - b) / range;
    else if (max === g) h = (b - r) / range + 2;
    else h = (r - g) / range + 4;
  }
  return { h: (h * 60 + 360) % 360, s: max && range / max, v: max / 255 };
}

function luminance(color: number): number {
  const [r, g, b] = channelsOf(color).map((c) => {
    const x = c / 255;
    return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** contrast is that of WCAG, from 1 to 21; text needs 4.5. */
export function contrast(a: number, b: number): number {
  const [dark, light] = [luminance(a), luminance(b)].sort((x, y) => x - y) as [number, number];
  return (light + 0.05) / (dark + 0.05);
}

/** textOn is the color of text on color: a dark shade of it where that can be
 * read, or black or white. */
export function textOn(color: number): number {
  const shade = ofChannels(channelsOf(color).map((c) => c * 0.35));
  if (contrast(shade, color) >= 4.5) return shade;
  return contrast(0, color) >= contrast(0xffffff, color) ? 0 : 0xffffff;
}

/** filterByTags returns the images that have the tags selected; all of them
 * when none is. */
export function filterByTags<T extends { path: string }>(
  images: T[],
  tagsOf: Record<string, string[]>,
  selected: ReadonlySet<string>,
  mode: TagMode,
): T[] {
  if (selected.size === 0) return images;
  const wanted = [...selected];
  return images.filter(({ path }) => {
    const has = (tag: string) => tagsOf[path]?.includes(tag) ?? false;
    return mode === "all" ? wanted.every(has) : wanted.some(has);
  });
}

/** countTags returns how many of the images have each tag. */
export function countTags(images: { path: string }[], tagsOf: Record<string, string[]>): Map<string, number> {
  const counts = new Map<string, number>();
  for (const { path } of images) for (const tag of tagsOf[path] ?? []) counts.set(tag, (counts.get(tag) ?? 0) + 1);
  return counts;
}

/** splitTags reads the tags typed, separated by commas of either width. */
export function splitTags(text: string): string[] {
  return [...new Set(text.split(/[,，、\n]/).map((t) => t.trim()).filter(Boolean))];
}

/** groupTags returns the groups that have any of tags, in order, each with its
 * own; those of no group are last, as group 0. */
export function groupTags(tags: readonly Tag[], groups: readonly Group[]): (Group & { tags: Tag[] })[] {
  return [...[...groups].sort(byName), { id: 0, name: "" }]
    .map(({ id, name }) => ({ id, name, tags: tags.filter((t) => t.group === id).sort(byName) }))
    .filter((g) => g.tags.length > 0);
}

/** rangeOf returns the paths from one to another, whichever is first; only the
 * other when the one is not there. */
export function rangeOf(paths: string[], from: string, to: string): string[] {
  const a = paths.indexOf(from);
  const b = paths.indexOf(to);
  if (a < 0 || b < 0) return paths.filter((p) => p === to);
  return paths.slice(Math.min(a, b), Math.max(a, b) + 1);
}

/** firstOf names a few of names, and tells how many more there are. */
function firstOf(names: string[], say: Messages): string {
  const first = names.slice(0, 3).join(say.listSeparator());
  return names.length > 3 ? say.listMore(first, names.length - 3) : first;
}

/** commonTags returns the tags that each of the images at paths has. */
export function commonTags(paths: Iterable<string>, tagsOf: Record<string, string[]>): Set<string> {
  let common: Set<string> | undefined;
  for (const path of paths) {
    const own = tagsOf[path] ?? [];
    common = new Set(common ? own.filter((name) => common!.has(name)) : own);
    if (common.size === 0) break;
  }
  return common ?? new Set();
}

/** taggedMessage tells what tagging several images did. */
export function taggedMessage(r: Tagged, say: Messages = messages): string {
  const lines: string[] = [];
  if (r.tagged) lines.push(say.tagged(r.tagged));
  if (r.failed.length) lines.push(say.taggingFailed(r.failed.length, r.error ?? "", firstOf(r.failed, say)));
  return lines.join("\n");
}

/** exportMessage tells what an export did, a line for each kind of outcome. */
export function exportMessage(r: ExportResult, say: Messages = messages): string {
  const some = (names: string[]) => firstOf(names, say);
  const lines: string[] = [];
  if (r.written) lines.push(say.exportWritten(r.written));
  if (r.kept.length) lines.push(say.exportKept(r.kept.length, some(r.kept)));
  if (r.failed.length) lines.push(say.exportFailed(r.failed.length, r.error ?? "", some(r.failed)));
  return lines.join("\n") || say.exportNothing();
}

export type GallerySort = "name" | "modified" | "size";

/** Keep the folder order from browse for Name, including nested results. */
export function galleryImages(
  images: Image[], tags: Record<string, string[]>, query: string, order: GallerySort,
): Image[] {
  const term = query.trim().toLowerCase();
  const matches = (value: string) => value.toLowerCase().includes(term);
  const found = term ? images.filter((i) => matches(i.name) || tags[i.path]?.some(matches)) : images;
  if (order === "name") return found;
  const value = order === "size" ? (i: Image) => i.size : (i: Image) => Date.parse(i.modTime);
  return [...found].sort((a, b) => value(b) - value(a) || byName(a, b));
}
