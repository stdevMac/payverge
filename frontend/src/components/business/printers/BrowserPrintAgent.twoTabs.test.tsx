/** @jest-environment jsdom */
import React from "react";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";

import BrowserPrintAgent from "./BrowserPrintAgent";
import { fakeLockManager, setVisibility } from "./printTestTabs";

const mockClaimPrintJob = jest.fn();
const mockRenewPrintLease = jest.fn();
const mockPrintFn = jest.fn();

jest.mock("@/api/print", () => ({
  claimPrintJob: (...args: unknown[]) => mockClaimPrintJob(...args),
  markPresented: () => Promise.resolve(),
  confirmPrinted: () => Promise.resolve(),
  renewPrintLease: (...args: unknown[]) => mockRenewPrintLease(...args),
  formatPrintJobStatus: (s: string) => s,
}));
jest.mock("@/hooks/useSSEEvents", () => ({ useSSEEvents: () => ({}) }));
jest.mock("./useIframePrint", () => ({
  useIframePrint: () => ({ print: mockPrintFn }),
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: [], isLoading: false }),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const ticket = (id: number) => ({
  job: {
    id,
    kind: "kitchen",
    status: "printing",
    payload_html: `ticket ${id}`,
  },
  pending_count: 0,
});
const agent = <BrowserPrintAgent businessId={1} printerId={7} isOwner />;

describe("print station with two tabs in one browser", () => {
  beforeEach(() => {
    window.localStorage.clear();
    mockClaimPrintJob
      .mockReset()
      .mockResolvedValue({ job: null, pending_count: 0 });
    mockRenewPrintLease.mockReset().mockResolvedValue(undefined);
    mockPrintFn.mockReset().mockResolvedValue(undefined);
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: fakeLockManager(),
    });
  });

  afterEach(() => {
    jest.useRealTimers();
    setVisibility("visible");
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: undefined,
    });
  });

  it("keeps printing in the tab staff moved to", async () => {
    render(agent);
    await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(1));

    act(() => setVisibility("hidden"));
    setVisibility("visible", { silent: true });
    mockClaimPrintJob.mockResolvedValueOnce(ticket(5));
    render(agent);

    await waitFor(() => expect(mockPrintFn).toHaveBeenCalledWith("ticket 5"));
  });

  it("is not held up by an unanswered ticket in the hidden tab, which keeps its lease", async () => {
    jest.useFakeTimers();
    const settle = (ms = 0) =>
      act(async () => {
        await jest.advanceTimersByTimeAsync(ms);
      });
    mockClaimPrintJob.mockResolvedValueOnce(ticket(5));
    const first = render(agent);
    await settle(10);
    expect(within(first.container).getByRole("dialog")).toBeInTheDocument();

    act(() => setVisibility("hidden"));
    setVisibility("visible", { silent: true });
    mockClaimPrintJob.mockResolvedValueOnce(ticket(6));
    const second = render(agent);
    await settle(10);
    expect(mockPrintFn).toHaveBeenLastCalledWith("ticket 6");
    expect(within(second.container).getByRole("dialog")).toBeInTheDocument();

    await settle(20_100);
    const renewed = mockRenewPrintLease.mock.calls.map((call) => call[1]);
    expect(renewed).toEqual(expect.arrayContaining([5, 6]));
    fireEvent.click(
      within(first.container).getByRole("button", {
        name: "printers.agent.printed",
      }),
    );
    await settle();
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
  });
});
