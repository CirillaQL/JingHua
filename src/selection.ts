// The images selected in a list, and what tags them all, in the sidebar at its
// right.
import { Tags, type Image } from "./mygo";
import { rangeOf, taggedMessage } from "./model";
import { el, errorText, icon } from "./dom";
import { messages } from "./locales";
import * as filter from "./filter";
import * as rightbar from "./rightbar";
import { disclosure, taggingRow, tagPicker } from "./tagpicker";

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
let changed: () => Promise<void> = async () => {};

const body = el("div", "tagging-body");
const hint = el("p", "muted");
let count = el("span");
let picker = tagPicker(addTags);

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
  picker.say("");
  picker.unpick();
  update();
}

/** renamed keeps a tag picked that has another name now, or none. */
export function renamed(from: string, to?: string) {
  picker.renamed(from, to);
}

/** showTags shows the tags to add again, as those there are now. */
export function showTags() {
  picker.show();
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

/** update shows what is selected, in the tiles and the sidebar, and the tags
 * to add to it. */
export function update() {
  content.classList.toggle("selecting", selected.size > 0);
  for (const tile of content.querySelectorAll<HTMLElement>(".tile")) {
    tile.ariaPressed = String(selected.has(tile.dataset.path!));
  }
  count.textContent = messages.selected(selected.size);
  body.hidden = selected.size === 0;
  hint.hidden = !body.hidden;
  // A tag that only some have is there to add to the others.
  picker.setHas(filter.commonTagsOf(selected));
}

/** redraw makes the section again, in the language of the moment. */
export function redraw() {
  count = el("span", "selected-count");
  count.setAttribute("role", "status");
  const button = (text: string, act: () => void) => {
    const b = el("button", "secondary", text);
    b.type = "button";
    b.addEventListener("click", act);
    return b;
  };
  picker = tagPicker(addTags, picker.picked);
  body.replaceChildren(
    taggingRow(count, button(messages.selectAll(), selectAll), button(messages.selectNone(), clear)),
    ...picker.parts,
  );
  hint.textContent = messages.tagSelectHint();
  section.replaceChildren(disclosure("h2", hint, body));
  picker.show();
  update();
}

// ---- Selecting ----

/** select changes the selection. The first image selected opens the sidebar,
 * which may be closed again. */
function select(change: () => void) {
  const none = selected.size === 0;
  change();
  picker.say("");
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

async function addTags(names: string[]) {
  // As they are listed. The selection may change meanwhile.
  const paths = shown.map((i) => i.path).filter((p) => selected.has(p));
  const at = list;
  const say = (text: string, bad = false) => {
    if (at === list) picker.say(text, bad);
  };
  const total = { tagged: 0, failed: [] as string[], error: "" };
  let done = false;
  try {
    for (let i = 0; i < paths.length; i += batch) {
      say(messages.tagging(i, paths.length));
      const result = await Tags.addToImages(paths.slice(i, i + batch), names);
      total.tagged += result.tagged;
      total.failed.push(...result.failed);
      total.error ||= result.error ?? "";
    }
    say(taggedMessage(total), total.failed.length > 0);
    done = true;
  } catch (err) {
    say(errorText(err), true);
  }
  await changed();
  // Only now, for them not to show among the others in between.
  if (done && at === list) picker.unpick(names);
}
