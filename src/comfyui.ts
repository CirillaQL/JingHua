// ComfyUI workflow details in the image pane, and the dialog that shows the
// full workflow and API prompt JSON.
import { ComfyUI, type Image, type Sampler, type Workflow } from "./mygo";
import { closeOnBackdrop, el, errorText, icon } from "./dom";
import { messages, type Messages } from "./locales";

type Kind = "workflow" | "prompt";

const dialogEl = () => document.querySelector<HTMLDialogElement>("#comfyui-dialog");
const dialogBodyEl = () => document.querySelector<HTMLElement>("#comfyui-dialog-body");

// What the dialog currently shows, so locale changes can redraw it.
let openState: { image: Image; wf: Workflow; kind: Kind; status: string; bad: boolean } | undefined;

export function init() {
  const dialog = dialogEl();
  const closeButton = document.querySelector<HTMLButtonElement>("#close-comfyui");
  if (!dialog || !closeButton) return;
  closeButton.addEventListener("click", () => dialog.close());
  closeOnBackdrop(dialog);
  dialog.addEventListener("close", () => {
    openState = undefined;
  });
}

export function redraw() {
  if (dialogEl()?.open && openState) renderDialog();
}

/** formatSampler turns a sampler's parameters into a readable line. */
export function formatSampler(s: Sampler, say: Messages = messages): string {
  const parts: string[] = [];
  if (s.sampler) parts.push(s.sampler);
  if (s.scheduler) parts.push(s.scheduler);
  if (s.steps) parts.push(say.comfyuiSteps(s.steps));
  if (s.cfg) parts.push(say.comfyuiCFG(s.cfg));
  if (s.seed) parts.push(say.comfyuiSeed(s.seed));
  if (s.denoise && s.denoise !== "1") parts.push(say.comfyuiDenoise(s.denoise));
  return parts.join(" · ");
}

/** defaultKind returns the preferred JSON kind available on wf. */
export function defaultKind(wf: Pick<Workflow, "workflowJSON" | "promptJSON">): Kind {
  return wf.workflowJSON ? "workflow" : "prompt";
}

function jsonOf(wf: Workflow, kind: Kind): string {
  return kind === "workflow" ? (wf.workflowJSON ?? "") : (wf.promptJSON ?? "");
}

/** panel returns the ComfyUI workflow section for image; it stays hidden when
 * the image has no ComfyUI metadata. */
export function panel(image: Image): HTMLElement {
  const root = el("section", "comfyui-panel");
  root.hidden = true;

  const load = async () => {
    let wf: Workflow;
    try {
      wf = await ComfyUI.read(image.path);
    } catch {
      return;
    }
    if (!root.isConnected || !wf.found) return;

    const head = el("div", "comfyui-head");
    head.append(el("h2", "", messages.comfyuiTitle()));
    if (wf.nodes > 0) head.append(el("span", "muted", messages.comfyuiNodes(wf.nodes)));

    const status = el("p", "status");
    status.setAttribute("role", "status");
    const say = (text: string, bad = false) => {
      status.textContent = text;
      status.classList.toggle("bad", bad);
    };

    const copy = async (text: string) => {
      try {
        await ComfyUI.copyText(text);
        say(messages.comfyuiCopied());
      } catch (err) {
        say(errorText(err), true);
      }
    };

    const summary = el("dl", "comfyui-summary");
    const addPrompts = (label: string, items: string[]) => {
      if (items.length === 0) return;
      const dt = el("dt", "muted comfyui-dt");
      dt.append(el("span", "", label));
      const copyBtn = el("button", "icon-button");
      copyBtn.type = "button";
      copyBtn.title = copyBtn.ariaLabel = messages.comfyuiCopy();
      copyBtn.append(icon("copy"));
      copyBtn.addEventListener("click", () => void copy(items.join("\n\n")));
      dt.append(copyBtn);
      const dd = el("dd");
      const box = el("div", "comfyui-prompt", items.join("\n\n"));
      dd.append(box);
      summary.append(dt, dd);
    };
    const addList = (label: string, items: string[]) => {
      if (items.length === 0) return;
      summary.append(el("dt", "muted", label), el("dd", "", items.join("\n")));
    };

    addPrompts(messages.comfyuiPositive(), wf.positive);
    addPrompts(messages.comfyuiNegative(), wf.negative);
    addList(messages.comfyuiModels(), wf.models);
    addList(messages.comfyuiLoRAs(), wf.loras);
    addList(
      messages.comfyuiSampler(),
      wf.samplers.map((s) => formatSampler(s)).filter(Boolean),
    );

    const actions = el("div", "comfyui-actions");
    const kind = defaultKind(wf);
    const viewBtn = el("button", "secondary", messages.comfyuiView());
    viewBtn.type = "button";
    viewBtn.id = "view-comfyui";
    viewBtn.addEventListener("click", () => openDialog(image, wf));

    const copyBtn = el("button", "secondary", messages.comfyuiCopyJSON());
    copyBtn.type = "button";
    copyBtn.id = "copy-comfyui";
    copyBtn.addEventListener("click", () => void copy(jsonOf(wf, kind)));

    const exportBtn = el("button", "secondary", messages.comfyuiExport());
    exportBtn.type = "button";
    exportBtn.id = "export-comfyui";
    exportBtn.addEventListener("click", async () => {
      exportBtn.disabled = true;
      say("");
      try {
        const saved = await ComfyUI.export(image.path, kind);
        if (saved) say(messages.comfyuiExported(saved));
      } catch (err) {
        say(errorText(err), true);
      } finally {
        exportBtn.disabled = false;
      }
    });

    actions.append(viewBtn, copyBtn, exportBtn);
    root.replaceChildren(head, ...(summary.childElementCount ? [summary] : []), actions, status);
    root.hidden = false;
  };

  void load();
  return root;
}

