/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
import OrderDetailDrawer from "../OrderDetailDrawer";
import * as deliveryApiModule from "@/api/delivery";

jest.mock("@/api/delivery", () => ({
  ...jest.requireActual("@/api/delivery"),
  deliveryApi: {
    getDeliveryOrder: jest.fn(),
    patchDeliveryOrder: jest.fn(),
  },
}));

jest.mock("framer-motion", () => ({
  useReducedMotion: () => true,
}));

jest.mock("@nextui-org/react", () => ({
  Button: ({ children, onPress, isLoading, isDisabled, ...rest }: any) => (
    <button
      type="button"
      onClick={onPress}
      disabled={isDisabled || isLoading}
      {...rest}
    >
      {children}
    </button>
  ),
  Input: ({ label }: any) => <input aria-label={label} />,
  Textarea: ({ label }: any) => <textarea aria-label={label} />,
  Chip: ({ children }: any) => <span>{children}</span>,
  Spinner: () => <div data-testid="spinner" />,
  Drawer: ({ isOpen, children }: any) =>
    isOpen ? <div data-testid="drawer-root">{children}</div> : null,
  DrawerContent: ({ children, ...rest }: any) => (
    <div {...rest}>
      {typeof children === "function" ? children(() => {}) : children}
    </div>
  ),
  DrawerBody: ({ children }: any) => <div>{children}</div>,
}));

jest.mock("../DriverAssignment", () => ({
  DriverAssignment: ({ onAssign }: any) => (
    <button
      type="button"
      data-testid="driver-assignment"
      onClick={() => onAssign(8)}
    />
  ),
}));

const mockApi = deliveryApiModule.deliveryApi as jest.Mocked<
  typeof deliveryApiModule.deliveryApi
>;

const detailOrder = {
  id: 42,
  business_id: 1,
  bill_id: 99,
  bill_display_number: 7,
  delivery_number: "DEL-042",
  delivery_type: "in_house",
  status: "preparing" as const,
  customer_name: "Dana Guest",
  customer_phone: "555-4242",
  delivery_address: {
    street: "42 Maple St",
    apartment: "3B",
    city: "Austin",
    country: "US",
  },
  delivery_fee: 4.5,
  driver_tip: 2,
  payment_mode_stored: "cash_on_delivery" as const,
  delivery_instructions: "Ring twice",
  contactless_delivery: true,
  leave_at_door: false,
  created_at: "2026-07-06T12:00:00Z",
  updated_at: "2026-07-06T12:30:00Z",
  status_history: [
    {
      id: 1,
      delivery_order_id: 42,
      status: "pending" as const,
      notes: "Order created",
      changed_by: "system",
      created_at: "2026-07-06T12:00:00Z",
    },
    {
      id: 2,
      delivery_order_id: 42,
      status: "preparing" as const,
      notes: "Status changed",
      changed_by: "operator",
      created_at: "2026-07-06T12:10:00Z",
    },
  ],
};

const tString = (key: string, vars?: Record<string, string>) => {
  if (!vars) return key;
  return Object.entries(vars).reduce(
    (acc, [k, v]) => acc.replace(`{${k}}`, v),
    key,
  );
};

