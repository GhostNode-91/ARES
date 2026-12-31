# ARES performance optimization notes

This document explains the measured bottlenecks, the optimizations implemented,
the expected impact, and how to verify them on the next scan. Numbers come from
the real `llm_usage` ledger and the `activity` table of task 65 (8 h 51 wall
clock).

## 1. Where the time actually went (before)

| Metric | Value |
|---|---|
| Wall clock (task 65) | 8 h 51 |
| LLM calls | 4 374 |
| LLM latency, worker | ~9 s average (p95 ~25 s) |
| LLM latency, planner | ~24 s average (p95 ~69 s) |
| Cumulative LLM time | 12.9 h across agents |
| Bash tool calls | 3 418, ~6.4 s average, p95 30 s, max 748 s |
| Cumulative Bash time | ~6 h |
| `wait_for_lease` | 60 calls, ~49 min cumulative |
| Worker concurrency | 2.45 active workers per active minute (max 7 of 8) |
| Planner rounds / intents | 31 rounds / 90 intents (~2.9 intents per round) |
| Average concurrent LLM calls | ~1.45 (12.9 h LLM / 8.9 h wall) |

**Conclusion:** Go was not the bottleneck. The scan was serialized by the
planner dispatching only a few intents per round, while 5–6 of the 8 worker
slots sat idle; the remaining time was LLM request latency (large context +
high reasoning effort + many turns) and long-running Bash commands / lease
waits.

## 2. What changed

### Parallel dispatch (biggest speed lever)

- `db.ExplorationStore.CountRunningIntents()` exposes the number of intents
  currently running.
- Every planner round receives a dynamic, code-owned block:
  `[Parallel dispatch — X/8 worker slots busy, Z idle] Do not leave workers
  idle: ... dispatch 2–6 independent directions in ONE add_intent batch`.
- The `add_intent` batch limit in the planner prompt was raised from 4 to 6
  independent directions (different hosts, ports, paths, read-only tracks or
  hypotheses). Truly serial mutating exploit chains stay step-by-step.
- `Planner.SetWorkerSlots(s.m.Workers)` supplies the configured pool size so the
  hint uses the real slot count.

**Why:** 31 planner rounds produced only ~2.9 intents each while 8 workers were
available. Filling the pool should raise real concurrency and reduce wall time
by roughly 2–4× when independent directions exist.

### Shorter waits and timeouts

- `sandbox.DefaultTimeoutMS` reduced from 600 s (10 min) to **120 s (2 min)**
  when the model omits `timeout_ms`; an explicit `timeout_ms` up to 1 h is
  still accepted. This stops a forgotten long command from pinning a worker for
  10 minutes.
- `intercept.DefaultLeaseWait` / `MaxLeaseWait` reduced from 20 s / 60 s to
  **5 s / 15 s**. A worker blocked by a host mutation lease gets `busy` fast and
  moves to read-only work or reports blocked instead of burning turns sleeping.
- The `wait_for_lease` tool description now states default 5 s, cap 15 s.

**Why:** `wait_for_lease` alone cost ~49 min cumulative on task 65, and Bash
max calls reached 748 s. Read-only actions remain parallel; only mutating
actions on the same host are serialized by the per-host lease (kept for
stateful-target safety).

### Lighter planner request (LLM optimization)

- The prefetched planner situation is trimmed: 20 open intents (was 30),
  8 findings (was 10), 12 recent facts (was 20), 8 recent done intents (was 12),
  10 cold digests (was 15). Full detail remains available on demand through
  `node_detail`, `list_facts`, `list_findings`.
- The code-owned planner instruction now says: the prefetched graph_overview is
  already in the prompt; do not call `list_facts` / `node_detail` /
  `list_findings` unless a detail is genuinely missing, and batch independent
  tool calls in one turn.

**Why:** the planner averaged ~24 s per call (p95 69 s) with 4 085 calls across
the database; a smaller, non-redundant context reduces input tokens and latency
per round.

### Observability

- `GET /api/tasks/{id}/time-breakdown` returns `wall_seconds`, `llm_seconds`,
  `llm_calls`, `bash_seconds`, `bash_calls`, `wait_lease_seconds`,
  `wait_lease_calls`, `webfetch_seconds`, `other_tool_seconds` from `llm_usage`
  and paired `tool_use` / `tool_result` activity rows.
- Task Overview shows a **Time breakdown** card so the operator can see where
  each scan's hours go.

### Configuration guidance (outside code)

The provider's latency itself cannot be changed from ARES, but the number and
size of calls can be reduced:

1. **Reasoning effort `low`** on the main Venice profile (`VeniceDeepSeekNIgga`)
   and on the fast profile (`Venice Fast`). Venice supports `none / low / high /
   max`; `low` gives faster replies on most turns; switch to `high` only for
   difficult exploitation.
2. **Model routing via System → Agents**: bind a cheap/fast profile (same Venice
   model with `low`, or a cheaper Venice model such as `glm-4-7-flash-heretic`
   or `glm-5-3-flash-uncensored`) to `Goal Decomposer`, `Main`, `Rochester`,
   `Report writer`, `Auto`. Keep `Planner` and `Worker` on the strong profile.
3. **Workers**: default 8 is already appropriate; the planner now fills them.
   Raising it increases cost proportionally.
4. **Do not enable more workers expecting speed** if the goal is serial; the
   dispatcher only uses slots for independent directions.

Note: `deepseek-v4-1-flash-1017-ultrafast` is **not** a cheap model on Venice
($1.50 / $6.00 per 1M), despite older third-party price sheets; stay on
`deepseek-v4-1-flash-1214-unrestricted` ($0.075 / $0.30 documented on Venice).

