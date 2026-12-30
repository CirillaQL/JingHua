import { expect, test } from "bun:test";
import { masonry } from "../src/masonry";

test("equal widths, natural heights and shortest-column placement in reading order", () => {
  // The fifth photo is wide, so the sixth goes under it, then under the first.
  const layout = masonry(1064, 180, [1.06, 4/3, 4/3, 4/3, 0.75, 0.75, 0.75, 0.75, 0.75], 16, 26);
  expect(layout.column).toBe(200);
  expect(layout.positions.map(p => p.left)).toEqual([0, 216, 432, 648, 864, 864, 0, 216, 432]);
  expect(layout.positions.map(p => p.top)).toEqual([0, 0, 0, 0, 0, 192, 254, 309, 309]);
  expect(layout.height).toBe(485);
});

test("reflow respects the gap, the last column edge and the tallest stack", () => {
  const ratios = [1.5, 0.5, 1, 0.7, 0.35, 2, 1.33, 2.5];
  for (const [width, min] of [[692, 180], [692, 300], [391, 180], [100, 180]] as const) {
    const { column, height, positions } = masonry(width, min, ratios, 16, 26);
    const bottom = new Map<number, number>();
    positions.forEach((p, i) => {
      expect(p.top).toBe(bottom.has(p.left) ? bottom.get(p.left)! + 16 : 0);
      expect(Math.abs(p.height - ratios[i]! * column)).toBeLessThanOrEqual(0.5);
      bottom.set(p.left, p.top + p.height + 26);
    });
    expect(Math.max(...bottom.keys()) + column).toBeCloseTo(width);
    expect(Math.max(...bottom.values())).toBe(height);
  }
  expect(masonry(500, 180, [], 16, 26).height).toBe(0);
});
