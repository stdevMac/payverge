/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import GuestOrderStrip from "@/components/guest/GuestOrderStrip";
import {
  guestOrderRows,
  useFollowedGuestBill,
  useGuestOrderStatus,
  voidedBillReason,
} from "@/components/guest/useGuestOrderStatus";
import { getGuestOrdersByBillNumber } from "@/api/orders";

jest.mock("@/api/orders", () => ({
  getGuestOrdersByBillNumber: jest.fn(),
  parseOrderItems: (items: string) => JSON.parse(items),
}));
jest.mock("@/i18n/GuestTranslationProvider", () => {
  const translation = { t: (key: string) => key, currentLanguage: "en" };
  return { useGuestTranslation: () => translation };
});

const getOrders = getGuestOrdersByBillNumber as jest.Mock;
const order = (status: string, extra: Record<string, unknown> = {}) => ({
  id: 9,
  status,
  items: JSON.stringify([{ menu_item_id: "m1", menu_item_name: "Pasta", quantity: 2 }]),
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
  ...extra,
});
const serve = (...orders: unknown[]) =>
  getOrders.mockResolvedValue({ orders, total: orders.length });

function Page({ token, revision = 0 }: { token?: string; revision?: number }) {
  const followed = useFollowedGuestBill("T1", token, true);
  const { rows, dismiss } = useGuestOrderStatus({
    billToken: followed,
    revision,
    streamConnected: true,
  });
  return <GuestOrderStrip rows={rows} onDismiss={dismiss} />;
}

const show = async (ui: React.ReactElement) => {
  const view = render(ui);
  await act(async () => {});
  return view;
};

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
});

it("follows the order from sent to refused, with the reason", async () => {
  serve(order("pending"));
  const { rerender } = await show(<Page token="tok" revision={0} />);
  expect(screen.getByTestId("guest-order-progress")).toBeInTheDocument();

  serve(order("in_kitchen"));
  rerender(<Page token="tok" revision={1} />);
  await act(async () => {});
  expect(screen.getByTestId("guest-order-progress")).toBeInTheDocument();

  serve(order("cancelled", { cancel_reason: "No pasta left" }));
  rerender(<Page token="tok" revision={2} />);
  await act(async () => {});
  const refused = screen.getByTestId("guest-order-rejected");
  expect(refused).toHaveTextContent("Pasta");
  expect(refused).toHaveTextContent("No pasta left");
  // Read out by a screen reader too.
  expect(screen.getByRole("status")).toHaveTextContent(/orders\./);
});

it("vibrates when an order moves on, not each time a page opens", async () => {
  const vibrate = jest.fn();
  Object.defineProperty(navigator, "vibrate", { value: vibrate, configurable: true });
  try {
    serve(order("in_kitchen"));
    const { rerender, unmount } = await show(<Page token="tok" revision={0} />);
    serve(order("ready"));
    rerender(<Page token="tok" revision={1} />);
    await act(async () => {});
    expect(vibrate).toHaveBeenCalledTimes(1);
    unmount();

    await show(<Page token="tok" />);
    expect(screen.getByTestId("guest-order-progress")).toBeInTheDocument();
    expect(vibrate).toHaveBeenCalledTimes(1);
  } finally {
    Reflect.deleteProperty(navigator, "vibrate");
  }
});

it("keeps the refusal when the bill is gone, until the guest puts it away for good", async () => {
  serve(order("cancelled", { cancel_reason: "Kitchen closed" }));
  const first = await show(<Page token="tok" />);
  first.unmount();

  const second = await show(<Page />);
  fireEvent.click(screen.getByRole("button", { name: /dismiss/i }));
  expect(screen.queryByTestId("guest-order-rejected")).toBeNull();
  second.unmount();

  await show(<Page />);
  expect(screen.queryByTestId("guest-order-rejected")).toBeNull();
});

it("shows nothing to a phone that never saw the bill", async () => {
  serve(order("cancelled", { cancel_reason: "Kitchen closed" }));
  await show(<Page />);
  expect(getOrders).not.toHaveBeenCalled();
  expect(screen.queryByTestId("guest-order-rejected")).toBeNull();
});

it("leaves out what the guest or the closing of the bill cancelled, and old news", () => {
  const now = Date.now();
  const old = new Date(now - 2 * 60 * 60 * 1000).toISOString();
  expect(
    guestOrderRows(
      [
        order("cancelled", { cancelled_by_guest: true }),
        order("cancelled", { cancel_reason: "bill_closed" }),
        order("cancelled", { created_at: old, updated_at: old, cancelled_at: old }),
      ] as never,
      new Set(),
      now,
    ),
  ).toEqual([]);
});

it.each([
  ["rejected", order("cancelled", { cancel_reason: "No bread" })],
  ["cancelled_by_guest", order("cancelled", { cancelled_by_guest: true })],
  ["closed", order("cancelled", { cancel_reason: "bill_closed" })],
])("knows why a bill was voided: %s", async (reason, ended) => {
  serve(ended);
  await expect(voidedBillReason("tok")).resolves.toBe(reason);
});

it("calls a voided bill closed when its orders cannot be read", async () => {
  getOrders.mockRejectedValue(new Error("offline"));
  await expect(voidedBillReason("tok")).resolves.toBe("closed");
});

it("keeps every line put away when the browser blocks storage", async () => {
  const blocked = jest.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new DOMException("insecure", "SecurityError");
  });
  try {
    serve(order("ready"), order("ready", { id: 10 }));
    await show(<Page token="tok" />);
    fireEvent.click(screen.getAllByRole("button")[0]);
    fireEvent.click(screen.getAllByRole("button")[0]);
    expect(screen.queryByTestId("guest-order-progress")).toBeNull();
  } finally {
    blocked.mockRestore();
  }
});

it("gives a ready-made kitchen reason in the guest's language", async () => {
  serve(order("cancelled", { cancel_reason: "Sold out" }));
  await show(<Page token="tok" />);
  expect(screen.getByTestId("guest-order-rejected")).toHaveTextContent(
    "orders.cancelReasonSoldOut",
  );
  expect(screen.getByRole("status")).toHaveTextContent("orders.cancelReasonSoldOut");
});

it("keeps each quantity with its dish inside a right-to-left line", async () => {
  serve(
    order("pending", {
      items: JSON.stringify([
        { menu_item_id: "m1", menu_item_name: "Pasta", quantity: 2 },
        { menu_item_id: "m2", menu_item_name: "Soup", quantity: 1 },
      ]),
    }),
  );
  const { container } = await show(<Page token="tok" />);
  expect(container.textContent).toContain(
    "\u20682 × Pasta\u2069, \u20681 × Soup\u2069",
  );
});
