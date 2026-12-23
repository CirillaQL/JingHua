// The settings of the AI providers: for each purpose, which there are, which
// one is in use, and the form that sets one up. An API key only goes from here to Go, never back.
import { AI, type Draft, type Provider, type Providers } from "./mygo";
import { el, errorText, icon } from "./dom";
import { messages } from "./locales";
import { modelPicker } from "./modelpicker";

const panel = document.querySelector<HTMLElement>("#ai")!;

// The kinds of API, with the address each usually has.
const kinds = {
  openai: { name: () => messages.aiKindOpenAI(), short: "OpenAI", url: "https://api.openai.com/v1" },
  anthropic: { name: () => messages.aiKindAnthropic(), short: "Anthropic", url: "https://api.anthropic.com/v1" },
  gemini: { name: () => messages.aiKindGemini(), short: "Gemini", url: "https://generativelanguage.googleapis.com/v1beta" },
};
type Kind = keyof typeof kinds;

// What providers are for. Each has a list of its own, on a tab.
const purposes = {
  describe: { name: () => messages.aiDescribe(), intro: () => messages.aiDescribeIntro(), kinds: ["openai", "anthropic", "gemini"] },
  // Anthropic has no models that make images.
  edit: { name: () => messages.aiEditImages(), intro: () => messages.aiEditImagesIntro(), kinds: ["openai", "gemini"] },
} satisfies Record<string, { name: () => string; intro: () => string; kinds: Kind[] }>;
type Purpose = keyof typeof purposes;

let purpose: Purpose = "describe";
let known: Providers = { active: "", providers: [] };
let problem = "";
// What is being filled in, or the provider asked whether to delete.
let draft: Draft | undefined;
let deleting = "";
let busy = false;
// What the form tells, and the models to suggest there.
type Status = { text: string; kind?: "ok" | "bad" };
let status: Status = { text: "" };
let models: string[] = [];
let picker: ReturnType<typeof modelPicker> | undefined;
// Gives up the test under way.
let testing: AbortController | undefined;
// What was being filled in on the tabs that don't show.
const left = new Map<Purpose, { draft: Draft; models: string[] }>();

export async function init() {
  panel.addEventListener("keydown", (e) => {
    // Escape leaves what is being done first, then the settings.
    if (e.key !== "Escape" || e.isComposing || (!draft && !deleting)) return;
    e.preventDefault();
    leave();
  });
  render();
  await run(() => AI.providers(purpose));
}

/** show shows the providers for another purpose. What is being filled in is
 * there again on return. */
async function show(next: Purpose) {
  if (busy || next === purpose) return;
  testing?.abort();
  if (draft) left.set(purpose, { draft, models });
  else left.delete(purpose);
  purpose = next;
  ({ draft, models } = left.get(next) ?? { draft: undefined, models: [] });
  deleting = "";
  status = { text: "" };
  known = { active: "", providers: [] };
  await run(() => AI.providers(next));
  panel.querySelector<HTMLElement>(".purposes [aria-selected=true]")?.focus();
}

/** redraw shows it again, in the language of the moment. */
export function redraw() {
  status = { text: "" };
  render();
}

