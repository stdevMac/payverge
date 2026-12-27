// The guests and the staff of scripts/acceptance/busy-night.sh.
//
//   node busy-night-load.mjs run     sets up the restaurant and plays the night
//   node busy-night-load.mjs verify  compares what was ordered with the database
//
// Node standard library only. Everything comes from one address, as behind the
// Wi-Fi of a restaurant. Phones and dashboards do what the frontend does
// (useGuestBillSync.ts, GuestBill.tsx, useSSEEvents.ts, the dashboard page), at
// the same pace, so a 429 here is a 429 for real people.
import https from "node:https";
import { randomUUID } from "node:crypto";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const env = (name, fallback) => {
  const value = process.env[name];
  if (value !== undefined && value !== "") return value;
  if (fallback === undefined) throw new Error(`${name} is not set`);
  return fallback;
};
const num = (name, fallback) => {
  const value = Number(env(name, fallback));
  if (!Number.isFinite(value) || value < 0) throw new Error(`${name} is not a number`);
  return value;
};

const WORK = env("BUSY_WORK");
const LIMITS = {
  orderP95: num("BUSY_ORDER_P95_MS", 1500),
  menuP95: num("BUSY_MENU_P95_MS", 1000),
};
const RESULTS = join(WORK, "results.json");

const log = (text) => console.log(`[${new Date().toISOString().slice(11, 19)}] ${text}`);
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// The same night every time: a small seeded generator (mulberry32).
let seed = num("BUSY_SEED", 20261225);
const random = () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};
const between = (low, high) => low + random() * (high - low);

const failures = [];
const failOnce = new Set();
function problem(text, group = text) {
  if (failOnce.has(group)) return;
  failOnce.add(group);
  failures.push(text);
}

if (process.argv[2] === "run") await run();
else if (process.argv[2] === "verify") verify();
else {
  console.error("usage: busy-night-load.mjs run|verify");
  process.exit(2);
}

// ---- verify --------------------------------------------------------------------

function readTable(name) {
  return readFileSync(join(WORK, name), "utf8")
    .split("\n")
    .filter(Boolean)
    .map((line) => line.split("|"));
}

function verify() {
  const night = JSON.parse(readFileSync(RESULTS, "utf8"));
  const rows = readTable("orders.txt").map(([key, id, bill, status]) => ({ key, id: Number(id), bill: Number(bill), status }));
  const bills = readTable("bills.txt").map((row) => row.map(Number));
  const byKey = new Map();
  for (const row of rows) byKey.set(row.key, [...(byKey.get(row.key) ?? []), row]);

  for (const order of night.orders) {
    const found = byKey.get(order.key) ?? [];
    if (found.length === 0) problem(`order ${order.key} is lost: the phone sent it ${order.attempts} time(s)`);
    if (found.length > 1) problem(`order ${order.key} exists ${found.length} times`);
    if (!order.id) problem(`order ${order.key} never got an answer (${order.last})`);
    else if (found[0] && (found[0].id !== order.id || found[0].bill !== order.bill)) {
      problem(`order ${order.key}: the phone was told order ${order.id} on bill ${order.bill}, the database has ${found[0].id} on ${found[0].bill}`);
    }
    if (found[0]?.status === "cancelled") problem(`order ${order.key} was cancelled by nobody`);
    byKey.delete(order.key);
  }
  for (const key of byKey.keys()) problem(`the database has an order that no phone sent (${key || "no key"})`);

  // What the phones ordered, not what the database says they ordered.
  const ordered = new Map();
  for (const order of night.orders) ordered.set(order.bill, (ordered.get(order.bill) ?? 0) + order.cents);
  for (const [id, subtotal, tax, fee, total, paid, lines] of bills) {
    const sum = ordered.get(id) ?? 0;
    const wantTax = Math.floor((sum * night.taxPercent + 50) / 100);
    if (subtotal !== sum) problem(`bill ${id}: subtotal ${subtotal} cents, its orders add up to ${sum}`);
    if (lines !== sum) problem(`bill ${id}: its lines add up to ${lines} cents, its orders to ${sum}`);
    if (tax !== wantTax || fee !== 0 || total !== sum + wantTax) {
      problem(`bill ${id}: total ${total} cents (tax ${tax}, fee ${fee}), expected ${sum + wantTax}`);
    }
    const paidHere = night.payments.filter((p) => p.bill === id).reduce((all, p) => all + p.cents, 0);
    if (paid !== paidHere) problem(`bill ${id}: ${paid} cents paid, the staff took ${paidHere}`);
    if (night.billTotals[id] !== undefined && night.billTotals[id] !== total) {
      problem(`bill ${id}: the dashboard shows ${night.billTotals[id]} cents, the database has ${total}`);
    }
    ordered.delete(id);
  }
  for (const id of ordered.keys()) problem(`bill ${id} is not in the database`);

  log(`${night.orders.length} orders sent, ${rows.length} in the database, on ${bills.length} bills; ${night.payments.length} payments`);
  finish("no order lost or doubled, every bill is the sum of its orders");
}

