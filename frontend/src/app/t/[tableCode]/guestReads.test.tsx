/** @jest-environment jsdom */
/**
 * Twelve phones at a table share one budget of reads
 * (middleware.GuestTableReadRequestsPerMinute). This walks one phone through
 * the real pages and counts what each page change asks for. A read more here is
 * twelve more a table.
 */
import React from "react";
import { act, cleanup, render, screen } from "@testing-library/react";

let mockPath = "/t/T1";
const mockRouter = { push: jest.fn(), replace: jest.fn() };
const mockSearch = new URLSearchParams();
const mockParams = { tableCode: "T1" };
jest.mock("next/navigation", () => ({
  useParams: () => mockParams,
  usePathname: () => mockPath,
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearch,
}));

const mockGet = jest.fn();
jest.mock("@/api/tools/instance", () => ({
  axiosInstance: {
    get: (...args: unknown[]) => mockGet(...args),
    post: jest.fn(() => new Promise(() => undefined)),
  },
}));
jest.mock("@/contexts/CustomerAuthContext", () => ({
  useCustomerAuth: () => ({
    customer: null,
    customerId: null,
    isAuthenticated: false,
    loading: false,
  }),
}));
// Not part of the shared budget, and heavy to render.
jest.mock("@/components/guest/PaymentSection", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/splitting/GuestBillSplitPanel", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/receipt/ReceiptGenerator", () => ({
  __esModule: true,
  default: () => null,
}));

class Stream {
  static open: Stream[] = [];
  readyState = 1;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  private heard = new Map<string, (event: MessageEvent) => void>();
  constructor(public url: string) {
    mockGet.mock.calls.push([`EVENTS ${url}`]);
    Stream.open.push(this);
    // The stream says there is a bill before the page's own answer is in.
    queueMicrotask(() => this.say("connected"));
  }
  addEventListener(name: string, listener: (event: MessageEvent) => void) {
    this.heard.set(name, listener);
  }
  close() {
    Stream.open = Stream.open.filter((stream) => stream !== this);
  }
  say(name: string) {
    this.heard.get(name)?.({
      data: JSON.stringify({ has_active_bill: true }),
    } as MessageEvent);
  }
}

import { GuestTranslationProvider } from "@/i18n/GuestTranslationProvider";
import { GuestTableView } from "@/components/guest/GuestTableView";
import { clearGuestReadMemory } from "@/lib/guest/guestReadMemory";
import GuestMenuPage from "./menu/page";
import GuestBillPage from "./bill/page";

const business = {
  id: 42,
  name: "Cafe",
  default_currency: "USD",
  display_currency: "USD",
  default_language: "en",
  kitchen_enabled: true,
  orders_enabled: true,
};
const categories = [
  {
    name: "Food",
    items: [{ id: "soup", name: "Soup", price: 7, is_available: true }],
  },
];
const bill = {
  id: 9,
  bill_number: "B-9",
  public_token: "bill-token",
  status: "open",
  subtotal: 7,
  tax_amount: 0,
  service_fee_amount: 0,
  total_amount: 7,
  paid_amount: 0,
  created_at: "2026-01-01T20:00:00Z",
};
const answers: Record<string, unknown> = {
  "": {
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business,
    menu: { categories: "[]", item_orderability: {} },
    categories,
    bundles: [],
    offers: [],
  },
  "/menu": { menu: {}, categories, bundles: [], offers: [] },
  "/bill": {
    bill,
    items: [
      { id: "i1", menu_item_id: "soup", name: "Soup", quantity: 1, price: 7, subtotal: 7 },
    ],
  },
  "/business": { business, business_languages: [], supported_languages: [] },
  "/service-call": { status: "none" },
  "/menu-translations": { translations: {} },
};

let busy = false;
let offline = false;
/** A guest looks at each page for a while; the test does not wait for it. */
let clock = 0;
const realNow = Date.now;
const pause = (ms: number) =>
  act(async () => void (await new Promise((done) => setTimeout(done, ms))));

/** The reads that count for the table, by their path under it. */
const tableReads = () =>
  mockGet.mock.calls
    .map(([url]) => String(url))
    .filter((url) => url.includes("/guest/table/T1"))
    .map((url) => url.replace(/^.*\/guest\/table\/T1/, "") || "/")
    .sort();

const pages = {
  table: { path: "/t/T1", page: <GuestTableView tableCode="T1" /> },
  menu: { path: "/t/T1/menu", page: <GuestMenuPage /> },
  bill: { path: "/t/T1/bill", page: <GuestBillPage /> },
};

