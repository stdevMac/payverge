/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";
import apiErrors from "@/i18n/locales/en/apiErrors.json";
import { reductionRefusedOr } from "@/utils/localizedError";

const mockAdjust = jest.fn().mockResolvedValue({});
jest.mock("../../api/bills", () => ({
  addBillItem: jest.fn(),
  adjustBillItem: (...args: unknown[]) => mockAdjust(...args),
}));
jest.mock("../../api/business", () => ({
  ...jest.requireActual("../../api/business"),
  getMenu: jest.fn().mockResolvedValue({ categories: "[]" }),
}));
let mockWithPin = (run: (pin?: string) => unknown): unknown => run();
jest.mock("./managerPin", () => ({
  isPinEntryCancelled: (error: Error) =>
    error.message === "PIN entry cancelled",
  useWithManagerPin: () => ({
    withManagerPin: (run: (pin?: string) => unknown) => mockWithPin(run),
  }),
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("./ItemCustomizer", () => ({
  ItemCustomizer: ({
    item,
    onAddToCart,
  }: {
    item: { options: unknown[] };
    onAddToCart: (...args: unknown[]) => void;
  }) => (
    <button type="button" onClick={() => onAddToCart(item, 2, item.options, "")}>
      customize now
    </button>
  ),
}));

let mockStaffContext: Record<string, unknown> = {
  isStaff: false,
  permissions: [],
};
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaffContext,
}));

import { BillItemEditor } from "./BillItemEditor";
import { addBillItem, type BillItem } from "../../api/bills";
import { getMenu } from "../../api/business";

const menuWithOptions = JSON.stringify([
  {
    name: "Mains",
    items: [
      {
        id: "item-1",
        name: "Burger",
        price: 10,
        is_available: true,
        options: [
          { id: "cheese", name: "Cheese", price_change: 2, is_required: false },
        ],
      },
    ],
  },
]);

const line = (extra: Partial<BillItem>) =>
  ({
    id: "line-1",
    name: "Milanesa",
    price: 10,
    quantity: 2,
    subtotal: 20,
    options: [],
    ...extra,
  }) as unknown as BillItem;

const renderEditor = async (item: BillItem, waitingOrderIds?: number[]) => {
  render(
    <BillItemEditor
      billId={1}
      businessId={1}
      currentItems={[item]}
      onItemsChanged={jest.fn()}
      tString={(key) => key}
      waitingOrderIds={waitingOrderIds}
    />,
  );
  await screen.findAllByText("Milanesa");
};

describe("BillItemEditor quantity buttons", () => {
  beforeEach(() => mockAdjust.mockClear());

  it.each([{ order_id: 7 }, { orderId: 7 }])(
    "does not raise the quantity of a dish from an order (%o)",
    async (link) => {
      await renderEditor(line(link));
      expect(
        screen.getByRole("button", {
          name: "editItems.increaseQuantityOrderedAria",
        }),
      ).toBeDisabled();
      expect(
        screen.getByRole("button", { name: "editItems.decreaseQuantityAria" }),
      ).toBeEnabled();
    },
  );

  it("raises the quantity of a dish whose order still waits", async () => {
    await renderEditor(line({ order_id: 7 }), [7]);
    fireEvent.click(
      screen.getByRole("button", { name: "editItems.increaseQuantityAria" }),
    );
    await waitFor(() => expect(mockAdjust).toHaveBeenCalled());
  });

  it("still raises the quantity of a line added straight to the bill", async () => {
    await renderEditor(line({}));
    fireEvent.click(
      screen.getByRole("button", { name: "editItems.increaseQuantityAria" }),
    );
    await waitFor(() => expect(mockAdjust).toHaveBeenCalled());
  });
});

describe("BillItemEditor quantity PIN", () => {
  beforeEach(() => {
    mockAdjust.mockClear();
    (toast.error as jest.Mock).mockClear();
  });
  afterEach(() => {
    mockWithPin = (run) => run();
  });

  it("asks for the manager PIN the backend requires", async () => {
    mockWithPin = (run) => run("4321");
    await renderEditor(line({}));
    fireEvent.click(
      screen.getByRole("button", { name: "editItems.decreaseQuantityAria" }),
    );
    await waitFor(() =>
      expect(mockAdjust).toHaveBeenCalledWith(
        1,
        "line-1",
        { quantity: 1 },
        { pin: "4321" },
      ),
    );
  });

  it("stays quiet when the PIN prompt is cancelled", async () => {
    mockWithPin = () => Promise.reject(new Error("PIN entry cancelled"));
    await renderEditor(line({}));
    const button = screen.getByRole("button", {
      name: "editItems.decreaseQuantityAria",
    });
    await act(async () => {
      fireEvent.click(button);
    });
    expect(toast.error).not.toHaveBeenCalled();
  });
});

