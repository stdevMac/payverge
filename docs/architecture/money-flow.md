# Money flow

This page covers how Payverge stores amounts, how a bill is totalled and
split, and how a payment becomes "paid" exactly once. The design decision
behind the storage format is [ADR 0003](../adr/0003-money-as-int64-cents.md).

```mermaid
sequenceDiagram
  participant G as Guest
  participant A as Backend
  participant P as Payment provider
  participant D as Postgres
  G->>A: start checkout for a bill or a split share
  A->>P: create payment (amount converted to the currency's minor unit)
  P-->>G: hosted checkout
  P->>A: signed webhook
  A->>A: verify signature, then claim the webhook event row
  A->>D: BEGIN; SELECT bill FOR UPDATE
  A->>D: insert payment (tx_hash unique), update paid amount and status
  A->>D: milestones, fiscal outbox job (same transaction); COMMIT
  A-->>G: realtime "bill.updated" and "payment.received"
```

## Storage: integer cents

Every settled amount is an `int64` holding major units times 100, whatever
the currency. On a `Bill` that is `Subtotal`, `TaxAmount`,
`ServiceFeeAmount`, `TotalAmount`, `PaidAmount`, `TipAmount` and
`LoyaltyDiscountCents` ([models.go](../../backend/internal/database/models.go),
search `type Bill struct`). Payments, alternative payments, split shares,
ledger entries and payroll use the same unit.

**Prices are the exception.** Menu item prices and `BillItem.Price` are
`float64` major units, because an operator types them that way. They are
converted to cents with `CentsFromMajor` the moment they enter a total.

**On the wire, amounts are dollars.** The JSON encoders in
[models_json.go](../../backend/internal/database/models_json.go) turn cents
into a decimal number (`centsToDollars`) for `Bill`, `Payment`, `Order`,
`AlternativePayment`, `PaymentBreakdown`, delivery orders, ledger entries,
payroll and others. So `"total_amount": 18.64` in a response is `1864` in the
database. The frontend sends dollars too, and the backend parses them with
`ParseDollarStringToCents` or `Float64ToCents`
([convert.go](../../backend/internal/money/convert.go)). Printer payloads use
the same dollar JSON and must not divide again.

## Totals

[bill_totals.go](../../backend/internal/money/bill_totals.go) is the only
place that computes a bill's totals:

- `LineSubtotalCents` prices one line: unit price plus option surcharges,
  times quantity. Discount lines carry their own (negative) subtotal, and the
  children of a bundle count as zero because the price sits on the bundle.
- `PercentageCents` applies a tax or service-fee rate. The rate is kept to a
  thousandth of a percent, so 8.875% stays 8.875%, and the result is rounded
  half-up once: on the final cent, or on the final whole unit in the currencies
  below.
- `BillTotalsCents(subtotal, taxRate, serviceFeeRate, currency)` returns tax,
  fee and gross total. The total is the plain sum of the rows.

**Whole-unit currencies.** Payment providers take no fractions of JPY, KRW, CLP,
PYG, VND and the other zero-decimal currencies, and Mercado Pago takes none of
COP (`ChargesWholeUnits` in
[wholeunit.go](../../backend/internal/money/wholeunit.go)). When the venue's
`default_currency` is one of them, tax, service fee and percentage discounts are
each rounded half-up to a whole unit, a loyalty redemption is rounded down (the
points it does not use stay with the guest), and a delivery tip is rounded to
the nearest unit. Totals are therefore whole as long as menu prices, fixed
discounts and delivery fees are. Other currencies are not affected.

A bill opened before this rule can still owe a fraction. It is repriced like any
other bill when its items change. If a guest pays it in full online first,
`RoundOpenBillToWholeUnits`
([bill_whole_unit.go](../../backend/internal/database/bill_whole_unit.go))
rounds its stored tax and service fee at checkout, records a history event and
publishes `bill.updated`. The bill stays as it is when payments, pending requests
and held split shares already cover its old total, so confirming them still
settles it. Paying a split share never rounds the bill, and paid, closed and
voided bills are never changed.

