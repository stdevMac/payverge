/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import ReportsTab from "./ReportsTab";
import { getTranslation } from "@/i18n/SimpleTranslationProvider";

const mockExportLocalizedCsv = jest.fn();
jest.mock("@/utils/exportLocalizedCsv", () => ({
  exportLocalizedCsv: (...args: unknown[]) => mockExportLocalizedCsv(...args),
}));

const mockUseProfitLoss = jest.fn();
jest.mock("@/hooks/accounting/useAccountingQueries", () => ({
  useProfitLoss: (...args: unknown[]) => mockUseProfitLoss(...args),
}));

jest.mock("./PeriodLockCard", () => ({
  __esModule: true,
  default: () => <div data-testid="period-lock" />,
}));

const mockPrint = jest.fn((_html: string) => Promise.resolve());
jest.mock("../printers/useIframePrint", () => ({
  useIframePrint: () => ({ print: mockPrint }),
}));

jest.mock("@/api/accounting", () => ({
  accountingApi: {
    listAccountingCategories: jest.fn().mockResolvedValue({
      defaults: [],
      custom: [
        {
          key: "ins",
          label: "Insurance <b>",
          entry_type: "expense",
          source: "custom",
        },
      ],
    }),
  },
}));

const t = (key: string) => key;

const pnlPayload = {
  current: {
    revenue: 1000,
    other_income: 50,
    cogs: 200,
    labor: 150,
    opex: 100,
    net: 600,
    currency: "USD",
  },
  previous: {
    revenue: 800,
    other_income: 40,
    cogs: 180,
    labor: 140,
    opex: 90,
    net: 430,
    currency: "USD",
  },
  delta: {},
};

describe("ReportsTab P&L CSV (L6-25)", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockUseProfitLoss.mockReturnValue({
      data: pnlPayload,
      isPending: false,
      isFetching: false,
      isError: false,
    });
  });

  it("includes previous and delta columns when compare is on", () => {
    render(
      <ReportsTab
        businessId="42"
        start="2026-05-01"
        end="2026-05-31"
        locale="en"
        currency="USD"
        t={t}
      />,
    );

    fireEvent.click(screen.getByTestId("pnl-export-csv"));

    expect(mockExportLocalizedCsv).toHaveBeenCalledTimes(1);
    const arg = mockExportLocalizedCsv.mock.calls[0][0] as {
      rows: Array<Record<string, unknown>>;
      columns: Array<{ key: string }>;
    };
    expect(arg.columns.map((c) => c.key)).toEqual(
      expect.arrayContaining(["section", "label", "current", "previous", "delta"]),
    );
    const revenue = arg.rows.find((r) => r.label === "reports.lines.revenue");
    expect(revenue).toBeTruthy();
    expect(revenue!.current).toBe("1000.00");
    expect(revenue!.previous).toBe("800.00");
    expect(revenue!.delta).toBe("200.00");
  });

  it("omits previous/delta values when compare is toggled off", () => {
    render(
      <ReportsTab
        businessId="42"
        start="2026-05-01"
        end="2026-05-31"
        locale="en"
        currency="USD"
        t={t}
      />,
    );

    // Default compare is true; uncheck
    const checkbox = screen.getByRole("checkbox");
    fireEvent.click(checkbox);

    // After uncheck, useProfitLoss is called with compare=false — keep same payload
    mockUseProfitLoss.mockReturnValue({
      data: pnlPayload,
      isPending: false,
      isFetching: false,
      isError: false,
    });

    fireEvent.click(screen.getByTestId("pnl-export-csv"));

    const arg = mockExportLocalizedCsv.mock.calls[
      mockExportLocalizedCsv.mock.calls.length - 1
    ][0] as { rows: Array<Record<string, unknown>> };
    const revenue = arg.rows.find((r) => r.label === "reports.lines.revenue");
    expect(revenue).toBeTruthy();
    expect(revenue!.current).toBe("1000.00");
    expect(revenue!.previous).toBe("");
    expect(revenue!.delta).toBe("");
  });
});

