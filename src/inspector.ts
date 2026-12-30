// A single selection in the gallery. The full viewer keeps its own tools
// (workflow, descriptions and version management).
import { ComfyUI, Versions, type Image } from "./mygo";
import { el, errorText, icon } from "./dom";
import { messages } from "./locales";
import { formatOf, formatSize, imageURL, parentOf } from "./model";
import { canEdit } from "./editor";
import { editor } from "./tageditor";

export function inspector(image: Image, on: {
  close: () => void;
  open: (image: Image, edit?: boolean) => void;
  edited: () => void;
}) {
  const view = el("section", "inspection");
  const bar = el("header", "bar");
  const close = el("button", "icon-button");
  close.title = close.ariaLabel = messages.hideRightSidebar();
  close.append(icon("panelRight"));
  close.onclick = on.close;
  bar.append(el("h1", "", messages.details()), close);

  const preview = el("button", "preview");
  preview.title = messages.galleryView();
  preview.onclick = () => on.open(image);
  const dimensions = el("dd", "", messages.loading());
  const img = el("img");
  img.alt = image.name;
  img.onload = () => {
    dimensions.textContent = `${img.naturalWidth} × ${img.naturalHeight} px`;
  };
  img.onerror = () => {
    dimensions.textContent = messages.detailUnknown();
    preview.textContent = messages.noPreview();
  };
  img.src = imageURL(image);
  preview.append(img);
  const filename = el("div", "inspect-name");
  const title = el("strong", "", image.name);
  title.title = image.name;
  const more = el("details");
  const summary = el("summary");
  summary.ariaLabel = summary.title = messages.galleryMore();
  summary.append(icon("more"));
  const menu = el("div");
  const status = el("p", "status");
  status.setAttribute("role", "status");
  for (const [label, text] of [[messages.galleryCopyName(), image.name], [messages.galleryCopyPath(), image.path]] as const) {
    const b = el("button", "secondary", label);
    b.onclick = async () => {
      more.open = false;
      try {
        await ComfyUI.copyText(text);
        status.textContent = messages.comfyuiCopied();
      } catch (err) {
        status.textContent = errorText(err);
      }
    };
    menu.append(b);
  }
  more.append(summary, menu);
  view.addEventListener("pointerdown", (e) => {
    if (!more.contains(e.target as Node)) more.open = false;
  });
  more.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      more.open = false;
      summary.focus();
    }
  });
  filename.append(title, more);

  const info = el("section", "inspect-info");
  const list = el("dl");
  const field = (label: string, value: string | HTMLElement) => {
    const dd = typeof value === "string" ? el("dd", "", value) : value;
    if (typeof value === "string") dd.title = value;
    list.append(el("dt", "muted", label), dd);
  };
  field(messages.detailFormat(), formatOf(image.name));
  field(messages.detailDimensions(), dimensions);
  field(messages.detailSize(), formatSize(image.size));
  field(messages.detailModified(), messages.dateTime(new Date(image.modTime)));
  const dir = parentOf(image.path);
  const location = el("dd", "", dir.split(/[\\/]/).slice(-2).join(" / ") || dir);
  field(messages.detailLocation(), location);
  location.title = dir;
  info.append(el("h2", "", messages.galleryInfo()), list);

  const versions = el("section", "inspect-versions");
  const control = el("label");
  const select = el("select");
  select.ariaLabel = messages.galleryVersions();
  select.add(new Option(messages.versionOriginal(), image.path));
  select.disabled = true;
  control.append(icon("layers"), select, icon("chevron"));
  versions.append(el("h2", "", messages.galleryVersions()), control);
  if (image.versions) {
    select.options[0]!.text = messages.loading();
    void Versions.of(image.path).then((all) => {
      select.replaceChildren();
      for (const v of all) {
        const name = v.number ? messages.versionNumber(v.number) : messages.versionOriginal();
        select.add(new Option(name, v.image.path));
      }
      select.value = image.path;
      select.disabled = all.length < 2;
      select.onchange = () => {
        const version = all.find(v => v.image.path === select.value);
        if (version) on.open(version.image);
      };
    }).catch(err => { select.options[0]!.text = errorText(err); });
  }

  const actions = el("footer");
  const open = el("button", "", messages.galleryView());
  open.prepend(icon("expand"));
  open.onclick = () => on.open(image);
  const edit = el("button", "secondary", messages.edit());
  edit.prepend(icon("pencil"));
  edit.disabled = !canEdit(image);
  edit.onclick = () => on.open(image, true);
  actions.append(open, edit);
  view.append(bar, preview, filename, status, editor(image, on.edited), info, versions, actions);
  return view;
}
