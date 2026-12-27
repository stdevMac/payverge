# Argentina — AFIP/ARCA electronic invoicing (factura electrónica)

Payverge can issue real AFIP/ARCA‑authorized electronic invoices (factura A/B/C and
notas de crédito) for Argentine businesses. This guide is the operator + deployer
setup path. The fiscal engine is **dark by default** and only activates per business
once credentials are uploaded, validated, and the worker is enabled.

> **Audience:** restaurant operators in Argentina (and the engineer deploying the
> backend). On‑chain/crypto rails are unrelated to fiscal issuance — fiscal is a
> separate, AFIP‑facing subsystem.

---

## How it works (one paragraph)

When a bill is fully paid, the backend enqueues a `fiscal_jobs` row. A background
worker claims due jobs, resolves the business's per‑business AFIP provider
(decrypting the stored certificate), authenticates against **WSAA**, requests a
**CAE** via **WSFEv1** (`FECAESolicitar`), and persists an authorized
`fiscal_receipt` with the CAE, receipt number, and the official AFIP QR. Refunds
enqueue a **nota de crédito**. A status‑reconciliation path (`FECompConsultar`)
re‑checks receipts that failed transiently. Everything is idempotent and retried
with backoff; nothing is issued unless AFIP actually returns an authorization.

### Durable receipt delivery (Wave 4)

**Guest factura access (Wave A):** dine-in guests can receive the factura via (a) the optional email captured in the fiscal identity form at checkout (`fiscal_customer_email`, first link in the delivery recipient chain), (b) the printed thermal ticket with CAE/número/QR when a receipt print job runs after authorization, and (c) the guest bill thank-you page (`GET /guest/bill/:bill_token/fiscal-receipt` status JSON + `.../fiscal-receipt/pdf` stream).

Authorization and customer delivery are **decoupled**. When an issue receipt is
persisted as `authorized`, the same DB transaction inserts independent
`fiscal_delivery_tasks` rows for channels **`artifact`** (protected PDF/QR
upload), **`email`**, and **`print`**. A leased **fiscal delivery worker**
(`FISCAL_DELIVERY_WORKER_INTERVAL_SECONDS`, `FISCAL_DELIVERY_WORKER_CONCURRENCY`)
claims due tasks with `FOR UPDATE SKIP LOCKED`, executes the channel, and applies
bounded exponential backoff with jitter. Terminal failures go **`dead`** after
`max_attempts` (default 8) or on permanent validation errors.

**Operator recovery**

- Dashboard shows per-channel badges (pending / in progress / sent / failed).
- `POST .../fiscal/delivery-tasks/:taskId/retry` (`fiscal:retry`) requeues a dead
  channel with a new idempotency salt and writes a `fiscal_delivery_task_requeued`
  audit event. Double-click is safe.
- Full re-send (`.../receipts/:id/resend`) requeues all channels for that receipt or
  credit note, every time it is asked for, and returns an error if it could not.
- The ticket with the CAE is a print job of its own (`source_type = fiscal_receipt`),
  next to the receipt printed at payment. Credit notes are not printed: they go out by
  email, and their PDF is on the Invoices page.

**SLO / observability**

- Metrics: `payverge_fiscal_delivery_pending`,
  `payverge_fiscal_delivery_oldest_age_seconds`,
  `payverge_fiscal_delivery_*_total` / `_duration_seconds` by channel.
- Target: email/artifact delivery within a few minutes of authorization under
  healthy transports; page when oldest pending age exceeds ~30m or dead-letter
  rate spikes.
- A coarse `SweepUndeliveredReceipts` remains only to drain **legacy** rows that
  predate delivery tasks (skipped when any task exists for the receipt). Retire
  it when `CountLegacyUndeliveredAuthorizedReceipts == 0` in production.

---

## Prerequisites (operator, one‑time, on AFIP/ARCA)

1. **CUIT** of the business (responsable inscripto, monotributo, or exento).
2. **A digital certificate for web services.** In AFIP's *Administración de
   Certificados Digitales*, generate a CSR, obtain the `.crt`, and keep the matching
   private key (`.key`). This is the cert Payverge uses to sign the WSAA Login Ticket
   Request — it is **not** your AFIP website password.
3. **Authorize the web service** `wsfe` (Facturación Electrónica) for that
   certificate/computador fiscal in *Administrador de Relaciones de Clave Fiscal*.
4. **Register a Punto de Venta (point of sale)** of type *Web Services* in
   *Comprobantes en línea / ABM de Puntos de Venta*. Note the PoS number.

