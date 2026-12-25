/**
 * Scrolls a horizontal rail so that `child` shows, and nothing else.
 * scrollIntoView also moves the page when the rail itself is off screen, which
 * throws a guest who is reading further down back to the top. Works in both
 * writing directions, since it only uses distances on the screen.
 */
export function scrollRailToChild(
  rail: HTMLElement,
  child: HTMLElement,
  align: "nearest" | "start" = "nearest",
): void {
  const view = rail.getBoundingClientRect();
  const box = child.getBoundingClientRect();
  const rtl = getComputedStyle(rail).direction === "rtl";
  const toStart = rtl ? box.right - view.right : box.left - view.left;

  let distance = 0;
  if (align === "start" || box.width > view.width) distance = toStart;
  else if (box.left < view.left) distance = box.left - view.left;
  else if (box.right > view.right) distance = box.right - view.right;

  if (distance !== 0) rail.scrollLeft += distance;
}
