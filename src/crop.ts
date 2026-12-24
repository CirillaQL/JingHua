// What an edit does to an image, apart from the page, so that it can be
// tested. A Change mirrors the image, then turns it, then crops it.
import type { Change, Crop } from "./mygo";

export type Point = { x: number; y: number };

/** Grip is what a drag takes hold of: nothing yet, for a new crop, all of the
 * crop, or its edges, -1 for the left or the top one and 1 for the other. */
export type Grip = "new" | "move" | Point;

export const whole: Readonly<Crop> = { x: 0, y: 0, width: 1, height: 1 };

export const unchanged = (): Change => ({ flip: false, turns: 0, crop: { ...whole } });

export const isWhole = (c: Crop) => c.width === 1 && c.height === 1;

export const changes = (c: Change) => c.flip || c.turns !== 0 || !isWhole(c.crop);

/** between is the crop between two points, kept in the image. */
function between(a: Point, b: Point): Crop {
  // Sums of fractions may be off by a little.
  const keep = (n: number) => (n < 1e-9 ? 0 : n > 1 - 1e-9 ? 1 : n);
  const [x0, x1] = [keep(Math.min(a.x, b.x)), keep(Math.max(a.x, b.x))];
  const [y0, y1] = [keep(Math.min(a.y, b.y)), keep(Math.max(a.y, b.y))];
  return { x: x0, y: y0, width: x1 - x0, height: y1 - y0 };
}

/** turned turns what shows, the crop with it, by quarters clockwise. */
export function turned(c: Change, quarters: number): Change {
  let { crop } = c;
  const n = ((quarters % 4) + 4) % 4;
  for (let i = 0; i < n; i++) {
    const { x, y, width, height } = crop;
    crop = between({ x: 1 - y - height, y: x }, { x: 1 - y, y: x + width });
  }
  return { flip: c.flip, turns: (c.turns + n) % 4, crop };
}

/** flipped mirrors what shows, the crop with it: left to right, or top to
 * bottom. */
export function flipped(c: Change, vertical = false): Change {
  // To mirror what was turned is to turn what was mirrored the other way.
  const { x, y, width, height } = c.crop;
  const crop = between({ x: 1 - x - width, y }, { x: 1 - x, y: y + height });
  const flat = { flip: !c.flip, turns: (4 - c.turns) % 4, crop };
  return vertical ? turned(flat, 2) : flat;
}

/** gripAt returns what a press at p takes hold of; near is how far from an
 * edge is still on it. */
export function gripAt(crop: Crop, p: Point, near: Point): Grip {
  const edge = (at: number, start: number, size: number, near: number) => {
    const [a, b] = [Math.abs(at - start), Math.abs(at - start - size)];
    return Math.min(a, b) > near ? 0 : a < b ? -1 : 1;
  };
  const inside = (at: number, start: number, size: number, near: number) => at >= start - near && at <= start + size + near;
  if (!inside(p.x, crop.x, crop.width, near.x) || !inside(p.y, crop.y, crop.height, near.y)) return "new";
  const grip = { x: edge(p.x, crop.x, crop.width, near.x), y: edge(p.y, crop.y, crop.height, near.y) };
  if (grip.x || grip.y) return grip;
  return isWhole(crop) ? "new" : "move";
}

/** dragged returns the crop there was once grip is dragged from a point to
 * another. */
export function dragged(crop: Crop, grip: Grip, from: Point, to: Point): Crop {
  const clamp = (n: number, low = 0, high = 1) => Math.min(Math.max(n, low), high);
  const end = { x: crop.x + crop.width, y: crop.y + crop.height };
  let next: Crop;
  if (grip === "new") {
    next = between({ x: clamp(from.x), y: clamp(from.y) }, { x: clamp(to.x), y: clamp(to.y) });
  } else if (grip === "move") {
    return {
      ...crop,
      x: clamp(crop.x + to.x - from.x, 0, 1 - crop.width),
      y: clamp(crop.y + to.y - from.y, 0, 1 - crop.height),
    };
  } else {
    next = between(
      { x: grip.x < 0 ? clamp(to.x) : crop.x, y: grip.y < 0 ? clamp(to.y) : crop.y },
      { x: grip.x > 0 ? clamp(to.x) : end.x, y: grip.y > 0 ? clamp(to.y) : end.y },
    );
  }
  return next.width > 0 && next.height > 0 ? next : crop;
}

/** sizeAfter is the size, in pixels, of an image of width by height once
 * changed: as internal/edit rounds it. */
export function sizeAfter(width: number, height: number, c: Change): [number, number] {
  if (c.turns % 2) [width, height] = [height, width];
  const span = (at: number, size: number, n: number) => {
    const from = Math.min(Math.round(at * n), n - 1);
    return Math.max(Math.min(Math.round((at + size) * n), n), from + 1) - from;
  };
  return [span(c.crop.x, c.crop.width, width), span(c.crop.y, c.crop.height, height)];
}