Without steps 3 and 4, WSAA login or `FECAESolicitar` will reject — validation
(below) surfaces the exact AFIP error.

---

## Operator setup in Payverge

1. **Fiscal → Settings**: choose mode, environment, enter CUIT, tax condition
   (`monotributo` / `responsable_inscripto` / `exento`), and the point of sale.
   - **Mode**: `off` (no issuance), `manual` (operator issues from the receipts
     page), `automatic_non_blocking` (issue on paid bill; a failure never blocks the
     guest).
   - **Environment**: `sandbox` (AFIP **homologación** / WSHOMO — use this first) or
     `production` (live AFIP).
2. **Fiscal → Credentials**: upload the `.crt` and `.key` (or a combined `.pem`).
   The key is encrypted at rest (AES‑GCM, see deployment below) and is **never**
   shown again — only a fingerprint + expiry are displayed.
3. **Validate**: press *Validate*. Payverge performs a live `FEDummy` health check +
   a WSAA login round‑trip and flips `setup_status` to **ready** on success, or
   shows the AFIP/transport error inline on failure (status stays not‑ready).
4. Once `ready`, paid bills issue automatically (in an automatic mode) or can be
   issued/credited from **Fiscal → Receipts**.

`setup_status` progression: `draft → credentials_set → ready`.

### Changing the setup later

ARCA numbers invoices from 1 again for each CUIT, environment and point of sale.
Each stored invoice keeps the ones it was issued under.

- **Sandbox to production**: save `production`, upload the production certificate
  (ARCA does not accept the sandbox one there), then *Validate* again. The change
  applies at once, without a restart. From 1.4.0 on, a bill that was invoiced only
  in sandbox can get its real invoice. Sandbox invoices are then hidden from guests
  and left off printed tickets. An older invoice whose environment is not known
  still blocks a second one.
- **Credit notes** are only issued for invoices of the current CUIT and
  environment. An older production invoice needs its earlier setup back, or a
  credit note made by hand at ARCA. A sandbox invoice needs none.
- **Unfinished jobs**: when a production number was sent and its answer was lost
  before the CUIT or environment changed, the job stops with
  `attempt_under_other_issuer`. Look the number up at ARCA, or put the earlier
  setup back and retry. Payverge does not send a second invoice on its own.

### Invoice letter

| Emitter | Customer | Letter |
|---|---|---|
| monotributo / exento | any | C |
| responsable inscripto | responsable inscripto or monotributo, with a CUIT/CUIL | A |
| responsable inscripto | anyone else, or no CUIT/CUIL | B |

