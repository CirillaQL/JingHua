// The tags to add to images: those picked, above, and the others to pick
// from, by group. A click or a drag moves a tag from one box to the other.
import { groupTags } from "./model";
import { el, icon } from "./dom";
import { messages } from "./locales";
import * as tagManager from "./tagmanager";
import * as tags from "./tags";

export type TagPicker = ReturnType<typeof tagPicker>;

/** tagPicker picks tags for onAdd to add; picked is what is picked at first.
 * It is empty until show or setHas is called. */
export function tagPicker(onAdd: (names: string[]) => Promise<void>, picked = new Set<string>()) {
  // The tags the images have already, which there is no use in adding.
  let has: ReadonlySet<string> | undefined;
  // The one being dragged, if any.
  let dragged: string | undefined;
  let busy = false;

  const add = el("button", "", messages.tagAdd());
  add.type = "button";
  add.addEventListener("click", async () => {
    const names = pickedNames();
    if (busy || names.length === 0) return;
    busy = true;
    show();
    try {
      await onAdd(names);
    } finally {
      busy = false;
      show();
    }
  });
  const create = el("button", "icon-button");
  create.type = "button";
  create.title = create.ariaLabel = messages.tagCreate();
  create.append(icon("plus"));
  create.addEventListener("click", () => tagManager.create());
  const pickedBox = box("picked", messages.tagPicked(), true);
  const choices = box("choices", messages.tagChoices(), false);
  const status = el("p", "status");
  status.setAttribute("role", "status");
  const parts = [
    taggingRow(el("h3", "", messages.tagPicked()), add),
    pickedBox,
    status,
    taggingRow(el("h3", "", messages.tagChoices()), create),
    choices,
  ];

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
    show();
  }

  /** offered returns the tags there are that the images don't have. */
  const offered = () => tags.all().filter((t) => !has?.has(t.name));

  function pickedNames(): string[] {
    const names = new Set(offered().map((t) => t.name));
    return [...picked].filter((name) => names.has(name));
  }

  /** show shows the tags picked, and the others by group. */
  function show() {
    const names = pickedNames();
    add.disabled = busy || names.length === 0;

    // The keyboard stays where it was, as the tag it was at goes.
    const from = [pickedBox, choices].find((b) => b.contains(document.activeElement));
    const at = from ? [...from.querySelectorAll("button")].indexOf(document.activeElement as HTMLButtonElement) : -1;

    if (names.length) pickedBox.replaceChildren(chips(names));
    else pickedBox.replaceChildren(el("p", "muted", messages.tagPickHint()));

    const groups = groupTags(offered().filter((t) => !picked.has(t.name)), tags.groups());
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
    if (!groups.length) {
      choices.append(el("p", "muted", tags.all().length ? messages.tagChoicesNoMore() : messages.tagChoicesNone()));
    }

    if (from) {
      const left = from.querySelectorAll("button");
      (left[Math.min(at, left.length - 1)] ?? parts.find((p) => p !== from && p.matches(".tag-box"))?.querySelector("button"))?.focus();
    }
  }

  function chips(names: string[]): HTMLElement {
    const root = el("div", "tag-chips");
    for (const name of names) {
      const chip = tags.colored(el("button", "tag-chip"), name);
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

  /** setHas tells which tags the images have. */
  function setHas(now: ReadonlySet<string>) {
    if (has && has.size === now.size && [...now].every((name) => has!.has(name))) return;
    has = now;
    show();
  }

  /** unpick puts tags back, or all of them. */
  function unpick(names: Iterable<string> = [...picked]) {
    for (const name of names) picked.delete(name);
    show();
  }

  /** renamed keeps a tag picked that has another name now, or none. */
  function renamed(from: string, to?: string) {
    if (picked.delete(from) && to !== undefined) picked.add(to);
    show();
  }

  function say(text: string, bad = false) {
    status.textContent = text;
    status.classList.toggle("bad", bad);
  }

  return { parts, picked, show, setHas, unpick, renamed, say };
}

/** taggingRow is a line above a box. */
export function taggingRow(...parts: HTMLElement[]): HTMLElement {
  const row = el("div", "tagging-row");
  row.append(...parts);
  return row;
}

// Whether what adds tags shows, in a list and at an image alike.
let open = false;

/** disclosure holds what adds tags, under a heading that shows and hides it. */
export function disclosure(heading: "h2" | "h3", ...content: HTMLElement[]): HTMLElement {
  const root = el("div", "disclosure");
  const head = el(heading);
  const toggle = el("button", "disclosure-toggle", messages.tagAddLabel());
  toggle.type = "button";
  toggle.append(icon("chevron"));
  toggle.addEventListener("click", () => {
    open = !open;
    document.querySelectorAll<HTMLElement>(".disclosure").forEach(update);
  });
  head.append(toggle);
  const body = el("div", "disclosure-body");
  body.append(...content);
  root.append(head, body);
  update(root);
  return root;
}

function update(root: HTMLElement) {
  root.querySelector(".disclosure-toggle")!.ariaExpanded = String(open);
  root.querySelector<HTMLElement>(".disclosure-body")!.hidden = !open;
}
