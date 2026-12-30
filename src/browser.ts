// The three panes: the tree of folders, the folder's images or
// the one image selected, and that image's details.
import { Library, Tags, type Folder, type Image, type Listing, type TagImages } from "./mygo";
import { byFolder, byName, formatOf, formatSize, imageURL, inside, parentOf, sorted, thumbnailURL } from "./model";
import { el, errorText, icon } from "./dom";
import * as comfyui from "./comfyui";
import * as describe from "./describe";
import * as editing from "./editor";
import { gallery } from "./gallery";
import { inspector } from "./inspector";
import { layoutGallery } from "./masonry";
import * as filter from "./filter";
import { messages } from "./locales";
import * as rightbar from "./rightbar";
import * as selecting from "./selection";
import * as tagEditor from "./tageditor";
import * as tagManager from "./tagmanager";
import * as tags from "./tags";
import * as versions from "./versions";

type Selection =
  | { kind: "folder"; path: string }
  | { kind: "tag"; name: string }
  // tag is the tag whose images it was opened from, if any.
  | { kind: "image"; image: Image; dir: string; tag?: string };

const $ = <T extends HTMLElement>(selector: string) => document.querySelector<T>(selector)!;

const app = $("#app");
const tree = $("#tree");
const content = $("#content");
const details = $("#details");

let roots: Folder[] = [];
let selection: Selection | null = null;
const expanded = new Set<string>();
const listings = new Map<string, Listing>();
const errors = new Map<string, string>();
const rows = new Map<string, HTMLElement>();
// The image shown last, which its folder scrolls to on the way back.
let lastImage = "";
// The list whose grid was drawn last.
let gridOf: string | undefined;
let stopLayout: (() => void) | undefined;
// Whether the image metadata list in the details sidebar is expanded.
let detailsInfoOpen = false;

// The images of the tag shown last, or why they can't be.
let tagged: { name: string; images?: TagImages; error?: string } | null = null;

// The images in the subfolders of the folder selected last: whether there are
// any, and, once asked for, all of them.
let nested: { path: string; any: boolean; all: boolean; loading: boolean; images: Image[]; unread: number; error: string } | null =
  null;
// Gives up the search under way.
let searching: AbortController | undefined;

const selectedPath = () =>
  selection?.kind === "image" ? selection.image.path : selection?.kind === "folder" ? selection.path : undefined;

/** treePath is the folder the tree marks: an image's is the one that holds it. */
const treePath = () => (selection?.kind === "image" ? selection.dir : selectedPath());

// ---- Data ----

/** load reads a folder again and reports whether what it holds changed. */
async function load(path: string): Promise<boolean> {
  const before = JSON.stringify(listings.get(path)) + errors.get(path);
  try {
    listings.set(path, sorted(await Library.browse(path)));
    errors.delete(path);
  } catch (err) {
    listings.delete(path);
    errors.set(path, errorText(err));
  }
  return before !== JSON.stringify(listings.get(path)) + errors.get(path);
}

/** loadNested reads again what the subfolders of the folder at path have: all
 * their images if those show, or else whether there are any. It reports
 * whether the images changed. */
async function loadNested(path: string): Promise<boolean> {
  searching?.abort();
  const search = (searching = new AbortController());
  if (nested?.path !== path) {
    nested = { path, any: false, all: false, loading: false, images: [], unread: 0, error: "" };
  }
  const now = nested;
  const before = JSON.stringify(now.images);
  try {
    if (now.all) {
      const got = await Library.browseNested.with({ signal: search.signal })(path);
      if (search.signal.aborted) return false;
      now.images = byFolder(got.images);
      now.unread = got.unread;
      now.any = now.all = now.images.length > 0;
    } else {
      const any = await Library.hasNested.with({ signal: search.signal })(path);
      if (search.signal.aborted) return false;
      now.any = any;
    }
    now.error = "";
  } catch (err) {
    if (search.signal.aborted) return false;
    // Not worth a word unless asked for: the folder tells its own problems.
    now.error = now.all ? errorText(err) : "";
    if (now.images.length === 0) now.all = false;
  }
  now.loading = false;
  if (nested !== now) return false;
  renderPanes();
  return before !== JSON.stringify(now.images);
}