## 3. How to verify on the next scan

1. Launch a new scan with Scan express.
2. Watch the Tasks list **Running workers** column: it should stay near 4–8
   when independent directions exist, instead of 2–3.
3. Open the task **Overview → Time breakdown** and compare:
   - `LLM calls` share should drop versus task 65 (fewer/lighter calls);
   - `Bash commands` max duration should stay near the 2 min default instead of
     reaching 12 min;
   - `Lease / sleep waits` should drop from ~49 min.
4. Check `Running workers` vs `Duration`: higher average concurrency with the
   same work means lower wall-clock time.

These gains are expected from the measured baseline; the actual speed-up will
be known from the first scan run after the change. Blood remains a later
experiment: it is early pre-alpha with unaudited cryptography/TLS, and language
speed is not today's bottleneck.

## 4. Remaining optimization backlog

- Deeper LLM reduction: automatic fast-profile routing for compaction/triage,
  fewer planner rounds/trigger wake-ups, smarter tool-output truncation.
- Finer mutation leases (per host:port/service) if lease conflicts remain high.
- Bash command patterns: encourage explicit short `timeout` values and parallel
  independent shell probes.
- Re-measure after the next scan and update this document with real before/after
  numbers.

## 5. Measured before/after (real tasks, 31 Dec 2026)

Data pulled from `llm_usage`, `activity` and `GET /api/tasks/{id}/time-breakdown`.

| Metric | Task 65 (before) | Task 66 (after, NetScaler) | Task 67 (after, RDPCHINA, still running/paused at measure) |
|---|---|---|---|
| Wall time (active, downtime excluded) | 8 h 51 | **58 min** (3 496 s) | **48 min** (2 906 s) at measure |
| LLM calls | 4 374 | 449 | 1 225 |
| LLM calls per intent | ~48.6 (90 intents) | **~23.6** (19 intents) | **~33.1** (37 intents) |
| Bash calls | 3 418 | 273 | 846 |
| Bash calls per intent | ~38 | **~14.4** | **~22.9** |
| `wait_for_lease` calls | 60 | 21 | 52 |
| Cumulative LLM latency | 12.9 h | 1 h 03 (3 806 s) | 2 h 48 (10 065 s) at measure |
| Cumulative Bash time | ~6 h | 15 min (932 s) | 1 h 32 (5 492 s) at measure |
| Cost (priced) | $4.75 | **$0.33** | **$1.19** at measure |
| Findings | 25 (3 crit / 11 high / 9 med / 2 low) | 0 (clean target, 3/3 goals met, no false positives) | **6** (3 crit / 2 high / 1 med) |

Additional changes after the first measurement (all pushed):

- Planner splits a read-only direction covering multiple independent hosts /
  host-pairs / ports into one intent per host/pair/port so the worker pool is
  actually filled; mutating work on a leased host stays serialized.
- Worker prompt has a code-owned batching rule: independent read-only probes in
  one Bash call, explicit short `timeout`, no repeated probes, facts/assets
  written as the worker goes.
- Quiet mode no longer skips edge rounds while worker slots are idle; the
  planner is woken when an expired intent claim returns to open.
- Backend downtime is excluded from task duration and no longer counts as ROI
  idle time after a restart/power outage.
- Per-task **loot export** (ZIP with manifest, reports, credentials, assets,
  worker artefacts and SHA-256 checksums) from the Report tab; raw task files
  stay under `data/tasks/<id>/` and are now bundled in one click.

**Takeaway for the story:** same product, same model, same target class:
wall time went from ~9 h to under an hour, cost from ~$4.75 to ~$0.33–$1.19,
LLM/Bash calls per intent roughly halved, and the fast run found real critical
findings (MySQL FILE privilege / UDF RCE) instead of only spending tokens.
Task 66 is the honest "no vuln found, no fake finding" control; task 67 is the
"real 3 critical findings in under an hour" result.

Still on the backlog: Blood Language / Blood Browser sidecar POC for light
pages (early pre-alpha, unaudited crypto/TLS, not a Chromium replacement), plus
the deeper LLM-routing reductions above.

## 6. Second optimization pass (task 67 analysis, 31 Dec 2026)

Task 67 shifted the bottleneck to the planner: 96 planner LLM calls averaged
24 s each (2 301 s cumulative ≈ 80% of the 48 min wall time), with 19 rounds,
204 tool calls (50 `node_detail`, 20 `list_facts`) and ~2 342 output tokens per
call; workers still made 1 231 calls (6.9 s average) and 846 Bash calls, and
`wait_for_lease` burned 803 s over 52 calls. Changes pushed in response:

- Planner: `node_detail` supports `ids:[...]` (up to 50 nodes per call); the
  round instruction and template demand terse reasoning, one parallel batch of
  read tools, batched `node_detail(ids:[...])`, and immediate `add_intent` in
  the next turn; the dispatch block treats a 1-intent batch as a failure when
  ≥2 slots are idle and ≥2 independent directions exist.
- Workers: same-turn parallel tool calls, long jobs launched in background
  (`nohup ... > job.log 2>&1 & echo $!`), small piped outputs, no narration.
- Leases: `wait_for_lease` default/max wait cut to 2 s / 5 s (was 5 s / 15 s);
  blocked workers return to read-only work or report blocked faster.

Re-measure on the next scan (planner calls and cumulative planner seconds,
worker calls/intent, `wait_for_lease` seconds and wall time) and update this
section with the result.
