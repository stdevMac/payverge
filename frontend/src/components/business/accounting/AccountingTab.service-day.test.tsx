/** @jest-environment jsdom */
import React from "react";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { accountingApi } from "@/api/accounting";
import { fiscalApi } from "@/api/fiscal";
import { SimpleTranslationProvider } from "@/i18n/SimpleTranslationProvider";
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
jest.mock("@/api/accounting", () => ({
  accountingApi: {
    getSummary: jest.fn().mockResolvedValue({ currency: "USD" }),
    listEntries: jest.fn().mockResolvedValue({ entries: [], total: 0 }),
    listPayrollRunsPage: jest.fn().mockResolvedValue({ runs: [], total: 0 }),
    listAccountingCategories: jest.fn().mockResolvedValue({
      defaults: [
        {
          key: "rent",
          label: "rent",
          entry_type: "expense",
          source: "default",
        },
      ],
      custom: [],
    }),
    entriesExportUrl: jest.fn().mockReturnValue("/export"),
    listRecurringTemplates: jest.fn().mockResolvedValue([]),
    createEntry: jest.fn().mockResolvedValue({ id: 1 }),
  },
}));
jest.mock("@/api/fiscal", () => ({
  fiscalApi: {
    listReceiptsPage: jest.fn().mockResolvedValue({ receipts: [], total: 0 }),
  },
}));
jest.mock("./OverviewTab", () => () => null);
jest.mock("./PayrollTab", () => () => null);
jest.mock("./InvoicesTab", () => ({
  __esModule: true,
  default: ({ end }: { end: string }) => (
    <div data-testid="invoices-end">{end}</div>
  ),
}));
jest.mock("./ReportsTab", () => () => null);
jest.mock("./OutstandingTab", () => () => null);

const lastArg = (fn: unknown) => (fn as jest.Mock).mock.calls.at(-1)[1];

function renderAt(tab: "entries" | "invoices", serviceDayStartMinute: number) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <SimpleTranslationProvider initialLocale="en">
        <AccountingTab
          businessId="1"
          initialTab={tab}
          businessTimezone="America/Argentina/Buenos_Aires"
          serviceDayStartMinute={serviceDayStartMinute}
        />
      </SimpleTranslationProvider>
    </QueryClientProvider>,
  );
}

describe("AccountingTab at 01:30 on Saturday, August 15, in the venue", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    jest.useFakeTimers({
      now: new Date("2026-08-15T04:30:00Z"),
      doNotFake: [
        "setTimeout",
        "clearTimeout",
        "queueMicrotask",
        "setInterval",
        "clearInterval",
        "setImmediate",
        "nextTick",
        "requestAnimationFrame",
        "cancelAnimationFrame",
        "performance",
      ],
    });
  });
  afterEach(() => jest.useRealTimers());

  it("dates a new entry inside the default range", async () => {
    renderAt("entries", 240);
    fireEvent.click(
      (await screen.findAllByRole("button", { name: /new entry/i }))[0],
    );
    const amount = (await screen.findAllByLabelText(/amount/i)).find(
      (node) => node instanceof HTMLInputElement,
    )!;
    fireEvent.change(amount, { target: { value: "200" } });
    fireEvent.change(
      screen
        .getAllByLabelText(/description/i)
        .find(
          (node) =>
            node instanceof HTMLInputElement ||
            node instanceof HTMLTextAreaElement,
        )!,
      { target: { value: "Ice" } },
    );
    // The drawer is rendered last, after the list's own category filter.
    const category = Array.from(document.querySelectorAll("select"))
      .filter((select) =>
        Array.from(select.options).some((option) => option.value === "rent"),
      )
      .at(-1)!;
    fireEvent.change(category, { target: { value: "rent" } });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Save entry" }));
    });
    await waitFor(() => expect(accountingApi.createEntry).toHaveBeenCalled());

    const range = lastArg(accountingApi.listEntries) as {
      start: string;
      end: string;
    };
    const day = lastArg(accountingApi.createEntry).occurred_at.slice(0, 10);
    expect(range.end).toBe("2026-08-14");
    expect(day).toBe("2026-08-14");
  });

  it("shows the invoices issued since midnight", async () => {
    renderAt("invoices", 240);
    expect(await screen.findByTestId("invoices-end")).toHaveTextContent(
      "2026-08-15",
    );
    const calls = (fiscalApi.listReceiptsPage as jest.Mock).mock.calls;
    expect(calls).toHaveLength(3);
    calls.forEach(([, params]) => expect(params.end).toBe("2026-08-15"));
    expect(lastArg(accountingApi.listPayrollRunsPage).end).toBe("2026-08-14");
  });
});
