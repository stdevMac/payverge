/** @jest-environment node */
import { readFileSync } from "fs";
import { join } from "path";
import { asDollars } from "@/types/money";
import { axiosInstance } from "@/api/tools/instance";
import type { Order } from "@/api/orders";
import {
  applyBillPaid,
  applyOrderUpdate,
  dropSettledBillOrders,
  fetchActiveOrdersFeed,
  mergeActiveOrders,
  restoreOrder,
  withTableName,
} from "../activeOrdersFeed";

jest.mock("@/api/tools/instance", () => ({
  axiosInstance: { get: jest.fn() },
}));

const get = axiosInstance.get as jest.Mock;

const order = (id: number, status: Order["status"], billId = id): Order =>
  ({
    id,
    status,
    bill_id: billId,
    business_id: 8,
    order_number: `O${id}`,
    items: "[]",
    currency: "USD",
    total_amount: 0,
    created_at: "",
    updated_at: "",
  }) as unknown as Order;

/** Answers per requested status list; a missing entry fails the request. */
const serve = (byStatus: Record<string, Order[]>) =>
  get.mockImplementation((url: string) => {
    const status = new URL(url, "http://x").searchParams.get("status") ?? "";
    const orders = byStatus[status];
    if (!orders) return Promise.reject(new Error(`down: ${status}`));
    return Promise.resolve({
      data: {
        orders,
        total: orders.length,
        page: 1,
        page_size: 100,
        total_pages: 1,
      },
    });
  });

const LIVE = "pending,approved,in_kitchen,ready";
const TERMINAL = "cancelled,delivered";

describe("dashboard active orders feed", () => {
  beforeEach(() => get.mockReset());

  it("keeps every known order when all requests fail", async () => {
    serve({});
    const feed = await fetchActiveOrdersFeed(8);
    expect(feed).toMatchObject({ capped: false, liveLoaded: false });
    expect(feed.failure?.error).toEqual(new Error("down: ready"));

    const known = { 1: [order(1, "pending")], 2: [order(2, "in_kitchen")] };
    expect(mergeActiveOrders(known, feed)).toEqual(known);
  });

  it("keeps only the orders of the status that failed", async () => {
    serve({
      pending: [order(1, "pending")],
      approved: [order(4, "approved")],
      ready: [],
      [TERMINAL]: [],
    });
    const feed = await fetchActiveOrdersFeed(8);
    expect(feed.failure?.statuses).toEqual(["in_kitchen"]);
    expect(feed.capped).toBe(false);

    const merged = mergeActiveOrders(
      {
        2: [order(2, "in_kitchen")],
        3: [order(3, "ready")],
        4: [order(4, "in_kitchen")],
      },
      feed,
    );
    // 2 is unknown now and stays, 3 is really gone, 4 moved on.
    expect(merged).toEqual({
      1: [order(1, "pending")],
      2: [order(2, "in_kitchen")],
      4: [order(4, "approved")],
    });
  });

  it("does not let failed history discard the live queue", async () => {
    serve({ [LIVE]: [order(1, "pending")] });
    const feed = await fetchActiveOrdersFeed(8);
    expect(feed.items.map(({ id }) => id)).toEqual([1]);
    expect(feed.liveLoaded).toBe(true);
    expect(feed.failure?.statuses).toEqual(["cancelled", "delivered"]);
  });

  it("replaces the orders when everything loads", async () => {
    serve({ [LIVE]: [], [TERMINAL]: [] });
    const feed = await fetchActiveOrdersFeed(8);
    expect(feed.failure).toBeUndefined();
    expect(mergeActiveOrders({ 1: [order(1, "pending")] }, feed)).toEqual({});
  });
});

describe("row limits", () => {
  const PAGE = 100;
  /** Serves `total` orders per status list, in pages. */
  const serveMany = (totals: Record<string, number>) =>
    get.mockImplementation((url: string) => {
      const params = new URL(url, "http://x").searchParams;
      const total = totals[params.get("status") ?? ""] ?? 0;
      const page = Number(params.get("page") ?? 1);
      const size = Number(params.get("page_size") ?? PAGE);
      const first = (page - 1) * size;
      return Promise.resolve({
        data: {
          orders: Array.from(
            { length: Math.max(0, Math.min(size, total - first)) },
            (_, i) => order(first + i + 1, "delivered"),
          ),
          total,
          page,
          page_size: size,
          total_pages: Math.ceil(total / size),
        },
      });
    });

  it("does not call the live queue cut when only the history is", async () => {
    serveMany({ [LIVE]: 3, [TERMINAL]: 60 });
    expect(await fetchActiveOrdersFeed(8)).toMatchObject({
      capped: true,
      liveCapped: false,
    });
  });

  it("says when live orders were cut", async () => {
    serveMany({ [LIVE]: 5000 });
    expect(await fetchActiveOrdersFeed(8)).toMatchObject({
      capped: true,
      liveCapped: true,
    });
  });
});

