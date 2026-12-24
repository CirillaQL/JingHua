// The versions of the image shown, in its details: to see each, and to make
// one the current, which stands for them all in lists.
import { Versions, type Image, type Version } from "./mygo";
import { el, errorText } from "./dom";
import { messages, type Messages } from "./locales";
import { thumbnailURL } from "./model";

/** versionName names a version by its number. */
const versionName = (number: number, say: Messages) => (number === 0 ? say.versionOriginal() : say.versionNumber(number));

/** describe tells what was done to make a version, and to which; nothing of
 * the original. */
export function describe(v: Pick<Version, "edit" | "from">, say: Messages = messages): string {
  const kinds: Record<string, () => string> = { crop: say.versionCrop, rotate: say.versionRotate, flip: say.versionFlip };
  const done = v.edit.split(",").flatMap((kind) => kinds[kind]?.() ?? []);
  const parts = done.length ? [done.join(say.listSeparator())] : [];
  if (v.from >= 0) parts.push(say.versionFrom(versionName(v.from, say)));
  return parts.join(" · ");
}

/** find returns the image at path if it is one of several versions. */
export async function find(path: string): Promise<Image | undefined> {
  try {
    return (await Versions.of(path)).find((v) => v.image.path === path)?.image;
  } catch {
    return undefined; // gone
  }
}

/** list shows the versions of image, if it has others. */
export function list(
  image: Image,
  on: { open: (version: Image) => void; loaded: (current: Image) => void; changed: () => Promise<void> },
): HTMLElement {
  const root = el("section", "version-list");
  root.hidden = true;
  const rows = el("div");
  const problem = el("p", "status bad");
  problem.setAttribute("role", "alert");
  root.append(el("h2", "", messages.versions()), problem, rows);

  const row = (v: Version) => {
    const r = el("div", "version");
    const open = el("button", "version-open");
    open.type = "button";
    open.title = v.image.name;
    open.ariaCurrent = String(v.image.path === image.path);
    const img = el("img");
    img.alt = "";
    img.src = thumbnailURL(v.image);
    const text = el("span");
    text.append(el("span", "label", versionName(v.number, messages)));
    const done = describe(v);
    if (done) text.append(el("span", "label muted", done));
    open.append(img, text);
    open.addEventListener("click", () => {
      if (v.image.path !== image.path) on.open(v.image);
    });
    r.append(open);
    if (v.current) {
      r.append(el("span", "muted", messages.versionCurrent()));
    } else {
      const use = el("button", "secondary", messages.versionUse());
      use.type = "button";
      use.title = messages.versionUseHint();
      use.addEventListener("click", async () => {
        use.disabled = true;
        try {
          await Versions.use(v.image.path);
          await on.changed();
        } catch (err) {
          await load();
          problem.textContent = errorText(err);
          return;
        }
        await load();
      });
      r.append(use);
    }
    return r;
  };

  const load = async () => {
    try {
      const all = await Versions.of(image.path);
      if (!root.isConnected) return;
      problem.textContent = "";
      rows.replaceChildren(...(all.length > 1 ? all.map(row) : []));
      root.hidden = all.length < 2;
      const current = all.find((v) => v.current);
      if (current) on.loaded(current.image);
    } catch (err) {
      problem.textContent = errorText(err);
      root.hidden = false;
    }
  };
  void load();
  return root;
}
