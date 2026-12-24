// Edits the image shown: turns, mirrors and crops it, and saves the result as
// a new version. Nothing is changed until then.
import { Versions, type Change, type Image } from "./mygo";
import { changes, dragged, flipped, gripAt, isWhole, sizeAfter, turned, unchanged, type Grip, type Point } from "./crop";
import { el, errorText, icon } from "./dom";
import { messages } from "./locales";
import { formatOf, imageURL } from "./model";

// The longest side of the preview, in pixels.
const previewSize = 2048;
// How far from an edge of the crop a press still takes hold of it.
const near = 10;

/** canEdit tells whether internal/edit knows the format of image. */
export const canEdit = (image: Image) => ["JPEG", "PNG"].includes(formatOf(image.name));

/** editor returns what edits image. saved is called with the new version, and
 * canceled when there is to be none. */
export function editor(image: Image, saved: (version: Image) => void, canceled: () => void): HTMLElement[] {
  let change: Change = unchanged();
  let saving = false;

  const head = el("header", "bar");
  const cancel = el("button", "secondary", messages.cancel());
  cancel.type = "button";
  cancel.id = "cancel-edit";
  cancel.addEventListener("click", canceled);
  const save = el("button", "", messages.editSave());
  save.type = "button";
  save.id = "save-edit";
  head.append(cancel, el("h1", "", image.name), save);

  const tools = el("div", "edit-tools");
  const status = el("p", "status");
  status.setAttribute("role", "status");
  const size = el("span", "muted edit-size");
  const update = (next: Change) => {
    change = next;
    draw();
  };
  const tool = (name: Parameters<typeof icon>[0], title: string, act: () => Change) => {
    const b = el("button", "icon-button");
    b.type = "button";
    b.title = b.ariaLabel = title;
    b.append(icon(name));
    b.addEventListener("click", () => update(act()));
    return b;
  };
  const reset = el("button", "secondary", messages.editReset());
  reset.type = "button";
  reset.addEventListener("click", () => update(unchanged()));
  tools.append(
    tool("rotateLeft", messages.editRotateLeft(), () => turned(change, -1)),
    tool("rotateRight", messages.editRotateRight(), () => turned(change, 1)),
    tool("flipHorizontal", messages.editFlipHorizontal(), () => flipped(change)),
    tool("flipVertical", messages.editFlipVertical(), () => flipped(change, true)),
    reset,
    size,
  );

  const stage = el("div", "stage editing");
  const canvas = el("canvas");
  const img = el("img");
  img.addEventListener("load", () => {
    stage.replaceChildren(canvas);
    draw();
  });
  img.addEventListener("error", () => stage.replaceChildren(el("p", "message bad", messages.imageBroken())));
  img.src = imageURL(image);

  function draw() {
    const ready = img.complete && img.naturalWidth > 0;
    for (const b of tools.querySelectorAll("button")) b.disabled = saving || !ready;
    reset.disabled ||= !changes(change);
    save.disabled = saving || !ready || !changes(change);
    if (!ready) return;
    size.textContent = sizeAfter(img.naturalWidth, img.naturalHeight, change).join(" × ");

    const scale = Math.min(1, previewSize / Math.max(img.naturalWidth, img.naturalHeight));
    const [w, h] = [Math.max(1, Math.round(img.naturalWidth * scale)), Math.max(1, Math.round(img.naturalHeight * scale))];
    [canvas.width, canvas.height] = change.turns % 2 ? [h, w] : [w, h];
    const c = canvas.getContext("2d")!;
    c.translate(canvas.width / 2, canvas.height / 2);
    c.rotate((change.turns * Math.PI) / 2);
    if (change.flip) c.scale(-1, 1);
    c.drawImage(img, -w / 2, -h / 2, w, h);
    c.resetTransform();
    if (isWhole(change.crop)) return;

    // What goes away is dark, and what stays has a frame.
    const box = [change.crop.x * canvas.width, change.crop.y * canvas.height, change.crop.width * canvas.width, change.crop.height * canvas.height] as const;
    c.beginPath();
    c.rect(0, 0, canvas.width, canvas.height);
    c.rect(...box);
    c.fillStyle = "rgb(0 0 0 / 55%)";
    c.fill("evenodd");
    const pixel = canvas.width / (canvas.getBoundingClientRect().width || canvas.width);
    c.strokeStyle = "#fff";
    c.lineWidth = 2 * pixel;
    c.strokeRect(...box);
  }

  // ---- Cropping ----

  const pointOf = (e: PointerEvent): Point => {
    const r = canvas.getBoundingClientRect();
    return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height };
  };
  const grip = (e: PointerEvent): Grip => {
    const r = canvas.getBoundingClientRect();
    return gripAt(change.crop, pointOf(e), { x: near / r.width, y: near / r.height });
  };
  const cursorOf = (g: Grip) => {
    if (g === "new") return "crosshair";
    if (g === "move") return "move";
    if (!g.x) return "ns-resize";
    if (!g.y) return "ew-resize";
    return g.x === g.y ? "nwse-resize" : "nesw-resize";
  };
  let drag: { id: number; grip: Grip; from: Point; crop: Change["crop"] } | undefined;
  canvas.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || saving) return;
    drag = { id: e.pointerId, grip: grip(e), from: pointOf(e), crop: change.crop };
    try {
      canvas.setPointerCapture(e.pointerId);
    } catch {
      // The pointer is gone already.
    }
  });
  canvas.addEventListener("pointermove", (e) => {
    if (!drag) canvas.style.cursor = cursorOf(grip(e));
    else if (e.pointerId === drag.id) update({ ...change, crop: dragged(drag.crop, drag.grip, drag.from, pointOf(e)) });
  });
  for (const end of ["pointerup", "pointercancel"] as const) canvas.addEventListener(end, () => (drag = undefined));

  save.addEventListener("click", async () => {
    saving = true;
    drag = undefined;
    cancel.disabled = true;
    status.className = "status";
    status.textContent = messages.editSaving();
    draw();
    try {
      saved(await Versions.edit(image, change));
    } catch (err) {
      status.className = "status bad";
      status.textContent = errorText(err);
    } finally {
      saving = false;
      cancel.disabled = false;
      draw();
    }
  });

  draw();
  return [head, tools, el("p", "muted edit-hint", messages.editHint()), status, stage];
}
