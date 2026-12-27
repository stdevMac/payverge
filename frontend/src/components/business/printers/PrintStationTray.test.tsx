/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

import type { PrintJob } from "@/api/print";
import { printStationSlotRef } from "./PrintStationSlot";
import { PrintStationTray } from "./PrintStationTray";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  ...jest.requireActual("@/i18n/SimpleTranslationProvider"),
  useSimpleLocale: () => ({ locale: "es-AR", setLocale: jest.fn() }),
}));

it("names the current ticket in the language of the dashboard", () => {
  render(
    <PrintStationTray
      online
      isLeader
      pendingCount={1}
      currentJob={{ id: 7, kind: "receipt" } as PrintJob}
      lastError={null}
      statusLabel=""
      onDismissError={jest.fn()}
      onReconnect={jest.fn()}
      onStopStation={jest.fn()}
    />,
  );
  expect(screen.getByText("Trabajo #7 (Recibo)")).toBeInTheDocument();
});

describe("in the dashboard", () => {
  const tray = (lastError: string | null) => (
    <PrintStationTray
      online
      isLeader
      pendingCount={0}
      currentJob={null}
      lastError={lastError}
      statusLabel=""
      onDismissError={jest.fn()}
      onReconnect={jest.fn()}
      onStopStation={jest.fn()}
    />
  );
  // The shell appears after the station and can be replaced while it runs.
  const page = (lastError: string | null, shell = true) => (
    <>
      {tray(lastError)}
      {shell ? <div data-testid="slot" ref={printStationSlotRef} /> : null}
    </>
  );

  it("is one line below the page, that opens on tap", () => {
    const { rerender } = render(page(null, false));
    expect(screen.getByTestId("print-station-tray")).toHaveClass("fixed");
    rerender(page(null));
    const box = screen.getByTestId("print-station-tray");
    expect(screen.getByTestId("slot")).toContainElement(box);
    expect(box).not.toHaveClass("fixed");

    const line = screen.getByRole("button", { expanded: false });
    expect(screen.getAllByRole("button")).toEqual([line]);
    fireEvent.click(line);
    expect(
      screen.getByRole("button", { name: "Dejar de imprimir acá" }),
    ).toBeInTheDocument();
    fireEvent.click(line);
    expect(screen.getAllByRole("button")).toHaveLength(1);
  });

  it("opens by itself when a ticket failed", () => {
    render(page("Sin papel"));
    expect(screen.getByRole("alert")).toHaveTextContent("Sin papel");
  });
});
