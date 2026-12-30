// The dialog that manages every tag, by group: to find, create, edit, merge
// and delete them, and the groups.
import { Tags, type Group, type Tag } from "./mygo";
import { anyColor, colorPicker } from "./colorpicker";
import { closeOnBackdrop, el, errorText, icon } from "./dom";
import { messages } from "./locales";
import { byName, splitTags } from "./model";
import * as tags from "./tags";

const $ = <T extends HTMLElement>(selector: string) => document.querySelector<T>(selector)!;

const dialog = $<HTMLDialogElement>("#tag-manager");
const search = $<HTMLInputElement>("#tag-search");
const creating = $("#tag-manager-create");
const problem = $("#tag-manager-error");
const list = $("#tag-manager-list");

/** What is being done, one thing at a time. Groups are given by ID, 0 being
 * no group. */
type Doing =
  | { what: "createTag"; group: number }
  | { what: "createGroup" }
  | { what: "editTag"; tag: string }
  // Another tag has the name typed: into is that tag.
  | { what: "mergeTag"; tag: string; into: string }
  | { what: "deleteTag"; tag: string }
  | { what: "renameGroup"; group: number }
  | { what: "deleteGroup"; group: number };

let doing: Doing | undefined;
let busy = false;
// changed tells that a tag has another name now, or none when it is gone.
let changed: (from: string, to?: string) => Promise<void> = async () => {};

export function init(onChange: typeof changed) {
  changed = onChange;
  $("#close-tag-manager").addEventListener("click", () => dialog.close());
  $("#create-tag").addEventListener("click", () => start({ what: "createTag", group: 0 }));
  $("#create-group").addEventListener("click", () => start({ what: "createGroup" }));
  closeOnBackdrop(dialog);
  search.addEventListener("input", () => {
    doing = undefined;
    render();
  });
  // Escape leaves what is being done first, then the dialog.
  dialog.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || e.isComposing || !doing) return;
    e.preventDefault();
    stop();
  });
}

/** button opens the dialog. */
export function button(): HTMLButtonElement {
  const b = el("button", "icon-button manage-tags");
  b.title = b.ariaLabel = messages.tagManage();
  b.dataset.tTitle = b.dataset.tLabel = "tagManage";
  b.append(icon("sliders"));
  b.type = "button";
  b.addEventListener("click", () => void open());
  return b;
}

async function open() {
  if (dialog.open) return;
  search.value = "";
  doing = undefined;
  problem.hidden = true;
  render();
  dialog.showModal();
  search.focus();
  await tags.refresh();
  if (!doing) render();
}

/** create opens the dialog to create a tag. */
export function create() {
  void open();
  start({ what: "createTag", group: 0 });
}

/** redraw shows the dialog again, in the language of the moment. */
export function redraw() {
  render();
}

function start(next: Doing) {
  doing = next;
  problem.hidden = true;
  render();
  const input = dialog.querySelector<HTMLInputElement>("form input");
  input?.focus();
  input?.select();
  dialog.querySelector(".doing")?.scrollIntoView({ block: "nearest" });
}

/** stop ends what is being done, and leaves the keyboard at a tag. */
function stop(tag = doing && "tag" in doing ? doing.tag : undefined) {
  doing = undefined;
  problem.hidden = true;
  // A new name may not be among those searched for.
  if (tag !== undefined && tags.all().some((t) => t.name === tag) && !matches(tag)) search.value = "";
  render();
  (chipOf(tag) ?? search).focus();
}

function chipOf(tag?: string): HTMLElement | undefined {
  return [...list.querySelectorAll<HTMLElement>(".tag-chip")].find((c) => c.dataset.tag === tag);
}

/** run makes a change; what is being done stays on failure, to correct. */
async function run(change: () => Promise<void>) {
  if (busy) return;
  busy = true;
  problem.hidden = true;
  try {
    await change();
  } catch (err) {
    problem.textContent = errorText(err);
    problem.hidden = false;
  } finally {
    busy = false;
  }
}

