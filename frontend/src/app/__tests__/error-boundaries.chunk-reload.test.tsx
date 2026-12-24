/** @jest-environment jsdom */
import React from "react";
import fs from "fs";
import path from "path";
import { fireEvent, render, screen } from "@testing-library/react";
import { reloadPage } from "@/utils/reloadPage";

jest.mock("@/utils/reloadPage", () => ({ reloadPage: jest.fn() }));
jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));
jest.mock("@sentry/nextjs", () => ({
  withScope: jest.fn(),
  captureException: jest.fn(),
}));
jest.mock("next/navigation", () => ({ useParams: () => ({}) }));

const APP_DIR = path.resolve(__dirname, "..");

const boundaries = fs
  .readdirSync(APP_DIR, { recursive: true, encoding: "utf8" })
  .filter((file) => /(^|\/)(global-)?error\.tsx$/.test(file));

describe("route error boundaries after a lost page chunk", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    // global-error renders <html> inside the test container.
    jest.spyOn(console, "error").mockImplementation(() => {});
  });
  afterEach(() => jest.restoreAllMocks());

  it("finds the boundaries", () => {
    expect(boundaries.length).toBeGreaterThan(10);
  });

  it.each(boundaries)("%s reloads the page on retry", (file) => {
    // eslint-disable-next-line @typescript-eslint/no-require-imports
    const Boundary = require(path.join(APP_DIR, file)).default;
    const error = Object.assign(new Error("Loading chunk 12 failed"), {
      name: "ChunkLoadError",
    });
    const reset = jest.fn();
    render(<Boundary error={error} reset={reset} />);
    fireEvent.click(screen.getByRole("button", { name: /try again/i }));
    expect(reloadPage).toHaveBeenCalledTimes(1);
    expect(reset).not.toHaveBeenCalled();
  });
});
