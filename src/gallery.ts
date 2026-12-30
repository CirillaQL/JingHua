import { el, icon } from "./dom";
import { messages } from "./locales";
import { inside, parentOf, type GallerySort } from "./model";
import type { Folder } from "./mygo";

type Location = { kind: "folder"; path: string } | { kind: "tag"; name: string };
const navigation = document.querySelector<HTMLElement>("#navigation")!;
const footer = document.querySelector<HTMLElement>("#gallery-status")!;
const search = el("input");
search.type = "search";
const zoom = el("input");
zoom.type = "range";
zoom.min = "120";
zoom.max = "300";
zoom.step = "10";
zoom.value = "180";
zoom.oninput = () => document.querySelector<HTMLElement>("#content")!.style.setProperty("--tile", zoom.value + "px");

const history: Location[] = [];
let index = -1;
let order: GallerySort = "modified";
const same = (a: Location | undefined, b: Location) =>
  a?.kind === "folder" ? b.kind === "folder" && a.path === b.path : b.kind === "tag" && a?.name === b.name;

export function gallery(on: { go: (location: Location) => void; refresh: () => void }) {
  search.oninput = on.refresh;
  const navButton = (step: number, title: string) => {
    const b = el("button", "icon-button");
    b.ariaLabel = b.title = title;
    b.append(icon("chevron"));
    b.disabled = !history[index + step];
    b.onclick = () => {
      index += step;
      search.value = "";
      on.go(history[index]!);
    };
    return b;
  };
  const current = el("span", "current-path");
  const path = el("div", "breadcrumbs");
  const box = el("label", "gallery-search");
  box.append(icon("search"), search);
  const selected = el("span");
  selected.id = "gallery-selection";
  const total = el("span");
  const slider = el("label");
  slider.append(icon("grid"), zoom, icon("grid"));
  footer.append(selected, total, slider);

  let rendered: { at: Location; roots: Folder[]; language: string } | undefined;
  function show(at: Location | null, roots: Folder[]) {
    navigation.hidden = footer.hidden = !at;
    if (!at) return;
    const language = document.documentElement.lang;
    if (rendered?.at === at && rendered.roots === roots && rendered.language === language) return;
    rendered = { at, roots, language };
    if (!same(history[index], at)) {
      search.value = "";
      history.splice(++index, Infinity, { ...at });
    }
    // Back and forward never visit a folder after access was removed.
    for (let i = history.length - 1; i >= 0; i--) {
      const entry = history[i]!;
      if (entry.kind === "folder" && !roots.some(r => inside(entry.path, r.path))) {
        history.splice(i, 1);
        if (i <= index) index--;
      }
    }
    path.replaceChildren(icon("folder"));
    if (at.kind === "folder") {
      const root = roots.find(r => inside(at.path, r.path));
      if (root && at.path !== root.path) {
        const parent = parentOf(at.path);
        const b = el("button", "path-parent", parent === root.path ? root.name : parent.split(/[\\/]/).pop());
        b.title = parent;
        b.onclick = () => on.go({ kind: "folder", path: parent });
        path.append(b, icon("chevron"));
      }
      current.textContent = root?.path === at.path ? root.name : at.path.split(/[\\/]/).pop() || at.path;
    } else current.textContent = messages.tagTitle(at.name);
    path.append(current);
    search.ariaLabel = search.placeholder = messages.gallerySearch();
    zoom.ariaLabel = zoom.title = messages.galleryZoom();
    // Keep the search field mounted during composition and filtering.
    if (!navigation.childElementCount) navigation.append(path, box);
    navigation.querySelectorAll(":scope > button").forEach(b => b.remove());
    navigation.prepend(navButton(-1, messages.galleryBack()), navButton(1, messages.galleryForward()));
  }

  function sort() {
    const label = el("label", "sort-order");
    const select = el("select");
    select.ariaLabel = messages.gallerySort();
    select.add(new Option(messages.detailModified(), "modified"));
    select.add(new Option(messages.detailName(), "name"));
    select.add(new Option(messages.detailSize(), "size"));
    select.value = order;
    select.onchange = () => {
      order = select.value as GallerySort;
      on.refresh();
    };
    label.append(icon("sort"), select, icon("chevron"));
    return label;
  }

  function renamed(from: string, to?: string) {
    for (let i = history.length - 1; i >= 0; i--) {
      const entry = history[i]!;
      if (entry.kind !== "tag" || entry.name !== from) continue;
      if (to !== undefined) history[i] = { kind: "tag", name: to };
      else {
        history.splice(i, 1);
        if (i <= index) index--;
      }
    }
    rendered = undefined;
  }

  return {
    show, sort, renamed,
    query: () => search.value.trim(),
    order: () => order,
    count: (n: number) => total.textContent = messages.galleryTotal(n),
  };
}
