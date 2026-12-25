/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";

import ReceiptGenerator from "@/components/receipt/ReceiptGenerator";
import { emailBillReceipt, getBillByNumber } from "@/api/bills";
import toast from "react-hot-toast";
import { setInstanceForTests } from "@/hooks/useInstance";

jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    t: (key: string) => key,
    currentLanguage: "en",
  }),
}));

jest.mock("html2canvas", () => ({ __esModule: true, default: jest.fn() }));
jest.mock("jspdf", () => ({ __esModule: true, default: jest.fn() }));

jest.mock("@/api/bills", () => ({
  ...jest.requireActual("@/api/bills"),
  emailBillReceipt: jest.fn(),
  getBillByNumber: jest.fn(),
}));

jest.mock("@nextui-org/react", () => ({
  Button: ({
    children,
    onPress,
    isLoading,
    ...props
  }: {
    children: React.ReactNode;
    onPress?: () => void;
    isLoading?: boolean;
  }) => (
    <button type="button" onClick={onPress} disabled={isLoading} {...props}>
      {children}
    </button>
  ),
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

const receiptData = {
  business: { name: "Cafe", tax_rate: 5, service_fee_rate: 7.5 },
  bill: {
    bill_number: "B-1",
    created_at: "2026-06-09T00:00:00Z",
    subtotal: 20,
    tax_amount: 1,
    service_fee_amount: 1.5,
    total_amount: 22.5,
  },
  table: { name: "Terrace 1" },
  items: [{ name: "Coffee", quantity: 1, subtotal: 20 }],
  paymentDetails: {
    totalPaid: 22.5,
    tipAmount: 0,
    paymentMethod: "Card",
    transactionId: "tx-1",
  },
};

describe("ReceiptGenerator email-my-receipt", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    (getBillByNumber as jest.Mock).mockResolvedValue({
      bill: { receipt_email_available: true },
      items: [],
    });
  });

  const renderReceipt = () =>
    render(
      <ReceiptGenerator
        data={receiptData as any}
        currency="USD"
        emailReceipt={{ billToken: "tok-100" }}
      />,
    );

  it("does not offer the form when this server cannot send email", async () => {
    setInstanceForTests({ features: { email: false } } as never);
    try {
      renderReceipt();
      await act(async () => {});
      expect(screen.queryByText("receipt.emailMyReceipt")).not.toBeInTheDocument();
    } finally {
      setInstanceForTests(null);
    }
  });

  it("does not offer the form when the bill has no email to send to", async () => {
    (getBillByNumber as jest.Mock).mockResolvedValue({
      bill: { receipt_email_available: false },
      items: [],
    });
    renderReceipt();
    await act(async () => {});
    expect(getBillByNumber).toHaveBeenCalledWith(
      "tok-100",
      expect.any(AbortSignal),
    );
    expect(screen.queryByLabelText("receipt.emailPlaceholder")).toBeNull();
  });

  it.each([
    ["receipt_recipient_unbound", "receipt.emailNotOnBill"],
    ["receipt_send_limit", "receipt.emailLimit"],
    ["email_budget_exceeded", "receipt.emailLimit"],
    ["INTERNAL", "receipt.emailFailed"],
  ])("explains a %s refusal", async (code, message) => {
    (emailBillReceipt as jest.Mock).mockRejectedValue({
      response: { status: 403, data: { code, error: "refused" } },
    });
    renderReceipt();
    fireEvent.change(
      await screen.findByLabelText("receipt.emailPlaceholder"),
      { target: { value: "guest@example.com" } },
    );
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: "receipt.emailMyReceipt" }),
      );
    });
    expect(toast.error).toHaveBeenCalledWith(message);
  });

  it("sends the receipt to a typed email on the guest surface", async () => {
    (emailBillReceipt as jest.Mock).mockResolvedValue(undefined);
    render(
      <ReceiptGenerator
        data={receiptData as any}
        currency="USD"
        emailReceipt={{ billToken: "tok-100" }}
      />,
    );
    fireEvent.change(await screen.findByLabelText("receipt.emailPlaceholder"), {
      target: { value: "guest@example.com" },
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "receipt.emailMyReceipt" }));
    });
    expect(emailBillReceipt).toHaveBeenCalledWith(
      "tok-100",
      "guest@example.com",
      "en",
      expect.any(Object),
    );
    expect(await screen.findByText("receipt.emailSent")).toBeInTheDocument();
  });
});
