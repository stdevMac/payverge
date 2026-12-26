/** @jest-environment jsdom */
import {
  act,
  render,
  screen,
  fireEvent,
  waitFor,
  within,
} from "@testing-library/react";
import TableDetailModal from "../TableDetailModal";

const mockMarkQRPreviewed = jest.fn().mockResolvedValue({
  qr_previewed: true,
  qr_previewed_at: "2026-07-31T00:00:00Z",
});
jest.mock("@/api/onboarding", () => ({
  markQRPreviewed: (...args: unknown[]) => mockMarkQRPreviewed(...args),
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

const mockDownload = jest.fn().mockResolvedValue(undefined);
jest.mock("../qrDownload", () => ({
  downloadTableQR: (...args: unknown[]) => mockDownload(...args),
}));

const mockQRCodeWithText = jest.fn((_props: { onRendered?: () => void }) => (
  <canvas aria-label="table qr" />
));
jest.mock("../../QRCodeWithText", () => ({
  __esModule: true,
  default: (props: { onRendered?: () => void }) => mockQRCodeWithText(props),
}));

const table = {
  id: 37,
  name: "Main Room 1",
  table_code: "AI-T01",
  is_active: true,
  status: "available" as const,
  capacity: 4,
  server_name: null,
  next_reservation: null,
  active_bill: null,
  last_seen: null,
};

describe("TableDetailModal", () => {
  beforeEach(() => {
    mockMarkQRPreviewed.mockClear();
    mockQRCodeWithText.mockClear();
  });

  it("records the authoritative milestone when a valid table QR is rendered", async () => {
    render(
      <TableDetailModal
        table={table}
        open
        onClose={jest.fn()}
        businessId={9}
      />,
    );

    expect(mockMarkQRPreviewed).not.toHaveBeenCalled();
    const qrProps = mockQRCodeWithText.mock.lastCall?.[0];
    expect(qrProps?.onRendered).toEqual(expect.any(Function));
    act(() => qrProps?.onRendered?.());

    await waitFor(() =>
      expect(mockMarkQRPreviewed).toHaveBeenCalledWith(9, table.id),
    );
  });

  it("does not record first value when QR generation has not succeeded", () => {
    render(
      <TableDetailModal
        table={table}
        open
        onClose={jest.fn()}
        businessId={9}
      />,
    );

    expect(mockQRCodeWithText).toHaveBeenCalled();
    expect(mockMarkQRPreviewed).not.toHaveBeenCalled();
  });

  it("shows an inactive table as inactive and offers no guest page", () => {
    render(
      <TableDetailModal
        table={{ ...table, is_active: false }}
        open
        onClose={jest.fn()}
        businessId={1}
      />,
    );
    expect(screen.getAllByText("Inactive").length).toBeGreaterThan(0);
    expect(document.querySelector('a[href="/t/AI-T01"]')).toBeNull();
  });

  it("renders QR actions and admin actions inside one modal", async () => {
    const onToggleActive = jest.fn();

    render(
      <TableDetailModal
        table={table}
        open
        onClose={jest.fn()}
        businessId={1}
        onToggleActive={onToggleActive}
      />,
    );

    // table_code appears in the header chip and in the URL line, so use
    // getAllByText to confirm it's rendered at least once.
    expect(screen.getAllByText(/AI-T01/i).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Main Room 1/i).length).toBeGreaterThan(0);
    expect(
      screen.getByRole("button", { name: /Download PNG/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Copy table URL/i }),
    ).toBeInTheDocument();

    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: /Deactivate table/i }),
      );
    });
    // L3-28: deactivate is gated by ConfirmationModal — parent onToggleActive
    // must not fire until the operator confirms.
    expect(onToggleActive).not.toHaveBeenCalled();
    expect(
      await screen.findByText(/Hidden from guests. You can bring it back/i),
    ).toBeInTheDocument();
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: /Confirm deactivate/i }),
      );
    });
    await waitFor(() => expect(onToggleActive).toHaveBeenCalledTimes(1));
    // Deactivating is the one way out: old bills keep their table.
    expect(screen.queryByRole("button", { name: /Delete table/i })).toBeNull();
  });

  it("offers Share for the table link only where the browser can share", async () => {
    const view = render(
      <TableDetailModal table={table} open onClose={jest.fn()} businessId={1} />,
    );
    expect(screen.queryByRole("button", { name: "Share" })).toBeNull();
    view.unmount();

    const share = jest.fn().mockRejectedValue(new Error("closed"));
    Object.defineProperty(navigator, "share", {
      configurable: true,
      value: share,
    });
    try {
      render(
        <TableDetailModal table={table} open onClose={jest.fn()} businessId={1} />,
      );
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "Share" }));
      });
      expect(share).toHaveBeenCalledWith({
        url: expect.stringMatching(/\/t\/AI-T01$/),
      });
    } finally {
      delete (navigator as { share?: unknown }).share;
    }
  });

  it("exposes a preview-as-guest link that opens /t/{tableCode} in a new tab", () => {
    render(
      <TableDetailModal
        table={table}
        open
        onClose={jest.fn()}
        businessId={1}
      />,
    );
    const link = screen.getByRole("button", { name: /see as guest/i });
    expect(link).toHaveAttribute("href", "/t/AI-T01");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", expect.stringContaining("noopener"));
  });

  it("keeps Close and the download in view, and the risky actions in the page", () => {
    render(
      <TableDetailModal
        table={table}
        open
        onClose={jest.fn()}
        businessId={1}
        onToggleActive={jest.fn()}
      />,
    );
    const footer = within(document.querySelector("footer") as HTMLElement);
    expect(footer.getByRole("button", { name: "Download PNG" })).toBeInTheDocument();
    expect(footer.getAllByRole("button")).toHaveLength(2);
    expect(screen.getAllByRole("button", { name: "Download PNG" })).toHaveLength(1);
    expect(footer.queryByRole("button", { name: /Deactivate/i })).toBeNull();
  });

  it("downloads a code that names its table, and says when it could not", async () => {
    render(
      <TableDetailModal
        table={{ ...table, qr_show_table_name: false }}
        open
        onClose={jest.fn()}
        businessId={1}
      />,
    );
    const press = () =>
      act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "Download PNG" }));
      });
    await press();
    expect(mockDownload).toHaveBeenCalledTimes(1);
    expect(JSON.stringify(mockDownload.mock.calls[0])).toContain('"showTableName":true');
    const { default: toast } = jest.requireMock("react-hot-toast");
    expect(toast.error).not.toHaveBeenCalled();
    mockDownload.mockRejectedValueOnce(new Error("no canvas"));
    await press();
    expect(toast.error).toHaveBeenCalledTimes(1);
  });

  it("prints one code, but not the code of a hidden table", () => {
    const onPrintQR = jest.fn();
    const modal = (is_active: boolean) => (
      <TableDetailModal
        table={{ ...table, is_active }}
        open
        onClose={jest.fn()}
        businessId={1}
        onPrintQR={onPrintQR}
      />
    );
    const view = render(modal(true));
    fireEvent.click(screen.getByRole("button", { name: "Print this code" }));
    expect(onPrintQR).toHaveBeenCalledTimes(1);
    view.rerender(modal(false));
    expect(screen.queryByRole("button", { name: "Print this code" })).toBeNull();
  });

  it("warns above the code when phones cannot open the address", () => {
    const env = window as { __PAYVERGE_ENV__?: unknown };
    env.__PAYVERGE_ENV__ = { PUBLIC_URL: "http://192.168.1.20:8080" };
    try {
      render(
        <TableDetailModal table={table} open onClose={jest.fn()} businessId={1} />,
      );
      const warning = screen.getByText(/Phones can't open this address/);
      expect(
        warning.compareDocumentPosition(screen.getByLabelText("table qr")) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
    } finally {
      delete env.__PAYVERGE_ENV__;
    }
  });

  it("lets Back close the deactivate question first, then the table", async () => {
    const onClose = jest.fn();
    render(
      <TableDetailModal
        table={table}
        open
        onClose={onClose}
        businessId={1}
        onToggleActive={jest.fn()}
      />,
    );
    const back = () =>
      act(async () => {
        window.dispatchEvent(new PopStateEvent("popstate"));
      });
    fireEvent.click(screen.getByRole("button", { name: /Deactivate table/i }));
    expect(await screen.findByText(/Hidden from guests. You can bring it back/i)).toBeInTheDocument();
    await back();
    await waitFor(() =>
      expect(screen.queryByText(/Hidden from guests. You can bring it back/i)).toBeNull(),
    );
    expect(onClose).not.toHaveBeenCalled();
    await back();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("stays out of the DOM when open is false", () => {
    render(
      <TableDetailModal
        table={table}
        open={false}
        onClose={jest.fn()}
        businessId={1}
      />,
    );
    expect(screen.queryByText(/Main Room 1/i)).not.toBeInTheDocument();
    expect(mockMarkQRPreviewed).not.toHaveBeenCalled();
  });

  it("shows the active bill physical quantity as bill items", () => {
    render(
      <TableDetailModal
        table={{
          ...table,
          active_bill: {
            id: 42,
            total: 42,
            physical_item_quantity: 3,
            created_at: "2026-08-11T18:00:00.000Z",
          },
        }}
        open
        onClose={jest.fn()}
        businessId={1}
      />,
    );

    expect(screen.getByText(/3 items/i)).toBeInTheDocument();
  });
});

describe("TableDetailModal seats", () => {
  const setup = (onCapacityChange: jest.Mock) => {
    render(
      <TableDetailModal
        table={table}
        open
        onClose={jest.fn()}
        businessId={1}
        onCapacityChange={onCapacityChange}
      />,
    );
    return {
      seats: screen.getByRole("spinbutton"),
      plus: screen.getByRole("button", { name: /increase|more|add/i }),
      minus: screen.getByRole("button", { name: /decrease|fewer|less|remove/i }),
    };
  };
  const deferred = () => {
    const calls: Array<{ value: number; ok: () => void; fail: () => void }> = [];
    const save = jest.fn(
      (value: number) =>
        new Promise<void>((resolve, reject) => {
          calls.push({ value, ok: () => resolve(), fail: () => reject(new Error("no")) });
        }),
    );
    return { calls, save };
  };

  it("sends one save at a time and ends on the last value", async () => {
    const { calls, save } = deferred();
    const { seats, plus } = setup(save);
    fireEvent.change(seats, { target: { value: "6" } });
    fireEvent.blur(seats);
    fireEvent.click(plus);
    fireEvent.click(plus);
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => calls[0].ok());
    expect(calls.map((call) => call.value)).toEqual([6, 8]);
    await act(async () => calls[1].ok());
    expect(save).toHaveBeenCalledTimes(2);
    expect(seats).toHaveValue("8");
  });

  it("saves a return to the first value made while another save runs", async () => {
    const { calls, save } = deferred();
    const { plus, minus } = setup(save);
    fireEvent.click(plus);
    fireEvent.click(minus);
    await act(async () => calls[0].ok());
    expect(calls.map((call) => call.value)).toEqual([5, 4]);
  });

  it("shows the stored number again when the last save fails", async () => {
    const { calls, save } = deferred();
    const { seats, plus } = setup(save);
    fireEvent.click(plus);
    fireEvent.click(plus);
    await act(async () => calls[0].ok());
    await act(async () => calls[1].fail());
    expect(seats).toHaveValue("5");
  });
});
