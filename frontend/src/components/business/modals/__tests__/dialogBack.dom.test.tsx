/** @jest-environment jsdom */
/** Browser Back asks about typed text instead of leaving the page. */
import React, { useState } from "react";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

jest.mock("@/api/business", () => ({
  businessApi: {
    getOffers: async () => [],
    getBundles: async () => [],
    getMenu: async () => ({ categories: [] }),
    getBusiness: async () => ({ default_currency: "USD" }),
  },
  getBusiness: async () => ({ default_currency: "USD" }),
}));
jest.mock("../../ImageUpload", () => ({ __esModule: true, default: () => null }));
jest.mock("@/api/scheduleSettings", () => ({
  scheduleSettingsApi: {
    get: async () => ({
      week_start_day: 1,
      default_shift_minutes: 480,
      reminder_lead_hours: 2,
      quiet_hours_start_min: null,
      quiet_hours_end_min: null,
      overtime_weekly_minutes: 2400,
      posted_lead_days: 7,
      minor_cutoff_min: null,
    }),
  },
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: jest.fn(), showError: jest.fn() }),
}));
jest.mock("@/api/bills", () => ({
  getBillAudit: async () => ({ entries: [] }),
  voidBill: jest.fn(),
  refundBillPayment: jest.fn(),
}));
jest.mock("@/components/business/managerPin/ManagerPinProvider", () => ({
  useWithManagerPin: () => ({ withManagerPin: jest.fn() }),
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ isStaff: false, permissions: [] }),
}));

import OffersManager from "../../OffersManager";
import BundlesManager from "../../BundlesManager";
import AddPrinterWizard from "../../printers/AddPrinterWizard";
import EditPrinterModal from "../../printers/EditPrinterModal";
import ScheduleSettingsModal from "../../schedule/ScheduleSettingsModal";
import DetailDrawer from "../../shared/DetailDrawer";
import QuickAdjustDrawer from "../../inventory/QuickAdjustDrawer";
import { DriverEditorModal } from "../../delivery/drivers/DriverEditorModal";
import { BillVoidRefundActions } from "../../BillVoidRefundActions";
import { afterBackToClose } from "../useBackToClose";

const noop = () => undefined;
const echo = (key: string) => key;
type Host = { open: boolean; close: () => void };

const Entry = ({ open, close }: Host) => {
  const [text, setText] = useState("");
  return (
    <DetailDrawer
      open={open}
      onClose={close}
      title="Entry"
      dirty={text !== ""}
      discardConfirm={{
        title: "Discard entry?",
        description: "",
        confirmLabel: "Discard",
        cancelLabel: "Keep",
      }}
    >
      <input value={text} onChange={(e) => setText(e.target.value)} />
    </DetailDrawer>
  );
};

const printer = { id: 3, name: "Bar", role: "bar", paper_width_mm: 80, enabled: true };
const dialogs: Record<string, { node: (host: Host) => React.ReactNode; open?: string | RegExp }> = {
  offer: { node: () => <OffersManager businessId={1} />, open: /create offer/i },
  bundle: { node: () => <BundlesManager businessId={1} />, open: /create bundle/i },
  "new printer": {
    node: ({ open, close }) => (
      <AddPrinterWizard businessId={1} open={open} onClose={close} onCreated={noop} stationPrinterId={null} onUseThisDevice={noop} />
    ),
  },
  "edit printer": {
    node: ({ open, close }) => (
      <EditPrinterModal businessId={1} open={open} onClose={close} onSaved={noop} printer={printer as never} />
    ),
  },
  "schedule settings": {
    node: ({ open, close }) =>
      open ? <ScheduleSettingsModal businessId="1" onClose={close} /> : null,
  },
  "accounting entry": { node: Entry },
  "stock adjustment": {
    node: ({ open, close }) => (
      <QuickAdjustDrawer isOpen={open} onClose={close} businessId={1} onSaved={noop as never} t={echo as never}
        item={{ id: 1, name: "Flour", unit: "kg", current_quantity: 2 } as never} />
    ),
  },
  driver: {
    node: ({ open, close }) => (
      <DriverEditorModal isOpen={open} onClose={close} driver={null} onSubmit={async () => undefined} tString={echo} />
    ),
  },
  "void reason": {
    node: () => (
      <BillVoidRefundActions onRefresh={noop} onCloseParent={noop} currency="USD"
        bill={{ bill: { id: 9, bill_number: "B-1", status: "open", paid_amount: 0, payments: [] } } as never} />
    ),
    open: /^void/i,
  },
};

const goBack = () =>
  act(async () => {
    const arrived = new Promise((resolve) =>
      window.addEventListener("popstate", resolve, { once: true }),
    );
    window.history.back();
    await arrived;
  });

/** A closed dialog has stepped off its history entry. */
const entryGone = () =>
  act(() => new Promise<void>((resolve) => afterBackToClose(resolve)));

// jsdom drops a step back that is still waiting when the next test adds its
// page, and the Back press of that test is then taken for the dropped one.
afterEach(async () => {
  cleanup();
  await entryGone();
});

function Page({ name }: { name: string }) {
  const [open, setOpen] = useState(true);
  return <>{dialogs[name].node({ open, close: () => setOpen(false) })}</>;
}

async function openDialog(name: string) {
  window.history.pushState({}, "", `/page-under-${name.replace(/ /g, "-")}`);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Page name={name} />
    </QueryClientProvider>,
  );
  const opener = dialogs[name].open;
  if (opener) {
    fireEvent.click((await screen.findAllByRole("button", { name: opener }))[0]);
  }
  const dialog = await screen.findByRole("dialog");
  await waitFor(() =>
    expect(window.history.state).toHaveProperty("payvergeModal"),
  );
  return dialog;
}

const firstField = (dialog: HTMLElement) =>
  dialog.querySelector<HTMLInputElement>(
    "input[type=text], input:not([type]), textarea",
  )!;

describe.each(Object.keys(dialogs))("%s", (name) => {
  it("asks on Back once something is typed, and stays on the page", async () => {
    const dialog = await openDialog(name);
    const address = window.location.href;
    const field = await waitFor(() => {
      const input = firstField(dialog);
      expect(input).not.toBeNull();
      return input;
    });
    fireEvent.input(field, { target: { value: "7" } });
    await goBack();

    expect(window.location.href).toBe(address);
    expect(field).toBeInTheDocument();
    expect(field).toHaveValue("7");
    expect(
      await screen.findByRole("button", { name: /^discard/i }),
    ).toBeInTheDocument();
  });

  it("just closes on Back when untouched", async () => {
    const dialog = await openDialog(name);
    const address = window.location.href;
    await goBack();
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    await entryGone();
    expect(window.location.href).toBe(address);
    expect(screen.queryByRole("button", { name: /^discard/i })).toBeNull();
  });
});
