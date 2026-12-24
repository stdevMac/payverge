import axe from "axe-core";

/**
 * Elements whose visible text is missing from their accessible name, as axe
 * sees them. axe draws text on a canvas to spot icon fonts; jsdom has no
 * canvas, so every glyph is reported as ordinary text.
 */
export async function visibleTextNotInName(root: Element): Promise<string[]> {
  const context = {
    canvas: {},
    measureText: (text: string) => ({ width: text.length * 10 }),
    getImageData: (_x: number, _y: number, width: number, height: number) => ({
      data: new Uint8ClampedArray(width * height * 4).fill(1),
    }),
    fillText: () => undefined,
    clearRect: () => undefined,
  } as unknown as CanvasRenderingContext2D;
  const canvas = jest
    .spyOn(HTMLCanvasElement.prototype, "getContext")
    .mockReturnValue(context as never);
  // Without layout, the scroll lock of an open dialog looks like it clips it all.
  const page = document.documentElement;
  const { overflow } = page.style;
  page.style.overflow = "";
  try {
    const { incomplete, passes, violations } = await axe.run(root, {
      runOnly: ["label-content-name-mismatch"],
    });
    // Undecided or skipped checks would make a clean result meaningless.
    expect(incomplete).toEqual([]);
    expect(passes.length + violations.length).toBeGreaterThan(0);
    return violations.flatMap((rule) => rule.nodes.map((node) => node.html));
  } finally {
    page.style.overflow = overflow;
    canvas.mockRestore();
  }
}