describe("BillItemEditor menu", () => {
  it("says the menu failed to load and retries", async () => {
    (getMenu as jest.Mock)
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ categories: menuWithOptions });
    await renderEditor(line({}));
    expect(
      await screen.findByText("editItems.menuLoadFailed"),
    ).toBeInTheDocument();
    expect(screen.queryByText("editItems.noMenuItems")).toBeNull();
    fireEvent.click(screen.getByText("emptyState.listLoadRetry"));
    expect(await screen.findByText("Burger")).toBeInTheDocument();
  });

  it("sends the dish price and the full options, which the backend adds up", async () => {
    (getMenu as jest.Mock).mockResolvedValueOnce({ categories: menuWithOptions });
    await renderEditor(line({}));
    await screen.findByText("Burger");
    fireEvent.click(screen.getByText("editItems.customizeItem"));
    fireEvent.click(await screen.findByText("customize now"));
    await waitFor(() =>
      expect(addBillItem).toHaveBeenCalledWith(
        1,
        expect.objectContaining({
          price: 10,
          quantity: 2,
          options: [
            { id: "cheese", name: "Cheese", price_change: 2, is_required: false },
          ],
        }),
        { pin: undefined },
      ),
    );
  });

  it("says what to do when the menu price went up in the meantime", async () => {
    (getMenu as jest.Mock).mockResolvedValueOnce({ categories: menuWithOptions });
    (addBillItem as jest.Mock).mockRejectedValueOnce(
      Object.assign(new Error("403"), {
        response: { status: 403, data: { code: "manager_required" } },
      }),
    );
    await renderEditor(line({}));
    await screen.findByText("Burger");
    fireEvent.click(screen.getByText("editItems.customizeItem"));
    fireEvent.click(await screen.findByText("customize now"));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("editItems.itemAddNeedsManager"),
    );
  });

  it("shows what an option adds to the price", async () => {
    await renderEditor(
      line({
        options: [
          { id: "cheese", name: "Cheese", price_change: 2, is_required: false },
        ] as BillItem["options"],
      }),
    );
    expect(screen.getByText(/Cheese \(\$2\.00\)/)).toBeInTheDocument();
  });
});

describe("reductionRefusedOr", () => {
  it.each(["manager_required", "online_checkout_in_progress", "delivery_moved"])(
    "says why the server refused: %s",
    (code) => {
      const refusal = { response: { status: 409, data: { code } } };
      const shown = reductionRefusedOr(refusal, "en", "It failed.");
      expect(shown).toBe((apiErrors as Record<string, string>)[code]);
      expect(reductionRefusedOr(new Error("x"), "en", "It failed.")).toBe(
        "It failed.",
      );
    },
  );
});

describe("BillItemEditor for a waiter", () => {
  beforeEach(() => {
    mockStaffContext = {
      isStaff: true,
      permissions: ["bills:items", "bills:payment"],
    };
  });
  afterEach(() => {
    mockStaffContext = { isStaff: false, permissions: [] };
  });

  it("names the manager instead of offering a removal the server refuses", async () => {
    await renderEditor(line({ order_id: 7 }));
    expect(screen.getByText("editItems.askManager")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "editItems.voidItem" }),
    ).toBeNull();
    expect(
      screen.getByRole("button", { name: "editItems.decreaseQuantityAria" }),
    ).toBeDisabled();
  });

  it("still removes a dish whose order waits for approval", async () => {
    await renderEditor(line({ order_id: 7 }), [7]);
    expect(
      screen.getByRole("button", { name: "editItems.voidItem" }),
    ).toBeInTheDocument();
  });
});

describe("BillItemEditor discounts", () => {
  const show = (orderNumbers?: Record<string, string>) =>
    render(
      <BillItemEditor
        billId={1}
        businessId={1}
        currentItems={[line({ item_type: "discount", name: "Lunch", order_id: 1834 })]}
        onItemsChanged={jest.fn()}
        tString={(key) =>
          key === "discountOrderAttribution" ? "From order #{orderId}" : key
        }
        orderNumbers={orderNumbers}
      />,
    );

  it("names the order by its number and never by the id of the row", async () => {
    const named = show({ "1834": "12" });
    expect(await screen.findByText("From order #12")).toBeInTheDocument();
    named.unmount();
    show();
    expect(await screen.findByText("Lunch")).toBeInTheDocument();
    expect(document.body.textContent).not.toContain("1834");
  });
});
