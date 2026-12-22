// The tags: the list of all of them, the editor of an image's, and the
// export to XMP files.
import { Tags, type ExportResult, type Group, type Image, type Tag } from "./mygo";
import { byName, exportMessage, splitTags } from "./model";
import { el, errorText } from "./dom";
import { messages } from "./locales";

const section = document.querySelector<HTMLElement>("#tags")!;
const suggestions = document.querySelector<HTMLDataListElement>("#tag-names")!;

let known: Tag[] = [];
let knownGroups: Group[] = [];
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
  const list = el("div", "tag-list");
  for (const tag of used) {
    const b = el("button", "tag-row");
    b.type = "button";
    b.setAttribute("aria-pressed", String(tag.name === selected));
    b.title = tag.name;
    b.append(el("span", "label", tag.name), el("span", "count", String(tag.count)));
    b.addEventListener("click", () => open(tag.name));
    list.append(b);
  }
  section.replaceChildren(el("h2", "", messages.tags()), list);
  suggestions.replaceChildren(
    ...known.map((t) => {
      const o = el("option");
      o.value = t.name;
      return o;
    }),
  );
}

/** editor shows the tags of image, to add to and remove from. */
export function editor(image: Image): HTMLElement {
  const root = el("section", "tag-editor");
  const chips = el("div", "chips");
  const form = el("form");
  const input = el("input");
  input.placeholder = messages.tagAddHint();
  input.setAttribute("aria-label", messages.tagAddLabel());
  input.setAttribute("list", suggestions.id);
  input.autocomplete = "off";
  const add = el("button", "secondary", messages.tagAdd());
  form.append(input, add);
  const problem = el("p", "bad");
  problem.setAttribute("role", "alert");
  problem.hidden = true;
  root.append(el("h2", "", messages.tags()), chips, form, problem);

  const show = (names: string[]) => {
    chips.replaceChildren(
      ...names.sort((a, b) => byName({ name: a }, { name: b })).map((name) => {
        const chip = el("span", "chip");
        const label = el("span", "label", name);
        label.title = name;
        const remove = el("button", "", "×");
        remove.type = "button";
        remove.title = remove.ariaLabel = messages.tagRemove(name);
        remove.addEventListener("click", () => run(() => Tags.remove(image.path, name)));
        chip.append(label, remove);
        return chip;
      }),
    );
    if (names.length === 0) chips.append(el("span", "muted", messages.tagsNone()));
  };

  // Changes run one after the other, so that the last answer is the last
  // state.
  let queue = Promise.resolve(true);
  const run = (call: () => Promise<string[]>) =>
    (queue = queue.then(async () => {
      problem.hidden = true;
      try {
        show(await call());
        return true;
      } catch (err) {
        problem.textContent = errorText(err);
        problem.hidden = false;
        return false;
      } finally {
        await refresh();
      }
    }));

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const names = splitTags(input.value);
    input.value = "";
    const failed: string[] = [];
    for (const name of names) if (!(await run(() => Tags.add(image.path, name)))) failed.push(name);
    // What failed comes back to be corrected, unless more was typed.
    if (failed.length && !input.value) input.value = failed.join(", ");
  });
  void run(() => Tags.of(image.path));
  return root;
}

/** exportButton exports the tags of images, and tells how it went in status. */
export function exportButton(images: Image[], status: HTMLElement): HTMLButtonElement {
  const b = el("button", "secondary export", messages.exportXMP());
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
