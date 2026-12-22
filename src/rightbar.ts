// The sidebar at the right of a list of images, which holds what tags the
// images selected (selection.ts) and what filters the list (filter.ts).
import { el, icon } from "./dom";
import { messages } from "./locales";

const app = document.querySelector<HTMLElement>("#app")!;
const panel = document.querySelector<HTMLElement>("#rightbar")!;

let open = false;
// Whether a list shows, which the sidebar belongs to.
let listed = false;
let active = false;
let opened = () => {};

export function init(onOpen: () => void) {
  opened = onOpen;
}

export const isOpen = () => open;

export function setOpen(now: boolean) {
  if (now === open) return;
  open = now;
  update();
  if (open) opened();
}

export function setListed(now: boolean) {
  listed = now;
  update();
}

/** setActive tells whether the list is filtered: that goes on while the
 * sidebar is hidden, and the button tells. */
export function setActive(now: boolean) {
  active = now;
  update();
}

/** button shows and hides the sidebar. */
export function button(): HTMLButtonElement {
  const b = el("button", "icon-button");
  b.id = "toggle-rightbar";
  b.type = "button";
  b.append(icon("panelRight"));
  b.addEventListener("click", () => setOpen(!open));
  label(b);
  return b;
}

function label(b: HTMLElement) {
  b.title = b.ariaLabel = open ? messages.hideRightSidebar() : messages.showRightSidebar();
  b.ariaExpanded = String(open);
  b.classList.toggle("active", active);
}

function update() {
  panel.hidden = !open || !listed;
  app.classList.toggle("has-rightbar", !panel.hidden);
  const b = document.getElementById("toggle-rightbar");
  if (b) label(b);
}