function finish(good) {
  if (failures.length === 0) {
    log(good);
    return;
  }
  for (const text of failures.slice(0, 40)) console.error(`FAIL: ${text}`);
  if (failures.length > 40) console.error(`... and ${failures.length - 40} more`);
  process.exitCode = 1;
}

// ---- run -------------------------------------------------------------------------

async function run() {
  const BASE = new URL(env("BUSY_BASE"));
  const PHONES = num("BUSY_PHONES", 120);
  const TABLES = num("BUSY_TABLES", 40);
  const STAFF = num("BUSY_STAFF", 6);
  const EVENING = num("BUSY_EVENING_SECONDS", 300) * 1000;
  const RUSH = num("BUSY_RUSH_SECONDS", 60) * 1000;
  const QUIET = num("BUSY_QUIET_SECONDS", 60) * 1000;
  const RUSH_ORDERS = num("BUSY_RUSH_ORDERS", 45);
  const RESTART_AT = EVENING * 0.4;
  const TAX_PERCENT = 10;
  const DISHES = 60;

  const samples = []; // {kind, start, end, status, error}
  const orders = [];
  const payments = [];
  const restart = { start: Infinity, end: Infinity };
  let nightOver = false;
  let origin = 0; // when the evening starts

  // ---- HTTP ----------------------------------------------------------------------

  // Caddy signed the certificate for localhost itself; busy-night.sh saved its CA.
  const caFile = join(WORK, "caddy-root.crt");
  if (!existsSync(caFile)) throw new Error(`setup: ${caFile} is missing: the certificate of the server cannot be checked`);
  const ca = readFileSync(caFile);

  const newClient = () => ({
    // One connection pool per person.
    agent: new https.Agent({ keepAlive: true, ca }),
    cookies: new Map(),
    token: "",
  });

  function send(client, method, path, { headers = {}, body, cut = false } = {}) {
    const payload = body === undefined ? undefined : Buffer.isBuffer(body) ? body : Buffer.from(JSON.stringify(body));
    const all = { Origin: BASE.origin, ...headers };
    if (payload && !all["Content-Type"]) all["Content-Type"] = "application/json";
    if (payload) all["Content-Length"] = payload.length;
    if (client.token) all.Authorization = `Bearer ${client.token}`;
    else if (client.cookies.size) all.Cookie = [...client.cookies].map(([k, v]) => `${k}=${v}`).join("; ");
    return new Promise((resolve, reject) => {
      const request = https.request(
        { host: BASE.hostname, port: BASE.port, method, path, headers: all, agent: client.agent, timeout: 30_000 },
        (response) => {
          for (const line of response.headers["set-cookie"] ?? []) {
            const [pair] = line.split(";");
            const at = pair.indexOf("=");
            client.cookies.set(pair.slice(0, at), pair.slice(at + 1));
          }
          const chunks = [];
          response.on("data", (chunk) => chunks.push(chunk));
          response.on("error", reject);
          response.on("aborted", () => reject(new Error("reply cut off")));
          response.on("end", () => resolve({ status: response.statusCode, text: Buffer.concat(chunks).toString("utf8") }));
        },
      );
      request.on("timeout", () => request.destroy(new Error("no reply in 30 s")));
      request.on("error", reject);
      // The phone loses the Wi-Fi after the order left and before the reply.
      if (cut) request.on("finish", () => setTimeout(() => request.destroy(new Error("cut on purpose")), 15));
      request.end(payload);
    });
  }

  async function call(client, kind, method, path, options = {}) {
    const start = Date.now();
    try {
      const { status, text } = await send(client, method, path, options);
      samples.push({ kind, start, end: Date.now(), status });
      let json;
      try {
        json = JSON.parse(text);
      } catch {
        json = undefined;
      }
      return { status, json, text };
    } catch (error) {
      samples.push({ kind, start, end: Date.now(), status: 0, error: error.code || error.message, cut: options.cut === true, closed: nightOver });
      return { status: 0, error: error.code || error.message };
    }
  }

  async function must(client, method, path, options) {
    const reply = await call(client, "setup", method, `/api/v1${path}`, options);
    if (reply.status < 200 || reply.status > 299) {
      throw new Error(`setup: ${method} ${path.replace(/token=.*/, "token=[hidden]")}: HTTP ${reply.status} ${reply.json?.error ?? reply.error ?? ""}`);
    }
    return reply.json;
  }

  // openStream: one EventSource. Resolves when it ends, with the reason.
  function openStream(client, kind, path, onEvent) {
    const start = Date.now();
    let request;
    const ended = new Promise((resolve) => {
      const headers = { Accept: "text/event-stream", Origin: BASE.origin };
      if (client.token) headers.Authorization = `Bearer ${client.token}`;
      else if (client.cookies.size) headers.Cookie = [...client.cookies].map(([k, v]) => `${k}=${v}`).join("; ");
      request = https.request(
        { host: BASE.hostname, port: BASE.port, method: "GET", path, headers, agent: false, ca },
        (response) => {
          samples.push({ kind, start, end: Date.now(), status: response.statusCode });
          if (response.statusCode !== 200) {
            response.resume();
            resolve({ status: response.statusCode });
            return;
          }
          let buffer = "";
          response.setEncoding("utf8");
          response.on("data", (chunk) => {
            buffer += chunk;
            let at;
            while ((at = buffer.indexOf("\n\n")) >= 0) {
              const event = { type: "message", data: "", id: "" };
              for (const line of buffer.slice(0, at).split("\n")) {
                if (line.startsWith("event:")) event.type = line.slice(6).trim();
                else if (line.startsWith("data:")) event.data += line.slice(5).trim();
                else if (line.startsWith("id:")) event.id = line.slice(3).trim();
              }
              buffer = buffer.slice(at + 2);
              if (event.data) onEvent(event);
            }
          });
          const done = () => resolve({ status: 200 });
          response.on("end", done);
          response.on("close", done);
          response.on("error", done);
        },
      );
      request.on("error", (error) => {
        samples.push({ kind, start, end: Date.now(), status: 0, error: error.code || error.message, closed: nightOver });
        resolve({ status: 0 });
      });
      request.end();
    });
    return { ended, close: () => request.destroy() };
  }

  // ---- the restaurant ----------------------------------------------------------------

  const owner = newClient();
  log("setting up one restaurant");
  const session = await must(owner, "POST", "/auth/login", { body: { email: env("BUSY_ADMIN_EMAIL"), password: env("BUSY_ADMIN_PASSWORD") } });
  owner.token = session.token;
  const venue = await must(owner, "POST", "/inside/businesses", {
    headers: { "Idempotency-Key": randomUUID() },
    body: { name: "Busy Night", default_currency: "USD", timezone: "UTC", tax_rate: TAX_PERCENT, custom_url: "busy-night", business_page_enabled: true },
  });
  const biz = `/inside/businesses/${venue.id}`;
  const dishes = [];
  let version;
  for (let c = 0; c < 6; c += 1) {
    const { category, version: next } = await must(owner, "POST", `${biz}/menu/categories`, { body: { name: `Course ${c + 1}` } });
    version = next;
    for (let i = 0; i < DISHES / 6; i += 1) {
      const cents = 400 + ((c * 10 + i) * 137) % 2600;
      const item = {
        name: `Dish ${c + 1}.${i + 1}`,
        description: "Grilled over charcoal and served with herbs, lemon and a salad of the season.",
        price: cents / 100,
        is_available: true,
      };
      const added = await must(owner, "POST", `${biz}/menu/items`, { body: { version, category_id: category.id, item } });
      version = added.version;
      dishes.push({ id: added.item.id, name: item.name, cents });
    }
  }
  const tables = [];
  for (let t = 0; t < TABLES; t += 1) {
    tables.push((await must(owner, "POST", `${biz}/tables`, { body: { name: `Table ${t + 1}`, capacity: 4 } })).table_code);
  }
  await must(owner, "POST", `${biz}/cash-register/sessions`, { body: { opening_float: "100.00" } });
  const people = [owner];
  for (let s = 1; s < STAFF; s += 1) {
    const email = `staff${s}@acceptance.test`;
    await must(owner, "POST", `${biz}/staff/invite`, { body: { email, name: `Staff ${s}`, role: s <= 2 ? "manager" : "server" } });
    const { pending_invitations: open } = await must(owner, "GET", `${biz}/staff`);
    const { invitation_url: link } = await must(owner, "GET", `${biz}/staff/invitations/${open.find((i) => i.email === email).id}/link`);
    const person = newClient();
    const joined = await must(person, "POST", "/staff/accept-invitation", {
      body: { token: new URL(link).searchParams.get("token"), name: `Staff ${s}` },
    });
    person.token = joined.token;
    people.push(person);
    await sleep(500);
  }
  log(`ready: ${DISHES} dishes, ${TABLES} tables, ${people.length} staff`);

  // ---- staff ------------------------------------------------------------------------

  const inRestart = (start, end) => end >= restart.start && start <= restart.end;
  const taken = new Set(); // orders that a staff member works on

  // Repeats until the server answers, as a person who taps again.
  async function persist(client, kind, method, path, options, accept) {
    for (let attempt = 1; attempt <= 40; attempt += 1) {
      const reply = await call(client, kind, method, path, options);
      if (accept(reply) || (reply.status >= 400 && reply.status < 500 && reply.status !== 429)) return { ...reply, attempt };
      if (nightOver) return { ...reply, attempt };
      await sleep(Math.min(5000, 1000 * attempt));
    }
    return { status: 0, attempt: 40 };
  }

  async function serve(person, id) {
    if (taken.has(id)) return;
    taken.add(id);
    const steps = [["approved", 2, 5], ["in_kitchen", 3, 6], ["ready", 20, 40], ["delivered", 5, 15]];
    for (const [status, low, high] of steps) {
      await sleep(between(low, high) * 1000);
      if (nightOver) return;
      const path = `/api/v1${biz}/orders/${id}/status`;
      const reply = await persist(person, "staff-order-step", "PUT", path, { body: { status } }, (r) => r.status === 200);
      if (reply.status === 200 || nightOver) continue;
      // The first try may have worked and only its reply was lost.
      const now = await persist(person, "staff-order-read", "GET", `/api/v1${biz}/orders/${id}`, {}, (r) => r.status === 200);
      if (now.json?.order?.status !== status) {
        problem(`staff could not move order ${id} to ${status}: HTTP ${reply.status} ${reply.json?.error ?? ""}`, `step-${status}`);
        return;
      }
    }
  }

  function dashboard(person, index) {
    const state = { connected: false, downSince: 0, seen: new Set(), lastId: "", reconnects: 0, stream: null, stopped: false };
    const today = new Date().toISOString().slice(0, 10);
    const read = (kind, path) => call(person, kind, "GET", `/api/v1${biz}${path}`);
    const bills = () => read("staff-bills", "/bills/open?page=1&page_size=100");
    const work = (list) => {
      for (const order of list ?? []) {
        if (order.status === "pending" && order.id % people.length === index) void serve(person, order.id);
      }
    };
    const refresh = async () => {
      const [, open] = await Promise.all([
        bills(),
        read("staff-orders", "/orders?status=pending,approved,in_kitchen,ready&page=1&page_size=100&active_bills_only=true&sort=asc"),
        read("staff-reservations", `/reservations?start_date=${today}&end_date=${today}&status=confirmed,pending`),
        read("staff-tables", "/tables/status"),
        read("staff-alerts", "/alerts?status=open,claimed"),
      ]);
      work(open.json?.orders);
    };
    // The Bills tab reads the list again 400 ms after the last change; half of
    // the staff have it open. The others get their changes from the stream.
    let billsTimer;
    const billsChanged = () => {
      if (index % 2) return;
      clearTimeout(billsTimer);
      billsTimer = setTimeout(() => void bills(), 400);
    };
    const onEvent = (event) => {
      if (event.id) state.lastId = event.id;
      if (event.type === "connected") {
        state.connected = true;
        return;
      }
      if (event.type === "sync.reset") void refresh();
      if (event.type === "order.created") {
        const order = JSON.parse(event.data);
        const id = (order.order ?? order.data ?? order).id;
        state.seen.add(id);
        work([{ id, status: "pending" }]);
      }
      if (/^(order|bill|payment)\./.test(event.type)) billsChanged();
    };
    state.loop = (async () => {
      await refresh();
      let failed = 0;
      while (!state.stopped) {
        const resume = state.lastId ? `?last_event_id=${encodeURIComponent(state.lastId)}` : "";
        const opened = Date.now();
        state.stream = openStream(person, "staff-stream", `/api/v1${biz}/events${resume}`, onEvent);
        await state.stream.ended;
        if (state.stopped) return;
        if (state.connected) state.downSince = Date.now();
        failed = state.connected && Date.now() - opened > 5000 ? 0 : failed + 1;
        state.connected = false;
        state.reconnects += 1;
        await sleep(Math.min(30_000, 1000 * 2 ** failed) * between(0.5, 1));
        if (!state.stopped) void refresh();
      }
    })();
    state.poll = setInterval(() => void refresh(), 60_000);
    return state;
  }

  async function settleBills(person) {
    const settled = new Set();
    while (Date.now() < origin + EVENING - 10_000) {
      await sleep(25_000);
      const open = await call(person, "staff-bills", "GET", `/api/v1${biz}/bills/open?page=1&page_size=100`);
      const active = await call(person, "staff-orders", "GET", `/api/v1${biz}/orders?status=pending,approved,in_kitchen,ready&page=1&page_size=100`);
      if (open.status !== 200 || active.status !== 200) continue;
      const waiting = new Set(active.json.orders.map((order) => order.bill_id));
      const bill = open.json.bills?.find((b) => b.total_amount > 0 && !waiting.has(b.id) && !settled.has(b.id));
      if (!bill) continue;
      settled.add(bill.id);
      const cents = Math.round(bill.total_amount * 100) - Math.round(bill.paid_amount * 100);
      const reply = await persist(
        person, "staff-payment", "POST", `/api/v1/inside/bills/${bill.id}/alternative-payment`,
        {
          headers: { "Idempotency-Key": randomUUID() },
          body: { amount: (cents / 100).toFixed(2), payment_method: "cash", business_confirmation: true },
        },
        (r) => r.status === 200 || r.status === 201,
      );
      if (reply.status === 200 || reply.status === 201) payments.push({ bill: bill.id, cents });
      else problem(`the payment of bill ${bill.id} was refused: HTTP ${reply.status} ${reply.json?.error ?? ""}`, "payment");
    }
  }

  // ---- phones -----------------------------------------------------------------------

  function newPhone(index) {
    const client = newClient();
    const code = tables[index % TABLES];
    const guest = `/api/v1/guest/table/${code}`;
    const phone = { index, connected: false, reconnects: 0, stopped: false, page: "menu", bill: null, busy: false, again: false };

    const readBill = async () => {
      const reply = await call(client, "guest-bill", "GET", `${guest}/bill`);
      if (reply.status === 200) phone.bill = reply.json.bill?.public_token ?? null;
    };
    const readOrders = async () => {
      if (phone.bill) await call(client, "guest-orders", "GET", `/api/v1/guest/bill/${phone.bill}/orders`);
    };
    // After a change on the table: the bill page reads the bill and its orders,
    // the menu page the orders. A phone in a pocket reads nothing.
    const changed = async () => {
      if (random() > 0.6) return;
      if (phone.busy) {
        phone.again = true;
        return;
      }
      phone.busy = true;
      do {
        phone.again = false;
        if (phone.page === "bill" || !phone.bill) await readBill();
        await readOrders();
      } while (phone.again && !phone.stopped);
      phone.busy = false;
    };

    phone.open = async () => {
      await call(client, "guest-page", "GET", `/t/${code}/menu`);
      await call(client, "guest-table", "GET", guest);
      await Promise.all([call(client, "guest-menu", "GET", `${guest}/menu`), readBill()]);
      phone.loop = (async () => {
        while (!phone.stopped) {
          phone.stream = openStream(client, "guest-stream", `${guest}/events`, (event) => {
            if (event.type === "connected") phone.connected = true;
            if (event.type === "table.bill_changed") void changed();
          });
          const { status } = await phone.stream.ended;
          if (phone.stopped) return;
          phone.connected = false;
          phone.reconnects += 1;
          void readBill();
          // A cut stream is opened again by the browser after 3 seconds; after
          // any other answer the page waits 30 to 120 seconds and polls.
          await sleep(status === 200 || status === 0 ? 3000 : between(30, 120) * 1000);
        }
      })();
      let lastPoll = Date.now();
      phone.poll = setInterval(() => {
        if (Date.now() - lastPoll < (phone.connected ? 60_000 : 15_000)) return;
        lastPoll = Date.now();
        if (phone.bill && random() < 0.6) void readBill();
      }, 5000);
    };

    phone.order = async (number, cut) => {
      const items = [];
      const wanted = 1 + Math.floor(random() * 3);
      for (let i = 0; i < wanted; i += 1) {
        const dish = dishes[Math.floor(random() * dishes.length)];
        if (items.some((item) => item.menu_item_id === dish.id)) continue;
        items.push({ menu_item_id: dish.id, menu_item_name: dish.name, quantity: 1 + Math.floor(random() * 2), price: dish.cents / 100 });
        // The cart asks for the price after each change.
        const quote = await call(client, "guest-quote", "POST", `${guest}/order/quote`, { body: { items } });
        if (quote.status === 200) {
          const want = items.reduce((sum, item) => sum + Math.round(item.price * 100) * item.quantity, 0);
          if (Math.round(quote.json.subtotal * 100) !== want) problem(`a quote says ${quote.json.subtotal}, the cart is ${want / 100}`, "quote");
        }
        await sleep(between(0.8, 2) * 1000);
      }
      const cents = items.reduce((sum, item) => sum + Math.round(item.price * 100) * item.quantity, 0);
      const record = { key: `night-${number}-${randomUUID().slice(0, 8)}`, cents, attempts: 0, last: "not sent", cut };
      orders.push(record);
      const options = { headers: { "X-Request-Id": record.key }, body: { items } };
      const sent = Date.now();
      while (Date.now() - sent < 120_000) {
        record.attempts += 1;
        const reply = await call(client, record.attempts === 1 ? "guest-order" : "guest-order-again", "POST", `${guest}/order`, {
          ...options,
          cut: cut && record.attempts === 1,
        });
        record.last = `HTTP ${reply.status} ${reply.json?.error ?? reply.error ?? ""}`.trim();
        if (reply.status === 201 || reply.status === 200) {
          record.id = reply.json.order.id;
          record.bill = reply.json.bill.id;
          record.replay = reply.json.replay === true;
          record.at = Date.now();
          if (cut && record.attempts === 1) {
            // The reply was faster than the cut. Tap a second time all the same.
            const repeat = await persist(client, "guest-order-again", "POST", `${guest}/order`, options, (r) => r.status === 200);
            record.replay = repeat.json?.replay === true;
            if (repeat.json?.order?.id !== record.id) problem(`order ${record.key} sent twice: first ${record.id}, then ${repeat.json?.order?.id ?? `HTTP ${repeat.status}`}`);
          }
          phone.bill = reply.json.bill.public_token;
          phone.page = random() < 0.5 ? "bill" : "menu";
          return;
        }
        // Only a lost connection, a restart or a limit is worth a second tap.
        if (reply.status >= 400 && reply.status < 500 && reply.status !== 429) return;
        await sleep(Math.min(5000, 1000 * record.attempts));
      }
    };
    phone.stop = () => {
      phone.stopped = true;
      clearInterval(phone.poll);
      phone.stream?.close();
      client.agent.destroy();
    };
    return phone;
  }

  // ---- the night -----------------------------------------------------------------------

  const boards = people.map(dashboard);
  const deadline = Date.now() + 20_000;
  while (!boards.every((b) => b.connected) && Date.now() < deadline) await sleep(200);
  if (!boards.every((b) => b.connected)) throw new Error("the staff streams did not connect within 20 s");

  origin = Date.now();
  const at = (ms) => sleep(Math.max(0, origin + ms - Date.now()));
  const phones = Array.from({ length: PHONES }, (_, index) => newPhone(index));
  const running = [];
  const arrival = Math.min(90_000, EVENING * 0.3);
  const partyArrives = Array.from({ length: TABLES }, () => between(0, arrival - 5000));
  let number = 0;
  let cuts = 0;
  const plan = (phone, when) => {
    number += 1;
    const mine = number;
    const cut = mine % 10 === 0;
    if (cut) cuts += 1;
    running.push(at(when).then(() => phone.order(mine, cut)));
  };
  log(`evening: ${PHONES} phones arrive within ${Math.round(arrival / 1000)} s, one order each; ${people.length} staff streams`);
  const atRestart = Math.min(8, PHONES);
  phones.forEach((phone, index) => {
    const seated = partyArrives[index % TABLES] + between(0, 5000);
    const opened = at(seated).then(() => phone.open());
    running.push(opened);
    // Eight orders are on their way at the moment the backend goes down.
    const when = index < atRestart
      ? RESTART_AT - 3000 + between(0, 5000)
      : between(seated + 8000, EVENING - 12_000);
    plan(phone, when);
  });
  running.push(settleBills(people[1 % people.length]));

  // busy-night.sh restarts the container when it sees the first file and writes
  // the second when Docker is done.
  running.push(at(RESTART_AT).then(async () => {
    log("asking for a restart of the backend, in the middle of service");
    restart.start = Date.now();
    writeFileSync(join(WORK, "restart-please"), "");
    const limit = Date.now() + 180_000;
    while (!existsSync(join(WORK, "restart-done")) && Date.now() < limit) await sleep(200);
    const probe = newClient();
    let healthy = false;
    while (!healthy && Date.now() < limit) {
      healthy = (await call(probe, "health", "GET", "/api/v1/health/ready")).status === 200;
      if (!healthy) await sleep(500);
    }
    probe.agent.destroy();
    if (!healthy) {
      problem("the backend did not come back within 180 s");
      return;
    }
    const back = Date.now();
    restart.end = back + 5000; // Caddy may hold the old address for a moment
    log(`the backend answers again after ${((back - restart.start) / 1000).toFixed(1)} s`);
    // A page that got an error from the proxy waits up to 120 s before it opens
    // its stream again, so that is what "recovered" allows.
    while (Date.now() < back + 135_000 && !(boards.every((b) => b.connected) && phones.every((p) => p.connected))) await sleep(500);
    const lostPhones = phones.filter((p) => !p.connected).length;
    const lostBoards = boards.filter((b) => !b.connected).length;
    if (lostPhones || lostBoards) problem(`135 s after the restart ${lostPhones} phones and ${lostBoards} staff streams were still offline`);
    else log(`all ${phones.length} phones and ${boards.length} staff streams are live again, ${((Date.now() - back) / 1000).toFixed(0)} s after it came back`);
  }));

  await at(EVENING);
  const evening = orders.length;
  log(`rush: ${RUSH_ORDERS} more orders within ${RUSH / 1000} s (${evening} so far)`);
  const rushStart = Date.now();
  for (let i = 0; i < RUSH_ORDERS; i += 1) plan(phones[(i * 41 + 7) % PHONES], EVENING + between(0, RUSH - 5000));
  await at(EVENING + RUSH);
  await Promise.all(running);
  log(`quiet: ${QUIET / 1000} s for the kitchen to finish and the memory to settle`);
  writeFileSync(join(WORK, "quiet"), "");
  await sleep(QUIET);

  // Every dashboard heard of every order of the rush without a reload.
  boards.forEach((board, index) => {
    const missed = orders.filter((o) => o.id && o.at > rushStart && !board.seen.has(o.id)).length;
    if (missed) problem(`staff stream ${index + 1} missed ${missed} orders of the rush`);
  });
  const offline = phones.filter((p) => !p.connected).length + boards.filter((b) => !b.connected).length;
  if (offline) problem(`${offline} streams were offline at the end`);

  nightOver = true;
  for (const board of boards) {
    board.stopped = true;
    clearInterval(board.poll);
    board.stream?.close();
  }
  for (const phone of phones) phone.stop();
  const billTotals = {};
  for (const id of new Set(orders.map((o) => o.bill).filter(Boolean))) {
    const reply = await call(owner, "staff-bill", "GET", `/api/v1/inside/bills/${id}`);
    if (reply.status === 200) billTotals[id] = Math.round(reply.json.bill.total_amount * 100);
    else problem(`bill ${id} could not be read at the end: HTTP ${reply.status}`, "bill-read");
  }
  writeFileSync(RESULTS, JSON.stringify({ business: venue.id, taxPercent: TAX_PERCENT, orders, payments, billTotals }));

  // ---- the numbers ------------------------------------------------------------------------

  const calm = samples.filter((s) => s.kind !== "setup" && s.kind !== "health" && !inRestart(s.start, s.end));
  const during = samples.filter((s) => s.kind !== "setup" && s.kind !== "health" && inRestart(s.start, s.end));
  const percentile = (list, share) => list[Math.min(list.length - 1, Math.ceil(list.length * share) - 1)];
  const p95 = {};
  console.log("\nrequest                 count    p50 ms    p95 ms    max ms");
  for (const kind of [...new Set(calm.map((s) => s.kind))].sort()) {
    const times = calm.filter((s) => s.kind === kind && s.status > 0).map((s) => s.end - s.start).sort((a, b) => a - b);
    if (!times.length) continue;
    p95[kind] = percentile(times, 0.95);
    const cells = [times.length, percentile(times, 0.5), p95[kind], times.at(-1)].map((v) => String(v).padStart(10));
    console.log(`${kind.padEnd(18)}${cells.join("")}`);
  }
  console.log("");

  // The busiest minute, next to the limits per address in guest_rate_limits.go.
  const busiest = (match) => {
    const starts = samples.filter((s) => match(s.kind)).map((s) => s.start).sort((a, b) => a - b);
    let best = 0;
    for (let low = 0, high = 0; high < starts.length; high += 1) {
      while (starts[high] - starts[low] >= 60_000) low += 1;
      best = Math.max(best, high - low + 1);
    }
    return best;
  };
  log(`busiest minute: ${busiest((k) => /^guest-(table|menu|bill|orders|stream)$/.test(k))} guest reads, ` +
    `${busiest((k) => k === "guest-quote")} quotes, ${busiest((k) => k.startsWith("guest-order") && k !== "guest-orders")} orders, ` +
    `${busiest((k) => !["guest-page", "health", "setup"].includes(k))} API requests in all`);

  const count = (list, test) => list.filter(test).length;
  const errors = (list) => list.filter((s) => s.status === 0 && !s.cut && !s.closed);
  log(`during the restart: ${during.length} requests, ${count(during, (s) => s.status >= 500)} answers of 500 or more, ${errors(during).length} lost connections (expected)`);
  log(`phones repeated ${count(orders, (o) => o.attempts > 1)} orders with the same key; ${count(orders, (o) => o.replay)} had already arrived (${cuts} replies were cut on purpose)`);

  const kinds = (list) => [...new Set(list.map((s) => `${s.kind} ${s.status || s.error}`))].slice(0, 6).join(", ");
  const broken = calm.filter((s) => s.status >= 500);
  if (broken.length) problem(`${broken.length} answers of 500 or more outside the restart: ${kinds(broken)}`);
  for (const s of broken.slice(0, 10)) {
    log(`  ${s.kind} ${s.status} at ${new Date(s.start).toISOString()} after ${s.end - s.start} ms, ${Math.round((s.start - restart.end) / 1000)} s after the restart`);
  }
  const limited = samples.filter((s) => s.status === 429);
  if (limited.length) problem(`${limited.length} answers of 429 (too many requests): ${kinds(limited)}`);
  const refused = calm.filter((s) => s.status >= 400 && s.status < 500 && s.status !== 429 && s.kind !== "staff-order-step");
  if (refused.length) problem(`${refused.length} requests were refused: ${kinds(refused)}`);
  // A keep-alive connection can close in the instant it is used again. Browsers
  // hide that; a server that drops connections shows up as more than a few.
  const dropped = errors(calm);
  log(`outside the restart: ${calm.length} requests, ${dropped.length} lost connections`);
  if (dropped.length > calm.length * 0.002) problem(`${dropped.length} connections were lost outside the restart: ${kinds(dropped)}`);
  if (!p95["guest-order"] || !p95["guest-menu"]) problem("there are no order or menu times");
  if (p95["guest-order"] > LIMITS.orderP95) problem(`95% of orders took up to ${p95["guest-order"]} ms, the limit is ${LIMITS.orderP95}`);
  if (p95["guest-menu"] > LIMITS.menuP95) problem(`95% of menus took up to ${p95["guest-menu"]} ms, the limit is ${LIMITS.menuP95}`);
  if (restart.end === Infinity) problem("the backend was not restarted");
  if (EVENING >= 300_000 && payments.length === 0) problem("the staff could not settle a single bill, so payments were not tested");
  if (cuts > 0 && !orders.some((o) => o.replay)) problem("no repeated order was recognised, so the repeat was not tested");
  finish(`p95: order ${p95["guest-order"]} ms (limit ${LIMITS.orderP95}), menu ${p95["guest-menu"]} ms (limit ${LIMITS.menuP95}); no 5xx outside the restart, no 429`);
  process.exit();
}