/** run makes a change and shows what is left of it. */
async function run(call: () => Promise<Providers>): Promise<boolean> {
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

function edit(provider?: Provider) {
  draft = provider
    ? { id: provider.id, kind: provider.kind, name: provider.name, baseURL: provider.baseURL, models: provider.models, key: "" }
    : { id: "", kind: "openai", name: "", baseURL: kinds.openai.url, models: [], key: "" };
  deleting = problem = "";
  status = { text: "" };
  models = [];
  render();
  panel.querySelector<HTMLElement>("form [name=name]")!.focus();
}

function leave() {
  testing?.abort();
  draft = undefined;
  deleting = problem = "";
  render();
  panel.querySelector<HTMLElement>("#add-provider")?.focus();
}

async function save() {
  const saving = draft!;
  testing?.abort();
  const name = saving.name.trim() || kinds[saving.kind as Kind].short;
  if (!(await run(() => AI.save(purpose, { ...saving, name })))) return;
  if (draft === saving) leave();
}

async function test() {
  const tested = draft!;
  testing?.abort();
  const now = (testing = new AbortController());
  const tell = (text: string, kind?: Status["kind"]) => {
    status = { text, kind };
    showStatus();
  };
  tell(messages.aiTesting());
  try {
    const got = await AI.models.with({ signal: now.signal })(purpose, { ...tested });
    if (now.signal.aborted || draft !== tested) return;
    models = got;
    picker?.setAvailable(models);
    tell(messages.aiTestOK(got.length), "ok");
  } catch (err) {
    if (!now.signal.aborted && draft === tested) tell(errorText(err), "bad");
  } finally {
    if (testing === now) {
      testing = undefined;
      showStatus();
    }
  }
}

/** untested forgets what a test told, as it was of another server or key. */
function untested() {
  testing?.abort();
  status = { text: "" };
  showStatus();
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
  const parts = draft ? [form(draft)] : [head(), ...list()];
  if (problem) {
    const p = el("p", "error", problem);
    p.setAttribute("role", "alert");
    parts.splice(1, 0, p);
  }
  const content = el("div", "purpose");
  content.id = "ai-purpose";
  content.setAttribute("role", "tabpanel");
  content.setAttribute("aria-labelledby", `ai-${purpose}`);
  content.append(...parts);
  panel.replaceChildren(tabs(), content);
  if (draft) {
    showStatus();
  }
}

/** tabs is what the providers are for, to choose from. */
function tabs(): HTMLElement {
  const root = el("div", "purposes");
  root.setAttribute("role", "tablist");
  root.ariaLabel = messages.aiPurpose();
  const all = Object.keys(purposes) as Purpose[];
  all.forEach((name, i) => {
    const tab = el("button", "", purposes[name].name());
    tab.type = "button";
    tab.id = `ai-${name}`;
    tab.setAttribute("role", "tab");
    tab.setAttribute("aria-controls", "ai-purpose");
    tab.ariaSelected = String(name === purpose);
    tab.tabIndex = name === purpose ? 0 : -1;
    tab.addEventListener("click", () => void show(name));
    tab.addEventListener("keydown", (e) => {
      const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
      if (!step) return;
      e.preventDefault();
      void show(all[(i + step + all.length) % all.length]!);
    });
    root.append(tab);
  });
  return root;
}

function head(): HTMLElement {
  const root = el("header", "panel-head");
  const add = button(messages.aiAdd(), "", () => edit());
  add.id = "add-provider";
  root.append(el("p", "muted", purposes[purpose].intro()), add);
  return root;
}

function list(): HTMLElement[] {
  if (known.providers.length === 0) {
    const empty = el("section", "empty");
    empty.append(el("p", "", messages.aiNone()), el("p", "muted", messages.aiNoneHint()));
    return [empty];
  }
  const rows = el("ul", "folders providers");
  rows.setAttribute("role", "radiogroup");
  rows.ariaLabel = messages.aiInUse();
  rows.append(...known.providers.map(row));
  return [rows];
}

function row(p: Provider): HTMLElement {
  const root = el("li", "folder provider");
  root.dataset.id = p.id;
  if (deleting === p.id) {
    const question = el("span", "question", messages.aiDeleteConfirm(p.name));
    question.setAttribute("role", "alert");
    const actions = el("div", "actions");
    actions.append(
      button(messages.tagDelete(), "danger", () => {
        deleting = "";
        void run(() => AI.delete(purpose, p.id));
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
  radio.name = "ai-active";
  radio.checked = p.id === known.active;
  radio.disabled = busy;
  radio.addEventListener("change", async () => {
    await run(() => AI.use(purpose, p.id));
    panel.querySelector<HTMLElement>(".provider :checked")?.focus();
  });
  const info = el("div", "info");
  const name = el("strong", "path", p.name);
  const where = el("span", "muted path", `${kinds[p.kind as Kind]?.short ?? p.kind} · ${p.baseURL}`);
  where.title = p.baseURL;
  const parts = [p.models.join(", ") || messages.aiModelNone(), p.hasKey ? messages.aiKeyKept() : messages.aiKeyNone()];
  if (p.id === known.active) parts.unshift(messages.aiInUse());
  info.append(name, where, el("span", p.models.length ? "muted path" : "warn path", parts.join(" · ")));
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

function form(d: Draft): HTMLElement {
  const root = el("form", "ai-form");
  root.append(el("h3", "", d.id ? messages.aiEditTitle() : messages.aiAdd()));
  const kept = known.providers.find((p) => p.id === d.id)?.hasKey;

  const field = (label: string, control: HTMLElement) => {
    const l = el("label");
    l.append(el("span", "", label), control);
    root.append(l);
  };
  const text = (name: "name" | "baseURL" | "key", label: string, placeholder = "") => {
    const input = el("input");
    input.name = name;
    input.type = name === "key" ? "password" : "text";
    input.value = d[name];
    input.placeholder = placeholder;
    input.autocomplete = "off";
    input.spellcheck = false;
    input.setAttribute("autocapitalize", "off");
    input.addEventListener("input", () => {
      d[name] = input.value;
      if (name !== "name") untested();
    });
    field(label, input);
    return input;
  };

  const kind = el("select");
  kind.name = "kind";
  for (const value of purposes[purpose].kinds) {
    const o = el("option", "", kinds[value].name());
    o.value = value;
    o.selected = value === d.kind;
    kind.append(o);
  }
  field(messages.aiKind(), kind);
  const name = text("name", messages.aiName(), kinds[d.kind as Kind].short);
  const url = text("baseURL", messages.aiURL(), kinds[d.kind as Kind].url);
  kind.addEventListener("change", () => {
    const next = kinds[kind.value as Kind];
    // An address the user typed stays.
    if (!d.baseURL.trim() || Object.values(kinds).some((k) => k.url === d.baseURL.trim())) d.baseURL = url.value = next.url;
    d.kind = kind.value;
    name.placeholder = next.short;
    url.placeholder = next.url;
    models = [];
    picker?.setAvailable(models);
    untested();
  });
  text("key", messages.aiKey(), kept ? messages.aiKeyKeep() : messages.aiKeyHint());
  root.append(el("p", "muted tip", messages.aiKeyNote()));
  const choice = modelPicker(d.models, (names) => (d.models = names));
  choice.setAvailable(models);
  picker = choice;
  // No label, as a press on it would go to a button in there.
  const row = el("div", "field");
  row.append(el("span", "", messages.aiModel()), choice.root);
  root.append(row);

  const told = el("p", "status");
  told.setAttribute("role", "status");
  const actions = el("div", "actions");
  const submit = el("button", "", messages.save());
  submit.disabled = busy;
  const check = button(messages.aiTest(), "secondary test", () => void test());
  actions.append(check, submit, button(messages.cancel(), "secondary", leave));
  root.append(told, actions);
  root.addEventListener("submit", (e) => {
    e.preventDefault();
    choice.commit(); // a name typed counts, without Return too
    void save();
  });
  return root;
}

function showStatus() {
  const told = panel.querySelector(".ai-form .status");
  if (!told) return;
  told.replaceChildren(...(status.kind === "ok" ? [icon("check")] : []), status.text);
  told.classList.toggle("ok", status.kind === "ok");
  told.classList.toggle("bad", status.kind === "bad");
  panel.querySelector<HTMLButtonElement>(".ai-form .test")!.disabled = busy || !!testing;
}