**Taking a dish off a bill.** Owners, managers and staff who hold the refund
permission (`bills:refund`) may remove a dish, lower its quantity or cancel an
order. Other staff may do so only while the kitchen has not accepted the order
and nothing is paid on the bill. Declining an order that
waits for approval and is not on the bill yet lowers nothing, so they may do that
on a partly paid bill too. Someone who only cooks (`orders:kitchen`, but no
permission to take payments or change bills) may also cancel an accepted order while nothing is
paid, because the kitchen is where a dish turns out to be missing. In every
other case the server answers `403` with the code `manager_required` and the
dashboard says "Ask a manager to remove this". The staff member's own PIN
does not change this. Adding dishes is not limited, except for a price below the
menu: that too needs an owner, a manager or the refund permission.

**The PIN.** The owner needs none. A manager, or anybody else with the refund
permission, confirms every one of these changes with their own PIN, sent as
`X-Manager-Pin`: void, refund, a dish removed or lowered, a cancelled order or
delivery with something on the bill, and a price below the menu. Without a PIN on
their account the answer is `403` `pin_not_set`, and the dashboard asks them to
choose one and goes on. For that first PIN they must have signed in with an
emailed code or an invitation in the last 15 minutes, or type a new emailed code;
otherwise whoever holds an unlocked tablet could choose it. The owner can set a
PIN for anybody in Team, which is also the way when the server sends no email
([manager_pin_first.go](../../backend/internal/server/manager_pin_first.go)).

`BillReductionLimitFor`
([bill_reduction_limit.go](../../backend/internal/server/bill_reduction_limit.go))
decides who is limited; the check itself runs with the bill locked
([database/bill_reduction_limit.go](../../backend/internal/database/bill_reduction_limit.go)),
so a payment or an approval that arrives at the same moment is seen. It covers
the item, order and delivery routes, and a refused attempt stays in the audit
log.

**A whole new list of lines.** `PUT /inside/bills/:bill_id` replaces all lines
of a bill. A client sends `updated_at` as it read it with the bill, and gets
`409` when the bill changed since. For a client that does not send it, the server
refuses with `409` the two lists that can only come from an older bill: one with a
line that was removed or whose order was cancelled, and one that leaves out every
dish of an order
([bill_lines_replace.go](../../backend/internal/database/bill_lines_replace.go)).

**Shares guests hold.** Staff cannot take money that guests are holding for
themselves by accident: the payment window names those shares and asks before it
frees them (`release_held_shares`). While one of them is being paid by card
online the server refuses with `online_checkout_in_progress`. A share that is
being paid in USDC keeps its hold instead, when the payment fits beside it. Staff
can also take the payment of one held share: `split_share_id` names it, and the
payment settles that share, so its guest is not asked again. Only an online
payment of that same share holds it up. Confirming a waiting counter request for
a share waits only for a USDC payment of it: a provider checkout that is paid
after the cash is refunded, a transfer cannot be. Confirming any request,
and recording a payment nobody asked for, also waits for a USDC payment of the
bill, for no share, that would not fit after it. Shares that are being paid in
USDC are left out of what the bill can still take. The tip of the USDC payment
does not count, and another currency is converted back at the rates of the quote.
When several guests have such a quote open, each one is compared on its own.
A share has one waiting counter request; asking again renews it.

## Splitting

[splitting/service.go](../../backend/internal/splitting/service.go)
divides a bill without losing or inventing a cent:

- **Equal split** (`allocateCentsEqual`): everyone but the last person gets
  the rounded-down share, and the last person gets what is left.
- **By item or by amount** (`allocateProportionalCents`): base, tax and
  service fee are each allocated in proportion to what each person ordered,
  with the same last-person remainder, so each of the three sums exactly to
  the bill's figure.

When guests pay their own share, the share is first **held**
([bill_split.go](../../backend/internal/database/bill_split.go)): a
`bill_split_shares` row in state `held` reserves that amount for five minutes,
so two guests cannot pay the same cents. A held share becomes `settled` when
its payment confirms, or `released` or `failed`. A ticker in `main.go`
releases expired holds every minute and pushes the new split state to every
phone at the table.

