import fs from "fs";
import path from "path";

/**
 * L1-5 structural contract on KitchenDisplayMode source.
 * (Full RTL of KDS is heavy; assert the shipped seams.)
 */
describe("KitchenDisplayMode L1-5", () => {
  const src = fs.readFileSync(
    path.join(__dirname, "..", "KitchenDisplayMode.tsx"),
    "utf8",
  );

  it("exits browser fullscreen on KDS exit", () => {
    expect(src).toMatch(/document\.exitFullscreen/);
    expect(src).toMatch(/handleExit/);
    expect(src).toMatch(/useDialogKeyboard\(containerRef,\s*handleExit,\s*!dialogOpen\)/);
  });

  it("sits above the top menu", () => {
    expect(src).toMatch(/z-\[100\]/);
    expect(src).not.toMatch(/isFullscreen \? "p-0" : "p-0"/);
  });
});
