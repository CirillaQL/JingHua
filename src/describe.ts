// AI image reverse-prompting (description) in the image details sidebar:
// run a multimodal model against the current image, preview the result,
// save multiple results bound to the image, and copy or delete saved history.
import {
  AI,
  Prompts,
  type DescribeResult,
  type Description,
  type Image,
  type Providers,
  type Prompts as PromptList,
} from "./mygo";
import { el, errorText, icon } from "./dom";
import { messages, type Messages } from "./locales";

export interface ModelChoice {
  providerID: string;
  providerName: string;
  model: string;
}

/** modelChoices flattens all configured describe providers that have models. */
export function modelChoices(list: Providers): ModelChoice[] {
  const out: ModelChoice[] = [];
  for (const p of list.providers) {
    for (const model of p.models) {
      out.push({ providerID: p.id, providerName: p.name, model });
    }
  }
  return out;
}

/** pickModel chooses the model to use: preferred if still present, else the
 * active provider's first model, else the first available model. */
export function pickModel(
  list: Providers,
  preferred?: { providerID: string; model: string },
): ModelChoice | undefined {
  const choices = modelChoices(list);
  if (choices.length === 0) return undefined;
  if (preferred) {
    const kept = choices.find((c) => c.providerID === preferred.providerID && c.model === preferred.model);
    if (kept) return kept;
  }
  const active = choices.find((c) => c.providerID === list.active);
  return active ?? choices[0];
}

/** pickPrompt chooses the prompt ID to use: preferred if still present (or ""
 * for the built-in default), else the active prompt, else "" (default). */
export function pickPrompt(list: PromptList, preferred?: string): string {
  if (preferred !== undefined) {
    if (preferred === "") return "";
    if (list.prompts.some((p) => p.id === preferred)) return preferred;
  }
  if (list.active && list.prompts.some((p) => p.id === list.active)) return list.active;
  return "";
}

/** formatMeta joins provider, model and prompt name into a single compact line. */
export function formatMeta(
  item: { provider?: string; model?: string; promptName?: string },
  say: Messages = messages,
): string {
  const parts: string[] = [];
  if (item.provider) parts.push(item.provider);
  if (item.model) parts.push(item.model);
  if (item.promptName) parts.push(item.promptName);
  else if (parts.length === 0) parts.push(say.describePromptDefault());
  return parts.join(" · ");
}

// Remember quick-switch selections while navigating between images in a session.
let chosenModel: { providerID: string; model: string } | undefined;
let chosenPrompt: string | undefined;

// Active panel hooks so closing Settings can refresh provider/prompt options
// and opening another image aborts any in-flight request.
let activeRefresh: (() => void) | undefined;
let activeAbort: (() => void) | undefined;

/** refreshConfig reloads providers and prompts in the mounted panel, if any. */
export function refreshConfig() {
  activeRefresh?.();
}

