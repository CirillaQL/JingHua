/** Place images in reading order, resolving equal column heights left to right.
 * Ratios are height / width. A caption belongs to its own image. */
export function masonry(width: number, minimum: number, ratios: number[], gap: number, caption: number) {
  const count = Math.max(1, Math.floor((width + gap) / (minimum + gap)));
  const column = (width - gap * (count - 1)) / count;
  const next = new Array<number>(count).fill(0);
  const positions = ratios.map(ratio => {
    let slot = 0;
    for (let i = 1; i < count; i++) {
      if (next[i]! < next[slot]!) slot = i;
    }
    const top = next[slot]!;
    const height = Math.max(1, Math.round(column * ratio));
    next[slot] = top + height + caption + gap;
    return { left: slot * (column + gap), top, height };
  });
  return { column, positions, height: Math.max(0, Math.max(...next) - gap) };
}

// Reuse known dimensions when filtering or returning from the viewer.
// Thumbnail URLs include the file's modification time.
const ratios = new Map<string, number>();
const placeholder = 2 / 3;

export function layoutGallery(grid: HTMLElement, zoom: HTMLInputElement) {
  const tiles = Array.from(grid.children) as HTMLElement[];
  const images = tiles.map(tile => tile.querySelector("img")!);
  const sizes = images.map(img => ratios.get(img.src) ?? placeholder);
  const style = getComputedStyle(grid);
  const gap = parseFloat(style.columnGap);
  const caption = parseFloat(style.getPropertyValue("--caption"));
  let width = 0;
  let frame = 0;
  let previous: ReturnType<typeof masonry>["positions"] = [];

  function layout() {
    frame = 0;
    width = grid.clientWidth;
    if (!width) return;
    const { column, positions, height } = masonry(width, zoom.valueAsNumber, sizes, gap, caption);
    grid.style.setProperty("--column", column + "px");
    grid.style.height = height + "px";
    positions.forEach(({ left, top, height }, i) => {
      const tile = tiles[i]!;
      const before = previous[i];
      if (before?.left !== left) tile.style.left = left + "px";
      if (before?.top !== top) tile.style.top = top + "px";
      if (before?.height !== height) tile.style.setProperty("--thumbnail", height + "px");
    });
    previous = positions;
  }

  function schedule() {
    if (!frame) frame = requestAnimationFrame(layout);
  }

  images.forEach((img, i) => {
    img.addEventListener("load", () => {
      if (!grid.isConnected || !img.naturalWidth || !img.naturalHeight) return;
      const ratio = img.naturalHeight / img.naturalWidth;
      if (ratios.size >= 10000) ratios.delete(ratios.keys().next().value!);
      ratios.set(img.src, ratio);
      if (sizes[i] === ratio) return;
      sizes[i] = ratio;
      schedule();
    }, { once: true });
  });

  // Give lazy images positions before restoring scroll or requesting a preview.
  layout();
  const observer = new ResizeObserver(() => {
    if (grid.clientWidth === width) return;
    // The inspector changes the column count after the click. Keep a visible
    // selection in view, but don't jump back to one scrolled out of sight.
    const selected = grid.querySelector<HTMLElement>('.tile[aria-pressed="true"]');
    const rect = selected?.getBoundingClientRect();
    const viewport = grid.parentElement!.getBoundingClientRect();
    const visible = rect && rect.top < viewport.bottom && rect.bottom > viewport.top;
    cancelAnimationFrame(frame);
    layout();
    if (visible) selected?.scrollIntoView({ block: "nearest" });
  });
  observer.observe(grid);
  zoom.addEventListener("input", schedule);
  return () => {
    observer.disconnect();
    zoom.removeEventListener("input", schedule);
    cancelAnimationFrame(frame);
  };
}