/** showNested shows the images in the subfolders too, or no longer. */
async function showNested(all: boolean) {
  if (!nested) return;
  Object.assign(nested, { all, loading: all, images: [], unread: 0, error: "" });
  renderPanes();
  await loadNested(nested.path);
  void filter.refresh();
}

/** nestedOf is what is known of the subfolders of the folder at path. */
const nestedOf = (path: string) => (nested?.path === path ? nested : undefined);

/** imagesOf returns the images that show for the folder at path. */
function imagesOf(path: string): Image[] | undefined {
  const own = listings.get(path)?.images;
  const more = nestedOf(path)?.images;
  return own && more?.length ? [...own, ...more] : own;
}

async function toggle(path: string, open = !expanded.has(path)) {
  if (open === expanded.has(path)) return;
  if (open) expanded.add(path);
  else expanded.delete(path);
  renderTree();
  if (open && !listings.has(path)) {
    await load(path);
    renderTree();
  }
}

async function selectFolder(path: string) {
  selection = { kind: "folder", path };
  expanded.add(path);
  if (nested?.path !== path) nested = null;
  render();
  void loadNested(path);
  if (await load(path)) render();
  // Tags may have changed, as in the image it was left for.
  void filter.refresh();
}

/** loadTag reads the images of a tag again. */
async function loadTag(name: string) {
  let got: typeof tagged;
  try {
    const images = await Tags.images(name);
    images.images.sort(byName);
    got = { name, images };
  } catch (err) {
    got = { name, error: errorText(err) };
  }
  // Another tag may have been opened meanwhile.
  if (selection?.kind === "tag" && selection.name === name) tagged = got;
}

async function selectTag(name: string) {
  selection = { kind: "tag", name };
  nested = null;
  searching?.abort();
  if (tagged?.name !== name) tagged = null;
  render();
  await loadTag(name);
  renderPanes();
  void filter.refresh();
}

/** tagChanged shows what is left after the tag from became to, or went away. */
async function tagChanged(from: string, to?: string) {
  await tags.refresh();
  filter.renamed(from, to);
  selecting.renamed(from, to);
  tagEditor.renamed(from, to);
  await filter.refresh();
  toolbar.renamed(from, to);
  if (selection?.kind !== "tag") return renderPanes();
  if (selection.name === from) {
    if (to !== undefined) await selectTag(to);
    else if (roots[0]) await selectFolder(roots[0].path);
  } else if (selection.name === to) {
    // Another was merged into the one shown.
    await loadTag(to);
    renderPanes();
  }
}

function selectImage(image: Image, dir: string, tag?: string, edit = false) {
  selection = { kind: "image", image, dir, tag };
  markSelected();
  renderPanes();
  if (edit && editing.canEdit(image)) editImage(image, dir, tag);
}

/**
 * setRoots shows folders as the tree's roots, and reads the open folders
 * again, as they may have changed while the app was in the background.
 */
export async function setRoots(folders: Folder[]) {
  const state = () => JSON.stringify([roots, selection, [...expanded]]);
  const before = state();
  roots = folders;
  const granted = (path: string) => roots.some((r) => inside(path, r.path));
  for (const path of [...expanded, ...listings.keys(), ...errors.keys()]) {
    if (granted(path)) continue;
    expanded.delete(path);
    listings.delete(path);
    errors.delete(path);
  }
  const path = selectedPath();
  if (path !== undefined && !granted(path)) selection = null;
  if (!selection && roots[0]) {
    selection = { kind: "folder", path: roots[0].path };
    expanded.add(roots[0].path);
  }
  // Making the rows anew for nothing would lose a click under way, as the
  // one that brings the window to the front.
  if (state() !== before || !shown) render();

  const open = new Set(expanded);
  if (selection?.kind === "image") open.add(selection.dir);
  if (selection?.kind === "folder") open.add(selection.path);
  const reading = [...open].map(load);
  const folder = selection?.kind === "tag" || (selection?.kind === "image" && selection.tag) ? undefined : treePath();
  if (folder !== undefined) {
    const more = loadNested(folder);
    // Only what shows is worth waiting for.
    if (nestedOf(folder)?.all) reading.push(more);
  }
  const changed = await Promise.all(reading);
  // After the folders, which find the images moved.
  await tags.refresh();
  if (selection?.kind === "tag") {
    await loadTag(selection.name);
    renderPanes();
  }
  void filter.refresh();
  if (!changed.includes(true)) return;

  // The image selected may have been edited, or be gone.
  if (selection?.kind === "image") {
    const { dir, image, tag } = selection;
    // A list has only the current one of several versions.
    const now = imagesOf(dir)?.find((i) => i.path === image.path) ?? (await versions.find(image.path));
    if (selection.kind !== "image" || selection.image !== image) return; // another opened meanwhile
    if (now) selection = { kind: "image", image: now, dir, tag };
    else if (tag) return selectTag(tag);
    else selection = { kind: "folder", path: dir };
  }
  render();
}

