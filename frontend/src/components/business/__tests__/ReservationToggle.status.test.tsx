/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useReservationStatus } from "../ReservationToggle";

let resolveSettings: (value: { enabled: boolean }) => void = () => {};
let mockFailuresLeft = 0;

jest.mock("@/api/reservations", () => ({
  reservationAPI: {
    getSettings: jest.fn(
      () =>
        new Promise<{ enabled: boolean }>((resolve, reject) => {
          if (mockFailuresLeft > 0) {
            mockFailuresLeft -= 1;
            reject(new Error("down"));
            return;
          }
          resolveSettings = resolve;
        }),
    ),
  },
}));

function Probe({ locked }: { locked: boolean }) {
  const { enabled, loading, failed, retry } = useReservationStatus(85, locked);
  return (
    <div>
      <span data-testid="enabled">{String(enabled)}</span>
      <span data-testid="loading">{String(loading)}</span>
      <span data-testid="failed">{String(failed)}</span>
      <button onClick={retry}>retry</button>
    </div>
  );
}

describe("useReservationStatus first-load gate", () => {
  it("keeps loading true after unlock until settings return enabled", async () => {
    const { rerender } = render(<Probe locked />);
    expect(screen.getByTestId("enabled")).toHaveTextContent("false");
    expect(screen.getByTestId("loading")).toHaveTextContent("false");

    rerender(<Probe locked={false} />);
    // Unknown on this paint — not "paused" — even before the fetch effect runs.
    expect(screen.getByTestId("loading")).toHaveTextContent("true");
    expect(screen.getByTestId("enabled")).toHaveTextContent("false");

    resolveSettings({ enabled: true });
    await waitFor(() => {
      expect(screen.getByTestId("loading")).toHaveTextContent("false");
    });
    expect(screen.getByTestId("enabled")).toHaveTextContent("true");
  });

  it("starts loading when first mounted unlocked, before settings resolve", () => {
    render(<Probe locked={false} />);
    expect(screen.getByTestId("loading")).toHaveTextContent("true");
    expect(screen.getByTestId("enabled")).toHaveTextContent("false");
  });

  it("reports a failed read as failed, and recovers on retry", async () => {
    mockFailuresLeft = 3;
    render(<Probe locked={false} />);
    await waitFor(
      () => expect(screen.getByTestId("failed")).toHaveTextContent("true"),
      { timeout: 4000 },
    );
    expect(screen.getByTestId("loading")).toHaveTextContent("false");

    fireEvent.click(screen.getByText("retry"));
    await waitFor(() =>
      expect(screen.getByTestId("loading")).toHaveTextContent("true"),
    );
    resolveSettings({ enabled: true });
    await waitFor(() =>
      expect(screen.getByTestId("enabled")).toHaveTextContent("true"),
    );
    expect(screen.getByTestId("failed")).toHaveTextContent("false");
  });
});
