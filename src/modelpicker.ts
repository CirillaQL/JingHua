// The models of an AI provider to use: a field with those selected, and a list
// below it to select more from. A name that is not listed can be typed.
import { el, icon } from "./dom";
import { messages } from "./locales";
import { byName } from "./model";

/** modelPicker edits selected; onChange gets the names after each change. */
export function modelPicker(selected: readonly string[], onChange: (names: string[]) => void) {
  let names = [...selected];
  // Those listed: what the provider has, and what was selected.
  let listed = [...selected];
  let open = false;
  // The row the keyboard is at, or -1.
  let active = -1;

  const root = el("div", "model-picker");
  const field = el("div", "model-field");
  const input = el("input");
  input.name = "model";
  input.autocomplete = "off";
  input.spellcheck = false;
  input.setAttribute("autocapitalize", "off");
  input.setAttribute("role", "combobox");
  input.setAttribute("aria-autocomplete", "list");
  input.setAttribute("aria-controls", "ai-models");
  input.ariaLabel = messages.aiModel();
  const toggle = el("button", "model-toggle");
  toggle.type = "button";
  toggle.tabIndex = -1; // the arrow keys do it
  toggle.title = toggle.ariaLabel = messages.aiModelList();
  toggle.append(icon("chevron"));
  const list = el("div", "model-list");
  list.id = "ai-models";
  list.setAttribute("role", "listbox");
  list.setAttribute("aria-multiselectable", "true");
  list.ariaLabel = messages.aiModelList();
  root.append(field, list);

  const typed = () => input.value.trim();
  const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

  function change(now: string[]) {
    names = now;
    listed = [...new Set([...listed, ...names])];
    onChange([...names]);
    renderField();
    renderList();
  }

  function flip(name: string) {
    input.value = "";
    change(names.includes(name) ? names.filter((n) => n !== name) : [...names, name]);
  }

  /** commit selects what is typed, if anything. */
  function commit() {
    const text = typed();
    if (!text) return;
    input.value = "";
    active = -1;
    const name = listed.find((n) => same(n, text)) ?? text;
    change(names.includes(name) ? names : [...names, name]);
  }

  function setOpen(now: boolean) {
    if (now === open) return;
    open = now;
    active = -1;
    renderList();
    if (open) list.scrollIntoView({ block: "nearest" });
  }

  function renderField() {
    const chips = names.map((name) => {
      const chip = el("span", "model-chip");
      const label = el("span", "label", name);
      label.title = name;
      const remove = el("button", "", "×");
      remove.type = "button";
      remove.title = remove.ariaLabel = messages.tagRemove(name);
      remove.addEventListener("click", () => change(names.filter((n) => n !== name)));
      chip.append(label, remove);
      return chip;
    });
    input.placeholder = names.length ? "" : messages.aiModelHint();
    // The input stays where it is, not to lose the keyboard.
    for (const old of field.querySelectorAll(".model-chip")) old.remove();
    field.prepend(...chips);
  }

  function renderList() {
    const at = list.scrollTop;
    const text = typed();
    const found = listed.filter((n) => n.toLowerCase().includes(text.toLowerCase()));
    found.sort((a, b) => byName({ name: a }, { name: b }));
    const rows = found.map((name) => {
      const row = option(name, () => flip(name));
      row.dataset.model = name;
      row.ariaSelected = String(names.includes(name));
      const check = el("span", "check");
      check.append(icon("check"));
      row.prepend(check);
      return row;
    });
    if (text && !listed.some((n) => same(n, text))) rows.push(option(messages.aiModelAdd(text), commit));
    active = Math.min(active, rows.length - 1);
    rows.forEach((row, i) => {
      row.id = `ai-model-${i}`;
      row.classList.toggle("active", i === active);
    });
    if (rows.length) list.replaceChildren(...rows);
    else list.replaceChildren(el("p", "muted", messages.aiModelsEmpty()));
    list.hidden = !open;
    list.scrollTop = at;
    input.ariaExpanded = String(open);
    if (active >= 0) {
      input.setAttribute("aria-activedescendant", rows[active]!.id);
      rows[active]!.scrollIntoView({ block: "nearest" });
    } else {
      input.removeAttribute("aria-activedescendant");
    }
  }

  function option(text: string, act: () => void): HTMLElement {
    const row = el("div", "model-option");
    row.setAttribute("role", "option");
    row.append(el("span", "label", text));
    row.title = text;
    row.addEventListener("click", act);
    return row;
  }

  // The keyboard stays in the input, whatever is pressed.
  root.addEventListener("mousedown", (e) => {
    if (e.target === input) return;
    e.preventDefault();
    input.focus();
  });
  root.addEventListener("focusout", (e) => {
    if (!root.contains(e.relatedTarget as Node | null)) setOpen(false);
  });
  toggle.addEventListener("click", () => setOpen(!open));
  input.addEventListener("click", () => setOpen(true));
  input.addEventListener("input", () => {
    active = -1;
    setOpen(true);
    renderList();
  });
  input.addEventListener("keydown", (e) => {
    if (e.isComposing) return;
    const rows = list.querySelectorAll<HTMLElement>(".model-option");
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (!open) setOpen(true);
      else if (rows.length) {
        active = e.key === "ArrowDown" ? (active + 1) % rows.length : (active <= 0 ? rows.length : active) - 1;
        renderList();
      }
    } else if (e.key === "Enter" && open && active >= 0) {
      rows[active]!.click();
    } else if (e.key === "Enter" && typed()) {
      commit();
    } else if (e.key === "Escape" && open) {
      e.stopPropagation(); // the form stays
      setOpen(false);
    } else if (e.key === "Backspace" && !input.value && names.length) {
      change(names.slice(0, -1));
    } else {
      return;
    }
    e.preventDefault();
  });

  field.append(input, toggle);
  renderField();
  renderList();

  /** setAvailable tells which models the provider has. */
  function setAvailable(models: readonly string[]) {
    listed = [...new Set([...models, ...names])];
    renderList();
  }
  return { root, commit, setAvailable };
}
