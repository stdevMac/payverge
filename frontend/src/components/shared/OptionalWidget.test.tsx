/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import OptionalWidget from "./OptionalWidget";

jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));

const LostChunk = React.lazy(() =>
  Promise.reject(
    Object.assign(new Error("Loading chunk 7 failed"), {
      name: "ChunkLoadError",
    }),
  ),
);

it("hides a widget whose chunk is lost and keeps the page", async () => {
  jest.spyOn(console, "error").mockImplementation(() => {});
  render(
    <div>
      <p>menu</p>
      <OptionalWidget name="AiWaiter">
        <React.Suspense fallback={<span>loading</span>}>
          <LostChunk />
        </React.Suspense>
      </OptionalWidget>
    </div>,
  );
  await waitFor(() =>
    expect(screen.queryByText("loading")).not.toBeInTheDocument(),
  );
  expect(screen.getByText("menu")).toBeInTheDocument();
});
