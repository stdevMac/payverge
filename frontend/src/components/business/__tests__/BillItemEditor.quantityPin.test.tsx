/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const mockAdjustBillItem = jest.fn();
const mockToastError = jest.fn();

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: {
    success: jest.fn(),
    error: (...a: unknown[]) => mockToastError(...a),
  },
}));
jest.mock("@/api/bills", () => ({
  adjustBillItem: (...a: unknown[]) => mockAdjustBillItem(...a),
}));
jest.mock("@/api/business", () => ({
  getMenu: jest.fn().mockResolvedValue({ categories: [] }),
}));
jest.mock("../ItemCustomizer", () => ({ ItemCustomizer: () => null }));

let mockStaff: { isStaff: boolean; permissions: string[] };
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));

import { BillItemEditor } from "../BillItemEditor";
import { ManagerPinProvider } from "../managerPin";

// What RequireManagerPIN answers to staff who have a PIN and sent none.
const pinRequired = {
  response: {
    status: 403,
    data: { code: "pin_required", error: "Manager PIN required" },
  },
};

const renderEditor = (onItemsChanged: () => void) =>
  render(
    <ManagerPinProvider>
      <BillItemEditor
        billId={99}
        businessId={42}
        currentItems={
          [
            {
              id: "item-1",
              name: "Burger",
              price: 10,
              quantity: 2,
              subtotal: 20,
              item_type: "menu_item",
            },
          ] as never
        }
        onItemsChanged={onItemsChanged}
        tString={(key) => key}
      />
    </ManagerPinProvider>,
  );

beforeEach(() => {
  mockStaff = { isStaff: false, permissions: [] };
  jest.clearAllMocks();
  mockAdjustBillItem.mockReset().mockRejectedValueOnce(pinRequired);
});

it("asks for the PIN and sends the quantity change again with it", async () => {
  mockAdjustBillItem.mockResolvedValueOnce({});
  const onItemsChanged = jest.fn();
  renderEditor(onItemsChanged);

  fireEvent.click(
    await screen.findByRole("button", {
      name: "editItems.decreaseQuantityAria",
    }),
  );
  await screen.findByText("editItems.quantityPinTitle");
  for (const key of ["4", "3", "2", "1"]) fireEvent.keyDown(window, { key });
  fireEvent.keyDown(window, { key: "Enter" });

  await waitFor(() => expect(onItemsChanged).toHaveBeenCalledTimes(1));
  expect(mockAdjustBillItem).toHaveBeenLastCalledWith(
    99,
    "item-1",
    { quantity: 1 },
    { pin: "4321" },
  );
  expect(mockToastError).not.toHaveBeenCalled();
});

it("stays quiet when the PIN prompt is cancelled", async () => {
  const onItemsChanged = jest.fn();
  renderEditor(onItemsChanged);

  const button = await screen.findByRole("button", {
    name: "editItems.decreaseQuantityAria",
  });
  fireEvent.click(button);
  await screen.findByText("editItems.quantityPinTitle");
  fireEvent.keyDown(window, { key: "Escape" });

  await waitFor(() => expect(button).toBeEnabled());
  expect(mockAdjustBillItem).toHaveBeenCalledTimes(1);
  expect(mockToastError).not.toHaveBeenCalled();
  expect(onItemsChanged).not.toHaveBeenCalled();
});

describe("an offer line", () => {
  const show = () =>
    render(
      <ManagerPinProvider>
        <BillItemEditor
          billId={99}
          businessId={42}
          currentItems={
            [
              { id: "p", name: "Promo", price: -2, quantity: 1, subtotal: -2, item_type: "discount" },
            ] as never
          }
          onItemsChanged={jest.fn()}
          tString={(key) => key}
        />
      </ManagerPinProvider>,
    );

  it("can be voided by the owner", async () => {
    show();
    expect(
      await screen.findByRole("button", { name: "editItems.voidItem: Promo" }),
    ).toBeInTheDocument();
  });

  it("sends a waiter to a manager", async () => {
    mockStaff = { isStaff: true, permissions: ["bills:items"] };
    show();
    const hint = await screen.findByText("editItems.askManager");
    // Below the name, where it can wrap: the amount's column cannot shrink.
    expect(hint.closest(".shrink-0")).toBeNull();
    expect(hint.parentElement).toHaveTextContent("Promo");
    expect(
      screen.queryByRole("button", { name: "editItems.voidItem: Promo" }),
    ).toBeNull();
  });
});