/** redraw shows everything again, in the language of the moment. */
export function redraw() {
  shown = "";
  inspected = undefined;
  rightbar.inspect();
  tags.redraw();
  tagManager.redraw();
  comfyui.redraw();
  filter.redraw();
  selecting.redraw();
  render();
}

const toolbar = gallery({
  go: (at) => at.kind === "folder" ? void selectFolder(at.path) : void selectTag(at.name),
  refresh: renderPanes,
});

let inspected: Image | undefined;
function inspect(image?: Image) {
  if (inspected === image) return;
  inspected = image;
  if (!image) return rightbar.inspect();
  const at = selection;
  rightbar.inspect(inspector(image, {
    close: selecting.clear,
    open: (version, edit) => {
      const dir = at?.kind === "folder" ? at.path : parentOf(version.path);
      selectImage(version, dir, at?.kind === "tag" ? at.name : undefined, edit);
    },
    edited: async () => {
      if (at?.kind === "tag" && selection === at) await loadTag(at.name);
      await filter.refresh();
      renderPanes();
    },
  }));
}

function markTags() {
  for (const tile of content.querySelectorAll<HTMLElement>(".tile")) {
    const dots = tile.querySelector<HTMLElement>(".tag-dots")!;
    const names = filter.imageTags(tile.dataset.path!);
    dots.title = names.join(", ");
    dots.replaceChildren(...names.slice(0, 3).map(name => tags.colored(el("i"), name)));
  }
}

let openAISettings = () => {};

export function init(on: { openAISettings?: () => void } = {}) {
  openAISettings = on.openAISettings ?? (() => {});
  comfyui.init();
  tags.init(
    (name) => void selectTag(name),
    () => {
      selecting.showTags();
      tagEditor.reload();
      filter.redraw(); // in the colors of now
    },
  );
  tagManager.init(tagChanged);
  $(".tags .side-heading").append(tagManager.button());
  filter.init(renderPanes, () => {
    selecting.update();
    markTags();
  });
  rightbar.init(() => void filter.refresh());
  selecting.init(async () => {
    await tags.refresh();
    await filter.refresh();
  }, inspect);
}

// ---- Tree ----

function render() {
  renderTree();
  renderPanes();
}

function row(path: string, name: string, level: number, image: Element): HTMLElement {
  const r = el("div", "row");
  r.setAttribute("role", "treeitem");
  r.setAttribute("aria-level", String(level));
  r.style.setProperty("--level", String(level - 1));
  r.dataset.path = path;
  r.title = path;
  r.tabIndex = -1;
  r.append(el("span", "twisty"), image, el("span", "label", name));
  rows.set(path, r);
  return r;
}

function addFolder(out: HTMLElement[], path: string, name: string, level: number, problem = false) {
  const open = expanded.has(path);
  const listing = listings.get(path);
  const r = row(path, name, level, problem ? icon("warning") : icon("folder"));
  const count = listing?.images.length ?? roots.find(f => f.path === path && f.readable)?.imageCount;
  if (count !== undefined) r.append(el("span", "count", count.toLocaleString()));
  r.addEventListener("click", () => void selectFolder(path));
  out.push(r);
  // Known to have no subfolders, it has nothing to open.
  if (listing?.folders.length === 0) return;
  r.setAttribute("aria-expanded", String(open));
  r.firstElementChild!.append(icon("chevron"));
  r.firstElementChild!.addEventListener("click", (e) => {
    e.stopPropagation();
    void toggle(path);
  });
  if (!open || !listing) return;
  for (const f of listing.folders) addFolder(out, f.path, f.name, level + 1);
}