Class A for monotributo customers comes from
[RG 5003/2021](https://biblioteca.afip.gob.ar/dcp/REAG01005003_2021_05_31), art. 20,
which replaced art. 15 inc. a of RG 1415. The same article requires a legend about
the fiscal credit on those documents; the PDF and the printed ticket carry it.

ARCA's receptor table (annex 3.1 of the
[WSBFEv1 developer manual](https://www.arca.gob.ar/ws/documentacion/manuales/WSBFEV1-ManualParaElDesarrollador.pdf))
allows conditions 1 (responsable inscripto) and 6 (monotributo) on class A only, so
a B to such a customer without a CUIT/CUIL is sent as consumidor final (5).

---

## Deployment / configuration (engineer)

Set these in the **root `.env`** (compose only forwards declared vars):

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `PLUGIN_SECRET_KEY` | **Yes, for fiscal** | — | 32‑byte key that encrypts uploaded certificates/keys at rest. If unset in production, credentials cannot be decrypted and **every fiscal job fails**. Shared with the plugin‑secrets subsystem. |
| `FISCAL_WORKER_INTERVAL_SECONDS` | No | `10` | Worker sweep interval. |
| `FISCAL_WSAA_URL` | No | AFIP host by env | Override the WSAA endpoint (testing/staging). |
| `FISCAL_WSFE_URL` | No | AFIP host by env | Override the WSFEv1 endpoint (testing/staging). |
| `FISCAL_AR_CF_ID_THRESHOLD_CENTS` | No | `1_000_000_000` (ARS 10,000,000, RG 5700/2025) | Factura B unidentified-consumidor-final identification threshold in int64 cents. Inclusive (`>=`). |

AFIP endpoints resolved automatically from the per‑business `environment`:

| | Homologación (sandbox) | Production |
|---|---|---|
| WSAA | `wsaahomo.afip.gov.ar` | `wsaa.afip.gov.ar` |
| WSFEv1 | `wswhomo.afip.gov.ar` | `servicios1.afip.gov.ar` |

### Turn fiscal on for the server

A fresh install ships with the `fiscal_enabled`
[runtime control](../runbooks/runtime-launch-controls.md) **off**. Until a
platform administrator turns it on, every fiscal change (saving settings,
uploading credentials, validating, issuing) answers 503 and the dashboard says
invoicing is switched off on this server. Reading existing data keeps working.

Signed in as a platform administrator, call
`PUT /api/v1/admin/runtime-controls/fiscal_enabled` from your own `PUBLIC_URL`
origin:

```json
{
  "enabled": true,
  "owner": "your-name",
  "reason": "Set up ARCA invoicing",
  "expires_at": "2100-01-01T00:00:00Z"
}
```

After `expires_at` the control counts as off again.

### Rollout order (important)

1. Provision `PLUGIN_SECRET_KEY` (production: a real 32‑byte secret, not the dev
   fallback), and [turn fiscal on](#turn-fiscal-on-for-the-server).
2. Deploy the **backend first** (the worker + routes), then the frontend.
3. The worker always runs — gate the rollout **per business** instead: keep each
   business's fiscal `environment` on **homologación** until the e2e (below) is
   green for at least one real test CUIT, then switch that business to production.
   Watch logs + the `payverge_fiscal_*` metrics.

> **Data‑compat note:** the receipt's `provider_receipt_id` stores the AFIP
> comprobante key (`type-pos-number`) used by status reconciliation. Receipts issued
> before migration 000002 have no `environment` and `issuer_tax_id`; they are told
> apart from a voucher with the same number by their CAE, and a case that cannot be
> decided stops with an error for a person.

### Observability

Prometheus series (gated like the rest of `/metrics`):
- `payverge_fiscal_receipts_total{status}` — outcomes by terminal/transition status.
- `payverge_fiscal_job_attempts_total{action}` — attempts by action.
- `payverge_fiscal_jobs_queue_depth` — current due backlog.

Alert if `queue_depth` climbs steadily (worker stuck) or
`fiscal_receipts_total{status="failed_permanent"}` rises (systemic rejection).

---

## Homologación (sandbox) end‑to‑end — the production gate

Before enabling production issuance, run the build‑tagged e2e against WSHOMO with a
real test CUIT cert/key. It runs the full real flow — `FEDummy` → WSAA login →
`FECompUltimoAutorizado` → `FECAESolicitar` — and asserts a real CAE comes back.
**Do not enable `production` for any business until this is green.**

```bash
cd backend
FISCAL_HOMO_CUIT=20123456789 \
FISCAL_HOMO_POS=1 \
FISCAL_HOMO_CERT_PATH=/abs/path/test.crt \
FISCAL_HOMO_KEY_PATH=/abs/path/test.key \
go test -tags afip_homo -run TestAFIPHomologacionE2E -v ./internal/fiscal/providers/ar/
```

Without the `afip_homo` tag (and the env vars) the test is excluded from the normal
suite, so CI never needs AFIP connectivity.

---

## Troubleshooting

- **"Electronic invoicing is switched off on this server"** (503
  `RUNTIME_CONTROL_DISABLED`) → the `fiscal_enabled` runtime control is off or
  expired. See [Turn fiscal on for the server](#turn-fiscal-on-for-the-server).
- **Validation fails with a WSAA error** → the certificate isn't authorized for
  `wsfe`, or clock skew, or wrong CUIT. Re‑check AFIP steps 2–3.
- **`FECAESolicitar` rejects (e.g. 10016)** → the point of sale isn't registered for
  web services, or a field is malformed. The job ends as
  `failed_permanent` with the AFIP code/message, and is listed under **Needs
  attention** on the Invoices tab, where it can be retried. If you settled it at ARCA
  by hand, use **Mark as resolved** there.
- **An authorized invoice is wrong (customer or letter)** → issue a full
  credit note, then use **Issue corrected invoice** on the bill in **Issue
  invoice**.
- **Jobs pile up, nothing issues** → `PLUGIN_SECRET_KEY` is missing/invalid so
  credentials can't be decrypted (the startup log warns loudly), or the backend
  isn't running the current build (the worker always starts as of this version).
- **Receipt stuck `failed_retryable`** → a transient AFIP/transport error; the
  worker backs off and retries, and a status check reconciles via `FECompConsultar`.
