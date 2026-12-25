/** @jest-environment jsdom */
import { copyWhenReady } from "./copyWhenReady";

const write = jest.fn();
const writeText = jest.fn();

beforeEach(() => {
  write.mockReset().mockResolvedValue(undefined);
  writeText.mockReset().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { write, writeText },
  });
  Object.assign(globalThis, {
    ClipboardItem: class {
      constructor(readonly parts: Record<string, Promise<Blob>>) {}
    },
  });
});
afterEach(() => {
  Reflect.deleteProperty(globalThis, "ClipboardItem");
});

it("starts the write during the press, before the text has arrived", async () => {
  let arrive = (_: string) => {};
  const copied = copyWhenReady(new Promise((resolve) => (arrive = resolve)));
  expect(write).toHaveBeenCalledTimes(1);
  arrive("https://example.test/invite");
  await copied;
  const blob = await write.mock.calls[0][0][0].parts["text/plain"];
  expect(blob.size).toBe("https://example.test/invite".length);
  expect(writeText).not.toHaveBeenCalled();
});

it("writes plain text where a promised item is refused or unknown", async () => {
  write.mockRejectedValue(new TypeError("no promises"));
  await copyWhenReady(Promise.resolve("link"));
  expect(writeText).toHaveBeenLastCalledWith("link");
  Reflect.deleteProperty(globalThis, "ClipboardItem");
  await copyWhenReady(Promise.resolve("other"));
  expect(writeText).toHaveBeenLastCalledWith("other");
});

it("passes on a failed fetch", async () => {
  write.mockImplementation(([item]) => item.parts["text/plain"]);
  await expect(copyWhenReady(Promise.reject(new Error("403")))).rejects.toThrow(
    "403",
  );
  expect(writeText).not.toHaveBeenCalled();
});

it("waits for the text before it fails for want of a clipboard", async () => {
  Reflect.deleteProperty(navigator, "clipboard");
  let arrived = false;
  const text = new Promise<string>((resolve) =>
    setTimeout(() => {
      arrived = true;
      resolve("link");
    }, 5),
  );
  await expect(copyWhenReady(text)).rejects.toThrow(TypeError);
  expect(arrived).toBe(true);
});
