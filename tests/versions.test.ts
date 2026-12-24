import { expect, test } from "bun:test";
import { changes, dragged, flipped, gripAt, sizeAfter, turned, unchanged, whole } from "../src/crop";
import { messagesIn } from "../src/locales";
import type { Change, Crop } from "../src/mygo";
import { describe } from "../src/versions";

const crop = (x: number, y: number, width: number, height: number): Crop => ({ x, y, width, height });
const close = (a: Crop, b: Crop) => {
  for (const k of ["x", "y", "width", "height"] as const) expect(a[k]).toBeCloseTo(b[k], 9);
};

// Where the change puts a point of the image, before the crop.
function place(c: Change, x: number, y: number): [number, number] {
  if (c.flip) x = 1 - x;
  for (let i = 0; i < c.turns; i++) [x, y] = [1 - y, x];
  return [x, y];
}

test("turning and mirroring change what shows", () => {
  const starts = [unchanged(), turned(unchanged(), 1), flipped(unchanged()), flipped(turned(unchanged(), 3))];
  for (const start of starts) {
    const [x, y] = place(start, 0.2, 0.3);
    const at = (c: Change, want: [number, number]) => {
      const got = place(c, 0.2, 0.3);
      expect(got[0]).toBeCloseTo(want[0], 9);
      expect(got[1]).toBeCloseTo(want[1], 9);
    };
    at(turned(start, 1), [1 - y, x]);
    at(turned(start, -1), [y, 1 - x]);
    at(flipped(start), [1 - x, y]);
    at(flipped(start, true), [x, 1 - y]);
  }
});

test("the crop goes with the image", () => {
  const start = { ...unchanged(), crop: crop(0.1, 0.2, 0.3, 0.4) };
  close(turned(start, 1).crop, crop(0.4, 0.1, 0.4, 0.3));
  close(turned(start, -1).crop, crop(0.2, 0.6, 0.4, 0.3));
  close(flipped(start).crop, crop(0.6, 0.2, 0.3, 0.4));
  close(flipped(start, true).crop, crop(0.1, 0.4, 0.3, 0.4));
  close(turned(start, 4).crop, start.crop);
});

test("what is undone is no change", () => {
  expect(changes(unchanged())).toBe(false);
  expect(changes(turned(unchanged(), 1))).toBe(true);
  expect(changes(turned(turned(unchanged(), 1), -1))).toBe(false);
  expect(changes(flipped(flipped(unchanged(), true), true))).toBe(false);
  expect(changes({ ...unchanged(), crop: crop(0, 0, 0.5, 1) })).toBe(true);
});

test("a drag crops", () => {
  const near = { x: 0.02, y: 0.02 };
  expect(gripAt(whole, { x: 0.5, y: 0.5 }, near)).toBe("new");
  expect(gripAt(whole, { x: 0.99, y: 0.5 }, near)).toEqual({ x: 1, y: 0 });
  const c = crop(0.2, 0.2, 0.4, 0.4);
  expect(gripAt(c, { x: 0.4, y: 0.4 }, near)).toBe("move");
  expect(gripAt(c, { x: 0.21, y: 0.59 }, near)).toEqual({ x: -1, y: 1 });
  expect(gripAt(c, { x: 0.9, y: 0.4 }, near)).toBe("new");

  // Drawn in any direction, and kept in the image.
  close(dragged(whole, "new", { x: 0.8, y: 0.5 }, { x: 0.2, y: 1.7 }), crop(0.2, 0.5, 0.6, 0.5));
  close(dragged(c, "move", { x: 0.4, y: 0.4 }, { x: 5, y: 0.3 }), crop(0.6, 0.1, 0.4, 0.4));
  close(dragged(c, { x: 1, y: 0 }, { x: 0.6, y: 0.4 }, { x: 0.7, y: 0.9 }), crop(0.2, 0.2, 0.5, 0.4));
  // Past the other edge.
  close(dragged(c, { x: -1, y: 0 }, { x: 0.2, y: 0.4 }, { x: 0.8, y: 0.4 }), crop(0.6, 0.2, 0.2, 0.4));
  // A press alone is no crop.
  expect(dragged(c, "new", { x: 0.9, y: 0.9 }, { x: 0.9, y: 0.9 })).toEqual(c);
});

test("the size after a change", () => {
  expect(sizeAfter(300, 200, unchanged())).toEqual([300, 200]);
  expect(sizeAfter(300, 200, { flip: false, turns: 1, crop: crop(0, 0, 0.5, 0.1) })).toEqual([100, 30]);
  expect(sizeAfter(3, 3, { flip: false, turns: 0, crop: crop(0.9, 0.9, 1e-9, 1e-9) })).toEqual([1, 1]);
});

test("versions say how they were made", () => {
  const zh = messagesIn("zh-Hans");
  expect(describe({ edit: "", from: -1 }, zh)).toBe("");
  expect(describe({ edit: "crop,rotate", from: 0 }, zh)).toBe("裁剪、旋转 · 基于原图");
  expect(describe({ edit: "flip", from: 2 }, messagesIn("en"))).toBe("Flipped · from Version 2");
  // One of a later app.
  expect(describe({ edit: "recolor", from: -1 }, zh)).toBe("");
});