function renderTree() {
  const focused = tree.contains(document.activeElement);
  rows.clear();
  const out: HTMLElement[] = [];
  for (const r of roots) addFolder(out, r.path, r.name, 1, !r.readable);
  tree.replaceChildren(...out);
  markSelected(focused);
}

function markSelected(focus = tree.contains(document.activeElement)) {
  for (const r of tree.querySelectorAll('[aria-selected="true"], [tabindex="0"]')) {
    r.removeAttribute("aria-selected");
    (r as HTMLElement).tabIndex = -1;
  }
  const path = treePath();
  const current = path === undefined ? undefined : rows.get(path);
  current?.setAttribute("aria-selected", "true");
  const first = current ?? (tree.firstElementChild as HTMLElement | null);
  if (!first) return;
  first.tabIndex = 0;
  if (focus) first.focus({ preventScroll: true });
  current?.scrollIntoView({ block: "nearest" });
}

tree.addEventListener("keydown", (e) => {
  const current = (e.target as HTMLElement).closest<HTMLElement>(".row");
  if (!current) return;
  const path = current.dataset.path!;
  const open = current.getAttribute("aria-expanded"); // null without subfolders
  switch (e.key) {
    case "ArrowDown":
      (current.nextElementSibling as HTMLElement | null)?.click();
      break;
    case "ArrowUp":
      (current.previousElementSibling as HTMLElement | null)?.click();
      break;
    case "ArrowRight":
      if (open === "false") void toggle(path, true);
      break;
    case "ArrowLeft":
      if (open === "true") {
        void toggle(path, false);
      } else {
        // To the folder that holds it: the row above, one level up.
        const level = Number(current.ariaLevel);
        let up = current.previousElementSibling;
        while (up && Number(up.ariaLevel) >= level) up = up.previousElementSibling;
        (up as HTMLElement | null)?.click();
      }
      break;
    case "Enter":
    case " ":
      current.click();
      break;
    default:
      return;
  }
  e.preventDefault();
});

// ---- Content and details ----

// What the panes show now: drawing the same again would lose the scroll
// position and load the images again.
let shown = "";

/** listID tells the list shown from others; an image has none. */
function listID(): string | undefined {
  if (selection?.kind === "folder") return `folder ${selection.path}`;
  if (selection?.kind === "tag") return `tag ${selection.name}`;
  return undefined;
}

function renderPanes() {
  const listing = selection?.kind === "folder" ? listings.get(selection.path) : undefined;
  const error = selection?.kind === "folder" ? errors.get(selection.path) : undefined;
  const list = listID();
  toolbar.show(selection?.kind === "image" ? null : selection, roots);
  rightbar.setListed(list !== undefined);
  if (selection?.kind === "folder") filter.setList(list, imagesOf(selection.path));
  else if (selection?.kind === "tag") filter.setList(list, tagged?.images?.images);
  else filter.setList(undefined);
  selecting.setList(list);
  const more = selection?.kind === "folder" ? nestedOf(selection.path) : undefined;
  const key = JSON.stringify([
    selection, listing, error, more, selection?.kind === "tag" && tagged,
    toolbar.query(), toolbar.order(), list && filter.state(!!toolbar.query()),
  ]);
  if (key === shown) return;
  shown = key;
  stopLayout?.();
  stopLayout = undefined;

  const image = selection?.kind === "image" ? selection.image : undefined;
  details.hidden = !image;
  app.classList.toggle("has-details", !!image);
  details.replaceChildren();
  tags.select(selection?.kind === "tag" ? selection.name : undefined);
  if (selection?.kind === "image") showImage(selection.image, selection.dir, selection.tag);
  else if (selection?.kind === "tag") showTag(selection.name);
  else if (selection) showFolder(selection.path, listing, error);
  else content.replaceChildren(message(messages.noFolders()));
}

function message(text: string, className = "muted"): HTMLElement {
  return el("p", `message ${className}`, text);
}

/** listHead is the bar above a list, with what can be done at its end. */
function listHead(title: string): HTMLElement {
  const head = el("header", "bar");
  const actions = el("div", "bar-actions");
  head.classList.add("gallery-head");
  actions.append(toolbar.sort(), rightbar.button());
  head.append(el("h1", "", title), actions);
  return head;
}

