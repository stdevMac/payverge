/** @jest-environment jsdom */
import React from "react";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { ManagerPinProvider } from "../../managerPin";
import DispatchConsole from "../DispatchConsole";
import * as deliveryApiModule from "@/api/delivery";
import type { DeliveryOrder } from "@/api/delivery";
import type { Dollars } from "@/types/money";

jest.mock("@/api/delivery", () => ({
  ...jest.requireActual("@/api/delivery"),
  deliveryApi: {
    getBusinessDeliveries: jest.fn(),
    getAvailableDrivers: jest.fn(),
    getDeliveryOrder: jest.fn(),
    updateDeliveryOrderStatus: jest.fn(),
    assignDriver: jest.fn(),
    cancelDeliveryOrder: jest.fn(),
    claimDeliveryOrder: jest.fn(),
    releaseDeliveryOrder: jest.fn(),
  },
}));

jest.mock("../useDeliveryQueries", () => ({
  useDeliveryBusiness: () => ({
    data: { default_currency: "USD", timezone: "UTC" },
    isLoading: false,
  }),
}));

let mockStaff: { id: number; role: string } | null = null;
let mockPermissions: string[] = [];
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ staffData: mockStaff }),
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    isStaff: mockStaff !== null,
    isManager: mockStaff?.role === "manager",
    permissions: mockPermissions,
  }),
}));

jest.mock("@/contexts/ToastContext", () => {
  const showSuccess = jest.fn();
  const showError = jest.fn();
  return {
    useToast: () => ({ showSuccess, showError }),
    __toastFns: { showSuccess, showError },
  };
});

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: () => ({ retriesExhausted: false, reconnect: jest.fn() }),
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: Object.assign(jest.fn(), { success: jest.fn(), error: jest.fn() }),
}));

jest.mock("@nextui-org/react", () => {
  const React = jest.requireActual("react");
  const MockClose = React.createContext(undefined);
  return {
    Button: ({
      children,
      onPress,
      isLoading,
      isDisabled,
      "aria-label": ariaLabel,
      startContent: _startContent,
      ...rest
    }: {
      children?: React.ReactNode;
      onPress?: () => void;
      isLoading?: boolean;
      isDisabled?: boolean;
      "aria-label"?: string;
      startContent?: React.ReactNode;
    }) => (
      <button
        type="button"
        onClick={onPress}
        disabled={isDisabled || isLoading}
        aria-label={ariaLabel}
        {...rest}
      >
        {children}
      </button>
    ),
    Chip: ({ children }: { children?: React.ReactNode }) => (
      <span>{children}</span>
    ),
    Skeleton: () => <div data-testid="skeleton" />,
    Textarea: ({
      label,
      value,
      onValueChange,
    }: {
      label?: string;
      value?: string;
      onValueChange?: (next: string) => void;
    }) => (
      <textarea
        aria-label={label}
        value={value ?? ""}
        onChange={(event) => onValueChange?.(event.target.value)}
      />
    ),
    Modal: ({
      isOpen,
      onClose,
      onOpenChange,
      children,
    }: {
      isOpen?: boolean;
      onClose?: () => void;
      onOpenChange?: () => void;
      children?: React.ReactNode;
    }) =>
      isOpen ? (
        <MockClose.Provider value={onClose ?? onOpenChange}>
          <div data-testid="modal">{children}</div>
        </MockClose.Provider>
      ) : null,
    ModalContent: function ModalContent({
      children,
    }: {
      children?: React.ReactNode | ((onClose: () => void) => React.ReactNode);
    }) {
      const close = React.useContext(MockClose) ?? (() => {});
      return (
        <div>{typeof children === "function" ? children(close) : children}</div>
      );
    },
    ModalHeader: ({ children }: { children?: React.ReactNode }) => (
      <div>{children}</div>
    ),
    ModalBody: ({ children }: { children?: React.ReactNode }) => (
      <div>{children}</div>
    ),
    ModalFooter: ({ children }: { children?: React.ReactNode }) => (
      <div>{children}</div>
    ),
    Spinner: () => <div data-testid="spinner" />,
    Drawer: ({
      isOpen,
      children,
    }: {
      isOpen?: boolean;
      children?: React.ReactNode;
    }) => (isOpen ? <div data-testid="drawer">{children}</div> : null),
    DrawerContent: ({
      children,
    }: {
      children?: React.ReactNode | ((onClose: () => void) => React.ReactNode);
    }) => (
      <div>
        {typeof children === "function" ? children(() => {}) : children}
      </div>
    ),
    DrawerBody: ({ children }: { children?: React.ReactNode }) => (
      <div>{children}</div>
    ),
  };
});

const api = deliveryApiModule.deliveryApi as jest.Mocked<
  typeof deliveryApiModule.deliveryApi
