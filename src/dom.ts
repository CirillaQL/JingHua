export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className = "",
  text = "",
): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (className) e.className = className;
  if (text) e.textContent = text;
  return e;
}

export function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/**
 * closeOnBackdrop closes dialog when the backdrop around it is pressed: its
 * contents cover it, so a press on the dialog itself is one there.
 */
export function closeOnBackdrop(dialog: HTMLDialogElement) {
  dialog.addEventListener("pointerdown", (e) => {
    if (e.target === dialog) dialog.close();
  });
}

// Line icons, drawn in a square of 16.
const icons = {
  search: "M11 7a4.5 4.5 0 1 1-9 0 4.5 4.5 0 0 1 9 0m-1 3 4 4",
  sort: "M2 3h7M2 7h5M2 11h3M12 3v10m-3-3 3 3 3-3",
  filter: "M2 3h12l-4.8 5.4v4L6.8 14V8.4z",
  grid: "M2 2h4.5v4.5H2zM9.5 2H14v4.5H9.5zM2 9.5h4.5V14H2zM9.5 9.5H14V14H9.5z",
  expand: "M2 6V2h4m4 0h4v4m0 4v4h-4m-4 0H2v-4",
  layers: "M8 2 1.5 5.5 8 9l6.5-3.5zM1.5 8.5 8 12l6.5-3.5M1.5 11.5 8 15l6.5-3.5",
  more: "M3 8h.1M8 8h.1M13 8h.1",
  sliders: "M1.5 4.5h7M12.5 4.5h2M1.5 11.5h2M7.5 11.5h7M8.5 2.5h4v4h-4zM3.5 9.5h4v4h-4z",
  check: "M3.5 8.5l3 3 6-7",
  chevron: "M6 3l5 5-5 5",
  copy: "M5.5 5.5h8v8h-8zM2.5 10.5v-8h8",
  flipHorizontal: "M8 1.5v13M5.8 4v8h-4.3zM10.2 4v8h4.3z",
  flipVertical: "M1.5 8h13M4 5.8h8v-4.3zM4 10.2h8v4.3z",
  folder: "M1.5 3h4.5l1.5 2h7v8.5h-13z",
  folders: "M1.5 5h3.7l1.3 1.8h5.5v6.7h-10.5zM4 5v-2.5h3.7l1.3 1.8h5.5v6.7h-2.5",
  panelRight: "M1.5 2.5h13v11h-13zM10 2.5v11",
  pencil: "M2.5 13.5l.8-3.2 7.9-7.9 2.4 2.4-7.9 7.9zM9.6 4l2.4 2.4",
  plus: "M8 3v10M3 8h10",
  rotateLeft: "M2.5 2.5v3.7h3.7M2.8 6a5.6 5.6 0 1 1-.3 3.6",
  rotateRight: "M13.5 2.5v3.7h-3.7M13.2 6a5.6 5.6 0 1 0 .3 3.6",
  sparkle: "M6.5 3l1.2 3.3L11 7.5 7.7 8.7 6.5 12 5.3 8.7 2 7.5l3.3-1.2zM12 9.5l.7 1.8 1.8.7-1.8.7-.7 1.8-.7-1.8-1.8-.7 1.8-.7zM12.5 1.5v3M11 3h3",
  trash: "M2.5 4.5h11M6 4.5v-2h4v2M4 4.5l.6 9h6.8l.6-9M6.8 7v4M9.2 7v4",
  versions: "M5.5 1.5h9v9h-9zM10.5 13v1.5h-9v-9h1.5",
  warning: "M8 2l6.5 11.5h-13zM8 6.5v3.5M8 11v1.2",
};

export function icon(name: keyof typeof icons): SVGSVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("class", `icon icon-${name}`);
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", icons[name]);
  svg.append(path);
  return svg;
}
