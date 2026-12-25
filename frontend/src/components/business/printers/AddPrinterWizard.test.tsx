/** @jest-environment jsdom */
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

import * as api from "@/api/print";

import AddPrinterWizard from "./AddPrinterWizard";

jest.mock("@/api/print");
const mockPrint = jest.fn().mockResolvedValue(undefined);
jest.mock("./useIframePrint", () => ({
  useIframePrint: () => ({ print: mockPrint }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => {
    const map: Record<string, string> = {
      "printers.wizard.title": "Add printer",
      "printers.wizard.nameLabel": "Printer name",
      "printers.wizard.roleLabel": "Role",
      "printers.wizard.roleBillReceipt": "Bill / Receipt",
      "printers.roleLabels.kitchen": "Kitchen",
      "printers.roleLabels.bar": "Bar",
      "printers.wizard.paperWidthLabel": "Paper width",
      "printers.wizard.paper80": "80 mm",
      "printers.wizard.paper58": "58 mm",
      "printers.wizard.cancel": "Cancel",
      "printers.wizard.save": "Save",
      "printers.wizard.testTicket": "Print a test ticket",
      "printers.wizard.notNow": "Not now",
      "printers.wizard.nameRequired": "Give the printer a name",
      "printers.useOnThisBrowser": "Print from this device",
    };
    return map[key] ?? key;
  },
}));

describe("AddPrinterWizard", () => {
  beforeEach(() => jest.clearAllMocks());

  it("creates a browser-transport printer through the wizard", async () => {
    (api.createPrinter as jest.Mock).mockResolvedValueOnce({ id: 1, name: "Front" });
    const onCreated = jest.fn();
    render(
      <AddPrinterWizard businessId={42} open onClose={() => {}} onCreated={onCreated} stationPrinterId={null} onUseThisDevice={jest.fn()} />,
    );

    fireEvent.change(screen.getByLabelText(/printer name/i), { target: { value: "Front" } });
    // transport defaults to "browser" — no need to click the radio
    fireEvent.click(screen.getByRole("button", { name: /save/i }));

    await waitFor(() => expect(api.createPrinter).toHaveBeenCalledWith(42, expect.objectContaining({
      name: "Front",
      transport: "browser",
      role: "bill",
      paper_width_mm: 80,
    })));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
  });

  it("asks for a name instead of disabling the button", () => {
    render(<AddPrinterWizard businessId={42} open onClose={() => {}} onCreated={() => {}} stationPrinterId={null} onUseThisDevice={jest.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("Give the printer a name")).toBeInTheDocument();
    expect(screen.getByLabelText(/printer name/i)).toHaveFocus();
    expect(api.createPrinter).not.toHaveBeenCalled();
  });

  it("then offers this device and a test ticket, and assigns nothing by itself", async () => {
    (api.createPrinter as jest.Mock).mockResolvedValueOnce({ id: 5, name: "Front" });
    (api.testPrint as jest.Mock).mockResolvedValueOnce({ id: 9, payload_html: "<p>t</p>" });
    const onUseThisDevice = jest.fn();
    const onClose = jest.fn();
    render(<AddPrinterWizard businessId={42} open onClose={onClose} onCreated={() => {}} stationPrinterId={null} onUseThisDevice={onUseThisDevice} />);
    fireEvent.change(screen.getByLabelText(/printer name/i), { target: { value: "Front" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    const useDevice = await screen.findByRole("button", { name: "Print from this device" });
    expect(onUseThisDevice).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Print a test ticket" }));
    await waitFor(() => expect(mockPrint).toHaveBeenCalledWith("<p>t</p>"));
    expect(api.testPrint).toHaveBeenCalledWith(42, 5);
    expect(onUseThisDevice).not.toHaveBeenCalled();

    fireEvent.click(useDevice);
    expect(onUseThisDevice).toHaveBeenCalledWith(5);
    fireEvent.click(screen.getByRole("button", { name: "Not now" }));
    expect(onClose).toHaveBeenCalled();
  });

  it("opens empty again after being closed during a slow save", async () => {
    let finish: (printer: unknown) => void = () => {};
    (api.createPrinter as jest.Mock).mockReturnValueOnce(
      new Promise((resolve) => { finish = resolve; }),
    );
    const onCreated = jest.fn();
    const wizard = (open: boolean) => (
      <AddPrinterWizard businessId={42} open={open} onClose={() => {}} onCreated={onCreated} stationPrinterId={null} onUseThisDevice={jest.fn()} />
    );
    const { rerender } = render(wizard(true));
    fireEvent.change(screen.getByLabelText(/printer name/i), { target: { value: "Front" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    rerender(wizard(false));
    finish({ id: 5, name: "Front" });
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    rerender(wizard(true));
    expect(await screen.findByLabelText(/printer name/i)).toHaveValue("");
    expect(screen.queryByRole("button", { name: "Print a test ticket" })).toBeNull();
  });

  // L3-33 residual: create wizard must offer kitchen/bar, not only bill.
  it("renders role select with bill, kitchen, and bar options", () => {
    render(
      <AddPrinterWizard businessId={42} open onClose={() => {}} onCreated={() => {}} stationPrinterId={null} onUseThisDevice={jest.fn()} />,
    );
    expect(screen.getByTestId("add-printer-role")).toBeInTheDocument();
    // Labels may appear more than once (trigger + listbox); require at least one.
    expect(screen.getAllByText("Bill / Receipt").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Kitchen").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Bar").length).toBeGreaterThan(0);
  });

  it("submits kitchen role when selected", async () => {
    (api.createPrinter as jest.Mock).mockResolvedValueOnce({ id: 2, name: "Expo" });
    const onCreated = jest.fn();
    render(
      <AddPrinterWizard businessId={42} open onClose={() => {}} onCreated={onCreated} stationPrinterId={null} onUseThisDevice={jest.fn()} />,
    );
    fireEvent.change(screen.getByLabelText(/printer name/i), {
      target: { value: "Expo" },
    });
    // Drive role via the Select's listbox if openable; fallback: source contract
    // that kitchen key is present is covered above — force role state by selecting.
    const roleSelect = screen.getByTestId("add-printer-role");
    fireEvent.click(roleSelect);
    const kitchen = await screen.findAllByText("Kitchen");
    fireEvent.click(kitchen[kitchen.length - 1]);
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    await waitFor(() =>
      expect(api.createPrinter).toHaveBeenCalledWith(
        42,
        expect.objectContaining({ name: "Expo", role: "kitchen" }),
      ),
    );
  });
});