function showFolder(path: string, listing?: Listing, error?: string) {
  toolbar.count(listing?.images.length ?? 0);
  if (!listing || error) selecting.setShown([]);
  const name = roots.find((r) => r.path === path)?.name ?? path.split(/[\\/]/).pop()!;
  const head = listHead(name);
  if (error) {
    content.replaceChildren(head, message(error, "bad"));
    return;
  }
  if (!listing) {
    content.replaceChildren(head, message(messages.loading()));
    return;
  }
  const more = nestedOf(path);
  const problem = more?.error ? [el("p", "status bad", more.error)] : [];
  problem[0]?.setAttribute("role", "alert");
  const offerNested = () => {
    if (more && (more.any || more.all)) head.querySelector(".bar-actions")!.prepend(nestedButton(more));
  };
  const images = imagesOf(path)!;
  if (images.length === 0) {
    selecting.setShown([]);
    const n = listing.folders.length;
    head.children[0]!.after(el("span", "muted", messages.imageCount(0)));
    const hint = n ? messages.folderOnlySubfolders(n) : messages.folderEmpty();
    offerNested();
    content.replaceChildren(head, ...problem, message(hint));
    return;
  }
  const note = more?.unread ? messages.nestedUnread(more.unread) : "";
  showGrid(head, images, (image) => selectImage(image, path), note, ...problem);
  offerNested(); // before the export, which the grid adds
  // Images of different folders may have the same name.
  for (const tile of content.querySelectorAll<HTMLElement>(".tile")) {
    if (parentOf(tile.dataset.path!) !== path) tile.title = tile.dataset.path!.slice(path.length).replace(/^[\\/]/, "");
  }
}

/** nestedButton shows the images in the subfolders too, or no longer. */
function nestedButton(now: NonNullable<typeof nested>): HTMLButtonElement {
  const text = now.loading ? messages.nestedLoading() : now.all ? messages.nestedHide() : messages.nestedLoad();
  const b = el("button", "secondary nested");
  b.setAttribute("role", "switch");
  b.ariaChecked = String(now.all);
  b.ariaLabel = messages.galleryNested();
  b.append(icon("folders"), el("span", "", messages.galleryNested()));
  b.type = "button";
  b.title = text; // only the icon shows where there is little room
  b.disabled = now.loading;
  b.addEventListener("click", () => void showNested(!now.all));
  return b;
}

function showTag(name: string) {
  toolbar.count(0);
  const head = listHead(messages.tagTitle(name));
  if (!tagged?.images?.images.length) selecting.setShown([]);
  if (!tagged) return content.replaceChildren(head, message(messages.loading()));
  if (!tagged.images) return content.replaceChildren(head, message(tagged.error ?? "", "bad"));
  const { images, missing } = tagged.images;
  if (images.length === 0 && !missing) return content.replaceChildren(head, message(messages.tagNoImages()));
  const note = missing ? messages.tagMissing(missing) : "";
  if (images.length === 0) return content.replaceChildren(head, message(note));
  showGrid(head, images, (image) => selectImage(image, parentOf(image.path), name), note);
}

/** showGrid shows the images that pass the filter as tiles under head, with a
 * note if there is one, and what else goes above them. */
function showGrid(head: HTMLElement, images: Image[], open: (image: Image) => void, note = "", ...above: HTMLElement[]) {
  const status = el("p", "status", note);
  status.setAttribute("role", "status");
  const total = images.length;
  images = filter.apply(images, toolbar.query(), toolbar.order());
  toolbar.count(images.length);
  const count = filter.active() || toolbar.query() ? messages.imageCountFiltered(images.length, total) : messages.imageCount(total);
  head.children[0]!.after(el("span", "muted", count));
  head.querySelector(".bar-actions")!.prepend(tags.exportButton(images, status));
  selecting.setShown(images);
  if (images.length === 0) {
    return content.replaceChildren(head, ...above, status, message(toolbar.query() ? messages.galleryEmpty() : messages.filterNoImages()));
  }
  const grid = el("div", "grid");
  for (const image of images) {
    const tile = el("button", "tile");
    tile.type = "button";
    tile.title = image.name;
    tile.dataset.path = image.path;
    const img = el("img");
    img.loading = "lazy"; // before src, or the image loads at once
    img.decoding = "async";
    img.alt = "";
    img.addEventListener("error", () => img.replaceWith(el("span", "broken", messages.noPreview())));
    img.src = thumbnailURL(image);
    tile.append(img, el("span", "name", image.name));
    if (image.versions) {
      const badge = el("span", "versions muted");
      badge.title = messages.versionCount(image.versions);
      badge.append(icon("versions"), String(image.versions));
      tile.append(badge);
    }
    tile.append(el("span", "tag-dots"));
    selecting.mark(tile, image, () => open(image));
    grid.append(tile);
  }
  // The same list, drawn again as its tags or filter change, stays where it is.
  const top = gridOf === listID() && content.querySelector(".grid") ? content.scrollTop : 0;
  gridOf = listID();
  content.replaceChildren(head, ...above, status, grid);
  stopLayout = layoutGallery(grid, toolbar.zoom);
  selecting.update();
  markTags();
  content.scrollTop = top;
  for (const tile of grid.children as HTMLCollectionOf<HTMLElement>) {
    if (tile.dataset.path === lastImage) tile.scrollIntoView({ block: "center" });
  }
  lastImage = "";
}