>;
const T = "deliverySettings.dispatch.";

function order(extra: Partial<DeliveryOrder> = {}): DeliveryOrder {
  return {
    id: 11,
    business_id: 1,
    delivery_number: "DEL-011",
    delivery_type: "in_house",
    status: "preparing",
    customer_name: "Ana Diaz",
    customer_phone: "555-0011",
    delivery_address: { street: "1 Main St", city: "Austin", country: "US" },
    delivery_fee: 4 as Dollars,
    contactless_delivery: false,
    leave_at_door: false,
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
    ...extra,
  } as DeliveryOrder;
}

function show(extra: Partial<DeliveryOrder> = {}) {
  api.getBusinessDeliveries.mockImplementation(
    async (_id, params) =>
      ({
        deliveries: String(params?.status).includes("delivered")
          ? []
          : [order(extra)],
        total: 1,
        has_more: false,
      }) as never,
  );
  render(<DispatchConsole businessId={1} />, { wrapper: ManagerPinProvider });
}

beforeEach(() => {
  jest.clearAllMocks();
  mockStaff = null;
  mockPermissions = [];
  api.getAvailableDrivers.mockResolvedValue([]);
  api.claimDeliveryOrder.mockResolvedValue({} as never);
  api.releaseDeliveryOrder.mockResolvedValue({} as never);
  api.updateDeliveryOrderStatus.mockResolvedValue({} as never);
});

const press = async (name: string) =>
  fireEvent.click(await screen.findByText(T + name));

describe("cancelling a delivery", () => {
  it("sends a waiter to a manager once the kitchen has the order", async () => {
    mockStaff = { id: 5, role: "server" };
    show();
    expect(
      await screen.findByText(T + "cancel.askManager"),
    ).toBeInTheDocument();
    expect(screen.queryByText(T + "actions.cancel")).toBeNull();
  });

  it.each([
    ["the owner", null, [], {}],
    ["a manager", { id: 5, role: "manager" }, [], {}],
    ["staff who may refund", { id: 5, role: "server" }, ["bills:refund"], {}],
    [
      "a waiter while it waits",
      { id: 5, role: "server" },
      [],
      { status: "pending" },
    ],
    [
      "a cook while nothing is paid",
      { id: 5, role: "kitchen" },
      ["orders:kitchen"],
      { total: 20, amount_due: 20, paid_amount: 0 },
    ],
    [
      "a cook after all of it was refunded",
      { id: 5, role: "kitchen" },
      ["orders:kitchen"],
      { total: 20, amount_due: 0, paid_amount: 0 },
    ],
  ])("is offered to %s", async (_who, staff, perms, extra) => {
    mockStaff = staff;
    mockPermissions = perms;
    show(extra as Partial<DeliveryOrder>);
    expect(await screen.findByText(T + "actions.cancel")).toBeInTheDocument();
    expect(screen.queryByText(T + "cancel.askManager")).toBeNull();
  });

  it.each([
    ["a cook", "kitchen", ["orders:kitchen"], "preparing"],
    ["a waiter while it waits", "server", [], "pending"],
  ] as const)("is not offered to %s once money is paid", async (_who, role, perms, status) => {
    mockStaff = { id: 5, role };
    mockPermissions = [...perms];
    show({
      status,
      total: 20 as Dollars,
      amount_due: 5 as Dollars,
      paid_amount: 15 as Dollars,
    });
    expect(
      await screen.findByText(T + "cancel.askManager"),
    ).toBeInTheDocument();
  });

  it("claims the order before it asks for the reason", async () => {
    show();
    await press("actions.cancel");
    expect(await screen.findByText(T + "cancel.title")).toBeInTheDocument();
    expect(api.claimDeliveryOrder).toHaveBeenCalledWith(1, 11, {});
    // Going back gives the order free again.
    fireEvent.click(screen.getByText(T + "cancel.back"));
    await waitFor(() =>
      expect(api.releaseDeliveryOrder).toHaveBeenCalledWith(1, 11),
    );
  });

  it("shows that the food arrived in the meantime instead of a general error", async () => {
    api.cancelDeliveryOrder.mockRejectedValue({
      response: { status: 409, data: { code: "delivery_closed", error: "x" } },
    });
    show();
    await press("actions.cancel");
    await screen.findByText(T + "cancel.title");
    fireEvent.change(
      within(screen.getByTestId("modal")).getByRole("textbox"),
      { target: { value: "guest called" } },
    );
    const loads = api.getBusinessDeliveries.mock.calls.length;
    await press("cancel.confirm");
    const { __toastFns } = jest.requireMock("@/contexts/ToastContext");
    await waitFor(() =>
      expect(__toastFns.showError).toHaveBeenCalledWith(
        T + "toasts.alreadyClosed",
      ),
    );
    await waitFor(() =>
      expect(screen.queryByText(T + "cancel.title")).toBeNull(),
    );
    expect(api.getBusinessDeliveries.mock.calls.length).toBeGreaterThan(loads);
  });

  it("keeps an own claim when the window is left", async () => {
    show({ claimed_by_role: "owner", claimed_at: new Date().toISOString() });
    await press("actions.cancel");
    fireEvent.click(await screen.findByText(T + "cancel.back"));
    expect(api.releaseDeliveryOrder).not.toHaveBeenCalled();
  });

  it("does not ask for a reason when someone else holds the order", async () => {
    mockStaff = { id: 5, role: "server" };
    api.claimDeliveryOrder.mockRejectedValue({
      response: {
        status: 409,
        data: { code: "claim_held", claimed_by_name: "Leo" },
      },
    });
    show({ status: "pending" });
    await press("actions.cancel");
    const { __toastFns } = jest.requireMock("@/contexts/ToastContext");
    await waitFor(() => expect(__toastFns.showError).toHaveBeenCalled());
    expect(screen.queryByText(T + "cancel.title")).toBeNull();
  });

  it("opens the window after a manager took the order over", async () => {
    api.claimDeliveryOrder.mockRejectedValueOnce({
      response: {
        status: 409,
        data: { code: "claim_steal_required", claimed_by_name: "Leo" },
      },
    });
    show();
    await press("actions.cancel");
    fireEvent.click(
      await screen.findByText(T + "claim.steal", { selector: "button" }),
    );
    expect(await screen.findByText(T + "cancel.title")).toBeInTheDocument();
    expect(api.claimDeliveryOrder).toHaveBeenLastCalledWith(1, 11, {
      steal: true,
    });
  });

  it.each([
    ["online", true],
    ["cash_on_delivery", false],
  ] as const)("mentions an online payment for %s: %s", async (mode, shown) => {
    show({ payment_mode_stored: mode });
    await press("actions.cancel");
    await screen.findByText(T + "cancel.title");
    expect(!!screen.queryByText(T + "cancelPaidWarning")).toBe(shown);
  });
});