describe("OrderDetailDrawer", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockApi.getDeliveryOrder.mockResolvedValue(detailOrder as any);
  });

  it("shows names instead of stored ids, and the cash to collect", async () => {
    mockApi.getDeliveryOrder.mockResolvedValue({
      ...detailOrder,
      total: 31.5,
      amount_due: 21.5,
      status_history: [
        { ...detailOrder.status_history[0], changed_by: "staff:13", changed_by_name: "Ana" },
        { ...detailOrder.status_history[1], changed_by: "owner:4" },
      ],
    } as any);
    render(
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={jest.fn()}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={(key, vars) =>
          key === "dispatch.detail.toCollect" ? `collect ${vars?.amount}` : key
        }
        currency="USD"
      />,
    );
    const timeline = await screen.findByTestId("delivery-order-detail-timeline");
    expect(timeline).toHaveTextContent("Ana");
    expect(timeline).not.toHaveTextContent(/staff:|owner:/);
    const total = screen.getByTestId("delivery-order-detail-total");
    expect(total).toHaveTextContent("$31.50");
    expect(total).toHaveTextContent("collect $21.50");
  });

  it("loads getDeliveryOrder and renders customer, address, tip, bill link, timeline", async () => {
    render(
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={jest.fn()}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={(key, vars) =>
          vars?.id ? `${key} #${vars.id}` : tString(key, vars)
        }
        currency="USD"
      />,
    );

    await waitFor(() =>
      expect(mockApi.getDeliveryOrder).toHaveBeenCalledWith(1, 42),
    );

    expect(await screen.findByText("Dana Guest")).toBeInTheDocument();
    expect(screen.getByTestId("delivery-order-detail-phone")).toHaveAttribute(
      "href",
      "tel:555-4242",
    );
    expect(screen.getByText(/42 Maple St/)).toBeInTheDocument();
    // Apartment appears in the formatted address and the dedicated Apt line.
    expect(screen.getAllByText(/3B/).length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("Ring twice")).toBeInTheDocument();
    expect(screen.getByText("dispatch.detail.contactless")).toBeInTheDocument();
    // Operator dashboard deep-link shape (see Kitchen.tsx) — /business/:id
    // WITHOUT /dashboard lands on the guest-facing page.
    expect(screen.getByTestId("delivery-order-detail-bill-link")).toHaveAttribute(
      "href",
      "/business/1/dashboard?tab=bills&billId=99",
    );
    expect(
      screen.getByTestId("delivery-order-detail-bill-link"),
    ).toHaveTextContent("dispatch.detail.viewBill #7");
    expect(
      screen.getByTestId("delivery-order-detail-timeline"),
    ).toBeInTheDocument();
    expect(screen.getByTestId("delivery-order-detail-advance")).toBeInTheDocument();
    expect(screen.getByTestId("delivery-order-detail-cancel")).toBeInTheDocument();
  });

  it.each([
    ["pending", false],
    ["confirmed", false],
    ["preparing", true],
    ["ready", true],
  ])("offers driver assignment for %s: %s", async (status, offered) => {
    mockApi.getDeliveryOrder.mockResolvedValue({
      ...detailOrder,
      status,
    } as any);
    render(
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={jest.fn()}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={tString}
      />,
    );
    await screen.findByText("Dana Guest");
    expect(screen.queryAllByTestId("driver-assignment")).toHaveLength(
      offered ? 1 : 0,
    );
    expect(
      screen.queryAllByText("dispatch.card.awaitingAcceptance"),
    ).toHaveLength(status === "pending" ? 1 : 0);
  });

  it.each(["assigned", "picked_up", "in_transit", "nearby"])(
    "changes the driver of an order that is %s",
    async (status) => {
      mockApi.getDeliveryOrder.mockResolvedValue({
        ...detailOrder,
        status,
        driver: { id: 7, name: "Old Driver" },
      } as any);
      const onAssignDriver = jest.fn().mockResolvedValue(undefined);
      render(
        <OrderDetailDrawer
          businessId={1}
          orderId={42}
          isOpen
          onClose={jest.fn()}
          drivers={[]}
          onAdvance={jest.fn()}
          onAssignDriver={onAssignDriver}
          onCancel={jest.fn()}
          tString={tString}
        />,
      );
      const change = await screen.findByTestId(
        "delivery-order-detail-change-driver",
      );
      expect(screen.queryByTestId("driver-assignment")).not.toBeInTheDocument();
      fireEvent.click(change);
      fireEvent.click(screen.getByTestId("driver-assignment"));
      await waitFor(() =>
        expect(onAssignDriver).toHaveBeenCalledWith(42, 8, 7),
      );
      expect(
        await screen.findByTestId("delivery-order-detail-change-driver"),
      ).toBeInTheDocument();
    },
  );

  it("does not offer to change the driver of a finished order", async () => {
    mockApi.getDeliveryOrder.mockResolvedValue({
      ...detailOrder,
      status: "delivered",
      driver: { id: 7, name: "Old Driver" },
    } as any);
    render(
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={jest.fn()}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={tString}
      />,
    );
    await screen.findByText("Dana Guest");
    expect(
      screen.queryByTestId("delivery-order-detail-change-driver"),
    ).not.toBeInTheDocument();
  });

  it("does not fetch when closed", () => {
    render(
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen={false}
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={jest.fn()}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={tString}
      />,
    );
    expect(mockApi.getDeliveryOrder).not.toHaveBeenCalled();
  });

  it("invokes onAdvance from the drawer action", async () => {
    const onAdvance = jest.fn().mockResolvedValue(undefined);
    mockApi.getDeliveryOrder
      .mockResolvedValueOnce(detailOrder as any)
      .mockResolvedValueOnce({
        ...detailOrder,
        status: "ready",
      } as any);

    render(
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={onAdvance}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={tString}
      />,
    );

    await screen.findByText("Dana Guest");
    await act(async () => {
      fireEvent.click(screen.getByTestId("delivery-order-detail-advance"));
    });
    expect(onAdvance).toHaveBeenCalledWith(42, "ready");
  });

  it("follows the amount and the status of the refreshed board", async () => {
    mockApi.getDeliveryOrder.mockResolvedValue({
      ...detailOrder,
      total: 31.5,
      amount_due: 14.77,
      paid_amount: 0,
    } as any);
    const drawer = (live: object) => (
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={jest.fn()}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={tString}
        liveClaim={{ id: 42, ...live } as any}
      />
    );
    // The board is older than the order that was just loaded.
    const board = { status: "pending", amount_due: 31.5, paid_amount: 0 };
    const { rerender } = render(drawer(board));
    await screen.findByText("Dana Guest");
    const total = screen.getByTestId("delivery-order-detail-total");
    expect(total).toHaveTextContent("toCollect");
    expect(screen.queryByText("dispatch.card.awaitingAcceptance")).toBeNull();
    // A refresh that brings nothing new keeps the loaded order.
    rerender(drawer({ ...board }));
    expect(screen.queryByText("dispatch.card.awaitingAcceptance")).toBeNull();

    // The bill was paid and the order moved on elsewhere.
    rerender(drawer({ status: "ready", amount_due: 0, paid_amount: 31.5 }));
    expect(total).not.toHaveTextContent("toCollect");
    // In the header; the timeline has no such entry yet.
    expect(screen.getByText("dispatch.columns.ready")).toBeInTheDocument();
    expect(mockApi.getDeliveryOrder).toHaveBeenCalledTimes(1);
  });

  it("shows the live claim and lets the operator claim or release it", async () => {
    const onClaim = jest.fn();
    const onRelease = jest.fn();
    const props = {
      businessId: 1,
      orderId: 42,
      isOpen: true,
      onClose: jest.fn(),
      drivers: [],
      onAdvance: jest.fn(),
      onAssignDriver: jest.fn(),
      onCancel: jest.fn(),
      onClaim,
      onRelease,
      myStaffId: 7,
      tString,
    };
    const { rerender } = render(<OrderDetailDrawer {...props} />);

    fireEvent.click(await screen.findByTestId("dispatch-claim-btn"));
    expect(onClaim.mock.calls[0][0].id).toBe(42);

    await act(async () => {
      rerender(
        <OrderDetailDrawer
          {...props}
          liveClaim={{
            id: 42,
            claimed_by_staff_id: 7,
            claimed_by_name: "Me",
            claimed_at: new Date().toISOString(),
          }}
        />,
      );
    });
    fireEvent.click(screen.getByTestId("dispatch-release-btn"));
    expect(onRelease.mock.calls[0][0].id).toBe(42);
  });

  it.each([
    [
      "a missing claim",
      { response: { status: 409, data: { code: "claim_forbidden" } } },
      "dispatch.claim.needClaim",
    ],
    ["any other failure", new Error("offline"), "dispatch.detail.saveError"],
  ])("keeps the edit open and explains %s", async (_name, failure, message) => {
    mockApi.patchDeliveryOrder.mockRejectedValue(failure);
    render(
      <OrderDetailDrawer
        businessId={1}
        orderId={42}
        isOpen
        onClose={jest.fn()}
        drivers={[]}
        onAdvance={jest.fn()}
        onAssignDriver={jest.fn()}
        onCancel={jest.fn()}
        tString={tString}
      />,
    );
    fireEvent.click(await screen.findByText("dispatch.detail.edit"));
    await act(async () => {
      fireEvent.click(screen.getByText("dispatch.detail.saveEdit"));
    });

    expect(
      screen.getByTestId("delivery-order-detail-save-error"),
    ).toHaveTextContent(message);
    // The loaded order and the form are still there.
    expect(screen.getByText("Dana Guest")).toBeInTheDocument();
    expect(screen.getByText("dispatch.detail.saveEdit")).toBeInTheDocument();
    expect(screen.queryByText("dispatch.detail.loadError")).toBeNull();
  });
});