const createTags = (input: HTMLInputElement, group: number, color: number) =>
  run(async () => {
    const names = splitTags(input.value);
    if (names.length === 0) names.push(""); // for Go to refuse
    let last: string | undefined;
    try {
      while (names.length) {
        await Tags.create(names[0]!, group, color);
        last = names.shift();
      }
    } catch (err) {
      // What is left is there to be corrected.
      input.value = names.join(", ");
      throw err;
    } finally {
      if (last !== undefined) {
        await tags.refresh();
        renderGroups();
      }
    }
    // As Go keeps it, with single spaces.
    stop(last?.replace(/\s+/g, " "));
  });

const editTag = (tag: Tag, to: string, group: number, color: number) =>
  run(async () => {
    let name = tag.name;
    if (to !== name) {
      const result = await Tags.rename(name, to, false);
      if (result.conflict) return start({ what: "mergeTag", tag: name, into: result.name });
      name = result.name;
      await changed(tag.name, name);
      doing = { what: "editTag", tag: name };
    }
    if (group !== tag.group) {
      await Tags.setGroup(name, group);
      await tags.refresh();
    }
    if (color !== tag.color) {
      await Tags.setColor(name, color);
      await tags.refresh();
    }
    stop(name);
  });

const mergeTag = (tag: string, into: string) =>
  run(async () => {
    const { name } = await Tags.rename(tag, into, true);
    await changed(tag, name);
    stop(name);
  });

const deleteTag = (tag: string) =>
  run(async () => {
    await Tags.delete(tag);
    await changed(tag);
    stop();
  });

const changeGroup = (call: () => Promise<unknown>) =>
  run(async () => {
    await call();
    await tags.refresh();
    stop();
  });

// ---- Rendering ----

const matches = (name: string) => name.toLowerCase().includes(search.value.trim().toLowerCase());

function render() {
  search.placeholder = messages.tagSearch();
  renderCreating();
  renderGroups();
}

function action(text: string, className: string, act?: () => void): HTMLButtonElement {
  const b = el("button", className, text);
  b.type = act ? "button" : "submit";
  if (act) b.addEventListener("click", act);
  return b;
}

function iconAction(name: Parameters<typeof icon>[0], title: string, act: () => void): HTMLButtonElement {
  const b = action("", "icon-button", act);
  b.title = b.ariaLabel = title;
  b.append(icon(name));
  return b;
}

const cancel = () => action(messages.cancel(), "secondary", () => stop());

/** nameForm asks for a name, and what else is given; submit gets the input. */
function nameForm(label: string, value: string, submit: (input: HTMLInputElement) => void, ...rest: HTMLElement[]) {
  const form = el("form", "doing");
  form.noValidate = true; // Go tells what is wrong
  const input = el("input");
  input.value = value;
  input.placeholder = input.ariaLabel = label;
  input.autocomplete = "off";
  form.append(input, ...rest);
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    submit(input);
  });
  return form;
}

function groupSelect(selected: number): HTMLSelectElement {
  const s = el("select");
  s.title = s.ariaLabel = messages.tagGroup();
  for (const g of [{ id: 0, name: messages.groupNone() }, ...sortedGroups()]) {
    const o = el("option", "", g.name);
    o.value = String(g.id);
    o.selected = g.id === selected;
    s.append(o);
  }
  return s;
}

function ask(question: string, ...actions: HTMLElement[]): HTMLElement {
  const root = el("div", "doing");
  const text = el("span", "question", question);
  text.setAttribute("role", "alert");
  root.append(text, ...actions, cancel());
  return root;
}

function renderCreating() {
  creating.replaceChildren();
  if (doing?.what === "createTag") {
    const group = groupSelect(doing.group);
    const colors = colorPicker(anyColor);
    const create = (input: HTMLInputElement) => void createTags(input, Number(group.value), colors.color());
    creating.append(
      nameForm(messages.tagNameHint(), "", create, group, action(messages.create(), ""), cancel(), colors.root),
    );
  } else if (doing?.what === "createGroup") {
    const create = (input: HTMLInputElement) => void changeGroup(() => Tags.createGroup(input.value));
    creating.append(nameForm(messages.groupName(), "", create, action(messages.create(), ""), cancel()));
  }
}

