// The settings of the prompts: for each purpose, which there are, which one is
// in use, and the form that writes one.
import { Prompts, type Prompt, type Prompts as List } from "./mygo";
import { el, errorText } from "./dom";
import { messages } from "./locales";
import { withTabs, type Purpose } from "./purposes";

const panel = document.querySelector<HTMLElement>("#prompts")!;

const intros: Record<Purpose, () => string> = {
  describe: () => messages.promptsDescribeIntro(),
  edit: () => messages.promptsEditIntro(),
};

let purpose: Purpose = "describe";
let known: List = { active: "", prompts: [] };
let problem = "";
// What is being written, or the prompt asked whether to delete.
let draft: Prompt | undefined;
let deleting = "";
let busy = false;
// What was being written on the tabs that don't show.
const left = new Map<Purpose, Prompt>();

export async function init() {
  panel.addEventListener("keydown", (e) => {
    // Escape leaves what is being done first, then the settings. What was
    // written is not lost: the form is there when they open again.
    if (e.key !== "Escape" || e.isComposing || (!draft && !deleting) || changed()) return;
    e.preventDefault();
    leave();
  });
  render();
  await run(() => Prompts.list(purpose));
}

/** redraw shows it again, in the language of the moment. */
export function redraw() {
  render();
}

/** changed tells whether something was written that is not saved. */
function changed(): boolean {
  if (!draft) return false;
  const saved = known.prompts.find((p) => p.id === draft!.id);
  return draft.name !== (saved?.name ?? "") || draft.text !== (saved?.text ?? "");
}

/** show shows the prompts for another purpose. What is being written is there
 * again on return. */
async function show(next: Purpose) {
  if (busy || next === purpose) return;
  if (draft) left.set(purpose, draft);
  else left.delete(purpose);
  purpose = next;
  draft = left.get(next);
  deleting = "";
  known = { active: "", prompts: [] };
  await run(() => Prompts.list(next));
  panel.querySelector<HTMLElement>(".purposes [aria-selected=true]")?.focus();
}

/** run makes a change and shows what is left of it. */
async function run(call: () => Promise<List>): Promise<boolean> {
  if (busy) return false;
  busy = true;
  problem = "";
  render();
  try {
    known = await call();
    return true;
  } catch (err) {
    problem = errorText(err);
    return false;
  } finally {
    busy = false;
    render();
  }
}

function edit(prompt?: Prompt) {
  draft = prompt ? { ...prompt } : { id: "", name: "", text: "" };
  deleting = problem = "";
  render();
  panel.querySelector<HTMLElement>("form [name=name]")!.focus();
}

function leave() {
  draft = undefined;
  deleting = problem = "";
  render();
  panel.querySelector<HTMLElement>("#add-prompt")?.focus();
}

async function save() {
  const saving = draft!;
  if (!(await run(() => Prompts.save(purpose, { ...saving })))) return;
  if (draft === saving) leave();
}

// ---- Rendering ----

function button(text: string, className: string, act: () => void): HTMLButtonElement {
  const b = el("button", className, text);
  b.type = "button";
  b.disabled = busy;
  b.addEventListener("click", act);
  return b;
}

function render() {
  const parts = draft ? [form(draft)] : [head(), list()];
  if (problem) {
    const p = el("p", "error", problem);
    p.setAttribute("role", "alert");
    parts.splice(draft ? 0 : 1, 0, p);
  }
  panel.replaceChildren(...withTabs("prompts", purpose, (next) => void show(next), parts));
}

function head(): HTMLElement {
  const root = el("header", "panel-head");
  const add = button(messages.promptAdd(), "", () => edit());
  add.id = "add-prompt";
  root.append(el("p", "muted", intros[purpose]()), add);
  return root;
}

function list(): HTMLElement {
  if (known.prompts.length === 0) {
    const empty = el("section", "empty");
    empty.append(el("p", "", messages.promptsNone()), el("p", "muted", messages.promptsNoneHint()));
    return empty;
  }
  const rows = el("ul", "folders");
  rows.setAttribute("role", "radiogroup");
  rows.ariaLabel = messages.aiInUse();
  rows.append(...known.prompts.map(row));
  return rows;
}

function row(p: Prompt): HTMLElement {
  const root = el("li", "folder prompt");
  root.dataset.id = p.id;
  if (deleting === p.id) {
    const question = el("span", "question", messages.promptDeleteConfirm(p.name));
    question.setAttribute("role", "alert");
    const actions = el("div", "actions");
    actions.append(
      button(messages.tagDelete(), "danger", () => {
        deleting = "";
        void run(() => Prompts.delete(purpose, p.id));
      }),
      button(messages.cancel(), "secondary", leave),
    );
    root.append(question, actions);
    return root;
  }
  const choice = el("label");
  choice.title = messages.aiUse(p.name);
  const radio = el("input");
  radio.type = "radio";
  radio.name = "prompt-active";
  radio.checked = p.id === known.active;
  radio.disabled = busy;
  radio.addEventListener("change", async () => {
    await run(() => Prompts.use(purpose, p.id));
    panel.querySelector<HTMLElement>(".prompt :checked")?.focus();
  });
  const info = el("div", "info");
  const text = el("span", "muted path", p.text);
  text.title = p.text;
  info.append(el("strong", "path", p.name), text);
  if (p.id === known.active) info.append(el("span", "muted path", messages.aiInUse()));
  choice.append(radio, info);
  const actions = el("div", "actions");
  actions.append(
    button(messages.aiEdit(), "secondary", () => edit(p)),
    button(messages.tagDelete(), "secondary", () => {
      deleting = p.id;
      render();
      panel.querySelector<HTMLElement>(".danger")?.focus();
    }),
  );
  root.append(choice, actions);
  return root;
}

function form(d: Prompt): HTMLElement {
  const root = el("form", "ai-form prompt-form");
  root.append(el("h3", "", d.id ? messages.promptEditTitle() : messages.promptAdd()));
  const field = (label: string, control: HTMLInputElement | HTMLTextAreaElement, name: "name" | "text") => {
    control.name = name;
    control.value = d[name];
    control.addEventListener("input", () => (d[name] = control.value));
    const l = el("label");
    l.append(el("span", "", label), control);
    root.append(l);
  };
  const name = el("input");
  name.autocomplete = "off";
  field(messages.aiName(), name, "name");
  const text = el("textarea");
  text.placeholder = messages.promptTextHint();
  field(messages.promptText(), text, "text");

  const actions = el("div", "actions end");
  const submit = el("button", "", messages.save());
  submit.disabled = busy;
  actions.append(submit, button(messages.cancel(), "secondary", leave));
  root.append(actions);
  root.addEventListener("submit", (e) => {
    e.preventDefault();
    void save();
  });
  return root;
}
