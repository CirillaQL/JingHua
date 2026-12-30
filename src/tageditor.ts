// The tags of the image shown, in its details: to take off, and to add as in
// the sidebar of a list.
import { Tags, type Image } from "./mygo";
import { byName, taggedMessage } from "./model";
import { el, errorText, icon } from "./dom";
import { messages } from "./locales";
import { disclosure, tagPicker, type TagPicker } from "./tagpicker";
import * as tags from "./tags";

// The editor made last, which may show no more.
let current: { root: HTMLElement; picker: TagPicker; reload: () => void } | undefined;

const showing = () => (current?.root.isConnected ? current : undefined);

/** reload reads the tags of the image again, as some may have changed. */
export function reload() {
  showing()?.reload();
}

/** renamed keeps a tag picked that has another name now, or none. */
export function renamed(from: string, to?: string) {
  showing()?.picker.renamed(from, to);
}

/** editor shows the tags of image, to add to and remove from. */
export function editor(image: Image, onEdited?: () => void): HTMLElement {
  const root = el("section", "tag-editor");
  const chips = el("div", "chips");

  const picker = tagPicker((names) =>
    run(async () => {
      try {
        const result = await Tags.addToImages([image.path], names);
        picker.say(taggedMessage(result), result.failed.length > 0);
      } catch (err) {
        picker.say(errorText(err), true);
      }
      return Tags.of(image.path);
    }),
  );
  // What went wrong but in adding, as that may be hidden.
  const problem = el("p", "status bad");
  problem.setAttribute("role", "alert");
  const add = el("button", "secondary add-chip");
  add.type = "button";
  add.ariaLabel = add.title = messages.tagAddLabel();
  add.append(icon("plus"));
  const body = el("div", "disclosure-body");
  body.hidden = true;
  add.ariaExpanded = "false";
  add.addEventListener("click", () => {
    body.hidden = !body.hidden;
    add.ariaExpanded = String(!body.hidden);
  });
  if (onEdited) {
    body.append(...picker.parts);
    root.append(el("h2", "", messages.galleryTags()), chips, problem, body);
  } else {
    root.append(el("h2", "", messages.tags()), chips, problem, disclosure("h3", ...picker.parts));
  }

  const show = (names: string[]) => {
    chips.replaceChildren(
      ...names.sort((a, b) => byName({ name: a }, { name: b })).map((name) => {
        const chip = tags.colored(el("span", "chip"), name);
        const label = el("span", "label", name);
        label.title = name;
        const remove = el("button", "", "×");
        remove.type = "button";
        remove.title = remove.ariaLabel = messages.tagRemove(name);
        remove.addEventListener("click", () => {
          picker.say("");
          void run(() => Tags.remove(image.path, name));
        });
        chip.append(label, remove);
        return chip;
      }),
    );
    if (onEdited) chips.append(add);
    else if (names.length === 0) chips.append(el("span", "muted", messages.tagsNone()));
    picker.setHas(new Set(names));
    // Those added, so that they don't come back picked once taken off.
    picker.unpick(names);
  };

  // Changes run one after the other, so that the last answer is the last
  // state.
  let queue = Promise.resolve();
  const run = (call: () => Promise<string[]>, edited = true) =>
    (queue = queue.then(async () => {
      try {
        const names = await call();
        problem.textContent = "";
        await tags.refresh(); // for the colors of new ones
        show(names);
        if (edited) onEdited?.();
      } catch (err) {
        problem.textContent = errorText(err);
        await tags.refresh();
        picker.show();
      }
    }));

  const load = () => run(() => Tags.of(image.path), false);
  current = { root, picker, reload: () => void load() };
  void load();
  return root;
}
