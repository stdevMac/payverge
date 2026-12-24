# Payverge documentation

Pick a starting point by what you came to do.

| You want to | Start with |
|---|---|
| Run Payverge for your restaurant or group | [deploy/README.md](../deploy/README.md) |
| Judge the code in twenty minutes | [code-tour.md](code-tour.md) |
| Understand how it fits together | [architecture/overview.md](architecture/overview.md) |
| Understand the AI features and their limits | [ai/README.md](ai/README.md) |
| Contribute a change | [../.github/CONTRIBUTING.md](../.github/CONTRIBUTING.md), then [ONBOARDING.md](ONBOARDING.md) |
| Report a vulnerability | [../.github/SECURITY.md](../.github/SECURITY.md) |

## Self-hosting

Start with [self-hosting/README.md](self-hosting/README.md), the operator
manual. [deploy/README.md](../deploy/README.md) is the command reference that
ships with every release. Each of these pages covers one subject:

| Page | Covers |
|---|---|
| [install.md](self-hosting/install.md) | Installing on a server, or trying it on a laptop |
| [configuration.md](self-hosting/configuration.md) | Every setting, with its default and effect |
| [payments.md](self-hosting/payments.md) | Stripe, PayPal, MercadoPago and USDC, and their webhooks |
| [reverse-proxies.md](self-hosting/reverse-proxies.md) | Cloudflare, nginx or a load balancer in front |
| [security.md](self-hosting/security.md) | Hardening the instance |
| [backups.md](self-hosting/backups.md) | Backups, off-site copies and restore |
| [upgrades.md](self-hosting/upgrades.md) | Moving to a new release, and rolling back |
| [troubleshooting.md](self-hosting/troubleshooting.md) | Fixing an install that does not work |
| [storage.md](self-hosting/storage.md) | Local disk or S3-compatible storage for uploads |
| [email.md](self-hosting/email.md) | Log-only, SMTP, Resend or Postmark, and email verification |
| [ai.md](self-hosting/ai.md) | Choosing a model provider (OpenRouter, Ollama, vLLM), or running with none |
| [admin.md](self-hosting/admin.md) | The first platform admin, password resets, who may sign up, and demo restaurants |
| [frontend-config.md](self-hosting/frontend-config.md) | How the web app reads its settings at runtime |
| [whatsapp.md](self-hosting/whatsapp.md) | The optional WhatsApp channel, its separate build, and its licence |
| [platforms.md](self-hosting/platforms.md) | Coolify, Dokploy, Render and Railway |
| [public-demo.md](self-hosting/public-demo.md) | A public demo that resets nightly |

Other operator topics, and where they are covered:

| Topic | Where |
|---|---|
| Templates to copy | [deploy/.env.example](../deploy/.env.example) for a deployment; the root [.env.example](../.env.example) for development |
| How payments work inside | [architecture/plugins.md](architecture/plugins.md#per-business-configuration), [architecture/money-flow.md](architecture/money-flow.md) |
| Request IDs and rate limits | [architecture/request-flow.md](architecture/request-flow.md) |

## How it is built

- [code-tour.md](code-tour.md): eight stops through the code that matters
  most, about twenty minutes.
- Architecture:
  [overview](architecture/overview.md),
  [request flow](architecture/request-flow.md),
  [money flow](architecture/money-flow.md),
  [realtime](architecture/realtime.md),
  [plugins](architecture/plugins.md),
  [data and migrations](architecture/data-and-migrations.md).
- [adr/](adr/README.md): architecture decision records, the reasons behind
  the shape of the system.
- [CODEMAPS/](CODEMAPS/): compact maps of the backend, frontend, data model
  and dependencies, for finding your way in the tree.
- [ONBOARDING.md](ONBOARDING.md): a task-to-file map for new contributors.
- [AUTH_SYSTEM.md](AUTH_SYSTEM.md): sign-in methods, tokens, sessions and
  revocation, and who may sign up.

## AI

[ai/README.md](ai/README.md) explains the one design rule (the model never
decides a fact, a price or an action) and what happens with no model
configured. Then, per feature:
[AI waiter](ai/ai-waiter.md),
[director console](ai/director-console.md),
[ops assistant](ai/ops-assistant.md),
[menu AI](ai/menu-ai.md).
Cross-cutting:
[providers](ai/providers.md),
[cost and budgets](ai/cost-and-budgets.md),
[guardrails](ai/guardrails.md),
[evals](ai/evals.md).
The AI data policy is [policies/ai-data-retention.md](policies/ai-data-retention.md).

## Project

- Governance: [GOVERNANCE.md](governance/GOVERNANCE.md),
  [RELEASING.md](governance/RELEASING.md), [CHANGELOG.md](CHANGELOG.md).
- Community: [contributing](../.github/CONTRIBUTING.md),
  [code of conduct](../.github/CODE_OF_CONDUCT.md),
  [security policy](../.github/SECURITY.md),
  [support](../.github/SUPPORT.md).
- Licensing: [LICENSE](../LICENSE) (Apache-2.0), [NOTICE](../NOTICE),
  [TRADEMARKS.md](../TRADEMARKS.md),
  [third-party licences](licensing/THIRD_PARTY_LICENSES.md),
  [credits](licensing/CREDITS.md).
  [ADR 0008](adr/0008-apache-2-with-whatsapp-behind-gpl-build-tag.md)
  explains why the WhatsApp channel is a separate build.

## Reference notes

Written while the features were built. They go deeper than the pages above,
and some describe detail that has since moved; where a note and the code
disagree, the code is right.

| Topic | Notes |
|---|---|
| Floor plan | [spaces-and-tables.md](spaces-and-tables.md) |
| Fiscal receipts | [fiscal/fiscal-architecture.md](fiscal/fiscal-architecture.md), [fiscal/argentina-afip.md](fiscal/argentina-afip.md) |
| Languages | [../locales/LANGUAGES.md](../locales/LANGUAGES.md), [i18n/](i18n/) |
| Telegram | [telegram-plugin-runbook.md](telegram-plugin-runbook.md) |
| Operations | [runbooks/](runbooks/), [performance-runbook.md](performance-runbook.md) |
| Performance evidence | [performance/](performance/) |
| Design | [design/](design/) |
| Product | [product/](product/) |
| Improvement backlog | [GitHub issues](https://github.com/stdevMac/payverge/issues) |

## Directory map

| Directory | Contents |
|---|---|
| [adr/](adr/README.md) | Architecture decision records |
| [agents/](agents/README.md) | How the in-app AI, the admin MCP tools and the agent skills fit together |
| [ai/](ai/README.md) | AI features, providers, budgets, guardrails and evals |
| [api/](api/) | Notes on selected HTTP APIs (guest orders, instance info) |
| [architecture/](architecture/overview.md) | System overview, request, money and realtime flows, plugins, data |
| [CODEMAPS/](CODEMAPS/) | Compact maps of the backend, frontend, data model and dependencies |
| [design/](design/) | UI and design standards |
| [fiscal/](fiscal/) | ARCA/AFIP fiscal receipts |
| [governance/](governance/GOVERNANCE.md) | Governance and release process |
| [i18n/](i18n/) | Translation and locale notes |
| [licensing/](licensing/THIRD_PARTY_LICENSES.md) | Third-party licences and credits |
| [performance/](performance/) | Benchmark evidence for scoped performance work |
| [policies/](policies/) | Data policies, such as AI data retention |
| [product/](product/) | Product and feature notes |
| [runbooks/](runbooks/) | Operational procedures |
| [self-hosting/](self-hosting/) | Per-topic self-hosting guides |
