/** @jest-environment jsdom */
import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { DOWNLOAD_OBJECT_URL_TTL_MS, saveBlob } from "./saveBlob";

describe("saveBlob", () => {
  const revoke = jest.fn();
  let clicked: { href: string; download: string }[] = [];

  beforeEach(() => {
    jest.useFakeTimers();
    revoke.mockClear();
    clicked = [];
    Object.assign(URL, {
      createObjectURL: jest.fn(() => "blob:file"),
      revokeObjectURL: revoke,
    });
    jest
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        clicked.push({ href: this.href, download: this.download });
      });
  });
  afterEach(() => {
    jest.restoreAllMocks();
    jest.useRealTimers();
  });

  it("keeps the file alive while Safari still has to read it", () => {
    saveBlob(new Blob(["a,b"]), "sales.csv");
    expect(clicked).toEqual([{ href: "blob:file", download: "sales.csv" }]);
    expect(document.querySelector("a")).toBeNull();
    jest.advanceTimersByTime(DOWNLOAD_OBJECT_URL_TTL_MS - 1);
    expect(revoke).not.toHaveBeenCalled();
    jest.advanceTimersByTime(1);
    expect(revoke).toHaveBeenCalledWith("blob:file");
  });

  it("releases the file at once when the click fails", () => {
    (HTMLAnchorElement.prototype.click as jest.Mock).mockImplementation(() => {
      throw new Error("blocked");
    });
    expect(() => saveBlob(new Blob(["x"]), "x.txt")).toThrow("blocked");
    expect(revoke).toHaveBeenCalledTimes(1);
  });

  it("is the only way the app downloads a blob", () => {
    const root = path.resolve(__dirname, "..");
    const offenders = readdirSync(root, { recursive: true, encoding: "utf8" })
      .filter((file) => /\.tsx?$/.test(file) && !/\.test\.tsx?$/.test(file))
      .filter((file) => file !== path.join("lib", "saveBlob.ts"))
      .filter((file) => {
        const source = readFileSync(path.join(root, file), "utf8");
        return (
          /createObjectURL\(/.test(source) && /\.download\s*=/.test(source)
        );
      });
    expect(offenders).toEqual([]);
  });
});