describe("applyOrderUpdate", () => {
  const at = (status: Order["status"], bill: unknown) =>
    ({ ...order(1, status, 10), bill }) as Order;
  const known = at("approved", { table_id: 47, table: { id: 47, name: "5" } });

  it("keeps the table's name when the event has no table", () => {
    const next = applyOrderUpdate({ 10: [known] }, at("ready", { table_id: 47 }));
    expect(next[10]).toEqual([{ ...known, status: "ready" }]);
  });

  it("does not keep the old table when the bill moved", () => {
    for (const bill of [
      { table_id: 48 },
      { table_id: 47, table: { id: 47, name: "Patio" } },
    ]) {
      const moved = at("ready", bill);
      expect(applyOrderUpdate({ 10: [known] }, moved)[10]).toEqual([moved]);
    }
  });

  it("adds an order it did not know", () => {
    const other = order(2, "approved", 10);
    expect(applyOrderUpdate({ 10: [known] }, other)[10]).toEqual([known, other]);
    expect(applyOrderUpdate({}, other)).toEqual({ 10: [other] });
  });
});

describe("dropSettledBillOrders", () => {
  it("keeps food that is still being made when its bill is paid", () => {
    const other = [order(9, "pending", 2)];
    const board = {
      1: [
        order(1, "pending", 1),
        order(2, "approved", 1),
        order(3, "in_kitchen", 1),
        order(4, "ready", 1),
        order(5, "delivered", 1),
        order(6, "cancelled", 1),
      ],
      2: other,
    };
    const next = dropSettledBillOrders(board, 1);
    expect(next[1].map((o) => o.id)).toEqual([2, 3, 4]);
    expect(next[2]).toBe(other);
  });

  it("keeps an order that waits for approval when its bill is paid", () => {
    const board = { 1: [order(1, "pending", 1), order(2, "delivered", 1)] };
    expect(dropSettledBillOrders(board, 1, true)[1].map((o) => o.id)).toEqual([1]);
  });

  it("removes a bill with nothing left to make and ignores unknown bills", () => {
    const board = { 1: [order(1, "delivered", 1), order(2, "pending", 1)] };
    expect(dropSettledBillOrders(board, 1)).toEqual({});
    expect(dropSettledBillOrders(board, 7)).toBe(board);
  });
});

describe("withTableName", () => {
  const names = new Map([[12, "Mesa 1"]]);
  it("names the table of a live event", () => {
    const bill: Parameters<typeof withTableName>[0] = { table_id: 12 };
    expect(withTableName(bill, names).table_name).toBe("Mesa 1");
  });
  it.each<[string, Parameters<typeof withTableName>[0] & { counter_id?: number }]>([
    ["an unknown table", { table_id: 13 }],
    ["a counter bill", { counter_id: 2 }],
    ["a bill that brings its table", { table_id: 12, table: { name: "New" } }],
    ["a bill that brings the name", { table_id: 12, table_name: "New" }],
  ])("leaves %s as it is", (_name, bill) => {
    expect(withTableName(bill, names)).toBe(bill);
  });
});

describe("a status change that did not reach the server", () => {
  const before = { ...order(1, "pending", 7), updated_at: "10:00" };
  const shown = { ...before, status: "approved" as const, updated_at: "10:05" };
  const other = order(2, "ready", 7);

  it("is taken back for that order only", () => {
    expect(restoreOrder({ 7: [shown, other] }, before, "10:05")).toEqual({
      7: [before, other],
    });
  });

  it("leaves a newer copy from the live stream alone", () => {
    const board = { 7: [{ ...shown, updated_at: "10:06" }, other] };
    expect(restoreOrder(board, before, "10:05")).toBe(board);
    expect(restoreOrder({}, before, "10:05")).toEqual({});
  });

  it("is wired into the dashboard, before the refresh that also fails offline", () => {
    const page = readFileSync(join(__dirname, "../page.tsx"), "utf8");
    const handler = page.slice(page.indexOf("const handleOrderStatusChange"));
    const restore = handler.indexOf("restoreOrder(prev, previous, nowIso)");
    expect(restore).toBeGreaterThan(-1);
    expect(restore).toBeLessThan(handler.indexOf("loadGlobalBillsRef.current"));
  });
});

it("tells the orders of a bill what was paid on it", () => {
  const withBill = {
    ...order(1, "approved", 7),
    bill: { id: 7, paid_amount: 0 },
  } as unknown as Order;
  const board = { 7: [withBill], 8: [order(3, "ready", 8)] };
  const paid = applyBillPaid(board, 7, asDollars(12));
  expect(paid[7][0].bill?.paid_amount).toBe(12);
  expect(paid[8]).toBe(board[8]);
  expect(applyBillPaid(paid, 7, asDollars(12))).toBe(paid);
});
