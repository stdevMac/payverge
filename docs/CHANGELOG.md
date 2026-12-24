# Changelog

All notable changes to Payverge are documented here, newest first. GitHub
Releases are the canonical release notes; this file mirrors them. The format
and versioning rules are described in
[docs/governance/RELEASING.md](governance/RELEASING.md), and the project
follows [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Fixes

- **Two guests paying the same split share.** The second payment no longer counts
  towards the bill, not even for a moment. Before, it could fill the bill: the
  automatic invoice was issued too early, and the last guest's own payment could be
  refunded. The second payment is still refunded automatically.
- **Removing a payment from a closed bill.** When Payverge takes a double payment off
  a bill and the table or counter already has a new one, the old bill stays closed, as
  before. Staff now get an alert that names both bills and the missing amount. Before,
  nothing said that money was missing.
- **Receipts.** A bill that becomes paid because an order was approved or cancelled,
  with no new payment, now prints its receipt within seconds.
- **Offers on merged bills.** Changing or removing a dish after a merge no longer
  applies an offer twice or to the dishes of the other bill. Bills merged before this
  version keep the old behaviour: check their total before the guests pay.
- **Late kitchen tickets.** A ticket that had to wait for a printer is dropped once its
  order is ready or served. After an upgrade from 1.0.3, such a ticket could still
  print.
- **Old login codes and password emails.** Codes and links queued by 1.0.3 are no longer
  sent once they stopped working: after 10 minutes for a staff login code, 1 hour for a
  password reset and 24 hours for an email confirmation. No email is sent more than 24
  hours after it was queued.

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
