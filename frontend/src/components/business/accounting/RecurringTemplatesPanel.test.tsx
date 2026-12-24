/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import RecurringTemplatesPanel from "./RecurringTemplatesPanel";
import { accountingApi } from "@/api/accounting";

jest.mock("@/api/accounting", () => ({
  accountingApi: {
    listRecurringTemplates: jest.fn(),
    createRecurringTemplate: jest.fn(),
    updateRecurringTemplate: jest.fn(),
    deleteRecurringTemplate: jest.fn(),
    listAccountingCategories: jest.fn(),
  },
}));

const listTemplates = accountingApi.listRecurringTemplates as jest.Mock;
const createTemplate = accountingApi.createRecurringTemplate as jest.Mock;
const listCategories = accountingApi.listAccountingCategories as jest.Mock;

describe("RecurringTemplatesPanel L6-13 shared fields", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    listTemplates.mockResolvedValue([]);
    createTemplate.mockResolvedValue({ id: 1 });
    listCategories.mockResolvedValue({
      defaults: [{ key: "rent" }, { key: "utilities" }],
      custom: [{ key: "custom_supplies" }],
    });
  });

  function getCategorySelect(): HTMLSelectElement {
    const containers = screen.getAllByTestId("hidden-select-container");
    for (const container of containers) {
      const label = container.querySelector("label");
      if (label?.textContent?.includes("entryForm.category")) {
        const select = container.querySelector("select");
        if (select) return select;
      }
    }
    throw new Error("hidden category select not found");
  }

  function getFieldInput(label: string): HTMLInputElement | HTMLTextAreaElement {
    const nodes = screen.getAllByLabelText(label);
    const control = nodes.find(
      (n) =>
        n instanceof HTMLInputElement || n instanceof HTMLTextAreaElement,
    );
    if (!control) throw new Error(`input/textarea for ${label} not found`);
    return control;
  }

  it.each(["ARS", "COP"])("uses category Select and posts notes and reference, leaving the currency to the server (%s)", async (currency) => {
    render(
      <RecurringTemplatesPanel businessId="42" currency={currency} locale="en" t={(k) => k} />,
    );

    fireEvent.click(screen.getByText("recurring.manage"));
    await waitFor(() => expect(listTemplates).toHaveBeenCalledWith("42"));
    fireEvent.click(screen.getByTestId("recurring-create-toggle"));

    await waitFor(() => {
      const opts = Array.from(getCategorySelect().querySelectorAll("option")).map(
        (o) => o.getAttribute("value"),
      );
      expect(opts).toContain("rent");
    });
    expect(screen.getByTestId("ledger-entry-fields")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("other")).toBeNull();

    fireEvent.change(getCategorySelect(), { target: { value: "rent" } });
    fireEvent.change(getFieldInput("entryForm.description"), {
      target: { value: "Monthly rent" },
    });
    fireEvent.change(getFieldInput("entryForm.amount"), {
      target: { value: "1200,50" },
    });
    fireEvent.change(getFieldInput("entryForm.notes"), {
      target: { value: "Lease building A" },
    });
    expect(getFieldInput("entryForm.reference")).toHaveAttribute(
      "maxlength",
      "160",
    );
    fireEvent.change(getFieldInput("entryForm.reference"), {
      target: { value: "INV-9" },
    });

    fireEvent.click(screen.getByTestId("recurring-create-submit"));

    await waitFor(() => expect(createTemplate).toHaveBeenCalled());
    const payload = createTemplate.mock.calls[0][1];
    expect(payload).toMatchObject({
      description: "Monthly rent",
      amount: 1200.5,
      notes: "Lease building A",
      reference: "INV-9",
      category: "rent",
    });
    expect(payload).not.toHaveProperty("currency");
  });

  const row = {
    id: 5,
    entry_type: "expense",
    category: "rent",
    amount: 1200,
    currency: "USD",
    description: "Monthly rent",
    cadence: "monthly",
    anchor_day: 1,
    next_run_on: "2026-04-01",
    active: true,
  };

  it("offers a retry after a failed load instead of saying there are none", async () => {
    listTemplates.mockRejectedValueOnce(new Error("down"));
    render(<RecurringTemplatesPanel businessId="42" currency="USD" locale="en" t={(k) => k} />);
    fireEvent.click(screen.getByText("recurring.manage"));
    const retry = await screen.findByTestId("recurring-retry");
    expect(screen.getByText("recurring.loadError")).toBeInTheDocument();
    expect(screen.queryByText("recurring.empty")).toBeNull();
    listTemplates.mockResolvedValue([row]);
    fireEvent.click(retry);
    expect(await screen.findByText(/Monthly rent/)).toBeInTheDocument();
  });

  it("says when a delete failed", async () => {
    listTemplates.mockResolvedValue([row]);
    (accountingApi.deleteRecurringTemplate as jest.Mock).mockRejectedValue(
      new Error("nope"),
    );
    render(<RecurringTemplatesPanel businessId="42" currency="USD" locale="en" t={(k) => k} />);
    fireEvent.click(screen.getByText("recurring.manage"));
    fireEvent.click(await screen.findByTestId("recurring-delete-5"));
    expect(await screen.findByText("recurring.deleteError")).toBeInTheDocument();
  });

  it("shows cadence and next date in the operator's language", async () => {
    listTemplates.mockResolvedValue([{ ...row, cadence: "weekly" }]);
    render(
      <RecurringTemplatesPanel
        businessId="42"
        currency="USD"
        locale="es"
        t={(k, params) => (params ? `${k} ${params.date}` : k)}
      />,
    );
    fireEvent.click(screen.getByText("recurring.manage"));
    const item = await screen.findByTestId("recurring-row-5");
    // The calendar day itself, in any device timezone.
    expect(item).toHaveTextContent(
      /entryForm\.cadenceWeekly · recurring\.nextOn 1 abr 2026/,
    );
    expect(item).not.toHaveTextContent("weekly ·");
  });

  it("is read-only without financial:write", async () => {
    listTemplates.mockResolvedValue([row]);
    render(
      <RecurringTemplatesPanel businessId="42" currency="USD" locale="en" t={(k) => k} canWrite={false} />,
    );
    fireEvent.click(screen.getByText("recurring.manage"));
    expect(await screen.findByText(/Monthly rent/)).toBeInTheDocument();
    expect(screen.queryByTestId("recurring-delete-5")).toBeNull();
    expect(screen.queryByTestId("recurring-create-toggle")).toBeNull();
  });
});
