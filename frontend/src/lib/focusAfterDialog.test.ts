/** @jest-environment jsdom */
import { focusAfterDialog } from "./focusAfterDialog";

beforeEach(() => {
  jest.useFakeTimers();
  document.body.innerHTML =
    '<div id="d" role="dialog" aria-modal="true"></div><p id="next" tabindex="-1"></p><input id="other" />';
});
afterEach(() => jest.useRealTimers());
const next = () => document.getElementById("next");

it("waits for the dialog to go before it moves the focus", () => {
  focusAfterDialog(next);
  jest.advanceTimersByTime(300);
  expect(document.activeElement).toBe(document.body);
  document.getElementById("d")?.remove();
  jest.advanceTimersByTime(100);
  expect(document.activeElement).toBe(next());
});

it("leaves the focus where the person already put it", () => {
  focusAfterDialog(next);
  document.getElementById("d")?.remove();
  document.getElementById("other")?.focus();
  jest.advanceTimersByTime(500);
  expect(document.activeElement?.id).toBe("other");
});
