# Payverge

[![CI](https://github.com/stdevMac/payverge/actions/workflows/ci.yml/badge.svg)](https://github.com/stdevMac/payverge/actions/workflows/ci.yml)
[![CodeQL](https://github.com/stdevMac/payverge/actions/workflows/codeql.yml/badge.svg)](https://github.com/stdevMac/payverge/actions/workflows/codeql.yml)
[![License](https://img.shields.io/github/license/stdevMac/payverge)](LICENSE)
[![Latest release](https://img.shields.io/github/v/release/stdevMac/payverge)](https://github.com/stdevMac/payverge/releases/latest)

Payverge is a self-hostable restaurant system with AI built into real
operations. Guests scan a QR code, order, split the bill and pay. Staff run
the floor, the kitchen display, reservations and delivery. Owners get an AI
waiter for guests, an ops assistant for the shift and a director console that
proposes changes they preview and apply. Payments go through Stripe, PayPal,
MercadoPago or USDC on-chain, and Argentine venues can issue ARCA (AFIP)
fiscal receipts (beta).

It is a Go/Gin + PostgreSQL 18 backend and a Next.js 16 frontend, shipped as
Docker images with a one-command installer.

To try it without installing anything, use the **[live demo](https://demo.payverge.io/)**:
enter a seeded restaurant as the owner, as kitchen or waiter staff, or as a
guest at a table, no sign-up. Anyone can see what you change there, and it all
resets every night at 03:00 UTC. To run a public demo of your own, see
[docs/self-hosting/public-demo.md](docs/self-hosting/public-demo.md).

## Screenshots

Captured from a local [`--demo` install](#local-trial). The venues and their
data are fictional. The AI screens show what an install with no model key
shows. The staff AI screens are stamped to say no model is connected; the
guest helper says so itself. How these were made and how to
recapture them: [docs/assets/screenshots/README.md](docs/assets/screenshots/README.md).

<table>
<tr>
<td width="50%" valign="top"><a href="docs/assets/screenshots/storefront-desktop.png"><img src="docs/assets/screenshots/storefront-desktop.png" alt="Venue storefront with the venue name over a grill illustration and buttons to book, see the menu or call"></a><br><sub><b>Storefront.</b> <code>/</code> is the venue page when one venue is primary.</sub></td>
<td width="50%" valign="top"><a href="docs/assets/screenshots/dashboard-overview.png"><img src="docs/assets/screenshots/dashboard-overview.png" alt="Owner dashboard overview with takings today, open bills, orders and a daily briefing"></a><br><sub><b>Owner dashboard.</b> Takings, open bills and the day's briefing.</sub></td>
</tr>
</table>

Guest, on a phone:

<table>
<tr>
<td width="20%" valign="top"><a href="docs/assets/screenshots/guest-menu.png"><img src="docs/assets/screenshots/guest-menu.png" alt="Guest QR menu on a phone with dishes, allergen tags, an active offer and a cart bar"></a><br><sub><b>QR menu.</b> Allergens, offers and the cart.</sub></td>
<td width="20%" valign="top"><a href="docs/assets/screenshots/guest-cart.png"><img src="docs/assets/screenshots/guest-cart.png" alt="Guest cart with three dishes, the automatic discount and a Place Order button"></a><br><sub><b>Cart.</b> Discounts apply before the order is sent.</sub></td>
<td width="20%" valign="top"><a href="docs/assets/screenshots/guest-bill-split.png"><img src="docs/assets/screenshots/guest-bill-split.png" alt="Split bill panel offering split equally, pay for my items or a custom amount"></a><br><sub><b>Split the bill.</b> Equal shares, by item, or a custom amount.</sub></td>
<td width="20%" valign="top"><a href="docs/assets/screenshots/guest-payment.png"><img src="docs/assets/screenshots/guest-payment.png" alt="Payment options on the bill with the pay at counter tender"></a><br><sub><b>Payment choice.</b> Pay at the counter works with no processor connected.</sub></td>
<td width="20%" valign="top"><a href="docs/assets/screenshots/guest-receipt.png"><img src="docs/assets/screenshots/guest-receipt.png" alt="Thank-you receipt after paying at the cashier with the paid items and total"></a><br><sub><b>Receipt.</b> Shown as soon as staff record the payment.</sub></td>
</tr>
</table>

Staff and owner:

<table>
<tr>
<td width="33%" valign="top"><a href="docs/assets/screenshots/kitchen.png"><img src="docs/assets/screenshots/kitchen.png" alt="Kitchen screen with tickets waiting for approval and approved tickets with allergen tags"></a><br><sub><b>Kitchen.</b> Approve guest tickets, then cook.</sub></td>
<td width="33%" valign="top"><a href="docs/assets/screenshots/tables.png"><img src="docs/assets/screenshots/tables.png" alt="Tables list with status, covers, server and current bill for each table"></a><br><sub><b>Floor and tables.</b> Live status and open bills.</sub></td>
<td width="33%" valign="top"><a href="docs/assets/screenshots/menu-editor.png"><img src="docs/assets/screenshots/menu-editor.png" alt="Menu builder showing a category of dishes with prices and allergen tags"></a><br><sub><b>Menu editor.</b> Two languages, allergens, offers.</sub></td>
</tr>
<tr>
<td width="33%" valign="top"><a href="docs/assets/screenshots/reservations.png"><img src="docs/assets/screenshots/reservations.png" alt="Reservations screen with covers today, the next arrival and the booking list"></a><br><sub><b>Reservations.</b> Covers, waitlist and arrivals.</sub></td>
<td width="33%" valign="top"><a href="docs/assets/screenshots/delivery.png"><img src="docs/assets/screenshots/delivery.png" alt="Delivery configuration with cash on delivery, fee, minimum order and prep time"></a><br><sub><b>Delivery.</b> Own zones and drivers.</sub></td>
<td width="33%" valign="top"><a href="docs/assets/screenshots/admin.png"><img src="docs/assets/screenshots/admin.png" alt="Platform admin dashboard with businesses, users, payment volume and system health"></a><br><sub><b>Admin.</b> Platform health, queues and workers.</sub></td>
</tr>
</table>

AI, on an install without a model key:

<table>
<tr>
<td width="33%" valign="top"><a href="docs/assets/screenshots/ai-waiter-guest.png"><img src="docs/assets/screenshots/ai-waiter-guest.png" alt="Guest menu helper chat with no model connected: it says it is not an AI and answers from the menu"></a><br><sub><b>AI waiter, no model key.</b> It becomes a menu helper that says it is not an AI.</sub></td>
<td width="33%" valign="top"><a href="docs/assets/screenshots/ai-waiter-dashboard.png"><img src="docs/assets/screenshots/ai-waiter-dashboard.png" alt="AI waiter settings with the assistant name, priority mode and instructions, stamped as no model"></a><br><sub><b>AI waiter settings.</b> Name, tone and guardrails.</sub></td>
<td width="33%" valign="top"><a href="docs/assets/screenshots/director-console.png"><img src="docs/assets/screenshots/director-console.png" alt="Director console answering that it lacks the data, stamped as no model configured"></a><br><sub><b>Director console, no model key.</b> It says what data it lacks instead of making up an answer.</sub></td>
</tr>
</table>

## Features

| Area | What you get |
|---|---|
| Guest ordering | QR menus per table, multi-language guest UI (21 locales), allergen and dietary info, ordering from the table |
| Bills and payments | Bill splitting (by item, equal shares, custom amounts), tips, receipts, Stripe / PayPal / MercadoPago plugins, USDC payments verified on-chain |
| Kitchen and floor | Kitchen display (KDS), table and space layout, staff roles with per-permission RBAC, shared-terminal PIN clock-in, thermal printing |
| Reservations | Public booking pages, availability, confirmation emails |
| Delivery | Delivery zones, drivers, order tracking |
| Back office | Menu management, inventory and recipes, CRM, loyalty, analytics, accounting exports |
| Fiscal | ARCA/AFIP electronic receipts for Argentina, beta ([docs/fiscal/](docs/fiscal/)) |
| AI | AI waiter, ops assistant, director console, menu AI ([docs/ai/](docs/ai/README.md)) |
| Self-hosting | One-command install, runtime configuration (one image for any domain), local or S3 storage, SMTP or API email, any OpenAI-compatible LLM |

## AI in real restaurant operations

The AI features ran against real service, so they are built around one rule:
the model never decides a fact, a price or an action on its own. Prices come
from the menu snapshot, tool calls are validated server-side, director changes
are previewed and can be undone, and every AI feature has a daily budget and a
no-model fallback.

- [docs/ai/README.md](docs/ai/README.md): the surfaces, the design rule, what
  happens with no model configured, and the known gaps.
- Per feature: [AI waiter](docs/ai/ai-waiter.md),
  [ops assistant](docs/ai/ops-assistant.md),
  [director console](docs/ai/director-console.md),
  [menu AI](docs/ai/menu-ai.md).
- Cross-cutting: [providers](docs/ai/providers.md),
  [cost and budgets](docs/ai/cost-and-budgets.md),
  [guardrails](docs/ai/guardrails.md), [evals](docs/ai/evals.md).

AI is optional. Without a provider, everything else works and the AI
surfaces are hidden or fall back. To turn it on, see
[docs/self-hosting/ai.md](docs/self-hosting/ai.md) (OpenRouter, Ollama, vLLM
or any OpenAI-compatible endpoint).

## Architecture

```
browser ──> Caddy (TLS, one origin)
              ├── /api/v1/*, /media/*  ──> backend  (Go, Gin, GORM) ──> PostgreSQL 18
              └── everything else      ──> frontend (Next.js 16)  ──(server-side)──> backend
```

- [docs/architecture/overview.md](docs/architecture/overview.md), then
  [request flow](docs/architecture/request-flow.md),
  [money flow](docs/architecture/money-flow.md),
  [realtime (SSE)](docs/architecture/realtime.md),
  [plugins](docs/architecture/plugins.md) and
  [data and migrations](docs/architecture/data-and-migrations.md).
- [docs/adr/](docs/adr/README.md): the decisions behind the shape of the
  system.
- [docs/code-tour.md](docs/code-tour.md): eight stops through the code that
  matters most, in about twenty minutes.

## Quick start

### Install on a server

You need a Linux server with Docker Engine and the Compose plugin, and a domain
pointing at it. Download the installer from the latest release, read it, run
it:

```sh
curl -fsSLO https://github.com/stdevMac/payverge/releases/latest/download/install.sh
less install.sh
bash install.sh
```

It asks for the domain and the admin email, writes `.env` with fresh secrets,
starts the stack behind Caddy with a Let's Encrypt certificate, and prints the
admin password once. `bash install.sh --check`, in the install directory, tells
you at any time whether everything works. Everything else
(flags, upgrades, backups, restore, Cloudflare, building from source) is in
[deploy/README.md](deploy/README.md).

### Manual compose

The installer only automates [`deploy/docker-compose.yml`](deploy/docker-compose.yml).
To do it by hand, take `deploy/` from a release (the
`payverge-deploy-<version>.tar.gz` asset, or a clone checked out at its tag;
`main` can be ahead of the newest release), fill in `.env.example` as `.env`,
and run `docker compose up -d`. See
[deploy/README.md § Configuration](deploy/README.md#configuration).

### Managed platforms

Templates for Coolify, Dokploy, Render and Railway are in
[`deploy/platforms/`](deploy/platforms/README.md). They have not been tested on
those platforms yet; see [docs/self-hosting/platforms.md](docs/self-hosting/platforms.md)
for how they differ from the compose stack.

### Local trial

With the installer downloaded as above:

```sh
bash install.sh --domain localhost --admin-email you@example.com --demo
```

From a clone of this repository, check out the
[newest release](https://github.com/stdevMac/payverge/releases/latest) tag and
run the copy in `deploy/` instead. On `main`, add `--build`: its deploy files
can be ahead of the released images.

```sh
./deploy/install.sh --domain localhost --admin-email you@example.com --demo
```

Caddy serves `https://localhost` from its own local CA; see
[deploy/README.md § Local trial](deploy/README.md#local-trial) for trusting it
and for alternate ports.

### Where things live

| URL | What it is |
|---|---|
| `/dashboard` | Operator sign-in and your venues. Sign in with the admin email and the password the installer printed. |
| `/` | Your published venue page. With several published venues it lists them; set `PRIMARY_VENUE` to pin one. A new venue is published as soon as you create it; until then, `/` sends you to `/dashboard`. |
| `/b/<slug>` | Any published venue's page. |
| `/t/<code>` | A table's QR code target: menu, ordering, bill and payment. |
| `/business/<id>/dashboard` | A venue's dashboard. |
| `/admin` | Platform admin. |

## Configuration

Every setting is an environment variable. Start with
[deploy/README.md § Configuration](deploy/README.md#configuration), then the
topic pages in [docs/self-hosting/](docs/self-hosting/):
[every setting](docs/self-hosting/configuration.md),
[payments](docs/self-hosting/payments.md),
[reverse proxies](docs/self-hosting/reverse-proxies.md),
[admin and signups](docs/self-hosting/admin.md),
[storage](docs/self-hosting/storage.md),
[email](docs/self-hosting/email.md) (`EMAIL_PROVIDER` is `log`, `smtp`,
`resend` or `postmark`; Resend needs `EMAIL_API_KEY`,
`RESEND_WEBHOOK_SECRET` and every other setting in its
[recipe](docs/self-hosting/email.md#resend)),
[AI providers](docs/self-hosting/ai.md),
[frontend runtime config](docs/self-hosting/frontend-config.md),
[WhatsApp](docs/self-hosting/whatsapp.md).
A running instance reports its effective, non-secret configuration at
`GET /api/v1/instance`.

## Agentic layer

Payverge can be set up and run with help from AI agents, not only inside the
product:

- [`tools/payverge-admin-mcp`](tools/payverge-admin-mcp/README.md): a
  dependency-free MCP server that gives Claude Code, Claude Desktop, Codex,
  Cursor or any MCP client tools to configure a restaurant and diagnose an
  instance. Every write previews first.
- [`.claude/skills/`](.claude/skills/): playbooks a coding agent follows to
  install, configure a restaurant, rebrand, add a locale, add a payment
  integration, upgrade and troubleshoot.
- [docs/agents/README.md](docs/agents/README.md): how the in-app AI, the MCP
  tools and the skills fit together.

Contributors working with a coding agent should read [AGENTS.md](AGENTS.md)
(and [CLAUDE.md](CLAUDE.md) for Claude Code).

## Development

Requirements: Docker, Go (version in `backend/go.mod`), Node (version in
`.nvmrc`).

Full stack from this checkout (development mode):

```sh
cp .env.example .env
```

Nobody can sign in yet: sign-up asks for an invite code and there is no admin.
In `.env`, set `ADMIN_EMAIL`, `ADMIN_PASSWORD` (at least 12 characters, not a
common one) and `DEMO_DATA=true` for sample restaurants. Then start the stack
and sign in at http://localhost:3000/dashboard:

```sh
docker compose --env-file .env up -d --build
```

To sign up through the form instead, mint an invite code with
`docker compose exec -T backend /app/server invite create`. More in
[docs/self-hosting/admin.md](docs/self-hosting/admin.md).

The frontend is on http://localhost:3000 and proxies `/api/v1` and `/media` to
the backend on http://localhost:8080. PostgreSQL is internal to compose.
Health checks:

```sh
curl http://127.0.0.1:8080/api/v1/health/live
curl http://127.0.0.1:8080/api/v1/health/ready
curl http://127.0.0.1:3000/api/health
```

Backend (`backend/`):

```sh
make dev-db       # PostgreSQL in Docker on 127.0.0.1:5432, for run-dev
make run-dev      # dev server on :8080 with development defaults, on dev-db
make run          # the same server, configured only by your environment
make quick-test   # -short suite, no race detector (fast loop)
make test         # -short suite with -race, as CI runs it (no Docker)
make test-docker  # every test, including the Testcontainers suites (needs Docker)
make lint         # golangci-lint
make fmt          # gofmt
make eval-offline # offline AI evaluation suites
```

The compose stack's PostgreSQL has no host port, so `make run-dev` uses its own
(`make dev-db`). Stop the compose backend first; both listen on port 8080.
Export `ADMIN_EMAIL` and `ADMIN_PASSWORD` before `make run-dev` to get an account.

Frontend (`frontend/`):

```sh
npm install
npm run dev        # :3000
npm run lint
npm run typecheck
npm run test       # Jest
npm run build
```

Docs are a plain Markdown tree under `docs/` with no build step; start at
[docs/README.md](docs/README.md). For the repository conventions (money wire
contract, migrations, performance gate, hygiene rules) read
[AGENTS.md](AGENTS.md) and [docs/ONBOARDING.md](docs/ONBOARDING.md).

## Status

Payverge was built and run in production for real restaurants in 2025-2026.
It is now community-maintained, with no SLA and no hosted service. Fixes and
releases happen when maintainers have time. Plan your deployment accordingly:
you own its backups, upgrades and security.

Questions and help: [GitHub Discussions](https://github.com/stdevMac/payverge/discussions).
Bugs go to [issues](https://github.com/stdevMac/payverge/issues/new/choose);
[.github/SUPPORT.md](.github/SUPPORT.md) says what to include.

## License

[Apache-2.0](LICENSE). See [NOTICE](NOTICE) and
[docs/licensing/](docs/licensing/THIRD_PARTY_LICENSES.md) for third-party
licences.

The Payverge code in the default build links no GPL module
(`make check-gpl-free` checks this). The published container images are built
on upstream base images (Alpine-based `node` for the frontend, distroless
Debian for the backend) whose operating-system packages keep their own
licences, some of them GPL; their source is available from the respective
distributions. The optional
WhatsApp channel is a separate build (`-tags whatsapp`) that links a
GPL-licensed library, so that binary is GPL-3.0-encumbered and you are
responsible for compliance; see [docs/self-hosting/whatsapp.md](docs/self-hosting/whatsapp.md)
and [ADR 0008](docs/adr/0008-apache-2-with-whatsapp-behind-gpl-build-tag.md).

The images also link two libraries licensed under LGPL-3.0-or-later: the
backend uses go-ethereum's library packages (none of its GPL-3.0 `cmd/`
packages), and the frontend's image optimisation loads the prebuilt libvips
libraries from sharp-libvips. [NOTICE](NOTICE) gives their source locations
and how to substitute your own build; the licence texts are in
[LICENSES/](LICENSES/).

"Payverge" and the logo are trademarks; the code licence does not grant them.
Forks should rebrand. See [TRADEMARKS.md](TRADEMARKS.md).

## Security

Report vulnerabilities privately as described in
[.github/SECURITY.md](.github/SECURITY.md), which also lists the known
limitations to account for when you deploy.

## Contributing

See [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md), the
[code of conduct](.github/CODE_OF_CONDUCT.md) and
[support](.github/SUPPORT.md).
