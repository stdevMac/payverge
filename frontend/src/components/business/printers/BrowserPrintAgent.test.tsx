/** @jest-environment jsdom */
import React from "react";
import {
  act,
  render,
  screen,
  waitFor,
  fireEvent,
  within,
} from "@testing-library/react";

import BrowserPrintAgent from "./BrowserPrintAgent";
import { setVisibility } from "./printTestTabs";

const mockClaimPrintJob = jest.fn();
const mockMarkPresented = jest.fn();
const mockConfirmPrinted = jest.fn();
const mockRetryPrintJob = jest.fn();
const mockAgentCancelPrintJob = jest.fn();
const mockRenewPrintLease = jest.fn();
const mockPrintFn = jest.fn().mockResolvedValue(undefined);
const mockToast = jest.fn();
let mockPermissions = ["print:bill", "printers:read"];
let mockSSEOptions: {
  onEvent: (event: { type: string; data: Record<string, unknown> }) => void;
  onReconnect?: () => void;
} | null = null;

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: (...args: unknown[]) => mockToast(...args),
}));

jest.mock("@/api/print", () => ({
  claimPrintJob: (...args: unknown[]) => mockClaimPrintJob(...args),
  markPresented: (...args: unknown[]) => mockMarkPresented(...args),
  confirmPrinted: (...args: unknown[]) => mockConfirmPrinted(...args),
  retryPrintJob: (...args: unknown[]) => mockRetryPrintJob(...args),
  agentCancelPrintJob: (...args: unknown[]) => mockAgentCancelPrintJob(...args),
  renewPrintLease: (...args: unknown[]) => mockRenewPrintLease(...args),
  formatPrintJobStatus: (s: string) => s || "unknown",
}));

jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: (options: typeof mockSSEOptions) => {
    mockSSEOptions = options;
    return { degraded: false, blocked: false, reconnect: jest.fn() };
  },
}));

jest.mock("./useIframePrint", () => ({
  useIframePrint: () => ({ print: mockPrintFn }),
}));

const mockLeader = { current: true };
let mockOnAcquire: (() => void) | undefined;
jest.mock("./usePrintLeader", () => ({
  usePrintLeader: (_businessId: number, onAcquire?: () => void) => {
    mockOnAcquire = onAcquire;
    return { isLeader: mockLeader, yieldIfHidden: () => {} };
  },
  getOrCreatePrintClientId: () => "11111111-1111-4111-8111-111111111111",
}));

jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    permissions: mockPermissions,
    rolePermissions: [],
    customGrants: [],
    isLoading: false,
    isError: false,
    refetch: () => {},
  }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => {
    const map: Record<string, string> = {
      "printers.agent.confirmTitle": "Confirm print",
      "printers.agent.confirmBody": "Did it print?",
      "printers.agent.printed": "Printed",
      "printers.agent.retry": "Retry",
      "printers.agent.cancel": "Cancel",
      "printers.agent.stationOnline": "Print station online",
      "printers.agent.stationOffline": "Print station offline",
      "printers.agent.leader": "Leader",
      "printers.agent.follower": "Standby",
      "printers.agent.pendingCount": "0 pending",
      "printers.agent.setupHint": "Keep this tab open.",
      "printers.agent.idle": "Idle",
      "printers.agent.jobMeta": "Job meta",
      "printers.agent.currentJob": "Job",
      "printers.agent.lastError": "Error",
      "printers.agent.dismissError": "Dismiss error",
      "printers.agent.reconnect": "Reconnect now",
      "printers.stopStation": "Stop station",
      "printers.agent.chooseStationTitle": "Choose printer",
      "printers.agent.chooseStationBody": "Choose the physical printer.",
      "printers.agent.stationLoadError": "Could not load printers",
      "printers.agent.noBrowserStations": "No printers",
      "printers.loading": "Loading",
      "printers.agent.jobReleased": "Job released",
      "printers.agent.resumeStation": "Start station",
      "printers.agent.stopConfirmTitle": "Stop the print station?",
      "common.dismiss": "Dismiss",
    };
    return map[key] ?? key;
  },
}));

