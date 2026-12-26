// Library and Permissions are generated from the Go code by `mygo generate`.
import { onLocaleChange } from "mygo-runtime";
import * as ai from "./ai";
import * as browser from "./browser";
import * as describe from "./describe";
import { closeOnBackdrop } from "./dom";
import { translate } from "./i18n";
import { messages } from "./locales";
import * as prompts from "./prompts";
import { Library, Permissions, type DiskAccess, type Folder } from "./mygo";

// The app reads and writes pictures with one of two grants:
//   1. Full Disk Access, which covers every folder, or
//   2. the folders the user picks, each of which must be readable and writable.
// Either way, the folders listed are the ones JingHua manages.

const $ = <T extends HTMLElement>(selector: string) => document.querySelector<T>(selector)!;

const app = $("#app");
const sidebar = $(".sidebar");
const hideSidebar = $<HTMLButtonElement>("#hide-sidebar");
const showSidebar = $<HTMLButtonElement>("#show-sidebar");
const main = $("main");
const showSettings = $<HTMLButtonElement>("#open-settings");
const settings = $<HTMLDialogElement>("#settings");
const panels = $("#panels");
const categoryTitle = $("#category-title");
const categories = [...document.querySelectorAll<HTMLButtonElement>("#settings .category")];
const summary = $("#summary");
const noticeBox = $("#notice");
const errorBox = $("#error");
const refreshButtons = [...document.querySelectorAll<HTMLButtonElement>(".refresh")];
const addButtons = [...document.querySelectorAll<HTMLButtonElement>(".add")];

const diskMode = $("#mode-disk");
const diskStatus = $("#disk-status");
const diskTodo = $("#disk-todo");
const diskGuide = $<HTMLButtonElement>("#disk-guide");

const foldersMode = $("#mode-folders");
const foldersStatus = $("#folders-status");
const list = $<HTMLUListElement>("#folders");
const empty = $("#empty");

// What is known now.
let disk: DiskAccess = { status: "unsupported", title: "" };
let folders: Folder[] = [];
// guiding tells that System Settings is open for the user to give access.
let guiding = false;

function showError(err: unknown) {
  errorBox.textContent = err instanceof Error ? err.message : String(err);
  errorBox.hidden = false;
}

function clearError() {
  errorBox.hidden = true;
}

function badge(el: HTMLElement, text: string, tone: "ok" | "warn" | "bad" | "") {
  el.textContent = text;
  el.className = tone ? `badge ${tone}` : "badge";
}

// ---- Sidebar ----

function toggleSidebar(show: boolean) {
  sidebar.hidden = !show;
  showSidebar.hidden = show;
  app.classList.toggle("no-sidebar", !show);
  // The button pressed is gone: the keyboard goes on from the other.
  (show ? hideSidebar : showSidebar).focus();
}

hideSidebar.addEventListener("click", () => toggleSidebar(false));
showSidebar.addEventListener("click", () => toggleSidebar(true));

// ---- Settings ----

// While the dialog is open, the panes behind it can't be used: errors show in
// the dialog then.
function openSettings(tabID?: string) {
  if (tabID) {
    const tab = categories.find((c) => c.id === tabID);
    if (tab) selectCategory(tab);
  }
  if (settings.open) return;
  panels.prepend(errorBox);
  settings.showModal();
}

showSettings.addEventListener("click", () => openSettings());
// The categories at the left: each is a tab that shows its panel.
function selectCategory(category: HTMLButtonElement) {
  for (const c of categories) {
    const selected = c === category;
    c.setAttribute("aria-selected", String(selected));
    c.tabIndex = selected ? 0 : -1;
    document.getElementById(c.getAttribute("aria-controls")!)!.hidden = !selected;
  }
  panels.scrollTop = 0;
  showCategoryTitle();
}

function showCategoryTitle() {
  categoryTitle.textContent = categories.find((c) => c.ariaSelected === "true")!.textContent;
}

categories.forEach((category, i) => {
  category.addEventListener("click", () => selectCategory(category));
  category.addEventListener("keydown", (e) => {
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    const next = categories[i + step];
    if (!step || !next) return;
    e.preventDefault();
    selectCategory(next);
    next.focus();
  });
});

$("#close-settings").addEventListener("click", () => settings.close());
closeOnBackdrop(settings);
settings.addEventListener("close", () => {
  main.prepend(errorBox);
  describe.refreshConfig();
});

browser.init({ openAISettings: () => openSettings("tab-ai") });
void ai.init();
void prompts.init();

// ---- Rendering ----

// The count leaves out subfolders, though the grant covers them.
function imageCount(folder: Folder): string {
  return messages.folderImages(folder.imageCount);
}