describe("ReportsTab changes", () => {
  it("shows a rising cost as bad news and a rising income as good", () => {
    mockUseProfitLoss.mockReturnValue({
      data: {
        ...pnlPayload,
        delta: { revenue: 11, other_income: -12, cogs: -13, labor: 14, opex: 15, net: 16 },
      },
      isPending: false,
      isFetching: false,
      isError: false,
    });
    render(
      <ReportsTab businessId="42" start="2026-05-01" end="2026-05-31" locale="en" currency="USD" t={t} />,
    );
    const good = ["$11.00", "-$13.00", "$16.00"];
    const bad = ["-$12.00", "$14.00", "$15.00"];
    good.forEach((text) => expect(screen.getByText(text)).toHaveClass("text-emerald-700"));
    bad.forEach((text) => expect(screen.getByText(text)).toHaveClass("text-rose-700"));
  });

  // The export once printed "Revenue", "Cogs"... because its keys did not exist.
  it("exports the names the screen shows, in the operator's language", () => {
    const real = (key: string) =>
      String(getTranslation(`businessDashboard.accountingDashboard.${key}`, "es"));
    mockUseProfitLoss.mockReturnValue({
      data: pnlPayload,
      isPending: false,
      isFetching: false,
      isError: false,
    });
    mockExportLocalizedCsv.mockClear();
    render(
      <ReportsTab businessId="42" start="2026-05-01" end="2026-05-31" locale="es" currency="USD" t={real} />,
    );
    fireEvent.click(screen.getByTestId("pnl-export-csv"));
    const { rows } = mockExportLocalizedCsv.mock.calls[0][0] as {
      rows: { section: string; label: string }[];
    };
    expect(rows).toHaveLength(6);
    rows.forEach((row) => expect(screen.getByText(row.label)).toBeInTheDocument());
    expect([...new Set(rows.map((row) => row.section))]).toEqual(["Ingresos", "Costos", "Resultado"]);
  });
});

describe("ReportsTab print", () => {
  it("prints the statement alone, headed by venue and period", async () => {
    mockPrint.mockClear();
    const windowPrint = jest.spyOn(window, "print").mockImplementation(() => {});
    mockUseProfitLoss.mockReturnValue({
      data: {
        ...pnlPayload,
        current: {
          ...pnlPayload.current,
          opex_by_category: [{ category: "ins", amount: 100 }],
        },
      },
      isPending: false,
      isFetching: false,
      isError: false,
    });
    render(
      <ReportsTab
        businessId="42"
        businessName={'Bar "A & B"'}
        start="2026-05-01"
        end="2026-05-31"
        locale="en"
        currency="USD"
        t={t}
      />,
    );
    await screen.findByText(/Insurance <b>/);
    fireEvent.click(screen.getByTestId("pnl-print"));

    expect(windowPrint).not.toHaveBeenCalled();
    const html = mockPrint.mock.calls[0][0];
    expect(html).toContain("Bar &quot;A &amp; B&quot;");
    expect(html).toContain("May 1, 2026 → May 31, 2026");
    expect(html).toContain("Insurance &lt;b&gt;");
    expect(html).toContain("$1,000.00");
    expect(html).toContain("$800.00");
    expect(html).not.toContain("<button");
    windowPrint.mockRestore();
  });

  it("has nothing to print before the statement loads", () => {
    mockUseProfitLoss.mockReturnValue({
      data: undefined,
      isPending: true,
      isFetching: true,
      isError: false,
    });
    render(
      <ReportsTab
        businessId="42"
        start="2026-05-01"
        end="2026-05-31"
        locale="en"
        currency="USD"
        t={t}
      />,
    );
    expect(screen.getByTestId("pnl-print")).toBeDisabled();
  });
});