## Settling a provider payment

Card and wallet payments go through a payment plugin (Stripe, PayPal or
Mercado Pago; see [plugins.md](plugins.md)). The guest pays on the provider's
hosted page. The money is recorded only when the provider's **webhook**
arrives, never when the browser returns.

`handlePaymentWebhook` in
[plugin_handlers.go](../../backend/internal/handlers/plugin_handlers.go):

1. **Resolves the business.** For Stripe Connect it trusts the connected
   account on the event, and refuses an event whose metadata names a
   different business (`403`) or whose account maps to several (`409`).
2. **Verifies the signature** with the provider's webhook secret, before
   writing anything. A missing secret is a `503`, so the provider retries.
3. **Claims the event** in a webhook idempotency table
   ([webhook_events.go](../../backend/internal/database/webhook_events.go)),
   keyed by provider and event ID. A redelivery of a processed event is
   acknowledged and ignored; a redelivery of a failed one is processed again,
   by one worker at a time.
4. **Dispatches on status:**
   - **Paid**: `updateBillPaymentStatus` checks the currency and the
     bill/tip breakdown, then calls `database.ApplyConfirmedPayment`.
   - **Refunded**, fully or partly: `ReversePluginPayment` or
     `PartialReversePluginPayment`
     ([payment_reversal.go](../../backend/internal/database/payment_reversal.go)).
     Both are idempotent. While an operator is refunding the payment from the
     dashboard the webhook answers `503`, so the provider sends it again: by
     then that refund is booked and the event changes nothing, or it failed and
     the event is booked. The books are never reduced twice. A bill that was
     paid stays paid with the lower paid amount, whoever sends the money back
     ([bill_settle.go](../../backend/internal/database/bill_settle.go)).
     Only a payment undone as never made (a double payment of a split share)
     opens it again. When its table or counter already has a new bill, it opens
     without a place and an alert tells staff on which bill to collect
     ([bill_reopen.go](../../backend/internal/database/bill_reopen.go)).
   - **Disputed**: an operator alert only. The money stays settled until the
     provider decides.

`ApplyConfirmedPayment`
([business.go](../../backend/internal/database/business.go)) does all of the
following in one transaction:

- locks the bill row (`SELECT … FOR UPDATE`);
- refuses a payment larger than what is still owed, or on a bill that is no
  longer payable;
- inserts the payment, whose provider transaction ID is unique, so a second
  delivery of the same capture is a no-op (`applied=false`);
- updates `PaidAmount`, `TipAmount` and the bill status;
- records revenue milestones;
- enqueues the fiscal-receipt job through an injected hook (a transactional
  outbox), so a bill can never be paid without its receipt job.

**A capture that cannot settle is refunded.** If the currency does not match
the business, the share was already paid, the breakdown does not add up, or
the bill is closed, the guest has been charged for something the bill cannot
absorb. `autoRefundUnsettleablePluginCapture` refunds it through the provider
and raises an operator alert. If that refund fails, the webhook answers
non-2xx so the provider retries, and a louder alert asks for manual action.
A later "paid" event for a capture that was refunded this way is acknowledged
and never credited, even if the bill was reopened.

**A database error never undoes a payment.** When the payment is on the bill but
its split share could not be marked as paid, the payment stays, the webhook
answers non-2xx, and the redelivery (or the reconciliation of open checkouts)
settles the share.

**A share paid twice is refunded, even after a failure.** The second payment is
taken off the bill and refunded. Until the refund succeeded its checkout stays
pending with the reason in `resolution_reason`, so a redelivery or the
reconciliation sends the same full refund again. A payment the provider reversed
has no such reason and is never refunded this way. If the provider refuses, it is
asked whether the money already went back before staff are asked to refund by
hand. While the second payment could not be taken off, no receipt is printed and
no payment is announced.

