/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import { ErrorBoundary } from "react-error-boundary";
import TabErrorFallback from "../TabErrorFallback";
import { reloadPage } from "@/utils/reloadPage";

jest.mock("@/utils/reloadPage", () => ({ reloadPage: jest.fn() }));

// English passthrough — fallback receives a `tString` prop so it stays
// localized via the surviving dashboard provider in production.
const tString = (key: string) => key;

function Boom(): React.JSX.Element {
  throw new Error("tab exploded");
}

describe("TabErrorFallback", () => {
  it("contains a child throw inside the boundary and renders the localized retry", () => {
    const spy = jest.spyOn(console, "error").mockImplementation(() => {});
    render(
      <div>
        <nav data-testid="sidebar">sidebar stays</nav>
        <ErrorBoundary
          FallbackComponent={(props) => (
            <TabErrorFallback {...props} tString={tString} />
          )}
        >
          <Boom />
        </ErrorBoundary>
      </div>,
    );
    // Sibling chrome survives — the throw did not unwind past the boundary.
    expect(screen.getByTestId("sidebar")).toBeInTheDocument();
    // Localized title + body keys are rendered by the fallback.
    expect(screen.getByText("error.title")).toBeInTheDocument();
    expect(screen.getByText("error.tabCrashed")).toBeInTheDocument();
    spy.mockRestore();
  });

  it("calls resetErrorBoundary when the retry button is pressed for normal errors", () => {
    const reset = jest.fn();
    render(
      <TabErrorFallback
        error={new Error("boom")}
        resetErrorBoundary={reset}
        tString={tString}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "error.retry" }));
    expect(reset).toHaveBeenCalledTimes(1);
  });

  it("reloads the page on every tap for a ChunkLoadError", () => {
    const err = new Error("Loading chunk 8436 failed");
    err.name = "ChunkLoadError";
    const reset = jest.fn();
    render(
      <TabErrorFallback
        error={err}
        resetErrorBoundary={reset}
        tString={tString}
      />,
    );
    const retry = screen.getByRole("button", { name: "error.retry" });
    fireEvent.click(retry);
    // A second upgrade in the same browser tab must recover too.
    fireEvent.click(retry);
    expect(reloadPage).toHaveBeenCalledTimes(2);
    expect(reset).not.toHaveBeenCalled();
  });
});
