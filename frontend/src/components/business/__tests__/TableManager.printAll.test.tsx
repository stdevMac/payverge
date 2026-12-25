/** @jest-environment jsdom */
// P2-16 + P3: the Tables tab owns the "Print all QR codes" button, the
// celebration hand-off flag, and the "no orders yet" activation banner.

import React from "react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

const mockPrintAll = jest.fn();
const mockSheetArgs = jest.fn();
jest.mock("../tables/useQrSheetPrint", () => ({
  useQrSheetPrint: (args: unknown) => {
    mockSheetArgs(args);
    return { printAll: mockPrintAll, printing: false, activeTableCount: 1 };
  },
}));

jest.mock("@/api/onboarding", () => ({
  getSetupStatus: jest.fn(() =>
    Promise.resolve({
      steps: {
        business_profile: { done: true, has_name: true, has_address: true, has_currency: true },
        tables: { done: true, count: 1 },
        menu: { done: true, categories: 1, items: 3 },
        staff: { done: false, count: 0 },
        payment: { done: false, count: 0, has_settlement_address: false },
      },
      completed_count: 3,
      total_count: 5,
      required_done: true,
      all_done: false,
      has_first_paid_bill: false,
      has_first_order: false,
    }),
  ),
  markQRPreviewed: jest.fn(() => Promise.resolve()),
}));

jest.mock("@/api/business", () => {
  const table = {
    id: 37,
    business_id: 1,
    name: "Main Room 1",
    table_code: "AI-T01",
    capacity: 4,
    qr_code: "",
    qr_url: "/t/AI-T01",
    is_active: true,
    created_at: "2026-04-15T10:00:00.000Z",
    updated_at: "2026-04-15T10:00:00.000Z",
    // As the database fills them in for a table that was never styled.
    qr_logo_url: "",
    qr_logo_size: 20,
    qr_show_business_name: false,
    qr_show_table_name: false,
    qr_text_font: "Verdana",
  };
  const tableWithStatus = {
    table,
    status: "available",
    active_bills: [],
    active_bills_count: 0,
    reservations: [],
    reservations_count: 0,
  };
  return {
    businessApi: {
      getBusinessTables: jest.fn(() => Promise.resolve({ tables: [table] })),
      getTablesWithStatus: jest.fn(() =>
        Promise.resolve({ tables: [tableWithStatus] }),
      ),
      createTableWithQR: jest.fn(),
      updateTableDetails: jest.fn(),
      updateBusinessTable: jest.fn(),
      updateBusiness: jest.fn(),
    },
    getBusiness: jest.fn(() =>
      Promise.resolve({ id: 1, default_currency: "USD", name: "Biz" }),
    ),
  };
});

jest.mock("../tables/TableDetailModal", () => ({
  __esModule: true,
  default: () => null,
}));

import { getSetupStatus, markQRPreviewed } from "@/api/onboarding";
import { businessApi, getBusiness } from "@/api/business";
import TableManager from "../TableManager";