**A card refund is claimed first.** Refunding from the dashboard sets the payment
to `refund_pending`, calls the provider, then books the refund. If the process
stops or the database fails in between, the claim can be taken over after 5
minutes. The idempotency key and the amount are the same as in the first attempt,
but providers do not remember a key forever, so the takeover first asks the
provider ([plugin_refund_pending.go](../../backend/internal/handlers/plugin_refund_pending.go)):
already refunded means only the books are finished; not refunded means the same
request is sent again; any other answer refunds nothing and raises an alert.
Cash and manual refunds are one database transaction and have no such state.

### Minor units at the provider boundary

Stored cents are major times 100 for every currency, but providers expect the
currency's real minor unit.
[minorunits.go](../../backend/internal/money/minorunits.go) converts on the
way out (`MinorUnits`) and back (`FromMinorUnits`). Zero-decimal currencies
(JPY, KRW, CLP, VND and others) divide by 100; three-decimal currencies (BHD,
KWD, JOD, OMR, TND and others) multiply by 10. Without it, Stripe would read
¥1,000 (stored as `100000`) as ¥100,000.

## Cash and manual payments

Cash, the restaurant's own card terminal, wallet apps and other
off-platform payments are `AlternativePayment` rows. A guest can ask to pay that way (a pending request
that holds the split share), and staff confirm it.
`CreateConfirmedAlternativePayment` settles it through the same locked
transaction and fiscal hook as a provider payment. A client-supplied
idempotency key, stored as a hash with a unique index per bill, makes a
double-tapped "confirm" button safe. The same transaction writes a
`payment.recorded` event to the bill's history, so the bill shows who took the
payment.

## Crypto (USDC on Base)

Off per business until its owner turns it on; there is no instance-wide
switch. Payverge never holds a private key.

- **The RPC is always there.** `RPC_URL` defaults to the public Base mainnet
  endpoint, so every instance can verify USDC transfers. In production,
  startup refuses an RPC that serves any chain other than Base mainnet
  (chain id 8453). If the RPC cannot be reached at startup, the
  backend starts anyway and keeps trying in the background (every 5 seconds
  at first, then once a minute). Until it answers, guests are not offered USDC
  (`features.crypto_payments` is `false`), a transfer that was already sent
  gets a retryable `503 verification_unavailable`, and refund checks wait. If
  a production RPC then turns out to serve another chain, USDC stays off and
  the log says so.
- **A business opts in.** Guest crypto routes answer `422 plugin_unavailable`
  until the owner enables the `usdc_payment` plugin and sets a settlement
  wallet ([payments.go](../../backend/internal/handlers/payments.go),
  `requireGuestCryptoPlugin`). To remove a wallet, the owner's update
  (`PUT /inside/businesses/:id`) must carry `clear_settlement_address` or
  `clear_tipping_address`; a blank address means "unchanged".

- **Quote, then pay.** The guest asks for a quote
  (`POST /guest/bill/:bill_token/crypto-quote`), sends USDC from their own
  wallet to the business's settlement address, and submits the transaction
  hash (`…/crypto-payment`,
  [payments.go](../../backend/internal/handlers/payments.go),
  `ProcessCryptoPayment`). The page reports when it opens the wallet
  (`…/crypto-quote/submitted`). From then until the quote and its two minutes
  of grace are over, staff cannot void the bill or merge it into another. A
  quote whose wallet was never reported counts for its first five minutes.
- **Staff's way out.** A guest could ask for one quote after another and so
  keep the bill open for good. The void or merge that is refused therefore also
  pauses USDC on the bill for 45 minutes (`CryptoQuotePauseDuration`): no new
  quote, and no wallet opens for one already given out
  (`409 crypto_payments_paused`). The bill's history records it as
  `bill.crypto_paused`. A transfer already sent still pays the bill. After 32
  minutes at most, no quote can be paid any more and the void or merge goes
  through.
- **A share of a split bill.** The quote stores the share it pays
  (`crypto_payment_quotes.split_share_id`; empty for one that pays what nobody
  reserved). Opening the wallet keeps the share held for as long as a transfer
  can still settle, and is refused when the share is gone. A staff payment that
  is refused because of a quote pauses USDC for that share only, for the same 45
  minutes, so the rest of the table can go on paying. The third such pause on a
  bill covers the whole bill: a guest who keeps taking new shares does not keep
  staff waiting either.
