/** @jest-environment jsdom */
import React from "react";
import { render, screen } from "@testing-library/react";

import type { PrintJob } from "@/api/print";
import { PrintStationTray } from "./PrintStationTray";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  ...jest.requireActual("@/i18n/SimpleTranslationProvider"),
  useSimpleLocale: () => ({ locale: "es-ar", setLocale: jest.fn() }),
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
