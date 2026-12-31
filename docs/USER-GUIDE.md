# ARES operator guide — 0.7.x additions

> **Your pentest starts with one sentence.**

This guide documents the operator-facing features added to ARES on top of the
existing ARTEX base: one-click scanning, sandbox egress modes, remote access,
server-side exports, cost tracking and budgets, and the in-app guide.

## 1. First steps

1. Configure an **LLM** in **System → LLM**. The recommended profile is
   **DeepSeek V4.1 Flash 1214 Unrestricted** on Venice AI
   (<https://docs.venice.ai/models/deepseek-v4-1-flash-1214-unrestricted>):
   - Format: `openai`
   - Base URL: `https://api.venice.ai/api/v1`
   - Model: `deepseek-v4-1-flash-1214-unrestricted`
   - Why: 1M-token context, 128K output, function calling, structured output,
     vision, adjustable reasoning (`none / low / high / max`), unrestricted
     community tune (fewer refusals on security prompts), private / zero data
     retention, open weights, and low per-token pricing.
   - Enter the prices in the same currency as your provider invoice (USD by
     default) so cost estimates match what you pay.
2. Optional: add a **Shodan API key** in **Target Search** to let Rochester find
   real targets from Shodan's public scan database.
3. Open the in-app **Guide** (`/function/guide`) for the same walkthrough.

Recommended supporting tools shown in the Guide:
- **Mullvad VPN** (<https://mullvad.net/>): flat €5/month, no email required,
  audited no-logs policy, open-source apps, works alongside the ARES HTTPS
  tunnel on a phone.
- **Bitwarden** (<https://bitwarden.com/>): store the ARES admin password, LLM
  API keys, the Shodan key and test credentials; open-source, audited,
  end-to-end encrypted, free tier, cross-platform, self-hostable.
- **OS**: Linux (recommended host) or Windows (Docker Desktop + WSL2 and the
  `docker-compose.desktop.yml` overlay). macOS is not a primary target.

## 2. Scan express

Available in the Dashboard and Tasks headers. It opens a two-mode panel:

- **I know my target** — domain, URL, IP or `host:port`, optional objective,
  and the mandatory **"I am authorized to test this target"** checkbox. ARES
  creates a Rochester chat that calls `create_target_task` directly for that
  exact target (after an optional Shodan lookup) and redirects to the chat.
- **Find a target (Shodan)** — a brief (sector, product, country, CVE…).
  Rochester searches Shodan, ranks a short list, and waits: no task is created
  until the operator picks a target and confirms authorization. Each filtered
  Shodan query costs one query credit.

Golden scans take about **3 to 4 hours** (sometimes longer); that is where ARES
most often lands a real result: RCE, control panel access, or a full SQL
database dump. Let the task run to completion.

## 3. Proxy mode (`/function/proxy`)

One global `sandbox_egress_mode` setting, applied to tasks and picked up on the
next planner/worker round:

| Mode | Behaviour |
|---|---|
| `allow_all` (default) | Every public host and IP is reachable without a scope row; private, loopback, link-local and metadata addresses remain blocked. |
| `scope_only` | Only operator-approved task/company scope and the packaged public research sources are reachable (the add-by-scope behaviour). |
| `deny_all` | Every sandbox egress connection is refused, including scope rows and research sources. |

Changing the mode syncs `tasks.egress_allow_all` on existing tasks; a per-task
toggle can still override allow-all/scope-only until the global mode changes
again. `egress-guard` (the optional host firewall overlay) is separate and
unchanged.

## 4. Phone access (`/function/phone`)

ARES stays bound to `127.0.0.1`; never set `ARTEX_BIND_ADDR=0.0.0.0` and never
forward port 8787 on the router.

- **Cloudflare Tunnel** (recommended, works with Mullvad on the phone):
  1. Create a tunnel in Cloudflare Zero Trust, copy its token, route its public
     hostname to `http://artex:8787`.
  2. Add `CLOUDFLARE_TUNNEL_TOKEN=…` to `.env`, then run
     `docker compose --profile tunnel up -d`.
  3. Paste the tunnel HTTPS URL in the Phone page field → ARES renders a local
     QR code to scan from anywhere.
- **Tailscale Funnel** (no domain): run `curl -fsSL https://tailscale.com/install.sh | sh`,
  `sudo tailscale up`, `sudo tailscale funnel --bg 8787`, then paste the
  `https://….ts.net` URL in the Phone page.

The QR code is generated locally (`web/src/lib/qr.ts`, no external service).

## 5. Export (`/function/export`)

Choose a destination folder relative to the data directory (default `exports`,
stored as `export_dir` in `/api/settings`), then write server-side:
- Findings report (Markdown)
- Findings + evidence (ZIP)
- Findings table (CSV)
- Findings (JSON)
- Tasks (JSON)

Paths are confined to the data directory (`..`, absolute paths and internal
subtrees `traffic` / `archives` are rejected). Files are timestamped and also
appear in **Workspace**. Container path: `/app/data/<dir>`; host path:
`./data/<dir>`.

## 6. Cost, currency and budgets

- Cost is computed from the always-on `llm_usage` ledger: the configured LLM
  profile price is used first; if the profile is missing or unpriced, ARES
  falls back to the reference model price table (`db/model_prices.go`, mirrored
  from the UI table: DeepSeek, GLM, Kimi, Qwen).
- **Cost currency**: USD (default), EUR or CNY, selected in **System → LLM**.
  No FX conversion is applied: enter profile prices in the selected currency.
  USD is recommended because LLM providers bill in USD.
- Visible everywhere: Tasks list **Tokens · Cost** column, task detail header,
  Sessions **Task total**, Overview total + per-model cost, and the Dashboard
  **Token usage** card (total spend across tasks and chats; `*` marks unpriced
  calls).
- **Per-task cost budget**: set in task Overview → Heartbeat (`budget_eur`,
  `PATCH /api/tasks/{id}`). When the priced cost reaches the budget, the engine
  starts the forced wrap-up once and stops dispatching new work; the UI turns
  the cost red and shows “Cost budget reached — automatic wrap-up”.
- Real example (task 65): 422.2M input tokens (397.5M cached) + 4.3M output
  ≈ $4.75 at the promotional Venice rates (≈ $9.30 at standard rates).

## 7. Safety and confirmations

- Destructive confirmations (delete tasks, bulk delete, archive, archive
  delete) require typing **`ARES`** in uppercase before the button is enabled.
- The authorization checkbox in Scan express is mandatory.
- Only test targets you own or have written permission to test; stay inside the
  agreed scope and time window.

## 8. Migrations and settings added

| Item | Value |
|---|---|
| `0031_task_egress_allow_all.sql` | per-task `egress_allow_all` switch |
| `0032_task_egress_allow_all_default_true.sql` | egress allow-all default true + backfill |
| `0033_task_budget_eur.sql` | per-task `budget_eur` cost budget |
| `sandbox_egress_mode` | settings key: `allow_all` / `scope_only` / `deny_all` |
| `public_url` | settings key: tunnel HTTPS URL for the Phone QR |
| `export_dir` | settings key: relative export folder |
| `cost_currency` | settings key: `USD` / `EUR` / `CNY` |
| `CLOUDFLARE_TUNNEL_TOKEN` | `.env` token for the optional `cloudflared` service |
