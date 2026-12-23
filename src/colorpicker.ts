// The colors to pick from for a tag: some at a click, a random one, or any,
// from a square and by its red, green and blue.
import { el } from "./dom";
import { messages } from "./locales";
import { hexOf, hsvToRGB, parseHex, rgbToHSV, tagPalette, type HSV } from "./model";
import { paint } from "./tags";

/** What stands for a color picked at random, as in Go. */
export const anyColor = -1;

/** colorPicker offers the colors, and a random one when that is selected.
 * onPick gets each color picked, before it is saved. */
export function colorPicker(selected: number, onPick: (color: number) => void = () => {}) {
  const root = el("div", "color-picker");
  const choices = el("div", "tag-colors");
  choices.setAttribute("role", "radiogroup");
  choices.ariaLabel = messages.tagColor();
  let color = selected;
  const pick = (c: number) => {
    color = c;
    onPick(c);
  };
  const panel = colorPanel(pick);

  const choice = (value: string, checked: boolean, act: () => void) => {
    const label = el("label");
    const radio = el("input");
    radio.type = "radio";
    radio.name = "tag-color";
    radio.value = value;
    radio.checked = checked;
    radio.addEventListener("change", () => {
      panel.root.hidden = value !== "custom";
      act();
    });
    label.append(radio);
    choices.append(label);
    return { label, radio };
  };

  if (selected === anyColor) {
    const { label } = choice("random", true, () => pick(anyColor));
    label.className = "text";
    label.append(messages.tagColorRandom());
  }
  tagPalette.forEach((c, i) => {
    const { label, radio } = choice(hexOf(c), c === selected, () => pick(c));
    label.title = radio.ariaLabel = messages.tagColorName(i);
    paint(label, c);
  });
  const isCustom = selected !== anyColor && !tagPalette.includes(selected);
  const custom = choice("custom", isCustom, () => {
    // It goes on from the color there was.
    const from = color === anyColor ? tagPalette[0]! : color;
    panel.set(from);
    pick(from);
    panel.root.scrollIntoView({ block: "nearest" });
  });
  custom.label.className = "text";
  custom.label.append(messages.tagColorCustom());
  panel.root.hidden = !isCustom;
  if (isCustom) panel.set(selected);

  root.append(choices, panel.root);
  return { root, color: () => color };
}

const clamp = (n: number, max: number) => Math.min(max, Math.max(0, n));

/** colorPanel picks any color. */
function colorPanel(onPick: (color: number) => void) {
  const root = el("div", "color-panel");
  // Kept apart from the color, as gray has no hue, nor black a saturation.
  let hsv: HSV = { h: 0, s: 0, v: 1 };
  let color = 0;

  // Saturation goes to the right, brightness up.
  const square = el("div", "color-square");
  square.tabIndex = 0;
  square.setAttribute("role", "slider");
  square.ariaLabel = messages.colorShade();
  const thumb = el("span", "color-thumb");
  square.append(thumb);

  const hue = el("input", "color-hue");
  hue.type = "range";
  hue.min = "0";
  hue.max = "359";
  hue.ariaLabel = hue.title = messages.colorHue();

  const fields = el("div", "color-fields");
  const field = (name: string) => {
    const label = el("label", "", name);
    const input = el("input");
    input.autocomplete = "off";
    input.spellcheck = false;
    label.append(input);
    fields.append(label);
    // What was typed gives way to the color it made.
    input.addEventListener("change", () => show());
    return input;
  };
  const channels = ["R", "G", "B"].map((name, i) => {
    const input = field(name);
    input.type = "number";
    input.min = "0";
    input.max = "255";
    input.addEventListener("input", () => {
      if (input.value === "") return;
      const shift = 16 - 8 * i;
      typed((color & ~(0xff << shift)) | (clamp(Math.round(input.valueAsNumber), 255) << shift), input);
    });
    return input;
  });
  const hex = field("HEX");
  hex.className = "color-hex";
  hex.addEventListener("input", () => {
    const c = parseHex(hex.value);
    if (c !== undefined) typed(c, hex);
  });

  /** show shows the color, but in the field that is typed in. */
  function show(except?: HTMLInputElement) {
    const { h, s, v } = hsv;
    square.style.setProperty("--pure", hexOf(hsvToRGB({ h, s: 1, v: 1 })));
    square.style.setProperty("--color", hexOf(color));
    thumb.style.left = `${s * 100}%`;
    thumb.style.top = `${(1 - v) * 100}%`;
    const percent = [s, v].map((n) => `${Math.round(n * 100)}%`);
    square.ariaValueNow = String(Math.round(s * 100));
    square.ariaValueText = percent.join(", ");
    hue.value = String(Math.round(h));
    channels.forEach((input, i) => {
      if (input !== except) input.value = String((color >> (16 - 8 * i)) & 0xff);
    });
    if (hex !== except) hex.value = hexOf(color);
  }

  function set(c: number, except?: HTMLInputElement) {
    color = c;
    const to = rgbToHSV(c);
    hsv = { h: to.s ? to.h : hsv.h, s: to.v ? to.s : hsv.s, v: to.v };
    show(except);
  }

  function typed(c: number, input: HTMLInputElement) {
    set(c, input);
    onPick(c);
  }

  function move(to: Partial<HSV>) {
    hsv = { ...hsv, ...to };
    color = hsvToRGB(hsv);
    show();
    onPick(color);
  }

  hue.addEventListener("input", () => move({ h: hue.valueAsNumber }));

  let dragging = false;
  const drag = (e: PointerEvent) => {
    const r = square.getBoundingClientRect();
    move({ s: clamp((e.clientX - r.left) / r.width, 1), v: 1 - clamp((e.clientY - r.top) / r.height, 1) });
  };
  square.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    e.preventDefault(); // no text is selected
    square.focus();
    dragging = true;
    drag(e);
    square.setPointerCapture(e.pointerId);
  });
  square.addEventListener("pointermove", (e) => {
    if (dragging) drag(e);
  });
  for (const end of ["pointerup", "pointercancel"] as const) square.addEventListener(end, () => (dragging = false));
  square.addEventListener("keydown", (e) => {
    const step = e.shiftKey ? 0.1 : 0.01;
    const { s, v } = hsv;
    if (e.key === "ArrowLeft") move({ s: clamp(s - step, 1) });
    else if (e.key === "ArrowRight") move({ s: clamp(s + step, 1) });
    else if (e.key === "ArrowUp") move({ v: clamp(v + step, 1) });
    else if (e.key === "ArrowDown") move({ v: clamp(v - step, 1) });
    else return;
    e.preventDefault();
  });

  root.append(square, hue, fields);
  return { root, set };
}
