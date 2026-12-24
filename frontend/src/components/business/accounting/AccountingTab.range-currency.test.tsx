/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { SimpleTranslationProvider } from "@/i18n/SimpleTranslationProvider";
import { accountingApi } from "@/api/accounting";
import { fiscalApi } from "@/api/fiscal";
import { AccountingTab } from "./AccountingTab";

jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(),
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    hasAccess: true,
    isSuspended: false,
    loading: false,
  }),
}));

const mockUseSummary = jest.fn();
jest.mock("@/hooks/accounting/useAccountingQueries", () => ({
  accountingKeys: { summary: () => ["summary"] },
  useSummary: (...args: unknown[]) => mockUseSummary(...args),
}));
jest.mock("@/api/accounting", () => ({
  accountingApi: {
    listEntries: jest.fn().mockResolvedValue({ entries: [], total: 0 }),
    listPayrollRunsPage: jest.fn().mockResolvedValue({ runs: [], total: 0 }),
  },
}));
jest.mock("@/api/fiscal", () => ({
  fiscalApi: {
    listReceiptsPage: jest.fn().mockResolvedValue({ receipts: [], total: 0 }),
  },
}));
jest.mock("@nextui-org/react", () => ({
  ...jest.requireActual("@nextui-org/react"),
  DatePicker: ({
    label,
    value,
    onChange,
  }: {
    label: string;
    value: { toString: () => string } | null;
    onChange: (value: string) => void;
  }) => (
    <input
      aria-label={label}
      value={value?.toString() ?? ""}
      onChange={(e) => onChange(e.target.value)}
    />
  ),
}));

const mockEntriesTab = jest.fn();
jest.mock("./EntriesTab", () => ({
  __esModule: true,
  default: (props: unknown) => {
    mockEntriesTab(props);
    return null;
  },
}));
jest.mock("./OverviewTab", () => () => null);
jest.mock("./PayrollTab", () => () => null);
jest.mock("./InvoicesTab", () => () => null);
jest.mock("./ReportsTab", () => () => null);
jest.mock("./OutstandingTab", () => () => null);

const failed = {
  data: undefined,
  isLoading: false,
  isError: true,
  refetch: jest.fn(),
};

function renderTab(props: { currency?: string } = {}) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SimpleTranslationProvider initialLocale="en">
        <AccountingTab businessId="1" initialTab="entries" {...props} />
      </SimpleTranslationProvider>
    </QueryClientProvider>,
  );
}
const entriesProps = () => mockEntriesTab.mock.calls.at(-1)[0];

describe("AccountingTab currency", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockUseSummary.mockReturnValue(failed);
  });

  it("keeps the venue's currency when the summary fails, and says it failed", async () => {
    renderTab({ currency: "ars" });
    const banner = await screen.findByTestId("accounting-load-error");
    expect(entriesProps()).toMatchObject({ currency: "ARS", canWrite: true });
    fireEvent.click(banner.querySelector("button")!);
    expect(failed.refetch).toHaveBeenCalled();
  });

  it("does not guess a currency when none is known", async () => {
    renderTab();
    await screen.findByTestId("accounting-load-error");
    expect(entriesProps()).toMatchObject({ currency: "", canWrite: false });
    expect(screen.getByText(/currency of this venue/)).toBeInTheDocument();
  });
});

describe("AccountingTab range", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockUseSummary.mockReturnValue({
      data: { currency: "USD" },
      isLoading: false,
      isError: false,
    });
  });

  it("refuses more than 400 days without requesting it", async () => {
    renderTab({ currency: "USD" });
    const start = await screen.findByLabelText("Start Date");
    const end = screen.getByLabelText("End Date");
    fireEvent.change(end, { target: { value: "2026-02-05" } });
    fireEvent.change(start, { target: { value: "2025-01-01" } }); // 400 days
    await waitFor(() =>
      expect(accountingApi.listEntries).toHaveBeenLastCalledWith(
        "1",
        expect.objectContaining({ start: "2025-01-01", end: "2026-02-05" }),
      ),
    );
    expect(screen.queryByText("Choose a range of 400 days or less.")).toBeNull();

    const calls = (accountingApi.listEntries as jest.Mock).mock.calls.length;
    fireEvent.change(start, { target: { value: "2024-12-31" } });
    expect(
      await screen.findByText("Choose a range of 400 days or less."),
    ).toBeInTheDocument();
    expect(accountingApi.listEntries).toHaveBeenCalledTimes(calls);
    expect(entriesProps()).toMatchObject({
      start: "2025-01-01",
      end: "2026-02-05",
    });
    expect(mockUseSummary).toHaveBeenLastCalledWith("1", {
      start: "2025-01-01",
      end: "2026-02-05",
    });
  });
});

describe("AccountingTab invoices badge", () => {
  it("counts failed fiscal jobs that never produced a receipt", async () => {
    mockUseSummary.mockReturnValue({
      data: { currency: "USD" },
      isLoading: false,
      isError: false,
    });
    const listReceiptsPage = fiscalApi.listReceiptsPage as jest.Mock;
    listReceiptsPage.mockResolvedValue({
      receipts: [],
      total: 0,
      failed_jobs_total: 1,
    });
    renderTab({ currency: "USD" });
    await waitFor(() =>
      expect(screen.getByRole("tab", { name: /Invoices/ })).toHaveTextContent(
        /1/,
      ),
    );
  });
});
