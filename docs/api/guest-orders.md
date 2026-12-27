# Guest orders API

Public endpoints that let a guest order from a table's QR code. No login is
needed. The table code in the URL identifies both the table and the venue.

There is no OpenAPI spec for the Payverge API yet. This page is the reference
for these endpoints.

## Endpoints

| Method | Path | Notes |
|---|---|---|
| `POST` | `/api/v1/guest/table/{code}/order/quote` | Prices a cart without creating anything. |
| `POST` | `/api/v1/guest/table/{code}/order` | Creates the order. Requires `X-Request-Id`. |
| `POST` | `/api/v1/guest/table/{code}/orders/{orderId}/cancel` | Cancels a guest order while it is still pending. |

Orders and cancellations share a limit of 240 requests per minute per client IP,
together with waiter calls and payments; one table may use half of it. Operators
can change it with `GUEST_ORDER_RATE_LIMIT_REQUESTS_PER_MINUTE`. Quotes have
their own limits: 300 per minute per client IP and 120 per table. A refused
request gets a `429` with `retry_after` in seconds.

## Create an order

```http
POST /api/v1/guest/table/T7-4KQ9/order
Content-Type: application/json
X-Request-Id: 3f1c9a4e-7b2d-4c8e-9f10-2a6b5d4e3c21

{
  "bill_id": 812,
  "items": [
    { "menu_item_id": "item1", "menu_item_name": "Coffee", "quantity": 2, "price": 3.5,
      "special_requests": "oat milk" }
  ],
  "notes": "",
  "promo_code": ""
}
```

- `bill_id` is optional. Leave it out, or send `0`, to open a new bill for the
  table. If you send it, the bill must be open and belong to this table.
- `items[].price` is informational. The server re-prices every line from the
  menu.
- `expected_total` is optional: the quoted total the guest agreed to, in the
  same unit as `quote.total`. If the order costs more now, nothing is created
  and the answer is `409 price_changed`. A cheaper order goes through.
