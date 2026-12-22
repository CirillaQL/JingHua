// What the browser shows, apart from the page, so that it can be tested.
import { locale } from "mygo-runtime";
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
  return `local-image://localhost/icon?${new URLSearchParams({ path })}`;
}

function address(at: string, image: Image): string {
  const query = new URLSearchParams({ path: image.path, v: image.modTime });
  return `local-image://localhost${at}?${query}`;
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