function openDialog(image: Image, wf: Workflow) {
  const dialog = dialogEl();
  if (!dialog || !dialogBodyEl()) return;
  openState = { image, wf, kind: defaultKind(wf), status: "", bad: false };
  renderDialog();
  if (!dialog.open) dialog.showModal();
}

function renderDialog() {
  const dialogBody = dialogBodyEl();
  if (!dialogBody || !openState) return;
  const state = openState;
  const { image, wf } = state;
  const parts: HTMLElement[] = [];

  const available: Kind[] = [];
  if (wf.workflowJSON) available.push("workflow");
  if (wf.promptJSON) available.push("prompt");
  if (!available.includes(state.kind) && available[0]) state.kind = available[0];

  const toolbar = el("div", "comfyui-dialog-tools");
  if (available.length > 1) {
    const tabs = el("div", "purposes");
    tabs.setAttribute("role", "tablist");
    for (const k of available) {
      const tab = el("button", "", k === "workflow" ? messages.comfyuiTabWorkflow() : messages.comfyuiTabPrompt());
      tab.type = "button";
      tab.id = `comfyui-tab-${k}`;
      tab.setAttribute("role", "tab");
      tab.ariaSelected = String(k === state.kind);
      tab.tabIndex = k === state.kind ? 0 : -1;
      tab.addEventListener("click", () => {
        state.kind = k;
        state.status = "";
        state.bad = false;
        renderDialog();
      });
      tabs.append(tab);
    }
    toolbar.append(tabs);
  }

  const actions = el("div", "comfyui-dialog-actions");
  const status = el("p", state.bad ? "status bad" : "status", state.status);
  status.setAttribute("role", "status");

  const copyBtn = el("button", "secondary", messages.comfyuiCopyJSON());
  copyBtn.type = "button";
  copyBtn.id = "dialog-copy-comfyui";
  copyBtn.addEventListener("click", async () => {
    try {
      await ComfyUI.copyText(jsonOf(wf, state.kind));
      state.status = messages.comfyuiCopied();
      state.bad = false;
    } catch (err) {
      state.status = errorText(err);
      state.bad = true;
    }
    renderDialog();
  });

  const exportBtn = el("button", "secondary", messages.comfyuiExport());
  exportBtn.type = "button";
  exportBtn.id = "dialog-export-comfyui";
  exportBtn.addEventListener("click", async () => {
    exportBtn.disabled = true;
    try {
      const saved = await ComfyUI.export(image.path, state.kind);
      if (saved) {
        state.status = messages.comfyuiExported(saved);
        state.bad = false;
      }
    } catch (err) {
      state.status = errorText(err);
      state.bad = true;
    } finally {
      exportBtn.disabled = false;
      renderDialog();
    }
  });

  actions.append(status, copyBtn, exportBtn);
  toolbar.append(actions);
  parts.push(toolbar);

  const pre = el("pre", "comfyui-json");
  pre.append(el("code", "", jsonOf(wf, state.kind)));
  parts.push(pre);

  dialogBody.replaceChildren(...parts);
}
