/** @jest-environment jsdom */
import { safeLocalStorage } from "./safeStorage";

const original = Object.getOwnPropertyDescriptor(window, "localStorage");
afterEach(() => {
  if (original) Object.defineProperty(window, "localStorage", original);
});

it("reads and writes when storage works", () => {
  safeLocalStorage.setItem("k", "v");
  expect(safeLocalStorage.getItem("k")).toBe("v");
  safeLocalStorage.removeItem("k");
  expect(safeLocalStorage.getItem("k")).toBeNull();
});

it.each([
  ["blocked", () => { throw new DOMException("insecure", "SecurityError"); }],
  ["null", () => null],
])("never throws when storage is %s", (_name, get) => {
  Object.defineProperty(window, "localStorage", { configurable: true, get });
  expect(safeLocalStorage.getItem("k")).toBeNull();
  expect(() => safeLocalStorage.setItem("k", "v")).not.toThrow();
  expect(() => safeLocalStorage.removeItem("k")).not.toThrow();
});