describe("TableManager — print-all + no-orders banner", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    window.sessionStorage.clear();
  });

  it("renders the Print-all button and triggers the sheet", async () => {
    render(<TableManager businessId={1} />);
    const btn = await screen.findByRole("button", {
      name: /noOrdersBanner\.printCta/,
    });
    // One print button at a time: the header one waits for the first order.
    expect(screen.queryByRole("button", { name: /printAll\.button/ })).toBeNull();
    fireEvent.click(btn);
    await waitFor(() => expect(mockPrintAll).toHaveBeenCalledTimes(1));
  });

  it("prints a table that was never styled in the venue's style", async () => {
    render(<TableManager businessId={1} />);
    await screen.findByText("Main Room 1");
    const { tables } = mockSheetArgs.mock.calls.at(-1)[0];
    expect(tables).toHaveLength(1);
    expect(tables[0].table_code).toBe("AI-T01");
    expect(tables[0].qr_logo_url).toBeUndefined();
    expect(tables[0].qr_logo_size).toBeUndefined();
  });

  it("shows the no-orders banner (with print + preview CTAs) until the first paid bill", async () => {
    render(<TableManager businessId={1} />);
    expect(
      await screen.findByText(/tableManager\.noOrdersBanner\.title/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/tableManager\.noOrdersBanner\.body/),
    ).toBeInTheDocument();
    const preview = screen.getByRole("link", {
      name: /tableManager\.noOrdersBanner\.previewCta/,
    });
    expect(preview).toHaveAttribute("href", "/t/AI-T01");
    fireEvent.click(
      screen.getByRole("button", { name: /tableManager\.noOrdersBanner\.printCta/ }),
    );
    await waitFor(() => expect(mockPrintAll).toHaveBeenCalled());
  });

  it("makes printing the one solid button until the first order", async () => {
    render(<TableManager businessId={1} />);
    expect(
      await screen.findByRole("button", { name: /noOrdersBanner\.printCta/ }),
    ).toHaveClass("bg-brand");
    expect(
      screen.getByRole("button", { name: /tableManager\.createTable/ }),
    ).not.toHaveClass("bg-brand");
  });

  it("consumes the celebration one-shot flag and auto-opens the print sheet once", async () => {
    window.sessionStorage.setItem("payverge_print_qr_on_open_1", "1");
    render(<TableManager businessId={1} />);
    await screen.findByText("Main Room 1");
    await waitFor(() => expect(mockPrintAll).toHaveBeenCalledTimes(1));
    expect(window.sessionStorage.getItem("payverge_print_qr_on_open_1")).toBeNull();
  });

  it.each(["loads", "fails to load"])(
    "auto-prints only once the venue's QR style %s",
    async (outcome) => {
      let settle!: () => void;
      (getBusiness as jest.Mock).mockImplementationOnce(
        () =>
          new Promise((resolve, reject) => {
            settle = () =>
              outcome === "loads"
                ? resolve({ id: 1, default_currency: "USD", name: "Biz" })
                : reject(new Error("down"));
          }),
      );
      window.sessionStorage.setItem("payverge_print_qr_on_open_1", "1");
      render(<TableManager businessId={1} />);
      await screen.findByText("Main Room 1");
      expect(mockPrintAll).not.toHaveBeenCalled();
      await act(async () => settle());
      await waitFor(() => expect(mockPrintAll).toHaveBeenCalledTimes(1));
    },
  );

  it("records the printed sheet for the setup guide", async () => {
    render(<TableManager businessId={1} />);
    await screen.findByText("Main Room 1");
    mockSheetArgs.mock.calls.at(-1)[0].onPrinted();
    expect(markQRPreviewed).toHaveBeenCalledWith(1, 37);
  });

  it("warns before printing codes that phones cannot open", async () => {
    const env = window as { __PAYVERGE_ENV__?: unknown };
    env.__PAYVERGE_ENV__ = { PUBLIC_URL: "http://192.168.1.20:8080" };
    try {
      render(<TableManager businessId={1} />);
      fireEvent.click(
        await screen.findByRole("button", { name: /noOrdersBanner\.printCta/ }),
      );
      const dialog = await screen.findByRole("dialog");
      expect(within(dialog).getByText(/privateBody/)).toBeInTheDocument();
      expect(mockPrintAll).not.toHaveBeenCalled();
      fireEvent.click(
        within(dialog).getByRole("button", { name: /privateConfirm/ }),
      );
      await waitFor(() => expect(mockPrintAll).toHaveBeenCalledTimes(1));
    } finally {
      delete env.__PAYVERGE_ENV__;
    }
  });

  const firstService = (fields: object) =>
    (getSetupStatus as jest.Mock).mockResolvedValueOnce({
      has_first_paid_bill: false,
      ...fields,
    });

  it("asks for the payment once the first order is in", async () => {
    firstService({ has_first_order: true });
    render(<TableManager businessId={1} />);
    expect(await screen.findByText(/firstOrderBanner\.title/)).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /firstOrderBanner\.cta/ }),
    ).toHaveAttribute("href", "?tab=bills");
    expect(screen.queryByText(/noOrdersBanner/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /printAll\.button/ }));
    await waitFor(() => expect(mockPrintAll).toHaveBeenCalledTimes(1));
  });

  it("prints the cards in the venue's menu language", async () => {
    (getBusiness as jest.Mock).mockResolvedValueOnce({
      id: 1,
      default_currency: "BRL",
      name: "Biz",
      default_language: "pt",
    });
    render(<TableManager businessId={1} />);
    await screen.findByText("Main Room 1");
    await waitFor(() =>
      expect(mockSheetArgs.mock.calls.at(-1)![0].strings.scanCaption).toBe(
        "Escaneie para ver o cardápio e pedir",
      ),
    );
  });

  it("shows no banner when the server does not know about orders", async () => {
    firstService({});
    render(<TableManager businessId={1} />);
    await screen.findByText("Main Room 1");
    await waitFor(() => expect(getSetupStatus).toHaveBeenCalled());
    expect(screen.queryByText(/noOrdersBanner|firstOrderBanner/)).toBeNull();
  });

  it("reads the status again when a table gets a bill", async () => {
    const { tables } = await businessApi.getTablesWithStatus(1);
    render(<TableManager businessId={1} />);
    await screen.findByText(/noOrdersBanner\.title/);
    firstService({ has_first_order: true });
    (businessApi.getTablesWithStatus as jest.Mock).mockResolvedValueOnce({
      tables: [
        { ...tables[0], status: "occupied", active_bills: [{ id: 5, total_amount: 9 }] },
      ],
    });
    fireEvent.click(screen.getByRole("button", { name: /refreshAria/ }));
    expect(
      await screen.findByRole("link", { name: /firstOrderBanner\.cta/ }),
    ).toHaveAttribute("href", "?tab=bills&billId=5");
  });
});