- `replaces_request_ids` is optional: the `X-Request-Id`s of this phone's earlier
  orders that got no answer, at most 20. See [A changed cart](#a-changed-cart-after-a-lost-answer).
- A dish with required options needs all of them in `items[].options`. Staff
  orders are not held to this.
- `notes` and each `special_requests` can be at most 500 characters.

### X-Request-Id is the idempotency key

`X-Request-Id` is **required**, because it is what makes ordering safe to
retry. Guests on restaurant Wi-Fi often time out after the server has already
saved the order. With the same id, a retry returns that original order instead
of creating a second one.

The rules:

- Generate a **new** id for each order the guest places. A UUID is
  recommended. The web client uses `crypto.randomUUID()`.
- **Reuse** the same id when retrying that order. This applies to network
  errors, timeouts and 5xx responses.
- The id can be at most **64 bytes**, after leading and trailing whitespace is
  trimmed. Any characters are accepted.
- Ids are unique per venue. An id that was already used at another table of the
  same venue is rejected with `409 idempotency_conflict`.
- A replay returns the original order **as it was first created**, even if the
  retried body is different. To change the cart, use a new id.

### A changed cart after a lost answer

When an order got no answer and the guest then changes the cart, the new order needs
a new id. Send the old id in `replaces_request_ids`, or the table can end up with both
orders:

- If the old order was placed, nothing new is created and the answer is
  `409 previous_order_placed`, with the old order in `bill`, `order` and `quote` and its
  id in `request_id`. Tell the guest, then send the new order without that id if they
  still want it. `bill`, `order` and `quote` are missing when staff moved the bill to
  another table.
- If it was not placed, the new order is created. Should the old request still arrive
  later, it gets `409 order_replaced`.
- A cancelled order does not count.

The response always carries an `X-Request-Id` header. It echoes your id when
the id is 1–64 characters of `[A-Za-z0-9-]`. Otherwise the header holds a
server-generated trace id. This is for log correlation only: the idempotency
key is always the header you sent.

### Responses

| Status | Meaning |
|---|---|
| `201 Created` | The order was created. |
| `200 OK` | Replay: an order already exists for this `X-Request-Id`, and it is returned unchanged. |

```json
{
  "bill": { "...": "public bill projection" },
  "order": { "...": "the order" },
  "quote": { "...": "cent-exact price breakdown" },
  "replay": false,
  "duplicate": false
}
```

`duplicate` is a legacy alias of `replay`.

### Errors

Errors are JSON with `error` and, on every guest-facing failure, a stable
`code`. The guest frontend localizes errors by `code`. The X-Request-Id errors
also carry an English `message` for API clients.

| Status | `code` | When |
|---|---|---|
| 400 | `request_id_required` | The `X-Request-Id` header is missing or blank. `error` is `missing_request_id`. |
| 400 | `request_id_invalid` | `X-Request-Id` is longer than 64 bytes. `error` is `invalid_request_id`. |
| 400 | `text_too_long` | `notes` or `special_requests` is over 500 characters. |
| 400 | `VALIDATION_INVALID_INPUT` | The body is malformed or an item is invalid. |
| 403 | `business_unavailable` | A server administrator suspended or closed the venue. |
| 400 | `option_required` | An option that the menu marks as required was not chosen. Sent `options` count only with the menu's `id` and `name`. The delivery quote and order check the same. |
| 404 | (none) | Unknown table code. |
| 409 | `ordering_disabled` | The venue has turned off guest ordering. |
| 409 | `business_closed` | The venue is closed now by its opening hours or a special date. A service that runs past midnight takes orders until it ends, also on a date marked closed. |
| 409 | `bill_not_open` | `bill_id` refers to a paid, closed or voided bill. Open and partly paid bills take orders. |
| 409 | `bill_payment_in_progress` | Guests are paying everything still owed at this moment: split shares held and payments started in the last 5 minutes cover the balance. Retry with the same `X-Request-Id` in a few minutes. |
| 409 | `item_not_orderable` | One or more items are sold out, hidden, or ordered in a larger quantity than the stock covers (reason `insufficient_stock`, only when the inventory setting `availability_sync_mode` is `hard_block`; the default is `warn`). `details.items` lists them. |
| 409 | `price_changed` | The order costs more than `expected_total`. `quote` holds the new prices. Show them, and send the order again when the guest agrees. |
| 409 | `idempotency_conflict` | The `X-Request-Id` was already used at another table of the same venue. |
| 409 | `previous_order_placed` | An order named in `replaces_request_ids` was placed after all. Nothing new was created. |
| 409 | `order_replaced` | A later order named this `X-Request-Id` in `replaces_request_ids`, so this one is not placed any more. |
| 429 | (none) | Rate limited. |
| 503 | `order_unconfirmed` | The database failed and did not say whether the order was stored. **Do not tell the guest that it was not placed.** Send it again with the same `X-Request-Id`: the answer is the stored order, or a new one. |

The two `X-Request-Id` errors look like this:

```json
{
  "error": "missing_request_id",
  "code": "request_id_required",
  "message": "The X-Request-Id header is required. Send a new unique id (a UUID is recommended) for each order and reuse it when retrying that order, so the order is created at most once."
}
```

```json
{
  "error": "invalid_request_id",
  "code": "request_id_invalid",
  "message": "The X-Request-Id header must be at most 64 bytes (a UUID is 36). Send a shorter unique id for each order."
}
```

Both are checked before any order is written, so retrying them is safe.

## Following an order

`GET /api/v1/guest/bill/{token}/orders` lists the orders of a bill. An order that
ended early has the status `cancelled`:

- `cancelled_by_guest: true` means that a guest at the table cancelled it.
- `cancel_reason: "bill_closed"` means that it only ended together with its bill.
- Otherwise the restaurant turned it down, and `cancel_reason` holds its words. With
  `approved_at` set, it had accepted the order before.

## Asking for the bill

"Ask for the bill" on the bill page is a service call with the reason `check`
(`POST /api/v1/guest/table/{code}/service-call`) and nothing else. It never reserves
the balance, so the table can still order, split or pay. Staff who may read bills see
what the table owes with the call: `GET /api/v1/inside/businesses/{id}/alerts` answers
with the current `amount_due` of such a call. After a call was handled, the table waits
2 minutes for the next one, but it can ask for the bill at once when the last call was
for something else. A table has one open call: a later one, for water for example,
replaces it, and the page then offers to ask again. `GET` and `POST` answer with
`asked_at`, the time the table asked. The page shows it, also after a reload. A paid
bill ends the call.

## Menu language

`GET /api/v1/guest/table/{code}/menu?language=ja` and the storefront menu return
names and descriptions in the requested language. A text without a translation
comes back in English when the venue has an English translation, and as the
restaurant wrote it otherwise.

## Delivery quote

`POST /api/v1/businesses/{id}/delivery/quote` answers whether a venue delivers
to an address, and at what price. It creates nothing.

- With only `delivery_address`, it returns the fee, times and minimums.
- With `items` (the same shape as an order's `items`) and an optional
  `promo_code`, the server prices the cart. The response then has a `pricing`
  object: `subtotal`, `discount`, `net_subtotal`, `tax` and `service_fee`.
  `order_subtotal` in the request is ignored in that case.

The order minimum and the free-delivery amount compare against `subtotal`, the
price **before** discounts. An automatic offer therefore never pushes an order
below the minimum. Tax and the service fee are charged on `net_subtotal`.
Placing the order (`POST /api/v1/businesses/{id}/delivery/orders`) uses the same
rules.

Quotes are limited to 60 requests per minute and orders to 30 for each client, counted
separately. A dish that is sold out returns `400` with the code
`item_unavailable` from both.

## Source

- Handler: `backend/internal/server/guest_handlers.go` (`CreateGuestOrder`).
- Request-id validation: `backend/internal/server/guest_request_id.go`.
- Checkout and replay: `backend/internal/services/guest_checkout.go`.
- Tests: `backend/internal/server/guest_request_id_test.go`.
