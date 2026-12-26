/** @jest-environment jsdom */
/**
 * Every phone at a table shares one request budget, so a bill event may cost a
 * phone one read of the bill and no read of the table or the menu.
 */
import React from "react";
import { act, render, screen } from "@testing-library/react";

import { GuestTableView } from "@/components/guest/GuestTableView";
import { getTableByCode, getOpenBillByTableCode } from "@/api/bills";

const mockCustomerAuth = {
  customer: null,
  customerId: null,
  isAuthenticated: false,
  loading: false,
};

jest.mock("@/contexts/CustomerAuthContext", () => ({
  useCustomerAuth: () => mockCustomerAuth,
}));

jest.mock("@/api/bills", () => ({
  getTableByCode: jest.fn(),
  getOpenBillByTableCode: jest.fn(),
  getServiceCallStatus: jest.fn().mockResolvedValue({
    status: "none",
    reason: null,
  }),
  createServiceCall: jest.fn(),
  ServiceCallCooldownError: class extends Error {},
  parseRetryAfterSeconds: () => 7,
}));

jest.mock("@/api/crm", () => ({
  crmAPI: { getProfile: jest.fn() },
}));

jest.mock("@/api/customerTable", () => ({
  checkInCustomerToTable: jest.fn(),
}));

jest.mock("@/i18n/GuestTranslationProvider", () => {
  // Identity translator: assertions target raw guest i18n keys. Stable
  // function identities — GuestTableView's load effect depends on them.
  const t = (key: string) => key;
  const setBusinessId = () => {};
  return {
    useGuestTranslation: () => ({ t, setBusinessId, currentLanguage: "en" }),
  };
});

jest.mock("@/components/navigation/PersistentGuestNav", () => ({
  __esModule: true,
  default: () => null,
}));

jest.mock("@/components/notifications/PaymentNotification", () => ({
  __esModule: true,
  default: () => null,
}));

jest.mock("@/components/notifications/BillUpdateNotification", () => ({
  __esModule: true,
  default: () => null,
}));

jest.mock("@/components/common/CurrencyConverter", () => ({
  CurrencyPrice: ({ amount }: { amount: number }) => (
    <span>{`$${amount.toFixed(2)}`}</span>
  ),
}));

jest.mock("@/components/customer/CustomerAuthModal", () => ({
  __esModule: true,
  default: () => null,
}));

jest.mock("@nextui-org/react", () => ({
  Spinner: () => <div data-testid="spinner" />,
  Image: (props: { src?: string; alt?: string }) => (
    // eslint-disable-next-line @next/next/no-img-element
    <img src={props.src} alt={props.alt ?? ""} />
  ),
  Button: ({ children }: { children: React.ReactNode }) => (
    <button type="button">{children}</button>
  ),
}));

jest.mock("@/hooks/usePolling", () => ({
  usePolling: () => {},
}));

let sync: { onActiveBillChange: () => void; onBillEvent: () => void };
jest.mock("@/hooks/useGuestBillSync", () => ({
  useGuestBillSync: (options: typeof sync) => {
    sync = options;
    return { connected: true };
  },
}));

const mockedGetTable = getTableByCode as jest.MockedFunction<
  typeof getTableByCode
>;
const mockedGetOpenBill = getOpenBillByTableCode as jest.MockedFunction<
  typeof getOpenBillByTableCode
>;

const settle = () =>
  act(async () => void (await new Promise((resolve) => setTimeout(resolve, 0))));

it("reads only the bill, once, when a bill event arrives", async () => {
  mockedGetTable.mockResolvedValue({
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business: { id: 4, name: "Cafe", default_currency: "USD" },
    categories: [],
  } as any);
  mockedGetOpenBill.mockResolvedValue({ bill: null, items: [] } as any);
  render(<GuestTableView tableCode="T1" />);
  await settle();
  const tableReads = mockedGetTable.mock.calls.length;
  const billReads = mockedGetOpenBill.mock.calls.length;

  act(() => {
    sync.onActiveBillChange();
    sync.onBillEvent();
  });
  await settle();
  expect(mockedGetTable).toHaveBeenCalledTimes(tableReads);
  expect(mockedGetOpenBill).toHaveBeenCalledTimes(billReads + 1);
});

it("keeps the number of dishes together with its word, apart from the amount", async () => {
  mockedGetTable.mockResolvedValue({
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business: { id: 4, name: "Cafe", default_currency: "USD" },
    categories: [],
  } as any);
  mockedGetOpenBill.mockResolvedValue({
    bill: { id: 9, status: "open", total_amount: 38900, paid_amount: 0 },
    items: [{ id: "a", name: "Bife", quantity: 3, price: 1, subtotal: 3 }],
  } as any);
  render(<GuestTableView tableCode="T1" />);
  await settle();
  const count = screen.getByText(/3 (menu\.)?items/i);
  expect(count).toHaveClass("inline-block");
  expect(count).not.toHaveTextContent("38900");
});
