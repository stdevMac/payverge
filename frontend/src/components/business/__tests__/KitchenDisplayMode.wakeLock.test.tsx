/** @jest-environment jsdom */
import React from "react";
import { act, render, screen } from "@testing-library/react";
import toast from "react-hot-toast";
import { AppToaster } from "@/components/ui/AppToaster";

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

it("keeps the kitchen screen awake again after the tab was hidden", async () => {
  const locks: Array<{ released: boolean; release: () => Promise<void> }> = [];
  const request = jest.fn(async () => {
    const lock = { released: false, release: async () => {} };
    locks.push(lock);
    return lock;
  });
  Object.defineProperty(navigator, "wakeLock", {
    configurable: true,
    value: { request },
  });
  const show = () =>
    act(async () => {
      document.dispatchEvent(new Event("visibilitychange"));
    });

  render(
    <KitchenDisplayMode
      orders={[]}
      onExit={jest.fn()}
      onRefresh={jest.fn()}
      businessId={1}
      locale={"en" as never}
      onOrderStatusChange={jest.fn()}
    />,
  );
  await act(async () => {});
  expect(request).toHaveBeenCalledTimes(1);

  // The browser releases the lock when the page is hidden.
  locks[0].released = true;
  await show();
  expect(request).toHaveBeenCalledTimes(2);

  await show();
  expect(request).toHaveBeenCalledTimes(2);
});

it("moves notices away from the waiting orders at its top", () => {
  const { unmount } = render(
    <>
      <AppToaster position="top-right" />
      <KitchenDisplayMode
        orders={[]}
        onExit={jest.fn()}
        onRefresh={jest.fn()}
        businessId={1}
        locale={"en" as never}
        onOrderStatusChange={jest.fn()}
      />
    </>,
  );
  act(() => void toast("Order served"));
  const row = screen
    .getByText("Order served")
    .closest("[style*='position: absolute']") as HTMLElement;
  expect(row.style.bottom).toBe("0px");
  unmount();
});