function editImage(image: Image, dir: string, tag?: string) {
  const viewer = [...content.children];
  const saved = async (version: Image) => {
    if (selection?.kind === "image" && selection.image === image) selectImage(version, dir, tag);
    await load(dir);
    renderPanes();
  };
  content.replaceChildren(...editing.editor(image, saved, () => content.replaceChildren(...viewer)));
}

function showImage(image: Image, dir: string, tag?: string) {
  lastImage = image.path;
  const head = el("header", "bar");
  const back = el("button", "secondary", `‹ ${messages.backToList()}`);
  back.type = "button";
  back.id = "back";
  back.addEventListener("click", () => void (tag === undefined ? selectFolder(dir) : selectTag(tag)));
  head.append(back, el("h1", "", image.name));
  if (editing.canEdit(image)) {
    const edit = el("button", "secondary", messages.edit());
    edit.type = "button";
    edit.id = "edit-image";
    edit.addEventListener("click", () => editImage(image, dir, tag));
    head.append(edit);
  }

  const dimensions = el("dd", "", messages.loading());
  dimensions.id = "dimensions";
  const stage = el("div", "stage");
  const img = el("img");
  img.alt = image.name;
  img.addEventListener("load", () => {
    dimensions.textContent = `${img.naturalWidth} × ${img.naturalHeight}`;
  });
  img.addEventListener("error", () => {
    dimensions.textContent = messages.detailUnknown();
    img.replaceWith(message(messages.imageBroken(), "bad"));
  });
  img.src = imageURL(image);
  stage.append(img);
  content.replaceChildren(head, stage);

  const list = el("dl", "details-info");
  list.id = "details-info";
  const field = (name: string, value: string | HTMLElement) =>
    list.append(el("dt", "muted", name), typeof value === "string" ? el("dd", "", value) : value);
  field(messages.detailName(), image.name);
  field(messages.detailFormat(), formatOf(image.name));
  field(messages.detailDimensions(), dimensions);
  field(messages.detailSize(), formatSize(image.size));
  field(messages.detailModified(), messages.dateTime(new Date(image.modTime)));
  field(messages.detailLocation(), image.path);
  const status = el("p", "status");
  status.setAttribute("role", "status");
  const bar = el("header", "bar details-bar");
  const heading = el("h1");
  const toggle = el("button", "details-toggle", messages.details());
  toggle.type = "button";
  toggle.id = "toggle-details-info";
  toggle.setAttribute("aria-controls", "details-info");
  toggle.append(icon("chevron"));
  const syncDetailsInfo = () => {
    toggle.ariaExpanded = String(detailsInfoOpen);
    list.hidden = !detailsInfoOpen;
  };
  toggle.addEventListener("click", () => {
    detailsInfoOpen = !detailsInfoOpen;
    syncDetailsInfo();
  });
  syncDetailsInfo();
  heading.append(toggle);
  bar.append(heading);
  const others = versions.list(image, {
    open: (version) => selectImage(version, dir, tag),
    // The one its list has, to go back to.
    loaded: (current) => (lastImage = current.path),
    changed: async () => {
      await tags.refresh();
      await load(dir);
    },
  });
  details.append(
    bar,
    list,
    others,
    comfyui.panel(image),
    describe.panel(image, { openSettings: openAISettings }),
    tagEditor.editor(image),
    tags.exportButton([image], status),
    status,
  );
}
