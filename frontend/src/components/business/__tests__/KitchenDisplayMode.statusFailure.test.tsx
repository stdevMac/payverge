/** @jest-environment jsdom */
/**
 * K-3 regression: KDS status-update failures must surface a translated toast
 * (mirroring Kitchen list mode), with dedicated 409 wording for the two-cook
 * race. Pre-fix the catch was console.error-only.
 */
import React from "react";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";

const mockToastError = jest.fn();
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: (...a: unknown[]) => mockToastError(...a), success: jest.fn() },
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  getTranslation: (key: string) => key,
}));

jest.mock("@/api/orders", () => ({
  updateOrderStatus: jest.fn(),
  parseOrderItems: (items: string) => JSON.parse(items || "[]"),
}));

jest.mock(
  "@/components/business/operational-alerts/EnableAlertSoundButton",
  () => ({ __esModule: true, default: () => null }),
);
jest.mock(
  "@/components/business/operational-alerts/OperationalAlertClaimStatus",
  () => ({ __esModule: true, default: () => null }),
);

import KitchenDisplayMode from "@/components/business/KitchenDisplayMode";
import type { Order } from "@/api/orders";

const approvedOrder: Order = {
  id: 1,
  bill_id: 10,
  business_id: 1,
  order_number: "A-1",
  status: "approved",
  items: JSON.stringify([
    {
      id: "i1",
      menu_item_name: "Soup",
      quantity: 1,
      price: 12,
      options: [],
      special_requests: "",
      subtotal: 12,
    },
  ]),
  currency: "USD",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
} as Order;

const renderKds = (onOrderStatusChange: jest.Mock) =>
  render(
    <KitchenDisplayMode
      orders={[approvedOrder]}
      onExit={jest.fn()}
      onRefresh={jest.fn()}
      businessId={1}
      locale={"en" as never}
      onOrderStatusChange={onOrderStatusChange}
    />,
  );

beforeEach(() => jest.clearAllMocks());

it("shows the conflict toast on a 409 (two cooks, same ticket)", async () => {
  const onOrderStatusChange = jest
    .fn()
    .mockRejectedValue({ response: { status: 409 } });
  renderKds(onOrderStatusChange);

  fireEvent.click(screen.getByText("kitchenDisplay.actions.start"));

  await waitFor(() =>
    expect(mockToastError).toHaveBeenCalledWith(
      "kitchenDisplay.errors.conflictRefreshed",
    ),
  );
});

it("shows the generic update-failed toast on a 500", async () => {
  const onOrderStatusChange = jest
    .fn()
    .mockRejectedValue({ response: { status: 500 } });
  renderKds(onOrderStatusChange);

  fireEvent.click(screen.getByText("kitchenDisplay.actions.start"));

  await waitFor(() =>
    expect(mockToastError).toHaveBeenCalledWith(
      "kitchenDisplay.errors.updateFailed",
    ),
  );
});

// Safari on an iPhone leaves requestFullscreen out.
it("offers no full screen where the browser has none", () => {
  Reflect.deleteProperty(HTMLElement.prototype, "requestFullscreen");
  renderKds(jest.fn());
  expect(
    screen.queryByLabelText("kitchenDisplay.enterFullscreenAria"),
  ).toBeNull();
});

// In element full screen only that element is painted, and the toasts above
// are rendered outside the display.
it("puts the whole page in full screen, and leaves it when the display closes", () => {
  const requested: Element[] = [];
  const request = jest.fn(function (this: Element) {
    requested.push(this);
    return Promise.resolve();
  });
  const exit = jest.fn(() => Promise.resolve());
  Object.assign(HTMLElement.prototype, { requestFullscreen: request });
  Object.assign(document, { exitFullscreen: exit });
  const { unmount } = renderKds(jest.fn());

  fireEvent.click(screen.getByLabelText("kitchenDisplay.enterFullscreenAria"));
  expect(requested).toEqual([document.documentElement]);

  Object.defineProperty(document, "fullscreenElement", {
    configurable: true,
    value: document.documentElement,
  });
  unmount();
  expect(exit).toHaveBeenCalledTimes(1);
  Reflect.deleteProperty(document, "fullscreenElement");
});

// The first card leaves its column at once and the next one moves up under the
// finger, so the second tap of a double tap would start another order.
it("starts one order on a double tap", () => {
  const onOrderStatusChange = jest.fn(() => Promise.resolve());
  const other = { ...approvedOrder, id: 2, order_number: "A-2" };
  const board = (orders: Order[]) => (
    <KitchenDisplayMode
      orders={orders}
      onExit={jest.fn()}
      onRefresh={jest.fn()}
      businessId={1}
      locale={"en" as never}
      onOrderStatusChange={onOrderStatusChange}
    />
  );
  const now = jest.spyOn(performance, "now").mockReturnValue(1000);
  const { rerender } = render(board([approvedOrder, other]));
  fireEvent.click(screen.getAllByText("kitchenDisplay.actions.start")[0]);
  rerender(board([other]));
  now.mockReturnValue(1180);
  fireEvent.click(screen.getByText("kitchenDisplay.actions.start"));
  expect(onOrderStatusChange).toHaveBeenCalledTimes(1);

  now.mockReturnValue(1600);
  fireEvent.click(screen.getByText("kitchenDisplay.actions.start"));
  expect(onOrderStatusChange).toHaveBeenLastCalledWith(2, "in_kitchen", "kitchen");
  now.mockRestore();
});