/** panel returns the AI image description section for image. */
export function panel(image: Image, on: { openSettings: () => void }): HTMLElement {
  activeAbort?.();

  const root = el("section", "describe-panel");
  let providers: Providers = { active: "", providers: [] };
  let prompts: PromptList = { active: "", prompts: [] };
  let saved: Description[] = [];
  let loaded = false;
  let running = false;
  let saving = false;
  let deletingId: number | undefined;
  let preview: DescribeResult | undefined;
  let statusText = "";
  let statusBad = false;
  let request: AbortController | undefined;

  const abortRunning = () => {
    request?.abort();
    request = undefined;
  };
  activeAbort = abortRunning;

  const tell = (text: string, bad = false) => {
    statusText = text;
    statusBad = bad;
  };

  const render = () => {
    if (!root.isConnected) return;
    const parts: HTMLElement[] = [];

    const head = el("div", "describe-head");
    head.append(el("h2", "", messages.describeTitle()));
    if (saved.length > 0) head.append(el("span", "muted", messages.describeCount(saved.length)));
    parts.push(head);

    if (!loaded) {
      parts.push(el("p", "muted describe-note", messages.loading()));
      root.replaceChildren(...parts);
      return;
    }

    const choices = modelChoices(providers);
    const currentModel = pickModel(providers, chosenModel);
    const currentPrompt = pickPrompt(prompts, chosenPrompt);

    if (choices.length === 0) {
      parts.push(el("p", "muted describe-note", messages.describeNeedSetup()));
      const actions = el("div", "describe-actions");
      const openBtn = el("button", "secondary", messages.describeOpenSettings());
      openBtn.type = "button";
      openBtn.id = "describe-open-settings";
      openBtn.addEventListener("click", on.openSettings);
      actions.append(openBtn);
      parts.push(actions);
    } else {
      const controls = el("div", "describe-controls");

      // Provider / model quick selector.
      const modelLabel = el("label", "describe-field");
      modelLabel.append(el("span", "muted", messages.describeModel()));
      const modelSelect = el("select");
      modelSelect.id = "describe-model";
      modelSelect.disabled = running;
      const providersWithModels = providers.providers.filter((p) => p.models.length > 0);
      const encode = (providerID: string, model: string) => JSON.stringify([providerID, model]);
      if (providersWithModels.length > 1) {
        for (const p of providersWithModels) {
          const group = document.createElement("optgroup");
          group.label = p.name;
          for (const m of p.models) {
            const opt = el("option", "", m);
            opt.value = encode(p.id, m);
            opt.selected = currentModel?.providerID === p.id && currentModel?.model === m;
            group.append(opt);
          }
          modelSelect.append(group);
        }
      } else {
        const p = providersWithModels[0]!;
        for (const m of p.models) {
          const opt = el("option", "", m);
          opt.value = encode(p.id, m);
          opt.selected = currentModel?.providerID === p.id && currentModel?.model === m;
          modelSelect.append(opt);
        }
      }
      modelSelect.addEventListener("change", () => {
        const [providerID, model] = JSON.parse(modelSelect.value) as [string, string];
        chosenModel = { providerID, model };
      });
      modelLabel.append(modelSelect);
      controls.append(modelLabel);

      // Prompt template quick selector (when saved prompts exist).
      if (prompts.prompts.length > 0) {
        const promptLabel = el("label", "describe-field");
        promptLabel.append(el("span", "muted", messages.describePrompt()));
        const promptSelect = el("select");
        promptSelect.id = "describe-prompt";
        promptSelect.disabled = running;
        for (const pr of prompts.prompts) {
          const opt = el("option", "", pr.name);
          opt.value = pr.id;
          opt.selected = currentPrompt === pr.id;
          promptSelect.append(opt);
        }
        const defOpt = el("option", "", messages.describePromptDefault());
        defOpt.value = "";
        defOpt.selected = currentPrompt === "";
        promptSelect.append(defOpt);
        promptSelect.addEventListener("change", () => {
          chosenPrompt = promptSelect.value;
        });
        promptLabel.append(promptSelect);
        controls.append(promptLabel);
      }

      const actions = el("div", "describe-actions");
      const runBtn = el("button", "describe-run");
      runBtn.type = "button";
      runBtn.id = "describe-run";
      runBtn.disabled = running || saving;
      const runLabel = running
        ? messages.describeRunning()
        : preview || saved.length > 0
          ? messages.describeRunAgain()
          : messages.describeRun();
      runBtn.append(icon("sparkle"), el("span", "", runLabel));
      runBtn.addEventListener("click", () => void runDescribe());
      actions.append(runBtn);

      if (running) {
        const cancelBtn = el("button", "secondary", messages.cancel());
        cancelBtn.type = "button";
        cancelBtn.id = "describe-cancel";
        cancelBtn.addEventListener("click", () => {
          abortRunning();
          running = false;
          tell("");
          render();
        });
        actions.append(cancelBtn);
      }
      controls.append(actions);
      parts.push(controls);
    }

    if (preview) {
      const box = el("div", "describe-preview");
      const metaRow = el("div", "describe-card-head");
      const meta = el("span", "muted describe-meta", formatMeta({
        provider: preview.providerName,
        model: preview.model,
        promptName: preview.promptName,
      }));
      meta.title = meta.textContent;
      metaRow.append(meta, el("span", "badge warn", messages.describeUnsaved()));

      const draft = el("textarea", "describe-draft");
      draft.id = "describe-draft";
      draft.value = preview.text;
      draft.disabled = saving;
      draft.addEventListener("input", () => {
        if (preview) preview.text = draft.value;
        saveBtn.disabled = saving || draft.value.trim() === "";
      });

      const cardActions = el("div", "describe-card-actions");
      const saveBtn = el("button", "", messages.describeSave());
      saveBtn.type = "button";
      saveBtn.id = "describe-save";
      saveBtn.disabled = saving || preview.text.trim() === "";
      saveBtn.addEventListener("click", () => void savePreview());

      const copyBtn = el("button", "secondary", messages.comfyuiCopy());
      copyBtn.type = "button";
      copyBtn.disabled = saving;
      copyBtn.addEventListener("click", () => void copy(preview?.text ?? ""));

      const discardBtn = el("button", "secondary", messages.describeDiscard());
      discardBtn.type = "button";
      discardBtn.id = "describe-discard";
      discardBtn.disabled = saving;
      discardBtn.addEventListener("click", () => {
        preview = undefined;
        tell("");
        render();
      });

      cardActions.append(saveBtn, copyBtn, discardBtn);
      box.append(metaRow, draft, cardActions);
      parts.push(box);
    }

    if (statusText) {
      const status = el("p", statusBad ? "status bad" : "status", statusText);
      status.setAttribute("role", statusBad ? "alert" : "status");
      parts.push(status);
    }

    if (saved.length > 0) {
      const list = el("div", "describe-list");
      for (const item of saved) {
        const card = el("article", "describe-item");
        card.dataset.id = String(item.id);
        const cardHead = el("div", "describe-card-head");
        const metaWrap = el("div", "describe-meta-wrap");
        const meta = el("span", "muted describe-meta", formatMeta(item));
        meta.title = meta.textContent;
        const when = el("span", "muted describe-time", messages.dateTime(new Date(item.createdAt)));
        metaWrap.append(meta, when);

        const tools = el("div", "describe-item-tools");
        const copyBtn = el("button", "icon-button");
        copyBtn.type = "button";
        copyBtn.title = copyBtn.ariaLabel = messages.comfyuiCopy();
        copyBtn.append(icon("copy"));
        copyBtn.addEventListener("click", () => void copy(item.text));

        const delBtn = el("button", "icon-button");
        delBtn.type = "button";
        delBtn.title = delBtn.ariaLabel = messages.tagDelete();
        delBtn.append(icon("trash"));
        delBtn.addEventListener("click", () => {
          deletingId = item.id;
          tell("");
          render();
        });
        tools.append(copyBtn, delBtn);
        cardHead.append(metaWrap, tools);
        card.append(cardHead);

        if (deletingId === item.id) {
          const confirm = el("div", "describe-confirm");
          const q = el("p", "muted", messages.describeDeleteConfirm());
          q.setAttribute("role", "alert");
          const confirmActions = el("div", "describe-card-actions");
          const ok = el("button", "danger", messages.tagDelete());
          ok.type = "button";
          ok.addEventListener("click", () => void removeSaved(item.id));
          const cancel = el("button", "secondary", messages.cancel());
          cancel.type = "button";
          cancel.addEventListener("click", () => {
            deletingId = undefined;
            render();
          });
          confirmActions.append(ok, cancel);
          confirm.append(q, confirmActions);
          card.append(confirm);
        } else {
          card.append(el("div", "describe-text", item.text));
        }
        list.append(card);
      }
      parts.push(list);
    }

    root.replaceChildren(...parts);
  };

  const copy = async (text: string) => {
    try {
      await AI.copyText(text);
      tell(messages.comfyuiCopied());
    } catch (err) {
      tell(errorText(err), true);
    }
    render();
  };

  const runDescribe = async () => {
    if (running || saving) return;
    const selected = pickModel(providers, chosenModel);
    if (!selected) return;
    const promptID = prompts.prompts.length > 0 ? pickPrompt(prompts, chosenPrompt) : "";
    abortRunning();
    const ctrl = (request = new AbortController());
    running = true;
    deletingId = undefined;
    tell("");
    render();
    try {
      const res = await AI.describe.with({ signal: ctrl.signal })(
        image.path,
        selected.providerID,
        selected.model,
        promptID,
      );
      if (ctrl.signal.aborted || !root.isConnected) return;
      preview = res;
      tell("");
    } catch (err) {
      if (ctrl.signal.aborted || !root.isConnected) return;
      tell(errorText(err), true);
    } finally {
      if (request === ctrl) {
        request = undefined;
        running = false;
        render();
      }
    }
  };

  const savePreview = async () => {
    if (!preview || saving) return;
    saving = true;
    tell("");
    render();
    try {
      saved = await AI.saveDescription(image.path, {
        text: preview.text,
        provider: preview.providerName,
        model: preview.model,
        promptName: preview.promptName,
        promptText: preview.promptText,
      });
      if (!root.isConnected) return;
      preview = undefined;
      tell(messages.describeSaved());
    } catch (err) {
      if (!root.isConnected) return;
      tell(errorText(err), true);
    } finally {
      saving = false;
      render();
    }
  };

  const removeSaved = async (id: number) => {
    deletingId = undefined;
    try {
      saved = await AI.deleteDescription(image.path, id);
      if (!root.isConnected) return;
      tell(messages.describeDeleted());
    } catch (err) {
      if (!root.isConnected) return;
      tell(errorText(err), true);
    }
    render();
  };

  const loadConfig = async () => {
    try {
      const [p, pr] = await Promise.all([AI.providers("describe"), Prompts.list("describe")]);
      if (!root.isConnected) return;
      providers = p;
      prompts = pr;
      render();
    } catch {
      // Errors on config refresh don't erase existing saved descriptions.
    }
  };

  const loadAll = async () => {
    try {
      const [p, pr, list] = await Promise.all([
        AI.providers("describe").catch((): Providers => ({ active: "", providers: [] })),
        Prompts.list("describe").catch((): PromptList => ({ active: "", prompts: [] })),
        AI.descriptions(image.path),
      ]);
      if (!root.isConnected) return;
      providers = p;
      prompts = pr;
      saved = list;
      loaded = true;
      render();
    } catch (err) {
      if (!root.isConnected) return;
      loaded = true;
      tell(errorText(err), true);
      render();
    }
  };

  activeRefresh = () => {
    if (root.isConnected) void loadConfig();
  };

  queueMicrotask(() => {
    render();
    void loadAll();
  });
  return root;
}