describe("BrowserPrintAgent", () => {
  beforeEach(() => {
    jest.resetAllMocks();
    window.localStorage.clear();
    mockPrintFn.mockResolvedValue(undefined);
    mockRetryPrintJob.mockResolvedValue(undefined);
    mockAgentCancelPrintJob.mockResolvedValue(undefined);
    mockRenewPrintLease.mockResolvedValue(undefined);
    mockSSEOptions = null;
    mockLeader.current = true;
    mockPermissions = ["print:bill", "printers:read"];
    mockClaimPrintJob.mockResolvedValue({
      job: {
        id: 9,
        business_id: 1,
        printer_id: 1,
        kind: "receipt",
        source_type: "bill",
        source_id: 1,
        status: "printing",
        payload_html: "<html>hi</html>",
        language: "en",
        created_at: new Date().toISOString(),
        printed_at: null,
      },
      pending_count: 0,
    });
    mockMarkPresented.mockResolvedValue(undefined);
    mockConfirmPrinted.mockResolvedValue(undefined);
  });

  it("claims, presents, and does not auto-confirm printed", async () => {
    render(<BrowserPrintAgent businessId={1} printerId={7} enabled isOwner />);

    await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalled());
    expect(mockClaimPrintJob).toHaveBeenCalledWith(
      1,
      "11111111-1111-4111-8111-111111111111",
      7,
      expect.any(Object),
    );
    await waitFor(() =>
      expect(mockPrintFn).toHaveBeenCalledWith("<html>hi</html>"),
    );
    await waitFor(() => expect(mockMarkPresented).toHaveBeenCalled());
    expect(mockConfirmPrinted).not.toHaveBeenCalled();

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /printed/i }),
    ).toBeInTheDocument();
  });

  it("keeps a healthy idle print station out of sight", async () => {
    mockClaimPrintJob.mockResolvedValue({ job: null, pending_count: 0 });

    render(<BrowserPrintAgent businessId={1} printerId={7} enabled isOwner />);

    await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalled());
    expect(screen.queryByTestId("print-station-tray")).not.toBeInTheDocument();
  });

  it("confirms only when operator clicks Printed", async () => {
    render(<BrowserPrintAgent businessId={1} printerId={7} enabled isOwner />);
    await waitFor(() => expect(mockMarkPresented).toHaveBeenCalled());
    fireEvent.click(await screen.findByRole("button", { name: /printed/i }));
    await waitFor(() =>
      expect(mockConfirmPrinted).toHaveBeenCalledWith(
        1,
        9,
        "11111111-1111-4111-8111-111111111111",
        expect.any(Object),
      ),
    );
  });

  it("does not mount poll UI when disabled", () => {
    render(
      <BrowserPrintAgent
        businessId={1}
        printerId={7}
        enabled={false}
        isOwner
      />,
    );
    expect(screen.queryByTestId("print-station-tray")).not.toBeInTheDocument();
    expect(mockClaimPrintJob).not.toHaveBeenCalled();
  });

  it("does not claim jobs with read-only printer access", () => {
    mockPermissions = ["printers:read"];

    render(<BrowserPrintAgent businessId={1} printerId={7} enabled />);

    expect(screen.queryByTestId("print-station-tray")).not.toBeInTheDocument();
    expect(mockClaimPrintJob).not.toHaveBeenCalled();
  });

  it("does not claim anything until this browser is assigned to a printer", () => {
    render(
      <BrowserPrintAgent businessId={1} printerId={null} enabled isOwner />,
    );

    expect(mockClaimPrintJob).not.toHaveBeenCalled();
    expect(mockPrintFn).not.toHaveBeenCalled();
  });

  it("does not show a global chooser before settings assign a station", () => {
    mockPermissions = ["print:receipt"];

    render(
      <BrowserPrintAgent
        businessId={1}
        printerId={null}
        enabled
        onStopStation={jest.fn()}
      />,
    );

    expect(screen.queryByTestId("print-station-setup")).not.toBeInTheDocument();
    expect(mockClaimPrintJob).not.toHaveBeenCalled();
  });

  it("clears a transient claim error after reconnect succeeds", async () => {
    mockClaimPrintJob
      .mockRejectedValueOnce(new Error("Failed to fetch"))
      .mockResolvedValueOnce({ job: null, pending_count: 0 });
    render(
      <BrowserPrintAgent
        businessId={1}
        printerId={7}
        enabled
        isOwner
        onStopStation={jest.fn()}
      />,
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(/error/i);
    fireEvent.click(screen.getByRole("button", { name: /reconnect/i }));
    await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(screen.queryByRole("alert")).not.toBeInTheDocument(),
    );
  });

  it("claims immediately only for a matching printer wake", async () => {
    mockClaimPrintJob.mockResolvedValue({ job: null, pending_count: 0 });
    render(
      <BrowserPrintAgent
        businessId={1}
        printerId={7}
        enabled
        isOwner
        onStopStation={jest.fn()}
      />,
    );
    await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(1));
    expect(mockSSEOptions).not.toBeNull();
    act(() =>
      mockSSEOptions!.onEvent({
        type: "print.bill_available",
        data: { printer_id: 8 },
      }),
    );
    expect(mockClaimPrintJob).toHaveBeenCalledTimes(1);
    act(() =>
      mockSSEOptions!.onEvent({
        type: "print.bill_available",
        data: { printer_id: 7 },
      }),
    );
    await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(2));
  });

  describe("recovery after a failed job", () => {
    const leaseLost = () =>
      Object.assign(new Error("print job lease not owned by this client"), {
        status: 409,
      });
    const job = (id: number) => ({
      job: {
        id,
        business_id: 1,
        printer_id: 7,
        kind: "receipt",
        source_type: "bill",
        source_id: id,
        status: "printing",
        payload_html: `<html>${id}</html>`,
        language: "en",
        created_at: new Date().toISOString(),
        printed_at: null,
      },
      pending_count: 0,
    });
    const renderStation = () =>
      render(
        <BrowserPrintAgent businessId={1} printerId={7} enabled isOwner />,
      );

    afterEach(() => jest.useRealTimers());

    it("prints again by itself when the print dialog failed to open", async () => {
      jest.useFakeTimers();
      mockPrintFn.mockRejectedValueOnce(new Error("no frame"));
      renderStation();
      await act(async () => {
        await jest.advanceTimersByTimeAsync(2_100);
      });

      expect(mockPrintFn).toHaveBeenCalledTimes(2);
      expect(mockMarkPresented).toHaveBeenCalledTimes(1);
      expect(screen.getByRole("dialog")).not.toHaveTextContent("Error");
    });

    it("asks the operator when printing keeps failing, then moves on", async () => {
      jest.useFakeTimers();
      mockPrintFn.mockRejectedValue(new Error("no frame"));
      mockClaimPrintJob
        .mockResolvedValueOnce(job(9))
        .mockResolvedValue({ job: null, pending_count: 0 });
      renderStation();
      await act(async () => {
        await jest.advanceTimersByTimeAsync(10_000);
      });

      expect(mockPrintFn).toHaveBeenCalledTimes(3);
      expect(screen.getByRole("dialog")).toContainElement(
        screen.getByRole("alert"),
      );
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
        await jest.advanceTimersByTimeAsync(0);
      });
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      await act(async () => {
        await jest.advanceTimersByTimeAsync(0);
      });
      expect(mockClaimPrintJob).toHaveBeenCalledTimes(2);
    });

    it("asks instead of printing again when reporting the print failed", async () => {
      mockMarkPresented.mockRejectedValueOnce(new Error("Failed to fetch"));
      renderStation();

      expect(await screen.findByRole("dialog")).toContainElement(
        screen.getByRole("alert"),
      );
      fireEvent.click(screen.getByRole("button", { name: "Printed" }));
      await waitFor(() => expect(mockConfirmPrinted).toHaveBeenCalled());
      expect(mockPrintFn).toHaveBeenCalledTimes(1);
    });

    it.each([
      ["Printed", mockConfirmPrinted],
      ["Retry", mockRetryPrintJob],
      ["Cancel", mockAgentCancelPrintJob],
    ])(
      "drops a job the station lost when %s is refused, and claims the next",
      async (button, mutation) => {
        mutation.mockRejectedValue(leaseLost());
        mockClaimPrintJob
          .mockResolvedValueOnce(job(9))
          .mockResolvedValueOnce(job(10))
          .mockResolvedValue({ job: null, pending_count: 0 });
        renderStation();
        fireEvent.click(await screen.findByRole("button", { name: button }));

        await waitFor(() =>
          expect(mockPrintFn).toHaveBeenLastCalledWith("<html>10</html>"),
        );
        expect(mockToast).toHaveBeenCalledWith("Job released");
      },
    );

    it("does not print a second copy when the same job is handed back", async () => {
      mockMarkPresented.mockRejectedValueOnce(leaseLost());
      mockClaimPrintJob.mockResolvedValue(job(9));
      renderStation();

      expect(await screen.findByRole("dialog")).toBeInTheDocument();
      expect(mockClaimPrintJob).toHaveBeenCalledTimes(2);
      expect(mockPrintFn).toHaveBeenCalledTimes(1);

      // An explicit Retry is the operator saying that no copy came out.
      fireEvent.click(screen.getByRole("button", { name: "Retry" }));
      await waitFor(() => expect(mockPrintFn).toHaveBeenCalledTimes(2));
    });

    it("prints again when the answer to Retry got lost", async () => {
      mockRetryPrintJob
        .mockRejectedValueOnce(new Error("Failed to fetch"))
        .mockRejectedValueOnce(leaseLost());
      mockClaimPrintJob.mockResolvedValue(job(9));
      renderStation();
      fireEvent.click(await screen.findByRole("button", { name: "Retry" }));
      await screen.findByRole("alert");
      expect(mockPrintFn).toHaveBeenCalledTimes(1);

      fireEvent.click(screen.getByRole("button", { name: "Retry" }));
      await waitFor(() => expect(mockPrintFn).toHaveBeenCalledTimes(2));
    });

    it("does not print a second copy after a reload", async () => {
      const first = renderStation();
      expect(await screen.findByRole("dialog")).toBeInTheDocument();
      first.unmount();

      renderStation();
      expect(await screen.findByRole("dialog")).toBeInTheDocument();
      expect(mockPrintFn).toHaveBeenCalledTimes(1);
    });

    it("releases the job when renewing finds the lease gone", async () => {
      jest.useFakeTimers();
      mockRenewPrintLease.mockRejectedValue(leaseLost());
      mockClaimPrintJob
        .mockResolvedValueOnce(job(9))
        .mockResolvedValue({ job: null, pending_count: 0 });
      renderStation();
      await act(async () => {
        await jest.advanceTimersByTimeAsync(0);
      });
      expect(screen.getByRole("dialog")).toBeInTheDocument();
      await act(async () => {
        await jest.advanceTimersByTimeAsync(20_100);
      });
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      await act(async () => {
        await jest.advanceTimersByTimeAsync(0);
      });
      expect(mockClaimPrintJob).toHaveBeenCalledTimes(2);
    });

    it("keeps the dialog and shows the reason for a transient failure", async () => {
      mockConfirmPrinted.mockRejectedValueOnce(new Error("Failed to fetch"));
      renderStation();
      fireEvent.click(await screen.findByRole("button", { name: "Printed" }));

      const alert = await screen.findByRole("alert");
      expect(screen.getByRole("dialog")).toContainElement(alert);
      expect(
        screen.queryByTestId("print-station-tray"),
      ).not.toBeInTheDocument();
    });
  });

  describe("wakes and visibility around a claim", () => {
    const ticket = (id: number) => ({
      job: {
        id,
        kind: "kitchen",
        status: "printing",
        payload_html: `<html>${id}</html>`,
      },
      pending_count: 0,
    });
    const empty = { job: null, pending_count: 0 };
    const wakeStation = (printerId = 7) =>
      act(() =>
        mockSSEOptions!.onEvent({
          type: "print.kitchen_available",
          data: { printer_id: printerId },
        }),
      );
    const pendingClaim = () => {
      let answer: (value: unknown) => void = () => {};
      mockClaimPrintJob.mockReturnValueOnce(
        new Promise((resolve) => {
          answer = resolve;
        }),
      );
      return (value: unknown) => act(async () => answer(value));
    };

    afterEach(() => setVisibility("visible"));

    it("prints the ticket it claimed when another wake arrives meanwhile", async () => {
      const answer = pendingClaim();
      mockClaimPrintJob.mockResolvedValue(empty);
      render(<BrowserPrintAgent businessId={1} printerId={7} isOwner />);
      await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(1));

      wakeStation();
      await act(async () => {});
      expect(mockClaimPrintJob).toHaveBeenCalledTimes(1);

      await answer(ticket(21));
      await waitFor(() =>
        expect(mockPrintFn).toHaveBeenCalledWith("<html>21</html>"),
      );
      fireEvent.click(await screen.findByRole("button", { name: "Printed" }));
      await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(2));
    });

    it("looks again when the wake came after an empty answer was sent", async () => {
      const answer = pendingClaim();
      mockClaimPrintJob.mockResolvedValue(empty);
      render(<BrowserPrintAgent businessId={1} printerId={7} isOwner />);
      await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(1));
      wakeStation();
      await answer(empty);
      await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(2));
    });

    it("prints a ticket whose answer arrives after the poll loop restarted", async () => {
      const answer = pendingClaim();
      mockClaimPrintJob.mockResolvedValue(empty);
      render(<BrowserPrintAgent businessId={1} printerId={7} isOwner />);
      await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(1));
      act(() => void window.dispatchEvent(new Event("offline")));
      await answer(ticket(22));
      await waitFor(() =>
        expect(mockPrintFn).toHaveBeenCalledWith("<html>22</html>"),
      );
      act(() => void window.dispatchEvent(new Event("online")));
    });

    it("gives a ticket back when the station changed before the answer", async () => {
      const answer = pendingClaim();
      mockClaimPrintJob.mockResolvedValue(empty);
      const view = render(
        <BrowserPrintAgent businessId={1} printerId={7} isOwner />,
      );
      await waitFor(() => expect(mockClaimPrintJob).toHaveBeenCalledTimes(1));
      view.rerender(<BrowserPrintAgent businessId={1} printerId={8} isOwner />);
      await answer(ticket(23));
      expect(mockRetryPrintJob).toHaveBeenCalledWith(1, 23, expect.any(String));
      expect(mockPrintFn).not.toHaveBeenCalled();
      await waitFor(() =>
        expect(mockClaimPrintJob).toHaveBeenLastCalledWith(
          1,
          expect.any(String),
          8,
          expect.any(Object),
        ),
      );
    });

    it("checks the queue as soon as the tab is shown", async () => {
      setVisibility("hidden");
      mockClaimPrintJob.mockResolvedValue(empty);
      render(<BrowserPrintAgent businessId={1} printerId={7} isOwner />);
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 20));
      });
      expect(mockClaimPrintJob).not.toHaveBeenCalled();
      await act(async () => setVisibility("visible"));
      expect(mockClaimPrintJob).toHaveBeenCalledTimes(1);
    });
  });

  // Below lg the dashboard has a navigation bar at the bottom.
  it("stays clear of the phone navigation bar and inside the screen", async () => {
    mockClaimPrintJob
      .mockRejectedValueOnce(new Error("Failed to fetch"))
      .mockResolvedValueOnce({
        job: { id: 31, kind: "kitchen", status: "printing", payload_html: "x" },
        pending_count: 0,
      });
    render(<BrowserPrintAgent businessId={1} printerId={7} isOwner />);
    const aboveBar =
      "bottom-[calc(5rem+env(safe-area-inset-bottom))] lg:bottom-4";
    expect(await screen.findByTestId("print-station-tray")).toHaveClass(
      aboveBar,
    );
    fireEvent.click(screen.getByRole("button", { name: /reconnect/i }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveClass(aboveBar, "w-[calc(100vw-2rem)]", "max-w-sm");
  });

  it("asks before stopping the station", async () => {
    const onStopStation = jest.fn();
    mockClaimPrintJob.mockRejectedValue(new Error("Failed to fetch"));
    render(
      <BrowserPrintAgent
        businessId={1}
        printerId={7}
        enabled
        isOwner
        onStopStation={onStopStation}
      />,
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Stop station" }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Stop the print station?");
    expect(onStopStation).not.toHaveBeenCalled();

    fireEvent.click(
      within(dialog).getByRole("button", { name: "Stop station" }),
    );
    await waitFor(() => expect(onStopStation).toHaveBeenCalledTimes(1));
  });

  it("keeps the stop question open when the tray gives way to a job", async () => {
    const onStopStation = jest.fn();
    let openPrintDialog: () => void = () => {};
    mockPrintFn.mockReturnValue(
      new Promise<void>((resolve) => {
        openPrintDialog = resolve;
      }),
    );
    render(
      <BrowserPrintAgent
        businessId={1}
        printerId={7}
        enabled
        isOwner
        onStopStation={onStopStation}
      />,
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Stop station" }),
    );
    await screen.findByText("Stop the print station?");
    await act(async () => openPrintDialog());
    expect(await screen.findByText("Confirm print")).toBeInTheDocument();
    expect(screen.queryByTestId("print-station-tray")).not.toBeInTheDocument();

    expect(screen.getByText("Stop the print station?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Stop station" }));
    await waitFor(() => expect(onStopStation).toHaveBeenCalledTimes(1));
  });

  it.each([
    ["remembers the station for", ["print:bill"], "pause"],
    ["forgets the station for", ["print:bill", "printers:read"], "stop"],
  ])("%s staff with %j", async (_name, permissions, expected) => {
    mockPermissions = permissions;
    mockClaimPrintJob.mockRejectedValue(new Error("Failed to fetch"));
    const calls: string[] = [];
    render(
      <BrowserPrintAgent
        businessId={1}
        printerId={7}
        enabled
        onStopStation={() => calls.push("stop")}
        onPauseStation={() => calls.push("pause")}
      />,
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Stop station" }),
    );
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Stop station" }),
    );
    await waitFor(() => expect(calls).toEqual([expected]));
  });

  it("lets staff without printer settings start a stopped station again", () => {
    const onResumeStation = jest.fn();
    const onStopStation = jest.fn();
    const stopped = (
      <BrowserPrintAgent
        businessId={1}
        printerId={null}
        stoppedPrinterId={7}
        enabled
        onStopStation={onStopStation}
        onResumeStation={onResumeStation}
      />
    );
    mockPermissions = ["orders:kitchen"];
    const { unmount } = render(stopped);
    fireEvent.click(screen.getByRole("button", { name: "Start station" }));
    expect(onResumeStation).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onStopStation).toHaveBeenCalledTimes(1);
    unmount();

    // Managers use printer settings; roles that cannot print see nothing.
    mockPermissions = ["orders:kitchen", "printers:read"];
    const manager = render(stopped);
    expect(
      screen.queryByTestId("print-station-stopped"),
    ).not.toBeInTheDocument();
    manager.unmount();
    mockPermissions = ["bills:read"];
    render(stopped);
    expect(
      screen.queryByTestId("print-station-stopped"),
    ).not.toBeInTheDocument();
  });

  it("claims at once when leadership arrives after the first poll", async () => {
    mockLeader.current = false;
    render(<BrowserPrintAgent businessId={1} printerId={1} isOwner />);
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    expect(mockClaimPrintJob).not.toHaveBeenCalled();

    await act(async () => {
      mockLeader.current = true;
      mockOnAcquire?.();
    });
    expect(mockClaimPrintJob).toHaveBeenCalledTimes(1);
  });
});