describe("marking a delivery as failed", () => {
  it("asks a manager for the PIN and goes on with it", async () => {
    api.updateDeliveryOrderStatus.mockRejectedValueOnce(
      Object.assign(new Error("403"), {
        response: { status: 403, data: { code: "pin_required" } },
      }),
    );
    mockStaff = { id: 5, role: "manager" };
    show({ status: "in_transit", driver_id: 8 });
    fireEvent.click(await screen.findByTestId("dispatch-fail-btn"));
    await screen.findByText(T + "fail.title");
    fireEvent.click(screen.getByTestId("modal").querySelectorAll("button")[1]);
    await screen.findByText("managerPin.title");
    for (const key of ["4", "8", "2", "9", "Enter"]) {
      fireEvent.keyDown(window, { key });
    }
    await waitFor(() =>
      expect(api.updateDeliveryOrderStatus).toHaveBeenLastCalledWith(
        1,
        11,
        "failed",
        "4829",
      ),
    );
  });

  it("is offered once the food left, and asks first", async () => {
    show({ status: "in_transit", driver_id: 8 });
    fireEvent.click(await screen.findByTestId("dispatch-fail-btn"));
    expect(await screen.findByText(T + "fail.title")).toBeInTheDocument();
    expect(api.updateDeliveryOrderStatus).not.toHaveBeenCalled();
    const modal = screen.getByTestId("modal");
    fireEvent.click(modal.querySelectorAll("button")[1]);
    await waitFor(() =>
      expect(api.updateDeliveryOrderStatus).toHaveBeenCalledWith(
        1,
        11,
        "failed",
        undefined,
      ),
    );
  });

  it("is not offered in the kitchen", async () => {
    show();
    await screen.findByText(T + "actions.cancel");
    expect(screen.queryByTestId("dispatch-fail-btn")).toBeNull();
  });

  it("is not offered to a waiter", async () => {
    mockStaff = { id: 5, role: "server" };
    show({ status: "in_transit", driver_id: 8 });
    await screen.findByText(T + "cancel.askManager");
    expect(screen.queryByTestId("dispatch-fail-btn")).toBeNull();
  });
});

