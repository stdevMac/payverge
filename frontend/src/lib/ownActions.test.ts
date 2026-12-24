import { forgetOwnAction, isOwnAction, noteOwnAction } from "./ownActions";

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

it("remembers an action for a short while, per kind and id", () => {
  noteOwnAction("payment", 5);
  expect(isOwnAction("payment", 5)).toBe(true);
  expect(isOwnAction("payment", 6)).toBe(false);
  expect(isOwnAction("bill", 5)).toBe(false);
  expect(isOwnAction("payment", undefined)).toBe(false);
  jest.advanceTimersByTime(10_001);
  expect(isOwnAction("payment", 5)).toBe(false);
});

it("forgets an action that failed", () => {
  noteOwnAction("approval", 7);
  forgetOwnAction("approval", 7);
  expect(isOwnAction("approval", 7)).toBe(false);
});
