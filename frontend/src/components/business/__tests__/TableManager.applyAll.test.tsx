/** @jest-environment jsdom */
/**
 * F30 / Finding 8 — QR "Apply to all tables" is now ONE transactional request
 * (applyQrBrandingToAllTables), not a per-table PUT fan-out. Success closes the
 * modal cleanly; a failure surfaces the save error and keeps the modal open.
 */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string, _l?: string, params?: Record<string, unknown>) =>
    params ? `${key}:${JSON.stringify(params)}` : key,
}));

jest.mock("../tables/useQrSheetPrint", () => ({
  useQrSheetPrint: () => ({
    printAll: jest.fn(),
    printing: false,
    activeTableCount: 2,
  }),
}));

jest.mock("@/api/onboarding", () => ({
  getSetupStatus: jest.fn(() =>
    Promise.resolve({
      has_first_paid_bill: true,
      steps: {},
      completed_count: 5,
      total_count: 5,
      required_done: true,
      all_done: true,
    }),
  ),
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

const mockApplyQrBranding = jest.fn();

jest.mock("@/api/business", () => {
  const mkTable = (id: number, name: string) => ({
    id,
    business_id: 1,
    name,
    table_code: `T0${id}`,
    capacity: 4,
    qr_code: "",
    qr_url: `/t/T0${id}`,
    is_active: true,
    created_at: "2026-04-15T10:00:00.000Z",
    updated_at: "2026-04-15T10:00:00.000Z",
  });
  const wrap = (t: ReturnType<typeof mkTable>) => ({
    table: t,
    status: "available",
    active_bills: [],
    active_bills_count: 0,
    active_bill_physical_item_quantity: 0,
    reservations: [],
    reservations_count: 0,
  });
  const t1 = {
    ...mkTable(1, "Table 1"),
    qr_logo_url: "https://cdn.example.com/logo.png",
    qr_foreground_color: "#112233",
    qr_background_color: "#ffeedd",
    qr_logo_size: 28,
    qr_show_business_name: true,
    qr_show_table_name: true,
    qr_text_font: "Georgia",
  };
  const t2 = mkTable(2, "Table 2");
  return {
    businessApi: {
      getTablesWithStatus: jest.fn(() =>
        Promise.resolve({ tables: [wrap(t1), wrap(t2)] }),
      ),
      getBusinessTables: jest.fn(() => Promise.resolve({ tables: [t1, t2] })),
      createTableWithQR: jest.fn(),
      updateTableDetails: jest.fn(),
      deleteTable: jest.fn(),
      updateBusinessTable: jest.fn(),
      updateBusiness: jest.fn(),
      applyQrBrandingToAllTables: (...a: unknown[]) => mockApplyQrBranding(...a),
    },
    getBusiness: jest.fn(() =>
      Promise.resolve({ id: 1, default_currency: "USD" }),
    ),
  };
});

jest.mock("../tables/TableDetailModal", () => ({
  __esModule: true,
  default: ({
    open,
    table,
    onCustomizeQR,
  }: {
    open: boolean;
    table: { id: number };
    onCustomizeQR?: (id: number) => void;
  }) =>
    open ? (
      <button
        data-testid="open-qr"
        data-row={JSON.stringify(table)}
        onClick={() => onCustomizeQR?.(table.id)}
      >
        open-qr
      </button>
    ) : null,
}));

jest.mock("../QRCodeWithText", () => ({
  __esModule: true,
  default: () => <div data-testid="qr-preview" />,
}));

import toast from "react-hot-toast";
import TableManager from "../TableManager";
import { businessApi, getBusiness } from "@/api/business";

const QRNS = "businessDashboard.dashboard.tableManager.qrCustomization";

async function openApplyAllConfirm() {
  const row = await screen.findByText("Table 1");
  fireEvent.click(row.closest("tr")!);
  fireEvent.click(await screen.findByTestId("open-qr"));

  const applyAll = await screen.findByText(`${QRNS}.applyToAll`);
  fireEvent.click(applyAll.closest("button")!);

  // Confirmation step (R3-OK LOW) — the last applyToAll button is the confirm.
  await waitFor(() =>
    expect(screen.getAllByText(`${QRNS}.applyToAll`).length).toBeGreaterThan(1),
  );
  const confirmBtns = screen.getAllByText(`${QRNS}.applyToAll`);
  fireEvent.click(confirmBtns[confirmBtns.length - 1].closest("button")!);
}

beforeEach(() => {
  jest.clearAllMocks();
});

it("applies to all tables via a single transactional request (F30)", async () => {
  mockApplyQrBranding.mockResolvedValue(2);

  render(<TableManager businessId={1} />);
  await openApplyAllConfirm();

  // ONE bulk call, not a per-table fan-out.
  await waitFor(() => expect(mockApplyQrBranding).toHaveBeenCalledTimes(1));
  expect(mockApplyQrBranding).toHaveBeenCalledWith(1, expect.any(Object));
  // No error surfaced.
  expect(
    screen.queryByText(/qrCustomizeSaveError/),
  ).not.toBeInTheDocument();
});

it("surfaces the save error and keeps the modal open on failure (F30)", async () => {
  mockApplyQrBranding.mockRejectedValue(new Error("boom"));

  render(<TableManager businessId={1} />);
  await openApplyAllConfirm();

  await waitFor(() => expect(mockApplyQrBranding).toHaveBeenCalledTimes(1));
  // Reported in front of the open modal, not in a banner behind it.
  await waitFor(() => expect(toast.error).toHaveBeenCalledWith("boom"));
  expect(screen.getByText(`${QRNS}.title`)).toBeInTheDocument();
});

async function saveOneTable(name: string) {
  fireEvent.click((await screen.findByText(name)).closest("tr")!);
  const opener = await screen.findByTestId("open-qr");
  fireEvent.click(opener);
  const save = await screen.findByRole("button", { name: `${QRNS}.save` });
  fireEvent.click(save);
  await waitFor(() =>
    expect(businessApi.updateBusinessTable).toHaveBeenCalledTimes(1),
  );
  return {
    row: JSON.parse(opener.getAttribute("data-row")!),
    saved: (businessApi.updateBusinessTable as jest.Mock).mock.calls[0][2],
  };
}

it("keeps the saved logo, size, labels and font when one table is saved again", async () => {
  render(<TableManager businessId={1} />);
  const style = {
    qr_logo_url: "https://cdn.example.com/logo.png",
    qr_logo_size: 28,
    qr_show_business_name: true,
    qr_show_table_name: true,
    qr_text_font: "Georgia",
  };
  const { row, saved } = await saveOneTable("Table 1");
  expect(row).toMatchObject(style);
  expect(saved).toMatchObject(style);
});

it("starts a never-customised table from the business QR style", async () => {
  (getBusiness as jest.Mock).mockResolvedValueOnce({
    id: 1,
    default_currency: "USD",
    default_qr_logo_url: "https://cdn.example.com/venue.png",
    default_qr_logo_size: 24,
  });
  render(<TableManager businessId={1} />);
  await screen.findByText("Table 2");
  const { row, saved } = await saveOneTable("Table 2");
  expect(row).not.toHaveProperty("qr_logo_url");
  expect(saved).toMatchObject({
    qr_logo_url: "https://cdn.example.com/venue.png",
    qr_logo_size: 24,
  });
});

it("starts every dialog from the opened table's own style, also after a cancel", async () => {
  render(<TableManager businessId={1} />);
  const openDialog = async (name: string) => {
    fireEvent.click((await screen.findByText(name)).closest("tr")!);
    fireEvent.click(await screen.findByTestId("open-qr"));
    return screen.findByPlaceholderText(`${QRNS}.logoUrlPlaceholder`);
  };
  const cancel = async () => {
    fireEvent.click(screen.getByRole("button", { name: `${QRNS}.cancel` }));
    await waitFor(() =>
      expect(screen.queryByText(`${QRNS}.title`)).not.toBeInTheDocument(),
    );
  };

  // An edit abandoned on Table 1 is gone when it is opened again.
  fireEvent.change(await openDialog("Table 1"), {
    target: { value: "https://cdn.example.com/abandoned.png" },
  });
  await cancel();
  expect(await openDialog("Table 1")).toHaveValue(
    "https://cdn.example.com/logo.png",
  );
  await cancel();

  // Table 2 is saved with its own plain style, not Table 1's.
  await openDialog("Table 2");
  fireEvent.click(screen.getByRole("button", { name: `${QRNS}.save` }));
  await waitFor(() =>
    expect(businessApi.updateBusinessTable).toHaveBeenCalledTimes(1),
  );
  const [, tableId, saved] = (businessApi.updateBusinessTable as jest.Mock).mock
    .calls[0];
  expect(tableId).toBe(2);
  expect(saved).toMatchObject({
    qr_logo_url: "",
    qr_foreground_color: "#000000",
    qr_background_color: "#FFFFFF",
    qr_logo_size: 20,
    qr_show_business_name: false,
    qr_show_table_name: false,
    qr_text_font: "Verdana",
  });
});
