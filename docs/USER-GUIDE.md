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
- **Telegram** (<https://telegram.org/>): talk to ARES from your phone via
  **System → Chat bot** (create a bot with `@BotFather`, paste the token, and
  allow only your own chat IDs/users — every other chat gets one refusal and is
  ignored) and receive scan/finding alerts via **System → Notify → Telegram**
  (bot token + chat ID). Use official apps; 1:1 Secret Chats are end-to-end
  encrypted, but normal cloud chats and groups are not end-to-end encrypted by
  default. Never send the ARES password, LLM/API keys, bot token, raw loot or
  client data in clear; keep the bot token secret and rotate it if it leaks.
  See `docs/chat-bridge.md`. Only test targets you are authorized to test.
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

### Task loot export (Report tab)

Each task's **Report** tab has **Export loot (essential)** and **Full archive
(ZIP)** buttons. They create `loot-task-<id>-<mode>-<stamp>.zip` (plus a
`.sha256` checksum file) in the configured export folder and offer a direct
Download button. The ZIP bundles a manifest with SHA-256 checksums, the task
report, detailed findings, credentials, assets and the worker artefacts under
`fichiers/`. `essentials` skips caches, bulk wordlists, videos and files over
32 MiB; `full` includes every regular task file. The archive contains
credentials and target data in clear text: keep it encrypted/offline and
rotate real passwords after the test.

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

### Stop-loss / ROI v2

ARES protects spend in three layers:
1. **Per-task cost budget** (`budget_eur` in Overview): hard cap, automatic
   wrap-up at the limit.
2. **Time ROI** (existing): 30 min without a medium/high/critical finding (or
   60 min hard) triggers wrap-up.
3. **Value stop-loss** (new): `$1.00` exploration floor + credits per finding
   (`critical +$3.00`, `high +$1.00`, `medium +$0.30`, `low +$0.00`), capped by
   the task budget or a `$15.00` default safety ceiling (credits from real findings can exceed the old $2.50 cap). The stop-loss counts the current run: a revive starts a fresh window.  If no high/critical finding
   appears for 40 min of running time and the floor is spent, the task wraps up
   (low/medium do not reset that clock). Overview shows spent / allowed /
   credits / hard cap / no-high timer.

Thresholds are env-overridable: `ARTEX_ROI_SL_BASE_USD`,
`ARTEX_ROI_SL_CRITICAL_USD`, `ARTEX_ROI_SL_HIGH_USD`, `ARTEX_ROI_SL_MEDIUM_USD`,
`ARTEX_ROI_SL_HARD_USD`, `ARTEX_ROI_SL_NO_HIGH_AFTER`, `ARTEX_ROI_SL_DISABLED=1`.
For golden scans (3–4 h) raise the budget/hard cap and the no-high window, or
disable the stop-loss.

### Task handoff bundle (`.ares-task`)

- **Export**: Report tab → **Export task bundle (.ares-task)**, optional
  passphrase (scrypt + AES-256-GCM). The archive carries target settings,
  scope, task assets, full exploration graph (nodes/edges/anchors), findings,
  credentials and a generated handoff brief.
- **Import**: Tasks page → **Import task**. The recipient enters the passphrase
  if encrypted; ARES creates a new task with remapped IDs, merges assets by
  natural key, re-seals credentials, adds the handoff brief as a hint and starts
  the task **paused** so the recipient confirms authorization before Resume.
- Raw worker files are not in the bundle; send the loot ZIP separately when
  needed. Bundles contain sensitive data: keep them encrypted and never share
  the passphrase on the same channel.

## 7. Safety and confirmations

- Destructive confirmations (delete tasks, bulk delete, archive, archive
  delete) require typing **`ARES`** in uppercase before the button is enabled.
- The authorization checkbox in Scan express is mandatory.
- Only test targets you own or have written permission to test; stay inside the
  agreed scope and time window.

## 8. Technical changes and optimizations

### Cost per task (the core optimization)

- **Source of truth**: the always-on `llm_usage` ledger (one row per LLM call,
  tasks and chats). No recording toggle is needed.
- **Pricing order**: the LLM profile's configured prices (`price_input_per_m`,
  `price_output_per_m`, `price_cache_read_per_m`, `price_cache_write_per_m`)
  win; when a profile was renamed/deleted or has no price, ARES falls back to
  the reference model table in `db/model_prices.go` (mirrors
  `web/src/lib/model-prices.ts`: DeepSeek Flash / Fast / Abliterated, GLM, Kimi,
  Qwen). Input tokens already include cache buckets, so fresh input subtracts
  cache read/write before pricing.
- **Methods**: `TaskCostEur(taskID)`, `TokenByModel(taskID)` (now with
  `cost_eur` + `unpriced_calls`), `TotalCostEur()` for the Dashboard, and the
  task-list metrics; the old SQL cost lateral was replaced by Go-side pricing
  so the fallback works for historical rows too.
- **Engine budget enforcement**: `server/engine_budget.go` checks the task cost
  against `tasks.budget_eur` with a short TTL cache (`costCache`, 3 s) to avoid
  querying the DB on every worker claim; when reached, `BeginWrapup()` runs the
  settle sequence exactly once and stops dispatching. `budgetFor` creates an
  unlimited-ledger when only a cost budget is configured, and nil ledgers are no
  longer cached (so a budget set mid-run works immediately).
- **UI**: `Tokens · Cost` cell in the task list (fixed-width table, no sticky
  overflow), cost in the detail header, Sessions “Task total”, Overview
  total/per-model, and the Dashboard Token usage card. Currency is `USD`
  (default), `EUR` or `CNY` via `cost_currency`; no FX conversion is applied.
- **Dashboard total spend**: `GET /api/tokens/usage` returns `total_cost_eur`
  and `total_cost_unpriced_calls`; the Token usage card shows the total with a
  `*` when some calls have no known price.

### Other optimizations and hardening

- **Task list layout**: fixed column widths, truncated Name/Description/Goal
  (Name capped), merged Token+Cost column, removed Created at, lower padding,
  solid sticky Actions with higher z-index — no more overlapping headers/cells.
- **Duration accuracy**: `TaskDTO.first_run_unix` (`first_run_at`) starts the
  duration at the real run start, falling back to `created_at`; tooltip shows
  the start time.
- **Budget safety**: cost budget validated (0–1,000,000), `export_dir`
  validated (relative, no `..`, no internal `traffic`/`archives`), `public_url`
  validated (http/https only), `cost_currency` restricted to USD/EUR/CNY.
- **Export confinement**: `wsWriteInRoot` writes under the data directory only,
  creating missing real directories and refusing symlink traversal.
- **QR code**: generated locally (`web/src/lib/qr.ts`, byte mode, EC level L,
  masks/penalty) — no external service and no data leak.
- **Network safety**: output tunnel only; ARES stays `127.0.0.1`; tunnel service
  reaches `http://artex:8787` over the compose network.
- **UX safety**: destructive dialogs require typing `ARES`; Scan express
  requires authorization; Rochester prompt rules for Scan express are
  code-owned so they survive prompt edits.
- **Docs**: this guide, `docs/target-preflight.md`, CHANGELOG, NOTICE and the
  README operator section.

## 9. Migrations and settings added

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
