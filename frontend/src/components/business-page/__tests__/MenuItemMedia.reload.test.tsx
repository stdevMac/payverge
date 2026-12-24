/** @jest-environment jsdom */
import { render } from "@testing-library/react";
import MenuItemMedia from "../MenuItemMedia";

// The real next/image, on purpose: it re-assigns `img.src` (a new request for
// a broken picture) whenever its onError or its ref changes identity.
jest.unmock("next/image");

describe("MenuItemMedia with the real next/image", () => {
  let assignments: jest.SpyInstance;
  beforeEach(() => {
    assignments = jest.spyOn(HTMLImageElement.prototype, "src", "set");
  });
  afterEach(() => assignments.mockRestore());

  test("does not re-assign the picture when it re-renders", () => {
    const { rerender } = render(<MenuItemMedia images={["/a.jpg"]} alt="x" />);
    const afterMount = assignments.mock.calls.length;
    expect(afterMount).toBeGreaterThan(0);

    rerender(<MenuItemMedia images={["/a.jpg"]} alt="y" />);
    rerender(<MenuItemMedia images={["/a.jpg"]} alt="z" />);
    expect(assignments).toHaveBeenCalledTimes(afterMount);
  });
});
