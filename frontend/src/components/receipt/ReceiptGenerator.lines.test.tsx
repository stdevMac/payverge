/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

import ReceiptGenerator from "@/components/receipt/ReceiptGenerator";
import html2canvas from "html2canvas";
import { jsPDF } from "jspdf";

let mockLanguage = "en";
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    t: (key: string) => key,
    currentLanguage: mockLanguage,
  }),
}));

jest.mock("html2canvas", () => ({ __esModule: true, default: jest.fn() }));
jest.mock("jspdf", () => ({ __esModule: true, jsPDF: jest.fn() }));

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

const renderWith = (bill: object, items: object[] = receiptData.items) =>
  render(
    <ReceiptGenerator
      data={
        { ...receiptData, bill: { ...receiptData.bill, ...bill }, items } as any
      }
      currency="USD"
    />,
  );
const row = (label: string) =>
  screen.getByText(label).closest("div") as HTMLElement;

it("shows what went back and what is left after a part refund", () => {
  renderWith({ refunded_amount: 5 });
  expect(row("bill.billStatus.refunded:")).toHaveTextContent("5.00");
  expect(row("receipt.afterRefund:")).toHaveTextContent("17.50");
});

it("shows no refund lines when nothing went back", () => {
  renderWith({});
  expect(screen.queryByText("bill.billStatus.refunded:")).not.toBeInTheDocument();
  expect(screen.queryByText("receipt.afterRefund:")).not.toBeInTheDocument();
});

it("prints an offer without a quantity and a bundle's dish as included", () => {
  renderWith({}, [
    { name: "Lunch", quantity: 1, subtotal: 20 },
    { name: "Ten off", quantity: 1, subtotal: -2, isDiscount: true },
    { name: "Cake", quantity: 2, subtotal: 0, isIncluded: true },
  ]);
  expect(screen.getAllByText(/receipt\.qty/)).toHaveLength(2);
  expect(screen.getByText("bill.includedInBundle")).toBeInTheDocument();
  expect(screen.queryByText("$0.00")).not.toBeInTheDocument();
});

it("puts a compressed picture in the PDF", async () => {
  const toDataURL = jest.fn(() => "data:image/jpeg;base64,");
  (html2canvas as unknown as jest.Mock).mockResolvedValue({
    width: 100,
    height: 200,
    toDataURL,
  });
  const addImage = jest.fn();
  (jsPDF as unknown as jest.Mock).mockImplementation(() => ({
    addImage,
    output: jest.fn(() => new Blob()),
  }));
  renderWith({});
  fireEvent.click(screen.getByRole("button", { name: /download/i }));
  await waitFor(() => expect(addImage).toHaveBeenCalled());
  expect(toDataURL).toHaveBeenCalledWith("image/jpeg", 0.85);
  expect(addImage.mock.calls[0][1]).toBe("JPEG");
});

describe("the country in the address", () => {
  afterEach(() => {
    mockLanguage = "en";
  });

  it.each([
    ["es", "AR", "Cali 1, Argentina"],
    ["fr", "AR", "Cali 1, Argentine"],
    ["fr", "Pays Basque", "Cali 1, Pays Basque"],
  ])("in %s, %s", (language, country, shown) => {
    mockLanguage = language;
    render(
      <ReceiptGenerator
        data={{
          ...receiptData,
          business: {
            ...receiptData.business,
            address: { street: "Cali 1", country },
          },
        }}
      />,
    );
    expect(screen.getByText(shown)).toBeInTheDocument();
  });
});