function folderItem(folder: Folder): HTMLLIElement {
  const li = document.createElement("li");
  const tone = folder.writable ? "ok" : folder.readable ? "warn" : "bad";
  li.className = `folder ${tone}`;

  const info = document.createElement("div");
  info.className = "info";

  const name = document.createElement("strong");
  name.textContent = folder.name;

  const path = document.createElement("span");
  path.className = "muted path";
  path.textContent = folder.path;
  path.title = folder.path;

  const status = document.createElement("span");
  status.className = "status";
  if (folder.writable) {
    status.textContent = `✓ ${messages.folderReadWrite()} · ${imageCount(folder)}`;
  } else if (folder.readable) {
    status.textContent = `⚠ ${messages.folderReadOnly()} · ${imageCount(folder)} · ${folder.error ?? ""}`;
  } else {
    status.textContent = `✕ ${folder.error ?? messages.folderNoAccess()}`;
  }

  info.append(name, path, status);

  const actions = document.createElement("div");
  actions.className = "actions";
  if (!folder.writable) {
    // Picking the folder again in the dialog grants access again; the store
    // keeps it once, and canceling the dialog leaves it as it is.
    const regrant = document.createElement("button");
    regrant.type = "button";
    regrant.textContent = messages.folderRegrant();
    regrant.addEventListener("click", () => run(() => Library.addFolders()));
    actions.append(regrant);
  }
  const remove = document.createElement("button");
  remove.type = "button";
  remove.className = "secondary";
  remove.textContent = messages.folderRemove();
  remove.title = messages.folderRemoveHint();
  remove.addEventListener("click", () => run(() => Library.removeFolder(folder.path)));
  actions.append(remove);

  li.append(info, actions);
  return li;
}

function render() {
  const fullDisk = disk.status === "granted";
  const writable = folders.filter((f) => f.writable).length;
  const problems = folders.length - writable;

  // Way 1: Full Disk Access. Windows and Linux keep no such permission.
  diskMode.hidden = disk.status === "unsupported";
  diskMode.classList.toggle("active", fullDisk);
  diskTodo.hidden = fullDisk;
  diskGuide.disabled = guiding;
  diskGuide.textContent = guiding ? messages.diskGuideWaiting() : messages.diskGuide();
  if (fullDisk) badge(diskStatus, `✓ ${messages.diskGranted()}`, "ok");
  else if (disk.status === "denied") badge(diskStatus, messages.diskDenied(), "");
  else badge(diskStatus, messages.diskUnknown(), "warn");

  // Way 2: the folders picked.
  foldersMode.classList.toggle("active", !fullDisk && writable > 0);
  if (folders.length === 0) badge(foldersStatus, messages.foldersNone(), "");
  else if (problems === 0) badge(foldersStatus, `✓ ${messages.foldersReady(writable)}`, "ok");
  else badge(foldersStatus, messages.foldersProblems(writable, problems), "warn");

  // What the app can do now.
  if (fullDisk) {
    summary.textContent = messages.summaryDisk();
    summary.className = "summary ok";
  } else if (writable > 0) {
    summary.textContent = messages.summaryFolders(writable);
    summary.className = problems ? "summary warn" : "summary ok";
  } else {
    summary.textContent = messages.summaryNone();
    summary.className = "summary warn";
  }

  list.replaceChildren(...folders.map(folderItem));
  empty.hidden = folders.length > 0;
  void browser.setRoots(folders);
}

// ---- Calls to Go ----

// pending counts calls in flight: the buttons stay disabled until all end,
// as a refresh on focus can overlap the folder dialog.
let pending = 0;

function updateButtons() {
  for (const button of [...addButtons, ...refreshButtons]) button.disabled = pending > 0;
}

async function busy<T>(call: () => Promise<T>): Promise<T | undefined> {
  clearError();
  pending++;
  updateButtons();
  try {
    return await call();
  } catch (err) {
    showError(err);
  } finally {
    pending--;
    updateButtons();
  }
}

// showNotice shows the notice about the saved list, apart from the error box,
// which the next call clears.
async function showNotice() {
  const notice = await busy(() => Library.notice());
  if (notice === undefined) return;
  noticeBox.textContent = notice;
  noticeBox.hidden = notice === "";
}

// run calls the Go side to change the folders and shows them.
async function run(call: () => Promise<Folder[]>) {
  const got = await busy(call);
  if (got) {
    // The first folder shows at once.
    if (folders.length === 0 && got.length > 0) settings.close();
    folders = got;
    render();
    await showNotice();
  }
}

// refreshAll checks the permission and the folders. Only a recheck writes to
// folders already found writable, to see whether they still are.
async function refreshAll(recheck = false) {
  const got = await busy(() =>
    Promise.all([Permissions.diskAccess(), recheck ? Library.recheckFolders() : Library.folders()]),
  );
  if (got) {
    [disk, folders] = got;
    render();
  }
}

diskGuide.addEventListener("click", async () => {
  guiding = true;
  render();
  try {
    // Returns once the user gives it, or closes the panel or System Settings.
    const d = await busy(() => Permissions.guideDiskAccess());
    if (d) disk = d;
    await refreshAll();
  } finally {
    guiding = false;
    render();
  }
});

for (const button of [...addButtons, $("#add-folder")]) {
  button.addEventListener("click", () => run(() => Library.addFolders()));
}
for (const button of refreshButtons) button.addEventListener("click", () => refreshAll(true));
// The user may move folders, or change permissions in System Settings,
// while the app is in the background.
window.addEventListener("focus", () => refreshAll());

// Go says its messages in the new language too: ask for them again.
onLocaleChange(async () => {
  translate();
  showCategoryTitle();
  browser.redraw();
  ai.redraw();
  prompts.redraw();
  render();
  await refreshAll();
  await showNotice();
});

translate();
selectCategory(categories[0]!);
await refreshAll();
// There is nothing to browse yet: start with giving access.
if (folders.length === 0) openSettings();
await showNotice();
