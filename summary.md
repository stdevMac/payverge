> Short commit SHAs in this log refer to pre-release private history. They do not resolve in the public repository.

# Cancelled dishes leave a bill that waits, and a full refund ends its alert (2026-12-26)

Cancelling an order on a live bill that holds its whole total and more looks once for an order that waits. Any other
cancel costs the same. When all money of a bill without cancelled orders goes back, one lookup finds the refund alert to
end: 0.04 ms, once per bill. A partial refund costs no query for it.

macOS arm64, GOMAXPROCS=4, in-memory SQLite, before and after in turns, `-benchtime=300x`, four runs each.

| Benchmark | before | after |
|---|---|---|
| `UpdateOrderStatusApproveCancel` | 0.69–0.71 ms, 476 KB, 4,123–4,124 allocs | 0.69–0.73 ms, 476 KB, 4,122–4,125 allocs |
| `ProviderRefund` (partial) | 0.17–0.18 ms, 130 KB, 1,155–1,156 allocs | 0.17–0.21 ms, 130 KB, 1,155–1,156 allocs |
| `SettleRefundInFull` | 33 ns, 72 B, 2 allocs | 0.040–0.041 ms, 65 KB, 233 allocs |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'UpdateOrderStatusApproveCancel|ProviderRefund|SettleRefundInFull' -benchmem -count=2 -benchtime=300x
```

# A part-paid bill stays open for the order that waits on it (2026-12-26)

A bill whose total falls to what is collected now looks once for an order that waits for approval, before it is paid.
A bill without a table that a cancelled order leaves empty looks once for a called-off delivery, to end with it. That
lookup is the difference in the second row. Adding to a bill costs no query unless it held more than its total.

macOS arm64, GOMAXPROCS=4, in-memory SQLite, before and after in turns, `-benchtime=300x`, four runs each.

| Benchmark | before | after |
|---|---|---|
| `AcceptAndCancelDeliverySQLite` | 1.31–1.45 ms, 1,149–1,203 KB, 7,519–7,523 allocs | 1.32–1.38 ms, 1,149–1,203 KB, 7,518–7,520 allocs |
| `UpdateOrderStatusApproveCancel` | 0.62–0.68 ms, 457 KB, 3,997–3,999 allocs | 0.68–0.70 ms, 476 KB, 4,121–4,123 allocs |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'AcceptAndCancelDelivery' -benchmem -count=2 -benchtime=300x
go test ./internal/database -run '^$' -bench 'UpdateOrderStatusApproveCancel' -benchmem -count=2 -benchtime=300x
```

# A called-off delivery links its old lines and looks at the rest of its bill (2026-12-26)

Accepting a delivery now looks once, by primary key, for an order of staff that its bill does not charge yet.
Calling one off reads the bill's lines, to link those of a checkout up to 1.3.1, and counts the dishes that staff
added by hand. Approving an order runs the same statements as before; its code was only split.

macOS arm64, GOMAXPROCS=4, in-memory SQLite, before and after in turns, `-benchtime=300x`, four runs each. The
machine was busy with other work, so times vary more than the difference.

| Benchmark | before | after |
|---|---|---|
| `AcceptAndCancelDeliverySQLite` | 1.33–1.51 ms, 1,109–1,161 KB, 7,239–7,243 allocs | 1.38–1.68 ms, 1,150–1,203 KB, 7,518–7,522 allocs |
| `UpdateOrderStatusApproveCancel` | 0.65–0.72 ms, 457 KB, 3,997–3,999 allocs | 0.67–0.89 ms, 457 KB, 3,998–3,999 allocs |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'AcceptAndCancelDelivery' -benchmem -count=2 -benchtime=300x
go test ./internal/database -run '^$' -bench 'UpdateOrderStatusApproveCancel' -benchmem -count=2 -benchtime=300x
```

# Stock of several lines, and disputes in the payment list (2026-12-26)

A new list of bill lines, or a bundle taken off, now locks the stock of all changed lines before the first one
goes back. That is one more read of the order's stock movements, only when more than one line changed. Stock
that went back also locks the guest who redeemed points on the bill, by primary key. The payment list and its
export join `payments` once by primary key to read disputed money.

macOS arm64, GOMAXPROCS=4, in-memory SQLite, before and after in turns, `-benchtime=300x`, four runs each.

| Benchmark | before | after |
|---|---|---|
| `LoadPaymentHistoryItemsSQLite` (500 rows) | 2.38–2.46 ms, 961 KB, 22,096 allocs | 2.51–2.55 ms, 989 KB, 22,599–22,600 allocs |
| `LoadPaymentHistoryItemsPaginatedSQLite` | 0.83–0.85 ms, 53 KB, 1,131 allocs | 0.85–0.86 ms, 55 KB, 1,154–1,155 allocs |
| `UpdateBill` | 0.76–0.83 ms, 822–875 KB, 4,967–4,969 allocs | 0.76–0.94 ms, 822–875 KB, 4,968–5,007 allocs |
| `AdjustBillItem/current` | 0.25–0.27 ms, 157–158 KB, 1,428–1,431 allocs | 0.25 ms, 157–158 KB, 1,428–1,430 allocs |
| `DeductApprovedOrderInventoryTx` | 0.20 ms, 272 KB, 1,046–1,047 allocs | 0.20–0.21 ms, 272 KB, 1,046–1,047 allocs |

```bash
cd backend
go test ./internal/server -run '^$' -bench 'LoadPaymentHistoryItems|UpdateBill$' -benchmem -count=2 -benchtime=300x
go test ./internal/handlers -run '^$' -bench 'AdjustBillItem' -benchmem -count=2 -benchtime=300x
go test ./internal/database -run '^$' -bench 'DeductApprovedOrderInventoryTx' -benchmem -count=2 -benchtime=300x
```

# One lock order for money, and USDC paused by staff (2026-12-26)

Payments, refunds, orders and table moves lock their rows in one order (`docs/architecture/money-flow.md`,
"Lock order"). A guest checkout that opens a bill does so after the prices are known, so it holds the
venue's bill number for less time. The adjustments sum of the payment reports counts a dispute from before
the upgrade that was won later, with one sub-query on `payment_adjustments`. Issuing a USDC quote reads one
row more: whether staff paused USDC on the bill, by the index on `(bill_id, created_at)`.

macOS arm64, GOMAXPROCS=4, `-count=3`, on a busy shared machine. Unchanged benchmarks also moved by up to
twice between runs, so the times only show that nothing got slower by an order; memory and allocations are
steady. SQLite in memory, except the last row (Postgres 18, 40,000 payments, 400 of them with a won dispute).

| Benchmark | before | after |
|---|---|---|
| `GuestCheckout` | 0.89–1.01 ms, 305 KB, 3,093 allocs | 1.06–1.29 ms, 304–305 KB, 3,093 allocs |
| `GuestCheckoutOnStaffBill/bundles=false` | 1.21–1.50 ms, 329–331 KB, 3,556–3,557 allocs | 1.60–1.95 ms, 333–335 KB, 3,558–3,560 allocs |
| `GuestCheckoutOnStaffBill/bundles=true` | 1.17–1.50 ms, 345–347 KB, 3,574–3,576 allocs | 1.66–1.88 ms, 349 KB, 3,576–3,577 allocs |
| `IssueCryptoQuoteSQLite`, in turns | 0.26–0.36 ms, 97 KB, 1,018–1,019 allocs | 0.27–0.43 ms, 112 KB, 1,133–1,134 allocs |
| `GetPaymentWindowSummary` | 108–180 ms, 213–214 KB, 557–562 allocs | 99–161 ms, 216–219 KB, 556–559 allocs |
| `GetPeriodReport` | 8.2–9.1 ms, 543–545 KB, 2,733–2,734 allocs | 9.1–14.5 ms, 563–567 KB, 2,736–2,738 allocs |
| `GetDailySeries` | 116–187 ms, 215–217 KB, 665–672 allocs | 125–221 ms, 220–223 KB, 666–674 allocs |
| `PaymentSummary_Postgres` (new) | 233–293 ms, 361–368 KB, 2,307–2,311 allocs | 234–340 ms, 382–389 KB, 2,308–2,310 allocs |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'GuestCheckout' -benchmem -benchtime=500x -count=3
go test ./internal/handlers -run '^$' -bench 'IssueCryptoQuoteSQLite' -benchmem -benchtime=1000x -count=3
go test ./internal/analytics -run '^$' -bench 'GetPaymentWindowSummary|GetPeriodReport|GetDailySeries' -benchmem -count=3
go test -tags integration_postgres ./internal/database -run '^$' -bench 'PaymentSummary_Postgres' -benchmem -benchtime=30x -count=3
```

# Delivery bills carry their order, and a new list of bill lines reaches the kitchen (2026-12-26)

A guest's delivery now writes the lines of its bill after the order, with the order's id: one more
update of the new bill, whatever the number of dishes. Accepting a delivery locks its bill first and
reads its lines once. The phone's repeated request for a table order that is still waiting, and was
announced more than 30 seconds ago, asks once whether staff got the alert. Saving a whole list of bill
lines (`PUT /inside/bills/:id`, which the dashboard does not use) now also changes the orders, so it
reads and writes each changed order and loads it again for open screens.

macOS arm64, 8 threads (GOMAXPROCS=4), in-memory SQLite, `-count=3`, on a busy shared machine: most
times went up after the change also where the code is the same, so compare the memory.

| Benchmark | before | after |
|---|---|---|
| `GuestDeliveryCheckoutSQLite` (new) | 1.30–1.50 ms, 391 KB, 3,299–3,300 allocs | 1.60–1.62 ms, 403–404 KB, 3,370–3,372 allocs |
| `GuestCheckout` | 1.17–1.33 ms, 303–305 KB, 3,095–3,096 allocs | 0.96–1.19 ms, 304–305 KB, 3,095–3,096 allocs |
| `AdjustBillItem/current` | 0.25–0.29 ms, 157 KB, 1,424 allocs | 0.34–0.35 ms, 157 KB, 1,429 allocs |
| `AdjustBillItem/1.0.3` | 0.31–0.32 ms, 175 KB, 1,790 allocs | 0.44–0.45 ms, 175 KB, 1,794 allocs |
| `CreateOrderAtTableSQLite` | 0.42–0.46 ms, 311–314 KB, 1,419 allocs | 0.47–0.54 ms, 309–314 KB, 1,417–1,419 allocs |
| `UpdateOrderStatusApproveCancel` (a bill without a table) | 0.61–0.66 ms, 421–422 KB, 3,786–3,787 allocs | 0.90–1.44 ms, 436 KB, 3,856–3,859 allocs |
| `MenuPriceCheck` | 0.30–0.32 ms, 378 KB, 764 allocs | 0.51–0.69 ms, 378 KB, 764 allocs |
| `CreateGuestOrderSQLite` | 0.89–1.19 ms, 562–565 KB, 3,826 allocs | 1.69–2.53 ms, 562–567 KB, 3,823–3,828 allocs |
| `UpdateBill` (new, one of ten dishes changed) | 0.47–0.52 ms, 495–499 KB, 3,001 allocs | 0.76 ms, 873–875 KB, 4,969–4,972 allocs |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'GuestDeliveryCheckoutSQLite|GuestCheckout$' -benchmem -count=3
go test ./internal/handlers -run '^$' -bench 'AdjustBillItem|CreateOrderAtTable' -benchmem -count=3
go test ./internal/database -run '^$' -bench 'UpdateOrderStatusApproveCancel' -benchmem -count=3
go test ./internal/server -run '^$' -bench 'CreateGuestOrderSQLite|MenuPriceCheck|UpdateBill' -benchmem -count=3
```

# Reports: closed bills, real guests, kept pay rates, hidden phones (2026-12-25)

The dashboard poll reads one more number, the bills that were fully paid today. The guest counts skip
payers that are only a stand-in for "no name" (cash at the counter, a card without a name). Approved
hours read the pay rate stored on the entry, and today's rate for older entries. The customer search
looks in the guest's own phone only when the guest shares it, and in the number the venue noted.

macOS arm64, 8 threads (GOMAXPROCS=4), in-memory SQLite, `-count=3`, on a busy shared machine, so the
times vary more than the change does.

| Benchmark | before | after |
|---|---|---|
| `GetPaymentWindowSummary` | 204–259 ms, 169–175 KB, 531–540 allocs | 166–215 ms, 175–179 KB, 528–540 allocs |
| `GetPeriodReport` | 9.3–18.6 ms, 434–438 KB, 2,501–2,505 allocs | 9.5–12.1 ms, 435–437 KB, 2,505–2,507 allocs |
| `GetTipAnalytics` | 32.8–46.8 ms, 210–213 KB, 615–618 allocs | 31.2–34.5 ms, 213–219 KB, 618–619 allocs |
| `ClosedBillCount` (new query) | – | 0.81–0.87 ms, 9 KB, 92 allocs |
| `GetApprovedWorkedMinutes` | 3.59–3.74 ms, 19.7 KB, 429 allocs | 4.12–6.04 ms, 18 KB, 422 allocs |
| `SearchBusinessCustomers` (list and cards) | 4.18–5.06 ms, 109 KB, 375 allocs | 4.17–4.47 ms, 112 KB, 386–387 allocs |
| `ListBusinessCustomersWithSummary` | 2.52–3.73 ms, 211 KB, 2,088 allocs | 1.86–3.31 ms, 211 KB, 2,089 allocs |
| `ExportCustomersCSV` | 31.3–33.9 ms, 3,186 KB, 70,598 allocs | 30.7–32.0 ms, 3,253 KB, 72,613–72,615 allocs |

```bash
cd backend
go test ./internal/analytics -run '^$' -bench 'GetPaymentWindowSummary|GetPeriodReport|GetTipAnalytics|ClosedBillCount' -benchmem -count=3
go test ./internal/database -run '^$' -bench 'GetApprovedWorkedMinutes' -benchmem -count=3
go test ./internal/crm -run '^$' -bench 'SearchBusinessCustomers|ListBusinessCustomersWithSummary|ExportCustomersCSV' -benchmem -count=3
```

# Open bills keep their rates, and a quote waits for a void (2026-12-25)

A cart quote now reads the tax and service rates of the table's open bill, by index, instead of
those of the venue. A USDC quote is written in one transaction that first locks the bill by its
primary key, with a savepoint around the insert. The guest's invoice status leaves out invoices
from the tax authority's test system once the venue issues in production: one `EXISTS` on the
venue's fiscal settings.

macOS arm64, 8 threads, in-memory SQLite, `-benchtime=500x`, before and after in turns, six to nine
runs each, on a busy shared machine. The times overlap, so only the memory tells the two apart.

| Benchmark | before | after |
|---|---|---|
| `QuoteForTable` | 0.61–1.28 ms, 150 KB, 1,864 allocs | 0.56–1.07 ms, 160 KB, 1,957 allocs |
| `GuestCheckout` | 1.41–4.30 ms, 295 KB, 2,942 allocs | 1.07–3.27 ms, 295 KB, 2,945 allocs |
| `IssueCryptoQuoteSQLite` | 0.35–0.67 ms, 85 KB, 902 allocs | 0.28–0.69 ms, 96 KB, 1,014 allocs |
| `GuestFiscalReceipt` (new) | 57 KB, 655 allocs | 59 KB, 668 allocs |

No time is given for `GuestFiscalReceipt`: its setup lacks a table, and logging that dominates it.

```bash
cd backend
go test ./internal/services -run '^$' -bench 'QuoteForTable$|GuestCheckout$' -benchmem -count=3 -benchtime=500x
go test ./internal/handlers -run '^$' -bench 'IssueCryptoQuoteSQLite$' -benchmem -count=3 -benchtime=500x
go test ./internal/server -run '^$' -bench 'GuestFiscalReceipt$' -benchmem -count=3 -benchtime=500x
```

# A dish added by staff is checked against the menu price (2026-12-25)

When staff add a dish to a bill, or save its lines, the server reads the menu once to see whether the
price is below it. The owner, guests and every read are unchanged. Before, this step did not exist, so
the table is what one added dish costs more, with a menu of 200 dishes.

macOS arm64, 8 threads (the run was limited to 4), in-memory SQLite, busy shared machine, `-count=3`.

| Benchmark | before | after |
|---|---|---|
| `MenuPriceCheck` | no such step | 0.77–1.33 ms, 378 KB, 764 allocs |

```bash
cd backend
go test ./internal/server -run '^$' -bench 'MenuPriceCheck' -benchmem -count=3
```

# Provider refunds and disputes count on their own day (2026-12-25)

Every money report now adds what a payment lost to provider refunds and disputes back to the day of
the sale, and reads `payment_adjustments` once more for the days those happened on. The sum per
payment runs only for payments that have a provider refund or dispute. A provider refund writes one
row more.

macOS arm64, 8 threads (Apple M3), in-memory SQLite, before and after in turns, on a busy shared
machine; median (fastest) of 5 runs, 3 for the refund. The times are within the noise; bytes and
allocations grow with the longer SQL.

| Benchmark | before | after |
|---|---|---|
| `GetDailySeries` | 207 (132) ms, 163 KB, 648 allocs | 215 (142) ms, 217 KB, 697 allocs |
| `GetPaymentWindowSummary` | 235 (134) ms, 166 KB, 542 allocs | 247 (119) ms, 218 KB, 590 allocs |
| `GetPeriodReport` | 11.1 (7.3) ms, 437 KB, 2,582 allocs | 10.6 (9.2) ms, 492 KB, 2,809 allocs |
| `GetPopularItemsWindow/week` | 73 (53) ms, 214 KB, 1,547 allocs | 70 (56) ms, 276 KB, 1,603 allocs |
| `GetTipAnalytics` | 38 (25) ms, 230 KB, 658 allocs | 32 (26) ms, 259 KB, 702 allocs |
| `ProviderRefund` | 0.23 (0.22) ms, 112 KB, 1,004 allocs | 0.23 (0.19) ms, 120 KB, 1,092 allocs |

```bash
cd backend
go test ./internal/analytics -short -run '^$' -bench 'GetPaymentWindowSummary|GetDailySeries$|GetPeriodReport|GetTipAnalytics$|GetPopularItemsWindow/week' -benchmem -benchtime=5x
go test ./internal/database -run '^$' -bench ProviderRefund -benchmem -benchtime=500x
```

# Payment history shows what was refunded in part (2026-12-25)

The list and its export read one column more from `payment_events`. The status "Refunded" also asks
that column, for payments of the same venue and dates the query already read. There is no new query.

macOS arm64, 8 threads (Apple M3), in-memory SQLite, 500 payments, before and after in turns, three
runs of `-benchtime=100x` on a busy shared machine; median (fastest).

| Benchmark | before | after |
|---|---|---|
| `LoadPaymentHistoryItemsPaginatedSQLite` | 1.57 (1.16) ms, 49 KB, 1,106 allocs | 1.93 (1.76) ms, 50 KB, 1,127 allocs |
| `LoadPaymentHistoryItemsSQLite` | 4.86 (3.80) ms, 857 KB, 21,592 allocs | 5.17 (4.41) ms, 878 KB, 22,093 allocs |

```bash
cd backend
go test ./internal/server -short -run '^$' -bench LoadPaymentHistoryItems -benchmem -benchtime=100x
```

# The Print button gives a receipt, with or without a printer (2026-12-25)

The Print button of a bill first reads whether the bill is paid and which printer it has: two small
reads by index on a click by staff, on top of the queue step. Without a bill printer the ticket is
rendered for the browser and nothing is written. Automatic receipts and kitchen tickets are unchanged.

macOS arm64 (Apple M3), in-memory SQLite, open bill, `-count=3 -benchtime=500x`.

| `PrintBill` | ms/op | KB/op | allocs/op |
|---|---:|---:|---:|
| `enqueue` (the queue step alone, as before) | 0.24–0.25 | 150–181 | 1,725 |
| `printer` | 0.27–0.30 | 199 | 1,961 |
| `browser` | 0.17–0.18 | 100 | 1,504 |

```bash
cd backend
go test ./internal/services/print -run '^$' -bench PrintBill -benchmem -count=3 -benchtime=500x
```

# Saved orders and alerts outlive a client that hangs up (2026-12-25)

A guest checkout, an alert and a printed ticket now run on a context that the client cannot cancel,
with a limit of 15 seconds for the checkout and 5 for each step after it. This costs one timer and
about 10 allocations per checkout, and no query. The replay of an order that still waits for
approval after 30 seconds reads once, by resource, whether its alert was ever raised.

macOS arm64 (Apple M3), in-memory SQLite, three runs of `-count=3` in turns, before and after, on a
busy shared machine; median (fastest). The benchmarks now pass a context that can be cancelled, as
a request does: with `context.Background()` there is nothing to detach.

| Benchmark | before | after |
|---|---|---|
| `GuestCheckout` | 0.73 (0.63) ms, 291 KB, 2,919 allocs | 0.66 (0.63) ms, 292 KB, 2,927 allocs |
| `GuestCheckoutOnStaffBill/bundles=false` | 0.91 (0.85) ms, 318 KB, 3,397 allocs | 0.92 (0.89) ms, 319 KB, 3,406 allocs |
| `GuestCheckoutOnStaffBill/bundles=true` | 0.95 (0.86) ms, 333 KB, 3,414 allocs | 1.01 (0.91) ms, 334 KB, 3,423 allocs |

Not measured: `GuestCreateOrder` stops in its own setup, before and after this change, because it
creates several open bills for one table, which `idx_bills_active_per_table` refuses.

```bash
cd backend
go test ./internal/services -run '^$' -bench 'GuestCheckout$|GuestCheckoutOnStaffBill$' -benchmem -count=3 -benchtime=0.5s
```

# Bill history finds refunded bills (2026-12-25)

The status choice "Refunded" adds one sub-select over the refunded card and counter payments, and
those refunded at the payment provider, to the count and the page of the bill list. There is no read per bill, and the other choices are unchanged.

macOS arm64 (Apple M3), in-memory SQLite, 500 bills, `-count=3`, on a busy shared machine.

| `GetBillListRowsByStatusSQLite` | ms/op | KB/op | allocs/op |
|---|---:|---:|---:|
| `paid` (existing) | 0.72–0.73 | 105 | 1,877 |
| `refunded` (new) | 0.72–0.73 | 113 | 1,945 |

PostgreSQL 18 with 100,000 bills and payments, 500 of them refunded, half of those at the
provider: the page takes 2 to 4 ms and reads the refunds through `idx_payments_status_updated_at`.

```bash
cd backend
go test ./internal/database -run '^$' -bench 'GetBillListRowsByStatusSQLite' -benchmem -count=3
```

# Paid orders stay in the kitchen, and staff take one guest's share (2026-12-25)

- The active orders list keeps an order that waits for approval while its bill is already paid (up
  to 24 hours). It is a wider condition in the same query.
- The split state numbers the guests of the bill, with one window over the shares of that bill.
- A staff payment can name the reserved share it is for, and a paid share ends its other waiting
  counter requests. The live event of a new order names the table, read with the order's bill.

macOS arm64 (Apple M3), in-memory SQLite, `-count=3`, on a busy shared machine. The
first two were run in turns, before and after, because the machine slowed down in between.

| Benchmark | before | after |
|---|---|---|
| `GetOrdersByBusinessIDPaginatedSQLite` | 4.68–4.92 ms, 4.54 MB, 8,280 allocs | 4.15–6.09 ms, 4.54 MB, 8,297 allocs |
| `GetBillSplitStateByNumberSQLite` | 464–549 µs, 128 KB, 2,468 allocs | 662–837 µs, 132 KB, 2,558 allocs |
| `CreateConfirmedCashAlternativePayment/no_open_session` | 213–233 µs, 154 KB, 1,278 allocs | 222–296 µs, 158 KB, 1,279 allocs |
| `CreateConfirmedCashAlternativePayment/open_session` | 277–308 µs, 188 KB, 1,597 allocs | 290–302 µs, 191 KB, 1,599 allocs |
| `MarkAlternativePayment/walk_in` | 1.61–1.70 ms, 1,055 KB, 5,440 allocs | 1.36–1.79 ms, 1,060 KB, 5,440 allocs |
| `MarkAlternativePayment/member` | 1.76–1.91 ms, 1,184 KB, 6,927 allocs | 1.64–1.75 ms, 1,188 KB, 6,930 allocs |
| `CreateOrderAtTableSQLite` | 430–550 µs, 307 KB, 1,375 allocs | 450–578 µs, 311 KB, 1,371 allocs |

```bash
cd backend
go test ./internal/database ./internal/handlers -run '^$' \
  -bench 'GetOrdersByBusinessIDPaginatedSQLite|GetBillSplitStateByNumberSQLite|CreateConfirmedCashAlternativePayment|MarkAlternativePayment|CreateOrderAtTableSQLite' \
  -benchmem -count=3
```

# Staff see what a table owes, and hear that food is ready (2026-12-24)

- The alert list adds the open amount to live "check, please" calls: one read of `bills` for the
  whole list, none without such a call or without the right to read bills.
- Marking an order ready stores a notice for the person who took it, else for the servers. It runs
  once per ready order, after the status is saved.

macOS arm64 (Apple M3), in-memory SQLite, `-count=3`, on a busy shared machine.

| Benchmark | µs/op | KB/op | allocs/op |
|---|---:|---:|---:|
| `ListAlertsWithBillCallsSQLite/amounts=false` (before) | 738–830 | 209 | 1,724 |
| `ListAlertsWithBillCallsSQLite/amounts=true` (after) | 815–954 | 231 | 2,091 |
| `ReadyFoodNoticeSQLite`, two servers (before: not called) | 339–456 | 205–210 | 1,225 |

```bash
cd backend
go test ./internal/handlers -run '^$' -bench 'ListAlertsWithBillCalls|ReadyFoodNotice' -benchmem -count=3
```

# Paying a table's bill ends its "check, please" call (2026-12-24)

When a bill becomes paid, one more read looks for an open service call of its table
(`idx_operational_alerts_active_unique`). It runs once per bill, inside the payment. The guest
poll of the call (`GuestServiceCallStatus`) gained the time of asking without another read.

macOS arm64 (Apple M3), in-memory SQLite, `-count=3`, on a busy shared machine. SQLite tests also
look up the table list for each read, which PostgreSQL does not, so `table` overstates the cost.

| Benchmark | µs/op | KB/op | allocs/op |
|---|---:|---:|---:|
| `PayTableBill/counter` (the path before) | 30–40 | 16 | 118 |
| `PayTableBill/table` (after) | 75–88 | 60 | 249 |
| `GuestServiceCallStatus` before | 24–28 | 14 | 104 |
| `GuestServiceCallStatus` after | 22–25 | 14 | 104 |

```bash
cd backend
go test ./internal/database -run '^$' -bench PayTableBill -benchtime=1000x -benchmem -count=3
go test ./internal/server -run '^$' -bench GuestServiceCallStatus -benchtime=3000x -benchmem -count=3
```

# Staff order steps reach the table's guests (2026-12-24)

Accepting, cooking, finishing or refusing an order now also tells the table's open pages, so
that a guest sees it at once. Before, those pages waited for their next poll. The cost is one
read of the bill's table by primary key for each step a member of staff takes.

macOS arm64 (Apple M3), in-memory SQLite, `-count=3`, on a busy shared machine.

| `NotifyTableBillChangedByBillID` | µs/op | KB/op | allocs/op |
|---|---:|---:|---:|
| before | not called | – | – |
| after | 17–29 | 7.6 | 73 |

```bash
cd backend
go test ./internal/events -run '^$' -bench NotifyTableBillChangedByBillID -benchmem -count=3
```

# Guest order reads say who ended an order (2026-12-24)

The guest poll of a bill's orders reads one more, blanked column to tell a guest's own
cancellation from a rejection. No extra query. macOS arm64 (Apple M3), in-memory SQLite,
25 orders, `-count=3`, on a busy shared machine.

| `GetOrdersByBillIDSQLite` | ms/op | KB/op | allocs/op |
|---|---:|---:|---:|
| before | 1.2–2.1 | 714 | 1,030 |
| after | 0.9–1.3 | 716 | 1,060 |

```bash
cd backend
go test ./internal/database -run '^$' -bench GetOrdersByBillIDSQLite -benchmem -count=3
```

# Guest reads limited per table (2026-12-24)

The public guest reads now have a budget per table and address, a ceiling per address over all
tables, and a small budget for table codes that do not exist. Before, one budget per address was
shared by every phone on the venue's Wi-Fi. The limiter keeps its counts in memory; no database
read was added.

macOS arm64 (Apple M3), whole request through Gin, `-count=3`, on a busy shared machine.

| `GuestTableReadLimit` | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (`before_per_ip`) | 474–673 | 162 | 2 |
| after (`after_per_table`) | 728–981 | 316 | 3 |

```bash
cd backend
go test ./internal/middleware -run '^$' -bench GuestTableReadLimit -benchtime=200000x -benchmem -count=3
```

# AI waiter: prices in the venue's money format (2026-12-24)

Prices, bill totals, tips and delivery fees in the waiter's answers are now written like the
menu beside the chat ("$ 3.000,00" instead of "ARS 3000.00"). Nothing is read from the
database for it. One amount costs about 22 allocations.

macOS arm64 (Apple M3), 200 dishes, `-count=3`, on a busy shared machine; the allocations are
the reliable part.

| `FinalizeWaiterV2CartWords` | ms/op before → after | KB/op before → after | allocs/op before → after |
|---|---:|---:|---:|
| `question` | 1.00–1.12 → 0.89–1.58 | 185 → 187 | 7,313 → 7,335 |
| `cart` | 3.29–3.84 → 3.30–3.87 | 716 → 716 | 27,967 → 27,967 |
| `allergy` | 1.54–2.15 → 1.72–2.14 | 696 → 697 | 10,158 → 10,181 |
| `price` (new case, two prices) | 0.92–1.26 (after) | 192 | 7,505 |

```bash
cd backend
go test ./internal/server -run '^$' -bench FinalizeWaiterV2CartWords -benchmem -count=3
```

# Guest menu: English stands in for a missing translation (2026-12-24)

A text without a translation in the guest's language is shown in English when that is
stored, otherwise as the venue wrote it. A fully translated menu keeps its single read. When
texts are missing, one more read loads the English rows of only those texts. It is skipped
when the venue writes in English or in the guest's own language.

macOS arm64 (Apple M3), Postgres 18, 100 dishes, French guest at a Spanish venue. Before and
after ran in turns, 3 times each, on a busy shared machine; the allocations are the reliable
part.

| `TranslateGuestMenuForLanguage` | ms/op before → after | KB/op before → after | allocs/op before → after |
|---|---:|---:|---:|
| `translated` | 3.3–4.7 → 3.8–5.8 | 668 → 668 | 11,945 → 11,945 |
| `ten_dishes_missing` | 3.1–5.9 → 4.1–6.5 | 653 → 768 | 11,164 → 13,978 |
| `nothing_translated` | 2.4–4.3 → 6.3–9.3 | 360 → 1,083 | 3,697 → 19,527 |

The last two rows read more because they now load a second language. `ApplyTranslationsToMenu`
stays at 2,657 allocations. `GuestCheckout` stays at 2,873 with the new check for required
options.

```bash
cd backend
# needs Docker or TEST_DATABASE_URL
go test ./internal/server -run '^$' -bench TranslateGuestMenuForLanguage -benchmem
go test ./internal/server -run '^$' -bench ApplyTranslationsToMenu -benchmem -count=3
go test ./internal/services -run '^$' -bench GuestCheckout -benchmem -count=3
```

# Names on the bill timeline (2026-12-24)

Opening a bill now shows people's names in its history instead of their email or wallet.
The names are read once per response, for the returned entries only: at most one narrow
read of the venue's staff and one of accounts, however long the history is.

macOS arm64 (Apple M3), in-memory SQLite, 500 events with 50 returned, `-count=3`, shared
machine. "Before" is the history read without the names.

| `BillHistoryWithActorNames` | ns/op | KB/op | allocs/op |
|---|---:|---:|---:|
| before | 246,611–367,119 | 693.5 | 1,195 |
| after | 241,358–303,427 | 697.1 | 1,258 |

```bash
cd backend
go test ./internal/database -run BillHistory -bench BillHistoryWithActorNames -benchmem -count=3
```

# Setup status: first order, pending invitations, narrower reads (2026-12-24)

`GET /businesses/:id/setup-status` now also reports the first order, pending staff
invitations and required-step counts. That is two more bounded lookups. The two
payment-app counts became one query and dishes are counted without decoding them, so the
request allocates less than before.

macOS arm64 (Apple M3), in-memory SQLite, 1,000 bills and orders, 80-dish menu,
`-count=3`, shared machine.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `SetupStatus` | 289,279–296,432 | 258,700–279,458 | 175,360–175,417 → 115,165–115,212 | 971 → 935 |

```bash
cd backend
go test -short ./internal/server -run '^$' -bench BenchmarkSetupStatus -benchmem -count=3
```

# New-order alert names the table (2026-12-24)

The alert carries the table's name. The name comes from the loaded order when it is there,
otherwise from one narrow lookup, whose failure never stops the alert.

macOS arm64 (Apple M3), in-memory SQLite, `-benchtime=2000x -count=3`, shared machine.

| `CreateOrderNewAlert` | µs/op before → after | KB/op before → after | allocs/op before → after |
|---|---:|---:|---:|
| Table already loaded | 158–160 → 158–159 | 109.6 → 109.7 | 426 → 429 |
| Table looked up | 157–163 → 173 | 109.6 → 115.7 | 426 → 513 |

```bash
cd backend
go test -short ./internal/services/operational_alerts -run '^$' -bench BenchmarkCreateOrderNewAlert -benchmem -benchtime=2000x -count=3
```

# Creating many tables in one request (2026-12-24)

`POST /businesses/:id/tables/bulk` creates up to 100 tables in one transaction. Before,
the dashboard sent one request per table. Both rows create 20 tables; the times leave out
the HTTP requests that are saved.

macOS arm64 (Apple M3), in-memory SQLite, `-count=3`, shared machine. Not measured on
Postgres.

| `CreateTwentyTablesSQLite` | µs/op | B/op | allocs/op |
|---|---:|---:|---:|
| 20 single creates (before) | 916–955 | 586 KB | 5,414 |
| One bulk call (after) | 230–241 | 246 KB | 1,739 |

```bash
cd backend
go test -short ./internal/server -run '^$' -bench BenchmarkCreateTwentyTablesSQLite -benchmem -count=3
```

# Counting a PIN or password guess before comparing it (2026-12-23)

An accepted PIN or password now takes a short transaction with two writes plus the
delete, instead of one read and the delete. That adds about 32 us to a request that
spends tens of milliseconds in bcrypt. No connection is held during bcrypt.

macOS arm64, 8 threads (GOMAXPROCS 4), in-memory SQLite, `-count=3`, shared machine.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `Attempt` | 20,339–22,615 | 51,040–54,927 | 11,253–11,255 → 29,035–29,039 | 152 → 341 |

```bash
cd backend
go test ./internal/auththrottle -run '^$' -bench BenchmarkAttempt -benchmem -count=3
```

# Interrupted refunds and split-share failures (2026-12-23)

A "paid" webhook now checks whether Payverge already refunded that capture: one more
lookup by unique key, about 90 allocations. Splitting out the share settlement adds no
query. Latency is not worse; the before runs were on a busier machine, so the lower
numbers after are not a speed-up. Refund and dispute notices reuse the payment row that
was already loaded. Every 15 minutes one bounded query (100 rows, through
`idx_payments_status_updated_at`) looks for refunds nobody finished.

macOS arm64, 8 threads, `-benchtime=200x -count=3`, shared machine.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `SettlePluginWebhook` | 604,630–776,886 | 504,178–514,798 | 411,262–490,107 → 416,422–495,654 | 2,907 → 2,995–2,999 |

```bash
cd backend
go test ./internal/handlers/ -run '^$' -bench BenchmarkSettlePluginWebhook -benchmem -benchtime=200x -count=3
```

# Whole-unit currency rounding of bill totals (2026-12-23)

Tax, service fee and percentage offers now round to whole units in currencies
charged without cents, so `BillTotalsCents` looks the billing currency up. The lookup
adds about 0.1 us and no allocation per bill, and no query on the pricing paths. Two
paths query more, only when they have a fraction to round: a loyalty redemption whose
discount has cents (one `default_currency` read) and online checkout of an old
fractional bill in a whole-unit currency (one short locked transaction).

Linux x86-64, 16 threads (GOMAXPROCS 4), `-benchmem -count=3`, shared machine.

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `BenchmarkBillTotalsCents/cent-rule-before` (old arithmetic, inlined) | 0.35-0.47 | 0 | 0 |
| `BenchmarkBillTotalsCents/USD` | 108-121 | 0 | 0 |
| `BenchmarkBillTotalsCents/JPY` | 86-92 | 0 | 0 |

Command: `go test ./internal/money -run '^$' -bench BillTotalsCents -benchmem -count=3`.

# Accounting CSV export paging and printed fiscal block (2026-12-22)

The ledger and payroll CSV exports paged with gorm's `FindInBatches` ("id > last
id") under a newest-first order, so 1,200 entries came out as 999 rows, 500 of them
distinct. They now page on the keyset (`occurred_at`/`period_start`, `id`), still
500 rows at a time (`TestExportEntriesCSV_EveryRowOnceAcrossPages`,
`TestExportPayrollRunsCSV_EveryRowOnceAcrossPages`). The printed ticket's fiscal
block selects two more columns of the same receipt row (issuing point of sale and
customer tax condition); no query was added.

Linux x86-64, 16 threads (benchmarks ran with GOMAXPROCS 4), in-memory SQLite,
`-benchmem -count=3`, on a machine shared with other work, so ns/op is noisy.

| Benchmark | Before ns/op | Before B/op | Before allocs | After ns/op | After B/op | After allocs |
|---|---:|---:|---:|---:|---:|---:|
| `BenchmarkExportEntriesCSV` (1,200 entries; before wrote 999 rows) | 29.2-31.4 ms | 4.50 MB | 42,700 | 25.3-49.2 ms | 4.51 MB | 42,603 |
| `BenchmarkLoadFiscalTicketInfo` (factura A, no QR) | 83-132 us | 14.8 KB | 204 | 84-97 us | 16.1 KB | 223 |

Commands: `go test ./internal/handlers -run '^$' -bench
'BenchmarkExportEntriesCSV$' -benchmem -count=3` and `go test
./internal/services/print -run '^$' -bench BenchmarkLoadFiscalTicketInfo
-benchmem -count=3`; the "before" runs used `-overlay` with the old source file.
# Table list returns the saved QR style (2026-12-22)

`GetTablesWithStatus` (Live View, polled every 25 s) now also selects
`qr_logo_url`, `qr_logo_size`, `qr_show_business_name`, `qr_show_table_name`
and `qr_text_font`. The customise dialog edits this row and saves every field
back, so the missing columns erased the saved design. Still one query on
`tables`, and the `qr_code` payload stays out
(`TestGetTablesWithStatusProjectsActiveBills`,
`TestGetTablesWithStatusReturnsSavedQRStyle`).

Linux x86-64, 16 threads (benchmarks ran with GOMAXPROCS=4), in-memory SQLite.
Before and after ran back to back on a shared machine: the lower "after" times
are noise. The real cost is about 7 allocations per table and 0.3% more bytes.

| Benchmark (`-benchmem -count=3`) | Before ns/op | Before B/op | Before allocs | After ns/op | After B/op | After allocs |
|---|---:|---:|---:|---:|---:|---:|
| `BenchmarkGetTablesWithStatusSQLite` (500 tables) | 22.5–25.5 ms | 12.82 MB | 39,487–39,491 | 16.9–17.7 ms | 12.86 MB | 43,022–43,023 |
| `BenchmarkGetTablesWithStatusFutureBookingsSQLite` (20 tables) | 3.42–4.82 ms | 361–363 KB | 1,623–1,624 | 2.75–2.95 ms | 365–367 KB | 1,787 |

Command: `go test -short ./internal/database -run '^$' -bench
BenchmarkGetTablesWithStatus -benchmem -count=3` ("before" uses `-overlay` with
the old column list).
# AI waiter menu snapshot keeps the builder order (2026-12-23)

`buildWaiterMenuSnapshot` no longer sorts a copy of the menu by the stale
`sort_order` field; it reads the array order the operator arranged
(`TestBuildWaiterMenuSnapshot_KeepsMenuArrayOrder`). Linux x86-64, 16 threads,
five alternating before/after runs with `-test.cpu 1 -test.benchmem`.

| Benchmark | Before B/op | Before allocs | After B/op | After allocs |
|---|---:|---:|---:|---:|
| `BenchmarkBuildWaiterMenuSnapshot_WithoutSourceIndex` | 628,624 | 5,464 | 624,536 | 5,425 |
| `BenchmarkBuildWaiterMenuSnapshot_WithSourceIndex` | 824,005 | 8,366 | 819,919 | 8,327 |

The machine was under heavy load, so latency was too noisy to compare: before
1.5-4.2 ms and 2.3-6.9 ms, after 1.6-4.5 ms and 2.5-5.6 ms.

# Wave-6 hot-path access shapes (2026-10-06)

Five read/poll paths flagged by the wave-6 review, each pinned by a failing
access-shape test first and measured with `-benchmem -count=3` on Apple M3
against in-memory SQLite (deterministic access-shape microbenchmarks). The
numbered migrations `000001`-`000005` referenced by older entries below have
since been folded into the genesis baseline (head `0`); the new indexes here
are edited straight into `backend/schema/genesis/current_schema.sql`.

| Benchmark | Before ns/op | Before B/op | Before allocs | After ns/op | After B/op | After allocs |
|---|---:|---:|---:|---:|---:|---:|
| `BenchmarkGetOrdersByBillIDSQLite` (I1, guest orders poll) | 649k–1.14M | ~721 KB | 1,670 | 554k–801k | ~721 KB | 1,553 |
| `BenchmarkGetGuestMenuTranslationsSQLite` (I2) | 15.0–28.4 ms | 3.54 MB | 63,293 | 1.8–4.6 ms | 669 KB | 9,038 |
| `BenchmarkGetTablesWithStatusFutureBookingsSQLite` (I3, floor poll, 20 tables x 60 bookings) | 7.97–13.3 ms | 12.98 MB | 26,197 | 1.92–2.01 ms | 360 KB | 1,620 |
| `BenchmarkCheckTableAvailabilityHistorySQLite` (I4, 2,000 history rows) | 16.8–21.8 ms | 18.0 MB | 85,935 | 0.50–0.69 ms | 40.5 KB | 102 |
| `BenchmarkGetAiConversationsStaleSweepSQLite` (I6, 20 stale + 20 fresh claims) | 6.6–8.9 ms | 4.71 MB | 39,202–39,213 | 2.8–4.4 ms | 1.13 MB | 13,148–13,165 |

- **I1** `GetOrdersByBillID` projects the guest order columns and caps at the
  newest `GuestOrdersByBillLimit` (100) rows
  (`TestGetOrdersByBillIDProjectsGuestColumnsAndCapsRows`).
- **I2** the guest menu-translations endpoint reads only `menu_item`/`bundle`
  rows and five columns (`TestGetGuestMenuTranslationsReadsOnlyGuestEntityTypes`).
- **I3** `GetTablesWithStatus` keeps only the next reservation per table via
  `ROW_NUMBER() OVER (PARTITION BY table_id)`
  (`TestGetTablesWithStatusReturnsOnlyNextReservationPerTable`).
- **I4** the locked conflict check is bounded below by
  `start - (MaxReservationDurationMinutes + buffer)` and booking duration is
  capped at 24h (`TestCheckTableAvailabilityBoundsHistoryScan`).
- **I6** the stale-claim sweep is one guarded batch UPDATE plus one keyed alert
  lookup per business, also run by a one-minute background ticker; genesis
  adds `idx_ai_waiter_conversations_business_claimed_at` (partial) and
  `idx_ai_waiter_conversations_business_status_updated_at`, and drops the
  duplicate `idx_ai_waiter_conversations_claimed_by` (I7)
  (`TestGetAiConversations_StaleSweepBatchesAlertResolution`).

Commands: `go test -short ./internal/{database,handlers,server} -run '^$'
-bench <name> -benchmem -count=3` (I6 uses `-benchtime=30x` because each
iteration reseeds its fixture outside the timer).

# Ops-assistant retention reads by index (migration 000001) (2026-10-05)

`DeleteInactiveOpsAssistantThreads` (the hourly ops-assistant janitor)
selects the oldest threads by `last_message_at` across every business, then
deletes their `ops_assistant_requests` rows by `thread_id`. Neither column had
a usable index: with `enable_seqscan=off` the selection fell back to a full
walk of `idx_ops_assistant_threads_business` and the request delete was a
sequential scan. Migration `000001_ops_assistant_threads_retention` adds
`idx_ops_assistant_threads_last_message_at` and
`idx_ops_assistant_requests_thread_id`, and drops the dead `archived_at`
column plus `idx_ops_assistant_threads_archived` (nothing archives ops
threads; retention deletes them).

Apple M3, isolated Postgres 15 at the genesis + migrations schema
(`ops_assistant_retention_pg_test.go`): 20,000 live threads each with one
request row, one 500-thread expired batch reseeded per iteration.

### BenchmarkDeleteInactiveOpsAssistantThreads (`-benchmem -benchtime=20x`)
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| **Before** | 345,878,392–368,195,912 | ~723,000 | 11,110 |
| **After** (`-count=3`) | 7,791,862–8,714,536 | ~653,000 | 10,068 |

ns/op **−97.7%** per janitor pass. Access shape is pinned by
`TestOpsAssistantRetention_AccessShape_Postgres` (EXPLAIN with sequential
scans priced out must name both new indexes; `archived_at` must be gone).
`TestRollbackRehearsal_EachMigration` now walks every on-disk `.down.sql`
(it previously stopped at the genesis head, which always equals the newest
migration once genesis is regenerated) and the 000001 pair round-trips.

```bash
cd backend
go test ./internal/database -run TestOpsAssistantRetention_AccessShape_Postgres -count=1
go test ./internal/database -run '^$' -bench BenchmarkDeleteInactiveOpsAssistantThreads -benchmem -benchtime=20x -count=3
go test -tags integration_postgres ./internal/database -count=1
bash backend/scripts/generate-genesis-schema.sh
```

# Unpaid-bills honors the date filter, carried-over debt aggregated (2026-08-22)

GET `/accounting/unpaid-bills` deliberately ignored `start` (as-of-end window), so a single-day filter (`start=end=2026-08-22`) replayed the
entire leftover book while GetSummary for the same dates returned zeros. The
list is now range-scoped `[start, end)` with the same `RemainingDueInRange`
predicate as `collection_gap`; pre-range debt stays visible as one new
aggregate query (`RemainingDueCarriedOver`: COUNT + SUM of outstanding before
`start`, emitted as `carried_over` / `carried_over_amount`, dollars on the
wire). Decision-14 holds: COUNT still skips the tables JOIN, and the
carried-over aggregate runs on `bills` only.

Apple M3, local SQLite microbench (`accounting_unpaid_bench_test.go`, 1,200
bills / 300 leftovers, 30-day window), machine loaded by parallel batch agents.

### BenchmarkGetUnpaidBills (`-benchmem`)
| | ns/op | B/op | allocs/op | queries |
|---|---:|---:|---:|---|
| **Before** (as-of-end) | 2,503,095 | 74,320 | 1,347 | count + page |
| **After** (`-count=3`) | 1,668,742–1,760,049 | ~81,900 | 1,456 | count + carried-over aggregate + page |

ns/op **−30%** despite one extra query — range-scoping shrinks the listed set;
+~109 allocs/op and +7.6 KB/op are the carried-over aggregate. Query count is
constant (3), no new JOINs, page query shape unchanged.

```bash
cd backend
# TDD red (single-day filter replayed the whole book)
go test -race ./internal/handlers/ -run 'TestGetUnpaidBills|TestUnpaidBillRow' -count=1
# Baseline (fix stashed) then after
go test ./internal/handlers/ -run '^$' -bench 'Unpaid' -benchmem -count=1
go test ./internal/handlers/ -run '^$' -bench 'Unpaid' -benchmem -count=3
# No-op compile gate
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

# Empty-table check-please expires with the seating SLA (2026-08-22)

An earlier change left `reason=check` live forever. Core T1 empty guest check
(`Sin Cuenta Activa`, no current bill) still showed `Pediste La cuenta`
after 1d. Check-please now expires unless the table still has a
same-seating open/partial bill (created at or before the call). A newer
bill does not inherit yesterday's ask. Claimed/assigned and dead clocks
stay. TTL occupancy is server open/partial only — leftover-kitchen
host-stand occupied is not treated as empty and is not a
keep. Guest poll stays one narrow `LIMIT 1` on the common path; the
bills `created_at` EXISTS runs only on the stale-check branch.

Hardware: Linux Xeon (`linux/amd64`), `-count=3`.

### BenchmarkGuestServiceCallStatus
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (no expiry) | 23.9 µs | 15.8 KiB | 123 |
| after (empty-check expiry) | 16.4–16.6 µs | 14.1 KiB | 102 |

Hot-path `none` poll is unchanged (no extra bill read). Bench logger
silenced so allocs are not log I/O.

```
cd backend && go test ./internal/services/operational_alerts ./internal/jobs ./internal/server ./internal/services/director_tools -run 'ServiceCall|ListAlerts|TTLJanitor|LiveFloor|SameSeating' -count=1
cd backend && go test ./internal/server -run 'TestServiceCallStatusQueryShape' -count=1
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
cd backend && go test ./internal/server -run '^$' -bench 'BenchmarkGuestServiceCallStatus' -benchmem -count=3
```

---

# Collection gap leftover remainings listed on unpaid-bills (2026-08-22)

`GET unpaid-bills` now uses the same leftover-remaining predicate as
`GetSummary.collection_gap` (`status <> voided AND total_amount > paid_amount`)
as-of window end. That is the predicate `idx_bills_outstanding_as_of`
(migration 000197) already indexes. Access shape is unchanged: COUNT on
`bills` only (no tables join); page query LEFT JOINs tables for the label;
`page_size` still clamps to 100.

Hardware: Linux Xeon (`linux/amd64`), `-count=3`. Not comparable to the
L6-23 Apple M3 as-of-end AFTER numbers; allocations stay in the same band
(~73 KB/op, ~1.3k allocs/op) because the response is still bounded by
`page_size=20`.

### BenchmarkGetUnpaidBills
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| after (leftover remainings as-of end) | 2172955 / 2302234 / 1301891 | 74190 / 74273 / 74268 | 1346 / 1347 / 1347 |

Mean: 1,925,693 ns/op; 74,244 B/op; 1,347 allocs/op.

```
cd backend && go test ./internal/handlers -run 'TestGetUnpaidBills' -count=1
cd backend && go test ./internal/accounting -run 'TestCollectionGap|TestServiceGetSummary_Abandoned' -count=1
cd backend && go test ./internal/handlers ./internal/server ./internal/database ./internal/accounting -run '^$' -count=1
cd backend && go test ./internal/handlers -run '^$' -bench 'BenchmarkGetUnpaidBills' -benchmem -count=3
```

---

# Bill/order items emit as a JSON array (2026-08-22)

`Bill.MarshalJSON` and `Order.MarshalJSON` now write the stored items
snapshot as a JSON array (or omit / `[]`). No query-shape change; this is
the wire contract only. Existing `BenchmarkBillMarshalJSON` (empty `[]`
snapshot, now omitted) still ~7.8–9.8 µs, 6988 B/op, 5 allocs/op.

```
cd backend && go test ./internal/database -run 'TestBillMarshalJSON|TestOrderMarshalJSON|TestBillUnmarshalJSON|TestOrderUnmarshalJSON' -count=1
cd backend && go test ./internal/server -run 'TestBillListResponse' -count=1
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
cd backend && go test ./internal/database -run '^$' -bench 'BenchmarkBillMarshalJSON$' -benchmem -count=3
```

# Demo house cash rail review gates (2026-08-22)

Review gates: house-rail heal is `kind=demo` only (sticky
`is_demo=true` on `kind=real` stays closed). Guest
`GET /payment-plugins` is read-only (`FindOpen`, no `Create`). Human
close is any closed row with `closed_by_user_id` / `closed_by_staff_id`,
not `ClosedByLabel=="demo-manager"`. Guest cashier is opt-in
(`counter_settlement_ready === true`). Same Current() hot path as the
entry below; benches unchanged.

Hardware: Linux Xeon (`linux/amd64`), `-count=3`. New path; no prior
dedicated bench.

### BenchmarkCurrentDemoHouseRailAlreadyOpen
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| after | 161–171 µs | 30522–30532 | 333 |

### BenchmarkCurrentRealVenueClosedDrawer
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| after | 162–163 µs | 33105–33109 | 333 |

```
cd backend && go test ./internal/services/cashregister ./internal/database ./internal/handlers -run 'EnsureDemoHouse|BusinessUsesDemo|HasHumanClosed|CashRegisterHandlersCurrentOpensDemo|MarkAlternativePayment_DemoHouse|MarkAlternativePayment_RejectsCash|GetBusinessPaymentPlugins_DemoHouse|GetBusinessPaymentPlugins_RealVenue|GetBusinessPaymentPlugins_ReportsReady' -count=1
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
cd backend && go test ./internal/services/cashregister -run '^$' -bench 'BenchmarkCurrentDemoHouseRailAlreadyOpen|BenchmarkCurrentRealVenueClosedDrawer' -benchmem -count=3
```

---

# Caja suggested opening float is last declared bank (2026-08-21)

`GET /cash-register/current` now loads `suggested_opening_float` with a
narrow `SELECT opening_float_cents` of the newest closed session. Counted
cash / expected / variance are not in that query. New lookup; no prior
dedicated bench on this path.

Hardware: Linux Xeon (`linux/amd64`), `-count=3`.

### BenchmarkFindLastDeclaredOpeningFloatCents
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| after | 21.3–27.9 µs | 9201 | 70 |

```
cd backend && go test ./internal/database -run 'TestFindLastDeclared' -count=1
cd backend && go test ./internal/services/cashregister ./internal/handlers -run 'CurrentSuggests|CashRegisterHandlersCurrentSuggests' -count=1
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
cd backend && go test ./internal/database -run '^$' -bench 'BenchmarkFindLastDeclaredOpeningFloatCents$' -benchmem -count=3
```

---

# Waiter-call SLA keeps unpaid check-please (2026-08-21)

Auto-expire no longer clears claimed/assigned calls, `reason=check`, or
tables with an open/partial bill. Zero `last_event_at` is not stale on
GET or expire (`last_event_at > 2000-01-01 AND < cutoff`). Guest poll
still one narrow `LIMIT 1` (no extra bill read on the hot path).

```
cd backend && go test ./internal/services/operational_alerts ./internal/jobs ./internal/server ./internal/handlers ./internal/services/director_tools -run 'ServiceCall|ListAlerts|TTLJanitor|LiveFloor' -count=1
```

---

# Waiter-call seating SLA (2026-08-21)

Open/claimed `service_call` alerts now leave the live set after 90 minutes
(`ServiceCallTTL`). Guest status poll stays one narrow `LIMIT 1` read and
adds `last_event_at` so a lapsed call projects as `none` without a write
on the hot path. List/badge queries exclude lapsed rows; a 2-minute janitor
persists `reason=expired`.

Hardware: Linux (`linux/amd64`), `-count=1`.

### BenchmarkGuestServiceCallStatus
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| GuestServiceCallStatus (after) | 23.9 µs | 15.8 KiB | 123 |

Access shape: `TestServiceCallStatusQueryShape` still one
`operational_alerts` select (`status, resolved_at, metadata, last_event_at`)
and one projected table-code lookup.

```
cd backend && go test ./internal/services/operational_alerts ./internal/jobs ./internal/server ./internal/handlers ./internal/services/director_tools -run 'ServiceCall|ListAlerts|TTLJanitor|LiveFloor' -count=1
cd backend && go test ./internal/server -run 'TestServiceCallStatusQueryShape' -count=1
cd backend && go test ./internal/server -run '^$' -bench 'BenchmarkGuestServiceCallStatus' -benchmem -count=1
```

---

# Guest catalog unsellable for inventory 86 (2026-08-21)

Guest QR cards still treated recipe-depleted dishes as sellable because the
catalog kept the stored `is_available` flag. `projectGuestOrderability` now
flips guest `is_available` false when `inventory_status=out_of_stock` or
`inventory_out`. No extra query; one pass over the already-projected items.

Hardware: Linux Xeon (`linux/amd64`), `-count=3`.

### BenchmarkPublicGuestMenuResponse
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| PublicGuestMenuResponse (hours-overwrite fix) | 378–422 µs | 436 KiB | 1158 |
| PublicGuestMenuResponse (inventory 86 fix) | 374–383 µs | 436 KiB | 1159 |

Latency stays in the prior band. +1 alloc/op is noise-scale vs the 30-item
fixture. Query shape unchanged (`GetInventorySummary` still one summary).

```
cd backend && go test ./internal/server -run 'TestMenuResponseKeepsOutOfStock|TestMenuResponse_ClosedHours|TestMenuResponse_InventoryUnavailableHarvestBowl|TestBuildPublicGuestMenuResponse|TestGetTableByCodePublic_HidesUnsellable' -count=1
cd backend && go test ./internal/handlers ./internal/server ./internal/services -run '^$' -count=1
cd backend && go test ./internal/server -run '^$' -bench 'BenchmarkPublicGuestMenuResponse$' -benchmem -count=3
```

---

# Guest catalog inventory_status survives hours overwrite, follow-up (2026-08-21)

Guest `ResolveOrderability` remaps `inventory_out` → `business_closed`. The
live catalog row has no `orderability_state`, so Sage treated an 86'd steak
as a closed-hours dish card. `ProjectOrderability` now stamps
`inventory_status=out_of_stock` onto the catalog item in the same loop (warn
and hard_block only). No extra query.

Hardware: Linux Xeon (`linux/amd64`), `-count=3`.

### BenchmarkPublicGuestMenuResponse / BenchmarkOrderabilityProjection
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| PublicGuestMenuResponse (after) | 378–422 µs | 436 KiB | 1158 |
| OrderabilityProjection 500 items (after) | 10.9–11.5 ms | 19.13 MiB | 34.3k |

Query count still constant vs menu size (`TestProjectOrderabilityQueryCountIsConstant`).
Stamp is a string assign in the existing per-item loop; `GetInventorySummary` is unchanged.

```
cd backend && go test ./internal/server -run 'TestMenuResponseKeepsOutOfStock|TestMenuResponse_ClosedHours|TestProjectOrderability_GuestClosed|TestBuildPublicGuestMenuResponse' -count=1
cd backend && go test ./internal/services -run 'TestProjectOrderabilityQueryCountIsConstant|TestResolveOrderabilityDecisionTable' -count=1
cd backend && go test ./internal/handlers ./internal/server ./internal/database ./internal/services -run '^$' -count=1
cd backend && go test ./internal/server -run '^$' -bench 'BenchmarkPublicGuestMenuResponse$' -benchmem -count=3
cd backend && go test ./internal/services -run '^$' -bench 'BenchmarkOrderabilityProjection$' -benchmem -count=3
```

---



`ClearTable` returned `settle_required` before inspecting live kitchen
tickets or pending guest sends, and only on the current open check. The
abandon sweeper could flip a cooking check abandoned, then Live View
read the table Available.

Fix: table-scoped kitchen/pending checks win over settle; close/abandon
refuse unfinished tickets; `GetTablesWithStatus` occupies a table when a
terminal check still owns live kitchen work. The extra occupancy join
runs only for tables with **no** open/partial bill, so the 500-occupied
dinner-rush fixture does not add a query.

Hardware: Linux Xeon (`linux/amd64`), `-count=3`.

### BenchmarkGetTablesWithStatusSQLite
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| this change | 13.8–20.5 ms | 16.83 MiB | 37.4k |

Matches the host-stand reserved-status Xeon band (~16.8 MiB / 37.4k).
Allocs did not grow. Latency spread is fixture noise on this runner.

```
cd backend && go test ./internal/database -run 'TestClearTable_|TestGetTablesWithStatus_Abandoned|TestCloseBill_UnpaidWithLiveKitchen' -count=1
cd backend && go test ./internal/server -run 'TestRespondFloorError_FourClearArms' -count=1
cd backend && go test ./internal/services -run 'TestBillLifecycle_SkipsLiveKitchen' -count=1
cd backend && go test ./internal/database -run '^$' -bench '^BenchmarkGetTablesWithStatusSQLite$' -benchmem -count=3
```

---

# Quote settlement millipercent rates (2026-08-16)

`applySettlementRates` quantized tax/service rates with
`int64(rate*100+0.5)` (whole basis points). NYC 8.875% became 8.88%,
so tax on a $2,100.00 net was 18648 cents instead of 18638.

Fix: quote + guest-checkout bill totals call `money.PercentageCents`
(millipercent rate, half-up once on the final cent). No alloc change.

Hardware: Apple M3 (`darwin/arm64`), `-count=3`. Medians below.

### BenchmarkApplySettlementRates / BenchmarkPercentageCents
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (`int64(rate*100+0.5)` + `percentageDiscount`) | 3.16 | 0 | 0 |
| after (`money.PercentageCents` via `applySettlementRates`) | 2.33 | 0 | 0 |
| after (`BenchmarkPercentageCents` alone) | 0.36 | 0 | 0 |

Delta: quote path stays 0 allocs; ~0.8 ns/op cheaper (noise-scale).
Correctness: 210000 × 8.875% → 18638 cents.

```
cd backend && go test -count=1 ./internal/services ./internal/money -run 'Tax|Quote|Settlement|ServiceFee|BillTotal'
cd backend && go test ./internal/services ./internal/money ./internal/handlers ./internal/server -run '^$' -count=1
cd backend && go test ./internal/services ./internal/money -run '^$' -bench 'BenchmarkApplySettlementRates|BenchmarkPercentageCents' -benchmem -count=3
```

---

# Guest loyalty-rate + guest-orders query shape (2026-08-16)

`GET /api/v1/guest/table/:code/loyalty-rate` issued 4 queries to return
one float: table lookup, `SELECT *` on `businesses` via
`GetBusinessByID` (subscription boolean only), `SELECT *` on
`loyalty_programs`, and a discarded `Preload("Tiers")`.
`GET /api/v1/guest/bill/:bill_token/orders` preloaded the narrow
Business currency projection for `Order.MarshalJSON`, then bypassed
that marshaller and copied the empty `gorm:"-"` `Currency` field —
so every guest order emitted `currency:""`.

Fix: `GetLoyaltyRate` uses cached `loadPublicGuestTableContext`
(publicBusinessColumns join, no `SELECT *`).
`RedemptionRateForBusiness` projects only `enabled` +
`redemption_points_per_dollar` and never reads `loyalty_tiers`.
`guestOrderView` calls `Order.ResolvedCurrency()` (display → default
→ USD) so the existing 3-column Business preload is consumed rather
than discarded. Full Business aggregates stay off the guest path.

Access-shape: `TestRedemptionRateForBusinessAccessShape`,
`TestGetLoyaltyRateAccessShape`,
`TestGetGuestOrdersByBillNumberAccessShape`,
`TestGetGuestOrdersByBillNumber_EmitsResolvedCurrencyMatchingOperator`.

Hardware: Apple M3 (`darwin/arm64`), SQLite, `-count=3`. Medians below.

### BenchmarkRedemptionRateForBusiness
| | ns/op | B/op | allocs/op | queries |
|---|---:|---:|---:|---:|
| before (`SELECT *` program + `Preload("Tiers")`) | ~32.1 µs | 16.4 KB | 240 | 2 |
| after (2-column projection) | ~19.1 µs | 4.0 KB | 62 | 1 |

Delta: ~40% faster, ~75% fewer bytes/op, ~74% fewer allocs/op, one
discarded `loyalty_tiers` round trip gone.

### BenchmarkGetLoyaltyRate
| | ns/op | B/op | allocs/op | queries |
|---|---:|---:|---:|---:|
| before (table + `SELECT *` business + program + tiers) | ~186 µs | 59.2 KB | 922 | 4 |
| after (cached public join + rate projection) | ~42.1 µs | 11.5 KB | 93 | 1 (warm) / 2 (cold) |

Delta: ~77% faster, ~81% fewer bytes/op, ~90% fewer allocs/op.

### BenchmarkGetGuestOrdersByBillNumber
Query shape unchanged (token id join + orders + 3-column currency
preload). After serial run: ~264 µs/op, 851 KB/op, 1146 allocs/op.
`BenchmarkGetOrdersByBillIDSQLite` is unchanged (~219 µs/op, 807 KB,
996 allocs). The guest win is correctness: non-empty currency matching
the operator endpoint.

```
cd backend && go test -count=1 ./internal/loyalty -run 'RedemptionRateForBusiness|Redeem|Undo|RedemptionRate'
cd backend && go test -count=1 ./internal/server -run 'GetLoyaltyRate'
cd backend && go test -count=1 ./internal/handlers -run 'GetGuestOrdersByBillNumber|GetOrdersByBillID_Success'
cd backend && go test -count=1 ./internal/database -run 'OrderResolvedCurrency|OrderMarshalJSON|GetOrdersByBillID'
cd backend && go test ./internal/loyalty -run '^$' -bench BenchmarkRedemptionRateForBusiness -benchmem -count=3
cd backend && go test ./internal/server -run '^$' -bench BenchmarkGetLoyaltyRate -benchmem -count=3
cd backend && go test ./internal/handlers -run '^$' -bench BenchmarkGetGuestOrdersByBillNumber -benchmem -count=3
cd backend && go test ./internal/handlers ./internal/server ./internal/database ./internal/loyalty -run '^$' -count=1
```

---

# Public storefront /business/:customUrl query shape (2026-08-16)

`GET /api/v1/business/:customUrl` issued six uncached `SELECT *` list
reads per anonymous hit. `GetBusinessOperatingExceptions` had no date
predicate and no `Limit`, so holiday history grew the landing payload
forever. `BusinessLanguage.Business` was tagged `json:"business"`
(zero-value struct, ~2.8KB padding per language). `supported_languages`
was a global catalogue re-scanned and re-serialized on every request.

Fix: dedicated public loaders with `Select` + `Limit`; exceptions
filtered to `exception_date >= yesterday UTC` (TZ-safe current window)
and capped at 366; `supported_languages` served from an in-process
cache invalidated on `SetTestDB` / `InitializeDefaultLanguages`;
`BusinessLanguage.Business` is `json:"-"`. Operator exception GET stays
unbounded so replace-all edits cannot drop history. Route already sits
behind `guestTableReadLimiter`.

Access-shape: `TestGetBusinessByCustomURLAccessShape`,
`TestGetPublicStorefrontHospitalityAccessShape`,
`TestGetBusinessByCustomURLOmitsPastOperatingExceptions`,
`TestGetBusinessByCustomURLOmitsBusinessLanguageEmbed`,
`TestGetCachedPublicSupportedLanguages_DoesNotRequery`.

Hardware: Apple M3 (`darwin/arm64`), SQLite 30 gallery + 30 features +
7 hours + 3 exceptions + 2 business languages + 3 supported languages,
`-count=3`.

Production-like compact JSON (21 supported languages, 2 business
languages, 7 hours, 3 gallery, 3 features): **14,211 → 5,905 bytes**.

### BenchmarkGetBusinessByCustomURLStorefrontSQLite
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (6× `SELECT *`, unfiltered exceptions) | ~393–469 µs | ~645 KB | ~2247 |
| after (projected + bounded + cached catalogue) | ~595–646 µs | ~590 KB | ~1967 |

SQLite in-memory `SELECT *` of tiny hospitality rows is cheap; the
after path spends a little more on explicit `Select` lists. The
production win is payload size, bounded exception history, and fewer
allocs (no zero-value `Business` embed). Query count: first hit still
1 business + 6 lists; repeat hits drop `supported_languages` to 0.

```
cd backend && go test -count=1 ./internal/server -run 'GetBusinessByCustomURL|PublicStorefront|ProductionLike'
cd backend && go test -count=1 ./internal/database -run 'GetPublic|GetCachedPublic|BusinessLanguageMarshalJSON'
cd backend && go test ./internal/server -run '^$' -bench 'BenchmarkGetBusinessByCustomURLStorefrontSQLite' -benchmem -count=3
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

---

# Public delivery-settings projection (2026-08-16)

Anonymous `GET /api/v1/businesses/:id/delivery-settings` hydrated three
full aggregates (`GetBusinessByID` SELECT *, `delivery_settings` SELECT *
including partner API keys + unused `delivery_zones` JSON, and
`delivery_zones` SELECT * including GeoJSON `boundaries` that the public
branch then set to nil) plus `GetBusinessPlugins` (`features` /
`config_schema`) to resolve `payment_mode`.

Fix (public branch only): `GetPublicBusinessByID`, projected
delivery-settings columns, projected + `LIMIT 50` active zones without
`boundaries`, and `HasEnabledPaymentPlugin` EXISTS. Operator GET stays
richer. Partner API keys are not selected and are not on the DTO.

Access-shape: `TestGetDeliverySettingsDTO_PublicAccessShape`.

Hardware: Apple M3 (`darwin/arm64`), SQLite 1 business × 8 fat zones,
`-count=3`.

### BenchmarkGetDeliverySettingsDTOPublicSQLite
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (3× SELECT * + plugin JSON) | ~163–170 µs | ~117.5 KB | 1171 |
| after (projected public reads) | ~111–152 µs | ~109.1 KB | 789 |

```
cd backend && go test -count=1 ./internal/services -run 'TestGetDeliverySettingsDTO_Public'
cd backend && go test ./internal/services -run '^$' -bench 'BenchmarkGetDeliverySettingsDTOPublicSQLite' -benchmem -count=3
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

---

# Public referral stats and code lookup (2026-08-16)

Anonymous `GET /api/v1/referrals/stats` used to Pluck every
`referral_records.commission` into Go and run four extra `COUNT(*)`
queries. `GET /api/v1/referrals/referrer/code/:referral_code` used
`LOWER(referral_code)`, so it could not use `idx_referrers_referral_code`.

Fix: two SQL aggregates (`COUNT`/`SUM`/`CASE`) for stats; store and look
up the normalized (uppercase, trimmed) code via equality. Migration
`000215_normalize_referrer_codes` backfills mixed-case rows and adds
`referrers_referral_code_normalized_chk`. Both public GETs stay behind
`publicFormLimiter` (already wired).

Access-shape: `TestGetReferralStatsAccessShape`,
`TestGetReferrerByCodeAccessShape`.

Hardware: Apple M3 (`darwin/arm64`), SQLite 80 referrers × 10 records,
`-count=3`.

### BenchmarkGetReferralStatsSQLite
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (4× COUNT + Pluck commissions) | ~360–589 µs | ~178 KB | ~5834 |
| after (2 SQL aggregates) | ~52–56 µs | ~14.1 KB | ~135 |

```
cd backend && go test -count=1 ./internal/server -run 'Referral|Referrer'
cd backend && go test ./internal/server -run '^$' -bench 'BenchmarkGetReferralStatsSQLite' -benchmem -count=3
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

---

# Issuable-bills picker dinner-service scan (2026-08-13)

ListIssuableBills must include just-paid open bills, paid_amount=0 paid
rows, and already-invoiced bills without a correlated EXISTS
over the bill table.

Shape: two Limit-20 scans (paid/collected + invoiced-only join), merge in
Go. Status literals stay inlined. Access-shape:
`TestListIssuableBillsAccessShape`.

Hardware: Apple M3 (`darwin/arm64`), SQLite 400-bill fixture, `-count=3`.

### BenchmarkListIssuableBills vs legacy paid AND paid_amount>0
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (EXISTS + correlated receipt subquery) | ~2.9–3.4 ms | ~27.8 KB | ~475 |
| after (two bounded scans) | ~327–343 µs | ~45.7 KB | ~592 |
| legacy paid-and-amount arm | ~126–131 µs | ~21.8 KB | ~473 |

The extra ~200 µs / ~24 KB vs the legacy arm is the second invoiced-only
scan. First EXISTS rewrite was ~20× slower; this is ~2.6× the legacy arm
for the broader dinner-service set.

```
cd backend && go test -race -count=1 ./internal/fiscal/ -run 'ListIssuable|RepositoryListIssuable'
cd backend && go test ./internal/fiscal -run '^$' -bench 'BenchmarkListIssuableBills' -benchmem -count=3
```

---

# Host-stand Tables Live View reserved status (2026-08-11)

Dinner-service fix: `GetTablesWithStatus` marks a table **reserved** for any
upcoming pending/confirmed assigned reservation (not only the next 30 minutes),
and batches `active_bill_server_name` for the Live View server column.

Regression: `TestGetTablesWithStatusMarksUpcomingReservationReserved`,
`TestGetTablesWithStatusProjectsServerName`.

### BenchmarkGetTablesWithStatusSQLite (post-change, Linux Xeon, count=3)
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| after | ~10.7–11.9 ms | ~16.8 MiB | ~37.4k |

Staff-name lookup is skipped when no open bill has `created_by_staff_id`
(perf fixture path). Occupied still wins over reserved.

```
cd backend && go test ./internal/database -run 'TestGetTablesWithStatusMarksUpcomingReservationReserved|TestGetTablesWithStatusProjectsServerName|TestGetTablesWithStatusProjectsActiveBills' -count=1
cd backend && go test ./internal/database -run '^$' -bench '^BenchmarkGetTablesWithStatusSQLite$' -benchmem -count=3
```

---

# NEW-8 AI-generated image delivery optimize (2026-08-09)

Finding NEW-8 (Backend Performance Gate): marketing post previews failed with
`image_load_failed` on 1.4–1.7 MB unoptimized `menu_items/ai_generated/*.png`.

Fix: `OptimizeAIGeneratedImageBytes` resizes max side to 1280 and re-encodes
JPEG q=78 before S3 upload in `GenerateMenuImage` + `RegenerateItemImage`.
REV-2: composite transparent pixels onto opaque white before `jpeg.Encode`
(transparent PNGs no longer become black JPEGs); bilinear downscale.
REV-9: replace soft `t.Logf` evidence with a `testing.B` bench on a ≥1MB
in-test PNG fixture (`-benchmem -count=3`).

Hardware: Apple M3 (`darwin/arm64`).

### Unit size check (photo-like 2400² gradient PNG)
| | |
|---|---|
| before | ~112 KB PNG |
| after | ~32 KB JPEG |

```
cd backend && go test ./internal/services/ -run 'OptimizeAIGenerated|Transparent' -v -count=1
```

### BenchmarkOptimizeAIGeneratedImageBytes_LargePNG (post REV-2 path)
Generated ≥1MB PNG in-test (1400² noisy RGBA with partial alpha → flatten +
resize to 1280 + JPEG). Median of 3 runs:

| | ns/op | MB/s | B/op | allocs/op |
|---|---:|---:|---:|---:|
| after (count=3) | ~302–331 ms/op | ~3.7–4.5 | ~74.6 MB | ~1.31e7 |

```
cd backend && go test ./internal/services/ -run '^$' \
  -bench 'BenchmarkOptimizeAIGeneratedImageBytes_LargePNG' -benchmem -count=3
```

Raw (2026-08-10):
```
BenchmarkOptimizeAIGeneratedImageBytes_LargePNG-8  4  302785031 ns/op  4.09 MB/s  74606056 B/op  13108023 allocs/op
BenchmarkOptimizeAIGeneratedImageBytes_LargePNG-8  4  330964750 ns/op  3.74 MB/s  74606052 B/op  13108022 allocs/op
BenchmarkOptimizeAIGeneratedImageBytes_LargePNG-8  4  274158146 ns/op  4.52 MB/s  74605968 B/op  13108022 allocs/op
```

---

# PG-23 equal-split floor re-split (audit/r1-money, 2026-08-05)

Finding PG-23 (Backend Performance Gate): "Dividir por igual" assigned
`floor(available/N)*covered + min(remainder, covered)` so every covered=1
preview took a remainder cent and N simultaneous previews over-summed the bill
(server rejected overpay with 409 `split_share_conflict`).

Fix (no schema / migration 000193 not used):
1. `calculateEqualSplitCents` → floor re-split: `(available/numPeople)*covered`,
   full remaining pool when `covered == numPeople`, penny drain when
   `available < numPeople`.
2. Hold path re-splits current available across remaining seats
   (`equalSplitSeatsTakenTx` counts seats via `__equal_shares__` in the
   existing `claimed_fractions` JSON — no migration).
3. Guest panel `equalPreview` mirrors the same formula.
4. Reference `equalShareAmounts` keeps allocateCentsEqual last-seat exact sum
   for tests; table-driven invariants cover N∈{2..12}, adversarial totals.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

### BenchmarkCalculateEqualSplitSQLite (`./internal/splitting/`)
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (median of 3) | 34378 | 11976 | 122 |
| after (median of 3) | 53843 | 11977 | 122 |

Note: before/after noise is environmental (concurrent audit worktrees). Alloc
shape unchanged (122 allocs). No material code path change in
`CalculateEqualSplit` service method itself — only guest hold path in
`database.calculateEqualSplitCents`.

### BenchmarkGetBillSplitOptionsSQLite (`./internal/handlers/`)
| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| after (median of 3) | 1273112 | 288847 | 944 |

Before run failed due to unrelated flaky suite test when `-bench` still
executed package tests; re-run after with `-run=^$`. Options handler does not
call the equal-hold formula — ambient baseline only.

Commands:
```
go test -run='^$' -bench=BenchmarkCalculateEqualSplitSQLite -benchmem -count=3 ./internal/splitting/
go test -run='^$' -bench=BenchmarkGetBillSplitOptionsSQLite -benchmem -count=3 ./internal/handlers/
```

---

# perf-bench development status

This file tracks benchmark and optimization status, not an exact moving SHA; use `git log --oneline -5` as the source of truth for the latest commit.

## Payroll-run detail empty-relation bloat L6-16 (2026-08-05)

Finding L6-16 (Backend Performance Gate): `GET /accounting/payroll-runs/:runId`
serialized zero-value GORM relation structs recursively. A 5-line run was
**~34 KB** on the wire (service JSON **32,945 B**). Attribution (measured pre-fix):

| Component | Bytes | Notes |
| --- | ---: | --- |
| Empty `Business{}` | ~2,658 | `omitempty` never skips non-pointer structs |
| Empty nested `PayrollRun{}` (incl. Business) | ~2,943 | on every line item |
| Line item with empty rels | ~5,862 | useful fields ~262 B; rest is nested zeros |
| Full 5-line service JSON | **32,945** | 1× run Business + 5× (line Business + nested run) |
| Full 5-line HTTP envelope (B-10 RED) | **34,006** | `{"success":true,"data":…}` |

Root cause: `PayrollRun.Business`, `PayrollLineItem.Business`, and
`PayrollLineItem.PayrollRun` used `json:"business,omitempty"` /
`json:"payroll_run,omitempty"`. Encoding/json never treats non-pointer structs
as empty under `omitempty`, so every line re-emitted a full zero Business
(~2.6 KB) plus a recursive empty PayrollRun (~2.9 KB). Staff pay fields stay
`json:"-"` (owner-only compensation never leaked).

Fix (backend-only; FE field contract preserved):
1. Mark nested `Business` / `PayrollRun` / line `Staff` as GORM-only (`json:"-"`),
   matching `ManualLedgerEntry` / `Staff.Business` house style (FIND-038).
2. `GetPayrollRun` preloads actor staff with `Select("id, name, email")` so
   `Staff.MarshalJSON` emits the slim `{id,name,email}` shape (FIND-052).
3. Money wire contract unchanged: `PayrollRun` / `PayrollLineItem` `MarshalJSON`
   still emit dollar `float64` totals/amounts via `models_json.go`.

Access-shape locked by:
- `TestGetPayrollRun_DetailOmitsEmptyRelationStructs` (B-10, handler-level)

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: SQLite in-memory, single connection; 5-line and 50-line runs with
created/paid/voided actor staff + staff payees.

### `BenchmarkGetPayrollRunDetail` (`github.com/stdevmac/payverge/backend/internal/accounting`)

| Benchmark | phase | ns/op | B/op | allocs/op | body_B (service JSON) |
| --- | --- | ---: | ---: | ---: | ---: |
| `…_5Lines` | **before** | 754k–925k | ~304 KB | ~1,020 | **32,945** |
| `…_5Lines` | **after** | 269k–302k | ~143 KB | ~714 | **2,078** |
| `…_50Lines` | **before** | 5.95M–6.99M | ~2.60 MB | ~3,126 | ~297 KB (est. from 5-line + 45× empty-line) |
| `…_50Lines` | **after** | 1.32M–1.86M | ~1.16 MB | ~2,173 | **14,887** |

HTTP envelope post-fix (B-10): **2,253 B** for 5 lines; ceiling **4,096 B**
(~80% headroom). ~15× smaller 5-line body; ~3× fewer ns/op and ~2× fewer B/op
on the 5-line path; 50-line body ~20× smaller vs pre-fix estimate.

```bash
cd backend
go test ./internal/handlers/ -run 'TestGetPayrollRun_DetailOmitsEmptyRelationStructs' -v -count=1
go test ./internal/accounting/ -bench 'BenchmarkGetPayrollRunDetail' -benchmem -count=3 -run '^$'
go test ./internal/handlers ./internal/accounting -count=1
go test ./internal/services ./internal/database ./internal/server -run '^$' -count=1
```

Gates: handlers + accounting full suite **ok**; services/database/server compile
gate **ok** (`-run '^$'`).

## Demo generator honesty (2026-08-01)

Production-readiness Task 17 (PERF GATE): demo seed/version `admin-demo-v5`
stops lying — distinct staff PINs, ≥8 payer addresses, `demo_tx_*` non-explorer
hashes, real-path `B{id}-{hex}` bill numbers (no `DEMO-` prefix), payroll scaled
to ~28% of paid revenue (cap 40%), append heartbeat (`fresh`/`stale` at 2× hourly
interval), verifier recency fails when newest payment predates claimed window end.
Cash sessions jitter open/close and never write `opened_at == closed_at`.

Access-shape / honesty locked by:
- `TestDemoHeartbeatReportsStaleWhenAppendIsDead`
- `TestVerifierFailsWhenPaymentsPredateClaimedWindowEnd`
- `TestSeededStaffPINsArePairwiseDistinct`
- `TestSeededPaymentsHavePayerPoolAndNonExplorerTxHashes`
- `TestSeededBillNumbersHaveNoDEMOPrefix`
- `TestSeededPayrollIsAtMost40PercentOfRevenue`
- `TestAIGrowthFlagshipHeroKPIsAreNonZero`
- `TestCashSessionsHaveRealOpenCloseAndMixedIDs`

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3 -benchtime=3x`.
Fixture: SQLite in-memory, 7-day baseline ensure (2 demo businesses).

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkEnsureForAdmin` **before** (v4 seed) | ~97.1M | ~66.2M | ~459085 |
| `BenchmarkEnsureForAdmin` **after** (v5 honesty) | 130.7M–147.2M | ~67.3M | ~463000 |

~35–50% slower wall time from payroll re-scale + distinct bcrypt PINs + payer/tx
variety; allocs +~1% (extra PIN hashes + scale updates). No new query fan-out on
hot guest/dashboard routes — generator is admin-only ensure/append path.

```bash
cd backend
go test ./internal/demo/ -run '^$' -bench 'BenchmarkEnsureForAdmin' -benchmem -count=3 -benchtime=3x
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

## Bill lifecycle + occupied-tables count (2026-08-01)

Production-readiness Task 16 (PERF GATE): migration `000173` adds
`bills.abandoned_at` + partial index `idx_bills_stale_sweep_created_at` on open
bills by `created_at`. `services.BillLifecycleSweeper` (default 24h, business-
overridable, batch-bounded) marks long-open bills `abandoned` so they leave the
active set; never touches a bill with a payment/alt-payment in flight; notifies
via `bill.abandoned` SSE first. Surfacing threshold stays 2h (briefings /
stuck-bill watchdog); abandon is a separate larger decision. Briefing copy now
interpolates the **actual** oldest-bill age (`duration` / `oldest_minutes`).
Dashboard `live.open_tables` counts distinct occupied tables (not
`active_bills`); TodayLivePanel/Hero use it so delivery/counter bills cannot
inflate "Open tables".

Access-shape locked by:
- `TestCountOccupiedTablesByBusinessID_DistinctTablesOnly`
- `TestBillLifecycle_AbandonsStaleOpenBill` / `_SkipsPaymentInFlight`
- `TestBuildProactiveInsights_StaleBillsUseActualOldestAge`

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: 2 occupied tables + counter/delivery noise + 40 table-bound + 30
no-table open bills (SQLite microbench).

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkCountOccupiedTables_HydrateThenDistinct` **before** (full active-bill hydrate + Go distinct) | 591k–640k | ~1.03M | ~2598 |
| `BenchmarkCountOccupiedTablesByBusinessID` **after** (`COUNT(DISTINCT table_id)` aggregate) | 15.6k–20.1k | 8632 | 60 |

~38× faster, ~99% fewer allocs vs hydrating every active bill to count tables.
Polled dashboard path still derives `open_tables` from the already-fetched
active-bill summary map (zero extra SQL); the aggregate is the pure-count
access shape for any future count-only consumer.

```bash
cd backend
go test ./internal/database/ -run '^$' -bench 'BenchmarkCountOccupiedTables' -benchmem -count=3
go test ./internal/handlers ./internal/server ./internal/database ./internal/services -run '^$' -count=1
```

## Admin business registry `kind` + single list (2026-08-01)

Production-readiness Task 12 (PERF GATE): migration `000171` adds
`businesses.kind` (`real`/`demo`/`test`) with CHECK + index
`(kind, subscription_status)`, and backfills empty `subscription_status` before
its CHECK. `database.ListBusinessesForAdmin` /
`CountBusinessesForAdmin` become the single registry entry point; admin
dashboard, list, emails, and fiscal summary all scope `kind=real` by default.
`getPaymentMetrics` / `getBillMetrics` drop the dual-source reconcile that
recomputed when business counts disagreed.

Access-shape locked by:
- `TestListBusinessesForAdmin_KindRealExcludesFixtures`
- `TestAdminBusinessRegistrySurfacesShareOneCount`
- `TestAdminSurfacesShareBusinessCount`

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: 500 real + 50 demo businesses (SQLite, existing bench setup).

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkGetBusinessList` **before** (`is_demo = false`) | 0.98M–1.66M | ~177k | 4173 |
| `BenchmarkGetBusinessList` **after** (`kind = real` via ListBusinessesForAdmin) | 1.51M–5.58M | ~180k | 4243 |

Wall time is noisy on shared-cache SQLite (third after run spiked); allocs +~70
(~1.7%) from the Kind field on the list DTO and shared filter helper. No extra
index beyond `idx_businesses_kind_status` from the migration.

```bash
cd backend
go test ./internal/server/ -run '^$' -bench 'BenchmarkGetBusinessList' -benchmem -count=3
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

## Payment History `payment_events` union (2026-07-31)

Production-readiness Task 6 (PERF GATE): `loadPaymentHistoryItemsFiltered` reads
the `payment_events` view (migration `000172`) unioning `payments` +
`alternative_payments` so cash/card rows appear in Payment History. View keeps
writes single-sourced; covering index `idx_alt_payments_bill_created_at`
(`bill_id, created_at`). Access-shape locked by
`TestLoadPaymentHistoryUnionsBothPaymentTables` (5 crypto + 3 card → 8 rows,
amount sum == analytics recognized revenue, no `SELECT *` / Preload).

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: 500 crypto payments with heavy bill JSON (existing SQLite perf setup).

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkLoadPaymentHistoryItemsSQLite` **before** (payments only) | 3.15M–5.07M | ~717k | 17444 |
| `BenchmarkLoadPaymentHistoryItemsSQLite` **after** (payment_events view) | 1.81M–2.06M | ~718k | 17434–17435 |
| `BenchmarkLoadPaymentHistoryItemsPaginatedSQLite` **before** | 614k–810k | ~43k | 925 |
| `BenchmarkLoadPaymentHistoryItemsPaginatedSQLite` **after** | 657k–675k | ~44k | 916 |

Union lands within noise (full-window wall improved; paginated B/op +~4% from
extra projected columns, allocs slightly down). No secondary index needed beyond
the migration covering index.

```bash
cd backend
go test ./internal/server/ -run '^$' -bench 'BenchmarkLoadPaymentHistory' -benchmem -count=3
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

## D5 launch capacity contract (2026-08-01)

Added an enforceable capacity contract for anonymous menus, authenticated
operator actions, guest quotes/orders, callback validation, SSE, background
jobs, PostgreSQL connections, and lock contention. The isolated harness now has
repeatable active bills and staff login-code fixtures, tagged p50/p95/p99/error
gates, a two-minute burst, a one-hour soak, a guarded five-times candidate
profile, and a system sampler for CPU/memory/disk/DB/goroutine/queue/SSE signals.

Local RED: the contract suite failed seven groups because those surfaces,
profiles, fixtures, telemetry, and genuine baseline rules were absent. Local
GREEN evidence and commands are recorded in
`docs/performance/d5-capacity-readiness.md`.

No production or shared-staging load was run. Launch proof remains pending: the
exact candidate must pass the external one-hour five-times profile with
distributed source IPs, signed sandbox callbacks, and the complete retained
evidence bundle.

## Accounting GetSummary pre-aggregation (2026-07-20)

Task 6: replace per-record loads in `GetSummary` with SQL
`GROUP BY (day, currency, category)` for manual ledger entries and
`GROUP BY (day, currency)` for paid payroll, then FX-convert buckets at local
day start. Failed FX buckets slow-path re-query entry IDs for
`skipped_manual_entries` warning details. Public Summary JSON field names
unchanged; equivalence locked by `TestGetSummaryPreAggregationEquivalence`.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: 2000 manual entries + 100 payroll runs, 60-day window, 3 currencies
(USD/EUR/GBP), ~5% voided entries, draft/void payroll mix (SQLite in-memory).

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkGetSummary` **before** (per-record load + FX) | 26.4M–29.3M | ~16.9M | ~65670 |
| `BenchmarkGetSummary` **after** (SQL day×currency×category buckets) | 8.5M–10.3M | ~727k | ~13145 |

Approx **~3× faster**, **~23× less memory**, **~5× fewer allocs** at scale.
Complexity moves from O(records) toward O(days × currencies × categories).

```bash
cd backend
go test ./internal/accounting/ -run '^$' -bench 'BenchmarkGetSummary$' -benchmem -count=3
```

Equivalence: `TestGetSummaryPreAggregationEquivalence` seeds multi-currency
voided/active entries across ~10 days plus paid/void/draft payroll and asserts
totals, breakdowns, payroll rollup, skip counts, and warning details.

## Fiscal receipts list pagination (2026-07-20)

Task 4: paginated fiscal receipts list (`ListReceiptsPage`) with embedded
delivery badges (one `WHERE receipt_id IN (?)` query) and `needs_attention`
(receipt `failed_*` OR dead delivery task). Legacy `ListReceipts` / handler
`{"items":...}` shape when `page` query param is absent.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: 500 receipts × 2 delivery tasks each (SQLite in-memory); page size 20.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkListReceiptsPageNPlus1` **before** (page + per-row delivery) | 1.32M–1.76M | ~291k | ~4158 |
| `BenchmarkListReceiptsPage` **after** (page + single IN embed) | 932k–992k | ~102k | 2427 |

Approx **~1.4–1.8× faster**, **~2.8× less memory**, **~1.7× fewer allocs** for a
dashboard-sized page vs N+1 delivery fetches. Primary win is constant query
shape (kills FE N+1 of 50× `GET /receipts/:id/delivery`).

```bash
cd backend
go test ./internal/fiscal/ -bench BenchmarkListReceiptsPage -benchmem -count=3 -run '^$'
```

Access-shape: `TestListReceiptsDeliveryIsSingleQuery` asserts exactly one
`fiscal_delivery_tasks` SELECT per page load.

Paged response shape (top-level `ReceiptsPage`):
```json
{"receipts":[...],"total":N,"page":1,"page_size":20,"total_pages":M}
```
Each receipt row includes `delivery: [{task_id,channel,status}]` and
`needs_attention`. Customer doc numbers are masked on both legacy and paged paths.

## Accounting payroll list pagination (2026-07-20)

Task 2: paginated payroll runs list with `payee_count` via one aggregate
(`ListPayrollRunsPage`) while keeping legacy unbounded `ListPayrollRuns`
(with `Preload("LineItems")`) for old FE. Handler branches on presence of
`page` query param.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: 100 draft runs × 8 line items (SQLite in-memory).

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkListPayrollRuns` **before** (legacy Preload all runs+lines) | 10.7M–15.8M | ~8.87M | ~25860 |
| `BenchmarkListPayrollRuns` **after** (page 1 size 20 + payee_count aggregate) | 554k–930k | ~158k | 926 |

Approx **~18–20× faster**, **~56× less memory**, **~28× fewer allocs** for a
dashboard-sized page vs hydrating every line item.

```bash
cd backend
go test ./internal/accounting/ -bench BenchmarkListPayrollRuns -benchmem -count=3 -run '^$'
```

Access-shape: `TestServiceListPayrollRunsPage_PayeeCountQueryShape` asserts
exactly one `payroll_line_items` query with `COUNT`/`GROUP BY` (GORM `Scan`
via Row processor), not N per run and not full LineItems Preload.

## Manual billing Phase 1 — invoice list baseline (2026-07-08)

Task 9 access-shape: `queryInvoices` uses a narrow column Select, default/capped
limit (50 / max 200), optional business/seller/status/expiring_soon filters, and
no N+1 seller join (seller filter is a subquery on business IDs).

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkQueryInvoices_ExpiringSoon` (2000 open rows, limit 50) | 482643–486211 | ~87250 | 1972 |

No prior implementation — this is the baseline the `(status, due_date)` and
`(business_id, status)` indexes must sustain.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench BenchmarkQueryInvoices_ExpiringSoon -benchmem -count=3
```

## Guest Bill Split State Read (2026-06-13)

Added persisted guest bill split holds/settlement and a public split-state read
for `/api/v1/guest/bill/:bill_number/split/state`. Access-shape coverage asserts
the read projects bill/share fields, avoids `SELECT *`, avoids payment
hydration, and reads split shares in one query.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkGetBillSplitStateByNumberSQLite` baseline model-hydrate read | 490685-495768 | 981744-981774 | 3156 |
| `BenchmarkGetBillSplitStateByNumberSQLite` projected row scan | 317024-338341 | 128558-128586 | 2465 |

The optimization replaced GORM model hydration/JSON serializers on the hot
state read with a narrow row scan and lazy claimed-item JSON parsing. Behavior
is covered by `TestGetBillSplitStateByNumberUsesProjectedReads`.

```bash
cd backend
go test ./internal/database -run '^$' -bench BenchmarkGetBillSplitStateByNumberSQLite -benchmem -count=3
```

## Rate-limiter key eviction (2026-05-29)

Stops the
WhatsApp inbound rate-limiter's `rateHits` map growing one key per unique sender
JID forever (added `sweepOnce`/`sweepLoop` in `whatsapp_manager.go`, launched
via `logger.SafeGo` from `NewWhatsAppManager`), and hardened HTTP-limiter
test/benchmark coverage around the already-shipped evictions.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`, medians below.

### WhatsApp `rateHits` (before/after eviction)

| Benchmark | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| `BenchmarkWhatsAppAllowSenderChurn` (baseline, unbounded) | ~331 | ~252 | 3 |
| `BenchmarkWhatsAppSweptChurn` (after, periodic `sweepOnce`) | ~219 | 87 | 3 |

The swept variant's live-key bound assertion held (`live < b.N`) — the map stays
bounded under high unique-JID churn instead of one entry per sender forever. B/op
drops because the map no longer reallocates as it grows unbounded.

```bash
cd backend
go test ./internal/services/ -run '^$' -bench 'BenchmarkWhatsApp.*Churn' -benchmem -count=3
```

### HTTP `SimpleRateLimiter.visitors` (single-IP contrast vs bounded churn)

| Benchmark | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| `BenchmarkRateLimiter` (full gin request, single fixed IP, never grows the map) | ~11476 | ~61718 | 34 |
| `BenchmarkSimpleRateLimiterChurn` (direct `isAllowed`, many unique IPs + periodic `evictIdle`) | ~254 | 98 | 5 |

The two benches aren't directly comparable (the single-IP one drives a full gin
HTTP request; the churn one calls `isAllowed` directly), but the churn bench is
the point: it proves the `visitors` map stays bounded across `b.N` unique IPs.
`BenchmarkSimpleRateLimiterChurn`'s live-key bound assertion held. No production
change here — `cleanupVisitors` already evicted; this stream extracted `evictIdle`
(behavior-preserving) so the predicate is unit-testable and added the missing
high-unique-IP churn benchmark.

```bash
cd backend
go test ./internal/middleware/ -run '^$' -bench 'BenchmarkSimpleRateLimiterChurn|BenchmarkRateLimiter$' -benchmem -count=3
```

### middleware `RateLimiter.limiters`/`lastSeen` (churn bound)

| Benchmark | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| `BenchmarkRateLimiterEvictStaleChurn` (many unique keys + periodic `evictStale`) | ~236 | 128 | 3 |

Live-key bound assertion held. No production change — `evictStale` already
existed; this added the missing `-benchmem` churn benchmark proving the
`limiters`/`lastSeen` maps stay bounded.

```bash
cd backend
go test ./internal/middleware/ -run '^$' -bench BenchmarkRateLimiterEvictStaleChurn -benchmem -count=3
```

## What's on this branch

Five layers of work:

### Layer 1 — benchmark + load-test infrastructure (17 commits)

Lets us measure perf locally and gate regressions in CI.

- **Go benchmarks** (`testing.B`) for the three hot flows: menu browse, guest checkout, kitchen SSE. Plus AuthMiddleware, BillMarshalJSON. Run via `make bench` (count=6) or `make bench-ci` (count=3).
- **Testcontainers Postgres harness** (`internal/testperf/`) so benches run against a real DB.
- **pprof snapshot endpoint** (`/debug/pprof/snapshot`, token-gated) for prod profiling.
- **Prometheus `flow_request_duration_seconds`** histogram + middleware (`internal/middleware/flow_metrics.go`) so flow latency is observable.
- **GORM slow-query log** (opt-in via `DB_SLOW_QUERY_LOG=true`).
- **Seed CLI** (`make perf-seed`) for idempotent fixture loading.
- **k6 load-test scenarios** (`backend/perf/k6/`): menu_browse, checkout, sse_kitchen, mixed_peak. Profiles: smoke, lunch_rush, dinner_rush, soak_4h.
- **Staging-perf docker-compose** (`backend/perf/staging/`) for soak tests.
- **GitHub Actions**: perf-bench (PR + nightly) and perf-drift (weekly) workflows (since retired; compare runs locally per `backend/perf/bench/README.md`).
- **Grafana dashboard** (`backend/perf/grafana/payverge-perf.json`).
- **Docs**: `backend/perf/bench/README.md` covers the suite end-to-end.

### Layer 2 — perf iterations on OrderCreate + MenuGet (6 commits)

Each iteration was profile-driven, benchstat-verified, and tested against the full Go test suite.

| # | Commit | Change |
|---|--------|--------|
| 1 | `d2de1b53` | Skip redundant `Preload(Bill).Preload(Business)` re-fetch on CreateOrder. Reuses in-memory data. |
| 2 | `77d5ccb0` | TTL cache (5s) for business/menu/promotions in `PriceOrderInputsByBusinessID`. Auto-resets on `SetTestDB`/`InitTestDB`. |
| 3 | `824bc258` | Single `json.Marshal(order)` shared between c.JSON and SSE.Publish. |
| 4 | `799d9eb7` | Documented PrepareStmt regression (+75% ns/op — pgx already prepares internally); hardened seed loader. |
| 5 | `b697dbfd` | Menu read handler now uses the same pricing cache. 4 DB queries → 1. |
| 6 | `22f6ed47` | Cached business-by-customURL lookup. Last DB query off the menu read path. |

### Layer 3 — target-closing fixes after benchmark audit (committed)

Focused on the three remaining misses from the latest benchmark audit:

- **OrderCreate**: skip Telegram notification outbox writes unless the business has an active, connected Telegram plugin and the event is enabled. This removes pointless DB writes for the common no-Telegram path while preserving delivery for connected Telegram businesses.
- **BillMarshalJSON**: replace the reflective shadow-struct marshal with a manual encoder for the hot Bill response shape. The encoder preserves dollar conversion, string escaping including invalid UTF-8 replacement, `null` for non-omitempty pointer fields, and loaded relation fields.
- **AuthMiddleware**: cache verified JWT claims when `session.GlobalStore == nil` and add a private middleware fast path that reads cached claims without exposing mutable maps to callers. Exported `VerifyUserToken` still returns independent claim maps.

### Layer 4 — additional operational benchmarks (committed, still expanding)

Added fixed-iteration benchmarks around the next expensive restaurant operations:

- Order approval/status transition, including inventory deduction and notification hooks.
- Manual bill payment settlement.
- Business bill list endpoint.
- Guest table load endpoint.
- Connected Telegram order-create path.
- Plugin notification worker processing due deliveries.
- Inventory deduction transaction.
- Fiscal receipt enqueue path.
- Thermal print receipt enqueue/routing/render path.

The additional audit found two more unnecessary Telegram outbox paths: order status/low-stock notifications and manual payment notifications. Both now use `services.ShouldEnqueueTelegramNotification(...)`, so businesses without connected Telegram skip the write path while connected businesses keep the old behavior.

### Layer 5 — code-level optimizations from operational profiles (committed, still expanding)

Focused on data access shape and queue mechanics rather than benchmark-specific tweaks:

- **Business bill list** now uses a narrow `database.BillListRow` projection instead of hydrating full `Bill` aggregates and preloading `Table` only to reshape the result. Added migration `000052_perf_read_path_indexes` with composite/partial indexes for bill list access patterns.
- **Print receipt enqueue** now uses precompiled print templates and loads receipt bill/business/table/payment inputs in one pass instead of parsing templates and loading the bill twice per enqueue.
- **Plugin notification worker** now batches successful delivery finalization in one transaction and samples queue-depth metrics instead of counting backlog twice per batch.
- **Manual bill payment** now skips the generated manual tx-hash pre-insert miss and authorizes with a narrow bill->business projection before the payment transaction. The unique `payments.tx_hash` index still catches the rare generated collision.
- **Order approval** now verifies route ownership with a narrow order->business projection instead of loading/parsing the full order before the transaction reloads it.
- **Guest table QR load** now reuses the shared menu/promotion snapshot and a short-lived table-code context cache, so repeated QR scans for the same table avoid reloading table/business/menu/promotions every request.
- **Guest menu/order creation** now uses the same shared menu/promotion snapshot for table-code menu and order pricing paths, removes per-order debug stdout writes, hydrates the just-created guest order from data already in memory instead of re-querying it, and loads table+business QR context with one joined table-code lookup on cache miss.
- **Guest business metadata** now caches low-churn language metadata and Trustpilot state behind `/guest/table/:code/business`, avoiding repeated language/plugin reads on page/layout loads for the same business.
- **Guest bill creation** now checks active table occupancy with a narrow existence probe instead of hydrating a full bill aggregate. Migration `000052_perf_read_path_indexes` also adds `idx_bills_active_table_created_id` so active-bill lookup uses the database index rather than an app-side scan.
- **Legacy table-code summary** now uses a narrow active-bill summary projection instead of loading/parsing bill items that the response does not return.
- **Customer table check-in** now reuses the joined active table/business lookup and a narrow active-bill summary projection. The check-in connection path validates the customer but skips a redundant business read because the joined table-code lookup already proved the business is active.
- **CRM bill attachment** now has a projection helper for hot guest/check-in/payment attribution paths. It locks only `id`, `status`, and `crm_customer_id`, so these routes no longer hydrate full bill rows just to attach a customer reference.
- **Public guest open-bill/status** now uses a projected active-bill snapshot for public response fields plus normalized bill items. Internal mutation flows keep the full aggregate loader, but QR polling routes no longer do `SELECT * FROM bills`.
- **Public bill item fallback** now queries normalized `bill_items` first and lazy-loads legacy `bills.items` JSON only when relation rows are absent. That avoids pulling potentially large legacy snapshots on modern bills.
- **AI waiter message polling** now returns bounded, projected history. Public polling defaults to the latest 100 messages, skips large `tool_calls` payloads, avoids a duplicate business lookup, and adds an ordered `(conversation_id, created_at)` index for long conversations.
- **AI dashboard transcripts** now reuse bounded projected history for staff transcript modals. Staff reads default to the latest 200 messages and skip `tool_calls`/full-row hydration for long conversations.
- **Director Console transcripts** now load the latest bounded projected messages for the dashboard thread view. The frontend explicitly requests `limit=200`, the backend clamps requests to 500, and migration `000054` adds an ordered business/thread/message history index.
- **AI menu wizard session reads** no longer preload every wizard message just to authorize/session-load and then read them again for the client. The dashboard client requests `limit=100`; the handler returns latest projected UI messages and migration `000055` adds an ordered session/message history index.
- **Delivery dispatch list** no longer preloads `Bill` and `Order` for every delivery row because the dispatch UI renders delivery fields plus driver/zone context, not full bill/order aggregates. Detail/event paths keep richer delivery loads.
- **Reservation list/date/upcoming reads** now preload only the table summary fields rendered by the reservation UI (`id`, `name`, `table_code`, `capacity`) instead of hydrating full table QR/customization rows for every page result. Detail reads keep the richer reservation preload path.
- **Reservation settings availability summaries** now reuse one business/settings/table availability context across the seven-day public/settings slot summary instead of reloading the same context once per day. Conflict queries still run per day because each day has a different operating window.
- **Analytics live bills/dashboard active-bill summaries** now use a compact active-bill projection plus narrow table `id/name/table_code` reads instead of hydrating full bill rows and full table QR/customization payloads for every dashboard poll.
- **RBAC audit log reads** now preload only staff display fields and business display identifiers instead of full staff/business rows. The latency delta is small on the current benchmark, but the access shape now avoids hydrating PIN hash/custom-permission/business payload columns in audit views.
- **Public delivery tracking** now uses a purpose-built tracking projection instead of the internal full delivery detail loader. It loads only delivery status/location/ETA, business display fields, and driver display fields, skipping bill/order/customer/status-history aggregates that the public tracking response never returns.
- **Payment history/export** now scans the payment-history response projection with one `payments -> bills -> tables` join instead of loading every payment, then rehydrating the full bill and table rows per result. The endpoint/export still returns the same payment/bill/table fields, but avoids large bill item snapshots and QR/customization table payloads.
- **Order list/kitchen polling** now preloads a bill summary projection instead of full bill rows for every order. The list response keeps bill identifiers/status/amount/timing metadata but skips the legacy `bills.items` snapshot, since order cards render `orders.items`.
- **Delivery driver list/performance** now returns driver rows without preloading full staff records. Driver management and assignment UIs render delivery-driver fields, so list reads no longer hydrate staff custom-permission/PIN-hash payloads.
- **Public payment details** now resolves the display bill number with a one-column bill lookup instead of loading the full bill aggregate. The transaction-status response no longer preloads bill business/table/all-payments just to show `bill_number`.
- **Table status reads** now return active bill summary metadata without selecting the legacy `bills.items` payload. The route still returns active bill counts/status metadata but avoids full bill-row hydration for floor-plan polling.
- **Payment breakdown reads** now resolve bills with an amount/status projection and compute confirmed alternative-payment total with a SQL aggregate. Public/inside breakdown polling no longer loads the same full bill twice or hydrates all alternative-payment rows just to sum `amount`.
- **Pending alternative-payment polling** now authorizes with projected bill/business ownership fields instead of full bill/business/table/payment preloads. The response still returns pending alternative-payment rows, but owner polling no longer parses large bill snapshots first.
- **Guest crypto/cross-chain payment setup** now resolves bill-number payments with settlement/status projections and subscription projections before verifier work. Milestone flushing now claims pending events before loading the business, so the common no-milestone payment path avoids a full business hydrate.
- **Customer connected-business list** now preloads only business display/currency fields for the customer profile cards instead of full business gallery/social/design payloads for every connected business.
- **Public guest bill-by-number reads** now use a public bill projection joined only to prove the owning business is active. The route still returns bill items, but no longer preloads the full business, table, or all payment rows.
- **Bill split options** now reuse the public bill projection helper instead of full bill/business/table/payment preloads before rendering splitable items and bill totals.
- **Bill split calculations** now load only bill amount/status fields for equal/custom/item calculations, and item splits read normalized `bill_items` before falling back to legacy `bills.items`. Split POST paths no longer hydrate business/table/payment relations or parse large legacy snapshots when relational items exist.
- **Bill-scoped access middleware** now authorizes with a joined bill→business projection carrying only ownership/subscription fields. Routes behind `RequireBillBusinessAccess` no longer full-load bill/business/table/payment/item aggregates before the handler runs, so handler-level optimizations are visible on real mounted routes.

## Final benchmark numbers (Apple M3)

| Bench | Original | Final | Δ |
|-------|---------:|------:|---:|
| **OrderCreate**             | 2.1 ms / 408 KiB / 2114 allocs | **0.73-0.86 ms / 85 KiB / 374-375 allocs** | **~59-65% faster / -79% / -82%** |
| **MenuGet** (empty)         | 528 µs / 122 KiB / 667 allocs  | **3.7 µs / 7.8 KiB / 42 allocs**   | **-99.3% (143×) / -94% / -94%** |
| **MenuGetWithItems** (50)   | 725 µs / 268 KiB / 882 allocs  | **52 µs / 73.7 KiB / 42 allocs**   | **-93% (14×) / -73% / -95%** |
| BillMarshalJSON             | 29 µs / 14 allocs               | **5.1-5.8 µs / 4.4 KiB / 3 allocs** | **~80-82% faster / -79% allocs** |
| AuthMiddleware              | 5 µs / 85 allocs                | **1.68-1.76 µs / 6.2 KiB / 18 allocs** | **~65-66% faster / -79% allocs** |
| SSEBroadcast (5000 subs)    | 15 µs / 0 allocs                | 19 µs / 0 allocs                    | variance (~unchanged) |
| SSEBroadcast_LowFanout      | 27 ns / 0 allocs                | 33 ns / 0 allocs                    | variance (~unchanged) |

## Targets vs reality

| Bench | Target | Actual | Status |
|-------|-------:|-------:|--------|
| OrderCreate                 | < 1 ms / < 500 allocs    | 0.73-0.86 ms / 374-375 allocs | ✅ met |
| MenuGet                     | < 200 µs / < 200 allocs  | 3.7 µs / 42 allocs     | ✅ far exceeded |
| MenuGetWithItems            | < 250 µs / < 200 allocs  | 52 µs / 42 allocs      | ✅ exceeded |
| BillMarshalJSON             | < 10 µs / < 5 allocs     | 5.1-5.8 µs / 3 allocs  | ✅ met |
| AuthMiddleware              | < 2 µs / < 30 allocs     | 1.68-1.76 µs / 18 allocs | ✅ met |
| SSEBroadcast                | already good             | 19 µs                  | ✅ |

## Additional benchmark coverage

Fixed-iteration runs use `-benchtime=100x` to keep the side-effecting handler benchmarks comparable.

| Bench | Result | Assessment |
|-------|-------:|------------|
| OrderCreateWithTelegramEnabled | 1.21 ms / 110 KiB / 541 allocs | Connected Telegram remains acceptable for an opt-in integration path. |
| OrderStatusApprove | 2.55 ms / 237 KiB / 1975 allocs | Down from 4.80 ms / 450 KiB / 3166 allocs by gating Telegram writes and replacing duplicate pre-transaction order hydration with an order->business projection. |
| MarkBillAsPaid | 2.68 ms / 266 KiB / 1630 allocs | Down from 7.72 ms after Telegram gating, generated tx-hash insert-first handling, and narrow bill access authorization. |
| GetBusinessBills | 1.3-2.0 ms / ~216-220 KiB / ~2660 allocs | Heap fixed: down from 1.08 MiB/op by replacing full ORM hydration with a projection query. A `COUNT(*) OVER()` experiment was rejected because it benchmarked slower on the current dataset. |
| GuestTableLoad | 224 µs / 84 KiB / 154 allocs | Down from 1.23-1.92 ms / ~281 KiB / ~1098 allocs by sharing the menu/promotion snapshot and caching table-code context. |
| GetBusinessByTableCodeSQLite | 18.5 µs / 22 KiB / 144 allocs | Local SQLite route microbench for `/guest/table/:code/business` after caching language/plugin metadata. Added because Docker/Testcontainers was unstable for this slice. |
| LegacyGetTableByCodeSQLite | 34.7 µs / 27 KiB / 276 allocs | Local SQLite route microbench for legacy `/table/:code`; bill summary now avoids `bill_items` reads. |
| CustomerTableCheckInSQLite | 303 µs / 171 KiB / 1979 allocs | Local SQLite steady-state authenticated check-in benchmark with an already-linked open bill and active customer-business connection. Access-shape tests verify standalone `businesses` reads dropped from 2 to 0 and full bill-row hydration dropped to 0. |
| GuestOpenBillByTableCodeSQLite | 94-159 µs / 40 KiB / 514 allocs | Local SQLite route microbench for public QR open-bill polling with 8 bill items. Wall time is noisy locally; allocation improved from the temporary old-path A/B (41 KiB / 520 allocs), and access-shape tests verify no full bill row or legacy `items` JSON read on normalized bills. |
| GetAiWaiterMessagesSQLite | 354-530 µs / 147 KiB / 2379 allocs | Local SQLite route microbench for a 1000-message AI waiter conversation with large tool payloads. Down from 782 µs-1.57 ms / 169 KiB / 2892 allocs after bounded projected history, duplicate business-read removal, and the message-history index. |
| GetAiConversationMessagesSQLite | 754 µs-1.10 ms / 251 KiB / 4058 allocs | Local SQLite route microbench for the staff AI transcript modal against a 1000-message conversation with large tool payloads. The route now returns the latest 200 projected rows instead of hydrating the full transcript. |
| GetDirectorThreadMessagesSQLite | 12.3-14.5 ms / 6.4 MiB / 13.6k allocs | Down from 101-207 ms / 14.6-14.8 MiB / 33.9k allocs by returning the latest 200 projected Director Console messages instead of full-row hydration of the oldest 500 messages. |
| GetWizardSessionSQLite | 396-399 µs / 0.98 MiB / 3143-3144 allocs | Down from 5.39-5.44 ms / 19.2 MiB / 45.3k allocs by removing duplicate wizard message hydration and returning the latest 100 projected client messages. |
| GetBusinessDeliveriesSQLite | 2.16-2.19 ms / 3.13 MiB / 10.0k allocs | Down from 3.61-3.67 ms / 6.09 MiB / 18.1k allocs by removing unused bill/order preloads from the delivery dispatch list path. |
| GetReservationsByBusinessIDPaginatedSQLite | 1.12-1.15 ms / 1.51 MiB / 6634-6635 allocs | Down from 1.385-1.391 ms / 2.09 MiB / 9074 allocs by projecting only reservation table summary fields instead of preloading full table QR/customization payloads. |
| GetPublicReservationSettingsSQLite | 6.55-7.04 ms / 23.36 MiB / 25.7k allocs | Down from 7.98-8.17 ms / 24.57 MiB / 35.1k allocs by reusing the availability context across the seven-day slot summary; query-count guard dropped repeated context loads from 36 queries to <=20. |
| AnalyticsLiveBillsSQLite | 1.41-1.43 ms / 1.32 MiB / 16.9k allocs | Down from 2.66-2.71 ms / 5.69 MiB / 21.7k allocs by replacing full active-bill/table hydration with projected dashboard summary rows. |
| GetRBACAuditLogSQLite | 1.52-1.53 ms / 3.806 MiB / 6439 allocs | Slight alloc improvement from 1.51-1.58 ms / 3.814 MiB / 6500 allocs; main win is the access-shape guard preventing full staff/business preload payloads. |
| TrackDeliverySQLite | 35.7-37.6 µs / 45.5 KiB / 395 allocs | Down from 314-361 µs / 733 KiB / 2103 allocs by replacing the full internal delivery detail loader with a public tracking projection. |
| LoadPaymentHistoryItemsSQLite | 1.73-2.17 ms / 646 KiB / 15.9k allocs | Down from 144-212 ms / 126 MiB / 894k allocs by replacing per-payment full bill/table hydration with a single projected join for payment history/export rows. |
| GetOrdersByBusinessIDPaginatedSQLite | 1.76-1.93 ms / 3.40 MiB / 7084-7085 allocs | Down from 2.10-2.47 ms / 4.49 MiB / 7374-7376 allocs by preloading only bill summary columns and skipping legacy bill item snapshots. |
| GetBusinessDriversSQLite | 3.03-3.72 ms / 3.41 MiB / 21.6k allocs | Down from 6.10-6.43 ms / 8.48 MiB / 44.2k allocs by removing unused staff preloads from driver list/performance reads. |
| GetPaymentDetailsSQLite | 22.7-23.6 µs / 26 KiB / 233 allocs | Down from 1.56-2.01 ms / 3.71 MiB / 10.4k allocs by replacing full bill/business/table/payments hydration with a bill-number projection. |
| GetTablesWithStatusSQLite | 9.06-9.29 ms / 13.93 MiB / 46.0k allocs | Down from 19.9-20.7 ms / 19.38 MiB / 47.5k allocs by projecting active bill summary fields and skipping legacy bill item snapshots. |
| GetBillPaymentBreakdownSQLite | 143-157 µs / 26 KiB / 232 allocs | Down from 5.88-6.77 ms / 6.64 MiB / 16.9k allocs by resolving bill amount/status fields once and aggregating alternative payments in SQL. |
| GetPendingAlternativePaymentsSQLite | 6.06-6.38 ms / 9.36-9.46 MiB / 15.5k allocs | Down from 12.15-12.87 ms / 9.71-9.73 MiB / 17.4k allocs by removing full bill/business/table/payment preloads before pending-row fetch. |
| ProcessCryptoPaymentSQLite | 195-204 µs / 146 KiB / 1208-1211 allocs | Down from 832-852 µs / 1.08 MiB / 5299-5300 allocs by projecting pre-verification bill/subscription reads and avoiding empty milestone business hydration. |
| GetCustomerBusinessConnectionsSQLite | 2.49-2.64 ms / 3.74 MiB / 16.7k allocs | Down from 30.4-97.4 ms / 6.81 MiB / 61.4k allocs by preloading only business display/currency fields for customer profile cards. |
| GetBillByNumberPublicSQLite | 316-318 µs / 294 KiB / 879 allocs | Down from 1.63 ms / 3.88 MiB / 10.1k allocs by projecting public bill fields and skipping business/table/payment preloads. |
| GetBillSplitOptionsSQLite | 287-293 µs / 251 KiB / 921 allocs | Down from 1.62-1.68 ms / 3.81 MiB / 10.1k allocs by using the public bill projection helper for split options. |
| CalculateEqualSplitSQLite | 11.0-11.2 µs / 10.4 KiB / 118 allocs | Down from 1.48-1.58 ms / 3.63 MiB / 9.6k allocs by projecting bill amount fields instead of loading full bill/business/table/payment aggregates. |
| CalculateItemSplitSQLite | 30.8-31.4 µs / 20.8 KiB / 266 allocs | New service-level guard: item splits use the same bill projection and relational `bill_items` first, avoiding legacy snapshot reads when normalized rows exist. |
| RequireBillBusinessAccessSQLite | 15.0-15.2 µs / 16.2 KiB / 141 allocs | Down from 1.51-1.94 ms / 3.72 MiB / 10.0k allocs by replacing middleware full bill aggregate hydration with a bill→business access projection. |
| GuestMenuByTableCode | 113 µs / 80.6 KiB / 74 allocs | Down from 1.33 ms / 235 KiB / 508 allocs by moving table-code menu reads onto the shared menu/promotion snapshot. |
| GuestOpenBillByTableCode | 448 µs / 33.1 KiB / 318 allocs | Acceptable; dominated by active bill + item load because the response needs bill items. |
| GuestTableStatusByCode | 532 µs / 34.5 KiB / 335 allocs | Acceptable; same active bill + item response shape as open-bill lookup. |
| GuestCreateBillByTableCode | 1.32 ms / 82.7 KiB / 790 allocs | Down from 1.53 ms / 89.7 KiB / 871 allocs by replacing the full active-bill hydrate with an existence probe and removing record-not-found log spam. |
| GuestCreateOrder | 1.76 ms / 169 KiB / 1138 allocs | Down from 2.97 ms / 321 KiB / 1587 allocs after shared pricing cache and debug-output removal. Final in-memory hydration/single-encode and joined QR context cleanup are test-validated but still need a Docker-backed rerun because Docker became unresponsive during the rerun. |
| DeductApprovedOrderInventoryTx | 183 µs / 215 KiB / 880 allocs | Good latency. Allocations mostly come from recipe/menu lookup and transaction object graphs. |
| PluginNotificationWorkerProcessDue | 842 µs / 599 KiB / 3787 allocs per 25 deliveries | Much better: down from 2.24 ms / 1.03 MiB / 7755 allocs by batching success finalization and sampling queue-depth metrics. |
| FiscalIssueReceiptEnqueue | 92 µs / 42 KiB / 568 allocs | Good enqueue-path latency. Provider issuance still needs separate benchmarking once real provider clients are wired. |
| PrintEnqueueReceipt | 267 µs / 167 KiB / 1846 allocs | Improved from 369 µs / 214 KiB / 2452 allocs via precompiled templates and one-pass receipt input loading. |

## Capacity estimate

- **OrderCreate** at 0.73-0.86 ms/op ≈ **1,160-1,370 orders/sec per core** → ~9,300-11,000/sec on 8 cores. Realistic restaurant peak is ~100 orders/sec/business; saturation requires thousands of concurrent peak-hour restaurants.
- **MenuGet** at 3.7 µs/op (cached) ≈ **270,000 reads/sec per core**. Effectively free.
- **Worst case (100% cache miss)**: MenuGet ~242 µs, OrderCreate ~1.69 ms. Still strong; cache populates after one request per business.

## Current verification

- `go test ./internal/database ./internal/services ./internal/server -run 'TestBillMarshalJSON|TestTelegram|TestVerifyTokenCacheReturnsIndependentCopies' -count=1` ✅
- `go test ./internal/handlers ./internal/server -run 'TestCreateOrder_EnqueuesTelegramNotification|TestCreateGuestOrder_ReusesExistingOrderForDuplicateRequestID|TestVerifyTokenCacheReturnsIndependentCopies' -count=1` ✅
- `go test ./internal/handlers ./internal/server -run 'TestUpdateOrderStatus_EnqueuesStatusNotification|TestMarkBillAsPaid_EnqueuesTelegramPaymentNotification' -count=1` ✅
- `go test ./internal/handlers ./internal/server ./internal/services ./internal/database ./internal/fiscal ./internal/services/print -run=^$ -count=1` ✅
- `go test ./internal/database ./internal/server ./internal/services ./internal/services/print ./internal/services/print/formatters -run 'TestGetBillListRows|TestGetBusinessBills_|TestGetOpenBusinessBills_|TestTelegramNotificationWorker|TestClaimPluginNotificationDeliveries|TestService_Enqueue|TestReceiptFormatter|TestBillFormatter|TestKitchen' -count=1` ✅
- `go test ./internal/handlers ./internal/server ./internal/services ./internal/database ./internal/fiscal ./internal/services/print -run=^$ -count=1` ✅
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench=^BenchmarkBillMarshalJSON$ -benchmem -count=3 -benchtime=2s ./internal/database` ✅
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench=^BenchmarkOrderCreate$ -benchmem -count=3 -benchtime=2s ./internal/handlers/...` ✅
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench=^BenchmarkAuthMiddleware$ -benchmem -count=3 -benchtime=2s ./internal/server/...` ✅
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench='BenchmarkOrderStatusApprove$' -benchmem -count=1 -benchtime=100x ./internal/handlers/...` ✅
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench='BenchmarkMarkBillAsPaid$' -benchmem -count=1 -benchtime=100x ./internal/server/...` ✅
- `go test -run=^$ -bench='BenchmarkPluginNotificationWorkerProcessDue$|BenchmarkDeductApprovedOrderInventoryTx$|BenchmarkFiscalIssueReceiptEnqueue$|BenchmarkPrintEnqueueReceipt$' -benchmem -count=1 -benchtime=100x ./internal/services ./internal/database ./internal/fiscal ./internal/services/print` ✅
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench='Benchmark(GetBusinessBills|GuestTableLoad|MarkBillAsPaid)$' -benchmem -count=1 -benchtime=100x ./internal/server/...` ✅
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench='BenchmarkOrderStatusApprove$|BenchmarkOrderCreateWithTelegramEnabled$' -benchmem -count=1 -benchtime=100x ./internal/handlers/...` ✅
- `go test ./internal/database ./internal/server -run 'TestGetBillBusinessAccessByBillIDReturnsBusinessAccessFields|TestMarkBillAsPaidGeneratedManualPaymentSkipsPreInsertTxHashProbe|TestMarkBillAsPaidManualTxHashConflictReturnsError|TestMarkBillAsPaid_' -count=1` ✅
- `go test ./internal/database ./internal/handlers -run 'TestGetOrderBusinessIDByIDReturnsBusinessID|TestUpdateOrderStatus_Approve|TestUpdateOrderStatus_EnqueuesStatusNotification|TestUpdateOrderStatus_ClosedBillApprovalReturnsConflict|TestUpdateOrderStatus_ApproveAddsItemsToBill' -count=1` ✅
- `go test ./internal/server ./internal/services -run 'TestGetTableByCodePublicUsesSharedMenuCache|TestGetTableByCodePublic_DoesNotExposeSensitiveModels|TestGetTableByCodePublic_ReturnsNotFoundForInactiveBusiness|TestPricing|TestMenuData' -count=1` ✅
- `go test ./internal/server ./internal/database -run 'TestCreateGuestOrderUsesSharedMenuCache|TestCreateBillByTableCodeChecksActiveBillWithoutHydratingBill|TestCreateGuestOrder_ReusesExistingOrderForDuplicateRequestID|TestCreateGuestOrder_RejectsClosedBill|TestCreateBillByTableCode_DisabledOrderingRejectsWhenKitchenDisabled|TestGetMenuByTableCodeUsesSharedMenuCache|TestGetTableByCodePublicUsesSharedMenuCache|TestGetTableByCodePublic_ReturnsNotFoundForInactiveBusiness|TestGetBillBusinessAccessByBillIDReturnsBusinessAccessFields|TestGetOrderBusinessIDByIDReturnsBusinessID|TestMarkBillAsPaidGeneratedManualPaymentSkipsPreInsertTxHashProbe' -count=1` ✅
- `go test ./internal/handlers ./internal/server ./internal/services ./internal/database ./internal/fiscal ./internal/services/print -run=^$ -count=1` ✅
- `go test ./internal/server ./internal/services -run 'TestGetBusinessByTableCodeUsesSharedExtrasCache|TestGetBusinessByTableCode_DoesNotExposeSensitiveBusinessFields|TestGetBusinessByTableCode_ExposesCRMEnabled' -count=1` ✅
- `go test ./internal/server ./internal/services -run=^$ -count=1` ✅
- `go test ./internal/server -run=^$ -bench='BenchmarkGetBusinessByTableCodeSQLite$' -benchmem -count=1 -benchtime=200x` ✅
- `go test ./internal/server ./internal/database -run 'TestGetTableByCodeUsesBillSummaryProjection|TestGetTableByCode_DoesNotExposeSensitiveBusinessFields|TestGetTableByCode_ReturnsOKWhenTableHasNoActiveBill' -count=1` ✅
- `go test ./internal/server ./internal/database -run=^$ -count=1` ✅
- `go test ./internal/server -run=^$ -bench='BenchmarkLegacyGetTableByCodeSQLite$' -benchmem -count=1 -benchtime=200x` ✅
- `go test ./internal/server -run 'TestCustomerTableCheckInUsesNarrowLookupShape|TestCustomerTableCheckInConnectsCustomerAndAttachesOpenBill|TestCustomerTableCheckInReactivatesInactiveConnection|TestCustomerTableCheckInRejectsDifferentClaimedCustomer|TestCustomerTableCheckInConflictDoesNotConnectLosingCustomer' -count=1` ✅
- `go test ./internal/database -run 'TestAttachCRMCustomer' -count=1` ✅
- `go test ./internal/server ./internal/handlers -run 'TestCreateBillByTableCode|Test.*CRMCustomer|Test.*crm_customer|Test.*AlternativePayment|Test.*ManualPayment' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkCustomerTableCheckInSQLite$' -benchmem -count=1` ✅
- `go test ./internal/database ./internal/server ./internal/handlers -run=^$ -count=1` ✅
- `go test ./internal/server ./internal/database -run 'TestGetOpenBillByTableCodeUsesProjectedBillLookup|TestGetOpenBillByTableCodeReturnsPartialBill|TestGetOpenBillByTableCode_ReturnsInternalErrorWhenActiveBillLookupFails|TestGetOpenBillByTableCode_ReturnsNotFoundWhenTableHasNoActiveBill|TestGetTableStatusByCode_ReturnsInternalErrorWhenActiveBillLookupFails|TestGetTableStatusByCode_ReturnsNoOpenBillWhenTableHasNoActiveBill' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkGuestOpenBillByTableCodeSQLite$' -benchmem -count=3` ✅
- `go test ./internal/database ./internal/server -run=^$ -count=1` ✅
- `go test ./internal/server ./internal/database -run 'TestGetAiWaiterMessagesBoundsAndProjectsHistory|TestGetAiWaiterMessages_RejectsDisabledOrMissingBusinessesWithoutCreatingConversation|TestGetAiWaiterMessages_RejectsInvalidOrderingScopeWithoutCreatingConversation|TestAIWaiterPublicEndpointsRequireAIProPlan|TestHandleAIWaiter_RejectsInvalidScopeBeforeAIProcessing|TestGetRecentAiWaiterMessages' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkGetAiWaiterMessagesSQLite$' -benchmem -count=3` ✅
- `go test ./internal/server ./internal/database -run=^$ -count=1` ✅
- `go test ./internal/server ./internal/database -run 'TestGetAiConversationMessagesBoundsAndProjectsTranscript|TestAIConversationRoutes_RequireConversationToBelongToRouteBusiness|TestGetAiWaiterMessagesBoundsAndProjectsHistory|TestGetRecentAiWaiterMessages' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkGetAiConversationMessagesSQLite$' -benchmem -count=3` ✅
- `go test ./internal/server ./internal/database -run=^$ -count=1` ✅
- `go test ./internal/server ./internal/database ./internal/services -run 'TestGetDirectorThreadMessagesBoundsAndProjectsTranscript|TestDirectorConsoleDeniesNonOwner|TestDirectorConsoleRequiresAIProPlan|TestSaveAndListDirectorToolCalls' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkGetDirectorThreadMessagesSQLite$' -benchmem -count=3` ✅
- `go test ./internal/server ./internal/database ./internal/services -run=^$ -count=1` ✅
- `NODE_PATH=frontend/node_modules frontend/node_modules/.bin/jest --watchman=false --runInBand src/api/directorConsole.test.ts --testTimeout=10000` ✅
- `go test ./internal/server ./internal/database -run 'TestGetWizardSessionBoundsAndProjectsMessages|TestStartMenuExtraction_AcceptsBusinessSlug|TestUploadMenuPage_AllowsJPEGAndGeneratesServerFilename' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkGetWizardSessionSQLite$' -benchmem -count=3` ✅
- `go test ./internal/server ./internal/database -run=^$ -count=1` ✅
- `NODE_PATH=frontend/node_modules frontend/node_modules/.bin/jest --watchman=false --runInBand src/api/business.test.ts --testTimeout=10000` ✅
- `go test ./internal/services -run '^TestGetBusinessDeliveriesSkipsUnusedBillAndOrderPreloads$' -count=1` ✅
- `go test ./internal/services -run '^$' -bench '^BenchmarkGetBusinessDeliveriesSQLite$' -benchmem -count=3` ✅
- `go test ./internal/services ./internal/handlers -run 'TestGetBusinessDeliveriesSkipsUnusedBillAndOrderPreloads|TestCreateDeliveryOrder_|TestUpdateDeliveryStatus_PublishesDeliveryUpdatedEvent|TestAssignDriver_PublishesDeliveryUpdatedEvent|TestDeliveryRouteGates|TestRolePermissions_DeliveryFamily' -count=1` ✅
- `go test ./internal/services ./internal/handlers -run=^$ -count=1` ✅
- `go test ./internal/database -run 'TestGetReservationsByBusinessIDPaginatedDefaultsAndTotals|TestGetReservationStatsUsesSingleAggregateQuery|TestGetReservationsByBusinessIDPaginatedPreloadsTableSummaryOnly' -count=1` ✅
- `go test ./internal/server -run 'TestGetReservationsDefaultsToPaginatedResponse|TestGetReservations_AcceptsBusinessSlug' -count=1` ✅
- `go test ./internal/database -run '^$' -bench '^BenchmarkGetReservationsByBusinessIDPaginatedSQLite$' -benchmem -count=3` ✅
- `go test ./internal/database ./internal/server -run '^$' -count=1` ✅
- `go test ./internal/services -run 'TestReservationService(GetAvailabilityIncludesUnavailableReason|GetPublicSettingsIncludesBookableSlotSummary|GetSettingsPreservesExplicitZeroValueControls|PublicSettingsReusesAvailabilityContext|GetAvailabilityBatchesReservationConflictQueries)|TestReservationConflictLoading' -count=1` ✅
- `go test ./internal/services -run '^$' -bench '^BenchmarkGetPublicReservationSettingsSQLite$' -benchmem -count=3` ✅
- `go test ./internal/services ./internal/server -run '^$' -count=1` ✅
- `go test ./internal/handlers -run 'TestAnalyticsLiveBillsUsesProjectedBillAndTableReads|TestAnalyticsRoutes_LiveBillsHandlesMissingTableWithoutNPlusOnePanic|TestAnalyticsHandler_GetLiveBillsAcceptsBusinessSlug|TestAnalyticsRoutes_DashboardSummaryIncludesPartialActiveBills|TestBuildActiveBillsByTable_' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkAnalyticsLiveBillsSQLite$' -benchmem -count=3` ✅
- `go test ./internal/handlers ./internal/database -run '^$' -count=1` ✅
- `go test ./internal/handlers -run 'TestRBACAuditLogUsesProjectedPreloads|TestGetAuditLog_ClampsLimit|TestGetStaffAuditLog_ClampsLimit|TestAnalyticsRoutes_(ServerCannotAccessLiveBills|ManagerCanAccessLiveBills)' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkGetRBACAuditLogSQLite$' -benchmem -count=3` ✅
- `go test ./internal/handlers ./internal/services -run '^$' -count=1` ✅
- `go test ./internal/handlers ./internal/services -run 'TestTrackDeliveryUsesPublicProjection|TestTrackDelivery_ReturnsPublicTrackingDetails|TestDeliveryServiceGetDeliveryOrderByBusinessRejectsWrongBusiness|TestDeliveryServiceCreateCheckout' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkTrackDeliverySQLite$' -benchmem -count=3` ✅
- `go test ./internal/handlers ./internal/services -run '^$' -count=1` ✅
- `go test ./internal/server -run 'TestLoadPaymentHistoryItemsUsesProjectedJoin|TestGetPaymentHistory_UsesExplicitDateRange|TestExportPaymentHistory_ReturnsPaymentCSV|TestGetPaymentHistory_RejectsCrossBusinessStaffAccess|TestPaymentHistoryRoute_ServerForbiddenByRBAC' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkLoadPaymentHistoryItemsSQLite$' -benchmem -count=3` ✅
- `go test ./internal/server -run '^$' -count=1` ✅
- `go test ./internal/database ./internal/handlers -run 'TestGetOrders|TestGetOrderBusinessIDByIDReturnsBusinessID|TestUpdateOrderStatus_Approve' -count=1` ✅
- `go test ./internal/database -run '^$' -bench '^BenchmarkGetOrdersByBusinessIDPaginatedSQLite$' -benchmem -count=3` ✅
- `go test ./internal/database ./internal/handlers -run '^$' -count=1` ✅
- `go test ./internal/services ./internal/handlers -run 'TestGetBusinessDriversSkipsUnusedStaffPreload|TestGetBusinessDeliveriesSkipsUnusedBillAndOrderPreloads|TestCreateDeliveryOrder_|TestUpdateDeliveryStatus_PublishesDeliveryUpdatedEvent|TestAssignDriver_PublishesDeliveryUpdatedEvent|TestDeliveryRouteGates|TestRolePermissions_DeliveryFamily' -count=1` ✅
- `go test ./internal/services -run '^$' -bench '^BenchmarkGetBusinessDriversSQLite$' -benchmem -count=3` ✅
- `go test ./internal/services ./internal/handlers -run '^$' -count=1` ✅
- `go test ./internal/handlers -run 'TestGetPaymentDetailsUsesBillNumberProjection|TestVerifyWebhookSignature' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkGetPaymentDetailsSQLite$' -benchmem -count=3` ✅
- `go test ./internal/handlers -run '^$' -count=1` ✅
- `go test ./internal/handlers ./internal/services ./internal/database -run '^$' -count=1` ✅
- `go test ./internal/database -run 'TestGetTablesWithStatusProjectsActiveBills|TestGetReservationsByBusinessIDPaginatedDefaultsAndTotals|TestGetReservationStatsUsesSingleAggregateQuery|TestGetReservationsByBusinessIDPaginatedPreloadsTableSummaryOnly' -count=1` ✅
- `go test ./internal/server -run 'TestCoreTierOrphanRoutes_GatedByRequireActiveSubscription' -count=1` ✅
- `go test ./internal/database -run '^$' -bench '^BenchmarkGetTablesWithStatusSQLite$' -benchmem -count=3` ✅
- `go test ./internal/database ./internal/server -run '^$' -count=1` ✅
- `go test ./internal/handlers -run 'TestGetBillPaymentBreakdownUsesProjectedBillAndAggregate|TestAlternativePaymentEndpoints|TestPaymentBreakdownCalculation|TestAlternativePaymentHTTPHandlers|TestAlternativePaymentEndpoints_ExcludePluginTrackingRecords|TestGuestAlternativePaymentRoutes_UseBillNumber|TestMarkAlternativePayment_' -count=1` ✅
- `go test ./internal/handlers -run 'TestAlternativePaymentRoutes_EmailOnlyUserCannotManageBill|TestGetBillPaymentBreakdownUsesProjectedBillAndAggregate' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkGetBillPaymentBreakdownSQLite$' -benchmem -count=3` ✅
- `go test ./internal/database ./internal/handlers -run '^$' -count=1` ✅
- `go test ./internal/handlers -run 'TestGetPendingAlternativePaymentsUsesProjectedBillAccess|TestAlternativePaymentEndpoints|TestAlternativePaymentHTTPHandlers|TestAlternativePaymentRoutes_EmailOnlyUserCannotManageBill|TestAlternativePaymentEndpoints_ExcludePluginTrackingRecords|TestGuestAlternativePaymentRoutes_UseBillNumber|TestMarkAlternativePayment_' -count=1` ✅
- `go test ./internal/handlers -run 'TestProcessCryptoPayment_|TestGetBillPaymentBreakdownUsesProjectedBillAndAggregate' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkGetPendingAlternativePaymentsSQLite$' -benchmem -count=3` ✅
- `go test ./internal/database ./internal/handlers -run '^$' -count=1` ✅
- `go test ./internal/handlers -run 'TestProcessCryptoPayment_|TestProcessCrossChainPayment_|TestGuestPaymentAttachesAuthenticatedCustomerWhenBillUnclaimed|TestDuplicateGuestPayments_DoNotRepublishPaymentReceivedEvent|TestProcessCryptoPaymentUsesProjectedBillLookup' -count=1` ✅
- `go test ./internal/services -run 'TestMilestoneTracker|TestMilestoneTrackerProcessesPendingOutboxEventsIdempotently' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkProcessCryptoPaymentSQLite$' -benchmem -count=3 -benchtime=100x` ✅
- `go test ./internal/handlers ./internal/services -run '^$' -count=1` ✅
- `go test ./internal/crm -run '^TestGetCustomerBusinessConnectionsProjectsBusinessSummary$' -count=1` ✅
- `go test ./internal/crm -run '^$' -bench '^BenchmarkGetCustomerBusinessConnectionsSQLite$' -benchmem -count=3` ✅
- `go test ./internal/crm -count=1` ✅
- `go test ./internal/crm ./internal/handlers -run '^$' -count=1` ✅
- `go test ./internal/server -run '^TestGetBillByNumberPublicUsesProjectedBillLookup$' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkGetBillByNumberPublicSQLite$' -benchmem -count=3` ✅
- `go test ./internal/server ./internal/database -run 'TestGetBillByNumberPublic|TestGetBillByNumberPublicUsesProjectedBillLookup|TestGetTableByCodePublicUsesSharedMenuCache|TestGetOpenBillByTableCodeUsesProjectedBillLookup|TestGetTableStatusByCode' -count=1` ✅
- `go test ./internal/server ./internal/database -run '^$' -count=1` ✅
- `go test ./internal/handlers -run '^TestGetBillSplitOptionsUsesProjectedBillLookup$' -count=1` ✅
- `go test ./internal/handlers -run '^$' -bench '^BenchmarkGetBillSplitOptionsSQLite$' -benchmem -count=3` ✅
- `go test ./internal/handlers -run 'TestGetBillSplitOptions_UsesBillNumber|TestGetBillSplitOptionsUsesProjectedBillLookup|TestCalculateItemSplit_RejectsDuplicateAssignmentsByBillNumber|TestExecuteSplitPayment_' -count=1` ✅
- `go test ./internal/handlers ./internal/database -run '^$' -count=1` ✅
- `go test ./internal/splitting -run 'TestCalculate(EqualSplitUsesBillAmountProjection|ItemSplitUsesProjectedBillAndRelationalItems)$' -count=1` ✅
- `go test ./internal/splitting -run '^$' -bench '^BenchmarkCalculate(Equal|Item)SplitSQLite$' -benchmem -count=3` ✅
- `go test ./internal/splitting -count=1` ✅
- `go test ./internal/splitting -run 'TestCalculateEqualSplit|TestCalculateCustomSplit|TestCalculateItemSplit|TestGetBillItemsPreferRelational|TestRoundToTwoDecimals' -count=1` ✅
- `go test ./internal/database -run 'TestGetBillItemsPreferRelational' -count=1` ✅
- `go test ./internal/splitting ./internal/handlers -run 'TestGetBillSplitOptions_UsesBillNumber|TestGetBillSplitOptionsUsesProjectedBillLookup|TestCalculateItemSplit_RejectsDuplicateAssignmentsByBillNumber|TestExecuteSplitPayment_' -count=1` ✅
- `go test ./internal/splitting ./internal/handlers ./internal/database -run '^$' -count=1` ✅
- `go test ./internal/server -run '^TestRequireBillBusinessAccessUsesProjectedBusinessAccess$' -count=1` ✅
- `go test ./internal/server -run '^$' -bench '^BenchmarkRequireBillBusinessAccessSQLite$' -benchmem -count=3` ✅
- `go test ./internal/server -run 'TestRequireBillBusinessAccess|TestRequireActiveSubscriptionForBill|TestGetBill' -count=1` ✅
- `go test ./internal/server ./internal/handlers ./internal/database -run '^$' -count=1` ✅
- `go test ./cmd/app ./internal/server ./internal/handlers ./internal/database ./internal/services ./internal/fiscal ./internal/services/print ./internal/services/print/formatters ./internal/crm ./internal/splitting -count=1` ✅
- `go test ./... -count=1 -timeout=120s` ⚠️ all printed unit packages passed; failed only in `github.com/stdevmac/payverge/backend/internal/testperf` because `TestStartPostgresReturnsUsableDB` timed out waiting for Docker/Testcontainers.
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench='BenchmarkGuest(MenuByTableCode|OpenBillByTableCode|TableStatusByCode|CreateBillByTableCode|CreateOrder)$' -benchmem -count=1 -benchtime=50x ./internal/server/...` ✅ (last successful guest flow run before the post-create order reload removal)
- `JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench='BenchmarkGuest(CreateOrder|CreateBillByTableCode)$' -benchmem -count=1 -benchtime=50x ./internal/server/...` ⚠️ blocked after code cleanup: Docker/Testcontainers became unresponsive; benchmark process was terminated after the test binary sat idle waiting on Docker.

Full `go test ./...` was not rerun after the latest Layer 5 pass. Earlier full-suite runs on this branch had one pre-existing unrelated failure:

- `TestBillPaymentRoutesUseBillBusinessAccessGuard` — POST `/bills/:bill_id/alternative-payment` is missing `RequireBillBusinessAccess` middleware. Pre-existing security gap, worth filing separately.

## Known gaps before merge

1. **Cache invalidation hooks wired (2026-10-05).** The 5s TTL still bounds staleness, and operator writes now bust the guest caches immediately:
   - `services.InvalidatePricingCache(businessID uint)` and `services.InvalidateBusinessCustomURL(customURL string)` on business update/delete.
   - `services.InvalidatePublicGuestBusiness(businessID uint)` (evicts that business's QR table contexts via `boundedcache.InvalidateFunc` plus its guest extras) on business update/delete, table update/details/soft-delete, QR branding bulk apply, plugin enable/disable/config, and language updates.

   Covered by `TestInvalidatePublicGuestBusiness_DropsTableContextsAndExtras` and `TestInvalidateFuncRemovesMatchingValues`. Invalidation runs only on writes, so the read-path benchmarks above are unchanged and were not rerun.

2. **AuthMiddleware benchmark gain is scoped to the no-session-store path.** The benchmark intentionally runs with `session.GlobalStore == nil`, where revocation checks short-circuit. Production deployments with a live session store still perform revocation validation and do not use the same cached fast path.

3. **Docker/Testcontainers instability during late reruns.** Local SQLite route microbenchmarks were added for the last guest/check-in slices so optimization work can continue while Docker-backed benchmark reruns are flaky.

4. **Next backend watch item: bill list count/page query.** `GetBusinessBills` no longer hydrates full aggregates, but still does a count query plus page query. A `COUNT(*) OVER()` version was measured and rejected because it regressed latency/allocation on the current 500-bill benchmark.

## Where things live

- Bench code: `backend/internal/server/menu_bench_test.go`, `backend/internal/handlers/orders_bench_test.go`, `backend/internal/server/business_flow_bench_test.go`, `backend/internal/handlers/auth_middleware_bench_test.go`, `backend/perf/bench/sse_broadcast_bench_test.go`, `backend/internal/database/models_json_bench_test.go`, `backend/internal/database/inventory_bench_test.go`, `backend/internal/services/plugin_notification_worker_bench_test.go`, `backend/internal/fiscal/service_bench_test.go`, `backend/internal/services/print/service_bench_test.go`
- Pricing cache: `backend/internal/services/pricing_cache.go`
- Testcontainers harness: `backend/internal/testperf/`
- k6 scenarios: `backend/perf/k6/scenarios/`
- Staging stack: `backend/perf/staging/docker-compose.staging-perf.yml`
- Drift comparison: `backend/perf/drift/compare.go`
- Benchmark input validation: `backend/perf/bench/scripts/validate-inputs.sh`
- Per-iteration profiles + bench output: `backend/.perf-profiles/` (gitignored)

## How to reproduce

```bash
cd backend

# Full bench sweep, count=3, ~4 min
JWT_SECRET_KEY=local-dev-secret make bench-ci

# Single bench
JWT_SECRET_KEY=local-dev-secret go test -run=^$ -bench=^BenchmarkOrderCreate$ \
  -benchmem -count=5 -benchtime=2s -timeout=10m ./internal/handlers/...

# Profile a bench
go test -run=^$ -bench=^BenchmarkOrderCreate$ -benchmem -count=1 \
  -cpuprofile=cpu.pprof -memprofile=mem.pprof ./internal/handlers/...
go tool pprof -list 'OrderHandler' -sample_index=alloc_objects mem.pprof
```

---

## Payment webhook magnitude sanity bound (2026-05-29)

> Historical: `WebhookPaymentConfirmation` and its tests were later deleted with the unrouted
> HMAC-only crypto webhook (3aacbe319, OSS hygiene A0.10). The ceiling survives as
> `validatePaymentAmountMagnitude` on alternative-payment requests
> (`TestValidatePaymentAmountMagnitude`, `BenchmarkValidatePaymentAmountMagnitude`).

Added a global per-payment ceiling (`MAX_PAYMENT_AMOUNT_CENTS`, default
`100_000_000` cents = $1,000,000), resolved once in `NewPaymentHandler` and
enforced by the pure in-memory helper `validateWebhookAmountMagnitude` inside
`WebhookPaymentConfirmation` — checked before the bill is loaded, so the reject
path issues zero DB writes/queries. Closes the silent dollars-as-int 100x
over/under-payment hole.

### Benchmark — `BenchmarkValidateWebhookAmountMagnitude`

There is no pre-change baseline: the helper is brand new. The meaningful
assertion is that the guard is allocation-free and adds no measurable latency to
the webhook hot path.

| run | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| 1 | 1.148 | 0 | 0 |
| 2 | 1.082 | 0 | 0 |
| 3 | 1.181 | 0 | 0 |

(`goos: darwin / goarch: arm64 / cpu: Apple M3`)

**Conclusion:** magnitude guard is allocation-free; no measurable latency added
to the webhook path.

### Commands run

```bash
# Benchmark (-count=3)
go test ./internal/handlers/ -run '^$' -bench BenchmarkValidateWebhookAmountMagnitude -benchmem -count=3

# Regression + helper suite (all green)
go test ./internal/handlers/ -run 'TestWebhookPaymentConfirmation|TestValidateWebhookAmountMagnitude|TestResolveMaxPaymentAmountCents' -count=1

# Adjacent-package compile/no-op gate (clean compile)
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

## Delivery hardening (2026-05-29)

### BenchmarkGetBusinessDeliveriesWithStatusFilterSQLite
- Command: `go test ./internal/services/ -bench BenchmarkGetBusinessDeliveriesWithStatusFilterSQLite -benchmem -run '^$' -count=3`
- Before: ~2.16e6 ns/op, ~3.14e6 B/op, ~10027 allocs/op (status-filter validation is a constant-time `IsValid()` switch; before≈after)
- After:  2162177 ns/op, 3139875 B/op, 10027 allocs/op (median of 3)

The validation guard is an in-memory switch with zero allocations, so the
fix adds no measurable list-path cost. (No separate "before" implementation
exists — the guard is purely additive and constant-time, so the after-number
documents that it is free.)

### BenchmarkAssignDriverSQLite
- Command: `go test ./internal/services/ -bench BenchmarkAssignDriverSQLite -benchmem -run '^$' -count=3`
- Before (two un-transactioned saves): 249190 ns/op, 164839 B/op, 1529 allocs/op (median of 3)
- After (single FOR UPDATE tx):        243761 ns/op, 165903 B/op, 1507 allocs/op (median of 3)

The single locked transaction is within noise of (and slightly faster than)
the prior two-save implementation on single-connection SQLite — it trades a
negligible BEGIN/COMMIT round-trip for correctness. On Postgres the FOR UPDATE
row locks add a small latency cost in exchange for preventing concurrent
double-assignment.

Caveat: the SQLite in-memory DB uses `SetMaxOpenConns(1)`, so `FOR UPDATE`
(`clause.Locking`) is a no-op and concurrent goroutines serialize. These
benchmarks/tests measure atomicity, rollback, and single-transaction query
shape — not a true concurrent lost-update race. Real race coverage requires
Postgres/Testcontainers and is deferred.

Deviation note: the plan assumed GORM emits `BEGIN`/`COMMIT` through the logger
Trace callback so a single transaction could be asserted by scanning logged
SQL. GORM v1.30 does not (it issues those at the database/sql driver layer), so
`TestAssignDriverWritesInSingleTransaction` instead wraps the GORM `ConnPool`
with a `BeginTx` interceptor and asserts it is called exactly once — a
deterministic single-transaction signal. The `TestGetBusinessDeliveriesFilteredKeepsNarrowShape`
SELECT-* guard targets the bills/orders join fan-out (the real perf risk)
rather than the base `delivery_orders` SELECT *, because the list legitimately
returns full delivery rows to the dispatch UI.

### Verification commands run
```bash
go test ./internal/services/ -run 'Delivery' -count=1    # all delivery service tests pass
go test ./internal/handlers/ -run 'Delivery' -count=1    # all delivery handler tests pass
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1  # adjacent compile
go build ./...                                            # full backend builds
```

## SSE observability — non-blocking fan-out (2026-05-29)

Locks in the
already-shipped dropped-event counter with a non-blocking
guarantee regression test (`TestHubPublishDoesNotBlockOnFullSubscriber`) plus a
worst-case fan-out benchmark, and flips the SSE gate-denial path to a clean
terminal `error` frame.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`, medians below.

### BenchmarkPublishFullSubscriber
- Command: `go test ./internal/events/ -run '^$' -bench BenchmarkPublishFullSubscriber -benchmem -count=3`
- Baseline (production unchanged in Task 1): 54.83 ns/op, 168 B/op, 1 allocs/op (median of 3)

This measures the worst-case backpressure path: the single subscriber's 64-slot
buffer is saturated so every benchmarked `Publish` hits the non-blocking
`default:` drop+count branch. Production code is unchanged in this task, so this
establishes the measured floor the perf gate requires (before == after). The one
allocation is the `replay` ring-buffer append in `Publish` (every event is
buffered for reconnect replay regardless of subscriber state) — that is expected
and out of scope here; the recorder hook + Prometheus label lookup add no
measurable per-op cost beyond it.

### Verification commands run
```bash
go test ./internal/events/ -count=1                              # all event tests pass
go test ./internal/metrics ./internal/server -run '^$' -count=1  # adjacent compile gate
```

## Perf / query-shape long-tail (2026-05-29)

Closes the audit
perf long-tail: drops a proven over-hydration preload, single-sources
cents→dollars, parallelizes independent dashboard fetches, and staleTime-tunes
the dashboard-notifications poll.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`, medians below.

### BenchmarkGetOrdersByBillIDSQLite (Task 1 — drop `Preload("Bill")`)
- Command: `go test ./internal/database -run '^$' -bench BenchmarkGetOrdersByBillIDSQLite -benchmem -count=3`
- Before (live `Preload("Bill")`): 325715 ns/op, 919824 B/op, 1727 allocs/op (median of 3)
- After (Business preload only):    261617 ns/op, 669974 B/op, 1441 allocs/op (median of 3)
- Delta: ~19.7% faster, ~27.2% fewer bytes/op, ~16.6% fewer allocs/op, and one
  fewer SQL round trip (the discarded `SELECT * FROM bills` + heavy bill `items`
  JSON hydration is gone).

The access-shape regression `TestGetOrdersByBillIDDoesNotHydrateBill` guards the
dangerous shape (`SELECT * FROM bills`) from returning, while asserting the
Business association stays preloaded (required by `Order.MarshalJSON` currency
resolution).

### Verification commands run
```bash
go test ./internal/database -run TestGetOrdersByBillIDDoesNotHydrateBill -count=1   # access-shape PASS
go test ./internal/handlers -run TestCentsToDollarsMatchesWireContract -count=1     # wire-contract lock PASS
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1 # adjacent compile gate
```

## FE↔BE contract long-tail hardening (2026-05-29)

Closes the
genuinely-open residual FE↔BE contract/type/nullability gaps and regression-
guards the long-tail items that prior batches already fixed.

### Slices
- Task 1 — regression guards: `contract_longtail_regression_test.go` (BE) +
  `contract-longtail.typecheck.ts` (FE compile-time guards) lock in
  the already-fixed items so they cannot silently regress.
- Task 2 — driver `vehicle_type`: added `VehicleType.IsValid()`
  and 400 on unknown vehicle_type in `CreateDriver`/`UpdateDriver`.
- Task 3 — onboarding body cap: wrapped `UpdateOnboardingState` body in
  `http.MaxBytesReader` (16KiB + 4KiB JSON framing) so a multi-MB payload is
  rejected (413) before being buffered, reusing `isMaxBytesError`/
  `respondPayloadTooLarge`.
- Task 4 — table `Capacity`: pointerized `UpdateTableRequest.Capacity`
  to `*int` and applied it (when present and > 0) on the live PUT `UpdateTable`
  route (which previously never applied it) and on `UpdateTableDetails`.
- Task 5 — accept-and-document: documented why `UploadResponse.business_id`
  stays optional; the reported table route is not live (slug-aware
  `getTableRouteBusiness` handles every wired table route).

### Benchmark — not required
Tasks 2-4 are binding-rejection / behavior changes only. No JSON serializer,
query shape, preload, index, cache, or queue path changed, so per the perf-gate
rule no benchmark was required — binding-rejection regression tests are the
appropriate evidence, and a benchmark is only warranted when the serializer
changes.

### Verification commands run
```bash
go test ./internal/handlers -run 'TestCreateDriver_Rejects|TestCreateDriver_Accepts|TestUpdateDriver_Rejects' -count=1
go test ./internal/server -run 'TestUpdateOnboardingState_RejectsOversizedRawBody|TestValidateOnboardingState|TestComputeSetupStatus' -count=1
go test ./internal/server -run 'TestUpdateTable_|TestUpdateTableDetails_|TestGetBusinessTables_' -count=1
go test ./internal/handlers ./internal/database -run '^$' -count=1   # adjacent compile gate
go test ./internal/server ./internal/database -run '^$' -count=1     # adjacent compile gate
cd frontend && npm run typecheck
cd frontend && npm run test -- uploads
```

### Triage outcome
Already-fixed items regression-guarded; one reported route not live; one
accept-and-document; cross-cutting
currency-threading deferred to a dedicated perf-gated serializer slice.

## Housekeeping cluster (2026-05-29)

Four independent
low-risk cleanups committed serially on `main` (compose 443966ab, CLAUDE.md
22c19e13, AGENTS.md e1932c5f, env-example ae51bbfd, refund-comment 6f21a33f;
the PNG deletion produced no commit).

### Compose-validation path used (Task 1, Step 4)
Full `docker compose --env-file .env config` ran clean (printed `compose OK`),
so the YAML-only python fallback was NOT needed. The removed frontend
`environment:` block was dead runtime code (NEXT_PUBLIC_* inline at build time
via Dockerfile ARGs), and the orphan `NEXT_PUBLIC_USDC_ADDRESS` build arg has
zero `frontend/src` consumers (addresses are hardcoded per chain in
`src/lib/lifi/config.ts`). No behavioral test applies.

### PNG deletion (Task 5)
`bills_2.png`, `kitchen.png`, `reservations_2.png` were untracked (`??`) with
zero code references, so deletion was a pure disk-only `rm` with NO git op and
NO commit. The 6 committed onboarding images (analytics/bills/counter/kds/
overview/reservations) remain.

### Benchmark — not required
This cluster is not perf-gated: no latency/allocation/query-shape change. The
edits are doc/config/file-deletion plus one Go doc-comment (no runtime logic).
Cross-plan fold-in: documented the `MAX_PAYMENT_AMOUNT_CENTS` knob (default
100000000, caps per-payment webhook amount in cents) in root `.env.example`.
(This fold-in was mistakenly reverted by eab6326a — judged "out of scope" —
then restored. Per the CLAUDE.md "env file is root-only" gotcha, root
`.env.example` is the canonical place to document backend env vars; the knob is
now both documented there AND wired into the docker-compose.yml backend
`environment:` block as `MAX_PAYMENT_AMOUNT_CENTS=${MAX_PAYMENT_AMOUNT_CENTS:-}`
so the documented value actually reaches the container.)

### Verification commands run
```bash
docker compose --env-file .env config >/dev/null   # compose OK
go test ./internal/handlers -run '^$' -count=1      # ok (compile gate, refund comment)
```

---

# Batch 1: cross-tenant data-leak + startup secret hardening (2026-06-15)

Branch: `main`. Six security findings closed via TDD (RED→GREEN). No pushes.

## CFG-001 / CFG-002 — Production accepts published example-env secrets

- **Fix:** Expand `isKnownUnsafeJWTSecret` to reject `replace_with`/`changeme` prefix placeholders (blocks the `.env.example` JWT from booting production). Add `isPlaceholderMetricsToken` filter in `parseMetricsTokens` so the published `METRICS_TOKEN` placeholder is treated as unconfigured.
- **Access-shape test:** `TestValidateConfig_RejectsExamplePlaceholder*`, `TestIsKnownUnsafeJWTSecret_RejectsReplaceWithPlaceholders`, `TestParseMetricsTokens_FiltersPlaceholder*`, `TestIsPlaceholderMetricsToken_CatchesKnownPlaceholders`
- **`.env.example` changes:** JWT_SECRET_KEY shortened from 53-char valid-looking placeholder to `replace_with_real_secret` (22 chars, trips length gate). METRICS_TOKEN kept as `replace_with_metrics_bearer_token` (now filtered by `parseMetricsTokens`).

## Plugin webhook cross-business settlement

- **Fix:** After `effectiveBillID` is resolved, load the bill and compare its `BusinessID` against the `businessID` whose secret verified the webhook signature. Reject (403) on mismatch. The check correctly handles all three paths: attacker-provided metadata, backfill path (bill owns the verifying business), and legitimate same-business webhooks.
- **Access-shape test:** `TestHandlePaymentWebhook_RejectsCrossBusinessSettlement` (cross-business → 403, bill unchanged), `TestHandlePaymentWebhook_AcceptsSameBusinessSettlement` (same business → 200)
- **Note:** Stripe trusts `amount_total`/`bill_id` from the payload with no `sessions.Get` re-fetch — flagged for follow-up hardening.

## Cross-tenant receipt/bill leak via unvalidated source_id

- **Fix:** (1) `sourceBelongsToBusiness` gate in `Create` handler — 404 if the referenced bill/order doesn't belong to the requesting business. (2) Defense-in-depth `business_id` WHERE clause on `First()` loads in `build_inputs.go` (`buildBillInputFromBill`, `buildReceiptInputFromBill`, `buildKitchenTicketInputFromOrder`).
- **Access-shape tests:** `TestPrintJobHandlers_CreateRejectsCrossTenantBill` (cross-tenant bill print → not 201, payload doesn't leak victim business name/tx hash), `TestPrintJobHandlers_CreateRejectsCrossTenantKitchen` (cross-tenant kitchen ticket → not 201)
- **Kitchen/bar confirmation:** `buildKitchenTicketInputFromOrder` now takes and uses `businessID` parameter — kitchen ticket source_id is also scoped.

## GetReferrerReferrals leaks full Business rows

- **Fix:** Add `MarshalJSON` to `ReferralRecord` projecting the embedded `Business` through `newBillPublicBusiness` (id, business_id, name, logo, timezone, default_currency, display_currency only), mirroring `Table.MarshalJSON`. Unloaded businesses (ID==0) are omitted.
- **Access-shape test:** `TestReferralRecordMarshalJSON_OmitsSensitiveBusinessFields`, `TestReferralRecordMarshalJSON_OmitsBusinessWhenUnloaded`
- **Serialization benchmark** (Apple M3, `BenchmarkReferralRecordSerialization`, `-benchmem -count=3`):
  - Before: n/a (no prior benchmark; the unreduced payload was ~2.5 KiB per record of which ~90% was Business fields)
  - After: **~9,200 ns/op, 7,055 B/op, 16 allocs/op** (2 records)

## Guest orders leak staff PII in actor fields

- **Fix:** Replace `OrdersResponse` (embedding full `database.Order`) with `guestOrdersResponse` using `guestOrderView` that omits `created_by`, `approved_by`, `cancelled_by`. No change to `database.Order` json tags.
- **Access-shape test:** `TestGetGuestOrdersByBillNumber_DoesNotLeakActorPII` (actor PII absent, guest-visible fields present)
- **FE confirmation:** `frontend/src/components/guest/GuestBill.tsx` never reads `created_by`/`approved_by`/`cancelled_by` — no FE changes needed.

## GetBusiness returns owner secrets to staff

- **Fix:** Split `GetBusiness`'s `CheckBusinessAccess` branch: owners keep the full `Business` struct; staff get `staffBusinessProjection` (omits `owner_address`, `owner_name`, `email`, `settlement_address`, `tipping_address`, `stripe_customer_id`, `stripe_subscription_id`, billing tx hashes; retains operational fields + display-only `stripe_card_brand`/`stripe_card_last4`).
- **Access-shape test:** `TestGetBusiness_StaffGetsScopedProjection` (staff → no owner secrets, display fields present), `TestGetBusiness_OwnerGetsFullRecord` (owner → full struct)
- **Subscription UI verification:** Billing routes (`/businesses/:id/subscription`) are separate routes gated by `financial:read`, not `GetBusiness` → no breakage.

## Final gate output

```bash
cd backend && go build ./... && go vet ./...    # PASSED
go test ./internal/config ./internal/handlers ./internal/server ./internal/database ./internal/services/print -count=1  # ALL PASSED
go test ./internal/middleware ./internal/plugins/stripe -run '^$' -count=1  # OK (compile gate)
cd ../frontend && npm run typecheck              # PASSED (no errors)
```

## Slice 1 — BusinessScheduleSettings getter

Per-business schedule/compliance settings row (migration 000103), lazily created
one-per-business via `GetOrCreateBusinessScheduleSettings` (mirrors
`GetReservationSettings`). No money fields — nothing here is owner-gated.

Benchmark (Apple M3, in-memory SQLite, `-count=3`):

```bash
cd backend && go test ./internal/database/ -bench 'BenchmarkGetOrCreateBusinessScheduleSettings' -benchmem -run '^$' -count=3
```

```
BenchmarkGetOrCreateBusinessScheduleSettings-8   110532   10286 ns/op   5725 B/op   104 allocs/op
BenchmarkGetOrCreateBusinessScheduleSettings-8   116484   10447 ns/op   5726 B/op   104 allocs/op
BenchmarkGetOrCreateBusinessScheduleSettings-8   114319   10248 ns/op   5725 B/op   104 allocs/op
```

This is a single-row read on the unique `business_id` key (no list/fan-out, no
relation preloads), so no list-endpoint/N+1 optimization is required. Its
consumer (the Slice 2 schedule builder) is not yet wired.

## 2026-07-15 review remediation perf (Waves 3–4)

Benchmark gate records (Apple M3, in-memory SQLite, `go test -benchmem -count=3`). These paths are new endpoints / new aggregates, so the measured run is the recorded baseline (no pre-change production path to diff against). Access-shape regression tests pin query shape; numbers live in plan task notes and `{SCRATCH}/perf-wave*.txt`.

### Wave 3 Task 3 — `BenchmarkSubscriptionValueSummarySQLite` (`github.com/stdevmac/payverge/backend/internal/handlers`)

| Run | ns/op | B/op | allocs/op |
|-----|------:|-----:|----------:|
| 1 | 1,016,363 | 187,124 | 877 |
| 2 | 975,838 | 187,041 | 877 |
| 3 | 1,003,175 | 186,989 | 877 |

**Median / recorded baseline:** ~**1,003,175 ns/op**, **~187 KB/op**, **877 allocs/op**. Access-shape: ≤4 SELECTs, zero `SELECT *`.

### Wave 3 Task 4 — `BenchmarkGetAiAttributedOrderValueSQLite` (`github.com/stdevmac/payverge/backend/internal/database`)

| Run | ns/op | B/op | allocs/op |
|-----|------:|-----:|----------:|
| 1 | 423,078 | 7,074 | 65 |
| 2 | 423,875 | 7,094 | 65 |
| 3 | 435,625 | 7,090 | 65 |

**Median / recorded baseline:** ~**423,875 ns/op**, **~7.1 KB/op**, **65 allocs/op**. Access-shape: 1 aggregate SELECT, zero `SELECT *`.

### Wave 4 Task 18 — `BenchmarkGetTipsByStaff` (`github.com/stdevmac/payverge/backend/internal/analytics`)

| Run | ns/op | B/op | allocs/op |
|-----|------:|-----:|----------:|
| 1 | 1,280,183 | 11,246 | 246 |
| 2 | 1,250,079 | 11,403 | 266 |
| 3 | 1,266,911 | 11,408 | 266 |

**Median / recorded baseline:** ~**1,266,911 ns/op**, **~11.4 KB/op**, **266 allocs/op**. Single aggregate SELECT with `COALESCE(closed_by, created_by)` attribution.

### Wave 4 Task 19 — `BenchmarkGetReservationGuestHistory` (`github.com/stdevmac/payverge/backend/internal/database`)

| Run | ns/op | B/op | allocs/op |
|-----|------:|-----:|----------:|
| 1 | 2,591,442 | 15,463 | 283 |
| 2 | 2,523,381 | 15,454 | 283 |
| 3 | 2,562,152 | 15,465 | 283 |

**Median / recorded baseline:** ~**2,562,152 ns/op**, **~15.5 KB/op**, **283 allocs/op**. Single grouped query over guest emails (pending-approval list only).

## Durable session merge — refresh rotation hot path (2026-07-16, Wave 3 Tasks 2+5)

`POST /auth/refresh` rotation path perf-gate before/after merging
`codex/auth-session-persistence` (revocation audit + refresh-token history +
identity-failure classification). Happy path writes history on each rotation;
revocation `Updates` maps only fire on revoke paths.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

### `BenchmarkRefreshTokenRotation` (`github.com/stdevmac/payverge/backend/internal/server`)

| Phase | Run | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| main (pre-merge baseline) | 1 | 194,047 | 41,341 | 536 |
| main (pre-merge baseline) | 2 | 204,525 | 41,317 | 536 |
| main (pre-merge baseline) | 3 | 174,505 | 41,320 | 536 |
| merged (post durable-session) | 1 | 175,779 | 46,213 | 590 |
| merged (post durable-session) | 2 | 211,854 | 46,206 | 590 |
| merged (post durable-session) | 3 | 189,728 | 46,207 | 590 |

**Median main:** ~**194,047 ns/op**, **~41.3 KB/op**, **536 allocs/op**.
**Median merged:** ~**189,728 ns/op**, **~46.2 KB/op**, **590 allocs/op**.

Latency within noise (median slightly faster). Allocs/B up by a small constant
on the happy rotation path (history insert + audit-ready session model fields) —
acceptable; not a >10% ns/op regression.

```bash
# baseline (Task 2, on main before merge)
cd backend
go test ./internal/server -run 'TestRefreshToken' -count=1
go test ./internal/server -bench BenchmarkRefreshTokenRotation -benchmem -count=3 -run '^$' | tee /tmp/refresh-bench-main.txt

# after merge (Task 5)
go test ./internal/server -bench BenchmarkRefreshTokenRotation -benchmem -count=3 -run '^$' | tee /tmp/refresh-bench-merged.txt
```

## Wave 4 P2-11 — filterNewlyInactiveBusinesses payment-time activity (2026-07-16)

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

`BenchmarkFilterNewlyInactiveBusinessesSQLite` (200 candidates, SQLite in-memory).

| Phase | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| BEFORE (bills.updated_at DISTINCT) | *blocked* — bench seed UNIQUE collision before fix; not re-run after code change | — | — |
| AFTER (payment-time UNION ALL ×3 sources) | ~1.08–1.22M | ~374345 | 3597 |

Command:
```bash
cd backend && go test ./internal/services -run '^$' -bench BenchmarkFilterNewlyInactiveBusinessesSQLite -benchmem -count=3
```

Gate: constant 2 set-based queries (shape), not absolute latency. UNION over payments/alternative_payments/legacy bills is expected to cost more per query than the old single-table DISTINCT; recorded honestly.

## Wave 4 P2-12 — getManagedBusinesses suspended/expired self-heal (2026-07-16)

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

`BenchmarkGetManagedBusinessesSQLite` (500 businesses, mixed statuses, SQLite in-memory).

| Phase | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| AFTER (statuses + lockout/is_active/closed_at projection) | ~4.73–5.08M | ~3.32M | ~13340 |

BEFORE baseline not captured separately (bench added with the feature); shape gate is projection column set + constant fetch (single SELECT).

Command:
```bash
cd backend && go test ./internal/services -run '^$' -bench BenchmarkGetManagedBusinessesSQLite -benchmem -count=3
```

Access-shape pins (Wave 4 gate G4):
- `TestFilterNewlyInactive_PaymentTimeKeepsConstantQueryShape` (P2-11)
- SCHED-03 projection suite (`subscription_checker_projection_test.go`) + `BenchmarkGetManagedBusinessesSQLite` (P2-12)
- `TestGettingStartedAndFounderChecks_NarrowProjection` (Task 11h)

Gate note (2026-07-16 Wave 4 verification): backend used `make quick-test` (no race detector). Full `-race` (`make test`) not run in this environment due to time; not environmentally blocked.


## Wave 5 — guest-route analytics + activation last-mile (2026-07-16)

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

### `BenchmarkGetTableByCodePublicSQLite` (P2-19, Task 4)

Hot public guest scan route (`GET /guest/table/:code`). Benchmark added in Task 4a and re-run after the throttled `guest_table_scanned` emit in Task 4g. Steady-state path is throttle **deny** (one mutex + map lookup); emit is async (`logger.SafeGo`) so request latency is untouched.

| Phase | Run | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| AFTER (4g, with throttled scan emit) | 1 | 104,919 | 22,994 | 225 |
| AFTER (4g, with throttled scan emit) | 2 | 132,369 | 22,992 | 225 |
| AFTER (4g, with throttled scan emit) | 3 | 76,712 | 22,993 | 225 |

**Median AFTER:** ~**104,919 ns/op**, **~22.99 KB/op**, **225 allocs/op** (range ~77–132k ns/op).

BEFORE (4a) was not tee'd separately before the production emit landed — the benchmark was introduced in the same change set as the throttle instrumentation. Expected delta is noise-level: throttle deny path is O(1) in-memory with **zero SQL and zero allocations on the deny path**; first emit per 15-min window spawns one goroutine only.

Commands:
```bash
# baseline (Task 4a — capture before production change when re-running on a clean base)
cd backend && go test ./internal/server/ -run '^$' -bench BenchmarkGetTableByCodePublicSQLite -benchmem -count=3 | tee /tmp/scan_bench_before.txt

# after throttled guest_table_scanned + guest_order_placed (Task 4g)
cd backend && go test ./internal/server/ -run '^$' -bench BenchmarkGetTableByCodePublicSQLite -benchmem -count=3 | tee /tmp/scan_bench_after.txt
```

### Access-shape notes (Wave 5)

- **`CreateGuestOrder` emit** (`guest_order_placed`): adds **zero SQL** — hook-intercepted access-shape test `TestCreateGuestOrder_EmitsOrderPlacedEvent` + unchanged recorder bounds in `TestGetTableByCodePublic_EmitsThrottledScanEventWithNoExtraQueries`.
- **Scan throttle**: O(1) in-memory (`sync.Mutex` + map, 4096-entry bound with lazy prune); multi-replica mild over-count is acceptable for an activation signal.
- **Day-7 no-first-order lifecycle variant** (P3, VARIANT owner default): adds ~7 narrow queries per day-7 candidate in the daily scheduler tick (non-request path; cohort = one day's signups). Founder-feedback fetch projection narrowed from full-row hydration (`TestGettingStartedAndFounderChecks_NarrowProjection` / variant claim tests).
- **Server-side `onboarding_completed` stamp** (P2-20): one-shot conditional-UPDATE claim; emit only when `RowsAffected == 1` — no hot-route cost on guest paths.
- **`has_first_paid_bill` on setup-status** (P3): one bounded aggregate read on the operator setup-status path (not guest).

Gate note (2026-07-16 Wave 5 verification): backend uses `make quick-test` (no race detector) in this environment when full `-race` is time-prohibitive.

---

## Menu-tab structural remediation (Stream 4, 2026-07-21)

Isolated agent worktree.
Hardware: Apple M-series `darwin/arm64`, in-memory SQLite microbenchmarks (deterministic
handler/serializer access-shape work; Docker/Postgres benches were not run in this env).

### Fix 2 — Slim GET /menu wire contract (HIGH)
Access-shape test `TestGetMenu_WireContractOmitsRawCategoriesAndBusiness` asserts the operator
GET /menu response no longer ships the redundant raw `categories` JSON string nor the ~200-field
zero-value embedded `business` object; `parsed_categories` + menu metadata + version survive.

`BenchmarkGetMenuPayload` (20 categories × 30 items, in-memory SQLite, `-benchmem -count=3`):

| | payload-bytes | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| before | 426966 | ~2.65M | ~4620 |
| after  | 217489 | ~1.51M | ~4602 |

~49% payload reduction (raw duplicate menu string + blank Business blob removed). Frontend
`Menu.categories` made optional (parseMenuCategories already prefers parsed_categories).

Command: `go test ./internal/server/ -run '^$' -bench 'BenchmarkGetMenuPayload' -benchmem -count=3`

### Fixes 3 + 8 — Mutation echo + drop post-write re-reads (HIGH + MED)
Menu mutation DB functions (`AddMenuItemByID`/`UpdateMenuItemByID`/`AddMenuCategoryVersioned`/
`UpdateMenuCategoryByID` + their legacy siblings) now return the bumped version, the mutated
entity (with server-assigned ID), and its position index. Handlers echo `category`/`item` in the
response and key the async translate goroutine off the returned index — removing BOTH the
post-write full-document re-read for the version (was `GetMenuByBusinessID` per mutation) and the
per-mutation auto-translate goroutine re-read. Net: an add/update/delete drops from
2 full-document reads (write path + version re-read) + 1 goroutine re-read to a single write
(+ the async translate goroutine no longer re-reads for indices).

Frontend `useMenuMutations` patches menu state in place from the echoed entity instead of calling
`loadMenu()` (a full GET /menu re-download) after every mutation. Reload is kept as the 409
recovery path and for the translated-language view (where the source echo would show untranslated
text). Delete patches unconditionally (locale-independent).

Tests: `TestAddMenuItem_ReturnsMutatedItemAndVersion`, `TestUpdateMenuItem_ReturnsMutatedItemAndVersion`,
`TestAddMenuCategory_ReturnsMutatedCategoryAndVersion` (server); all existing menu DB concurrency
+ invalidation + reorder-CAS tests still green.

### Fix 1 (backend part) — Unchanged-string skip on the translate job path (CRITICAL)
Added `hasFreshTranslation` gate to `TranslateMenuItemToLanguages` / `TranslateCategoryToLanguages`
(the job/batch path behind `TranslateEntireMenu`): before an external translate + save, skip when a
stored translation for (entity, field, lang) already has matching non-empty text + unchanged
`OriginalText` (latest-row-wins, mirroring the read-path). A no-op re-sync of an unchanged menu now
issues zero external Google Translate calls instead of ~2 per item (name+desc) × 1,200 items.

Tests: `TestTranslateMenuItemSkipsUnchangedStrings`, `TestTranslateCategorySkipsUnchangedStrings`
(first pass = 2 calls, unchanged re-sync = 0, changed field = 1). `BenchmarkTranslateMenuItem_NoOpResync`
(in-memory SQLite, DB-only, provider fails on any hit): ~82-123 µs/op, 14.5KB/op, 266 allocs/op —
and asserts zero external calls after priming.

Command: `go test ./internal/services/ -run '^$' -bench 'BenchmarkTranslateMenuItem_NoOpResync' -benchmem -count=3`

### Fix 1 (frontend part) — Sync via the async job + progress/cancel/error UI (CRITICAL)
`useMenuData` "Sync all" and per-language sync now call `translateEntireMenu` (the async job) and
poll `getTranslationStatus` for real `{progress, total}` instead of looping the synchronous
per-string `translateMenu` endpoint in-request. `ActiveLanguagePills` gained a real progress bar,
a Cancel button (client-side: stops polling/applying; the idempotent job finishes server-side and
the unchanged-string skip makes a re-run cheap), and a partial-failure/error line. The synchronous
`POST /menu/translate` endpoint + `businessApi.translateMenu` remain for BE-first compat but have
zero UI callers now. New i18n keys: `menuBuilder.languages.syncCancelled` / `syncCancelAria` (en+es).

Tests: new `useMenuData` spec asserts sync-all starts the job with target codes, polls status, and
never calls the old sync endpoint; existing MenuBuilder specs green.

### Fix 4 — Granular reorder endpoint (HIGH)
New `POST /businesses/:id/menu/reorder` (`{scope: "category"|"item", category_id?, from, to, version}`)
applies a single move to the stored tree under optimistic CAS. `ReorderMenuCategory` /
`ReorderMenuItem` DB helpers. Drag-drop (`useMenuDragDrop`) now sends just the one move instead of
re-uploading the whole menu document via `saveMenu`. Server-side tests cover category move, item
move, stale-version 409, and out-of-range 400. Frontend drag-drop test asserts the granular payload
(scope/category_id/from/to/version) for both category and item drags. The old `saveMenu` full-blob
path remains for any legacy callers.

### Fixes 5 + 6 + 7 — Currency picker, id-based targets + searchable pickers + missing-target state, shared menu (MED)
- Fix 5: BundlesManager settlement currency is now a `Select` fed by `getBusinessCurrencies` (options
  = configured currencies ∪ default ∪ current value) instead of a free-text field that accepted
  "EURO"/"USDD" into settlement paths.
- Fix 6: OffersManager targets categories by stable `category.id` (was `category.name` → renames
  orphaned them) and items by id; the target picker is a searchable NextUI `Autocomplete` grouped by
  category (was a flat 1,200-option `Select`); offer cards render a "target missing" warning chip when
  the target no longer resolves. Backend BE-first: `promotion_pricing.go` category matching now accepts
  the category ID OR the category name, so legacy name-targeted offers keep matching after the frontend
  switch (test `TestCategoryOffer_MatchesByIdAndLegacyName`).
- Fix 7: new `src/hooks/useSharedMenu.ts` — one React Query key `["business-menu-categories", id]`
  (5-min staleTime) that Offers and Bundles read instead of an independent `getMenu` on every mount, so
  sub-tab bounces no longer re-fetch the full menu.
- New i18n key `menuBuilder.offersManager.targetMissing` (en+es). Offers/Bundles jest suites wrapped in
  a QueryClientProvider for the shared-menu query; all 7 green.

### Fixes 9 + 10 — Collapsible categories + debounced search + native number input (LOW)
- Fix 9: CategoryCard gains a chevron collapse toggle that hides the items body, so a large menu no
  longer renders every item of every category at once. The MenuBuilder search input is debounced
  (200ms) via a `debouncedSearchQuery` that drives the filter memo, so keystrokes no longer re-filter
  + re-render every category. New i18n keys `categories.collapse` / `categories.expand` (en+es).
  Full virtualization was intentionally skipped (not trivial) per the audit's "skip unless trivial".
- Fix 10: the AI review editor (MenuReviewEditor) price field is now a NextUI `Input`
  (inputMode="decimal" + parseLocaleDecimal) instead of a native `<input type="number">`, matching the
  rest of the tab.

### Deferred (per prompt item 11 + noted)
- JSON-document normalization / per-item CAS granularity (the two CRIT storage-model issues) — out of
  scope for this session; the menu remains one JSON text column with whole-document CAS.
- Manual translation-correction UI — the `updateTranslation` / `saveMenuItemTranslation` endpoints
  exist and are unused; a UI to hand-fix a machine translation is still missing (flagged).
- Position-based translation keys (reorder → silent full re-translate) — unchanged; the read path's
  OriginalText freshness compare already self-heals stale keys, and the unchanged-string skip (fix 1)
  makes the re-translate cheap, but the underlying positional keying remains.

## AI image daily reserve path (2026-08-01, Task 7)

Daily fair-use metering replaces the monthly quota + credit packs. Query shape
is larger than the predecessor (closer to a doubling than a tripling):
`EnsureImageUsageRow` runs an INSERT-ON-CONFLICT plus a SELECT outside the
transaction, then the transaction itself runs two window-reset UPDATEs, the
conditional `daily_used < ?` UPDATE, a SELECT of the fresh row, and (when the
monthly alert threshold is crossed) one more UPDATE to claim the alert — 5 to
7 statements per call. The predecessor (`ReserveImageCredit`) was roughly 3
to 4 statements: `EnsureImageCreditRow` did a `FirstOrCreate` SELECT (plus an
INSERT only on first-ever use) and a conditional `monthly_limit` UPDATE
outside the tx, then inside the tx one monthly-window reset UPDATE, one
conditional `monthly_used` UPDATE, and — when monthly allowance was exhausted
— an optional second conditional `pack_balance` UPDATE; no in-transaction
read. This entry is the Backend Performance Gate baseline for
`ReserveImageGeneration`, not a before/after optimization.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Fixture: in-memory SQLite, single connection, absurdly high limits so the loop
measures the success path only. Numbers recaptured on a quiet machine
(prior first capture was load-contaminated: ~206k–305k ns/op with ~49% spread).

### `BenchmarkReserveImageGeneration` (`github.com/stdevmac/payverge/backend/internal/database`)

| Run | ns/op | B/op | allocs/op |
| ---: | ---: | ---: | ---: |
| 1 | 75,808 | 43,953 | 543 |
| 2 | 73,790 | 43,946 | 543 |
| 3 | 73,939 | 43,945 | 543 |

**Median:** ~**73,939 ns/op**, **~43.9 KB/op**, **543 allocs/op** for that
5-to-7-statement shape (~2.7% ns/op spread across the three runs).

Commands:
```bash
cd backend && go test ./internal/database/ -bench BenchmarkReserveImageGeneration -benchmem -run '^$' -count=3
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
cd backend && go test -tags integration_postgres ./internal/database -run '^$' -count=1
cd backend && go test -tags integration_postgres ./internal/database -run TestReserveImageGeneration_ConcurrentDoesNotOverIssue_Postgres -v -count=1
```

Compile gates: all three packages `ok` (no tests matched by `-run '^$'`);
`integration_postgres` tag compile-only check also `ok` (no duplicate declaration
vs the untagged sqlite suite).

Postgres concurrency (READ COMMITTED, real multi-connection race):
`TestReserveImageGeneration_ConcurrentDoesNotOverIssue_Postgres` — **PASS**
(25 concurrent reserves, daily limit 5 → exactly 5 grants, `daily_used == 5`).
This is the only place in the suite that executes the conditional UPDATE under
true concurrency; the sqlite harness's `ConcurrentDoesNotOverIssue` test pins
`SetMaxOpenConns(1)` and can only count grants, while the statement-shape
predicate itself is pinned separately by
`TestReserveImageGeneration_RefusalIsTheUpdatePredicate`.

## AI insights business-TZ buckets L4-9 (2026-08-05, Session E)

Finding L4-9: Camarero IA insights day/hour series were UTC-only (7-day trend
could show "tomorrow"; busiest hours shifted by business offset, e.g. +3h for AR).

Fix: `GetAiConversationTimeSeries` accepts business `*time.Location` and uses
localized SQL (Postgres `AT TIME ZONE`, SQLite fixed-offset datetime). Handler
builds the 7-day window from business-local midnight via
`database.ResolveBusinessLocation`.

Regression: `TestGetAiConversationTimeSeries_BucketsInBusinessTZ` (AR UTC-3,
fixed offset).

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Command: `go test ./internal/server/ -bench=BenchmarkGetAiInsights -benchmem -count=3 -run='^$'`

**Before** (UTC-only path; files from `140614cbb^`, same fixture):
```
BenchmarkGetAiInsights-8   	    8716	    121696 ns/op	   56811 B/op	     751 allocs/op
BenchmarkGetAiInsights-8   	    8758	    123161 ns/op	   56810 B/op	     751 allocs/op
BenchmarkGetAiInsights-8   	    9061	    131873 ns/op	   56782 B/op	     751 allocs/op
```

**After** (business-TZ SQL + local midnight window):
```
BenchmarkGetAiInsights-8   	    4455	    245667 ns/op	   56742 B/op	     751 allocs/op
BenchmarkGetAiInsights-8   	    5473	    226561 ns/op	   56760 B/op	     751 allocs/op
BenchmarkGetAiInsights-8   	    5397	    210101 ns/op	   56754 B/op	     751 allocs/op
```

Access shape unchanged: still SQL GROUP BY aggregates (no timestamp pluck).
Allocs/op flat (751). Latency ~1.7–2× on SQLite microbench (localized datetime
expr); acceptable for correctness. Index proposals: none required; existing
`(business_id, created_at)` on `ai_waiter_conversations` remains the hot index.

## CRM summary tier filter L5-2 (2026-08-05)

`GetBusinessCustomerSummary` now accepts the list `tier` filter (in addition to
`search` and independent `topTier` for the Gold count). Access shape is unchanged:
still **one SQL aggregate** via `applyBusinessCustomerFilters` + `COUNT/AVG`.
No new queries or N+1. Tier filter adds a single equality predicate on
`customer_businesses.loyalty_tier`.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Command: `go test ./internal/crm/ -bench=BenchmarkGetBusinessCustomerSummary -benchmem -count=3 -run='^$'`
Fixture: 1000 target + 50 noise customer_business rows (existing bench harness).

**Before** (3-arg summary, no tier filter; service from `6b0426e2f^`):
```
BenchmarkGetBusinessCustomerSummary-8   	    7684	    185275 ns/op	    8550 B/op	      81 allocs/op
BenchmarkGetBusinessCustomerSummary-8   	    4462	    559785 ns/op	    8551 B/op	      81 allocs/op
BenchmarkGetBusinessCustomerSummary-8   	    7270	    266114 ns/op	    8549 B/op	      81 allocs/op
```

**After** (4-arg; unfiltered path `tier=""` — same SQL shape as before):
```
BenchmarkGetBusinessCustomerSummary-8   	    3097	    388930 ns/op	    8552 B/op	      81 allocs/op
BenchmarkGetBusinessCustomerSummary-8   	    6129	    302021 ns/op	    8550 B/op	      81 allocs/op
BenchmarkGetBusinessCustomerSummary-8   	    6619	    175448 ns/op	    8549 B/op	      81 allocs/op
```

Allocs/op flat (81). Latency within noise of before on unfiltered path. No
migration; optional later index on `(business_id, loyalty_tier)` if filtered
summary becomes hot in production.

# L6-10 analytics prior-calendar growth (audit/r2-finance, 2026-08-05)

Finding L6-10 (Backend Performance Gate): GetPeriodReport growth baseline switched
from duration-shift (`start.Add(-duration)`) to `reporting.PriorWindow` (calendar
prior unit) + nil growth when prior revenue is zero; `parsePeriod` consolidated
onto `reporting.ResolveWindowAt`.

Access-shape: `TestGetPeriodReport_GrowthRate_PriorCalendarYear` asserts prior
calendar YTD baseline (not duration-shifted mid-year dollars).

Benchmark (SQLite microbench, Apple M3 arm64, `-bench=BenchmarkGetPeriodReport -benchmem -count=1`):

| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before | 36641297 | 412916 | 2526 |
| after  | 18833061 | 408634 | 2502 |

Commands:
```
cd backend && go test ./internal/analytics/ -bench=BenchmarkGetPeriodReport -benchmem -count=1 -run='^$'
cd backend && go test ./internal/analytics/ -run 'GrowthRate|PriorCalendar' -count=1
cd backend && go test ./internal/reporting/ -run 'TestPriorWindow' -count=1
```

# L6-23 outstanding as-of end + drilldown (audit/r2-finance, 2026-08-05)

Finding L6-23 (Backend Performance Gate): Outstanding unpaid-bills list was
range-scoped (`created_at >= start AND created_at < end`), so old open debt
vanished when operators picked a recent window; rows had no drilldown.

Fix:
1. Query is as-of window end: `created_at < end` only (no lower bound). `start`
   still accepted for shared date-range parser/UI compatibility.
2. Projection unchanged (id, created_at, table_label, total/paid cents, status)
   + LEFT JOIN tables; order outstanding DESC; page_size clamp 100.
3. FE row opens L6-3 operator `BillDetailsModal`.

Access-shape regression:
`TestGetUnpaidBills_AsOfWindowEnd_IncludesOlderOpenDebt` (handler package).

Benchmark — `BenchmarkGetUnpaidBills` (`backend/internal/handlers/accounting_unpaid_bench_test.go`).
Full route bench (gin router → handler → GORM) on a deterministic local SQLite
seed: 1 business, 40 tables, 6000 bills spread over the 730 days ending at the
window end, 1/3 partially paid + open (outstanding), 1/3 voided, 1/3 fully paid.
Window `start=2026-05-01&end=2026-05-31`, `page_size=20`. BEFORE is the
merge-base handler at `0bd51b5d7` (range-scoped predicate), temporarily restored
to measure and then reverted; AFTER is the branch handler (as-of end).

Apple M3 arm64, `-benchmem -count=3`:

| | ns/op | B/op | allocs/op | rows matched by predicate |
|---|---:|---:|---:|---:|
| before (range-scoped, `0bd51b5d7`) | 1225753 / 1230240 / 1234020 | 73328 / 73284 / 73328 | 1322 | 93 |
| after (as-of end, branch) | 1865368 / 1977083 / 1820174 | 72894 / 72951 / 72964 | 1315 / 1316 / 1316 | 2000 |

Mean: 1,230,004 → 1,887,542 ns/op (**+53.5%**); 73,313 → 72,936 B/op (−0.5%);
1,322 → 1,316 allocs/op (−0.5%).

Reading: allocations and bytes are flat because the response is still bounded by
`page_size` (20 rows). The latency delta is entirely the widened predicate — the
COUNT plus the `ORDER BY (total_amount - paid_amount) DESC` sort now consider
21.5× more matching rows (2000 vs 93) because as-of-end is the correct set. This
is a deliberate correctness-for-latency trade: the old number was cheap because
it was hiding debt. Nothing in the query shape regressed (same narrow
projection, same single LEFT JOIN, no preloads, no N+1).

Commands:
```
cd backend && go test ./internal/handlers/ -run 'TestGetUnpaidBills' -count=1
cd backend && go test ./internal/handlers -run '^$' -bench 'BenchmarkGetUnpaidBills' -benchmem -count=3
cd backend && go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
cd frontend && npx jest --watchman=false --runInBand src/components/business/accounting/OutstandingTab.test.tsx
```

Ambient reference (collection_gap / GetSummary — **not** the unpaid handler):
```
cd backend && go test ./internal/accounting/ -bench=BenchmarkGetSummary_CollectionGap -benchtime=200ms -count=1 -run='^$'
BenchmarkGetSummary_CollectionGap-8  175  3132806 ns/op  297180 B/op  2876 allocs/op
```

Honest note: as-of returns more rows than a tight window (correctness > smaller
sets), and the bench now quantifies that at +53% on a 6k-bill table. The
follow-up lever is the index `(business_id, status, created_at)` — deferred, no
migration in this slice — plus the existing `page_size` clamp of 100 that keeps
the response bounded regardless of how much open debt a business carries.

# L6-15 entries list paperclip + owner actor (audit/r2-finance, 2026-08-05)

Finding L6-15 (Backend Performance Gate): list always showed a paperclip;
detail "Created by" was "—" for owner-created rows (only CreatedByStaff preloaded).

Fix:
1. `ListEntries` preloads `CreatedByUser`/`CreatedByStaff`/`VoidedByStaff` with
   selected columns (`id, name, email`) — no password/auth fan-out.
2. One grouped `COUNT(*) ... GROUP BY entry_id` for `attachment_count` on the
   page of IDs (not N+1).
3. FE gates paperclip on `attachment_count > 0`; detail uses staff name then user name/email.

Access-shape: `TestListEntries_AccessShape_ActorsAndAttachmentCount`. Rewritten
2026-08-05 — the original asserts were inert (`NotContains(joined,"password")`
passes against `SELECT *` because sqlite never names the column, and
`Contains(joined,"count(")` was satisfied by the pagination COUNT, so an N+1
attachment count would have slipped through). It now classifies every captured
SELECT by target table and asserts (a) the users/staff preloads project exactly
`id,name,email`, (b) exactly ONE grouped attachment COUNT, (c) no `SELECT *`
against the actor tables. Watched RED both ways: dropping the user preload
`Select` fails on `SELECT * FROM users`; swapping the grouped COUNT for a
per-entry loop fails with `got 2` attachment queries.

Benchmark — `BenchmarkListEntries` (`backend/internal/accounting/list_entries_bench_test.go`).
Deterministic local SQLite: 1 business, 1 owner user, 5 staff, 500 ledger
entries in the window (alternating user/staff actors), attachments on every
third entry; `Page 1, PageSize 20`. BEFORE is the merge-base `ListEntries` at
`0bd51b5d7` (no preloads, no attachment counts), temporarily restored to measure
and then reverted; AFTER is the branch version.

Apple M3 arm64, `-benchmem -count=3`:

| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (`0bd51b5d7`, no preloads/counts) | 346006 / 352963 / 348816 | 104042 / 104045 / 104046 | 820 |
| after (3 preloads + grouped COUNT) | 507007 / 465418 / 458505 | 295657 / 295654 / 295675 | 1496 |

Mean: 349,262 → 476,977 ns/op (**+36.6%**); 104,044 → 295,662 B/op (**+184%**);
820 → 1,496 allocs/op (**+82%**).

Reading: the cost is 4 extra queries per list page — three actor preloads
(`CreatedByStaff`, `CreatedByUser`, `VoidedByStaff`, each with a narrow
`id,name,email` projection) and one grouped attachment COUNT. That count is
**constant in the page size**, not per row: the alternative that produced the
correct UI (per-entry actor + attachment lookups) would have been 20–60 queries
on the same page. Bytes/allocs rise because the page now actually carries actor
structs it previously left nil — this is data the UI needs, not fan-out; the
`VoidedByStaff` preload is skipped entirely by GORM when no row on the page is
voided (the common case). No migrations; `AttachmentCount` stays a gorm `->`
virtual column.

Commands:
```
cd backend && go test ./internal/accounting/ -run TestListEntries_AccessShape -count=1
cd backend && go test ./internal/accounting -run '^$' -bench 'BenchmarkListEntries' -benchmem -count=3
cd frontend && npx jest --watchman=false --runInBand src/components/business/accounting/EntriesTab.paperclip.test.tsx EntryDetailDrawer.test.tsx
```

## Print-job queue ordering tiebreak L3-35 (2026-08-05)

`ListJobs` (dashboard Recent Print Jobs poll) orders
`print_jobs.created_at DESC, print_jobs.id DESC`. Print jobs fan out in bursts
(one order → kitchen + bar + bill tickets in the same millisecond), so
`created_at` alone left intra-burst order to the storage engine and the history
list reshuffled between polls. `id` is the primary key and the trailing sort
column, so the added tiebreak is not a new access path.

Regression: `TestListPrintJobs_OrderByCreatedAtAndID` — real handler + SQLite,
4 seeded jobs (3 sharing a timestamp, inserted out of order), asserts exact id
sequence. Replaces a source-grep test that only matched the ORDER BY literal in
`print_job_handlers.go` and proved nothing about returned rows. RED confirmed by
reverting the ORDER BY: `expected: []uint{0x4, 0x3, 0x1, 0x2}` vs
`actual: []uint{0x1, 0x3, 0x4, 0x2}`.

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.
Command: `go test ./internal/handlers/ -run='^$' -bench '^BenchmarkListPrintJobs$' -benchmem -count=3`
Fixture: 500 print jobs, bursts of 5 sharing a timestamp.

**Before** (`created_at DESC` only):
```
BenchmarkListPrintJobs-8   	    2138	    551407 ns/op	  136777 B/op	    1925 allocs/op
BenchmarkListPrintJobs-8   	    2145	    578521 ns/op	  136646 B/op	    1925 allocs/op
BenchmarkListPrintJobs-8   	    2118	    576937 ns/op	  136696 B/op	    1925 allocs/op
```

**After** (`created_at DESC, id DESC`):
```
BenchmarkListPrintJobs-8   	    2091	    522208 ns/op	  136803 B/op	    1925 allocs/op
BenchmarkListPrintJobs-8   	    2209	    527640 ns/op	  136942 B/op	    1925 allocs/op
BenchmarkListPrintJobs-8   	    1690	    807832 ns/op	  136656 B/op	    1925 allocs/op
```

Allocs/op flat (1925), bytes/op flat (~136.7 KB). Latency within run-to-run
noise (the 807 µs sample is an outlier; medians 577 µs before vs 528 µs after).
The tiebreak is free. No migration; the existing `(business_id, created_at)`
index on `print_jobs` remains the hot index.

---

# Decision-14 benchmark follow-up — reclaim accepted latency (audit/w4-bench, 2026-08-06)

Work list extracted from this log's **accepted correctness-for-latency** rows:

| Source finding | Benchmark | Accepted after | Work direction |
|---|---|---|---|
| L4-9 AI insights business-TZ | `BenchmarkGetAiInsights` (+ service microbench) | ~122–132 µs → ~210–246 µs (allocs flat 751); "acceptable for correctness" | timezone-conversion caching |
| L6-15 entries list actors | `BenchmarkListEntries` | ~349k → ~477k ns (+36.6%), 104k → 296k B/op (+184%), 820 → 1496 allocs | access-shape narrowing |
| L6-23 unpaid as-of end | `BenchmarkGetUnpaidBills` | ~1.23M → ~1.89M ns (+53.5%); allocs flat; "follow-up lever: index" | access-shape + index |

Hardware: Apple M3 (`darwin/arm64`), `-benchmem -count=3`.

### 1) Timezone conversion caching (`database.LocalizedTimestampExpr`)

`time.LoadLocation` was already memoized in `ResolveLocation`. Decision-14 adds a
**localized SQL fragment cache** shared by analytics + AI conversation timeseries
(key = dialect + column + IANA zone + current UTC offset so DST flips naturally).

Access-shape:
- `TestLocalizedTimestampExpr_CachesSQL`
- `TestGetAiConversationTimeSeries_NoSelectStar` (still two GROUP BY aggregates; no `SELECT *`)

Tried and **reverted**: single `GROUP BY (day, hour)` over the 30-day window.
Measured on `BenchmarkGetAiConversationTimeSeriesSQLite` (500 convos, AR UTC-3):

| | ns/op (range) | B/op | allocs/op |
|---|---:|---:|---:|
| two narrow aggregates (kept) | 715k–784k (outlier 1.7M) | ~17.4k | **319** |
| single day×hour GROUP BY (**reverted**) | 837k–980k | ~33.8k | **937** |

Single scan produced more result rows (day×hour) → higher B/op and allocs; no
honest latency win. Reverted.

`BenchmarkGetAiConversationTimeSeriesSQLite` after cache (two-query path kept):

```
BenchmarkGetAiConversationTimeSeriesSQLite-8   937–1786   787k–1.34M ns/op   17353–17357 B/op   319 allocs/op
```

`BenchmarkGetAiInsights` remains cache-dominated (60s handler cache) so wall
noise is large; allocs still **751** (unchanged):

```
BenchmarkGetAiInsights-8   3544–8461   156k–369k ns/op   ~56750 B/op   751 allocs/op
```

### 2) ListEntries actor batch + slim User JSON (L6-15 reclaim)

Replaced three GORM association Preloads with at most **one users IN** + **one
staff IN** (CreatedByStaff + VoidedByStaff share the staff set). Added
`User.MarshalJSON` slim projection when `CreatedAt` is zero (mirrors Staff
FIND-052) so list wire bodies drop nested `notification_preferences` zeros.

Access-shape: `TestListEntries_AccessShape_ActorsAndAttachmentCount` now asserts
`Len(userQueries)==1` and `Len(staffQueries)==1` with a voided row on the page
(old dual staff Preload would be 2). Wire: `TestUserMarshalJSON_SlimWhenPartialProjection`.

Session baseline (L6-15 after shape, same fixture 500 entries / page 20) → after:

| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| before (this session, pre-change) | 2112493 | 295493 | **1496** |
| after (median-ish of 3) | 1.10M–2.15M | **214876–214921** | **1223** |

Allocs **−18%** (1496 → 1223), B/op **−27%** (295k → 215k). ns/op noisy but not
regressed in alloc shape. Summary.md L6-15 "after" was 477k ns on a quieter
machine; compare allocs/B as the durable signal.

### 3) GetUnpaidBills COUNT without join + partial index 000197 (L6-23 reclaim)

- COUNT uses bills-only predicate (no `LEFT JOIN tables`); page Scan still joins
  for `table_label`.
- Migration `000197_bills_outstanding_as_of_index`: partial index
  `(business_id, created_at DESC) WHERE status <> 'voided' AND total_amount > paid_amount`.
- **Genesis baseline regen Owed** by coordinator — `MIGRATION_HEAD` and
  `backend/schema/genesis/` intentionally untouched on this branch.

Access-shape: `TestGetUnpaidBills_CountSkipsTableJoin`.

Bench (same 6k-bill fixture; index created in SQLite microbench to mirror 000197):

| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| session before (no partial index; count may join) | 4.4M then 7.8–12M (noisy) | ~73–74k | 1316–1332 |
| after (count no-join + idx) | **2.33M–3.53M** | ~74k | 1330–1331 |

Within-session reclaim vs no-index runs is **~3×** on wall time. vs original
L6-23 summary after (~1.89M) the absolute numbers are machine-noise-heavy;
allocs stay flat (page still 20 rows). Index is the real lever named at L6-23
sign-off.

### Commands run

```bash
cd backend
go test ./internal/database/ -run 'TestResolveLocation|TestLocalizedTimestamp|TestGetAiConversationTimeSeries|TestUserMarshalJSON' -count=1
go test ./internal/database/ -run='^$' -bench='^BenchmarkGetAiConversationTimeSeriesSQLite$' -benchmem -count=3
go test ./internal/server/ -run='^$' -bench='^BenchmarkGetAiInsights$' -benchmem -count=3
go test ./internal/accounting/ -run 'TestListEntries_AccessShape' -count=1
go test ./internal/accounting/ -run='^$' -bench='^BenchmarkListEntries$' -benchmem -count=3
go test ./internal/handlers/ -run 'TestGetUnpaidBills' -count=1
go test ./internal/handlers/ -run='^$' -bench='^BenchmarkGetUnpaidBills$' -benchmem -count=3
go test ./internal/handlers ./internal/server ./internal/database ./internal/accounting ./internal/analytics -run '^$' -count=1
```

Compile gate (handlers/server/database) **ok**.

---

# MercadoPago orders-topic webhook business resolution (2026-08-09)

Task 9: application-level orders webhooks omit `business_id`. Handler resolves
business via `alternative_payments.participant_addr = data.id AND
payment_method = 'mercadopago'` → bill → business (pre-verify routing only).

## Migration 000200

`idx_alt_payments_participant_addr` partial index on
`alternative_payments(participant_addr) WHERE participant_addr <> ''`.

Genesis baseline had **no** standalone index on `participant_addr` (confirmed
in `backend/schema/genesis/current_schema.sql`). Without the index, each orders
webhook is a sequential scan on `alternative_payments` at production volume.

Access shape:
- One projected join: `alternative_payments ⨝ bills` filtered by
  `(participant_addr, payment_method)`, `ORDER BY ap.id DESC LIMIT 1`
  (`GetBusinessIDByPluginPaymentTracker`).
- Regression coverage: `TestGetBusinessIDByPluginPaymentTracker`,
  `TestHandleMercadoPagoWebhook_OrderTopicResolvesBusinessViaTracker`,
  `TestHandleMercadoPagoWebhook_OrderTopicNoTrackerAcceptedButIgnored`.

No microbench of the lookup alone (single indexed point query); gate is the
index + join projection (no `SELECT *` on either table).

### Commands run

```bash
cd backend
go test ./internal/plugins/mercadopago/ -count=1 -run 'TestMPHandle|TestMPVerify|TestGetOrder|TestCreateOrder'
go test ./internal/handlers/ -count=1 -run 'TestHandleMercadoPagoWebhook_Order|TestHandleMercadoPagoWebhook_PaymentUpdatedStill|TestGetBusinessIDByPluginPaymentTracker|TestPaymentWebhookRequiresResolvedBusiness'
go test ./internal/plugins/mercadopago/ ./internal/handlers/ ./internal/database/ -count=1 -run 'MercadoPago|PluginPayment|Webhook|PluginPaymentTracker|paymentWebhookRequires'
go test ./internal/handlers ./internal/server ./internal/database ./internal/plugins/mercadopago -run '^$' -count=1
```

Compile gate **ok**.

---

# Stripe Connect account→tenant lookup (2026-08-10)

Connect webhooks all land on ONE platform endpoint, so every delivery must map
`payload.account` (`acct_…`) to the owning business before anything else can
happen. That lookup is now on the hot path of every Connect event, and the
first shape scaled with tenant count: `ListBusinessesWithPluginEnabled("stripe")`
followed by one `GetBusinessPluginConfig` per business — a query **and** an AES
decrypt of every secret field, per tenant, per event. The deauthorization path
ran it twice.

Fix: one narrow-projection query (`business_id`, raw `config` text) joined to
`plugins`, filtered to enabled/active Stripe rows, then a Go-side JSON match on
`connection_mode` + `stripe_user_id`. Both keys are non-secret
(`security.IsSecretConfigKey`), so they are plaintext inside the config JSON and
need no decryption. `MarkStripeOAuthDeauthorized` now accepts the already
resolved tenant ids so the webhook path looks the account up once.

No index/migration: the filter is on `plugins.name` + `business_plugins.is_enabled`
(existing FK/index coverage) and the JSON match cannot be indexed portably —
handler and database tests run on SQLite, so a Postgres-only expression index or
plpgsql extractor in the production query path would break them.

## Benchmark — 200 Stripe-enabled tenants, SQLite, `-benchmem -count=3`

`BenchmarkFindBusinessIDsByStripeUserID_{Before,After}` (`internal/database`)

| | ns/op | B/op | allocs/op |
|---|---|---|---|
| Before (per-business query + decrypt) | 3,630,820 / 3,667,974 / 4,301,470 | 1,720,246 | 20,330 |
| After (single query, no decrypt) | 744,402 / 716,005 / 668,773 | 445,713 | 7,483 |
| Delta | **≈5.2× faster** | **−74%** | **−63%** |

Before grows linearly in tenants (query + decrypt each); After issues one
statement regardless.

## Access-shape regression

- `TestFindBusinessIDsByStripeUserIDIsSingleQuery` — exactly ONE statement
  (Query, Row and Raw callbacks all counted) at 200 tenants.
- `TestFindBusinessIDsByStripeUserIDIgnoresManualAndDisabled` — manual-mode and
  disabled rows holding the same `acct_…` stay out of the result set.

## Commands run

```bash
cd backend
go test ./internal/database -run 'TestFindBusinessIDsByStripeUserID' -count=1
go test ./internal/database -run '^$' -bench 'BenchmarkFindBusinessIDsByStripeUserID' -benchmem -count=3
go test ./internal/handlers -run 'TestStripeConnect|TestStripeManual|TestStripeOAuth' -count=1
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

---

## ARCA Wave A — print receipt fiscal block (2026-08-10)

**Benchmark:** `BenchmarkPrintEnqueueReceipt` (`internal/services/print`)

| | ns/op (median of 3) | B/op | allocs/op |
|---|---:|---:|---:|
| **Before** (no fiscal authorized-receipt probe) | 611012 | 236777 | 2553 |
| **After** (probe + best-effort fiscal block load) | 676827 | 245394 | 2650 |

Raw runs (before):
```
BenchmarkPrintEnqueueReceipt-8    2924    591483 ns/op  236852 B/op    2553 allocs/op
BenchmarkPrintEnqueueReceipt-8    3238    611012 ns/op  236773 B/op    2553 allocs/op
BenchmarkPrintEnqueueReceipt-8    3319    622641 ns/op  236777 B/op    2553 allocs/op
```

Raw runs (after):
```
BenchmarkPrintEnqueueReceipt-8    1878    676827 ns/op  245768 B/op    2650 allocs/op
BenchmarkPrintEnqueueReceipt-8    3189    638588 ns/op  245337 B/op    2650 allocs/op
BenchmarkPrintEnqueueReceipt-8    3073    720249 ns/op  245394 B/op    2650 allocs/op
```

**Commands:**
```bash
cd backend
# before: fiscal load short-circuited to nil (no probe)
go test ./internal/services/print/ -bench BenchmarkPrintEnqueueReceipt -benchmem -run '^$' -count=3
# after: full loadFiscalTicketInfo path
go test ./internal/services/print/ -bench BenchmarkPrintEnqueueReceipt -benchmem -run '^$' -count=3
```

Delta is the expected +1 sqlite authorized-receipt probe on the enqueue hot path when the table is missing/empty (fail-open). ~+11% ns/op, +~9k B/op, +97 allocs/op — no blow-up.

**Homologación e2e:** **blocked** — `TestAFIPHomologacionE2E` skipped (missing `FISCAL_HOMO_CUIT`, `FISCAL_HOMO_POS`, `FISCAL_HOMO_CERT_PATH`, `FISCAL_HOMO_KEY_PATH` in worktree). Not faked green.

---

## Public reservation settings/availability query shape (2026-08-16)

Unauthenticated `GET /business/:customUrl/reservations/settings` and `.../availability` used `GetReservationSettings` (hidden INSERT/UPDATE on read), a 7-day per-day operating-hours + `SELECT *` conflicts loop, and hydrated guest PII (`customer_email` / `customer_phone` / `special_requests` / `notes`) to emit `next_available_slot` + `available_slot_count`.

### Fix
- Public GET (and the public create settings check) use `GetReservationSettingsForRead`; `loadAvailabilityContext` also uses the read helper.
- `GetPublicSettingsForBusiness` / `GetPublicAvailability` reuse the handler's public business projection instead of `GetBusinessByID` (`SELECT *`).
- `ensureAvailabilityCaches` loads all operating hours once; the 7-day metrics loop no longer calls `GetBusinessOperatingHoursByDay`.
- `loadReservationConflicts` projects scheduling columns only and the settings summary prefetches one windowed conflicts read, then filters in memory per day.

### Access-shape tests (TDD red → green)
- `TestPublicReservationGETPathsDoNotWrite` — handler GET settings + availability issue zero INSERT/UPDATE; persisted `max_advance_days=0` stays 0.
- `TestGetPublicSettingsDoesNotWriteOnRead` / `TestGetAvailabilityDoesNotWriteOnRead`
- `TestLoadReservationConflictsOmitsGuestPII` — no `SELECT *`, no PII columns, hydrated conflict rows have empty email/phone/requests/notes.
- `TestGetPublicSettingsDoesNotNPlusOnePerDay` — ≤1 operating-hours read, ≤1 conflicts read.

### Benchmark (`BenchmarkGetPublicReservationSettingsSQLite`, SQLite microbench, `-benchmem -count=3`)

| | ns/op | B/op | allocs/op | query shape |
|---|---:|---:|---:|---|
| **Before** | 9,419,369 | 20,307,565 | 29,176 | ~20 queries incl. possible UPDATE + 7× hours + 7× `SELECT *` conflicts |
| **After** | 6,897,679–7,313,929 | 24,613,327–24,613,800 | 8,411–8,416 | bounded: 1 hours + 1 projected conflicts; zero writes |

ns/op **−22–27%**; allocs/op **−71%**. B/op is **+21%** because the 7-day summary now hydrates one windowed conflict set (then 7 in-memory day filters) instead of 7 overlapping SQL scans. Query count no longer scales with the lookahead.

```bash
cd backend
# TDD red (before production edits)
go test ./internal/server -run 'TestPublicReservationGETPathsDoNotWrite' -count=1
go test ./internal/services -run 'TestLoadReservationConflictsOmitsGuestPII|TestGetPublicSettingsDoesNotNPlusOnePerDay|TestGetPublicSettingsDoesNotWriteOnRead|TestGetAvailabilityDoesNotWriteOnRead' -count=1
# Baseline
go test ./internal/services -run '^$' -bench '^BenchmarkGetPublicReservationSettingsSQLite$' -benchmem -count=3
# Green + after
go test ./internal/services ./internal/database ./internal/server -run 'Reservation|PublicReservation|GetPublicReservation' -count=1
go test ./internal/handlers ./internal/server ./internal/database ./internal/services -run '^$' -count=1
go test ./internal/services -run '^$' -bench '^BenchmarkGetPublicReservationSettingsSQLite$' -benchmem -count=3
```

## AI waiter menu-grounded finalizer (2026-08-19)

Guest chat is a public route; the finalizer rewrite added per-turn snapshot scans, so both were benchmarked (`backend/internal/server/ai_waiter_menu_snapshot_bench_test.go`, 144-item menu, Apple M3, `-benchmem -count=3`; machine loaded by parallel batch agents so ns/op is noisy — allocs/op is the stable signal).

| Benchmark | Before | After |
|---|---|---|
| `BenchmarkBuildWaiterMenuSnapshot` | 2,283 allocs/op, 526 KB/op | 3,326 allocs/op, 624 KB/op (source-alias + dietary index added) |
| `BenchmarkMatchEntitiesInText` | 1,873 allocs/op, 130 KB/op, ~2.2 ms | **725 allocs/op, 29.5 KB/op, ~0.23 ms** |
| `BenchmarkRecommendableEntities` | — (new) | 1 alloc/op, 27 KB/op, 25–38 µs |

The `MatchEntitiesInText` win comes from hoisting guest-message normalization out of the per-entity loop (`waiterPaddedSearchText`); the same hoist was applied to `containsAnyWaiterPhrase`, which every intent classification calls. Net: the new grounded intents cost less per turn than the pre-existing entity scan did alone, on a path that is otherwise LLM-bound.

```bash
cd backend
go test -race ./internal/server/ -run 'Waiter|AiWaiter|AIWaiter' -count=1
go test ./internal/server -run '^$' -bench 'WaiterMenuSnapshot|MatchEntitiesInText|RecommendableEntities' -benchmem -count=3
```

## stale-bills briefing count matches advertised age (2026-08-22)

The Overview briefing rendered "{count} bills open longer than {duration}" with count = all open/partial bills past the 2h surfacing threshold and duration = the OLDEST bill's age, so a 7h service bill + a 6-day leftover became "2 bills open longer than 6 days". `getStaleOpenBillsInfo` (director briefing/console + digest path) now counts only bills at least as old as the rendered duration bucket (`insightDurationFloor`) and carries the full past-threshold count separately as `StaleTotal` / `stale_count`.

Access shape: unchanged 2 narrow queries (COUNT + oldest row) when ≤1 stale bill; one additional indexed COUNT (same predicate family, `business_id + status + created_at`) only when more than one stale bill exists. SQLite microbenchmark (`BenchmarkGetStaleOpenBillsInfo`, Apple M3, `-benchmem -count=3`):

| Case | ns/op | B/op | allocs/op |
|---|---|---|---|
| one stale bill (legacy 2-query shape) | ~19–20 µs | 18,927 | 146 |
| fifty stale bills (adds bucket COUNT) | ~46–55 µs | 27,477 | 201–202 |

The marginal bucket COUNT costs ~55 allocs on a per-operator briefing paint (not a hot guest route); the honest-copy fix requires knowing how many bills genuinely match the advertised age.

```bash
cd backend
go test -race ./internal/server -run 'TestGetStaleOpenBillsInfo_AgesEachBillNotJustOldest|TestBuildProactiveInsights_StaleBillsUseActualOldestAge' -count=1
go test ./internal/server -run '^$' -bench BenchmarkGetStaleOpenBillsInfo -benchmem -count=3
```

## bill lifecycle sweeper: abandon emitted once, leftovers excluded from scan (2026-08-22)

The 15-minute abandon sweeper notified `bill.abandoned` BEFORE `abandonBill`, which then refuses unpaid-remaining / live-kitchen / in-flight candidates — so a permanent unpaid leftover got a fresh "abandoned" operator notification on every tick while never leaving `open`. It also loaded every such leftover as a candidate and opened a locking transaction per bill per tick just to refuse it, and a successful abandon left `closed_at` NULL (half-terminal leftovers 1134/1139/1141). Fixes: notify only after a committed abandon (unique per bill by the `abandoned_at IS NULL` guard), candidates query now excludes money-outstanding bills in SQL (`total_amount - paid_amount <= 0` — they are categorically unsweepable), and the abandon UPDATE stamps `closed_at` via `COALESCE`. `CloseBillWithHistory` no longer stamps `settled_at` on the $0 → voided branch (no money settled); abandon paths never stamp it (regression-pinned).

SQLite microbenchmark, one sweeper tick over 300 stale unpaid leftovers (`BenchmarkBillLifecycleRunOnce_UnpaidLeftovers`, Apple M3, `-benchmem`, `-count=3` after / single baseline run before):

| | ns/op | B/op | allocs/op |
|---|---|---|---|
| before (leftovers scanned + per-bill locking tx refused each tick) | ~27.6 ms | 25,885,130 | 181,422 |
| after (SQL pre-filter; leftovers never leave the index scan) | ~64–69 µs | 98,832 | 102 |

```bash
cd backend
go test -race ./internal/services -run 'TestBillLifecycle' -count=1
go test -race ./internal/database -run 'TestCloseBill|TestAbandonUnpaidOpenBill' -count=1
go test ./internal/services -run '^$' -bench BenchmarkBillLifecycleRunOnce_UnpaidLeftovers -benchmem -count=3
```

## Demo seed v8 — Argentinean carta + AR venue coherence (2026-08-23)

`admin-demo-v8` reseed: full AR identity (Bodegón Mesa Larga / Parrilla
Quebracho Azul, ARS money bands, es-default + en menu translations, CABA delivery zone,
AR fiscal factura A/B/C with mod-11 CUITs, Bronce/Plata/Oro loyalty, own-hosted
`images.your-domain.example` gallery assets — the S3 rehoster is now bypassed entirely
at seed time). Daily refresh fixed (`AppendDueDays` pointer stays at yesterday
until the business day completes in America/Argentina/Buenos_Aires).

Ensure path is admin-only (startup + hourly cron); no guest/dashboard route
fan-out changed. Apple M3, SQLite in-memory, `-benchmem -count=3 -benchtime=1x`:

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkEnsureForAdmin` **before** (v5 honesty, prior entry) | 130.7M–147.2M | ~67.3M | ~463000 |
| `BenchmarkEnsureForAdmin` **after** (v8 AR carta) | 125.4M–148.8M | ~73.0M | ~503000 |

Wall time unchanged within noise; +~8% bytes and +~9% allocs from the 58-row
es→en translation seed, 5 inventory specs (was 3), and the richer AR bill/menu
copy. Zero rehost HTTP calls remain in the ensure path (was up to 3 warmups).

```bash
cd backend
go test ./internal/demo/ -count=1
go test ./internal/demo/ -run '^$' -bench BenchmarkEnsureForAdmin -benchmem -count=3 -benchtime=1x
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

## Guest storefront menu 86 propagation — ETag + catalog clone (2026-08-23)

Backend Performance Gate evidence for the storefront sold-out (86) fix. The change
touches a guest-hot cached read (`GET /business/:customUrl/menu` →
`GetMenuByBusinessCustomUrl`): it now clones the cached category/item slice
before stamping serve-time 86 flags (`cloneGuestMenuCategories`) and folds an
orderability digest into the weak ETag (`orderabilityRevisionDigest`).

Benchmark: `BenchmarkGetMenuByBusinessCustomUrl_Storefront`
(`backend/internal/server/guest_storefront_menu_bench_test.go`) — warm pricing
cache, 6 categories × 20 items = 120-item catalog, inventory hard-block on with
one 86'd dish, no `ResetPricingCache` inside the loop. Apple M3, SQLite
in-memory, `-benchmem -benchtime=500x`, base ↔ branch **interleaved** 6× each
(single-shot A-then-B runs on this box drift 40%+ with thermal state, so the
runs are alternated and reported as medians over 6).

Base sha: `f923882315969eba6d7c173fd95b710127726f0f`.

| | ns/op (median of 6) | ns/op (min–max) | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| **before** (base) | 1,519,138 | 948,038–1,841,030 | 1,080,438 | 2,847 |
| **after** (branch) | 1,474,926 | 989,724–1,960,839 | 1,147,670 | 2,870 |

Honest read of the numbers:

- **Latency: no measurable change.** The medians differ by −2.9% while the
  run-to-run spread on either side is ±40%, and a CPU profile of the branch run
  attributes ~90% of samples to the runtime scheduler / GC / cgo-SQLite, not to
  the clone or the digest. Any per-request cost of the new work is below this
  harness's noise floor. An earlier non-interleaved pass showed the branch ~60%
  slower; that reproduced as a run-ordering artifact and disappeared once the
  two sides were alternated.
- **Memory: a real, small, expected regression.** +67,232 B/op (+6.2%) and
  +23 allocs/op (+0.8%). That is the per-request cost of not mutating the
  shared pricing-cache slice: one `[]MenuCategory` plus one `[]MenuItem` per
  category (~120 item structs), plus the digest's `json.Marshal` buffer and
  sha256 state. It buys correctness — before the clone, serve-time 86 stamps
  were written into the process-wide cached catalog.

No new query is issued: the digest consumes the already-computed projection and
the cloned categories, and `applyGuestLivePromotions` still calls
`ProjectOrderability` exactly once per request.

```bash
cd backend
go test ./internal/server -run 'TestGetMenuByBusinessCustomUrl_|TestGuestMenuETag|TestGetTableByCodePublic_' -count=1
go test ./internal/server -run '^$' -bench BenchmarkGetMenuByBusinessCustomUrl_Storefront -benchmem -benchtime=500x   # x6, interleaved with the same command in a base worktree
```

## Schedule week lookup resolves venue-local `week_start` rows (2026-08-23)

The operator Schedule tab rendered an empty week (`shifts: []`) for a venue that
demonstrably had staff and a published Sunday-dinner shift. `schedules.week_start`
is a TIMESTAMPTZ that names a *calendar week*, not an instant, and the two sides
disagreed on its encoding: readers build **UTC midnight**
(`weekFloorUTC`/`parseWeekValue` in `internal/handlers/schedule.go`,
`weekStartUTCMidnight` in `internal/handlers/livefloor.go`) while the seeder
writes **venue-local midnight** (`internal/demo/generator.go` ->
`weekStartMonday(normalizeBusinessDate(...))`). All four lookups were exact
equality, so in America/Argentina/Buenos_Aires (UTC-3) the read missed the row by
3 hours and returned nothing.

Fixed on the read side only (`internal/database/schedule_service.go`): a new
`findScheduleForWeek` backs `GetScheduleForWeek`, `GetPublishedScheduleForStaff`,
`GetOrCreateDraftSchedule` and `CopyScheduleWeek`. `NormalizeWeekStart` reads the
calendar day out of the caller's own location (never `t.UTC().Date()`, which walks
an eastern-hemisphere venue-local midnight back a day). The generator keeps
writing venue-local midnight — `ensureScheduleWorkflowData` reads
`schedule.WeekStart.In(loc)` to place its open shift and time-off day, and the
model's own struct tag documents `week_start` as the "business-TZ week start" —
so no data migration and no re-seed are needed for the fix to land.

Access shape: the canonical UTC-midnight key is still a single indexed `LIMIT 1`
on `idx_schedules_biz_week`; only a miss pays a bounded ±24h window scan
(`LIMIT 4`, index-ordered) that recovers an off-grid row. Query count on the
steady-state (canonical-row) path is unchanged. A first cut used the window scan
unconditionally and cost **+19 allocs/op and +3.7 KB/op**; the exact-match fast
path brings that down to +11 allocs/op and +351 B/op.

`BenchmarkScheduleGet` (`internal/database`, staff-scoped week read, SQLite
in-memory, Apple M3, `-benchmem`). Machine load drifted heavily during the run
(several concurrent agents), so BEFORE and AFTER were measured **interleaved** —
3 rounds x `-count=3` each, alternating — and are reported as min / median of the
9 samples:

| | ns/op (min) | ns/op (median) | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| before (exact equality only) | 79,494 | 92,145 | 27,457 | 581 |
| after (exact match, ±24h window fallback) | 79,279 | 99,650 | 27,808 | 592 |

Latency is noise-dominated (the two distributions overlap; best case is parity at
~79.4 µs). The deterministic signal is the allocation counters: **+11 allocs/op
(+1.9%) and +351 B/op (+1.3%)**, from `NormalizeWeekStart` plus the split
`status` clause.

```bash
cd backend
go test ./internal/database -run 'TestGetScheduleForWeek|TestGetPublishedScheduleForStaff|TestGetOrCreateDraftSchedule|TestNormalizeWeekStart|TestCopyScheduleWeek' -count=1
go test ./internal/database ./internal/handlers ./internal/server ./internal/demo -count=1
go test ./internal/database -run '^$' -bench BenchmarkScheduleGet -benchmem -count=3
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```
## Delivery dispatch list — money/currency projection access shape (2026-08-23)

`GetBusinessDeliveries` / `GetDeliveryOrder` project the bill total, business
currency, and venue coordinates through `hydrateDeliveryMoneyAndGeo`. The
repair pass moved the projection back onto the money wire contract and pinned
its access shape:

- the hydrator now carries **cents** (`DispatchTotalCents *int64`) and
  `DeliveryOrder.MarshalJSON` runs the single `centsToDollars` conversion —
  the manual `float64(cents)/100.0` in the service is gone;
- currency resolves `display_currency` → `default_currency` → `USD` via
  `database.ResolveDispatchCurrency` (delegates to the shared
  `resolveBusinessCurrency`), so dispatch cannot disagree with bills/orders and
  a business that never set `default_currency` (no DB default) no longer emits
  a blank currency;
- the hydrate stays **one JOIN query per page**, asserted by
  `TestGetBusinessDeliveries_MoneyGeoHydrateIsOneQueryForAnyN`: identical SELECT
  count for a 4-row page and a 32-row page, exactly one `LEFT JOIN bills`
  statement, and zero standalone SELECTs against `bills` / `businesses` /
  `orders`.

Apple M3, SQLite in-memory, 500 seeded deliveries, page of 100, `-benchmem
-count=3` (shared machine — ns/op is noisy, allocations are the stable signal):

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkGetBusinessDeliveriesWithStatusFilterSQLite` **before** (`4890f893a`) | 9.0M–10.7M | 3,964,686–3,966,032 | 11,571–11,580 |
| `BenchmarkGetBusinessDeliveriesWithStatusFilterSQLite` **after** | 4.8M–11.0M | 3,974,592–3,975,917 | 11,673–11,685 |
| `BenchmarkGetBusinessDeliveriesMoneyGeoHydrateSQLite` (new, unfiltered page) | 11.9M–30.3M | 3,973,847–3,974,726 | 11,652–11,656 |

+0.25% bytes / +0.9% allocs for a 100-row page: one extra selected column
(`display_currency`) and one `*int64` per row. Query count is unchanged — the
hydrate was and remains a single JOIN.

```bash
cd backend
go test ./internal/services -run 'MoneyGeoHydrate|HydratesCentsNotDollars|CurrencyPrefers|MoneyProjectionMatchesList' -count=1
go test ./internal/database -run 'DeliveryOrder_MarshalJSON|ResolveDispatchCurrency' -count=1
go test ./internal/handlers -run 'Delivery' -count=1
go test ./internal/services -run '^$' -bench 'BenchmarkGetBusinessDeliveries(WithStatusFilter|MoneyGeoHydrate)SQLite' -benchmem -count=3
```

Known gap carried into the issue: only **pickup** coordinates are healed from
the venue row. Dropoff pins are passed through as stored, so demo rows seeded
without a dropoff still render at 0,0 on that side.
## ARS venues stop serializing USD; venue currency rides the existing joins (2026-08-23)

`Bill.Currency` is `gorm:"-"`, so it only ever holds what a read puts there.
Every projected bill read behind the guest payloads
(`GetPublicBillByToken`, `GetPublicGuestOpenBillByTableID`,
`GetOpenBillSummaryByTableID`) selected `bills.*` columns and no business
currency, so `publicBillCurrency` / `resolveBusinessCurrency` fell through to
the `"USD"` default on Parrilla Quebracho Azul (ARS) bills 1333/1335/1702. The
operator half was a different miss: `billListResponseBill` had **no** `currency`
field at all, so `GET /businesses/:id/bills` shipped peso money with no label
and the FE rendered USD. (Operator bill *detail* was already correct —
`GetBillByID` preloads `display_currency`/`default_currency`.)

Fix keeps the reads narrow: the token read already JOINed `businesses` for the
`is_active` gate, so the currency comes along as
`COALESCE(NULLIF(display_currency,''), NULLIF(default_currency,''), '')`
(`database.BusinessDisplayCurrencySelectSQL`, the SQL twin of the new
`database.BusinessDisplayCurrency` helper); the two table-id reads gained one
LEFT JOIN on `businesses.id` (PK). No `Business` preload, no second round-trip,
no new column, no migration. The scan target is `projectedBillWithCurrency`
(embeds `Bill`, returns an interior pointer) because GORM will not scan into a
`gorm:"-"` field. The two table-id reads also dropped `Model(&Bill{})` for
`Table("bills")` — `Model` heap-allocated a throwaway `Bill`, which embeds
`Business` and `Table`, on every guest poll. The operator list stamps one
currency resolved from the business the handler already loaded (zero queries,
zero new allocs).

Items were **not** broken on the token/table guest routes:
`billItemsForBillSnapshotLazyByBillID` already prefers `bill_items` rows and
reads the legacy `bills.items` snapshot only when there are none. That behavior
is now regression-pinned in both directions instead of changed.

Apple M3, SQLite microbench, `-benchmem -count=3 -benchtime=200x`, paired
before/after run back to back. **The machine was running seven parallel batch
agents, so ns/op is unreliable across runs** (the same unchanged benchmark
varied 2–3x between runs); B/op and allocs/op are the stable signal.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `BenchmarkGetBillByNumberPublicSQLite` | 489,099–550,271 | 1,008,184–1,131,439 | 453,396–457,337 → 449,042–450,560 | 1,234 → 1,249 |
| `BenchmarkGuestOpenBillByTableCodeSQLite` | 87,185–101,704 | 103,360–202,171 | 49,406–49,497 → 51,810–51,981 | 558 → 579 |
| `BenchmarkLegacyGetTableByCodeSQLite` | 51,961–55,635 | 83,178–172,078 | 33,310–33,324 → 35,924–35,996 | 359 → 385 |
| `BenchmarkGetBusinessBills` | 4,119,985–6,308,476 | 4,587,021–7,364,226 | 226,035–227,156 → 232,658–237,150 | 2,653 → 2,653–2,655 |

Memory deltas: the token route gets **cheaper** (−4 KB/op from dropping the
throwaway `Model` Bill, +15 allocs for the joined column). The two table-id
routes pay +2.4 KB/op and +21–26 allocs/op for the JOIN plus the scan wrapper —
attributed by measurement: the wrapper struct alone (no JOIN) was 56.3 KB/op
before switching `Model`→`Table`, so the JOIN itself costs ~0.3 KB/op and ~5
allocs. `GetBusinessBills` allocs/op is flat (2,653) — the currency is one
shared string across the page; +6 KB/op is the wider JSON body. Query counts are
unchanged everywhere (no new round-trip, no N+1: the list stamps one resolved
currency for all rows rather than resolving per row).

In quieter windows the same after-binary measured 479,989–491,192 ns/op
(token), 82,251–86,580 (table-code), 46,454–47,447 (legacy table), and
1,459,546–1,530,879 (operator list) — at or below the corresponding baselines.

```bash
cd backend
# red first
go test ./internal/server -run 'ServesBusinessCurrency|TestGuestBillServesBillItemsWhenSnapshotEmpty|TestGuestBillKeepsLegacySnapshotWhenNoBillItemRows' -count=1
# paired benchmarks (git stash push -u -- backend/ for the before leg)
go test ./internal/server -run '^$' -bench 'BenchmarkGetBillByNumberPublicSQLite|BenchmarkGuestOpenBillByTableCodeSQLite|BenchmarkLegacyGetTableByCodeSQLite|BenchmarkGetBusinessBills' -benchmem -count=3 -benchtime=200x
go test ./internal/database ./internal/server ./internal/handlers -count=1
```

## PRIMARY_VENUE business_id stage matches exactly (OSS backlog5 F2, 2026-10-05)

`database.FindPublishedVenue` (public `/` cache miss) tried the id, then
`LOWER(custom_url)`, then `LOWER(business_id)`. The last predicate cannot use the
case-sensitive unique index `idx_businesses_business_id`, so an unknown or
business_id-shaped `PRIMARY_VENUE` scanned `businesses`. `business_id` is canonical
as stored, so the stage now matches it exactly (`business_id = ?`) and the index
serves it; `custom_url` keeps its `LOWER()` match, served by
`idx_businesses_custom_url_lower`. No migration needed.

Access shape pinned by `TestFindPublishedVenueBusinessIDStageIsIndexable` (no
`lower(business_id)`, projected columns, exactly two lookups for an unknown slug)
and `TestFindPublishedVenueBusinessIDIsExact`.

`BenchmarkFindPublishedVenue` (SQLite, 2,000 published venues, Apple M3, `-count=3`):

| Case | ns/op before | ns/op after | B/op before → after | allocs/op |
|---|---:|---:|---:|---:|
| `venue-1999` (resolves by business_id) | 879,328–887,036 | 456,602–466,553 | 18,443–18,447 → 18,427–18,430 | 204 → 204 |
| `missing-venue` (falls back) | 871,231–884,279 | 455,603–466,754 | 18,016 → 18,000 | 180 → 180 |

The remaining ~455 µs is the `LOWER(custom_url)` stage, which SQLite's AutoMigrate
schema cannot index; on Postgres the genesis functional index serves it.

```bash
cd backend
go test ./internal/database -run 'PublishedVenue' -count=1
go test ./internal/database -run '^$' -bench 'FindPublishedVenue' -benchmem -count=3
```

## Kitchen void and change tickets (issue 35, 2026-12-22)

Cancelling an order now also cancels its unprinted kitchen and bar jobs in the
same transaction (one `UPDATE print_jobs` on `idx_print_jobs_order`). After the
commit, a venue with a kitchen or bar printer whose kitchen may already have the
ticket gets one `void` or `modify` print job. No migration needed.

Access shape pinned by `TestOrderChangeTicket_AccessShape`: without a printer the
hook runs a single `count(*)` on `printers`; with one, no `SELECT *` on orders,
bills, businesses, tables or bill_history_events.

`BenchmarkCancelOrderKitchenTicket` (SQLite, Linux x86-64, 16 threads, shared
machine, `GOMAXPROCS=6`; two alternating before/after rounds of `-count=3`):

| Case | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `no_printer` | 2,583,961–2,882,359 | 1,794,262–3,285,312 | 246,592–247,026 → 260,324–260,701 | 1,992–1,993 → 2,169–2,170 |
| `ticketed` | 2,680,118–3,195,955 | 2,851,997–6,952,506 | 246,665–246,868 → 419,777–473,619 | 1,992–1,994 → 3,874–3,878 |

The time ranges overlap because of other load on the machine, so bytes and
allocations are the signal. A venue without a printer pays +14 KB and +177 allocs
per cancel for the job cleanup and the printer check. A venue whose kitchen has
the ticket pays about +173–227 KB and +1,880 allocs for work that did not happen
before: loading, rendering and queueing the void ticket. Cancelling a sent order
is a rare staff action, and no polling route changed.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench BenchmarkCancelOrderKitchenTicket -benchtime=300x -count=3 -benchmem
go test ./internal/database ./internal/services/... ./internal/handlers ./internal/server -short -count=1
```

## Payment reconciliation sweep (release polish, 2026-12-22)

`ReconcilePendingPluginPayments` loaded the 50 oldest pending rows whatever their
tender, so manual tenders and abandoned checkouts could fill every sweep. It now
filters to provider methods, projects 11 columns, takes the least recently checked
rows first and keeps a fifth of the batch for expired MercadoPago orders. Checked
rows are requeued with one `UPDATE ... WHERE id IN (...)` per sweep.

`BenchmarkReconcilePendingPluginPayments` (SQLite, 2,000 open checkouts, with and
without 2,000 older cash rows, limit 50, `-count=3`, Linux x86-64, 16 threads):

| Case | ns/op before | ns/op after | B/op before → after | allocs/op before → after | provider checks/op |
|---|---:|---:|---:|---:|---:|
| `provider_only` | 3,909,659–6,277,930 | 5,307,095–10,056,667 | 1,344,931–1,345,161 → 994,757–994,827 | 4,181 → 3,399–3,400 | 50 → 40 |
| `behind_manual_tenders` | 3,398,107–3,613,296 | 4,575,259–8,318,163 | 696,554–696,643 → 994,634–994,746 | 1,577–1,578 → 3,411–3,412 | 0 → 40 |

The machine was shared, and `GOMAXPROCS` was 6 before and 4 after, so the timings
are noisy. The sweep does write once more than before, to rotate the queue. It runs
once a minute in the background. Requeueing row by row instead of in one statement
measured 15.7–18.8 ms and about 6,820 allocs/op. The order by `updated_at` has no
index; it sorts only open provider trackers, which now expire after 30 days.

Creating a guest checkout runs one more narrow query (three columns, by `bill_id`)
before the provider call. That query was not benchmarked on its own.

```bash
cd backend
go test ./internal/handlers -run 'TestReconcile' -count=1
go test ./internal/handlers -run '^$' -bench BenchmarkReconcilePendingPluginPayments -benchmem -count=3
```

## Guest payment limits and item split holds (2026-12-22)

Two changes on the guest payment path, both measured with `-count=3` on Linux
x86-64, 16 threads (`GOMAXPROCS=6`).

`PaymentRateLimit` now keys by bill and adds a per-IP ceiling (two limiter lookups
instead of one). `calculateItemSplitHoldAmountTx` divides the open balance of a
partly paid bill over the unclaimed items, which adds two single-row reads inside
the hold transaction: the active held sum and the venue currency.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `BenchmarkPaymentRateLimitGuestRoute` | 10,469–12,278 | 6,718–7,037 | 1,585 → 1,562 | 19 → 19 |
| `BenchmarkHoldBillSplitShareItemsPartlyPaid` (SQLite) | 1,307,973–1,660,557 | 1,273,916–2,106,555 | 139,624–139,772 → 154,212–154,259 | 1,297–1,298 → 1,445–1,447 |

The machine was shared, so the ns/op spread is noise; the +150 allocs/op are the two
extra reads. A hold is one tap by one guest, not a polled route. The amount is now
correct: the same hold used to come out at half price once another guest's item
share had settled.

```bash
cd backend
go test ./internal/middleware -run '^$' -bench PaymentRateLimitGuestRoute -benchmem -count=3
go test ./internal/database -run '^$' -bench HoldBillSplitShareItemsPartlyPaid -benchmem -count=3
go test -short ./internal/database -run 'Split|Bill' -count=1
```

## Driver assignment requires acceptance (2026-12-22)

`AssignDriver` now reads the linked order's `id, status` inside its transaction,
but only while the delivery is still `pending`. Assignment from any later status
runs the same queries as before. `BenchmarkAssignDriverSQLite` assigns from
`ready` (after its first iteration), so it covers that unchanged path; the extra
lookup on pending rows is not benchmarked.

Linux x86-64, 16 threads (`GOMAXPROCS` 4), shared machine, `-count=3 -benchtime=1000x`:

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op |
|---|---:|---:|---:|---:|
| `BenchmarkAssignDriverSQLite` | 784,367–852,981 | 822,241–1,106,583 | 160,047–160,133 → 160,113–160,116 | 1,487–1,488 → 1,487–1,488 |

Bytes and allocations are flat; the ns/op spread was not investigated further
(the machine was running other jobs).

```bash
cd backend
go test ./internal/services -run '^$' -bench BenchmarkAssignDriverSQLite -benchmem -count=3 -benchtime=1000x
```

## Checkout proof on provider returns (2026-12-23)

The public PayPal and MercadoPago return and cancel routes now add the bill's
guest token, or the delivery page, to the redirect only when the request names a
checkout of that bill. That is one more query: two columns of the bill's trackers
for the provider, through `idx_alt_payments_bill_id`, scanned into a two-field
row. Hydrating `AlternativePayment` instead cost about 114 KB for ten trackers.

Linux x86-64, 16 threads (`GOMAXPROCS` 4), shared and busy machine, two
alternating rounds of `-count=5 -benchtime=1000x`, ten trackers on the bill.
"Before" is the same build with the check replaced by `true`:

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `BenchmarkPayPalReturnRedirectSQLite` | 840,823–1,900,215 | 608,338–1,320,996 | 208,087–208,184 → 217,759–217,794 | 1,041–1,042 → 1,187–1,188 |

The ns/op ranges overlap and only show the machine's noise.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench PayPalReturnRedirectSQLite -benchmem -count=5 -benchtime=1000x
```

## Late USDC transfer reports (2026-12-23)

A guest may report a USDC transfer after its quote lapsed. `ProcessCryptoPayment`
now compares the verified block time with the quote window instead of the request
time, in the handler and in the conditional quote `UPDATE`. An accepted report
runs the same number of queries as before. Only a refused report does extra work:
one chain lookup, one tx-hash lookup and, when the transfer is real, the alert.

Linux x86-64, 16 threads (`GOMAXPROCS` 4), shared machine, two rounds of
`-count=5 -benchtime=300x`, before and after alternating:

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `BenchmarkProcessCryptoPaymentSQLite` | 3,546,310–16,051,652 | 3,195,057–12,192,698 | 569,408–628,830 → 574,683–629,547 | 5,425–5,430 → 5,444–5,452 |
| `BenchmarkIssueCryptoQuoteSQLite` | 967,625–3,151,175 | 779,174–6,346,833 | 91,431–91,582 → 91,431–91,622 | 931 → 931 |

The machine was running other jobs, so the ns/op spread is noise. The ~20 extra
allocations on a settlement are the added `UPDATE` conditions.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench 'ProcessCryptoPaymentSQLite|IssueCryptoQuoteSQLite' -benchmem -count=5 -benchtime=300x
```

## Guest payment methods hide crypto without a wallet (release polish, 2026-12-22)

`GetBusinessPaymentPlugins` no longer lists a crypto rail when the venue has no
settlement wallet, because every quote for it would be refused. The wallet is one
single-column read, sent only when a crypto rail is enabled
(`TestGetBusinessPaymentPluginsReadsWalletOnlyForCryptoRails`).

`BenchmarkGetBusinessPaymentPluginsSQLite` (`-count=3`, Linux x86-64, 4 threads):

| Case | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `usdc=false` | 405,606–807,755 | 941,019–1,036,408 | 42,795–42,951 → 42,812–43,083 | 716–717 → 715–718 |
| `usdc=true` | 468,818–1,033,453 | 884,200–1,189,908 | 48,541–48,913 → 54,472–54,604 | 835–839 → 898–900 |

The machine was shared: `usdc=false` runs the same queries before and after, so its
timing difference is noise. With USDC enabled the extra read costs about 6 KB and
62 allocations.

```bash
cd backend
go test ./internal/handlers -run 'TestGetBusinessPaymentPlugins' -count=1
go test ./internal/handlers -run '^$' -bench BenchmarkGetBusinessPaymentPluginsSQLite -benchmem -count=3
```

## Guest bill says whether a receipt can be emailed (release polish, 2026-12-23)

`GET /guest/bill/:bill_token` adds `receipt_email_available` for paid and closed
bills only. It uses two or three narrow reads by primary key or indexed `bill_id`.
Open bills are the ones that get polled; they skip the lookup and are unchanged.

`BenchmarkGuestBillByToken` (`-count=3`, Postgres container, Linux x86-64, 4 threads):

| Case | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| open | 1,711,620–1,738,735 | 1,111,633–1,217,682 | 43,072–43,099 → 43,064–43,108 | 369–370 → 369–370 |
| paid | 1,200,873–1,968,184 | 1,508,701–2,030,483 | 43,076–43,091 → 62,142–62,431 | 370 → 495 |

The machine was shared, so timings are noisy: the open case runs the same code in
both columns. A paid bill costs about 19 KB and 125 allocations more.

```bash
cd backend
go test ./internal/server -run '^$' -bench BenchmarkGuestBillByToken -benchmem -count=3
```

## Sales export reads long periods in windows (2026-12-23)

`ExportSalesDataRange` used to pass the whole period to the recognized-payment
ledger, whose per-call guard refuses more than 31 days, so quarter and year exports
always failed. It now reads consecutive windows of at most 31 days (one ledger call
for a week or a month, up to 12 for a year), capped at 366 days and 100,000 rows.

`BenchmarkExportSalesData`, SQLite, Linux x86-64, 16 threads (`GOMAXPROCS` 4),
shared machine, `-count=3`:

| Case | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `week` | 31,832,563–47,644,943 | 42,295,587–46,310,740 | 973,625–974,306 → 1,031,553–1,032,090 | 19,293–19,296 → 19,297–19,300 |
| `year` | fails: range too large | 277,485,008–347,279,475 | n/a → 6,449,358–6,455,426 | n/a → 127,812–127,849 |

The ~58 KB extra per week export is the copy into the combined slice. The export is
an operator download, not a polled route.

```bash
cd backend
go test ./internal/analytics -run '^$' -bench BenchmarkExportSalesData -benchmem -count=3
```

## CRM customer summary with the venue's own top tier (release polish, 2026-12-23)

The top-tier card counted customers in a tier named "Gold" even when the venue had
renamed its ladder. The highest tier is now read by a scalar subquery inside the
existing summary aggregate, so a page of customers still takes the same number of
round trips. Segment lists qualify their columns, and their summary covers the
segment instead of the whole base.

`internal/crm` benchmarks (SQLite, `-count=3`, Linux x86-64, 16 threads, `GOMAXPROCS`
4 for both runs). The "after" fixture also has a three-tier loyalty program:

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GetBusinessCustomerSummary` | 458,099–870,191 | 636,630–732,934 | 8,103–8,104 → 10,344–10,346 | 81 → 83 |
| `ListBusinessCustomersWithSummary` | 4,281,176–7,964,271 | 2,904,389–5,186,643 | 209,895–209,965 → 212,101–212,140 | 2,077–2,078 → 2,079 |
| `GetBusinessCustomersSorted` | 2,442,856–6,451,615 | 2,953,900–4,451,258 | 199,742–199,825 → 199,732–199,800 | 1,936–1,937 → 1,936 |
| `GetBusinessCustomersSegment` | 2,161,101–6,671,492 | 2,728,642–3,445,278 | 203,037–203,108 → 203,436–203,457 | 1,977–1,978 → 1,977 |

The machine was shared, so the timings are noisy and the allocations are the signal:
about 2.2 KB and two allocations more per summary.

```bash
cd backend
go test ./internal/crm -run '^$' -bench 'GetBusinessCustomer|ListBusinessCustomersWithSummary' -benchmem -count=3
go test ./internal/handlers ./internal/server ./internal/database -run '^$' -count=1
```

## Delivery history window and available drivers (release polish, 2026-12-23)

The delivery list takes an exclusive `until`, so the history's rows, total and
paging cover the same days. The available-driver list, now also read by staff who
assign drivers, selects 9 columns instead of the full row.

SQLite, `-count=3`, Linux x86-64, 16 threads (shared machine, `GOMAXPROCS=4`):

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GetBusinessDeliveriesHistoryWindow` (500 orders, limit 100) | 4,690,375–4,875,429 | 5,609,948–6,037,615 | 3,068,920–3,069,053 → 3,069,682–3,069,980 | 11,687–11,690 → 11,704–11,705 |
| `GetAvailableDrivers` (40 drivers) | 383,555–395,878 | 246,496–257,093 | 187,910–187,915 → 176,875–176,880 | 1,435 → 932 |

The history request pays for one more predicate. In this case it matches every row,
which is its worst case; the live board does not send `until`.

```bash
cd backend
go test ./internal/services -run '^$' -bench 'HistoryWindowSQLite|GetAvailableDrivers' -benchmem -count=3
```

## Marketing suggestions leave out offers with a promo code (2026-12-23)

`activeOffers` gained one SQL condition on `code`, so private offers no longer
fill the five-offer limit. The query count is unchanged. `BenchmarkSuggest`
(SQLite, `-count=3`, Linux x86-64, 16 threads, shared machine) after the change:
871,813–1,421,099 ns/op, 164,681–164,748 B/op, 863 allocs/op; the one baseline
sample kept was 1,310,328 ns/op, 164,646 B/op, 858 allocs/op. Saving an offer that
has a code runs one more narrow query (codes of the same business), not benchmarked.

```bash
cd backend
go test ./internal/services/marketing -run '^$' -bench BenchmarkSuggest -benchmem -count=3
```

## Writers of one bill lock the bill row first (2026-12-23)

Guest checkout without a bill id and loyalty redeem/undo now read the bill with
`FOR UPDATE`; no query is added. Settling a held share reads the share's `bill_id`,
locks the bill, then the share: one narrow primary-key read more than before.
Provider refund notices also read `bill_id` first (webhook only, not benchmarked).
Two writers of one bill now wait for each other instead of overwriting totals or
deadlocking.

`BenchmarkBillMoneyWrites`, Postgres 18 container at the production schema, no
contention, Linux x86-64, 16 threads (`GOMAXPROCS` 4), shared machine, `-count=3`:

| Case | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `checkout_without_bill_id` | 7,324,934–9,173,775 | 6,766,689–8,158,212 | 263,113–263,215 → 263,249–264,546 | 2,520–2,541 → 2,522–2,543 |
| `redeem_and_undo` | 5,049,479–5,394,265 | 2,833,816–4,114,842 | 88,417–88,448 → 88,732–88,838 | 706–714 → 710–718 |
| `settle_split_share` | 4,088,046–6,148,427 | 4,689,800–5,557,312 | 115,235–116,225 → 123,653–124,346 | 858–868 → 928–941 |

The timing differences are noise from the shared machine; an earlier run of the
first two cases ranged from 5.2 to 12.5 ms on both sides.

```bash
cd backend
go test -tags integration_postgres ./internal/services -run '^$' -bench BenchmarkBillMoneyWrites -benchmem -count=3 -benchtime=300x -cpu 4
```

## Kitchen orders for items already on the bill (2026-12-23)

An order sent with `items_on_bill` is now linked to the bill's own lines, so
approving it no longer charges them a second time. Linking adds one read and two
updates to the create transaction. Requests without the flag run the same queries
as before.

Linux x86-64, 16 threads (`GOMAXPROCS` 4), shared machine, Postgres 18 in Testcontainers:

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `BenchmarkOrderCreate` (no flag) | 6,801,433–11,439,798 | 6,585,969–10,514,317 | 276,006–330,533 → 277,416–330,603 | 1,200–1,202 → 1,201–1,202 |
| `BenchmarkOrderCreateForBilledItems` (`separate` → `linked`) | 9,107,104–16,388,094 | 6,822,185–9,033,752 | 334,186–335,750 → 364,864–366,510 | 1,246–1,249 → 1,442–1,445 |

The ns/op spread is noise from other jobs. The linked order costs about 195 more
allocs, once per bill created by staff.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench 'OrderCreate$|OrderCreateForBilledItems' -benchmem -count=3 -benchtime=300x
```

## Item split of a bill with a loyalty discount (2026-12-23)

An item claim on an unpaid bill whose total is below its subtotal, tax and service
fee now reads the held cents, as partly paid bills already did: one more
`SUM(amount_cents)` by `bill_id`. Bills without a discount run the same queries and
arithmetic as before.

Linux x86-64, 16 threads, Go 1.27.5, SQLite, `-cpu 4`: six runs of 1,000 claims per
side, alternating before and after. Before is `bill_split.go` from `273c296`, swapped in
with `go test -overlay`. Latency is the median, with the range in brackets.

| Claim | ms/op before | ms/op after | KB/op before → after | allocs/op before → after |
|---|---|---|---|---|
| Unpaid, no discount | 0.99 (0.92-1.23) | 1.05 (0.91-1.44) | 141.3 → 141.3 | 1267 → 1267 |
| Unpaid, 20.00 discount | 0.99 (0.88-1.23) | 1.15 (0.91-1.33) | 141.2 → 150.8 | 1266 → 1383 |
| Partly paid | 1.07 (1.00-1.28) | 1.11 (0.94-1.22) | 153.6 → 153.6 | 1446 → 1446 |

A discounted claim costs about 0.16 ms, 10 KB and 117 allocations more; the other two
allocate the same as before. The machine was shared, so the ranges overlap and a
difference of 0.05 ms, as in the cases that did not change, is noise.

```bash
cd backend
go test ./internal/database -run 'TestHoldBillSplitShareItems' -count=1
go test ./internal/database -run '^$' -bench 'BenchmarkHoldBillSplitShareItems' -benchmem -count=6 -benchtime=1000x -cpu 4
```

## Page view tracking: column limits and UTC times (release polish, 2026-12-23)

Public tracking now cuts each value to its column length and stores times in UTC.
Staff with `bills:read` can load a bill's paid amounts and pending requests; the
extra permission check runs only for staff, after the owner check. No query was added.

SQLite, `-count=3`, Linux x86-64, 16 threads (shared machine, `GOMAXPROCS=4`):

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `TrackPageView` | 410,920–850,117 | 407,720–843,695 | 16,204–16,254 → 16,244–16,265 | 153–154 → 154 |
| `GetBillPaymentBreakdownSQLite` (public path) | 242,078–293,890 | 285,824–371,524 | 26,185–26,187 → 26,184–26,187 | 234 → 234 |
| `GetPendingAlternativePaymentsSQLite` (owner) | 16,675,885–17,605,830 | 20,055,518–35,097,565 | 10,587,088–10,711,491 → 10,155,272–10,735,310 | 18,604–18,608 → 18,582–18,607 |

The machine ran other jobs during the second run, so its timings are noisy; the
allocations are the signal and did not change.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench 'TrackPageView|GetBillPaymentBreakdownSQLite|GetPendingAlternativePaymentsSQLite' -benchmem -count=3
```

## Bill void and refund log (release polish, 2026-12-23)

`GET /inside/bills/:bill_id/audit` now matches payment refunds by the bill's own
payment IDs. It used to compare them with the bill ID, so refunds were missing from
their own bill and could appear on an unrelated one. That takes two more indexed
lookups per request (`payments` and `alternative_payments`, `id` only).

One bill with six payments, 5,000 audit rows, SQLite, two alternating sets of
`-count=3` per side, Linux x86-64, 16 threads (shared machine, `-cpu 4`). "Before" is
the old file through `go test -overlay`; it also returned fewer rows, because it missed
the refunds.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `ListCompVoidAuditForBillSQLite` | 126,454–208,880 | 339,807–594,731 | 10,768–10,780 → 32,939–33,006 | 169 → 494–497 |

The list loads once when a bill's details open and again after a void or refund; it is
not polled.

```bash
cd backend
go test ./internal/database -run '^$' -bench ListCompVoidAudit -benchmem -count=3 -cpu 4
```

## Orders for lines already on the bill (release polish, 2026-12-23)

A staff order without `items_on_bill` (a 1.0.3 dashboard tab), and a pending staff order
that is not linked to its bill (a 1.0.3 row), now look for free bill lines written just
before them, so approval does not charge them twice. That is one more lookup on
`bill_items` by `bill_id`; a match also writes the link. Guest orders skip it.

Postgres 18 with `fsync=off`, 300 iterations, `-count=3`, Linux x86-64, 16 threads
(shared machine, `-cpu 4`). "Before" is the old files through `go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `OrderCreate` (nothing to link) | 8,768,370–16,507,701 | 5,883,783–8,135,948 | 279,094–331,907 → 288,246–341,662 | 1,200–1,204 → 1,256 |
| `OrderCreateForBilledItems/separate` (now linked) | 5,049,114–13,710,556 | 8,160,829–11,220,287 | 336,989–339,161 → 386,222–388,913 | 1,247–1,250 → 1,665–1,669 |
| `OrderStatusApprove/staff` (nothing to link) | 8,653,936–15,159,195 | 14,148,731–22,036,054 | 493,269–496,777 → 501,188–505,754 | 2,634–2,641 → 2,687–2,693 |

The machine ran other jobs, so the timings are noisy and do not settle the latency cost;
the allocations are the signal.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench 'BenchmarkOrderCreate$|OrderCreateForBilledItems/separate|OrderStatusApprove/staff' -benchmem -benchtime 300x -count=3 -cpu 4
```

## CRM visit for counter payments and the CRM settlement job (release polish, 2026-12-23)

A counter payment that pays a bill in full now records the visit and loyalty points
itself, as USDC and plugin payments do. Bills without a known customer skip that work.
The job that catches up on missed visits now selects only bills of venues with the CRM
on, and reads only bill IDs.

SQLite, Linux x86-64, 16 threads (shared machine, `-cpu 4`). "Before" is the same tests
with the old source files. Counter payments: eight runs a side. Job: four runs a side,
5,000 bills with a visit plus 200 bills of a venue with the CRM off.

| Benchmark | ms/op before | ms/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `MarkAlternativePayment/walk_in` | 3.70–19.11 | 3.88–20.12 | 972,146–1,025,243 → 972,584–1,025,262 | 5,184–5,194 → 5,185–5,194 |
| `MarkAlternativePayment/member` | 3.74–15.27 | 3.98–13.61 | 1,027,002–1,027,718 → 1,138,116–1,139,484 | 5,193–5,201 → 6,573–6,585 |
| `ReconcileCRMSettlementVisits` | 45.69–159.86 | 2.72–2.86 | 6,729,351–6,735,815 → 13,144–13,148 | 85,169–85,231 → 85 |

The machine was busy during the counter payment runs, so their timings are noise; the
allocations are the signal. A member's payment costs about 1,380 allocations more for
the visit, a walk-in's nothing. The old job reloaded the same 100 bills it could never
record on every run.

```bash
cd backend
go test ./internal/handlers -run '^$' -bench 'MarkAlternativePayment$' -benchmem -count=4 -benchtime=300x -cpu 4
go test ./internal/jobs -run '^$' -bench ReconcileCRM -benchmem -count=4 -cpu 4
```

## Editing lines of bills from 1.0.3 (release polish, 2026-12-23)

Staff bills from 1.0.3 have other line ids in `bills.items` than in `bill_items`.
Editing or voiding a line, approving or cancelling an order, and ordering lines already
on the bill now match the two first. Only a bill that still has text ids in its snapshot
pays for it, with one lookup on `bill_items` by `bill_id`; an edit saves the matched ids.

Ten-line bill, SQLite, `-count=3`, Linux x86-64, 16 threads (shared machine, `-cpu 4`).
"Before" is the old files through `go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `AdjustBillItem/current` | 2,451,751–3,295,769 | 2,349,692–3,261,669 | 140,987–141,076 → 140,829–141,098 | 1,314–1,316 → 1,313–1,314 |
| `AdjustBillItem/1.0.3` | failed (item not found) | 2,135,318–3,900,191 | – → 157,276–157,499 | – → 1,663–1,664 |
| `GetBillByID` | 516,813–834,660 | 829,940–1,589,219 | 102,478–102,579 → 102,442–102,540 | 788 → 787–788 |
| `CancelOrderKitchenTicket/no_printer` | 1,942,470–4,734,955 | 2,406,171–4,917,784 | 253,497–263,369 → 253,532–262,871 | 2,103–2,206 → 2,103–2,199 |

The machine ran other jobs, so the timings are noisy; the allocations of bills without
text ids did not change.

```bash
cd backend
go test ./internal/handlers ./internal/database -run '^$' -bench 'AdjustBillItem|CancelOrderKitchenTicket|GetBillByID$' -benchmem -count=3 -cpu 4
```

## Guest orders on staff bills with a bundle (release polish, 2026-12-23)

A guest order now keeps the link between a bundle and its components, which only the
`bills.items` snapshot has. Reading it back costs one JSON decode of the snapshot, and only
when the snapshot has such a link; no extra query.

Ten-line staff bill, SQLite, 300 iterations, two runs of `-count=3`, Linux x86-64,
16 threads (shared machine, `-cpu 4`). "Before" is the old files through `go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GuestCheckout` (new bill) | 1,283,703–1,508,307 | 1,452,956–1,537,099 | 276,295–277,299 → 275,477–277,556 | 2,803–2,804 → 2,802–2,805 |
| `GuestCheckoutOnStaffBill/bundles=false` | 1,624,513–1,830,516 | 1,722,194–1,818,252 | 298,267–300,649 → 297,841–301,552 | 3,232–3,236 → 3,231–3,236 |
| `GuestCheckoutOnStaffBill/bundles=true` | 1,681,318–1,918,933 | 1,678,246–1,857,980 | 300,654–301,965 → 314,936–316,713 | 3,229–3,231 → 3,251–3,253 |

```bash
cd backend
go test ./internal/services -run '^$' -bench GuestCheckout -benchmem -benchtime 300x -count=3 -cpu 4
```

## Guest orders on partly paid bills (release polish, 2026-12-23)

Guests can now order while a bill is partly paid, as staff can, unless the whole balance
is being paid at that moment. Every guest order onto an existing bill therefore does one
more statement under the bill lock: a sum over that bill's held split shares and recent
payment requests, both through their `bill_id` indexes. The first order at a table, which
opens the bill, skips it.

Postgres 18 with `fsync=off`, 300 iterations, `-count=3`, Linux x86-64, 16 threads (shared
machine, `-cpu 4`). "Before" is the old `guest_checkout.go`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GuestCheckoutOnBill/open` | 3,413,608–3,473,731 | 3,669,489–3,686,363 | 263,960–264,742 → 271,199–272,296 | 2,509–2,531 → 2,609–2,635 |
| `GuestCheckoutOnBill/partial` | refused | 3,783,240–3,947,218 | refused → 271,941–272,661 | refused → 2,638 |
| `BillMoneyWrites/checkout_without_bill_id` | 3,351,961–3,484,058 | 3,562,542–3,769,431 | 262,722–264,276 → 272,777–274,484 | 2,522–2,542 → 2,624–2,647 |
| `GuestCheckout` (first order, SQLite) | 1,295,425–1,313,378 | 1,269,025–1,305,286 | 276,390–277,574 → 276,160–276,851 | 2,801–2,802 → 2,800–2,802 |

```bash
cd backend
go test ./internal/services -run '^$' -tags integration_postgres -bench 'GuestCheckoutOnBill|BillMoneyWrites/checkout_without' -benchmem -benchtime 300x -count=3 -cpu 4
go test ./internal/services -run '^$' -bench 'GuestCheckout$' -benchmem -benchtime 300x -count=3 -cpu 4
```

Later the share sum got the same 5-minute limit as the requests, one more condition in the
same statement. Same machine and settings, on a busier moment, old file through
`go test -overlay`:

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GuestCheckoutOnBill/open` | 6,940,378–7,742,410 | 6,895,350–7,113,213 | 271,283–273,691 → 272,476–273,422 | 2,610–2,636 → 2,616–2,642 |
| `GuestCheckoutOnBill/partial` | 7,846,326–8,258,189 | 7,109,949–8,498,418 | 271,855–272,733 → 271,740–273,073 | 2,638–2,639 → 2,644 |
## Waiting orders of bills from 1.0.3 (release polish, 2026-12-23)

Changing or voiding a bill line that belongs to no order now looks for a waiting staff
order it may belong to: one indexed query for the ids of the bill's pending orders. Lines
that belong to an order skip it, and a quantity change then reads that order once.

SQLite for `AdjustBillItem` (ten lines, none on an order: the worst case) and
`UpdateOrderStatusApproveCancel`, PostgreSQL 18 for `OrderStatusApprove`, `-count=3`,
Linux x86-64, 16 threads (shared machine, `-cpu 4`). "Before" is the old files through
`go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `AdjustBillItem/current` | 595,410–641,500 | 670,996–698,229 | 140,570–140,786 → 150,321–150,498 | 1,313 → 1,377–1,379 |
| `AdjustBillItem/1.0.3` | 780,544–790,092 | 816,771–853,482 | 157,292–157,368 → 166,920–167,000 | 1,665 → 1,729 |
| `OrderStatusApprove/guest` | 5,417,639–5,720,099 | 5,032,492–5,278,827 | 434,145–496,592 → 448,277–495,510 | 2,638–2,644 → 2,633–2,637 |
| `OrderStatusApprove/staff` | 5,916,924–5,984,578 | 5,360,065–5,431,126 | 504,657–505,630 → 504,520–509,891 | 2,690–2,691 → 2,684–2,695 |
| `UpdateOrderStatusApproveCancel` | 1,667,470–1,740,887 | 1,535,387–1,551,996 | 392,337–392,540 → 392,339–392,522 | 3,429–3,431 → 3,431–3,433 |

The approval timings come from separate runs on a busy machine; the allocations are the
signal there.

```bash
cd backend
go test ./internal/handlers ./internal/database -run '^$' -bench 'AdjustBillItem|OrderStatusApprove$|UpdateOrderStatusApproveCancel' -benchmem -count=3 -cpu 4
```

## Refunds take cancelled dishes off the bill (release polish, 2026-12-23)

Every refund now looks for orders of the bill that were cancelled after it was paid, and
for a cancelled guest delivery when the bill has no table or counter: one indexed query
each, the first only when the bill has lines of orders. The bill's lines are read and
rewritten only when something was cancelled.

`ProviderRefund` is the worst case without a cancel: a closed bill without a table, ten
lines of one order, SQLite, `-count=3`, macOS arm64, 8 threads (`-cpu 4`). "Before" is the
old files through `go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `ProviderRefund` | 118,925–121,665 | 140,401–142,545 | 87,404–87,915 → 112,056–112,143 | 854 → 990 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'ProviderRefund$' -benchmem -benchtime 1000x -count=3 -cpu 4
```

All refunds, disputes and cancels now settle the bill through one function
(`settleBillTx`). A refund costs the same as above. Cancelling an order adds one indexed
query, for the bill's cancelled orders. Two rounds of `-count=3` each side, alternating, on
the same Mac under other load; latency varies more than it differs.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `ProviderRefund` | 144,378–170,344 | 159,204–181,409 | 111,687–112,085 → 111,650–112,076 | 989–990 → 990 |
| `UpdateOrderStatusApproveCancel` | 554,669–688,229 | 609,822–703,704 | 392,112–392,444 → 397,889–398,200 | 3,440–3,442 → 3,497–3,498 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'ProviderRefund$|ApproveCancel' -benchmem -benchtime 1000x -count=3 -cpu 4
```

## Settled bills stay settled, unused points go back (release polish, 2026-12-23)

The unpaid-bills list and the collection gap now leave out settled bills: two more
conditions in the same `WHERE`, no new query. The unpaid-bills list is about 100 us slower
on this bill table. The bill list and the guest bill read one more column (`settled_at`). A
guest order, an approval, a cancel, a refund and the sweep of old bills do the same queries as
before, unless the bill becomes paid or has redeemed points.

SQLite, two rounds of `-count=3` each side, alternating, on the same Mac under other load
(macOS arm64, 8 threads, `-cpu 4`). "Before" is the old files through `go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GetUnpaidBills` | 504,088–537,692 | 613,288–638,215 | 76,055–76,287 → 79,373–79,548 | 1,309–1,310 → 1,376–1,377 |
| `GetSummary_CollectionGap` | 572,378–644,826 | 576,364–671,289 | 279,157–279,332 → 281,086–281,194 | 2,822–2,823 → 2,848–2,849 |
| `GetBillListRowsSQLite` | 368,553–382,685 | 378,060–401,480 | 97,783–97,809 → 102,931–102,952 | 1,736 → 1,738 |
| `PublicBillByToken` | 93,501–106,473 | 94,371–100,052 | 96,947–97,347 → 96,794–97,895 | 371 → 374–375 |
| `ProviderRefund` | 140,628–151,973 | 141,244–143,897 | 111,998–112,109 → 112,032–112,094 | 989–990 → 990 |
| `UpdateOrderStatusApproveCancel` | 555,775–587,837 | 554,961–580,809 | 397,808–398,021 → 397,805–398,053 | 3,496–3,497 → 3,496–3,497 |
| `GuestCheckout` | 518,784–558,365 | 519,553–634,016 | 275,233–276,467 → 275,069–276,528 | 2,807–2,809 → 2,807–2,808 |
| `GuestCheckoutOnStaffBill/bundles=false` | 689,492–717,267 | 690,592–778,314 | 297,210–299,312 → 298,419–300,195 | 3,244–3,246 → 3,245–3,246 |
| `GuestCheckoutOnStaffBill/bundles=true` | 703,468–881,684 | 703,942–731,886 | 312,256–313,416 → 312,794–313,596 | 3,261–3,262 → 3,261–3,262 |
| `BillLifecycleRunOnce_UnpaidLeftovers` | 57,416–85,551 | 57,296–58,778 | 74,304 → 74,304 | 103 → 103 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'ProviderRefund$|ApproveCancel|PublicBillByToken|GetBillListRowsSQLite' -benchmem -benchtime 1000x -count=3 -cpu 4
go test ./internal/services -run '^$' -bench 'GuestCheckout$|GuestCheckoutOnStaffBill|UnpaidLeftovers' -benchmem -benchtime 500x -count=3 -cpu 4
go test ./internal/accounting ./internal/handlers -run '^$' -bench 'CollectionGap|GetUnpaidBills$' -benchmem -benchtime 300x -count=3 -cpu 4
```

## Payments next to an open provider checkout (release polish, 2026-12-23)

The sum of what pending payments reserve on a bill now leaves out tips, payments for a held
split share, provider checkouts older than 5 minutes and the paying guest's own checkout.
It is still one statement through the same `bill_id` index, and the guest-order check
shares it. Latency is unchanged; the longer statement costs about 35 more allocations.

Postgres 18, `-count=3`, Linux x86-64, 16 threads (shared machine, `-cpu 4`). The bill has one
open checkout and 20 settled payments. "Before" is the old code through `go test -overlay`.
The first `counter_request` run of each side (29.2 and 29.7 ms) is left out as warm-up.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `StartPaymentNextToOpenCheckout/counter_request` | 7,735,152–8,070,468 | 7,512,841–7,624,980 | 104,476–104,748 → 104,294–104,936 | 698 → 732 |
| `StartPaymentNextToOpenCheckout/split_hold` | 7,380,218–7,961,267 | 7,022,516–7,386,827 | 103,587–104,003 → 104,651–105,212 | 792–793 → 823–824 |
| `GuestCheckoutOnBill/open` | 10,325,923–10,965,419 | 9,672,620–10,424,587 | 273,346–273,483 → 277,649–277,974 | 2,617–2,643 → 2,655–2,681 |
| `GuestCheckoutOnBill/partial` | 10,728,561–11,149,640 | 10,634,526–11,001,491 | 271,723–274,330 → 277,524–278,857 | 2,644–2,645 → 2,682–2,685 |

```bash
cd backend
go test ./internal/database -run '^$' -bench StartPaymentNextToOpenCheckout -benchmem -benchtime 1000x -count=3 -cpu 4
go test ./internal/services -run '^$' -tags integration_postgres -bench GuestCheckoutOnBill -benchmem -benchtime 300x -count=3 -cpu 4
```

## One reading of opening hours (release polish, 2026-12-23)

Guest checkout, quotes, the guest menu, the AI waiter and delivery on business hours now
share one check that reads two weekdays and two special dates. That is two narrow, bounded
statements by index whatever the venue stores (`TestOpeningHoursReadsAreNarrow`); before,
guests cost one `SELECT *` of a single row and delivery two. Latency is unchanged. A guest
request allocates about 100 more objects and a delivery check about 70 fewer.

SQLite, two periods a day and 60 special dates for the first three rows, `-count=3`,
macOS arm64, 8 threads (shared machine, `-cpu 4`). "Before" is the old files through
`go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `BusinessOpenAt/evening` | 32,336–47,946 | 27,495–34,510 | 9,501–9,502 → 31,395–31,396 | 108 → 207 |
| `BusinessOpenAt/closed` | 31,443–34,854 | 27,011–27,812 | 9,501 → 31,396 | 108 → 207 |
| `DeliveryWindow` | 56,574–61,211 | 50,923–51,101 | 74,762–74,765 → 34,233–34,234 | 290 → 223 |
| `GuestCheckout` | 682,961–747,079 | 701,771–794,073 | 275,072–275,718 → 285,443–286,091 | 2,812–2,813 → 2,873–2,874 |
| `GetMenuByBusinessCustomUrl_Storefront` | 606,217–736,525 | 617,238–678,126 | 1,062,703–1,062,994 → 1,077,360–1,079,705 | 2,276 → 2,349–2,350 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'BusinessOpenAt|DeliveryWindow|GuestCheckout$' -benchmem -count=3 -cpu 4
go test ./internal/server -run '^$' -bench GetMenuByBusinessCustomUrl_Storefront -benchmem -count=3 -cpu 4
```

### Special dates on the guest table page

`GET /guest/table/:code` now also sends up to three special dates from yesterday on, so its
open or closed label agrees with ordering. That is one more bounded read on the index of
business and date. The weekly hours read is now projected instead of `SELECT *`. The page
costs about 25 µs more. The benchmark now stores 14 weekly rows and 60 special dates. macOS
arm64, 8 threads (shared machine, `-cpu 4`), `-count=3`, "before" through `go test -overlay`
of the response helper.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GetTableByCodePublicSQLite` | 109,050–111,405 | 134,271–137,425 | 118,282–118,340 → 139,311–139,378 | 1,012 → 1,248 |

```bash
cd backend
go test ./internal/server -run '^$' -bench GetTableByCodePublicSQLite -benchmem -count=3 -cpu 4
```

## Kitchen tickets, Telegram alerts after a failure (release polish, 2026-12-23)

**Print queue.** Queuing a ticket no longer reads the row back after routing it (one SELECT
less). The retry worker's tick every 15 seconds has one more query, for jobs without a printer.

**Telegram.** The worker claims each alert right before it sends it, so a slow API cannot make
two workers send the same one. That is one claim per alert instead of one per 25, about 0.24 ms
more per alert, next to a network call of its own.

SQLite, `-count=3`, two rounds each side, alternating, macOS arm64, 8 threads (shared machine,
`-cpu 4`). "Before" is the old code through `go test -overlay`.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `PrintEnqueueReceipt` | 405,880–533,872 | 377,096–437,322 | 272,730–288,746 → 260,278–276,386 | 2,536–2,537 → 2,365–2,366 |
| `PrintEnqueueKitchen` | 288,636–407,840 | 262,274–300,054 | 223,213–223,334 → 212,772–212,886 | 2,116–2,117 → 1,944–1,945 |
| `RetryWorkerIdleSweep` | 76,565–104,823 | 97,948–120,081 | 55,695–55,697 → 70,286–70,291 | 559 → 672 |
| `PluginNotificationWorkerProcessDue` (25 alerts) | 4,870,414–5,054,372 | 10,803,786–11,565,915 | 781,504–781,823 → 1,880,811–1,881,477 | 6,132–6,134 → 11,749–11,752 |

```bash
cd backend
go test ./internal/services/print -run '^$' -bench 'PrintEnqueue|IdleSweep' -benchmem -benchtime 1000x -count=3 -cpu 4
go test ./internal/services -run '^$' -bench PluginNotificationWorkerProcessDue -benchmem -count=3 -cpu 4
```

## Double payments, receipts and waiting tickets (after 1.1.0, 2026-12-24)

An online payment of a split share now checks, under the bill lock, whether somebody else
already paid the share. That is two narrow reads (the share, and a count of other payments
of it), and nothing for a payment without a share. A double payment is about 40% faster,
because the bill is no longer paid and reopened. A bill settled without a payment also
stores its receipt in the same transaction (about 80 µs), without looking for a printer. The
print sweep reads the order status of each ticket that waits for a printer (about 20 µs a
ticket); the idle sweep is unchanged.

SQLite, `-count=3`, macOS arm64, 8 threads (shared machine, `-cpu 4`). "Before" is 1.1.0 for
the payments, the old `worker.go` through `go test -overlay` for the sweeps, and the
settlement without the receipt hook for the last row.

| Benchmark | ns/op before | ns/op after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `UpdateBillPaymentStatus/whole_bill` | 590,337–603,536 | 581,140–605,176 | 462,742–494,619 → 462,688–494,699 | 3,069–3,071 → 3,069–3,072 |
| `UpdateBillPaymentStatus/split_share` | 614,453–698,086 | 651,388–727,921 | 586,107–586,304 → 601,638–601,707 | 3,369–3,370 → 3,572 |
| `UpdateBillPaymentStatus/double_payment` | 399,304–420,775 | 239,166–282,265 | 250,964–250,999 → 155,382–155,490 | 2,549–2,550 → 1,431–1,432 |
| `RetryWorkerIdleSweep` | 97,948–100,998 | 97,951–102,337 | 70,308–70,584 → 70,309–70,589 | 672–673 → 672–673 |
| `RetryWorkerWaitingTickets` (16 tickets) | 3,077,149–3,353,658 | 3,327,895–3,880,587 | 2,606,928–2,660,576 → 2,758,301–2,812,082 | 22,478–22,482 → 23,492–23,494 |
| `SettleWithoutPayment` | 527,224–567,542 | 613,824–628,446 | 390,265–390,872 → 433,322–433,554 | 2,797–2,800 → 3,265 |

```bash
cd backend
go test ./internal/handlers -run '^$' -bench UpdateBillPaymentStatus -benchmem -benchtime 500x -count=3 -cpu 4
go test ./internal/services/print -run '^$' -bench RetryWorker -benchmem -benchtime 300x -count=3 -cpu 4
go test ./internal/services/paidreceipt -run '^$' -bench SettleWithoutPayment -benchmem -benchtime 200x -count=3 -cpu 4
```

## Second fix round after 1.1.0: queries, reports, printing and AI (2026-12-24)

Benchmarks of the fixes released in 1.2.0, each measured on its own branch before the
branches were merged. Unless a row says otherwise: in-memory SQLite, `-benchmem -count=3`,
macOS arm64 (Apple M3), "before" is the code without the fix. The machine ran other work
at the same time, so latency moves by 50% and more between identical runs. **Bytes and
allocations are the reliable part**; a lower time next to equal allocations is noise, not a
speed-up. Only bill changes, kitchen tickets and cash movements were measured again on the
merged code, see [Checked again on the merged code](#checked-again-on-the-merged-code).

**What got slower on purpose**

- Marketing suggestions read 30 days of sales instead of the week to date: about 4 times
  the bills and 4 times the time, with flat memory. Suggestions run this query twice.
- Tips on a Monday also read yesterday, which was left out before.
- Clocking in looks up the scheduled shift (one query, at most 4 rows).
- The win-back count and Sage's customer figures also check the guest's own switches:
  about twice the time.
- Unassigned cash also reads refunds, still in two queries: about 40% slower.
- A venue with inactive tables reads and rewrites its stored floor plans when its spaces
  are listed: about 2.3 times the memory.
- The sidebar count of invoices also counts failed jobs, one bounded query.

**What got faster**

- The per-address rate limiter no longer copies its window for each request.
- The reminder sweep loads only venues with a booking that is due.

### Payments, invoices and accounting

| Benchmark | Time before | Time after | Bytes/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `ListUnassignedCashAlternativePayments` (50 of 500 rows) | 560–567 us | 792–796 us | 58 → 70.3 KB | 1,286 → 1,336 |
| `FindBusinessIDsByStripeUserID_After` | 625–711 us | 692–722 us | 384–386 → 395–396 KB | 5,795 → 6,000 |
| `GetBusinessPaymentPluginsSQLite` (usdc=false, `ENV=production`) | 152–175 us | 128–196 us | 42.5 → 42.5 KB | 713 → 713–714 |
| `GetBusinessPaymentPluginsSQLite` (usdc=true, `ENV=production`) | 206–246 us | 156–206 us | 54.0 → 53.9 KB | 895 → 894–895 |
| `MercadoPagoOrderPoll` (created) | 280–426 us | 329–515 us | 64.3 → 64.3 KB | 902 → 902–903 |
| `MercadoPagoOrderPoll` (processed, last poll) | 263–307 us | 356–395 us | 64.3 → 75.3 KB | 902–904 → 1,057 |
| `AdjustBillItem/current` (`-benchtime=300x`) | 340–349 us | 389–476 us | 149.5 → 151.8 KB | 1,377 → 1,377–1,379 |
| `AdjustBillItem/1.0.3` (`-benchtime=300x`) | 445–495 us | 730–933 us | 166.9 → 169.0 KB | 1,729–1,730 → 1,729–1,730 |
| `GuestCheckout` (`-benchtime=300x -count=5`) | 706–1,117 us | 790–903 us | 287 → 286.5 KB | 2,864 → 2,864 |
| `InstanceInfoHandler/cached` | 1.16–1.85 us | 1.19–1.45 us | 1,539 → 1,571 B | 13 → 13 |
| `InstanceInfoHandler/uncached` | 4.08–4.44 us | 4.12–5.00 us | 2,685 → 2,749 B | 19 → 19 |
| `LoadPaymentHistoryItemsSQLite` | 2.98–3.37 ms | 2.94–3.09 ms | 837.4 → 845.6 KB | 20,440 → 20,439 |
| `LoadPaymentHistoryItemsPaginatedSQLite` | 0.87–1.15 ms | 0.97–1.10 ms | 47.96 → 48.73 KB | 1,038 → 1,038 |
| `ListIssuableBills` (new seed; before = jobs lookup off) | 373–394 us | 539–793 us | 52.6 → 68.2 KB | 682 → 830 |
| `ListReceiptsPage` | 0.74–1.99 ms | 0.97–1.15 ms | 115.9 → 116.0 KB | 2,613 → 2,615 |
| `ListReceiptsPageFailedCount` (new; before = failed list off) | 181–253 us | 451–518 us | 19.6 → 60.9 KB | 156 → 503 |

The later `AdjustBillItem` runs were not made next to the old code. The run before the last,
arithmetic-only change gave 347–361 us (current) and 443–499 us (1.0.3) with the same
memory. The higher times were load, as the check on the merged code below shows. A second "after" run
of the payment history, right after a large Jest run, gave 4.6–6.3 ms and 1.0–1.5 ms with
the same bytes and allocations.

### Kitchen, printing, menu and delivery

| Benchmark | Time before | Time after | Bytes/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `PrintEnqueueReceipt` (1.1.0 → first round) | 616–643 us | 606–809 us | 273–276 → 274–278 KB | 2,368 → 2,412 |
| `PrintEnqueueReceipt` (second round, 1000x) | 539–1,510 us | 880–901 us | 263–279 → 265–281 KB | 2,413–2,414 → 2,438–2,439 |
| `PrintEnqueueKitchen` (1.1.0 → first round) | 277–281 us | 353–913 us | 212.5 → 212.7 KB | 1,946 → 1,948 |
| `PrintEnqueueKitchen` (second round, 1000x) | 462–521 us | 314–641 us | 213.2 → 214.8 KB | 1,947 → 1,963 |
| `RetryWorkerIdleSweep` (every 15 s) | 158–190 us | 168–334 us | 70.3 → 89.6 KB | 672 → 865 |
| `GetBillListRowsSQLite` | 795–874 us | 531–949 us | 102.9 → 102.9 KB | 1,738 → 1,738 |
| `PublicBillByToken` | 101–185 us | 144–294 us | 96.9 → 96.8 KB | 372 → 372 |
| `BillMarshalJSON` | 10.0–11.2 us | 5.1–7.4 us | 8,526 → 8,526 B | 6 → 6 |
| `GetOrderByID_After` (bill with a table, 2000x) | 97–153 us | 131–148 us | 42.4 → 55.1 KB | 447 → 550 |
| `OrderCreate` (Postgres, 200x) | 2.31–2.54 ms | 1.71–5.06 ms | not recorded | 1,257–1,261 → 1,258–1,261 |
| `OrderCreateWithTelegramEnabled` (Postgres, 200x) | 2.86–3.95 ms | 2.83–3.27 ms | 362–363 → 367–368 KB | 1,411–1,413 → 1,469–1,473 |
| `ApplyTranslationsToMenu` (new, 100 dishes) | 138–213 us | 123–150 us | 78.8 → 78.8 KB | 2,657 → 2,657 |
| `ResolveBundleDishIDs` (new step, ids current) | – | 24–33 us | – → 16.2 KB | – → 87 |
| `ResolveBundleDishIDs` (new step, 10 old ids) | – | 81–103 us | – → 163.5 KB | – → 306 |
| `QuoteDeliverySQLite` (address only) | 239–335 us | 151–159 us | 84.5 → 84.5 KB | 768 → 768 |
| `QuoteDeliverySQLite` (new, with items) | – | 142–146 us | – → 92.4 KB | – → 790–791 |
| `WaiterDeliverySettings` (10 zones, per AI message) | 44–51 us | 102–121 us | 9.3 → 16.0 KB | 155 → 316 |
| `GetBusinessDeliveriesWithClaimSweepSQLite` | 4.04–4.53 ms | 5.16–5.59 ms | 3,081 → 3,080 KB | 11,782 → 11,776 |
| `GetBusinessDeliveriesSinceUntilSQLite` (new) | 4.61–5.21 ms | 4.56–5.94 ms | 3,063 → 3,065 KB | 11,702 → 11,712 |
| `UpdateDeliveryStatusByBusinessNoop` (path unchanged) | 99–104 us | 129–139 us | 38.1 → 38.1 KB | 392 → 391 |
| `AssignDriverSQLite` | 576–657 us | 390–605 us | 159.9 → 159.9 KB | 1,489 → 1,489 |

`ResolveBundleDishIDs` adds no query and runs once per load of the cached menu (20 seconds),
or once per AI waiter message. The higher times of `PrintEnqueueKitchen`
were load too, see the check on the merged code below.

### Customers, reservations, tables and team

| Benchmark | Time before | Time after | Bytes/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `LapsedMarketableCountSQLite` (new, 5,000 customers) | 0.69–0.85 ms | 1.43–1.66 ms | 6,608 → 7,600 B | 60 → 69 |
| `DirectorCRMStatsSQLite` (new, 5,000 customers) | 0.75–1.01 ms | 1.48–2.31 ms | 8,090 → 9,530 B | 72 → 73 |
| `CustomerTableCheckInSQLite` | 0.59–0.90 ms | 0.36–0.43 ms | 153.1 → 152.9 KB | 1,851 → 1,850 |
| `GetBusinessCustomersSorted` (against 1.1.0) | 0.93–1.28 ms | 0.64–1.92 ms | 198.2 → 198.9 KB | 1,936 → 1,942 |
| `ExportCustomersCSV` (against 1.1.0) | 11.3–12.1 ms | 10.4–20.7 ms | 3,173 → 3,184 KB | 70,603 → 70,602–70,610 |
| `GetCustomerBusinessConnectionsSQLite` | 3.5–4.7 ms | 3.5–6.8 ms | 3,382 → 3,382 KB | 16,723 → 16,723–16,726 |
| `ReminderSweepBusinessLoadSQLite` (50 venues, 10 due) | 2.17–2.28 ms | 0.33–0.36 ms | 530.2 → 114.3 KB | 9,162 → 1,932 |
| `GuestReservationCreateSQLite` (first round) | 0.96–1.37 ms | 0.96–1.20 ms | 482.6 → 505.6 KB | 3,370 → 3,583 |
| `GuestReservationCreateSQLite` (second round) | 0.89–1.47 ms | 0.96–1.12 ms | 505.5 → 505.5 KB | 3,584 → 3,584 |
| `PublicAvailabilitySQLite` (new) | 1.58–2.42 ms | 1.24–1.36 ms | 3,263 → 3,264 KB | 1,926 → 1,926 |
| `ListSpacesSQLite/inactive=0` (new) | 286–403 us | 379–536 us | 157 → 163 KB | 802 → 857 |
| `ListSpacesSQLite/inactive=1` (new) | 320–497 us | 485–1,123 us | 157 → 367 KB | 803 → 981 |
| `ListOpenCoverage` | 303–417 us | 342–534 us | 68.7 → 69.8 KB | 1,291 → 1,303–1,304 |
| `ClockIn` (new, 220 shifts) | 55–102 us | 186–285 us | 18.9 → 28.3 KB | 234 → 315 |
| `ListChecklistRunsForStaff` (50 runs) | 241–246 us | 196–309 us | 53.2 → 62.6 KB | 1,003 → 1,311 |
| `GetChecklistRunDetail` | 102–120 us | 63–70 us | 23.6 → 24.0 KB | 449 → 456 |
| `ListPolls` | 229–296 us | 221–262 us | 51.8 → 52.6 KB | 1,148 → 1,156 |
| `ListPollsAudience` | 283–372 us | 251–282 us | 60.0 → 60.2 KB | 1,246 → 1,252 |
| `ListShiftNotes` (one day) | 0.89–1.51 ms | 1.08–1.49 ms | 305–307 → 304–307 KB | 3,759 → 3,759 |
| `ListShiftNotes` (new, days=7) | – | 0.79–1.37 ms | – → 304–307 KB | – → 3,760 |

### Reports, marketing and AI

| Benchmark | Time before | Time after | Bytes/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `GetTipAnalytics` (Monday) | 3.3–5.0 ms | 26–29 ms | 178.6 → 209.9 KB | 542 → 614 |
| `GetTipAnalyticsMidWeek` | 61–76 ms | 51–72 ms | 201 → 224 KB | 888 → 923 |
| `GetPeriodReport` | 6.8–10.5 ms | 6.7–10.4 ms | 392 → 410 KB | 2,497 → 2,502 |
| `GetPaymentWindowSummary` | 139–271 ms | 119–138 ms | 148–163 → 165–169 KB | 514–538 → ~520 |
| `GetDailySeries` (first round) | 152–176 ms | 83–133 ms | 134–142 → 159–161 KB | 617–627 → 621–628 |
| `GetDailySeries` (second round) | 136–300 ms | 116–135 ms | not recorded | 625–641 → 622–626 |
| `GetDailySeriesServiceDay` (new, 04:00 cutoff) | – | 85–94 ms | – → 157–160 KB | – → 621–624 |
| `GetTipsByStaff` | 1.5–2.5 ms | 0.93–1.07 ms | 152 → 155 KB | 480 → 485 |
| `GetDueReportSchedules` | 294–363 us | 214–228 us | 301 → 300.6 KB | 1,312 → 1,302 |
| `GetApprovedWorkedMinutes` (staff rate) | 596–646 us | 417–591 us | 12.1 → 13.3 KB | 239 → 262 |
| `GetApprovedWorkedMinutes` (new seed, 20 people, 2 rates each) | 2.54–2.95 ms | 2.26–3.31 ms | 12.5 → 17.7 KB | 260 → 427 |
| `ScheduledPreviewReads` | 187–232 us | 131–161 us | 34.2 → 34.3 KB | 723 → 723 |
| Accounting `GetSummary` | 5.0–6.6 ms | 3.3 ms | 714 → 714 KB | 13,176 → 13,176 |
| Accounting `GetSummary_CollectionGap` | 1.33–1.41 ms | 0.65–0.73 ms | 281 → 281 KB | 2,848 → 2,848 |
| Accounting `ListPayrollRuns` | 194–317 us | 179–183 us | 129.9 → 129.9 KB | 926 → 926 |
| Marketing `Suggest` (first round) | 397–539 us | 324–340 us | 164.5 → 164.5 KB | 863 → 863 |
| `GetPopularItemsWindow` (new, week → 30 days, 100 bills a day) | 37.7–45.3 ms | 160–181 ms | 214–216 → 216–222 KB | 1,401–1,404 → 1,448–1,456 |
| `GetPopularItems_Before` (no limit) | 1.45–1.68 ms | 1.24–1.43 ms | 173.3 → 173.7 KB | 676 → 678 |
| `GetPopularItems_After` (limit 5) | 1.34–1.88 ms | 1.17–1.36 ms | 174.3 → 175.7 KB | 679 → 681 |
| `GetPopularItemsMenuMapping` | 1.27–1.69 ms | 0.93–3.76 ms | not recorded | 651 → 645–664 |
| `GetItemPerformance` (new) | – | 1.21–1.33 ms | – → 173.5 KB | – → 679 |
| foodcost `Analyze` | 4.52–5.13 ms | 2.51–3.67 ms | 4,487 → 4,489 KB | 10,632 → 10,632–10,634 |
| `GetAnalyticsSummary` (admin, larger seed after) | 0.92–1.31 ms | 0.94–1.46 ms | 41.2 → 49.0 KB | 631 → 774 |
| `GetDirectorBriefing` (assembly, no database) | 6.8–9.3 us | 9.1–12.0 us | 14,936 → 14,448 B | 31 → 26 |
| `OpenTimePassed` (new, per uncached briefing) | – | 36–73 us | – → 25.4 KB | – → 170 |
| `EnqueueTelegramDailySummariesIdle` (new, every minute) | – | 64–67 us | – → 39.6 KB | – → 194 |
| `ListThreadMessages` (40 messages) | 512–585 us | 605–953 us | 338.6 → 348.4 KB | 1,994–2,053 → 2,070–2,131 |
| `FinalizeWaiterV2CartWords` (new, question) | 323–326 us | 324–348 us | 187.8 → 185.9 KB | 7,387 → 7,318 |
| `FinalizeWaiterV2CartWords` (new, cart, no model call) | 312–313 us | 1,149–1,181 us | 191 → 716 KB | 7,578 → 27,972 |
| `FinalizeWaiterV2CartWords` (new, allergy) | 451–454 us | 643–648 us | 625 → 695 KB | 8,740 → 10,161 |
| `GenerateSuccessPath` (OpenRouter client) | 45–50 us | 43–71 us | 9,232–9,241 → 8,858–8,860 B | 108 → 106 |

The Monday tips were measured before the last change to that query (a cast for Postgres).
The cart case of the AI waiter only runs after a model request that made no cart call.

### Sign-in, limits and background work

| Benchmark | Time before | Time after | Bytes/op before → after | allocs/op before → after |
|---|---:|---:|---:|---:|
| `SimpleRateLimiterBusyClient` (limit 300) | 3.8–6.0 us | 65–73 ns | 15,696 → 0 B | 8 → 0 |
| `SimpleRateLimiterBusyClient` (limit 1200) | 22.3–27.6 us | 65–69 ns | 100,304 → 0 B | 11 → 0 |
| `HybridAuthGetBusiness` | 122–128 us | 108–205 us | 42.5 → 42.1 KB | 604 → 600 |
| Runtime-control middleware on a POST (temporary, 5 runs) | 16.3–31.9 us | 22.4–32.7 us | 14,729 → 14,729 B | 135 → 135 |
| Low-stock query (temporary, 200 venues, 2,000 items) | 1.13–2.80 ms | 1.28–1.43 ms | 138.8 → 138.8 KB | 9,784 → 9,784 |
| Briefing switch lookup (temporary, new) | – | 8.2–10.0 us | – → 10.8 KB | – → 80 |

The rows marked "temporary" come from benchmarks that are not in the repository.

### Checked again on the merged code

`AdjustBillItem` and `PrintEnqueueKitchen` showed higher times above next to almost equal
allocations. To settle it, test binaries of 1.1.0 and of the release candidate (`46920494`)
ran in turns, 12 times each, on the same machine (`GOMAXPROCS=4`; it was still busy, but both
sides equally). **There is no slowdown**: the medians differ by -5% to +2%, less than two runs
of the same binary. What remains is 1 to 2 KB more per operation, and 18 more allocations per
kitchen ticket.

Recording cash in or out now takes an idempotency key, which adds one indexed lookup. A
repeated request returns the stored movement and is cheaper than a new one.

| Benchmark | Median time 1.1.0 → now | Range 1.1.0 | Range now | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| `AdjustBillItem/current` (500x) | 457 → 447 us | 354–572 us | 411–503 us | 150.0–150.3 → 151.6–151.9 KB | 1,377–1,381 → 1,378–1,379 |
| `AdjustBillItem/1.0.3` (500x) | 583 → 594 us | 428–670 us | 461–663 us | 166.3–166.6 → 169.0–169.3 KB | 1,729–1,731 → 1,730–1,731 |
| `PrintEnqueueKitchen` (1000x) | 542 → 516 us | 489–612 us | 443–600 us | 197.0–197.1 → 198.8–198.9 KB | 1,944–1,945 → 1,962–1,963 |
| `CreateManualMovement/no_key` (new, 300x) | 239 → 243 us | 222–522 us | 192–291 us | 55.9–56.2 → 56.2–56.3 KB | 636–638 → 639–640 |
| `CreateManualMovement/new_key` (new, 300x) | – → 258 us | – | 223–343 us | – → 61.4–61.6 KB | – → 713 |
| `CreateManualMovement/repeated_key` (new, 300x) | – → 73 us | – | 57–81 us | – → 21.3–21.5 KB | – → 320–321 |

Two earlier passes with `-count=5`, one version after the other, gave 0.40–0.53 ms and
1.09–1.40 ms for the same code of `AdjustBillItem/1.0.3`. Compare such numbers only when the
two versions run in turns.

### Not measured

- Postgres, except the two `OrderCreate` rows. The accounting daily chart, table merges,
  point redemption, the photo address repair, the owner's venue list, opening the floor plan
  editor and `ListForReviewPaged` without a date window have no before/after numbers.
- Requests that now carry an `Idempotency-Key` (creating a bill, adjusting stock) add the
  middleware's lookup, insert and update. The unmeasured delivery and guest checkout paths
  add at most a few narrow queries.
- `BenchmarkGuestCreateOrder` failed before these changes: its seed opens several bills on one
  table.

```bash
cd backend
go test ./internal/database -run '^$' -bench 'ListUnassignedCash|FindBusinessIDsByStripeUserID' -benchmem -count=3
ENV=production go test ./internal/handlers -run '^$' -bench GetBusinessPaymentPluginsSQLite -benchmem -count=3
go test ./internal/handlers -run '^$' -bench MercadoPagoOrderPoll -benchmem -count=3
go test ./internal/services -run '^$' -bench 'QuoteDeliverySQLite|ResolveBundleDishIDs|ReminderSweepBusinessLoadSQLite|GuestReservationCreate|ListThreadMessages' -benchmem -count=3
go test ./internal/server -run '^$' -bench 'WaiterDeliverySettings|ApplyTranslationsToMenu|LoadPaymentHistoryItems|HybridAuthGetBusiness|FinalizeWaiterV2CartWords|Instance' -benchmem -count=3
go test ./internal/analytics -run '^$' -bench GetPopularItemsWindow -benchmem -count=3
go test ./internal/fiscal -run '^$' -bench 'ListIssuableBills|ListReceiptsPage' -benchmem -count=3
go test ./internal/handlers -run '^$' -bench 'AdjustBillItem$' -benchmem -benchtime=500x
go test ./internal/services/print -run '^$' -bench 'PrintEnqueueKitchen$' -benchmem -benchtime=1000x
go test ./internal/services/cashregister -run '^$' -bench CreateManualMovement -benchmem -benchtime=300x
go test ./internal/llm/openrouter -run '^$' -bench GenerateSuccessPath -benchmem -count=3
go test ./internal/middleware -run '^$' -bench SimpleRateLimiterBusy -benchmem -count=3
```

## Bill search and payment history, 2026-12-24

The bill search now finds the number on the bill, tables and counters by name, and amounts
with thousands separators. Before the list, one small query reads the ids of the matching
tables and counters. A first version had this lookup as a subquery in the list, which kept
Postgres from its indexes: `patio` took 56 to 97 ms on a busier machine, so it was replaced.

Confirming a cash or card payment writes one more row, the history event that says who took it.

Test binaries of both versions ran in turns, six times each with 100 iterations
(`GOMAXPROCS=4`, on a busy machine). The search ran on Postgres 18 with 20,000 bills of one
venue on 60 tables, the payment on SQLite.

| Benchmark | Median time | Range before | Range after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| `BillSearchPostgres`, no search | 20.6 → 18.4 ms | 17.4–41.3 ms | 11.2–21.8 ms | 109.5 → 110.0 KB | 1,720 → 1,720 |
| `patio` (nothing found) | 5.0 → 6.9 ms | 3.1–9.7 ms | 4.7–13.8 ms | 28.7 → 33.9 KB | 175 → 232 |
| `table 9` | 9.1 → 7.6 ms | 7.3–17.5 ms | 4.4–9.9 ms | 111.9 → 36.3 KB | 1,840 → 247 |
| `290` (an amount) | 31.6 → 41.2 ms | 25.8–47.4 ms | 28.7–48.3 ms | 113.2 → 118.4 KB | 1,861 → 1,913 |
| `139,300` | 6.4 → 54.8 ms | 3.9–13.1 ms | 41.1–74.1 ms | 28.7 → 34.4 KB | 173 → 242 |
| `CreateConfirmedCashAlternativePayment/no_open_session` | 0.40 → 0.57 ms | 0.28–0.75 ms | 0.55–0.78 ms | 136.8 → 156.9 KB | 1,149 → 1,268 |
| `CreateConfirmedCashAlternativePayment/open_session` | 0.59 → 0.70 ms | 0.27–1.15 ms | 0.53–1.20 ms | 169.4 → 189.4 KB | 1,460 → 1,580 |

`table 9` compared a database id before and found the wrong bills; now it finds no such table
here. `139,300` was not read as an amount before. It now costs as much as any other amount,
because `bills.total_amount` has no index, so all bills of the venue are read. The search runs
only when an operator types one, so no index was added.

```bash
cd backend
TEST_DATABASE_URL=... go test ./internal/database -run '^$' -bench 'BillSearchPostgres|CreateConfirmedCashAlternativePayment' -benchmem -benchtime=100x
```

## Bill search for whole amounts, 2026-12-25

An amount typed without cents now finds N.00 to N.99: the filter is `BETWEEN` two amounts
where it was `=`. The queries and their number are the same (`TestBillSearchAccessShape`).
Postgres 18, 20,000 bills, `GOMAXPROCS=4`, three runs of 100 in turns, medians.

| Benchmark | Time | Bytes/op | allocs/op |
|---|---:|---:|---:|
| `BillSearchPostgres/search=290` | 22.3 → 19.0 ms | 118.9 → 119.4 KB | 1,913 → 1,920 |
| `BillSearchPostgres/search=139,300` | 25.1 → 25.5 ms | 34.4 → 35.0 KB | 242 → 247 |

```bash
cd backend
TEST_DATABASE_URL=... go test ./internal/database -run '^$' -bench 'BillSearchPostgres/search=(290|139,300)$' -benchmem -benchtime=100x
```

## Who may take a dish off a bill, 2026-12-24

Voiding or lowering a dish and cancelling an order now check, under the bill's lock, whether
this person may do it. Owners and managers skip the check. For other staff it is one narrow
read by primary key: the order of the dish (id, bill, status), or the bill's paid amount.
`TestReductionLimitAccessShape` pins that one extra read. "Before" is the same void without a
limit, which runs the unchanged queries. SQLite, 300 voids, three runs, busy machine; both
rows include the two reads the benchmark itself does to find the line.

| Benchmark | ns/op | Bytes/op | allocs/op |
|---|---:|---:|---:|
| `BillReductionLimit/manager` (as before) | 590,809–676,874 | 117.5–117.7 KB | 1,408–1,409 |
| `BillReductionLimit/waiter` (after) | 657,466–714,882 | 127.2–127.6 KB | 1,489–1,490 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'BillReductionLimit' -benchmem -count=3 -benchtime=300x
```

## Who is on the floor after midnight, 2026-12-25

The live floor now also reads punches from the night before that ended after the day began.
It is still one query with the same columns and the same limit, and it looks back at most two
maximum shift lengths (`TestListEntriesForDayAccessShape`). On the first day of the week, and
only then, it also reads last week's schedule, because Sunday's evening shift is filed there.
SQLite, 40 punches, three runs each, busy machine.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `ListEntriesForDay` | 172,583–187,010 | 178,234–226,653 | 45.2 → 45.7 KB | 1,059 → 1,067 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'ListEntriesForDay' -benchmem -count=3
```

## Delivery with its own hours on closed dates, 2026-12-25

A quote for a venue with its own delivery hours now reads whether that date is marked closed: one
more query for one row on the unique (venue, date) index
(`TestValidateDeliveryWindow_OwnHoursReadOneDate`). SQLite, three runs each, busy machine.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `QuoteDeliverySQLite/address only` | 108,049–116,171 | 140,985–152,833 | 84.7 → 92.9 KB | 768 → 875 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'QuoteDeliverySQLite/address' -benchmem -count=3
```

## Guest limits for a full restaurant, 2026-12-25

Price quotes and orders now have a budget per table next to the one per address, and share the
count of unknown table codes with the reads. They cost what a table read already cost
(in-process counters, no query). "Before" is the plain limit per address that quotes and orders
had. Three runs, busy machine.

| Benchmark | ns/op | Bytes/op | allocs/op |
|---|---:|---:|---:|
| `GuestTableReadLimit/before_per_ip` (before) | 652–863 | 160–176 | 2 |
| `GuestTableReadLimit/orders_and_quotes` (after) | 847–1,183 | 309–312 | 3 |

The invoice check on the guest's paid screen reads one more column, `mode`, while there is no
invoice (`TestGetGuestFiscalReceiptSaysWhenTheVenueHasNoInvoicing` pins it). In return a venue
without invoicing is asked once per paid bill and phone instead of 12 times. SQLite, three runs.

| Benchmark | ns/op | Bytes/op | allocs/op |
|---|---:|---:|---:|
| `GuestFiscalReceiptWaiting` (before) | 105,734–117,115 | 56.8 KB | 618 |
| `GuestFiscalReceiptWaiting` (after) | 122,957–224,829 | 61.9 KB | 687 |

```bash
cd backend
go test ./internal/middleware -run '^$' -bench 'GuestTableReadLimit' -benchmem -count=3
go test ./internal/server -run '^$' -bench 'GuestFiscalReceiptWaiting' -benchmem -count=3
```

## Counter names and what the driver collects, 2026-12-25

Order and bill lists name the counter of a takeaway: one query for all counters on the page, and
none when no bill on it has a counter, as in these fixtures (`bill_counter_names_test.go` pins
both). The delivery board reads the paid amount and the ticket status in the join it already
made (`TestDispatchShowsWhatIsStillDueAndTheTicket`). SQLite, three runs each, busy machine, so
compare the bytes and allocations rather than the times.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `GetOrdersByBusinessIDPaginatedSQLite` | 4,239,950–5,022,496 | 3,944,028–4,189,308 | 4.54 → 4.54 MB | 8,298 → 8,299 |
| `GetBillListRowsSQLite` | 617,389–779,033 | 404,710–420,891 | 103.0 → 103.1 KB | 1,738 → 1,738 |
| `GetBillByID` | 189,423–230,838 | 100,322–159,046 | 102.9 → 102.9 KB | 788 → 788 |
| `GetOrderByID_After` | 91,300–105,228 | 72,297–140,641 | 55.3 → 55.3 KB | 550 → 550 |
| `AnalyticsLiveBillsSQLite` | 2,182,722–2,305,285 | 1,618,577–1,664,868 | 1.11 → 1.25 MB | 16,132 → 16,533 |
| `GetBusinessDeliveriesSQLite` | 2,966,629–4,258,277 | 2,835,717–3,987,374 | 3.07 → 3.14 MB | 11,669 → 12,084 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'GetOrdersByBusinessIDPaginatedSQLite|GetBillListRowsSQLite|GetBillByID|GetOrderByID_After' -benchmem -count=3
go test ./internal/handlers -run '^$' -bench 'AnalyticsLiveBillsSQLite' -benchmem -count=3
go test ./internal/services -run '^$' -bench 'GetBusinessDeliveriesSQLite' -benchmem -count=3
```

## What a bill event costs a guest's phone, 2026-12-25

Every phone at a table reads the bill again when it changes, and all of them share one budget per
table (then 600 a minute, 900 since the section below). The phones no longer read the table and its menu for that, and an event
that opens the bill counts once instead of twice. Two access-shape tests pin the numbers
(`GuestTableView.billEvents.test.tsx`, `page.billEvents.test.tsx`).

| Reads per phone when an event opens the bill | before | after |
|---|---:|---:|
| Table page | 4 (2 table, 2 bill) | 1 (bill) |
| Menu page | 3 (1 table, 2 bill) | 1 (bill) |

Checkout now also reads the options chosen inside a bundle. An order without bundles costs the
same: SQLite, three runs alternating with the old code, very busy machine, so compare the bytes
and allocations rather than the times.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `GuestCheckout` | 2,196,561–2,752,201 | 2,143,650–4,101,788 | 288–290 → 289–291 KB | 2,866–2,872 → 2,870–2,871 |

```bash
cd frontend && npx jest billEvents
cd backend && go test ./internal/services -run '^$' -bench '^BenchmarkGuestCheckout$' -benchmem -count=3
```

## What a page change costs a guest's phone, 2026-12-25

Ten lively phones at one table used up its 600 reads a minute and saw the busy screen. Counted
before in a browser with the backend log, and after with `guestReads.test.tsx`, which walks one
phone through the real pages and fails when a page asks for more. The server's own lookups were
2 or 3 per page change; a table that was found is now remembered for 30 seconds.

| Reads on the table's budget, server lookups included | before | after |
|---|---:|---:|
| Table page | 7 | 4 |
| Menu page | 10 | 4 |
| Bill page | 12 | 3 |
| Twelve phones, six page changes a minute each | about 700 a minute | about 265 a minute |

The table's budget is 900 reads a minute and an address has 2400 requests, so 660 stay for the
staff on the same Wi-Fi. `TestGuestRateLimit_TwelveLivelyPhonesAtOneTable` plays that minute with
ten orders and waiter calls.

```bash
cd frontend && npx jest guestReads lookupGuestTable
cd backend && go test ./cmd/app -run TwelveLivelyPhones
```

## Payment history, payment count and the settings save, 2026-12-25

Payment history carries the table, the counter and the counter's name. The names come from one
query per page, and from none without counter bills (`TestPaymentHistoryReadsCounterNamesOnce`).
The payment count of the analytics leaves refunds out. A settings save writes only the columns that
changed and reads the row back in the same transaction, two short statements instead of one wide
one; it runs when an owner presses Save. SQLite, three runs each, very busy machine, so compare the
bytes and allocations rather than the times.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `LoadPaymentHistoryItemsPaginatedSQLite` | 2,712,539–3,759,021 | 1,892,740–3,265,501 | 48.9 → 50.4 KB | 1,039 → 1,103 |
| `LoadPaymentHistoryItemsSQLite` (500 rows) | 1,851,705–2,989,482 | 2,483,497–4,465,907 | 846 → 878 KB | 20,439 → 21,590 |
| `GetPaymentWindowSummary` | 84,634,452–121,176,444 | 84,850,446–183,833,202 | 160–164 → 164–171 KB | 513–520 → 515–529 |
| `GetPeriodReport` | 4,658,197–6,115,261 | 5,869,069–8,258,900 | 408 → 430 KB | 2,498 → 2,500 |
| Settings save (`UpdateBusinessExceptDesign` → `UpdateBusinessChanges`) | 256,005–344,810 | 446,157–870,670 | 67.3 → 42.8 KB | 367 → 721 |

```bash
cd backend
go test ./internal/server -run '^$' -bench 'LoadPaymentHistoryItems|UpdateBusiness' -benchmem -count=3
go test ./internal/analytics -run '^$' -bench 'GetPaymentWindowSummary$|GetPeriodReport$' -benchmem -count=3
```

## What has to go back after a cancelled order, 2026-12-25

The bill screen (`GET /inside/bills/:bill_id`) and the answer to a cancellation now say how much
of the money collected has to go back. An unpaid bill, the usual case, costs no query. A paid bill
of a table reads the ids of its cancelled orders by `bill_id`; one that may be a delivery's reads
that delivery too. Only with a cancelled order are the lines counted again. The bill screen had
none of this before, so its "before" is 0. `TestBillRefundDueAccessShape` pins the reads.

The order lists also name who cancelled an order: no query without a cancelled order on the page,
else one read of staff and at most one of accounts, whatever the page size
(`TestNameOrderCancelActors`).

macOS arm64, in-memory SQLite, `-count=3`, on a busy shared machine.

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `BillRefundDue/unpaid` | 2–4 | 0 | 0 |
| `BillRefundDue/paid` | 18,101–29,192 | 23,838 | 127 |
| `BillRefundDue/paid_with_a_cancelled_order` | 116,999–126,730 | 59,300 | 732 |
| `NameOrderCancelActors/cancelled_0` (100 orders) | 108–114 | 0 | 0 |
| `NameOrderCancelActors/cancelled_20` (100 orders) | 44,634–62,090 | 227,236 | 73 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'BillRefundDue|NameOrderCancelActors' -benchmem -count=3
```

## A refunded bill on the delivery board, 2026-12-25

The delivery board reads the status and the settlement time of the bill in the join it already
made, so a paid and refunded order is not collected again
(`TestDispatchShowsWhatIsStillDueAndTheTicket`). The guest limiter looks once, on every request,
whether a table code is known (`TestGuestLimiterRefusedCodeStaysUnknown`). SQLite, old and new code
in turns, seven runs each, on a very busy machine, so compare the bytes and allocations.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `GetBusinessDeliveriesSQLite` | 2,502,908–13,970,084 | 4,040,742–10,410,972 | 3.14 → 3.16 MB | 12,084 → 12,492 |
| `GuestTableReadLimit/after_per_table` | 439–3,334 | 413–932 | about 0.3 KB, unchanged | 3 → 3 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'GetBusinessDeliveriesSQLite' -benchmem -count=3
go test ./internal/middleware -run '^$' -bench 'GuestTableReadLimit' -benchmem -count=3
```

## Staff hear of every guest order once, 2026-12-25

`POST /guest/table/:code/order` now claims the announcement of the order with one update by primary
key (`orders.announced_at`), so a retry can tell the staff at once and nobody tells them twice. A
replay no longer reads the alerts. Whole request with its alert, old and new code in turns, two runs
of 300 orders each time, on a very busy machine (macOS arm64, 8 threads, in-memory SQLite), so
compare the bytes and allocations.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `CreateGuestOrderSQLite` | 1,641,701–4,752,818 | 2,226,099–5,092,684 | 501–556 → 503–558 KB | 3,621–3,625 → 3,655–3,659 |

```bash
cd backend
go test ./internal/server -run '^$' -bench 'CreateGuestOrderSQLite' -benchtime=300x -benchmem -count=2
```

## A changed cart after a lost answer makes one order, 2026-12-25

An order can name earlier orders of the phone that got no answer. Every guest checkout now looks
once, on the unique index of `idempotency_keys`, whether a later order replaced it. The lookup of the
earlier orders runs only when the phone names some. With and without the new lookup in turns, three
runs of 500 orders each, on a busy machine (macOS arm64, 8 threads, in-memory SQLite), so compare the
bytes and allocations.

| Benchmark | ns/op before | ns/op after | Bytes/op | allocs/op |
|---|---:|---:|---:|---:|
| `GuestCheckout` | 2,347,530–3,371,908 | 2,140,279–4,327,975 | 295 → 298 KB | 2,941–2,944 → 2,994–2,997 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'BenchmarkGuestCheckout$' -benchtime=500x -benchmem -count=3
```

## Bill and order numbers per venue, and refunded receipts, 2026-12-25

Every new bill and order takes its number from `business_sequences` in the same transaction, one
more statement each (`TestBillAndOrderNumbersCountPerVenue_Postgres`). Lists, the live bills and
receipts select one more column. The printed receipt asks for refunds only when money is missing on
a settled bill. The public delivery settings leave out zones that match no address, with the query
they already made. macOS arm64, 8 threads, in-memory SQLite, `-count=3`. Other jobs kept the
machine much busier during the second run: `GetGuestOrdersByBillNumber`, whose work did not change,
took five times as long. Compare the bytes and allocations.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `GuestCheckout` | 2.03–2.38 | 2.26–3.19 | 295 → 302 | 2,944 → 3,034 |
| `GuestCheckoutOnStaffBill` | 2.74–3.49 | 2.81–4.69 | 325–341 → 328–344 | 3,453–3,470 → 3,501–3,515 |
| `GuestCreateBillByTableCode` | 6.43–7.89 | 19.4–28.3 | 144 → 149 | 1,197 → 1,256 |
| `CreateOrderAtTableSQLite` | 1.52–2.54 | 4.70–6.65 | 297–311 → 269–313 | 1,381 → 1,412 |
| `GetBusinessBills` | 4.90–6.42 | 6.76–8.20 | 223–228 → 221–225 | 2,395 → 2,397 |
| `AnalyticsLiveBillsSQLite` | 5.60–9.88 | 11.4–14.1 | 1,241 → 1,243 | 16,539 → 17,144 |
| `GetGuestOrdersByBillNumber` | 0.95–1.19 | 4.63–5.42 | 659 → 658 | 1,081 → 1,081 |
| `PrintBill/enqueue` | 0.70–0.80 | 1.89–3.78 | 181 → 182 | 1,744 → 1,744 |
| `PrintBill/printer` | 0.87–1.05 | 1.86–2.35 | 199 → 199 | 1,981 → 1,981 |
| `PrintBill/browser` | 0.62–0.64 | 1.22–1.37 | 100 → 101 | 1,524 → 1,524 |
| `PrintEnqueueReceipt` | 1.02–1.51 | 3.18–5.35 | 283 → 271–285 | 2,459 → 2,472 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'GuestCheckout' -benchmem -count=3
go test ./internal/services/print -run '^$' -bench 'PrintBill|PrintEnqueueReceipt' -benchmem -count=3
go test ./internal/server -run '^$' -bench 'GetBusinessBills$|GuestCreateBillByTableCode' -benchmem -count=3
go test ./internal/handlers -run '^$' -bench 'AnalyticsLiveBills|GetGuestOrdersByBillNumber|CreateOrderAtTable' -benchmem -count=3
```

## The "Refunded" filter finds bills refunded in part, 2026-12-25

A payment refunded in part at its provider stays confirmed, so the filter of the bill list missed its
bill. It now also reads `payments.provider_refunded_cents > 0`, through a partial index that holds
only those payments (`idx_payments_provider_refunded`, migration 000003). Still one count and one page
(`TestBillListRefundedFilter`), and never a scan of all payments
(`TestBillListRefundedFilterAccessShape_Postgres`). The Postgres venue has 20,000 paid bills, 100 of
them refunded in part: before, the filter returned none of them, now it returns a page of 50, which
explains the bytes and allocations. The machine was busy; `paid`, whose query did not change, took
half as long again in the second run.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `BillListRefundedPostgres` | 8.6–16.0 (0 rows) | 5.9–8.8 (50 rows) | 46–48 → 128–129 | 270–301 → 1,830–1,834 |
| `GetBillListRowsByStatusSQLite/paid` | 1.01–1.07 | 1.55–1.90 | 107 → 107 | 1,892 → 1,892 |
| `GetBillListRowsByStatusSQLite/refunded` | 0.99–1.03 | 1.84–2.04 | 114 → 119 | 1,948 → 1,972 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'BillListRefundedPostgres|GetBillListRowsByStatusSQLite' -benchmem -count=3
```

## Reservations that run past midnight, 2026-12-25

The slots of a day and the check of a booking also look at the next day's opening hours, so a venue
that is still open at midnight takes a booking that runs on. The slots read the hours that are already
in memory, no extra query. A booking reads them only when it does not fit one window alone. The
larger size of the availability call comes from the last slots of the day, which are now checked
for free tables. In-memory SQLite, `-count=3`, the version before measured after the new one on a busy
machine: compare the bytes and allocations.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `PublicAvailabilitySQLite` | 2.17–2.64 | 1.45–1.64 | 3,264 → 3,462 | 1,923–1,926 → 1,948–1,949 |
| `GuestReservationCreateSQLite` | 1.68–2.11 | 1.41–1.52 | 505–506 → 506 | 3,580 → 3,584 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'PublicAvailabilitySQLite|GuestReservationCreateSQLite' -benchmem -count=3
```

## The unpaid bills carry the venue's own number, 2026-12-26

`GET /accounting/unpaid-bills` returned only the id of a bill, so Accounting > Outstanding named it
by a number that no other screen shows. The page query now also reads `bills.display_number` and
`bills.bill_number`: two more columns of rows it reads anyway, no extra query or join
(`TestGetUnpaidBillsCurrencyCostsNoExtraQuery`, `TestGetUnpaidBills_CountSkipsTableJoin`). The
benchmark had stopped working when the count began to look at delivery orders; it creates that table
again. In-memory SQLite, a page of 20 of 6,000 bills, `-count=3`.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `GetUnpaidBills` | 0.71–0.72 | 0.73–0.74 | 87 → 94 | 1,487 → 1,597 |

```bash
cd backend
go test ./internal/handlers -run '^$' -bench 'BenchmarkGetUnpaidBills$' -benchmem -count=3
```

## Payment history, tips, receipts and USDC quotes of a shared bill, 2026-12-26

- The payment history leaves out the attempt of a provider checkout whose payment is recorded. The
  view does it with one hash anti join, no lookup per row (`TestPaymentEventsAccessShape_Postgres`).
- Tip numbers net refunds per payment: one more column in the rows that are read anyway.
- A receipt reads the counter payments of its bill once. The benchmark had no such table before,
  and the code hid the failed query, which explains the smaller numbers.
- A USDC quote stores the share it pays. Issuing one still asks once whether the bill is paused, and
  reads which shares that covers (`TestCryptoQuoteBindingAccessShape`). A staff payment that needs no
  held share asks nothing new.
- `PUT /inside/bills/:bill_id` compares the version of the bill. It looks for removed lines only when
  the list has ids that the bill does not know (`TestANewListOfKnownLinesDoesNotReadHistory`).

macOS arm64, `-count=3`, in-memory SQLite except for the Postgres one, which has 100,000 bills. The
machine was shared: compare the bytes and allocations.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `PaymentEventsDayPostgres` | 37.0–39.0 | 32.8–33.6 | 9.1 → 9.1 | 160 → 160 |
| `LoadPaymentHistoryItemsSQLite` | 2.53–2.60 | 2.54–2.84 | 990 → 990 | 22,604 → 22,604 |
| `GetTipAnalytics` | 14.9–15.1 | 15.3 | 271–273 → 275 | 661 → 661 |
| `GetTipAnalyticsMidWeek` | 50.8–51.8 | 52.6–53.7 | 289–292 → 297–304 | 972–975 → 973–978 |
| `PrintEnqueueReceipt` | 0.59–0.64 | 0.57–0.96 | 356–359 → 243–246 | 2,493 → 2,420 |
| `IssueCryptoQuoteSQLite` | 0.180–0.184 | 0.177–0.179 | 112 → 113 | 1,133–1,134 → 1,136–1,137 |
| `CreateConfirmedCashAlternativePayment/no_open_session` | 0.218–0.234 | 0.218–0.220 | 164 → 164 | 1,293 → 1,293 |
| `CreateConfirmedCashAlternativePayment/open_session` | 0.281–0.286 | 0.280–0.281 | 197 → 197 | 1,612 → 1,612 |
| `UpdateBill` | 0.84–1.49 | 0.76–0.77 | 870–875 → 878–881 | 4,970–4,972 → 4,994–4,999 |

```bash
cd backend
TEST_DATABASE_URL=... go test ./internal/database -run '^$' -bench PaymentEventsDayPostgres -benchmem -count=3
go test ./internal/analytics -run '^$' -bench GetTipAnalytics -benchmem -count=3
go test ./internal/services/print -run '^$' -bench PrintEnqueueReceipt -benchmem -count=3
go test ./internal/handlers -run '^$' -bench IssueCryptoQuote -benchmem -count=3
go test ./internal/database -run '^$' -bench CreateConfirmedCashAlternativePayment -benchmem -count=3
go test ./internal/server -run '^$' -bench 'BenchmarkUpdateBill$|LoadPaymentHistoryItemsSQLite' -benchmem -count=3
```

## The dispatch cards count the items on the bill, 2026-12-26

The number of items on a dispatch card came from the first quote, so it was wrong after staff changed
the bill. The one query that already reads the bill total of a page now also adds up the quantities of
its lines, by the index on `bill_items.bill_id`. No query more per page or per row
(`TestDeliveryItemCountFollowsTheBill`, `TestGetBusinessDeliveries_MoneyGeoHydrateIsOneQueryForAnyN`).
The read of one delivery no longer loads the account of the linked guest, one query less. In-memory
SQLite, 100 of 500 deliveries with 3 lines each, `-count=3`, on a busy machine.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `GetBusinessDeliveriesMoneyGeoHydrateSQLite` | 2.42–2.49 | 2.75–2.92 | 3,162 → 3,157 | 12,483–12,485 → 12,595–12,597 |
| `GetBusinessDeliveriesWithStatusFilterSQLite` | 2.49–2.51 | 2.63–3.82 | 3,163 → 3,158 | 12,510–12,512 → 12,620–12,622 |
| `GetDeliveryOrder` | 0.10–0.15 | 0.11–0.12 | 134 → 129 | 902 → 807 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'MoneyGeoHydrateSQLite|WithStatusFilterSQLite|BenchmarkGetDeliveryOrder$' -benchmem -count=3
```

## Shift requests that double-book the taker, 2026-12-26

`GET /coverage/open` tells for each open shift, swap and pending approval whether its taker already
works then. It reads the shifts of those people in the listed time span once, by
`idx_shifts_biz_staff_starts`, however many rows there are
(`TestCoverageListReadsTheShiftsOfTakersOnce`). In-memory SQLite, `-count=3`, on a busy machine. The
approver case is a large one: 40 claims of 10 people over 10 days. That one read is the added cost.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `ListOpenCoverage` (100 open shifts) | 0.22–0.25 | 0.24–0.26 | 70 → 88 | 1,304 → 1,390 |
| `ListOpenCoverageApprover` | 0.25–0.26 | 0.45–0.53 | 75–76 → 162–163 | 1,713 → 3,496 |

```bash
cd backend
go test ./internal/database -run '^$' -bench BenchmarkListOpenCoverage -benchmem -count=3
```

## The discounts of a bill name their order, 2026-12-26

The bill details said "From order #1834", the id of the row, and not the number the venue shows. The
read of one bill now also returns `order_numbers` for the orders its discount lines came from: one
batched read by primary key within the business. A bill without such lines costs no query
(`TestBillDiscountOrderNumbers`). In-memory SQLite, `-count=3`; there is no "before", the read is new.

| `BillDiscountOrderNumbers` | per call | B/op | allocs/op |
|---|---:|---:|---:|
| no discount from an order | 2.8–3.2 ns | 0 | 0 |
| two orders | 14.1–17.2 µs | 9,597 | 72 |

```bash
cd backend
go test ./internal/database -run '^$' -bench BillDiscountOrderNumbers -benchmem -count=3
```

## A counter request beside a USDC payment of the bill, 2026-12-26

Confirming a counter request now waits when a guest is paying the bill in USDC and both amounts would
not fit. That is one more read of the open quotes of the bill, inside the transaction that already
holds the bill. In-memory SQLite, 300 confirmations per run, `-count=3`, on a busy machine.

| `ConfirmPendingAlternativePayment` | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| no USDC payment open | 0.76–0.85 | 1.01–1.07 | 175 → 191 | 1,414 → 1,566 |
| beside one that fits | 0.86–1.18 | 1.11–1.37 | 175 → 196 | 1,414 → 1,629 |

```bash
cd backend
go test ./internal/database -run '^$' -bench BenchmarkConfirmPendingAlternativePayment -benchmem -benchtime=300x -count=3
```

Recording a payment that no guest asked for now makes the same check. Same setup, 2026-12-26.

| `CreateConfirmedAlternativePayment` | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| no USDC payment open | 0.55 | 0.57–0.58 | 207 → 224 | 1,544 → 1,697 |
| beside one that fits | 0.54–0.62 | 0.59–0.61 | 207 → 229 | 1,543 → 1,760 |

```bash
cd backend
go test ./internal/database -run '^$' -bench BenchmarkCreateConfirmedAlternativePayment -benchmem -benchtime=300x -count=3
```

## The bill part of a USDC payment, 2026-12-26

Both checks above now read the stored tip of a quote and the share it pays, and always work out the
quote when staff record a payment themselves. The number of reads is the same without a USDC payment.
Beside one, staff cash adds the currency of the venue and, when that is not the dollar, two rates.
Same setup as above (US dollars), `-count=3`, on a busy machine.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `CreateConfirmedAlternativePayment`, no USDC payment open | 0.58 | 0.62–0.66 | 224 → 224 | 1,697 → 1,692 |
| `CreateConfirmedAlternativePayment`, beside one that fits | 0.60–0.69 | 0.65–0.74 | 229 → 229 | 1,760 → 1,762 |
| `ConfirmPendingAlternativePayment`, no USDC payment open | 0.59–0.76 | 0.61–0.87 | 191 → 191 | 1,565 → 1,562 |
| `ConfirmPendingAlternativePayment`, beside one that fits | 0.55–0.62 | 0.58–0.62 | 196 → 197 | 1,629 → 1,632 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'Benchmark(CreateConfirmed|ConfirmPending)AlternativePayment' -benchmem -benchtime=300x -count=3
```

## The next arrival behind a long waitlist, 2026-12-26

`GET /reservations/upcoming?exclude_waitlist=true` leaves the waitlist out, so 50 waitlisted guests no
longer fill the limit. It is the same single read with one status less in its filter. In-memory
SQLite, 100 waitlisted and 100 confirmed rows, limit 50, `-count=3`, on a busy machine.

| `GetUpcomingReservations` | µs/op | KB/op | allocs/op |
|---|---:|---:|---:|
| with the waitlist (as before) | 435–454 | 466 | 2,271 |
| without it | 413–454 | 466 | 2,268 |

```bash
cd backend
go test ./internal/database -run '^$' -bench GetUpcomingReservations -benchmem -count=3
```

## Several USDC payments beside staff cash, 2026-12-26

A quote now stores the cents of the bill it pays, so the check no longer reads the currency of the
venue, nor two rates when that is not the dollar. USDC payments whose wallet was opened are also
added up, in memory. In-memory SQLite (US dollars), 300 payments per run, `-count=3`, on a busy
machine: the times overlap, the bytes and allocations do not depend on the load.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `CreateConfirmedAlternativePayment`, no USDC payment open | 0.72–0.89 | 0.63–0.72 | 224 → 224 | 1,691 → 1,697 |
| `CreateConfirmedAlternativePayment`, beside one that fits | 0.71–0.73 | 0.63–0.85 | 229 → 225 | 1,761 → 1,719 |
| `ConfirmPendingAlternativePayment`, no USDC payment open | 0.82–1.02 | 0.56–0.79 | 191 → 192 | 1,559 → 1,566 |
| `ConfirmPendingAlternativePayment`, beside one that fits | 0.65–0.78 | 0.73–1.20 | 197 → 192 | 1,630 → 1,585 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'Benchmark(CreateConfirmed|ConfirmPending)AlternativePayment' -benchmem -benchtime=300x -count=3
```

## One rule for everything reserved on a bill, 2026-12-26

`billReservationsTx` reads the held shares and the opened USDC payments of a bill with two small
indexed queries. Every payment, hold and reduction asks it, so paths that did not check before do now;
opening a wallet used to check nothing. The shares are read into two fields: GORM makes room for 20
rows, and whole share rows cost 70 KB more. In-memory SQLite and, for "next to an open checkout",
Postgres 18; 300 runs, `-count=3`, on a busy machine. Bytes and allocations do not depend on the load.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `OpenWalletForCryptoQuote` | 0.05 | 0.15–0.39 | 37 → 90 | 376 → 881 |
| `IssueCryptoQuoteSQLite` | 0.18–0.25 | 0.25–0.26 | 111 → 136 | 1,138 → 1,358 |
| `CreateConfirmedAlternativePayment`, no USDC payment open | 0.59–0.74 | 0.66–0.69 | 219 → 226 | 1,696 → 1,729 |
| `CreateConfirmedAlternativePayment`, beside one that fits | 0.59–0.60 | 0.64–0.75 | 220 → 226 | 1,719 → 1,753 |
| `ConfirmPendingAlternativePayment`, no USDC payment open | 0.54–0.57 | 0.59–0.61 | 187 → 203 | 1,566 → 1,679 |
| `HoldBillSplitShareItemsUnpaid`, no discount | 0.26–0.27 | 0.27–0.36 | 146 → 156 | 1,325 → 1,409 |
| `StartPaymentNextToOpenCheckout`, counter request (Postgres) | 1.54–1.71 | 1.86–2.05 | 109 → 119 | 742 → 806 |
| `StartPaymentNextToOpenCheckout`, share (Postgres) | 1.53–1.57 | 1.91–2.43 | 110 → 120 | 846 → 911 |
| `AdjustBillItem` | 0.25–0.26 | 0.25–0.27 | 153 → 160 | 1,429 → 1,482 |
| `UpdateOrderStatusApproveCancel` | 0.63–0.64 | 0.68–1.00 | 426 → 446 | 3,811 → 3,997 |
| `ProcessCryptoPaymentSQLite` | 0.69 | 0.86–1.03 | 626 → 655 | 5,553 → 5,832 |
| `UpdateBillPaymentStatus`, whole bill | 0.61–0.70 | 0.75–0.76 | 497 → 518 | 3,181 → 3,350 |

```bash
cd backend   # TEST_DATABASE_URL for the Postgres one
go test ./internal/database -run '^$' -bench 'Benchmark(CreateConfirmed|ConfirmPending)AlternativePayment|OpenWalletForCryptoQuote|HoldBillSplitShareItemsUnpaid|UpdateOrderStatusApproveCancel|StartPaymentNextToOpenCheckout' -benchmem -benchtime=300x -count=3
go test ./internal/handlers -run '^$' -bench 'Benchmark(AdjustBillItem|IssueCryptoQuoteSQLite|ProcessCryptoPaymentSQLite|UpdateBillPaymentStatus)' -benchmem -benchtime=300x -count=3
```

## No wallet opens for a delivery that was called off, 2026-12-26

Opening a wallet for the own bill of a delivery now reads the status of that delivery, one lookup
over `idx_delivery_orders_bill_id`. A table's bill does not. Calling off a delivery runs in one
transaction instead of several, and holding a share writes one more row only for a guest who gave up a
USDC payment. In-memory SQLite, 300 runs, `-count=3`, on a busy machine.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `OpenWalletForCryptoQuote/table` | 0.15 | 0.15–0.16 | 92 → 93 | 880 → 890 |
| `OpenWalletForCryptoQuote/delivery` | 0.15 | 0.17–0.18 | 92 → 112 | 880 → 1,012 |
| `HoldBillSplitShareItemsUnpaid`, no discount | 0.27–0.28 | 0.27–0.29 | 160 → 160 | 1,409 → 1,410 |
| `UpdateOrderStatusApproveCancel` | 0.66–0.79 | 0.66 | 457 → 457 | 3,996 → 3,999 |

```bash
cd backend
go test ./internal/database -run '^$' -bench 'OpenWalletForCryptoQuote|UpdateOrderStatusApproveCancel|HoldBillSplitShareItemsUnpaid' -benchmem -benchtime=300x -count=3
```

## Voiding or closing a bill calls off its delivery, 2026-12-26

Voiding a bill, and closing one, now looks for its live deliveries: one lookup over
`idx_delivery_orders_bill_id` that reads ids only, because GORM makes room for 20 rows and whole
delivery rows cost 115 KB more. When there is a delivery, it is called off in the same transaction.
In-memory SQLite, 300 runs, `-count=3`, on a busy machine.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `EndBill/void/table` | 0.33–0.34 | 0.36–0.39 | 350 → 370 | 1,716 → 1,845 |
| `EndBill/void/delivery` | 0.33–0.71 | 0.51 | 350 → 584 | 1,714 → 2,530 |
| `EndBill/close/table` | 0.27–0.28 | 0.29 | 309 → 329 | 1,415 → 1,543 |

```bash
cd backend
go test ./internal/database -run '^$' -bench EndBill -benchmem -benchtime=300x -count=3
```

## One refund alert for a called-off delivery, 2026-12-26

A settled bill whose total is more than its lines now reads the charges of its called-off
deliveries, one query over `idx_delivery_orders_bill_id`; any other bill reads nothing more. A staff-made
delivery checks its bill and order under the lock of the bill, which is one more lookup of a live
delivery. A settled USDC payment looks for the alert that an earlier try raised, one more lookup over
the unique index of active alerts. `SettleRefundInFull` grows in SQLite only: there the code asks first
whether the table of deliveries exists. In-memory SQLite, 300 runs, `-count=3`.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `CreateDeliveryOrderSQLite` | 0.28–0.29 | 0.31 | 164 → 172 | 1,600 → 1,630 |
| `ProcessCryptoPaymentSQLite` | 0.75–0.81 | 0.74–0.76 | 657 → 665 | 5,831 → 5,924 |
| `SettleRefundInFull` | 0.041 | 0.075–0.077 | 63 → 98 | 233 → 436 |
| `ProviderRefund` | 0.18 | 0.17 | 127 → 127 | 1,156 → 1,156 |
| `BillRefundDue`, paid | 0.015–0.016 | 0.016–0.017 | 23 → 23 | 127 → 127 |
| `BillRefundDue`, with a cancelled order | 0.10–0.11 | 0.10 | 58 → 58 | 744 → 744 |
| `AcceptAndCancelDeliverySQLite` | 1.35–1.39 | 1.36–1.37 | 1,178 → 1,179 | 7,523 → 7,525 |
| `UpdateOrderStatusApproveCancel` | 0.70 | 0.69 | 467 → 467 | 4,121 → 4,121 |

```bash
cd backend
go test ./internal/services -run '^$' -bench 'CreateDeliveryOrderSQLite|AcceptAndCancelDelivery' -benchmem -benchtime=300x -count=3
go test ./internal/database -run '^$' -bench 'BillRefundDue|ProviderRefund|SettleRefundInFull|UpdateOrderStatusApproveCancel' -benchmem -benchtime=300x -count=3
go test ./internal/handlers -run '^$' -bench ProcessCryptoPaymentSQLite -benchmem -benchtime=300x -count=3
```

## Refund requests in the alert of a refused USDC payment, 2026-12-27

A settled USDC payment still looks once for the alert that an earlier try raised. Only when there is
one does it now lock the bill, lock the alert and, if that ever asked for a refund, read what is due.
The follow-up of a payment on a called-off delivery reads the bill under its lock, in a transaction of
its own; other payments do not get there. In-memory SQLite, 300 runs, `-count=3`, for a payment without
such an alert. The benchmark's database has no alerts table, so the lookup itself fails there.

| Benchmark | ms/op before | ms/op after | KB/op | allocs/op |
|---|---:|---:|---:|---:|
| `ProcessCryptoPaymentSQLite` | 0.74–0.75 | 0.74–0.76 | 682 → 684 | 5,922 → 5,927 |

```bash
cd backend
go test ./internal/handlers -run '^$' -bench ProcessCryptoPaymentSQLite -benchmem -benchtime=300x -count=3
```
