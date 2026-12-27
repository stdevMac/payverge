# Guest payments

Guests pay a bill by card through Stripe, PayPal or MercadoPago, or in USDC on
Base. Each restaurant connects its own provider account in the dashboard
(**Payments & apps**); only the owner can connect, change or switch off a
provider, not a manager. The money goes straight to that account, and Payverge
takes no fee. The wallet that receives USDC is set in
**Settings → Payments & Taxes**. As the operator of the instance you only
provide the platform pieces: webhook secrets, the OAuth apps behind the
"Connect" buttons, and an RPC for USDC.

Nothing here is required. With no provider configured, guests can still ask
for the bill and pay at the table, and restaurants can record cash and card
payments by hand.

All variables are in [configuration.md](configuration.md#guest-payments).

## URLs the providers call

Replace `pay.example.com` with your `DOMAIN`. Every path below is public and
routed through Caddy to the backend.

| Provider | Path | Method | What it is |
|---|---|---|---|
| Stripe | `/api/v1/webhooks/stripe` | POST | Payment events for guest bills. |
| Stripe | `/api/v1/stripe/oauth/callback` | GET | Redirect URI of the Stripe Connect app. |
| PayPal | `/api/v1/webhooks/paypal` | POST | Payment events. |
| PayPal | `/api/v1/webhooks/paypal/return`, `/cancel` | GET | Where PayPal sends the guest back. Set by the backend per order; nothing to configure. |
| MercadoPago | `/api/v1/webhooks/mercadopago` | POST | Payment notifications. The backend also sets it as `notification_url` on every preference. |
| MercadoPago | `/api/v1/webhooks/mercadopago/return` | GET | Where MercadoPago sends the guest back. |
| MercadoPago | `/api/v1/mercadopago/oauth/callback` | GET | Redirect URI of the MercadoPago app. |
| Telegram | `/api/v1/webhooks/telegram` | POST | Not a payment route; listed because it shares the group. |

The webhook routes are registered even when no secret is set. When no secret is
configured the backend answers `503 Webhook configuration unavailable`, and a
bad signature gets `401`; either way the provider retries, and no payment is
marked paid without proof.

## Webhook secrets

For each webhook the backend collects a list of secrets and accepts the
request when the signature matches any of them:

1. **Per-restaurant secret.** When a restaurant pasted a webhook signing
   secret in its payment settings (`webhook_secret`, plus
   `webhook_secret_previous` during a rotation), only those are used.
2. **Instance secrets.** Otherwise the backend uses the environment, in this
   order, each followed by the same name with `_PREVIOUS` appended:
   - Stripe: `STRIPE_CONNECT_WEBHOOK_SECRET`, `STRIPE_PLUGIN_WEBHOOK_SECRET`,
     `STRIPE_WEBHOOK_SECRET`.
   - MercadoPago: `MERCADOPAGO_WEBHOOK_SECRET`,
     `MERCADOPAGO_WEBHOOK_SECRET_PREVIOUS`.
3. **Stripe accounts connected by OAuth** use the instance secrets first and
   still accept a leftover per-restaurant secret, because Connect events are
   signed with the platform's endpoint secret.

PayPal has no shared signing secret. Its events are verified with the webhook ID
each restaurant saves, see [PayPal](#paypal).

To rotate an instance secret without dropping events, move the old value to
`NAME_PREVIOUS`, put the new one in `NAME`, run `docker compose up -d`, switch
the provider over, and remove `NAME_PREVIOUS` once the provider's retry window
has passed.

Source: `resolvePluginWebhookSignatures` in
`backend/internal/handlers/plugin_handlers.go`.

## Production activation

Card providers are fail-closed in production. In production mode (`--production`,
`ENV=production`, `ENV=prod` or `APP_ENV=production`, which the deploy stack
uses) Stripe and PayPal stay switched off until you set their switch to
`true` in `.env`:

```sh
PAYMENT_PROVIDER_STRIPE_ENABLED=true
PAYMENT_PROVIDER_PAYPAL_ENABLED=true
```

Then run `docker compose up -d` and `bash install.sh --check`.

Turn a provider on only after you have tested it end to end in that
provider's own sandbox (Stripe test mode, PayPal sandbox) with your own test
merchant account: connect a restaurant, take a payment, refund it, and check
the webhook arrives. Do this on a separate test instance that does not run in
production mode. A production server refuses Stripe test keys (`sk_test_`,
`rk_test_`, `pk_test_`) and PayPal sandbox accounts, because a test card would
settle a real bill. The tests in this repository do not replace that check.

How the switch behaves (source: `PaymentProviderStartsEnabled` in
`backend/internal/plugins/payment_contract.go`):

| Value | Production | Development |
|---|---|---|
| unset or empty | off | on |
| `true` (any case) | on | on |
| anything else, e.g. `false` | off | off (kill switch) |

While a provider is off, the boot-time registry sync marks it inactive in the
plugin catalog, so it is not offered to restaurants. Payments that had already
started are exempt from the switch: their webhooks, refunds and status checks
keep working, also when a restaurant turns the provider off itself. A change takes effect on the next
backend restart (`docker compose up -d`). A platform admin who has
overridden a plugin's active flag in the admin dashboard keeps that override;
the boot-time sync does not change it.

`PAYMENT_PROVIDER_MERCADOPAGO_ENABLED` works differently: when it is unset
or empty, MercadoPago is active in every mode (it is the default card rail).
Set it to `false` (any value other than `true`) to turn MercadoPago off. Test
it in the MercadoPago sandbox (test users) before restaurants rely on it.

Cash and USDC are not behind these switches.

## Stripe

Two ways for a restaurant to connect:

- **Manual keys.** The restaurant pastes its own secret key and the signing
  secret of a webhook endpoint it created in its own Stripe dashboard,
  pointing at `https://pay.example.com/api/v1/webhooks/stripe`. No instance
  configuration is needed. When a restaurant changes both its secret key and
  its publishable key, the saved webhook secret of the old account is dropped
  and the new one must be entered.
- **Connect (OAuth).** The "Connect Stripe" button needs a Stripe Connect
  platform account of yours:
  1. In Stripe, enable Connect (Standard accounts) and add
     `https://pay.example.com/api/v1/stripe/oauth/callback` as a redirect URI.
  2. Create a **Connect** webhook endpoint at
     `https://pay.example.com/api/v1/webhooks/stripe` ("Events on connected
     accounts").
  3. Set `STRIPE_SECRET_KEY`, `STRIPE_CONNECT_CLIENT_ID` (`ca_...`) and
     `STRIPE_CONNECT_WEBHOOK_SECRET` in `.env`, then `docker compose up -d`.

Subscribe the endpoint to at least `checkout.session.completed`,
`checkout.session.async_payment_succeeded`,
`checkout.session.async_payment_failed`, `checkout.session.expired`,
`payment_intent.succeeded`, `payment_intent.payment_failed`,
`charge.refunded`, `charge.dispute.created`, `charge.dispute.funds_withdrawn`,
`charge.dispute.funds_reinstated`, `charge.dispute.closed` and, for Connect, `account.application.deauthorized`.

## PayPal

Each restaurant brings its own PayPal REST app; there are no instance-wide
PayPal credentials. In the PayPal developer dashboard, for the app and the
environment (sandbox or live) in use:

1. Copy the app's client ID and client secret.
2. Add a webhook pointing at
   `https://pay.example.com/api/v1/webhooks/paypal`, subscribed to the
   `Checkout order` and `Payment capture` events and to
   `Customer dispute created`. Without that last one Payverge cannot tell staff
   about a dispute.
3. Copy the webhook ID PayPal shows for it.

Enter all three in the restaurant's PayPal settings. Events are checked against
that webhook ID, so without the right one PayPal payments are not confirmed by
webhook. The optional brand name is what guests see at PayPal; without one they
see `PRODUCT_NAME`.

## MercadoPago

- **Manual.** The restaurant pastes its access token and the webhook secret
  from its own MercadoPago application. When it changes both its access token
  and its public key, it must enter the webhook secret of the new account too.
- **OAuth.** For the "Connect MercadoPago" button, create a MercadoPago
  application of yours with the redirect URI
  `https://pay.example.com/api/v1/mercadopago/oauth/callback`. Set
  `MERCADOPAGO_CLIENT_ID`, `MERCADOPAGO_CLIENT_SECRET` and
  `MERCADOPAGO_WEBHOOK_SECRET`.

In both cases, open **Webhooks** in that MercadoPago application and register
`https://pay.example.com/api/v1/webhooks/mercadopago`, exactly like that, with
these events:

- **Order**, for Point terminals and in-person QR codes, and their refunds.
- **Chargebacks**, so that disputed payments leave the bill and staff are told.

Payments from the guest page need no event here: each checkout tells
MercadoPago its own notification address. If **Payments** is on as well, those
extra notices are acknowledged and change nothing.

Without the webhook a Point or QR payment is recorded only while the charge
window is open, or later by the payment check that runs in the background, and
its refunds and chargebacks made in MercadoPago do not reach Payverge at all.

A chargeback notice names only the payment and the MercadoPago account. Payverge
matches a Point or QR payment through its order, which MercadoPago serves for
about three months. When it finds no match, it answers `503` and, after 48 hours,
raises a payment-review alert on the bill; correct that bill by hand.

Point and QR charges are always in the currency of the MercadoPago account.
Payverge refuses them when the restaurant uses another currency.

The first QR charge registers a store and a register ("caja") in the
restaurant's MercadoPago account, at the address in its Payverge settings.
MercadoPago only accepts city and state names from its own list. That list has
towns of Buenos Aires province but not the city of Buenos Aires, so a correct
address there can be refused. If MercadoPago refuses the address, correct it, or
create a store and a register in MercadoPago and enter the register's external
ID in the restaurant's MercadoPago settings. A store that Payverge
registered before keeps the address it had; change it in MercadoPago.

The platform fee (`marketplace_fee`) is always 0.

## USDC on Base

USDC payments need no provider account. The guest's wallet sends USDC to the
restaurant's address, and the backend checks the transfer on chain.

- `RPC_URL` is the backend's RPC. The public `https://mainnet.base.org` works
  for a trial; use a private RPC (Alchemy, QuickNode, your own node) in
  production, because public endpoints rate-limit.
- `PUBLIC_RPC_URL` is what browsers use. It is public by definition: never
  put a keyed RPC URL there.
- A production install accepts only Base mainnet. Test USDC is free, so it could
  settle real bills: with a Sepolia `RPC_URL` the backend stops at startup. To
  try test USDC, run the development stack from the repository root (its
  `docker-compose.yml`) with `NETWORK=baseSepolia` and a Sepolia
  `RPC_URL`.
- A transfer counts after `USDC_MIN_CONFIRMATIONS` blocks (3). A reorg
  reconciler rechecks paid transfers for `REORG_FINALITY_WINDOW_MIN` minutes.
- For a USDC refund, you send the USDC from your own wallet and paste the
  transaction hash in the bill's refund panel. The backend only reads the
  chain: it never holds a key or moves funds. The payment is marked refunded
  once the transfer is confirmed.
- A submitted refund hash is locked once its transaction is found on chain.
  While the node has no transaction for it (a typo, or a transfer the wallet
  replaced), the bill's refund panel accepts a corrected hash. An RPC outage
  never fails a refund; it stays in "Confirming" and is checked again.

## Checking that it works

Not run for these docs (needs provider accounts and a public domain):

```sh
docker compose logs backend | grep -i webhook     # signature failures are logged
```

In the provider's dashboard, send a test event to the endpoint. A `2xx`
means the signature matched, `401` means the secret is wrong, and `503` means
no secret is configured.

Failed webhooks (every provider's) have no screen in the admin UI. Review
them through the API with a platform-admin token, or with the
`payverge_list_failed_webhooks` / `payverge_ack_failed_webhook` tools in
[tools/payverge-admin-mcp](../../tools/payverge-admin-mcp/README.md):

| Method and path | What it does |
|---|---|
| `GET /api/v1/admin/webhooks/failed` | lists failed events across providers (`?limit=1..200`, default 50) with provider, event type and error |
| `POST /api/v1/admin/webhooks/:id/acknowledge` | marks one failed event as ignored (optional JSON `{"reason": "..."}`); it is not retried |

There is no retry endpoint. Fix the cause (usually the secret), then resend
the event from the provider's dashboard.

### Payments whose webhook never arrives

Every minute the backend asks the provider about up to 50 checkouts that have
been open for more than 30 minutes, least recently checked first. A captured
payment is recorded under the same id and amount its webhook would carry, so a
late webhook does not count it twice. A PayPal order the guest approved is
captured only while the bill can still take it. A captured payment that cannot
be applied (closed bill, wrong amount or currency) is refunded at the provider
and raises a payment-review alert, as with webhooks. Checkouts still unpaid
after 30 days are marked expired.

### Which day a refund counts on

Every refund counts on the day Payverge records it: one made from the bill, one
made in the provider's dashboard, in full or in part, and the money a dispute
takes. When a dispute is won, the money counts again on the day it comes back.
The day of the sale keeps what was sold, so a day that is closed in your books
does not change.

Provider refunds and disputes recorded before 1.4.0 stay on the day of the sale,
because their own date was not stored. Revenue of past days does not move when
you upgrade. Tip figures and the number of payments of past days can change,
because refunded tips and refunds are no longer counted.

### Refunds and disputes that arrive before the payment

Providers do not deliver events in order. A refund, a dispute or a dispute
reversal can reach Payverge before the event for the payment it applies to,
for example when a restaurant refunds from the Stripe dashboard while the
payment event is still being retried. Payverge does not drop such an event:

- When the event names one of the restaurant's bills and the payment is not
  on that bill yet, or it is a dispute for a payment Payverge has not
  recorded (Stripe and PayPal dispute events often name no bill), the backend answers `503 Capture not recorded yet; retry
  later` with `Retry-After: 300`. The provider redelivers it on its own
  schedule, and the first delivery after the payment is recorded is applied
  once. A `503` from this path in the provider's dashboard is expected, not a
  misconfiguration.
- While it waits, the event's `webhook_events` row has status
  `retry_pending`. It does not appear in `GET /api/v1/admin/webhooks/failed`,
  and it counts in `payverge_payment_webhook_processing_failures_total` with
  `reason="capture_pending"`, which the
  [alert rule](../runbooks/alerts.md#1-payment-webhook-failures) excludes.
- The wait is bounded at 48 hours, inside the providers' redelivery window
  of about three days. Age is measured from the provider's signed event
  timestamp (Stripe `created`, PayPal `create_time`) or the first time
  Payverge stored the event, whichever is older. MercadoPago's
  `date_created` is not covered by its signature, so MercadoPago events are
  aged from first-seen only. Past the bound the event is acknowledged with
  `200`, a warning is logged, the counter
  `payverge_payment_webhook_unsupported_actions_total{action="capture_pending.expired"}`
  is incremented and a payment-review alert is raised in the dashboard: on
  the bill when the event named one, otherwise on the restaurant (resource
  type `webhook_event`). Nothing was applied to the ledger: reconcile it by
  hand against the provider's dashboard.
- If the provider stops redelivering before the bound, a background sweeper
  (every 15 minutes) expires `retry_pending` rows older than 48 hours the
  same way, so the alert is raised even without another delivery.
- If Payverge itself refunded the payment because the bill could not take it
  (for example the bill was already settled), the provider's refund event is
  acknowledged straight away.
- MercadoPago notifications carry only an id; the backend fetches the
  payment's current state. A payment refunded before its approval was ever
  recorded is never reported as approved again, so such an event ends at the
  48-hour acknowledgement and alert.
- A refund that names no bill of the restaurant is acknowledged as before:
  Payverge's own charges always carry the bill reference, so it is a charge
  Payverge did not create.

To see events waiting for their payment:

```sql
SELECT id, provider, event_type, status, error, created_at, received_at
FROM webhook_events
WHERE status = 'retry_pending'
ORDER BY created_at;
```

### Card refunds that were interrupted

If the server stops or the database fails while a card refund is running, the
payment is shown as "Refund not finished" and the money may or may not have gone
back. Choose **Refund payment** on the bill again, at least 5 minutes after the
first attempt. Payverge asks the provider first:

| The provider says | Payverge |
|---|---|
| refunded | records the refund; no money moves |
| paid, nothing refunded | sends the same refund again and records it |
| anything else, or no answer | refunds nothing and raises a payment-review alert |

After about 15 to 30 minutes an unfinished refund raises that alert on its own.
In the last case, check the payment in the provider's dashboard. If you refund it
there, the provider's event updates the bill.

A refund or dispute event that arrives while a refund of the same payment is
running is answered `503` with `Retry-After: 300` and counted with
`reason="capture_pending"`. Payverge books it when it comes back, or finds it
already booked.

Source: `deferPluginWebhookUntilCaptureRecorded` and
`SweepExpiredPluginCapturePendingWebhooks` in
`backend/internal/handlers/plugin_webhook_capture_pending.go`.

To be alerted when webhooks fail, see the
[alert runbook](../runbooks/alerts.md#1-payment-webhook-failures).