- **The tip of a quote.** One transfer carries the bill part and the tip. The
  quote stores the tip apart (`crypto_payment_quotes.tip_cents`, in the currency
  of the bill), so that staff are held up only by the bill part. It is empty for
  a quote from before the upgrade, which then counts with its whole worth.
- **Verification.**
  [blockchain/service.go](../../backend/internal/blockchain/service.go)
  reads the receipt and requires a successful USDC `Transfer` to the expected
  address for the exact amount in micro-USDC, mined after the quote was
  issued, with at least three confirmations (`USDC_MIN_CONFIRMATIONS`). It
  then settles through `ApplyConfirmedPayment`, with the transaction hash as
  the idempotency key.
- **Reorg watch.** [reorgwatch](../../backend/internal/services/reorgwatch/reconciler.go)
  re-reads recently confirmed transfers against the canonical chain
  (`REORG_FINALITY_WINDOW_MIN`, 30 minutes by default) and raises a
  high-priority alert if one disappears. It does not reverse the ledger on
  its own.
- **Refunds.** An operator creates and approves a refund in the dashboard,
  signs and sends it from their own wallet, and submits the hash. The
  [cryptorefund](../../backend/internal/services/cryptorefund/worker.go)
  worker verifies the outbound transfer and applies the refund and the fiscal
  credit note exactly once.

## Lock order

Postgres ends one of two transactions that wait for each other, and a guest or
a waiter then sees an error. So every transaction takes its row locks in this
order. It may skip steps, but never goes back:

1. `tables`, by ascending id (`counters` directly before step 7)
2. `bills`, by ascending id
3. `delivery_orders`, then `orders`, then the driver
4. `payments` and `alternative_payments`, then `bill_split_shares`
5. `inventory_recipes` by ascending id, then `inventory_items` by ascending id
6. the open cash register session; `customer_businesses`, then `customer_visits`
7. `business_sequences`: the bill number, then the order number
8. `businesses`, then `business_revenue_aggregates`

Things to know when you add a step:

- An order can write recipes. It corrects dish ids that the menu no longer has,
  also when a waiter only opens a bill. So a new bill is stored, and its number
  taken, after the menu check. A number stays locked until the commit.
- Putting stock back writes the venue's row. Whoever puts back more than one
  line locks all of the orders' stock first (`lockStockOfOrdersTx`), not line by
  line.
- Every insert that refers to a venue takes `FOR KEY SHARE` on its row. A
  transaction that inserts first and then locks the venue with `FOR UPDATE`
  waits for every other one that did the same. Use `FOR NO KEY UPDATE`, as
  `lockBusinessMilestoneAggregationTx` does. `FOR UPDATE` is for the settings
  that must keep new bills out, such as a currency change, and the bills come
  before it.
- A history row takes `FOR KEY SHARE` on its bill, so whoever writes one locks
  the bill at the start.

The tests run these at the same moment on Postgres:
`money_lock_order_pg_test.go` in `internal/database` and
`ordering_lock_order_postgres_test.go` in `internal/services`.

## Known limitations

- **Prices are floats.** Menu and line prices are `float64` until they reach
  a total. Rounding is controlled at that point, but a price such as `0.1 +
  0.2` is still a float until then.
- **One currency per business.** A bill takes its currency from its business.
  There is no multi-currency bill and no FX conversion.
- **One chain, one token.** Crypto settlement is USDC on Base.
- **Crypto cannot be switched off for the whole instance.** Leaving the
  `usdc_payment` plugin off for every business is the only way to keep it
  unused. `GET /api/v1/instance` reports `features.crypto: true` whenever an
  RPC URL is set, which the default makes always.
- **Reorgs alert, they do not unwind.** A reorged payment needs an operator
  decision.
- **Provider webhooks are the source of truth.** If a provider cannot reach
  `${PUBLIC_URL}/api/v1/webhooks/...`, payments stay pending until its retry
  succeeds or the reconciliation scheduler polls the provider.
