// The tags: the list of all of them, their colors, and the export to XMP
// files.
import { Tags, type ExportResult, type Group, type Image, type Tag } from "./mygo";
import { byName, exportMessage, hexOf, tagPalette, textOn } from "./model";
import { el, errorText } from "./dom";
import { messages } from "./locales";

const section = document.querySelector<HTMLElement>("#tags")!;

let known: Tag[] = [];
let knownGroups: Group[] = [];
let colors = new Map<string, number>();
let selected: string | undefined;
let open: (name: string) => void = () => {};
let changed = () => {};

/** init sets what opens a tag, and what to do when the tags or their groups
 * are others. */
export function init(onOpen: typeof open, onChange: typeof changed) {
  open = onOpen;
  changed = onChange;
}

/** all returns every tag, as last read. */
export const all = (): readonly Tag[] => known;

/** groups returns every group of tags, as last read. */
export const groups = (): readonly Group[] => knownGroups;

/** colored gives e the color of the tag name. */
export function colored<T extends HTMLElement>(e: T, name: string): T {
  e.classList.add("tag-color");
  paint(e, colors.get(name) ?? tagPalette[0]!);
  return e;
}

/** paint gives e a color, and one to its text that can be read on it. */
export function paint(e: HTMLElement, color: number) {
  e.style.setProperty("--tag", hexOf(color));
  e.style.setProperty("--tag-text", hexOf(textOn(color)));
}

/** refresh reads the tags and their groups again. */
export async function refresh() {
  let got: Tag[];
  let gotGroups: Group[];
  try {
    [got, gotGroups] = await Promise.all([Tags.all(), Tags.groups()]);
    got.sort(byName);
  } catch (err) {
    known = [];
    changed();
    section.hidden = false;
    section.replaceChildren(el("h2", "", messages.tags()), el("p", "bad", errorText(err)));
    return;
  }
  const sameGroups = JSON.stringify(gotGroups) === JSON.stringify(knownGroups);
  const sameTags = JSON.stringify(got) === JSON.stringify(known) && section.childElementCount > 0;
  if (sameGroups && sameTags) return;
  knownGroups = gotGroups;
  known = got;
  colors = new Map(got.map((t) => [t.name, t.color]));
  if (!sameTags) render();
  changed();
}

/** select marks the tag shown, if any. */
export function select(name: string | undefined) {
  if (name === selected) return;
  selected = name;
  render();
}

/** redraw shows the list again, in the language of the moment. */
export function redraw() {
  render();
}

function render() {
  // Those no image has are for the dialog of tags, and to be suggested.
  const used = known.filter((t) => t.count > 0);
  section.hidden = used.length === 0;
  const list = el("div", "tag-chips tag-list");
  for (const tag of used) {
    const b = colored(el("button", "tag-chip"), tag.name);
    b.type = "button";
    b.setAttribute("aria-pressed", String(tag.name === selected));
    b.title = tag.name;
    b.append(el("span", "label", tag.name), el("span", "count", String(tag.count)));
    b.addEventListener("click", () => open(tag.name));
    list.append(b);
  }
  section.replaceChildren(el("h2", "", messages.tags()), list);
}

// Whether the buttons that export show. They are hidden for now.
const showExport = false;

/** exportButton exports the tags of images, and tells how it went in status. */
export function exportButton(images: Image[], status: HTMLElement): HTMLButtonElement {
  const b = el("button", "secondary export", messages.exportXMP());
  b.hidden = !showExport;
  b.type = "button";
  b.title = messages.exportHint();
  b.addEventListener("click", async () => {
    b.disabled = true;
    status.className = "status";
    status.textContent = messages.exporting();
    try {
      const result: ExportResult = await Tags.exportXMP(images.map((i) => i.path));
      status.textContent = exportMessage(result);
      if (result.failed.length) status.classList.add("bad");
    } catch (err) {
      status.textContent = errorText(err);
      status.classList.add("bad");
    } finally {
      b.disabled = false;
    }
  });
  return b;
}