describe("moving a delivery on while the kitchen still cooks", () => {
  it("asks first and does nothing on back", async () => {
    show({ kitchen_status: "in_kitchen" });
    await press("actions.advance");
    expect(
      await screen.findByText(T + "kitchenOpen.title"),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByText(T + "cancel.back"));
    await waitFor(() =>
      expect(screen.queryByText(T + "kitchenOpen.title")).toBeNull(),
    );
    expect(api.updateDeliveryOrderStatus).not.toHaveBeenCalled();
  });

  it("moves on when confirmed", async () => {
    show({ kitchen_status: "approved" });
    await press("actions.advance");
    await press("kitchenOpen.confirm");
    await waitFor(() =>
      expect(api.updateDeliveryOrderStatus).toHaveBeenCalledWith(
        1,
        11,
        "ready",
      ),
    );
  });

  it("does not ask when the kitchen is done", async () => {
    show({ kitchen_status: "ready" });
    await press("actions.advance");
    await waitFor(() =>
      expect(api.updateDeliveryOrderStatus).toHaveBeenCalledWith(
        1,
        11,
        "ready",
      ),
    );
  });
});

describe("a delivery that is already paid", () => {
  const paid = {
    bill_id: 70,
    total: 20 as Dollars,
    amount_due: 0 as Dollars,
    paid_amount: 20 as Dollars,
  };

  it("says so before cancelling, and afterwards what is due", async () => {
    api.cancelDeliveryOrder.mockResolvedValue({ refund_due: 20 as Dollars });
    show(paid);
    await press("actions.cancel");
    expect(await screen.findByTestId("paid-cancel-notice")).toBeInTheDocument();
    const modal = screen.getByTestId("modal");
    fireEvent.change(modal.querySelector("textarea")!, {
      target: { value: "no driver" },
    });
    fireEvent.click(screen.getByText(T + "cancel.confirm"));
    const toast = jest.requireMock("react-hot-toast").default;
    await waitFor(() =>
      expect(toast).toHaveBeenCalledWith(
        expect.stringMatching(/cancelRefund\.due/),
        // A second cancel on the bill replaces the amount on screen.
        expect.objectContaining({ id: "refund-due-70" }),
      ),
    );
  });

  it("does not call a refunded order paid", async () => {
    show({ ...paid, paid_amount: 0 as Dollars });
    await press("actions.cancel");
    await screen.findByText(T + "cancel.title");
    expect(screen.queryByTestId("paid-cancel-notice")).toBeNull();
  });

  it("says so before it is marked as failed", async () => {
    api.updateDeliveryOrderStatus.mockResolvedValue({
      refund_due: 20 as Dollars,
    });
    show({ ...paid, status: "in_transit", driver_id: 8 });
    fireEvent.click(await screen.findByTestId("dispatch-fail-btn"));
    expect(await screen.findByText(/cancelRefund\.paid/)).toBeInTheDocument();
  });

  it("claims nothing about an online order that is known to be unpaid", async () => {
    show({
      payment_mode_stored: "online",
      total: 20 as Dollars,
      amount_due: 20 as Dollars,
      paid_amount: 0 as Dollars,
    });
    await press("actions.cancel");
    await screen.findByText(T + "cancel.title");
    expect(screen.queryByText(T + "cancelPaidWarning")).toBeNull();
    expect(screen.queryByTestId("paid-cancel-notice")).toBeNull();
  });
});

describe("moving a delivery on", () => {
  const advance = async () =>
    fireEvent.click(
      await screen.findByRole("button", { name: /actions\.advance order/ }),
    );

  it("claims it first, so nobody is told to claim it", async () => {
    show({ status: "picked_up", driver_id: 8 });
    await advance();
    await waitFor(() => expect(api.updateDeliveryOrderStatus).toHaveBeenCalled());
    expect(api.claimDeliveryOrder).toHaveBeenCalledWith(1, 11, {});
    expect(api.claimDeliveryOrder.mock.invocationCallOrder[0]).toBeLessThan(
      api.updateDeliveryOrderStatus.mock.invocationCallOrder[0],
    );
  });

  it("asks a manager before it takes the order from a colleague", async () => {
    api.claimDeliveryOrder.mockRejectedValueOnce({
      response: {
        status: 409,
        data: { code: "claim_steal_required", claimed_by_name: "Leo" },
      },
    });
    show({ status: "picked_up", driver_id: 8 });
    await advance();
    fireEvent.click(
      await screen.findByText(T + "claim.steal", { selector: "button" }),
    );
    await waitFor(() => expect(api.updateDeliveryOrderStatus).toHaveBeenCalled());
    expect(api.claimDeliveryOrder).toHaveBeenLastCalledWith(1, 11, {
      steal: true,
    });
  });

  it("changes nothing without the claim", async () => {
    mockStaff = { id: 5, role: "server" };
    api.claimDeliveryOrder.mockRejectedValue({
      response: {
        status: 409,
        data: { code: "claim_held", claimed_by_name: "Leo" },
      },
    });
    show({ status: "picked_up", driver_id: 8 });
    await advance();
    const { __toastFns } = jest.requireMock("@/contexts/ToastContext");
    await waitFor(() => expect(__toastFns.showError).toHaveBeenCalled());
    expect(api.updateDeliveryOrderStatus).not.toHaveBeenCalled();
  });
});
