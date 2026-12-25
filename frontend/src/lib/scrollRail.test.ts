/** @jest-environment jsdom */
import { scrollRailToChild } from "./scrollRail";

const box = (left: number, right: number) =>
  ({ left, right, width: right - left }) as DOMRect;

function rail(view: [number, number], child: [number, number], dir = "ltr") {
  const element = document.createElement("div");
  element.style.direction = dir;
  const inner = element.appendChild(document.createElement("button"));
  document.body.append(element);
  element.scrollLeft = 100;
  element.getBoundingClientRect = () => box(...view);
  inner.getBoundingClientRect = () => box(...child);
  return { element, inner };
}

it.each([
  ["a child past the end", [0, 300], [280, 380], "nearest", "ltr", 180],
  ["a child before the start", [0, 300], [-40, 60], "nearest", "ltr", 60],
  ["a child that shows already", [0, 300], [20, 120], "nearest", "ltr", 100],
  ["a child wider than the rail", [0, 100], [50, 250], "nearest", "ltr", 150],
  ["the start, left to right", [0, 300], [120, 220], "start", "ltr", 220],
  ["the start, right to left", [0, 300], [80, 180], "start", "rtl", -20],
] as const)("moves the rail alone to %s", (_, view, child, align, dir, expected) => {
  const page = jest.fn();
  HTMLElement.prototype.scrollIntoView = page;
  const { element, inner } = rail([...view], [...child], dir);
  scrollRailToChild(element, inner, align);
  expect(element.scrollLeft).toBe(expected);
  expect(page).not.toHaveBeenCalled();
});