/** The layout with its providers stays; only the page changes. */
async function walk(to: Array<keyof typeof pages>) {
  const reads: string[][] = [];
  const shell = (name: keyof typeof pages) => (
    <GuestTranslationProvider initialLanguage="en">
      <main key={name}>{pages[name].page}</main>
    </GuestTranslationProvider>
  );
  let view: ReturnType<typeof render> | null = null;
  for (const name of to) {
    mockGet.mock.calls.length = 0;
    clock += 8_000;
    mockPath = pages[name].path;
    if (view) view.rerender(shell(name));
    else view = render(shell(name));
    await pause(120);
    reads.push(tableReads());
  }
  return reads;
}

beforeEach(() => {
  busy = false;
  offline = false;
  jest.spyOn(Date, "now").mockImplementation(() => realNow() + clock);
  Stream.open = [];
  clearGuestReadMemory();
  localStorage.clear();
  sessionStorage.clear();
  (global as unknown as { EventSource: unknown }).EventSource = Stream;
  window.scrollTo = jest.fn();
  mockGet.mockReset();
  mockGet.mockImplementation(async (url: string) => {
    await new Promise((done) => setTimeout(done, 5));
    const path = url.split("/guest/table/T1")[1];
    if (offline) throw Object.assign(new Error("Network Error"), { code: "ERR_NETWORK" });
    if (path !== undefined && busy) {
      throw Object.assign(new Error("busy"), {
        status: 429,
        response: { status: 429, headers: { "retry-after": "1" } },
      });
    }
    if (path !== undefined && path in answers) return { data: answers[path] };
    if (url.endsWith("/orders")) return { data: { orders: [] } };
    if (url.includes("/guest/bill/")) return { data: answers["/bill"] };
    return { data: {} };
  });
});
afterEach(() => {
  cleanup();
  jest.restoreAllMocks();
});

it("asks for nothing twice on a page change", async () => {
  const [table, menu, billPage, menuAgain, tableAgain] = await walk([
    "table",
    "menu",
    "bill",
    "menu",
    "table",
  ]);
  expect(table).toEqual(["/", "/bill", "/business", "/events", "/service-call"]);
  expect(menu).toEqual(["/", "/bill", "/events", "/service-call"]);
  expect(billPage.filter((path) => path !== "/menu-translations")).toEqual([
    "/bill",
    "/events",
    "/service-call",
  ]);
  expect(menuAgain).toEqual(menu);
  expect(tableAgain).toEqual(["/", "/bill", "/events", "/service-call"]);
});

it.each(["table", "menu"] as const)(
  "reads only the bill after an event on the %s page",
  async (name) => {
    await walk([name]);
    mockGet.mock.calls.length = 0;
    act(() => Stream.open.forEach((stream) => stream.say("table.bill_changed")));
    await pause(60);
    expect(tableReads()).toEqual(["/bill"]);
  },
);

it("keeps showing the table, the dishes and the bill while the server is busy", async () => {
  await walk(["table", "bill", "menu"]);
  cleanup();
  busy = true;
  await walk(["menu"]);
  expect(screen.queryByTestId("guest-busy")).toBeNull();
  expect(screen.getAllByText("Soup").length).toBeGreaterThan(0);
  cleanup();
  await walk(["bill"]);
  expect(screen.queryByTestId("bill-rate-limit-cooldown")).toBeNull();
  expect(screen.getAllByText("Soup").length).toBeGreaterThan(0);
  cleanup();
  await walk(["table"]);
  expect(screen.queryByTestId("guest-busy")).toBeNull();
  expect(screen.getByTestId("landing-current-bill")).toBeInTheDocument();

  // It asks again by itself once the wait is over.
  busy = false;
  mockGet.mock.calls.length = 0;
  await pause(2500);
  expect(tableReads()).toEqual(expect.arrayContaining(["/", "/bill"]));
}, 15_000);

it.each([
  ["", false],
  [", also when the network fails after that", true],
])("replaces the older dishes it showed while the server was busy%s", async (_name, fails) => {
  await walk(["menu"]);
  cleanup();
  busy = true;
  await walk(["menu"]);
  expect(screen.getAllByText("Soup").length).toBeGreaterThan(0);
  if (fails) {
    jest.spyOn(console, "error").mockImplementation(() => {});
    offline = true;
    await pause(2500);
    offline = false;
  }
  const before = answers[""];
  answers[""] = {
    ...(before as object),
    categories: [
      { name: "Food", items: [{ id: "stew", name: "Stew", price: 9, is_available: true }] },
    ],
  };
  busy = false;
  await pause(fails ? 6500 : 2500);
  answers[""] = before;
  expect(screen.queryByText("Soup")).toBeNull();
  expect(screen.getAllByText("Stew").length).toBeGreaterThan(0);
}, 20_000);

it("still says it is busy to a phone that has nothing to show", async () => {
  busy = true;
  await walk(["menu"]);
  expect(screen.getByTestId("guest-busy")).toBeInTheDocument();
  cleanup();
  await walk(["bill"]);
  expect(screen.getByTestId("bill-rate-limit-cooldown")).toBeInTheDocument();
});
