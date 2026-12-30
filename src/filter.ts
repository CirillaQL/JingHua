// What filters a list of images, in the sidebar at its right: for now, the
// tags.
import { Tags, type Image } from "./mygo";
import { byName, commonTags, countTags, filterByTags, galleryImages, type GallerySort, type TagMode } from "./model";
import { el, errorText } from "./dom";
import { messages } from "./locales";
import * as rightbar from "./rightbar";
import { colored } from "./tags";

const panel = document.querySelector<HTMLElement>("#filter")!;

// The list shown: which one, its images and their tags, by path.
let list = "";
let images: Image[] = [];
let tagsOf: Record<string, string[]> = {};
let problem = "";

const selected = new Set<string>();
let mode: TagMode = "any";
let changed = () => {};
let loaded = () => {};

/** init sets what to do when the filter changes, and when the tags of the
 * list's images were read. */
export function init(onChange: typeof changed, onLoad: typeof loaded) {
  changed = onChange;
  loaded = onLoad;
  render();
}

// ---- What the browser asks ----

/** setList tells which list shows, if any. Another one starts unfiltered. */
export function setList(id: string | undefined, now: Image[] = []) {
  // An image opened from the list leads back to it.
  if (id === undefined) return;
  const same = id === list && now.length === images.length && now.every((image, i) => image.path === images[i]!.path);
  if (id !== list) {
    selected.clear();
    tagsOf = {};
    problem = "";
  }
  list = id;
  images = now;
  rightbar.setActive(active());
  if (same) return;
  render();
  void refresh();
}

export const imageTags = (path: string) => tagsOf[path] ?? [];

export function apply(all: Image[], query: string, order: GallerySort): Image[] {
  return galleryImages(filterByTags(all, tagsOf, selected, mode), tagsOf, query, order);
}

/** commonTagsOf returns the tags that each of the list's images at paths has,
 * as last read. */
export const commonTagsOf = (paths: Iterable<string>) => commonTags(paths, tagsOf);

export const active = () => selected.size > 0;

/** state changes when what apply returns may. */
export const state = (searching: boolean) => (active() || searching ? [mode, [...selected], tagsOf] : null);

/** renamed keeps the filter on a tag that has another name now, or none. */
export function renamed(from: string, to?: string) {
  if (selected.delete(from) && to !== undefined) selected.add(to);
}

let asked = 0;

/** refresh reads the tags of the list's images again. */
export async function refresh() {
  const ask = ++asked;
  let got: typeof tagsOf = {};
  let error = "";
  try {
    if (images.length) got = await Tags.ofImages(images.map((i) => i.path));
  } catch (err) {
    error = errorText(err);
  }
  if (ask !== asked) return; // asked again meanwhile
  tagsOf = got;
  problem = error;
  render();
  loaded();
  changed();
}

// ---- Rendering ----

/** redraw shows it again, in the language of the moment. */
export function redraw() {
  render();
}

function change() {
  panel.querySelector<HTMLElement>("#clear-filter")!.hidden = !active();
  rightbar.setActive(active());
  changed();
}

function render() {
  const focused = panel.contains(document.activeElement) ? (document.activeElement as HTMLInputElement).value : undefined;

  const head = el("header");
  const clear = el("button", "secondary", messages.filterClear());
  clear.id = "clear-filter";
  clear.type = "button";
  clear.hidden = !active();
  clear.addEventListener("click", () => {
    selected.clear();
    render();
    change();
  });
  head.append(el("h2", "", messages.filter()), clear);

  const modes = el("div", "filter-modes");
  modes.setAttribute("role", "radiogroup");
  modes.ariaLabel = messages.filterMode();
  for (const [value, text, hint] of [
    ["any", messages.filterAny(), messages.filterAnyHint()],
    ["all", messages.filterAll(), messages.filterAllHint()],
  ] as const) {
    const choice = el("label");
    choice.title = hint;
    const radio = el("input");
    radio.type = "radio";
    radio.name = "filter-mode";
    radio.value = value;
    radio.checked = mode === value;
    radio.addEventListener("change", () => {
      mode = value;
      change();
    });
    choice.append(radio, text);
    modes.append(choice);
  }

  // Those selected stay, though the list may have them no more.
  const counts = countTags(images, tagsOf);
  for (const name of selected) if (!counts.has(name)) counts.set(name, 0);
  const rows = el("div", "filter-tags");
  for (const { name, count } of [...counts].map(([name, count]) => ({ name, count })).sort(byName)) {
    const row = el("label", "filter-tag");
    row.title = name;
    const box = el("input");
    box.type = "checkbox";
    box.value = name;
    box.checked = selected.has(name);
    box.addEventListener("change", () => {
      if (box.checked) selected.add(name);
      else selected.delete(name);
      change();
    });
    row.append(box, colored(el("span", "label", name), name), el("span", "muted", String(count)));
    rows.append(row);
  }

  panel.replaceChildren(head, modes);
  if (problem) panel.append(el("p", "bad", problem));
  else if (counts.size) panel.append(rows);
  else panel.append(el("p", "muted", messages.filterNone()));
  if (focused !== undefined) {
    [...panel.querySelectorAll("input")].find((i) => i.value === focused)?.focus();
  }
}
