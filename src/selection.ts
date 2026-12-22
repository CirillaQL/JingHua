// The images selected in a list, and what tags them all, in the sidebar at its
// right.
import { Tags, type Image } from "./mygo";
import { groupTags, rangeOf, taggedMessage } from "./model";
import { el, errorText, icon } from "./dom";
import { messages } from "./locales";
import * as rightbar from "./rightbar";
import * as tagManager from "./tagmanager";
import * as tags from "./tags";

const content = document.querySelector<HTMLElement>("#content")!;
const section = document.querySelector<HTMLElement>("#tagging")!;

// How many images one call tags: small, for the progress to show, as an
// image tagged for the first time is read whole.
const batch = 20;

let list: string | undefined;
let shown: Image[] = [];
const selected = new Set<string>();
// Where a range starts: the image selected last.
let anchor = "";
let busy = false;
let changed: () => Promise<void> = async () => {};

// The tags to add, in the order they were picked.
const picked = new Set<string>();
// The one being dragged, if any.
let dragged: string | undefined;

const body = el("div", "tagging-body");
const hint = el("p", "muted");
let count = el("span");
// The tags picked, and those to pick from.
let pickedBox: HTMLElement = el("div");
let choices: HTMLElement = el("div");
let add = el("button");
let status = el("p");

export function init(onChange: typeof changed) {
  changed = onChange;
  redraw();
  document.addEventListener("keydown", (e) => {
    const target = e.target as HTMLElement;
    if (!content.querySelector(".grid") || document.querySelector("dialog[open]") || e.isComposing) return;
    if (e.key === "Escape" && selected.size) {
      e.preventDefault();
      clear();
    } else if (e.key === "a" && (e.metaKey || e.ctrlKey) && !target.matches("input, select, textarea")) {
      e.preventDefault();
      selectAll();
    }
  });
}

// ---- What the browser asks ----

/** setList tells which list shows, if any. Another starts with none selected. */
export function setList(id: string | undefined) {
  if (id === list) return;
  list = id;
  selected.clear();
  anchor = "";
  picked.clear();
  say("");
  showTags();
  update();
}

/** renamed keeps a tag picked that has another name now, or none. */
export function renamed(from: string, to?: string) {
  if (picked.delete(from) && to !== undefined) picked.add(to);
  showTags();
}

/** setShown tells which images show: no other stays selected. */
export function setShown(images: Image[]) {
  shown = images;
  const paths = new Set(images.map((i) => i.path));
  for (const path of selected) if (!paths.has(path)) selected.delete(path);
  update();
}

/** mark makes tile one that can be selected; open is what a click does
 * otherwise. */
export function mark(tile: HTMLButtonElement, image: Image, open: () => void) {
  const check = el("span", "check");
  check.title = messages.select();
  check.append(icon("check"));
  tile.append(check);
  tile.addEventListener("click", (e) => {
    if (e.shiftKey && selected.size) selectRange(image.path);
    else if (selected.size || e.metaKey || e.ctrlKey || check.contains(e.target as Node)) toggle(image.path);
    else open();
  });
}

/** update shows what is selected, in the tiles and the sidebar. */
export function update() {
  content.classList.toggle("selecting", selected.size > 0);
  for (const tile of content.querySelectorAll<HTMLElement>(".tile")) {
    tile.ariaPressed = String(selected.has(tile.dataset.path!));
  }
  count.textContent = messages.selected(selected.size);
  body.hidden = selected.size === 0;
  hint.hidden = !body.hidden;
}

/** redraw makes the section again, in the language of the moment. */
export function redraw() {
  count = el("span", "selected-count");
  count.setAttribute("role", "status");
  add = el("button", "", messages.tagAdd());
  add.type = "button";
  add.addEventListener("click", () => void addTags());
  const create = el("button", "icon-button");
  create.type = "button";
  create.title = create.ariaLabel = messages.tagCreate();
  create.append(icon("plus"));
  create.addEventListener("click", () => tagManager.create());
  const button = (text: string, act: () => void) => {
    const b = el("button", "secondary", text);
    b.type = "button";
    b.addEventListener("click", act);
    return b;
  };
  const row = (...parts: HTMLElement[]) => {
    const r = el("div", "tagging-row");
    r.append(...parts);
    return r;
  };
  pickedBox = box("picked", messages.tagPicked(), true);
  choices = box("choices", messages.tagChoices(), false);
  status = el("p", "status");
  status.setAttribute("role", "status");
  body.replaceChildren(
    row(count, button(messages.selectAll(), selectAll), button(messages.selectNone(), clear)),
    row(el("h3", "", messages.tagPicked()), add),
    pickedBox,
    status,
    row(el("h3", "", messages.tagChoices()), create),
    choices,
  );
  hint.textContent = messages.tagSelectHint();
  section.replaceChildren(el("h2", "", messages.tagAddLabel()), hint, body);
  showTags();
  update();
}

// ---- Picking tags ----

