# Changelog

All notable changes to Payverge are documented here, newest first. GitHub
Releases are the canonical release notes; this file mirrors them. The format
and versioning rules are described in
[docs/governance/RELEASING.md](governance/RELEASING.md), and the project
follows [Semantic Versioning](https://semver.org/).

## [1.5.0](https://github.com/stdevMac/payverge/compare/v1.4.0...v1.5.0) (2026-12-27)

The demo restaurants now show real photographs instead of drawings: 14 dishes, both
restaurant headers and the lunch offer. Every photo is openly licensed, and the
photographers are credited in [CREDITS.md](licensing/CREDITS.md).

### Upgrade notes

The database structure does not change, and there are no new settings. If you do not use
the demo restaurants, nothing changes for you.

**If your server loads the demo restaurants** (`DEMO_DATA=true`), they are deleted and
created again the first time the new version starts, so changes made in them are lost.
Your own restaurants are not touched. On a public demo with a nightly reset, take a new
snapshot after the upgrade; see
[public-demo.md](self-hosting/public-demo.md#rotate-the-admin-password).

### Features

* **demo:** use real photographs for the demo restaurants ([#137](https://github.com/stdevMac/payverge/issues/137)) ([e9e8c2d](https://github.com/stdevMac/payverge/commit/e9e8c2dd772e716aec860061994246390b47edf7))

## [1.4.0](https://github.com/stdevMac/payverge/compare/v1.3.1...v1.4.0) (2026-12-27)

**Please upgrade: this release closes security problems that all earlier versions have.**
It also fixes more than a hundred other problems in payments, refunds, the kitchen,
reports, staff and the guest pages.

- **Guests** see the same short bill number as the staff, pages that fit a small phone
  better, and a clear message when an order may already have arrived.
- **Staff** no longer get a new bill whose dishes never reached the kitchen, and see what
  a refund did to a bill.
- **Owners** get provider refunds and disputes on the day they are recorded, and a PIN
  check that also stops managers who have no PIN.

### Security

- **Guest data.** Staff of one venue could see the name, phone and email of a guest of
  another venue on the same server. Deliveries no longer contain the guest account.
- **PIN checks had gaps.** A manager without a PIN was never asked for one, and some ways
  to take money off a bill did not ask for it. Now they do.
- **Only the owner can change payment accounts.** Before, a manager could connect another
  Stripe, PayPal or Mercado Pago account.
- Managers can no longer edit or approve their own hours, or approve their own time off or
  shift swaps. With only one manager, the owner does it.

### Upgrade notes

The new version changes the database (migration `000003`) when it first starts. It
runs by itself, but **you cannot simply switch back**: 1.3.1 refuses to start
afterwards. Going back means restoring the backup taken before the upgrade, and losing
what was recorded since. The installer takes that backup for you; see
[upgrades.md](self-hosting/upgrades.md#rolling-back). There are no new required settings.

**Before you upgrade**

- **Give every manager a PIN**, and anyone else who may refund: in Team, press the PIN
  button next to the name. 1.3.1 does not show who has none; the new version marks them
  "No PIN". Without a PIN they are stopped at the first void or refund. They can then
  choose one with a code sent by email; if your server sends no email, the owner sets it.
- **Check free disk space.** The bills table is written again once while the app is down.
  It needs about as much space as that table and its indexes. 300,000 bills took about
  half a minute.
- **Upgrading by hand?** Take a backup first; only the installer does it for you.
  Replace all the deploy files too.

**Right after you upgrade**

- **Reload open dashboard, kitchen and staff tabs.** An old tab cannot ask for the PIN
  everywhere it is now needed.
- **Check the allergens of dishes you imported before.** "Nuts" became only tree nuts, and
  "shellfish" only crustaceans. New imports also add peanut and molluscs.
- **Choose the print language** on the Printers page if tickets print in the wrong one.

**What works differently**

- **Bill numbers count from 1 in each venue**, also for older bills. Printed receipts keep
  their old number, and searches expect the new one. Order numbers start again at 1.
- **Provider refunds and disputes count on the day they are recorded**, not on the day of
  the sale. Older ones do not move. Past tip figures can change, because refunded tips no
  longer count.
- **A refund takes back the loyalty points** earned with that bill, if the guest still has
  them. A full refund returns the points they used. Older refunds are not corrected.
- **Raising the quantity of a dish the kitchen accepted is refused.** Add a new order.
- **A new tax or service rate applies to bills opened afterwards.** Open bills keep theirs.
- **USDC:** a bill keeps room for a payment whose wallet a guest has opened, for up to 35
  minutes. Meanwhile the bill cannot be voided or merged. Cash, card, removed dishes,
  cancelled orders and loyalty points have to wait too, if they need that money. After
  staff had to wait, new USDC payments on that bill or share pause for 45 minutes. If
  guests open USDC for another share in the meantime, staff can wait a second time, about
  70 minutes in all.
- **Guests can no longer pay the same money twice in USDC.** The wallet stays closed when
  others at the table are already paying what is left, and the page says so. A guest
  cannot give back a share while its USDC payment may be on its way.
- **A card payment for the whole bill is refused while another guest holds a share**, as
  USDC payments and requests to pay at the counter already are.
- Cancelling an accepted order or delivery asks managers for their PIN.
- **Voiding a bill also cancels its delivery**, if the driver has not left yet. While the
  driver is on the way the void is refused: first mark the delivery delivered, failed or
  cancelled.
- When a delivery is cancelled and its bill has other orders or dishes that were not
  cancelled, the bill stays open for them, and the dishes and charges of the delivery
  come off it. An order that still waits can be accepted, also when part of the bill was
  paid.
- Waiters need a manager to sell a dish below its menu price.
- Food cost shows no figure when no dish sold has a cost.
- Taking a shift that overlaps another one shows a warning first.
- The payment CSV has two new columns, "Refunded Amount" and "Timezone". The reports CSV
  has one, "Bill On Screen".

**If you use the API:** cancels can now answer 403 and take the PIN in `X-Manager-Pin`. New
403 codes: `pin_not_set`, `pin_proof_required`, `pin_proof_invalid`, `owner_required` and
`own_request`. Guest orders can answer 503 `order_unconfirmed`: repeat the request with the
same id. Replacing the lines of a bill can answer 409; send its `updated_at`. Bill edits,
cancels, loyalty and card charges can answer 409 `online_checkout_in_progress`: a guest is
paying with USDC. Other new 409 codes: `delivery_moved` when a delivery is cancelled while
tables are merged (try again), and `bill_void_delivery_out` when a bill is voided while its
delivery is on the way. A delivery made from an order whose dishes are not on the bill yet
now charges them when it is accepted. If that bill is already paid or closed, accepting
answers 409 `order_bill_not_open`. Making the delivery now answers 409
`order_already_cancelled` when the order was cancelled, `delivery_linked_order` when the
order already has a delivery, and `bill_not_open` when the bill is paid or closed.

### Known limits

- A refund returns a whole payment; part of a payment cannot be refunded yet.
- Dishes cannot be removed from a bill that already has a payment. Refund it first.
- Options cannot be grouped as "choose exactly one" yet.
- Each counter can have one open bill at a time.
- Card, PayPal, Mercado Pago and wallet payments were tested against simulated providers.
  Try each one you use with a small payment.

### Highlights

- Online payments no longer appear twice in the payment list and its export.
- Staff can take one guest's share in cash while others pay theirs in USDC.
- Lowering a dish's quantity on a bill also lowers it in the kitchen.
- Venues open around the clock can take bookings past midnight.
- Printed receipts show refunds, and one line for each payment method.
- Two windows no longer undo each other's changes to delivery zones, opening hours,
  photos or address.
- A rare server error (504) on the first action after a quiet minute is gone.
- The daily briefing can be switched off for one venue.
- Many dashboard screens that were cut off on a phone now fit.
- The upgrade was tested from 1.2.0 and 1.3.1.


### Features

* fix the known bugs across payments, deliveries, kitchen, staff and self-hosting for 1.4.0 ([#134](https://github.com/stdevMac/payverge/issues/134)) ([d3d5ef1](https://github.com/stdevMac/payverge/commit/d3d5ef1cce5ac19aed112cc480515c59b4c5a5fc))

## [1.3.1](https://github.com/stdevMac/payverge/compare/v1.3.0...v1.3.1) (2026-12-25)

This release fixes printing bills and receipts.

- **No printer needed.** "Print receipt" and "Print bill" now open the browser's print
  window when there is no bill printer, or when it is switched off. Before, they only
  showed an error, and each click left a ticket waiting that a printer added later could
  print.
- **A paid bill prints its receipt**, with the tip and the payment method. With a printer
  it used to print a page marked "PRE-BILL, not a receipt". Staff who may print bills but
  not receipts still get the bill.
- **A double click prints one copy.**

### Upgrade notes

The database does not change, and there are no new settings. You can go back to 1.3.0
without restoring a backup. Reload open dashboard tabs after you upgrade: an old tab keeps
showing "No bill printer yet".

Printing was tested in Chrome's engine, not on paper and not in Safari or Firefox. Print
one receipt before a busy shift.


### Fixes

* **printing:** print receipts from the browser when there is no bill printer ([#132](https://github.com/stdevMac/payverge/issues/132)) ([42d1f1d](https://github.com/stdevMac/payverge/commit/42d1f1db53777b17f5908247ca4168335f4ee4ca))

## [1.3.0](https://github.com/stdevMac/payverge/compare/v1.2.0...v1.3.0) (2026-12-25)

This release makes the first week with Payverge work well for everyone: the person
who installs it, the owner, the staff and the guests who scan the codes. It also
fixes several hundred problems, big and small, found by using the app as they would.

- **Guests** choose the options of every dish in a set menu, add a note to a dish,
  follow their order on the menu and find their receipt again later.
- **Staff** see orders, waiter calls and payments even when a phone loses its
  connection at the wrong moment, and can send a second round from the bill.
- **Owners** set up faster, paste a whole menu at once, search bills and settings,
  and two open windows no longer undo each other's changes to different settings.

### Upgrade notes

The database does not change in this release, and there are no new required settings.
You can go back to 1.2.0 without restoring a backup; see
[upgrades.md](self-hosting/upgrades.md#rolling-back) for what looks different there.

**Before you upgrade**

- **Browsers:** Payverge now needs Chrome, Edge or Firefox 111, or Safari 16.4, or
  newer. Check old kitchen tablets.
- **Upgrading by hand?** Replace all the deploy files, not only the image version.
- **Check your limits in `.env`.** Values you set yourself still win over the new,
  wider defaults. Remove `GLOBAL_RATE_LIMIT_REQUESTS_PER_MINUTE` if you set it below
  2400, or a full dining room on one Wi-Fi may be told to wait.
- **Building the frontend yourself?** `NEXT_OPTIMIZE_CSS` no longer exists; remove it.

**Right after you upgrade**

- **Reload open dashboard, kitchen and staff tabs.** An old tab cannot take the full
  amount of a bill while guests have reserved shares of it.
- **AI models:** the default text models were replaced, because OpenRouter no longer
  serves the old ones. Models you chose yourself are never changed.

**What works differently**

- Once the kitchen has accepted an order, a waiter needs a manager to remove a dish or
  cancel a delivery. Cooks can still cancel an accepted order that is not paid.
- Sign-in links that a manager creates for staff last one hour.
- Dishes imported from a pasted or scanned menu need a price before they are saved.
- Tables are deactivated instead of deleted, and not while they have an unpaid bill.
- Delivery with its own hours is now closed on dates marked as closed.
- The pricing currency cannot be changed while bills or the cash drawer are open.

### Known limits

- A refund returns a whole payment; part of a payment cannot be refunded yet.
- Dishes cannot be removed from a bill that already has a payment. Refund it first.
- Options cannot be grouped as "choose exactly one" yet.
- Each counter can have one open bill at a time.

### Highlights

- Orders, waiter calls, payment requests, reservations, deliveries and invoices no
  longer miss their live update, alert or kitchen ticket when the phone or computer
  that sent them disconnects while they are being saved.
- A table with many phones no longer gets the "We're a bit busy" screen, and a guest
  who does reach a limit keeps the page they were on.
- After cancelling an order that was paid, staff see how much has to go back and who
  can refund it. Receipts show refunds and tips paid at the cashier.
- The kitchen screen says when it is offline and puts back what could not be saved.
- Takeaway counters keep their name in the kitchen and on the bill.
- `install.sh --check` says whether the server works, and what to do if it does not.
- This version was tested in the engines of Chrome, Safari and Firefox, on an upgrade
  from 1.2.0 and back, and on a busy night with 120 phones on a small server.

### Security

- Staff without a PIN could remove items from a bill. Removing now follows the same
  rules on every path.
- Next.js 16.5.3, a Debian 13 base image for the backend, and other updated dependencies.

### Features

* first week experience for owners, staff and guests, on Next.js 16 ([#128](https://github.com/stdevMac/payverge/issues/128)) ([509937a](https://github.com/stdevMac/payverge/commit/509937a0d3b074d28a5f29f28a69052f991fde69))

### Fixes

* **printing:** never claim a second ticket while one is held ([#124](https://github.com/stdevMac/payverge/issues/124)) ([7c3265c](https://github.com/stdevMac/payverge/commit/7c3265c60806e777e20fd5991de5d58ea075fe9f))

## [1.2.0](https://github.com/stdevMac/payverge/compare/v1.1.0...v1.2.0) (2026-12-24)

This release fixes several hundred problems, big and small, found in a review of the
whole product, from payments and invoices to the kitchen screen and staff schedules.

- **Guests** see the right total before they pay, and messages in their own
  language when something goes wrong.
- **Staff** can try a payment again after an error, and keep unpaid bills and food
  still being cooked on screen.
- **Owners** get refunds, chargebacks and failed invoices shown in Payverge, and
  reports that agree with each other.

### Upgrade notes

The new version changes the database (migration `000002`) when it first starts. It
runs by itself, but **you cannot simply switch back**: 1.1.0 refuses to start
afterwards. Going back means restoring the backup taken before the upgrade, and
losing what was recorded since. The installer takes that backup for you; see
[upgrades.md](self-hosting/upgrades.md#rolling-back). Do not undo the migration by
hand: it refuses when that would lose invoices.
There are no new required settings.

The migration mostly adds empty columns, but it also changes existing data in two
cases: it switches the daily briefing off for people it can recognise as unsubscribed,
and it removes Telegram bot tokens from stored error messages.

**Before you upgrade**

- **Upgrading by hand?** Take a backup first; only the installer does it for you.
  Replace all the deploy files, not only the image version.
- **Coolify and Dokploy:** update your compose file from the new template. Without it,
  the switches for Stripe and PayPal, Google sign-in, Telegram and Resend have no
  effect.
- **Live venues with a PayPal sandbox account or a Stripe test key** can no longer
  take new payments with it, and guests no longer see that option. Enter the live
  credentials. Older test payments can still be refunded.
- **Check Default Currency in Settings** if it differs from Display Currency. Bills,
  reports and exports now name the Default Currency, in which online payments were
  already charged. The numbers do not change.
- **Check these limits in `.env`.** Values you set yourself still win over the new,
  wider defaults: remove `GLOBAL_RATE_LIMIT_REQUESTS_PER_MINUTE=300`,
  `STAFF_AUTH_RATE_LIMIT_REQUESTS_PER_MINUTE=5`, `STAFF_AUTH_RATE_LIMIT_BURST=2` and
  `MAX_PAYMENT_AMOUNT_CENTS=100000000` if you have them. The two staff limits were
  ignored by the deploy files until now.

**Right after you upgrade**

- **Reload open dashboard, kitchen and staff tabs** so they use the new version.
- **Replace your Telegram bot token** with BotFather and enter the new one; see
  Security below.
- **Validate the invoicing setup again after you change it.** After a change of tax ID
  or between testing and production, press Validate. Production needs its own
  certificate. A credit note is only issued for invoices made with the current tax
  ID and environment; see
  [argentina-afip.md](fiscal/argentina-afip.md#changing-the-setup-later).
- **Go through the failed invoices.** Invoices and credit notes that failed for good
  now appear under "Needs attention" in Invoices, also the old ones. Retry them, or
  mark those you already settled at the tax authority as resolved.
- **Mercado Pago: register the webhook.** Refunds and chargebacks of Point and QR
  payments, and chargebacks of online payments, only arrive when the Mercado Pago
  application sends the Order and Chargebacks events; see
  [payments.md](self-hosting/payments.md#mercadopago). Before its first QR charge, a
  venue also needs its full address or an existing register ID.
- **PayPal: add "Customer dispute created"** to the webhook in your PayPal account, so
  that staff hear about disputes.
- **Stripe with your own keys:** open its settings. If the form says that no webhook
  secret is saved, enter it again. 1.1.0 could lose it when Stripe was turned off and on.
- **Give staff their positions.** Open each person in Team and tick what they work.
  Until then, open shifts, swaps and department messages reach nobody.
- **Open the shifts copied into a published week** with 1.1.0 and save them. Until
  then the staff do not see them.
- **Check tables whose seats you changed** in Tables. Reservations may still use the
  old number. Change the seats once more, or open the floor plan and publish it.
- **Check the names in floor plans** that you saved but never published. Publishing
  now writes the names and seats of the plan to the tables, and moves tables that are
  not on the plan to Unassigned. QR codes, bills and reservations are kept.
- **Check switches that were saved as on although you turned them off:** loyalty
  program, bundles, special features and delivery zones. The upgrade cannot tell
  these apart. Turn them off once more.
- **Check your delivery settings and opening hours.** 1.1.0 could save a delivery fee
  of 5, free delivery from 30, a limit of 5 deliveries at once, or hours of 09:00 to
  17:00 that nobody chose.
- **Open the daily and weekly report settings** once and check the hour, the day and
  the timezone.
- **Correct wrong amounts by hand.** An amount typed as `1.500` may have been saved as
  1.50. Delivery bills changed on an older version may have lost their delivery fee or
  driver tip. Bills merged before this version can still apply an offer twice when a
  dish is changed: check their total before the guests pay.

**Marketing consent**

- Promotions, newsletters and birthday offers are now off until a guest turns them on.
- Consent that older versions assumed is **not** cleared, so older customers can still
  show as opted in without having chosen it. Do not use those marks for a mailing.
- To clear it, run this right after the upgrade. It also removes consent that was
  genuine, for every venue on the server, and cannot be undone. Take a backup first.
  In the install directory, open the database with
  `docker compose exec postgres psql -U payverge -d payverge` and enter:

  ```sql
  BEGIN;
  UPDATE customer_businesses
     SET opt_in_email = false, opt_in_marketing = false, opt_in_sms = false
   WHERE opt_in_email OR opt_in_marketing OR opt_in_sms;
  UPDATE customer_preferences
     SET receive_promotions = false, receive_newsletters = false,
         receive_birthday_offers = false
   WHERE receive_promotions OR receive_newsletters OR receive_birthday_offers;
  COMMIT;
  ```

**What you will notice**

- **Sales figures of past periods can change.** "Service day starts at" now applies to
  every sales report, so sales after midnight count for the evening before. Cash and
  card tips are included in the platform totals, and offers and combos in food cost.
  Labour cost uses the rate of the position worked.
- **Free delivery and the order minimum** now look at the order before discounts. With
  an automatic offer, some orders get free delivery or are accepted that were not
  before.
- **Delivery zones by city** also accept guests who enter a postal code. If two zones
  fit, the lower fee applies.
- **Browser printing** needs one dashboard tab in view, for example in its own window.
  Tickets that waited for a disabled printer are released once. Those older than 30
  minutes do not print by themselves; staff can still send them.
- **Tables marked as not reservable** are really no longer offered to guests.
- **More messages to staff and guests.** Staff are told about moved and removed shifts,
  swaps and rejected hours. Guests get a confirmation for bookings that staff enter,
  if confirmation emails are on, which is the default.
- **The Telegram daily summary** comes at 08:00 venue time when it is switched on, also
  without the email report.
- **Fewer feedback emails.** They go only to guests who agreed to email, from venues
  with a Google or Trustpilot review page.
- **Unsubscribed means unsubscribed.** The unsubscribe link now stops the daily briefing
  too. For people who used it before, the upgrade does this only where it can recognise
  them, such as the first administrator. An account made on the sign-up page kept no
  sign of it: those people must click the link once more. Owners who turned "Reports &
  analytics" off and still get the briefing must turn it off again. The choice applies
  to all venues of an account.
- **Suspended venues** are back in their owner's list, locked. Permanently closed
  venues no longer have a public page.
- **Printed menus** use fixed two-letter marks for allergens. Do not mix them with
  older printouts. Dishes tagged "Shellfish" or "Nuts" print that word; choose the
  exact allergen to get a mark.
- **Generated photos** count at their real price, about $0.04 each, towards
  `AI_DAILY_BUDGET_USD`.

**For administrators and integrations**

- **Uploaded photos** whose address still names an old domain are repaired at the first
  start. The files must already be in place.
- **Logos on QR codes** need CORS headers when files are on S3-compatible storage; see
  [storage.md](self-hosting/storage.md). Without them the code has no logo.
- `CRYPTO_REFUND_MAINNET_ENABLED` is no longer read; remove it from `.env`. Crypto
  refunds left on "Confirming" are now checked, and applied to the bill.
- **Proxies** in front of Payverge must allow requests of up to 3 minutes for the AI
  menu wizard, and `DELETE` on `/api/v1/email/unsubscribe`.
- **Demo restaurants** that Demo Center created stay public. Suspend them, or set
  `PRIMARY_VENUE` to your own venue.
- **Monitoring:** copy the new `deploy/monitoring/alerts.yml` into Prometheus. The old
  rules miss the first failed email.
- **Restore drills:** use `deploy/docker-compose.drill.yml`, as described in
  [backups.md](self-hosting/backups.md#restore-drill). Reinstall the cron lines of a
  public demo; the old ones did not run for a normal user.
- **WhatsApp build only:** the first start creates its tables, so the database user
  must be allowed to do that.
- **Invoicing API.** Issuing an invoice or credit note that cannot be queued answers
  `409` or `400` with a reason; before, it answered `202` and nothing happened. Send a
  `request_id` with a credit note so that a repeated request does not credit twice.
- **Cash register API.** Send an `idempotency_key` with each cash movement, so that a
  repeated request does not count twice; see
  [admin.md](self-hosting/admin.md#taking-cash-open-the-cash-register-first). Without one, a
  repeated request is a new movement.
- **Accounting API.** Payroll runs have at most 1000 lines, and references that start
  with `recurring:` are refused.
- **Reservations and delivery API.** Confirming a booking that is not on the waitlist,
  and cancelling or failing a delivery that already ended otherwise, answer `409`.
  Giving a waitlisted booking a table by updating it confirms it.
- **Other API answers.** A stock change below zero answers `409` instead of `400`. The
  promo code check answers `500` when the database fails; `404` still means an invalid
  code. Closed venues answer `404` on their public booking routes. Some Mercado Pago,
  payroll and invoice errors have a more precise code.

### Security

- **Telegram bot token.** Older versions could write it to the server log and the
  database, and show it to venue managers. Everyone who connected a bot should replace
  the token. If you shared logs, also replace the key in your RPC address. The upgrade
  removes tokens from old stored errors, but backups made before it can still hold them.
- **Test cards on live servers.** A live server accepted PayPal sandbox accounts and
  Stripe test keys, so a bill could be paid without real money. It no longer does. If a
  venue used one, compare its paid bills with the payment provider.
- **Staff permissions.** A manager could pass on a permission that the owner had taken
  away from them, also through an invitation or a change of role. This is refused now.
  If you took permissions away from a manager, review the staff they manage.
- **Staff who come back.** Someone removed and invited again got their old extra
  permissions back. Check the permissions of people you invited again.
- **Assistant conversations.** Staff with access to the help assistant could read other
  people's conversations with it in the same venue. Now they can read only those they
  started, and the owner can read all. Older conversations are for the owner only.
  Platform administrators could open every conversation. Now they can open only those that
  were sent to support, on request or automatically when the assistant failed to answer.
- **Shared devices.** Signing out now stops that person's notifications and clears their
  assistant conversation, so the next person does not see them.
- **Delivery tracking.** The tracking page no longer shows the driver's name and phone
  number once the order is finished.
- **Restore drills.** A restored copy could email your guests or contact payment
  providers. Following the new guide, it runs cut off from the internet.

### Features

- Credit a wrong invoice in full, then issue a corrected one for the same bill.
- Failed invoices and credit notes are listed with the reason and a Retry button.
- Refunds and chargebacks of Mercado Pago Point and QR payments show on the bill.
- Change the driver of a delivery that is already assigned or on its way.
- Delivery zones and drivers with past orders can be removed.
- Choose the positions each staff member works, with an hourly rate for each.
- A list of rejected hours, where managers can correct an entry and send it back.
- See who has confirmed a staff document and who has not.
- An approved crypto refund can be cancelled while the USDC has not been sent.
- Guests can change their cookie choice, and subscribe again from the unsubscribe page.
- PNG and WebP photos of a menu can be imported.
- Your own accounting categories can be used on entries, reports and exports.

### Fixes

**In 1.1.0, guests could not order a dish with a paid extra.** The cart showed an error
and the order button stayed off. This is fixed. If you use paid extras, upgrade soon.

**Payments and bills**

- Two guests who pay the same split share no longer fill the bill with it, not even for
  a moment. Before, the invoice could go out too early and the last guest's own payment
  could be refunded. The second payment is still refunded automatically.
- Changing, voiding or merging items on a delivery bill keeps the delivery fee and the
  driver's tip.
- Typing `1.500` or `1,500` as an amount no longer records 1.50. In currencies without
  cents it means 1500; where it could mean two things, the screen asks.
- A payment that was refused, for example because the cash register is closed, can be
  tried again.
- If the connection drops while you record cash put in or taken out, press the same button
  again without changing anything: it is counted once.
- The same goes for a refund and for closing the cash register: repeating them after a
  lost answer does not do them twice.
- Venues that use yen, won and other currencies without cents no longer accept half
  units. A third decimal, as in 1.234 Kuwaiti dinars, is refused instead of rounded. The
  menu editor and the API name the venue's own currency instead of dollars. Dishes
  already saved with such a price can still be sold and edited, and expenses, wages and
  food cost keep their cents.
- Pressing Create again after a lost connection finishes the same bill and sends its
  order to the kitchen.
- Two people who edit a bill at the same moment no longer save a wrong total.
- If you edit an offer after guests have ordered, their discount stays in proportion.
  Changing a dish on a merged bill no longer applies an offer twice.
- A merge keeps the guest's rewards account and invoice details, and is refused in the
  first minutes of a guest's USDC payment on the bill that would disappear.
- When a double payment is taken off a closed bill and the table already has a new one,
  staff get an alert that names both bills and the missing amount.
- Turning ordering off no longer hides open bills. Record payment always opens the form
  of the bill on screen, and alerts open the right bill.
- Payment requests show staff the full amount with the tip, and close by themselves when
  they are settled or expire.
- Earlier card payments can be refunded after a provider is turned off, and turning it
  on again keeps its keys.
- Refunds made in PayPal, and Stripe chargebacks of venues with their own keys, now
  reach the bill.
- Point and QR charges say "completed" only once the payment is on the bill, and are
  refused when the bill owes less.
- Crypto refunds on Base are checked and completed by themselves after you enter the
  transaction hash. USDC payments come back when the blockchain connection returns.
- At a table where a delivery order ran out of time, guests can still pay the table's bill
  with USDC.
- Guests whose wallet is on another network are asked to switch it, and large bills in
  currencies such as the Indonesian rupiah can be paid with USDC.
- Guests who see no way to pay get a Retry button once staff open the register.
- Points cannot be redeemed while another guest's payment on its way would no longer
  fit the lower total.
- Rewards members get their visit and points also when staff open the bill.

**Invoices and accounting**

- Invoices are saved correctly after a change of point of sale or tax ID, or from
  testing to production. Before, an authorized invoice could fail to be saved.
- Argentine credit notes use the tax of the original invoice, not today's rate. If it
  cannot be confirmed, the credit note is refused.
- A bill refunded in full before its invoice went out is no longer invoiced.
- Sending an invoice again really emails and prints it, and the printed one with CAE and
  QR code comes out even when the receipt was already printed.
- Invoice PDFs show the right date for sales after 21:00 in Argentina.
- Accounting shows a dash and "Try again" when totals could not be loaded, not zeros.
- Payroll stops on an amount it cannot read, instead of leaving that person out.
- Entries, payroll and recurring entries accept larger amounts and a decimal comma.

**Kitchen, printing and menu**

- If your inventory is set to refuse overselling, guests can no longer order more of a
  dish than is left, also for delivery, and the message names the dish.
- The kitchen screen no longer says "Live Updates" while it is offline, and a double tap
  on Start no longer shows an error.
- Food still being prepared stays on the kitchen screen after the guest pays, and
  tickets follow the bill to another table.
- The kitchen screen warns when live updates stop or orders fail to load.
- Tickets keep printing with several dashboard tabs open, and those of a disabled
  printer go to another one. A ticket that waited is dropped once its order is served.
- Tickets, bills and receipts show the venue's time, the counter or delivery, the points
  discount, delivery fee and tip, and what is still due.
- A bill that becomes paid without a new payment prints its receipt within seconds.
- Receipt emails list tax, fees, tips and discounts, so the lines add up to the total.
- If someone else changes the menu while you edit a dish, your save no longer overwrites
  another dish, and a late photo no longer lands on another one.
- Bundles can be ordered again after one of their dishes was deleted and added again.
- Offers for a category show on its dishes, and dishes keep their own translated options.
- The menu opens in its original language for editing, so a translation is never saved
  over it by mistake.
- Imported menus read prices such as `$12.000` and `R$ 45` correctly.
- Pressing Save again after a lost connection no longer adds the same stock twice.

**Reservations, tables and delivery**

- Two guests who book the last tables at the same moment both get one if two are free.
- A table shows as reserved only when its booking is within 12 hours. Later bookings are
  listed with their date.
- The page to cancel a booking names the restaurant, and offers nothing when the booking
  is already cancelled.
- A delivery must be accepted before it can be moved on or marked as delivered. The first
  column in Dispatch is now called "To confirm".
- A change in the floor plan is kept when you leave the editor while it is saving.
- Tables need a name and cannot have a negative number of seats.
- Staff can book every service of the day, also after midnight. Giving a waitlisted party
  a table confirms the booking and tells the guest.
- The same online booking sent twice is one booking, and reminders still go out after you
  turn off new reservations.
- A late guest marked as a no-show can be seated on the original booking.
- Publishing a floor plan again no longer creates copies of its tables with new QR codes.
  Seats and names stay the same in Tables, floor plan and reservations.
- QR codes with a logo are easier to scan, and the print sheet uses your saved style.
- The delivery cart shows automatic offers, so the guest sees the total of the bill. If
  the total goes up during checkout, the guest is asked first.
- An order no longer expires while its USDC payment may still be on its way.
- Emails about cancelled and expired orders say how much the guest already paid.
- Cancelling a delivery sent from a table no longer closes the table's whole bill.
- The public page and the AI waiter quote the fees of your delivery zones.

**Guest pages and sign-in**

- Phone numbers and addresses read in the right order on Arabic pages.
- A guest's profile names each restaurant and uses its currency.
- The unsubscribe page recognises people who unsubscribed on an older version.
- Guests on the restaurant's Wi-Fi no longer block staff or each other, and a whole shift
  can sign in at once.
- A short server failure no longer signs people out. The page waits and loads by itself.
- Guest and dashboard sessions in the same browser no longer sign each other out.
- Search and dietary filters look through the whole menu and ignore accents.
- The cart names a dish that sold out, and says when the venue is closed.
- Special hours and closed dates show on the public page, in the venue's timezone.
- Connection errors, slow payments and the offline page are explained in all 21 guest
  languages.
- The cookie banner no longer covers the cart on phones.
- Administrators can sign in during maintenance and turn it off, and searching users in
  the platform admin works again.
- Old login codes and password emails queued by 1.0.3 are no longer sent once they have
  expired.

**Staff and schedule**

- The staff portal is no longer hidden under the site header, and shows every time in the
  venue's timezone.
- When someone is removed from the team, their coming shifts become open shifts.
- Shifts longer than 24 hours, breaks longer than the shift, shifts outside their week
  and hours that have not been worked yet are refused.
- The same request for time off or to give up a shift is sent only once.
- Direct messages show the name of the other person.
- The weekly schedule shows full names.
- Copying last week into a published week publishes the shifts and tells each person
  once. Pressing it twice no longer duplicates them.
- Clocking in finds the scheduled shift, and corrected hours cannot overlap others.
- Old hours waiting for approval no longer disappear from the review.
- Checklists and shift notes use the venue's day, also after midnight.
- Phone notifications work with more push services, and wait up to 24 hours for a phone
  that is offline.

**Reports, marketing and AI**

- A refund no longer counts as one more payment of its method, and the unpaid bill of a
  cancelled delivery no longer counts as money owed.
- Daily and weekly reports keep arriving after you change the time or one fails.
- Charts for today, yesterday or the last days show the right number of days for venues
  whose day ends after midnight.
- Card payments no longer count as one single customer, and today is compared with the
  same hours of yesterday.
- The daily briefing uses your own opening hours, and can be switched off in the account
  page.
- Guests who turn promotions off show as opted out in the customer list and export.
- Marketing text stays when the AI cannot write a caption, and ideas look at the last 30
  days of sales.
- A temporary bounce no longer blocks an email address for good.
- The AI waiter no longer adds a dish when a guest only asks about it, and understands
  several dishes in one message.
- The AI waiter no longer suggests dishes for an allergy the menu cannot filter on.
- The Director uses the venue's currency, and prepared changes can still be applied when
  you come back within the hour.
- Large menus can be imported from photos, for up to 5 minutes, without paying twice for
  a slow one. AI works with an OpenAI account as the guide describes.
- When the AI is down and you ask the help assistant to contact support, it still shows the
  matching guide, and says that your request was not sent.
- Telegram alerts continue after a group becomes a supergroup.

**Installer, backups and server**

- The installer no longer suggests deleting your data when it finds an existing install,
  and works on servers with strict file permissions. It tries a download again after a
  short network failure.
- A backup missed while the server was off is taken when it starts again. Off-site copies
  leave out unfinished backups.
- Uploaded photos and the business page keep working after you change the domain.
- Alerts fire on the first failed email, undelivered invoice or expired refund.
- The guides for moving to a new server and for saving uploaded files are corrected.
- The Business Page saves only what you changed, keeps new gallery photos and no longer
  loses text typed during a save.
- Labels that were missing in the dashboard, most of them in Spanish, are there, for
  example in the activity log and payroll.
- Menus, dialogs and buttons that were out of reach on phones and tablets can be used.
- Long dialogs scroll, so their buttons can always be reached.
- The business name can no longer be saved empty.

### Other changes

- Updated components: Node.js 26.15.1 in the frontend image, and the libraries for
  S3-compatible storage (AWS SDK), encryption and networking in the backend.
- Settings that never had an effect are gone: the hold duration of reservations and the
  minor curfew in the schedule.
- Guides corrected for email, payments, AI providers, storage, alerts and Argentine
  invoicing.

### Known limits

- **Not tested against the real services:** the changes for Stripe, PayPal, Mercado Pago
  and its terminals, wallets and USDC, ARCA, Telegram, AI providers and receipt printers
  were tested with simulated answers only. Try a small payment, a refund and a printed
  ticket before a busy service.
- The new texts in the guest languages were not reviewed by native speakers.
- Electronic invoicing for Argentina is in beta. PDFs and tickets of invoices issued
  before this version still show a 21% tax split, and a bill invoiced in testing stays
  marked as invoiced in production.
- Refunds use the provider account that is saved now. After you switch accounts, refund
  older payments in the old account's own dashboard.
- Mercado Pago may refuse a correct address for QR charges, notably in the city of Buenos
  Aires. Create a register there and enter its ID. A chargeback of a Point or QR payment
  older than about three months only raises an alert.
- A USDC payment protects its bill against merging and redeemed points for 5 minutes. One
  sent later can still arrive. Voiding a bill during a USDC payment is not blocked.
- Lowering a quantity on a bill does not tell the kitchen once the order is approved.
- If a new bill's order fails to send and staff close the form instead of pressing Create
  again, the order cannot be sent from the bill later.
- After you edit an offer, the discount on open bills is an estimate. It can be off for a
  fixed amount, or when you also changed its dishes.
- A bill with a fractional price in a currency charged without cents may not be payable
  online. Take that payment at the counter. Amounts with three decimals, as in Kuwait,
  are refused.
- If you lower the tax or service rate while a bill is partly paid, the next order on it
  uses the new rate, and guests may have paid more than the new total. The bill then
  counts as paid and no alert says so. Compare its paid amount with its total and refund
  the difference.
- A refund does not take back the points the guest earned with the bill. Correct them
  with "Adjust points" on the customer in the CRM.
- Extra tables that repeated publishing created before are not deleted, because their QR
  codes may be printed. Delete those you do not use.
- Accounting entries, payroll periods and invoices keep the calendar date, not the service
  day.
- The AI waiter tells orders and questions apart with English and Spanish word lists, so
  an unusual sentence can be misread. It is no substitute for asking staff about
  allergies.
- An owner with several venues cannot stop the daily briefing for only one of them.
- `deploy/upgrade-postgres.sh`, needed only for installs from before 1.0.0, does not
  understand comments, extra spaces or `export` on the `COMPOSE_PROJECT_NAME`,
  `DB_USER` and `BACKUP_DIR` lines of `.env`. Write them as `KEY=value` first.
- Guest password resets need a working email provider.
- HTTPS on an IP address instead of a domain, and the Coolify, Dokploy, Render and Railway
  templates, have not been tested on real servers.

### Contributors

Thank you to Marcos Maceo, who wrote the changes in this release.

## [1.1.0](https://github.com/stdevMac/payverge/compare/v1.0.3...v1.1.0) (2026-12-24)

This release is mostly about getting everyday service right: bills, payments,
kitchen tickets, reservations and delivery.

- **Guests** pay the right share of a split bill and can reset a forgotten
  password.
- **Staff** get kitchen tickets for cancelled orders and removed dishes, and
  screens that say when something failed to load.
- **Owners** get online payments recorded even when the provider's notification
  never arrives, and promo codes that work as codes.

### Upgrade notes

The new version changes the database (migration `000001`) when it first starts.
You do not have to do anything for it, but **you cannot simply switch back**:
1.0.3 refuses to start afterwards. Going back means restoring the backup taken
before the upgrade, and losing what was recorded since. The installer takes
that backup for you; see [upgrades.md](self-hosting/upgrades.md#rolling-back).
There are no new required settings.

**Before you upgrade**

- **Decide how long to keep page statistics.** Page views (with IP address and
  browser), page interactions, session summaries and error logs older than
  **90 days** are now deleted, from the first start. To keep them longer, set
  `ANALYTICS_RETENTION_DAYS` in `.env` before you upgrade; `0` keeps them
  forever.
- **Review who may refund.** 1.0.3 refused voids and refunds from all staff,
  even those to whom the owner had granted `bills:refund` or `bills:*`. Those
  grants now work. In Team, remove them from anyone who should not void or
  refund.
- **Empty the offline queue.** 1.0.3 kept actions made without a connection on
  the device and sent them later. Open the dashboard, online, on every device
  that lost its connection, so that it can send them. The new version deletes what
  is left without sending it, and shows a notice there once.
- **Is `.env` a link to another file?** The 1.0.3 installer replaces the link
  with a copy. Fetch the new installer into the install directory first:
  `curl -fsSLO https://github.com/stdevMac/payverge/releases/latest/download/install.sh`
- **Upgrading by hand?** Take a backup first; only the installer does it for you.
  Replace all the deploy files, not only the image version. On Coolify and
  Dokploy, add `ANALYTICS_RETENTION_DAYS` to the backend service yourself if you
  want to change it.

**Right after you upgrade**

- **Reload open dashboard, kitchen and staff tabs** so they use the new version.
- **Set PINs for staff who may void or refund.** Until they have one, they can do
  both without being asked for it. They set it in their profile, or you set it in
  Team; 1.0.3 had no screen for this.
- **Compare PayPal payments recorded by 1.0.3 with your PayPal account.** When a
  notification was lost, 1.0.3 could mark a bill as paid after the guest had
  only approved the payment, without collecting the money. Such bills are not
  corrected. Payments that 1.0.3 recorded this way and PayPal did collect can
  only be refunded in PayPal.
- **Check open bills that staff created with items.** 1.0.3 charged those items
  a second time when the kitchen order was approved. Orders still waiting for
  approval are now charged once, and removing, changing or cancelling their
  dishes works as on new bills. Bills that were already doubled stay doubled.
  Compare them with what was ordered and remove the extra lines, best after the
  food has been served, because removing a line earlier can also take the dish
  off the kitchen order.
- **Check what staff entered while offline.** 1.0.3 sometimes sent it twice: a cash
  payment, a dish or a cash movement could be recorded double, and a bill could
  arrive without its kitchen order. Compare the bills and cash movements of days
  with connection problems.
- **Close old bills that came back.** 1.0.3 put a paid bill back on its table after
  a crypto refund, or a refund or dispute at the payment provider. Such a bill
  stays open: take the payment, or refund the rest and void it, so that new guests
  do not order on it.
- **Enter promo codes again.** 1.0.3 did not save the code of an offer, so the
  offer applied to every guest, and still does. Open each offer that was meant
  to need a code and enter it. Two offers of one venue cannot share a code.
- **Save dated offers once more** if your venue is not on UTC. Offer dates now
  mean whole days in the venue's timezone; older offers keep their old start
  and end until you save them.
- **Save special opening hours again** if you set them through the API. 1.0.3
  stored a special date with its own hours as closed. Dates marked closed in the
  dashboard are right.
- **Watch your payment alerts.** Old online checkouts whose notification was
  lost are now looked up at the provider. Money that was taken is recorded on
  the bill, or refunded with an alert when the bill can no longer take it. A
  PayPal payment the guest approved but that was never collected is collected
  now, if PayPal still allows it and the bill is still open for that amount.
- **Expect some older visits and points.** If a server has several venues and one
  of them switched its CRM off, 1.0.3 could stop recording visits and points for
  the others. Those of bills already paid can now be added, dated when they are
  added.

**What you will notice**

- **Wallet sign-in.** The owner sign-in window has a "Continue with wallet"
  button when crypto is available on the server; 1.0.3 had none.
  `REGISTRATION_MODE` still decides who can create an account.
- **What managers can do.** Managers who may invite staff, which is all of them
  by default, can create sign-in links and reset PINs for staff ranked below
  them, unless that person has a permission the manager lacks.
- **Kitchen tickets.** Cancelling an order prints a void ticket and removing a
  dish prints a change ticket, if the kitchen may already have the original. A
  venue with only a bar printer now gets its kitchen tickets there. Tell your
  kitchen.
- **Changing quantities.** Staff who have a PIN are asked for it, as when they
  remove a dish. Until the order is approved, a new quantity also changes the
  order and its kitchen ticket. After that it cannot be raised on the bill;
  place a new order instead.
- **Refunds on paid bills.** A paid bill stays paid after a refund, dispute or
  chargeback at the payment provider and after a crypto refund, as it already did
  after a refund in the dashboard. Refunded money is no longer counted as unpaid,
  so the collection gap and the unpaid bills list can get smaller, also for past
  dates.
- **Orders on paid bills.** An order that was still waiting when its bill was
  paid can now be approved. Cancelling an order on a paid bill no longer empties
  the bill: its dishes and total stay, and an alert says how much to refund.
  Recording that refund, in the dashboard or at the payment provider, takes the
  cancelled dishes off, closes the alert and leaves the bill paid. Refunding
  first and cancelling afterwards gives the same result. If you win a payment
  dispute on such a bill, the alert returns with the amount.
- **No connection, no saving.** What staff do while a device is offline is no
  longer kept and sent later. They see at once that nothing was saved, the form
  keeps what they entered, and they try again when the connection is back.
- **"Close without payment" is gone.** The server already refused it. Record
  the payment, or void the bill.
- **What staff see.** Staff who may read bills now also see paid amounts,
  payment requests and the void and refund log. By default these are managers,
  servers, hosts and kitchen staff. Buttons a role cannot use are hidden.
- **Payment history.** Week, month, quarter and year now start on the calendar
  date, as in Revenue, so totals differ from 1.0.3.
- **Guest orders while the bill is being paid.** If guests are paying everything
  still owed, a new guest order is refused for up to five minutes after the last
  of them started, so that the bill can close. Staff can still add the order.
- **Special dates also apply to guest orders and delivery.** On a date marked
  closed, guests cannot order from their phone, and delivery that uses the
  venue's opening hours is off. In 1.0.3 only reservations and the public page
  followed these dates. Delivery with its own hours does not follow them.
- **Deliveries** must be accepted before a driver can be assigned.
- **Currencies charged without cents** (such as JPY, CLP, COP or PYG): tax, fees,
  discounts and driver tips are rounded to whole units, so totals can differ
  slightly.
- **Printed menus** in the Atelier style may need another page, because long
  headings get more room.
- **Dish, bundle and offer names** can have at most 255 characters.
- **Marketing consent.** Checking in at a table no longer signs a guest up for
  marketing. Consent recorded by 1.0.3 was left as it is and may not reflect a
  choice the guest made.

**For administrators and integrations**

- `PAYPAL_WEBHOOK_SECRET` is no longer read; remove it from `.env`. PayPal
  events are checked with each restaurant's webhook ID, as before; see
  [payments.md](self-hosting/payments.md#paypal).
- **Photos on your own S3 or CDN address** (`S3_PUBLIC_BASE_URL`): that host
  must send CORS headers, or marketing photos show as failed; see
  [storage.md](self-hosting/storage.md). Photos served from `/media` need
  nothing.
- **Reverse proxies** that replace security headers must allow the camera on the
  scan pages and `blob:` frames for printing invoices; see
  [frontend-config.md](self-hosting/frontend-config.md).
- **Going back to an older release.** The installer now refuses a `--version`
  older than the installed one. Restore the backup instead; see
  [upgrades.md](self-hosting/upgrades.md#rolling-back). `--allow-downgrade`
  overrides this.
- **Staff sign-in API.** Requests from another website answer `403` with the
  code `origin_not_allowed`. Pages on an extra address need it in
  `ALLOWED_ORIGINS`. Scripts that send no `Origin` still work, unless they also
  send a session cookie.
- **Monitoring.** The detailed health report (with `HEALTH_DETAIL_TOKEN`) shows
  the real version instead of `1.0.0` (images you build yourself report `dev`),
  and a failing database is always `unhealthy`, never `degraded`.
- **Orders API.** `items_on_bill` says whether the bill already charges the
  order's items: `true` never charges them again, `false` always charges them.
  Without it, a staff order for exactly the dishes the bill was given in the
  two minutes before counts as already charged.
- **Guest orders API.** An order on a bill whose whole balance is being paid
  answers `409` with the code `bill_payment_in_progress`, also when nothing has
  been paid yet. Send it again with the same `X-Request-Id` a few minutes later;
  see [guest-orders.md](api/guest-orders.md).
- **Business API.** Deleting a venue answers `409` with the code
  `business_has_open_bills` while it has open or partly paid bills; settle or
  void them first. An empty wallet or logo still means "unchanged". To remove
  one, send `clear_settlement_address`, `clear_tipping_address` or `clear_logo`
  as `true`.
- **Payments API.** Reusing an `Idempotency-Key` on a bill for another amount,
  tip or method answers `409`. So does refunding the internal record of an
  online checkout by `alternative_payment_id`; refund it by `payment_id`.
  A request to pay at the counter answers `409` with the code
  `online_checkout_in_progress` while another guest's online checkout holds the
  balance.
- **Switched-off features.** A change blocked by a runtime control, such as
  `fiscal_enabled`, answers `503` with the code `RUNTIME_CONTROL_DISABLED`.
- **Scripts that drive the web pages.** The accessible names of many buttons and
  pickers changed to match the text on screen. Update scripts that find
  controls by name.
- **Development stack only:** the root Compose file now passes on the server
  settings in `.env` that 1.0.3 left out. `PAYMENT_PROVIDER_*_ENABLED=false`,
  copied from the old template, really turns those providers off.

### Security

- The void and refund log of a bill could show refunds of other bills, including
  another venue's. It now lists only its own.
- Guest account responses no longer include the notes and tags staff write about
  a guest.
- Staff must enter their current PIN to change it. Wrong attempts count toward
  the lockout, and PIN changes and resets are recorded.
- Many wrong PINs or passwords sent at the same moment can no longer get past the
  lockout.
- Another website can no longer sign a visitor's browser in as one of its own
  staff members.
- Payment IDs in return addresses are no longer written to the access log.
- Saving settings can no longer change which Telegram chat a venue is linked to.
- When a guest deletes their account during a delivery, the address and contact
  details on that order are erased once it is over.
- Go, its x/net library, dompurify, ws, domutils and css-what are updated to
  patched versions.

### Features

- Guests can reset a forgotten password by email, and sign out from their
  profile.
- One-time staff sign-in links, valid for 10 minutes, for venues without email.
- Staff PINs, and void and change tickets for the kitchen, as described above.
- Invoice PDFs can be downloaded and printed from the dashboard.
- Owners can remove a payout wallet or the logo in the settings.
- A deleted account can be restored within 30 days with
  `admin restore-account`; see
  [admin.md](self-hosting/admin.md#restoring-a-deleted-account).

### Fixes

**Payments and bills**

- Guests can order from their phone after part of the bill is paid. Before, only
  staff could add to such a bill.
- Guests can ask to pay at the counter for any total. Before, about one in nine
  totals (for example 37.37) gave an error.
- Guests who split a bill each get their own online checkout, and their share
  is no longer reduced by what others already paid. A points discount is shared
  fairly between them.
- An online checkout that a guest leaves open no longer blocks other payments on
  the bill for up to 24 hours. It keeps its amount reserved for 5 minutes, and
  the guest who opened it can switch to USDC or the counter at once. Another
  guest who asks to pay at the counter meanwhile is told to try again in a few
  minutes. If the old checkout is paid later and no longer fits, it is refunded
  and staff get an alert.
- A failed status check no longer shows a taken payment as failed, and guests on
  the same network no longer block each other's payments.
- Opening a venue page no longer uses up the limit on delivery orders, so guests on
  the same network are not refused at checkout.
- A PayPal payment that the guest only approved no longer marks the bill as paid,
  and PayPal payments found after a lost notification can be refunded.
- A USDC transfer in progress is remembered when the guest reloads the page,
  also across this upgrade. One sent in time but reported late is still applied;
  one sent too late raises an alert.
- A guest who reloads the bill page while an online payment is still being
  confirmed keeps seeing its status, instead of only the offer to pay again.
- A crypto refund no longer fails because the network node is unreachable, and a
  mistyped transaction hash can be corrected until the transfer is found. A
  confirmed one is recorded even when the table has a new bill or part of the
  invoice was already credited; then only the rest of the invoice is credited.
- Lines of bills created by staff on 1.0.3 can be changed and removed. Before,
  this failed with "Bill item not found".
- Visits and loyalty points appear as soon as a bill is paid at the counter,
  instead of up to 15 minutes later.
- Points redeemed on a bill that ends without being paid go back to the guest,
  also when staff clear the table, close an empty bill or a delivery is written
  off. If the food left on a bill costs less than its points discount, the guest
  gets the points above it back.
- A bill that becomes paid because an unpaid order was cancelled, or because the
  tax or service rate was lowered, now gets its closing time and its automatic
  invoice, and split shares and cash requests still waiting on it end. A bill with
  nothing left on it gets no invoice.
- Merging two tables ends the split shares and cash requests still waiting on the
  bill that goes away.
- A card dispute that is won or grows after staff refunded the rest of the payment
  no longer counts the refunded part again.
- A guest who orders at the moment a visit is recorded for the same table no
  longer gets an error after a one second wait.
- The alert after a refund at the payment provider says that the bill is already
  up to date. Before, it asked staff to reverse the refund by hand.
- A second order cancelled on the same paid bill no longer fails while the first
  refund alert is open.
- A card refund interrupted by a restart or a database error can be finished:
  choose "Refund payment" again after 5 minutes. Payverge asks the provider first,
  so the guest is not refunded twice, and an alert names refunds nobody finished.
  Before, the payment stayed blocked for good. A refund or dispute that the
  provider reports meanwhile is no longer lost.
- A short database error while a split share is being paid no longer takes the
  guest's payment off the bill, and a share paid twice by card is refunded even
  if the first try fails.
- An online payment that was refunded automatically is no longer counted again
  when the bill is reopened.
- An invoice issued after a refund and its waiting credit note no longer
  subtract the same cancelled dishes twice.
- If the tax authority's answer to an invoice was lost and the bill was refunded
  since, Payverge looks the invoice up. If it was authorized for another amount,
  Payverge cannot take it over: an alert names it and asks you to credit it at
  the tax authority by hand.

**Kitchen, printing and menu**

- Changing the quantity of a bundle also changes its dishes on the kitchen ticket,
  until the order is approved.
- Unprinted tickets of a cancelled order are not printed any more. Discounts and
  bundle headings no longer appear on kitchen tickets.
- The kitchen screen stays awake again after the tablet was locked or showed
  another app.
- Paid deliveries print their kitchen ticket at once.
- A kitchen ticket is no longer lost when the server restarts or the database
  fails while it is being queued. It prints when the server is back. After 30
  minutes it does not print by itself any more: staff get an alert and can still
  send it from the recent print jobs. Tickets that got stuck in 1.0.3 do not
  come out by themselves after the upgrade either.
- Item prices of 10,000 and above are accepted.
- Renaming a category keeps its dishes, and failed menu imports no longer hang.

**Reservations and delivery**

- A free delivery order in a venue with online payment goes to the kitchen when
  it is accepted. Before, it waited 15 minutes for a payment of 0.
- Walk-ins can be seated at a table that is only booked for later.
- Times after midnight can be booked, and cancelling gives the table back.
- Guests can order, and delivery on the venue's opening hours works, until a
  service that runs past midnight ends, and in every opening period of the day.
  Before, guest ordering used only one period of the current day.
- The public page and the table page show the right open or closed state after
  midnight, on special dates and in every opening period of the day.
- Asked about opening hours after midnight, the AI waiter names last night's
  hours while that service is still running, not "closed today".
- A new reservation is prefilled with the next free time at venues that close at
  or after midnight. Before, the form showed a date two weeks ahead.
- Payment history and reservation lists cover the whole day when clocks change.

**Accounting, marketing and staff**

- Payroll periods, recurring entries and copied schedules follow the venue's
  calendar days. Resuming a paused recurring entry no longer posts the periods
  it missed.
- Pausing and resuming a recurring entry on the day it was posted no longer stops
  it for good. Entries that got stuck this way in 1.0.3 continue by themselves.
- Quarter and year sales exports work, and ledger and payroll exports list every
  row exactly once.
- The sales CSV gives times in the venue's timezone and names it in a new last
  column. Before, times were in UTC.
- The invoice list filters by the venue's days, so an invoice issued on the
  evening of 31 December is listed in December.
- Manual entries of venues in New Zealand, Tonga, Samoa and Kiribati count on
  the chosen date. Before, they could count on the next day. Entries already
  saved are not changed.
- Daily charts no longer repeat a day where clocks change at midnight, as in
  Chile, and the monthly charts in the platform admin no longer skip months at
  the end of a month.
- The notice of a new shift names the venue's date, and overnight shifts keep
  their end time when clocks change.
- Argentine invoices: *monotributo* customers with a CUIT get a class A invoice,
  credit notes match the invoice they correct, and class B customers without a
  tax ID are sent as final consumers.
- Marketing posts can be marked as ready and approved. In 1.0.3 this failed.
- Staff stay signed in when they reload their home page after signing in.
- Staff notifications reach devices signed up in the staff app.
- Shifts can be created on servers reached over plain `http` in the local
  network.
- Staff alerts on Telegram are no longer sent twice when Telegram is slow.

**Installer and backups**

- `install.sh --force` keeps the quotes around your own passwords and secrets.
  Before, one with `$` or ` #` could change and lock Payverge out of its
  database. It also keeps a source install building from source.
- The installer reads comments, extra spaces and Windows line ends in `.env` as
  Docker Compose does, and checks the settings before it changes anything.
- An `.env` that is a link to another file stays a link after an upgrade.
- A backup that fails, for example on a full disk, removes its partial files at
  once. Before, they filled the disk until the next run.
- `restore latest` and the clean-up of old sets ignore sets that you renamed.
- A database password can contain spaces, quotes and backslashes.
- The installer stops early when a port is taken.

**Accessibility and server**

- When the API runs on its own host (`API_URL` on another domain), browsers no
  longer block recording payments, voids, refunds, bill changes that need a PIN,
  parts of the AI waiter chat and guests' requests to pay at the counter.
- Dialogs, pickers and switches work better with screen readers and the
  keyboard, and small text has more contrast.
- The QR and room scanners can use the camera, and the map on a venue's contact
  tab loads.
- AI buttons are hidden when no AI model is configured.
- The guest menu and bill open when the browser blocks site data.
- In older browsers the "offline" banner goes away when the connection is back.
- iPhones no longer zoom in when a guest taps a small text field.
- Venue and staff names that start with an emoji show it as their initial.
- Emails are retried for 24 hours (`EMAIL_OUTBOX_TTL_HOURS`) when the mail server
  is down; 1.0.3 gave up after 81 minutes. Sign-in codes and password reset links
  are not sent any more once they have expired, nor reservation reminders once
  the reservation time has come.

### Other changes

- Node 26.14, Go 1.27.5 and other dependency updates. PostgreSQL stays on 18.7
  with a refreshed image.
- Self-hosting guides corrected for first sign-in, backups, PayPal, AI spending
  caps and proxies.

### Known limits

- Lowering a quantity on a bill does not tell the kitchen once the order is
  approved.
- If a new bill's order fails to send and staff leave that screen, the order
  cannot be sent from the bill later.
- A bill with a fractional price in a currency charged without cents may not be
  payable online. Take that payment at the counter.
- If you lower the tax or service rate while a bill is partly paid, the next order
  on it uses the new rate, and guests may have paid more than the new total. The
  bill then counts as paid and no alert says so. Compare its paid amount with its
  total and refund the difference.
- If you merge bills that have an offer, changing or removing a dish afterwards can
  apply the offer twice or to every dish. Check the total before the guests pay.
- A refund does not take back the points the guest earned with the bill. Correct
  them with "Adjust points" on the customer in the CRM.
- `deploy/upgrade-postgres.sh`, needed only for installs from before 1.0.0, does not
  understand comments, extra spaces or `export` on the `COMPOSE_PROJECT_NAME`,
  `DB_USER` and `BACKUP_DIR` lines of `.env`. Write them as `KEY=value` first.
- Guest password resets need a working email provider.
- Electronic invoicing for Argentina is in beta.
- The Coolify, Dokploy, Render and Railway templates have not been tested on
  those platforms.

### Contributors

Thank you to Marcos Maceo, who wrote the changes in this release (including
[#91](https://github.com/stdevMac/payverge/pull/91),
[#93](https://github.com/stdevMac/payverge/pull/93) and
[#118](https://github.com/stdevMac/payverge/pull/118)). Dependabot contributed
[#84](https://github.com/stdevMac/payverge/pull/84) and
[#85](https://github.com/stdevMac/payverge/pull/85).

## [1.0.3](https://github.com/stdevMac/payverge/compare/v1.0.2...v1.0.3) (2026-11-24)


### Fixes

* **deps:** clear the security audit failing CI since 30 Oct ([#70](https://github.com/stdevMac/payverge/issues/70)) ([1e940bd](https://github.com/stdevMac/payverge/commit/1e940bda6e688c05809a01fa2ee98c255fd4075f))
* **deps:** Go 1.27.4, Postgres 18.7, Node 26.13 and the November minor/patch rollup ([#81](https://github.com/stdevMac/payverge/issues/81)) ([0d4fe8c](https://github.com/stdevMac/payverge/commit/0d4fe8c05572e1cba417638c2abdf868ddb8472b))
* **deps:** Sentry 11, framer-motion 14 and TypeScript 6.0 ([#82](https://github.com/stdevMac/payverge/issues/82)) ([68bd180](https://github.com/stdevMac/payverge/commit/68bd1808ce7a3a26b4a206164c17de65e04450f2))

## [1.0.2](https://github.com/stdevMac/payverge/compare/v1.0.1...v1.0.2) (2026-10-11)


### Fixes

* **deploy:** forward media rate limits and AI retention settings to the backend ([c13a9c9](https://github.com/stdevMac/payverge/commit/c13a9c9cc938320de3196f44d687e46f8d326b22))
* **deploy:** require a domain at the installer prompt, withdraw HSTS on trial names and flag an unreachable install ([a291d0c](https://github.com/stdevMac/payverge/commit/a291d0c4afc50dadaf468f8fb4d66f4c935bc636))
* **deps:** Caddy 2.11.7, and the October minor and patch dependency updates for the backend and frontend, including fast-copy 4.1.2 ([GHSA-jggr-w7fw-pc2j](https://github.com/advisories/GHSA-jggr-w7fw-pc2j)) ([#37](https://github.com/stdevMac/payverge/pull/37), [#45](https://github.com/stdevMac/payverge/pull/45))


### Other changes

* **self-hosting:** pin manual installs to a release tag and correct the proxy-trust defaults ([5116e8c](https://github.com/stdevMac/payverge/commit/5116e8c5531908ff87c6567785db8add68aefb07))

## [1.0.1](https://github.com/stdevMac/payverge/compare/v1.0.0...v1.0.1) (2026-10-11)


### Fixes

* **chat:** cap message and announcement length ([6268185](https://github.com/stdevMac/payverge/commit/6268185dcfcfcc06804ed8f57d30c5dfaff3afa6))
* **config:** accept loopback http PUBLIC_URL in the production instance check ([0760dde](https://github.com/stdevMac/payverge/commit/0760dde7bb379aa05f0321cfb7cb46d0bef57282))
* **dashboard:** let staff demo sign-in reach the venue ([cabe42e](https://github.com/stdevMac/payverge/commit/cabe42e0bf7679f1a4264476eb1a9abc13e200a9))
* **demo:** refuse outside image URLs and hide fiscal invoicing on the public demo ([b134f1c](https://github.com/stdevMac/payverge/commit/b134f1cb543fedc01c06ec16498f22336ba8e82c))
* **security:** address CodeQL hardening findings ([a626083](https://github.com/stdevMac/payverge/commit/a626083a1c0e3cd7d30b2fa0b42ae07bf8f52098))
* **security:** keep API keys out of logged outbound HTTP errors ([b360dc3](https://github.com/stdevMac/payverge/commit/b360dc3d9b71732aa6f6402fc50532fe53646356))


### Other changes

* correct guides that drifted from the tree ([1bcf1bb](https://github.com/stdevMac/payverge/commit/1bcf1bb97d57b6ebdfd3f1d44b9b928959332108))
* **deploy:** forward documented secrets and fix operator skills ([7bf82df](https://github.com/stdevMac/payverge/commit/7bf82dfbf000d20a901b4d49f6a6f04863fb2f85))
* remove pre-release private-history residue ([44d46e6](https://github.com/stdevMac/payverge/commit/44d46e6a86bc1ffe98678a6fb3d63a213ff8443a))
* **site:** confirm six landing launch gates for v1.0.0 ([338620c](https://github.com/stdevMac/payverge/commit/338620c7ee8a848fbb69fea13f629a72e117048a))
* **site:** qualify the language claim and add robots.txt ([a5bcf81](https://github.com/stdevMac/payverge/commit/a5bcf81a7001c6f6051a3cdcf75d75960bb14eed))

## [1.0.0] - 2026-10-09

Payverge's first public release under the Apache License 2.0. The system was
built for, and run in, production restaurant operations during 2025 and 2026,
and is now an open, community-maintained project. This release publishes the
whole platform as a single initial commit.

### Upgrade notes

This is the first public release, so a new install needs no upgrade step.
These notes are for **installs from before the first public release**, which
were built from pre-release source and run PostgreSQL 15.

- **PostgreSQL 18.** Release 1.0.0 runs PostgreSQL 18, and the backend
  refuses to start on any other major ("postgres major version X does not
  match the genesis baseline's Y"). Moving the data is a one-time step; see
  [docs/self-hosting/upgrades.md](self-hosting/upgrades.md#postgresql-18).
  - *Installer installs:* fetch the 1.0.0 `deploy/install.sh` first (an
    older local copy has no PostgreSQL 18 guard), then upgrade with it.
    Keep a copy of the deploy files you run now first: versions before 1.0.0
    cannot be downloaded, and the installer keeps the cached images as
    `<version>-pg15` because a pre-release install pinned to 1.0.0 shares
    that tag. It
    stops before starting anything and names `deploy/upgrade-postgres.sh`,
    which dumps with 15, restores into 18 in a new `pgdata` volume and checks
    every table's row count. The 15 data stays in the `db` volume, so rolling
    back means returning to the previous deploy files and that volume (or the
    pre-upgrade backup). It loses what was written on 18, and the 18 copy is
    refused afterwards until it is removed.
  - *Coolify / Dokploy:* there is no automatic guard. PostgreSQL 18 refuses to
    start on the old data (nothing is overwritten), so dump with the previous
    version first and restore after deploying.
  - *Render and other managed databases:* upgrade the database to 18 with the
    provider's tool before deploying. Render does not upgrade an existing
    database when `deploy/platforms/render/render.yaml` changes.

### Security

- **Email log provider.** `EMAIL_PROVIDER=log` no longer writes message content
  (reset links, login codes, invitation links) to the server log. Content is
  logged only with `EMAIL_LOG_CONTENT=true`, which production startup refuses
  unless explicitly allowed.
  The forgot-password, staff-login and MCP invite copy no longer claims the
  link or code is in the log.
- **Access log and observability.** Query secrets and capability tokens in URL
  paths (bill, guest table, space-scan, reservation codes) are redacted by route
  template, with a raw-path fallback for unmatched routes. Error logs, error
  ingest context and auth log lines use the route template instead of the raw
  path. The health detail token is accepted only as a Bearer header.
- **SSE connection caps.** Guest table and AI-waiter streams are limited per IP
  and in total, and refuse with a shared `sse_connection_limit` error.
- **Admin MCP allowlist.** The MCP admin token reaches only allowlisted routes,
  and blank or variant `error_log` sources are treated as untrusted.

### Platform

- **Guest experience over QR codes.** Digital menus with allergen information,
  table ordering, live bill view, bill splitting and tipping, public restaurant
  storefront pages, reservations, and delivery ordering with order tracking.
- **21 guest locales**, plus an operator console in English and Spanish
  (including an Argentine Spanish variant), all declared in a single locale
  registry and checked for parity in CI.
- **Owner and staff console.** Overview dashboard, menu management, tables and
  floor spaces, bills, cash register and counter service, a kitchen display
  system (KDS), receipt printing, reservations with a waitlist,
  delivery zones and drivers, inventory with recipe-based stock deductions,
  CRM, loyalty, staff scheduling with role-based permissions, accounting and
  analytics.
- **Fiscal invoicing** for Argentina (ARCA) for venues that need it.
- **Notifications** by email, Telegram and Web Push.

### AI in restaurant operations

- **AI waiter**: answers guests in their language, grounded in a snapshot of
  the current menu, with tool calls validated on the server.
- **Operations assistant and director console** for owners. The director
  console works in four steps: propose, preview, apply, and undo.
- **Guardrails** for personal data, allergens and alcohol; a **cost ledger**
  with daily spend caps per business, for guest traffic and for the whole
  instance, on by default whenever an LLM provider is configured; and an
  **offline evaluation harness** with recorded fixtures.

### Payments

- A payment plugin system with **Stripe**, **PayPal** and **MercadoPago**.
  Webhooks are signature-verified and fail closed.
- **USDC payments** verified on-chain, where one transfer can settle at most
  one bill.
- Server-authoritative amounts, with money stored as integer cents. Refunds
  are owner-only by default, and an `Idempotency-Key` header deduplicates
  retried refund requests. Staff who are given refund rights are asked for
  their manager PIN only once they have set one, so set the PIN before
  granting the right. Up to 1.0.3 the server refused voids and refunds from
  all staff; after upgrading past it, `bills:refund` and `bills:*` grants that
  staff already hold take effect, so review them first.

### Payment and fiscal safeguards

- Provider reversals are bound to the provider recorded on the payment and fail
  closed on a payment lookup error; cross-tenant reversals are rejected and a
  return capture already on the ledger is never refunded twice.
- A refund, dispute or reversal webhook that arrives before its payment is
  recorded is no longer acknowledged and lost: it gets `503` with
  `Retry-After` and is applied once the payment lands. After 48 hours it is
  acknowledged with a warning and a payment-review alert, including when the
  provider stops redelivering (a background sweeper expires it). Disputes are
  covered even though Stripe and PayPal dispute payloads name no bill
  (Stripe, PayPal, MercadoPago).
- Fiscal jobs: attempt recording is a compare-and-set on the lock holder and is
  serialized per series, stale same-number voucher claims are superseded, the
  attempted-voucher reconcile fails closed on AFIP errors, and credit notes of
  credit notes are refused.

### Self-hosting

- Runs with **zero third-party accounts**. A production instance starts with
  only `PUBLIC_URL`, `DB_PASSWORD`, `JWT_SECRET_KEY` and `PLUGIN_SECRET_KEY`
  set, plus `ADMIN_EMAIL` and `ADMIN_PASSWORD` for the first platform admin.
  Everything else is an optional integration that switches on when it is
  configured. The guides in [docs/self-hosting/](self-hosting/) cover each one.
- Object storage is optional: uploads go to a local volume by default
  (`STORAGE_DRIVER=local`). `STORAGE_DRIVER=s3` uses any S3-compatible
  service (AWS S3, MinIO, Cloudflare R2, Garage) through `S3_ENDPOINT`.
- Email delivery is optional: with no provider configured, transactional mail
  is written to the server log (`EMAIL_PROVIDER=log`). SMTP, Resend and
  Postmark send real mail.
- Payment providers and LLM providers are optional. The AI features work with
  OpenRouter or any OpenAI-compatible endpoint (`LLM_BASE_URL`), such as
  Ollama, vLLM or LiteLLM. USDC verification uses the public Base RPC unless
  `RPC_URL` points somewhere else.
- There is no subscription billing: every business has every feature, with
  no plans, trials or paywalls. The only lock on a business is the server
  administrator's suspend or close.
- `REGISTRATION_MODE` controls sign-up: `invite` (the default), `open` or
  `closed`. The first platform admin is created on boot from `ADMIN_EMAIL`
  and `ADMIN_PASSWORD`, and the server binary has `admin` and `demo`
  maintenance commands.
- A production preflight refuses to start with unsafe or incomplete
  configuration, such as placeholder or published secrets, and checks each
  optional integration only when it is configured.
- Instance identity and branding (`PRODUCT_NAME`, `LOGO_URL`, `SUPPORT_EMAIL`
  and related settings) come from configuration, and the public
  `/api/v1/instance` endpoint serves them.
- **One-line installer.** `deploy/install.sh` is attached to every GitHub
  release as install.sh. It downloads that release's deploy files, checks
  them against `SHA256SUMS`, writes `.env` with fresh random secrets, starts the stack and
  prints the first admin's one-time password. The same script upgrades an
  install (`--version X.Y.Z`) after taking a backup set.
- **Production deploy files** in [deploy/](../deploy/README.md): a Docker
  Compose stack in which Caddy obtains and renews Let's Encrypt certificates
  automatically (or uses its own CA for a `localhost` trial), PostgreSQL has
  no route out, and nightly database and upload backups run by default.
  Optional profiles add off-site copies through rclone, MinIO storage and a
  one-shot restore job, and a Cloudflare variant of the Caddy configuration
  is included.
- **Release images** on GitHub Container Registry,
  ghcr.io/stdevmac/payverge-backend and ghcr.io/stdevmac/payverge-frontend,
  for linux/amd64 and linux/arm64, with SBOM and SLSA provenance
  attestations and keyless cosign signatures. They
  carry no deployment-specific settings, so one image serves any domain.
- The root `docker-compose.yml` builds the same stack from source for
  development and for testing changes.
- An empty database bootstraps from a genesis schema and then applies numbered
  migrations on startup.
- Optional WhatsApp support is available only in builds made with
  `-tags whatsapp`. Those builds include GPL-3.0 code and are never published
  as release images.

### For developers and agents

- A monorepo with more than 8,000 Go test functions and 10,000 Jest test
  cases, plus Playwright end-to-end specs.
- `AGENTS.md`, `CLAUDE.md` and compact code maps, so coding agents can work in
  the codebase safely.
- `tools/payverge-admin-mcp`: a Model Context Protocol (MCP) server for
  administering an instance from MCP-compatible agents.
- Agent playbooks in `.claude/skills/` for self-hosters and contributors:
  `setup-and-deploy`, `upgrade`, `troubleshoot`, `configure-restaurant`,
  `rebrand`, `add-locale` and `add-payment-integration`.

### Project

- Licensed under Apache-2.0. Contributions use the Developer Certificate of
  Origin; there is no CLA. The Payverge name and logo are covered by
  `TRADEMARKS.md`.
- Community files: contributing guide, code of conduct, security policy,
  support guide, issue and pull request templates, and governance and release
  documentation.

[1.0.0]: https://github.com/stdevMac/payverge/releases/tag/v1.0.0
