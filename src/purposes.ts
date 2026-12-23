// What the AI is for: the providers and the prompts are apart for each, on
// tabs of their settings.
import { el } from "./dom";
import { messages } from "./locales";

/** As Describe and Edit in internal/ai. */
export type Purpose = "describe" | "edit";

const names: Record<Purpose, () => string> = {
  describe: () => messages.aiDescribe(),
  edit: () => messages.aiEditImages(),
};

/** withTabs returns the tabs, and parts below them, which are for selected.
 * The IDs start with prefix; show is called for another purpose. */
export function withTabs(prefix: string, selected: Purpose, show: (next: Purpose) => void, parts: HTMLElement[]) {
  const tabs = el("div", "purposes");
  tabs.setAttribute("role", "tablist");
  tabs.ariaLabel = messages.aiPurpose();
  const all = Object.keys(names) as Purpose[];
  all.forEach((name, i) => {
    const tab = el("button", "", names[name]());
    tab.type = "button";
    tab.id = `${prefix}-${name}`;
    tab.setAttribute("role", "tab");
    tab.setAttribute("aria-controls", `${prefix}-purpose`);
    tab.ariaSelected = String(name === selected);
    tab.tabIndex = name === selected ? 0 : -1;
    tab.addEventListener("click", () => show(name));
    tab.addEventListener("keydown", (e) => {
      const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
      if (!step) return;
      e.preventDefault();
      show(all[(i + step + all.length) % all.length]!);
    });
    tabs.append(tab);
  });
  const content = el("div", "purpose");
  content.id = `${prefix}-purpose`;
  content.setAttribute("role", "tabpanel");
  content.setAttribute("aria-labelledby", `${prefix}-${selected}`);
  content.append(...parts);
  return [tabs, content];
}