/** box holds the tags picked, or those not; a tag dropped there becomes so. */
function box(name: string, label: string, pick: boolean): HTMLElement {
  const root = el("div", `tag-box ${name}`);
  root.setAttribute("role", "group");
  root.ariaLabel = label;
  const takes = () => dragged !== undefined && picked.has(dragged) !== pick;
  root.addEventListener("dragover", (e) => {
    if (!takes()) return;
    e.preventDefault(); // it may be dropped here
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    root.classList.add("over");
  });
  root.addEventListener("dragleave", (e) => {
    if (!root.contains(e.relatedTarget as Node | null)) root.classList.remove("over");
  });
  root.addEventListener("drop", (e) => {
    root.classList.remove("over");
    if (!takes()) return;
    e.preventDefault();
    const name = dragged!;
    dragged = undefined; // the end of the drag may not come: the tag drawn is gone
    move(name);
  });
  return root;
}

/** move picks a tag, or puts it back. */
function move(name: string) {
  if (!picked.delete(name)) picked.add(name);
  say("");
  showTags();
}

/** showTags shows the tags picked, and the others by group. */
export function showTags() {
  const all = tags.all();
  const names = pickedNames();
  add.disabled = busy || names.length === 0;

  // The keyboard stays where it was, as the tag it was at goes.
  const from = [pickedBox, choices].find((b) => b.contains(document.activeElement));
  const at = from ? [...from.querySelectorAll("button")].indexOf(document.activeElement as HTMLButtonElement) : -1;

  if (names.length) pickedBox.replaceChildren(chips(names));
  else pickedBox.replaceChildren(el("p", "muted", messages.tagPickHint()));

  const groups = groupTags(all.filter((t) => !picked.has(t.name)), tags.groups());
  choices.replaceChildren(
    ...groups.map((g) => {
      const root = el("section");
      root.dataset.group = g.name;
      const name = el("h4", "muted", g.id ? g.name : messages.groupNone());
      name.title = name.textContent!;
      // Without groups there is nothing to tell apart.
      if (tags.groups().length) root.append(name);
      root.append(chips(g.tags.map((t) => t.name)));
      return root;
    }),
  );
  if (!groups.length) choices.append(el("p", "muted", all.length ? messages.tagAllPicked() : messages.tagChoicesNone()));

  if (from) {
    const left = from.querySelectorAll("button");
    (left[Math.min(at, left.length - 1)] ?? body.querySelector<HTMLElement>(".tag-box button"))?.focus();
  }
}

/** pickedNames returns the tags picked that there still are. */
function pickedNames(): string[] {
  const known = new Set(tags.all().map((t) => t.name));
  return [...picked].filter((name) => known.has(name));
}

function chips(names: string[]): HTMLElement {
  const root = el("div", "tag-chips");
  for (const name of names) {
    const chip = el("button", "tag-chip");
    chip.type = "button";
    chip.title = name;
    chip.append(el("span", "label", name));
    chip.addEventListener("click", () => move(name));
    chip.draggable = true;
    chip.addEventListener("dragstart", (e) => {
      dragged = name;
      e.dataTransfer?.setData("text/plain", name);
      if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
    });
    chip.addEventListener("dragend", () => {
      dragged = undefined;
      for (const b of [pickedBox, choices]) b.classList.remove("over");
    });
    root.append(chip);
  }
  return root;
}

// ---- Selecting ----

/** select changes the selection. The first image selected opens the sidebar,
 * which may be closed again. */
function select(change: () => void) {
  const none = selected.size === 0;
  change();
  say("");
  update();
  if (none && selected.size) rightbar.setOpen(true);
}

function toggle(path: string) {
  select(() => {
    if (!selected.delete(path)) selected.add(path);
    anchor = path;
  });
}

function selectRange(path: string) {
  select(() => {
    for (const p of rangeOf(shown.map((i) => i.path), anchor, path)) selected.add(p);
    anchor = path;
  });
}

function selectAll() {
  select(() => shown.forEach((i) => selected.add(i.path)));
}

function clear() {
  select(() => selected.clear());
}

// ---- Tagging ----

function say(text: string, bad = false) {
  status.textContent = text;
  status.classList.toggle("bad", bad);
}

async function addTags() {
  const names = pickedNames();
  if (busy || names.length === 0) return;
  // As they are listed. The selection may change meanwhile.
  const paths = shown.map((i) => i.path).filter((p) => selected.has(p));
  const at = list;
  busy = true;
  showTags();
  const total = { tagged: 0, failed: [] as string[], error: "" };
  try {
    for (let i = 0; i < paths.length; i += batch) {
      if (at === list) say(messages.tagging(i, paths.length));
      const result = await Tags.addToImages(paths.slice(i, i + batch), names);
      total.tagged += result.tagged;
      total.failed.push(...result.failed);
      total.error ||= result.error ?? "";
    }
    if (at === list) {
      for (const name of names) picked.delete(name);
      say(taggedMessage(total), total.failed.length > 0);
    }
  } catch (err) {
    if (at === list) say(errorText(err), true);
  } finally {
    busy = false;
    showTags();
    await changed();
  }
}
