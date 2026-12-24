import { isChunkLoadError, retryAfterError } from "./chunkLoadError";
import { reloadPage } from "./reloadPage";

jest.mock("./reloadPage", () => ({ reloadPage: jest.fn() }));

describe("isChunkLoadError", () => {
  it.each([
    Object.assign(new Error("x"), { name: "ChunkLoadError" }),
    new Error("Loading chunk 8436 failed"),
    new Error("Loading CSS chunk 12 failed.\n(/_next/static/css/a.css)"),
    Object.assign(new Error("x"), { code: "CSS_CHUNK_LOAD_FAILED" }),
  ])("detects %s", (error) => {
    expect(isChunkLoadError(error)).toBe(true);
  });

  it("returns false for ordinary errors", () => {
    expect(isChunkLoadError(new Error("tab exploded"))).toBe(false);
    expect(isChunkLoadError(null)).toBe(false);
  });
});

describe("retryAfterError", () => {
  it("soft-resets an ordinary error without reloading", () => {
    const reset = jest.fn();
    retryAfterError(new Error("boom"), reset);
    expect(reset).toHaveBeenCalledTimes(1);
    expect(reloadPage).not.toHaveBeenCalled();
  });
});