const sortedGroups = () => [...tags.groups()].sort(byName);

function renderGroups() {
  const all = tags.all();
  const groups = sortedGroups();
  const searching = search.value.trim() !== "";
  const sections: HTMLElement[] = [];
  for (const group of [...groups, { id: 0, name: messages.groupNone() }]) {
    const own = all.filter((t) => t.group === group.id);
    // A group found by its name shows all it has.
    const found = group.id && matches(group.name) ? own : own.filter((t) => matches(t.name));
    if (found.length === 0 && (searching ? !group.id || !matches(group.name) : !group.id)) continue;
    sections.push(section(group, own, found));
  }
  if (sections.length) list.replaceChildren(...sections);
  else list.replaceChildren(el("p", "empty muted", searching ? messages.tagsNoMatch() : messages.tagsNoneHint()));
}

function section(group: Group, own: Tag[], found: Tag[]): HTMLElement {
  const root = el("section", "tag-group");
  root.dataset.group = group.id ? group.name : "";
  root.append(groupHead(group, own));

  const chips = el("div", "tag-chips");
  for (const tag of found) {
    const chip = action("", "tag-chip", () => (edited(tag) ? stop() : start({ what: "editTag", tag: tag.name })));
    tags.colored(chip, tag.name);
    chip.dataset.tag = tag.name;
    chip.title = messages.tagEdit(tag.name, tag.count);
    chip.ariaExpanded = String(edited(tag));
    chip.append(el("span", "label", tag.name), el("span", "count", String(tag.count)));
    chips.append(chip);
  }
  if (found.length === 0) chips.append(el("span", "muted", messages.groupEmpty()));
  root.append(chips);

  const tag = found.find(edited);
  if (tag) root.append(tagEditor(tag));
  return root;
}

const edited = (tag: Tag) => !!doing && "tag" in doing && doing.tag === tag.name;

function groupHead(group: Group, own: Tag[]): HTMLElement {
  if (doing?.what === "renameGroup" && doing.group === group.id) {
    const save = (input: HTMLInputElement) => void changeGroup(() => Tags.renameGroup(group.id, input.value));
    return nameForm(messages.groupName(), group.name, save, action(messages.save(), ""), cancel());
  }
  if (doing?.what === "deleteGroup" && doing.group === group.id) {
    const remove = action(messages.tagDelete(), "danger", () => void changeGroup(() => Tags.deleteGroup(group.id)));
    return ask(messages.groupDeleteConfirm(group.name, own.length), remove);
  }
  const head = el("header");
  const name = el("h3", "label", group.name);
  name.title = group.name;
  head.append(name, el("span", "muted", String(own.length)));
  if (group.id) {
    head.append(
      iconAction("plus", messages.tagCreateIn(group.name), () => start({ what: "createTag", group: group.id })),
      iconAction("pencil", messages.groupRename(), () => start({ what: "renameGroup", group: group.id })),
      iconAction("trash", messages.groupDelete(), () => start({ what: "deleteGroup", group: group.id })),
    );
  }
  return head;
}

function tagEditor(tag: Tag): HTMLElement {
  if (doing?.what === "mergeTag") {
    const { into } = doing;
    return ask(
      messages.tagMergeConfirm(into, tag.name),
      action(messages.tagMerge(), "", () => void mergeTag(tag.name, into)),
    );
  }
  if (doing?.what === "deleteTag") {
    return ask(
      messages.tagDeleteConfirm(tag.name, tag.count + tag.others),
      action(messages.tagDelete(), "danger", () => void deleteTag(tag.name)),
    );
  }
  const group = groupSelect(tag.group);
  // The tag shows the color before it is saved.
  const colors = colorPicker(tag.color, (c) => {
    const chip = chipOf(tag.name);
    if (chip) tags.paint(chip, c);
  });
  return nameForm(
    messages.tagNewName(tag.name),
    tag.name,
    (input) => void editTag(tag, input.value, Number(group.value), colors.color()),
    group,
    action(messages.save(), ""),
    cancel(),
    iconAction("trash", messages.tagDelete(), () => start({ what: "deleteTag", tag: tag.name })),
    colors.root,
  );
}
