package db

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// LLMUsage is one lightweight LLM-call metering row — the always-on usage ledger,
// distinct from llm_records (which stores full request/response bodies and is a
// gated debug feature). One row per completion call, written on both success and
// error, so token accounting is complete even for interrupted/failed runs. Carries
// only the dimensions needed to slice token spend (model / profile / task / agent),
// never any prompt or response content.
type LLMUsage struct {
	TaskID        string `json:"task_id"`        // task registry id (matches llm_records.task_id)
	ExplorationID int64  `json:"exploration_id"` // exploration id parsed from the session (0 = unknown/non-task)
	Worker        string `json:"worker"`         // agent lane: worker / planner / mainagent / goals
	Model         string `json:"model"`
	ProfileName   string `json:"profile_name"`
	LatencyMs     int    `json:"latency_ms"`
	InputTokens   int    `json:"input_tokens"`
	OutputTokens  int    `json:"output_tokens"`
	CacheRead     int    `json:"cache_read"`
	CacheWrite    int    `json:"cache_write"`
	Status        string `json:"status"` // ok | error
}

// EnsureLLMUsageTable creates the llm_usage metering table if it does not exist,
// by re-running the idempotent migration 0002_llm_usage.sql (see
// EnsureLLMRecordsTable for the locking rule).
func (d *DB) EnsureLLMUsageTable() error {
	return d.execEmbeddedMigration(llmUsageMigration)
}

// TaskLLMSpend is the token and turn total the in-memory task ledger would
// already have counted. One row is one turn. The ledger sees planner and worker
// completions, plus judge and compactor calls made on those contexts. Main-agent
// chat, goal decomposition, and side questions write llm_usage rows for the same
// task and never enter the ledger, so they are left out: counting them would
// tighten the turn cap after a restart. Cache read and write are not added:
// input_tokens already includes them. Every status counts, because a failed call
// is metered too.
func (d *DB) TaskLLMSpend(taskID string) (tokens, turns int64, err error) {
	if d == nil || taskID == "" {
		return 0, 0, nil
	}
	err = d.QueryRow(`SELECT COALESCE(SUM(input_tokens + output_tokens), 0), COUNT(*)
FROM llm_usage
WHERE task_id=$1 AND worker IN ('planner', 'worker', 'judge', 'compactor')`, taskID).Scan(&tokens, &turns)
	return tokens, turns, err
}

// TaskRunLLMSpend is TaskLLMSpend restricted to the task's current run budget
// window: the same rows, but only those at or after tasks.run_budget_since. The
// restart seed uses it, so a revived task starts its new run with a full
// allowance instead of the lifetime spend of every earlier run, which had already
// passed the cap and made every revive impossible (#705 kept the cap, this keeps
// the revive). A task whose window is NULL (never admitted, or a row from before
// the column existed) falls back to the lifetime total. Rows of a task that no
// longer exists contribute nothing.
func (d *DB) TaskRunLLMSpend(taskID string) (tokens, turns int64, err error) {
	if d == nil || taskID == "" {
		return 0, 0, nil
	}
	err = d.QueryRow(`SELECT COALESCE(SUM(u.input_tokens + u.output_tokens), 0), COUNT(*)
FROM llm_usage u
LEFT JOIN tasks t ON t.id::text = u.task_id
WHERE u.task_id=$1 AND u.worker IN ('planner', 'worker', 'judge', 'compactor')
  AND (t.run_budget_since IS NULL OR u.ts >= t.run_budget_since)`, taskID).Scan(&tokens, &turns)
	return tokens, turns, err
}

// InsertLLMUsage appends one metering row. Best-effort: callers log and continue on
// error (a lost metering row must never break the LLM call).
func (d *DB) InsertLLMUsage(u *LLMUsage) error {
	var expID any
	if u.ExplorationID > 0 {
		expID = u.ExplorationID
	}
	_, err := d.Exec(`
INSERT INTO llm_usage(task_id, exploration_id, worker, model, profile_name, latency_ms, input_tokens, output_tokens, cache_read, cache_write, status)
VALUES (NULLIF($1,''),$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),$6,$7,$8,$9,$10,$11)`,
		u.TaskID, expID, u.Worker, u.Model, u.ProfileName,
		u.LatencyMs, u.InputTokens, u.OutputTokens, u.CacheRead, u.CacheWrite, u.Status)
	return err
}

// TaskCostEur returns a task's priced LLM spend (in the configured profile
// currency) from llm_usage rows, using the profile rate or the reference model
// price fallback. nil means no call of this task could be priced.
func (d *DB) TaskCostEur(taskID string) (*float64, error) {
	if d == nil || strings.TrimSpace(taskID) == "" {
		return nil, nil
	}
	costs, err := d.taskUsageCosts(` AND u.task_id = $1`, taskID)
	if err != nil {
		return nil, err
	}
	c, ok := costs[taskID]
	if !ok || c.Priced == 0 {
		return nil, nil
	}
	v := c.Cost
	return &v, nil
}

// TaskRunCostEur is TaskCostEur restricted to the task's current run window
// (llm_usage rows at or after tasks.run_budget_since, or first_run_at when the
// window is unset). A revive starts a fresh window, so the stop-loss does not
// immediately re-fire on lifetime spend after an operator resumes the task.
func (d *DB) TaskRunCostEur(taskID string) (*float64, error) {
	if d == nil || strings.TrimSpace(taskID) == "" {
		return nil, nil
	}
	costs, err := d.taskUsageCosts(` AND u.task_id = $1 AND u.ts >= COALESCE(
  (SELECT t.run_budget_since FROM tasks t WHERE t.id::text = u.task_id),
  (SELECT t.first_run_at FROM tasks t WHERE t.id::text = u.task_id),
  '-infinity'::timestamptz)`, taskID)
	if err != nil {
		return nil, err
	}
	c, ok := costs[taskID]
	if !ok || c.Priced == 0 {
		return nil, nil
	}
	v := c.Cost
	return &v, nil
}

// TokenByModel aggregates a task's LLM token usage grouped by model, most-used
// first, from the always-on llm_usage ledger. taskID is the task registry id.
// Accurate even with per-agent model bindings, pool rotation/failover, and
// interrupted runs, since every call (success or error) is metered.
func (d *DB) TokenByModel(taskID string) ([]ModelTokenStat, error) {
	rates, err := d.loadProfileRates()
	if err != nil {
		return nil, err
	}
	where := `u.task_id = $1`
	args := []any{taskID}
	if taskID == "" {
		where = `(u.task_id IS NULL OR u.task_id = '')`
		args = nil
	}
	rows, err := d.Query(`
SELECT COALESCE(NULLIF(u.model,''),'(unknown)') AS model, COALESCE(u.profile_name,''),
       COUNT(*), COALESCE(SUM(u.input_tokens),0), COALESCE(SUM(u.output_tokens),0),
       COALESCE(SUM(u.cache_read),0), COALESCE(SUM(u.cache_write),0)
FROM llm_usage u
WHERE `+where+`
GROUP BY u.model, u.profile_name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byModel := map[string]*ModelTokenStat{}
	for rows.Next() {
		var model, profile string
		var calls, input, output, cacheRead, cacheWrite int
		if err := rows.Scan(&model, &profile, &calls, &input, &output, &cacheRead, &cacheWrite); err != nil {
			return nil, err
		}
		m := byModel[model]
		if m == nil {
			m = &ModelTokenStat{Model: model}
			byModel[model] = m
		}
		m.Calls += calls
		m.InputTokens += input
		m.OutputTokens += output
		m.CacheReadTokens += cacheRead
		m.CacheWriteTokens += cacheWrite
		if cost, ok := priceUsage(rates, profile, model, input, output, cacheRead, cacheWrite); ok {
			cur := 0.0
			if m.CostEur != nil {
				cur = *m.CostEur
			}
			cur += cost
			m.CostEur = &cur
		} else {
			m.UnpricedCalls += calls
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]ModelTokenStat, 0, len(byModel))
	for _, m := range byModel {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool {
		left := out[i].InputTokens + out[i].OutputTokens
		right := out[j].InputTokens + out[j].OutputTokens
		if left != right {
			return left > right
		}
		return out[i].Model < out[j].Model
	})
	return out, nil
}

// ProfileUsage aggregates the whole ledger's token spend for one LLM profile
// (global, all tasks). Powers the dashboard's per-profile token card (new source).
type ProfileUsage struct {
	ProfileName      string `json:"profile_name"`
	Calls            int    `json:"calls"`
	Tasks            int    `json:"tasks"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	// CostEur is set only when the profile carries at least one price; nil = not priced.
	CostEur *float64 `json:"cost_eur,omitempty"`
}

// UsageByProfile returns global token spend grouped by profile name, most-used
// first. profile_name may be empty for calls made on env/non-persisted configs.
func (d *DB) UsageByProfile() ([]ProfileUsage, error) {
	rows, err := d.Query(`
SELECT COALESCE(profile_name,'') AS profile_name, COUNT(*) AS calls,
       COUNT(DISTINCT task_id) AS tasks,
       COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
       COALESCE(SUM(cache_read),0), COALESCE(SUM(cache_write),0)
FROM llm_usage
GROUP BY profile_name
ORDER BY SUM(input_tokens) + SUM(output_tokens) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProfileUsage{}
	for rows.Next() {
		var p ProfileUsage
		if err := rows.Scan(&p.ProfileName, &p.Calls, &p.Tasks,
			&p.InputTokens, &p.OutputTokens, &p.CacheReadTokens, &p.CacheWriteTokens); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	archived, err := d.archivedTaskAggregates()
	if err != nil {
		return nil, err
	}
	byName := make(map[string]ProfileUsage, len(out))
	for _, current := range out {
		byName[current.ProfileName] = current
	}
	for _, aggregate := range archived {
		for _, cold := range aggregate.TokenProfiles {
			current := byName[cold.ProfileName]
			current.ProfileName = cold.ProfileName
			current.Calls += cold.Calls
			current.Tasks += cold.Tasks
			current.InputTokens += cold.InputTokens
			current.OutputTokens += cold.OutputTokens
			current.CacheReadTokens += cold.CacheReadTokens
			current.CacheWriteTokens += cold.CacheWriteTokens
			byName[cold.ProfileName] = current
		}
	}
	out = out[:0]
	for _, current := range byName {
		out = append(out, current)
	}
	if err := applyCostEur(d, out); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		left := out[i].InputTokens + out[i].OutputTokens
		right := out[j].InputTokens + out[j].OutputTokens
		if left != right {
			return left > right
		}
		return out[i].ProfileName < out[j].ProfileName
	})
	return out, nil
}

// ProfileDayUsage is one (profile, UTC calendar day) token bucket for the daily
// chart. Unlike the activity-based chart, ts is the real call time, so this is
// actual per-day consumption rather than tokens bucketed by task creation date.
type ProfileDayUsage struct {
	ProfileName     string `json:"profile_name"`
	Date            string `json:"date"` // YYYY-MM-DD (UTC)
	InputTokens     int    `json:"input_tokens"`
	OutputTokens    int    `json:"output_tokens"`
	CacheReadTokens int    `json:"cache_read_tokens"`
}

// UsageDaily returns per-(profile, day) token buckets for the past `days` days
// (default 365 when days<=0), so the dashboard can slice by profile + range.
func (d *DB) UsageDaily(days int) ([]ProfileDayUsage, error) {
	if days <= 0 {
		days = 365
	}
	rows, err := d.Query(`
SELECT COALESCE(profile_name,'') AS profile_name,
       to_char(ts AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day,
       COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0), COALESCE(SUM(cache_read),0)
FROM llm_usage
WHERE ts >= now() - ($1 * interval '1 day')
GROUP BY profile_name, day
ORDER BY day`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProfileDayUsage{}
	for rows.Next() {
		var p ProfileDayUsage
		if err := rows.Scan(&p.ProfileName, &p.Date, &p.InputTokens, &p.OutputTokens, &p.CacheReadTokens); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	archived, err := d.archivedTaskAggregates()
	if err != nil {
		return nil, err
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
	byKey := make(map[string]ProfileDayUsage, len(out))
	for _, current := range out {
		byKey[current.ProfileName+"\x00"+current.Date] = current
	}
	for _, aggregate := range archived {
		for _, cold := range aggregate.TokenDaily {
			if cold.Date < cutoff {
				continue
			}
			key := cold.ProfileName + "\x00" + cold.Date
			current := byKey[key]
			current.ProfileName = cold.ProfileName
			current.Date = cold.Date
			current.InputTokens += cold.InputTokens
			current.OutputTokens += cold.OutputTokens
			current.CacheReadTokens += cold.CacheReadTokens
			byKey[key] = current
		}
	}
	out = out[:0]
	for _, current := range byKey {
		out = append(out, current)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ProfileName < out[j].ProfileName
	})
	return out, nil
}

// JudgeDayUsage is one UTC-day token bucket for the intercept fallback judge,
// for the config page's recent-spend sparkline.
type JudgeDayUsage struct {
	Date         string `json:"date"` // YYYY-MM-DD (UTC)
	Calls        int    `json:"calls"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

// JudgeUsage is the cumulative token spend of the intercept fallback judge
// (worker='judge' rows in the always-on ledger), plus a recent daily series.
type JudgeUsage struct {
	Calls            int             `json:"calls"`
	InputTokens      int             `json:"input_tokens"`
	OutputTokens     int             `json:"output_tokens"`
	CacheReadTokens  int             `json:"cache_read_tokens"`
	CacheWriteTokens int             `json:"cache_write_tokens"`
	Daily            []JudgeDayUsage `json:"daily"`
}

// JudgeUsageStats returns the fallback judge's all-time token totals and a
// per-day series over the past `days` days (default 30). Sourced from the
// always-on llm_usage ledger, so it is accurate across pool rotation and
// interrupted/failed judge calls. days only bounds the daily series; totals are
// all-time.
func (d *DB) JudgeUsageStats(days int) (JudgeUsage, error) {
	if days <= 0 {
		days = 30
	}
	var u JudgeUsage
	err := d.QueryRow(`
SELECT COUNT(*), COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
       COALESCE(SUM(cache_read),0), COALESCE(SUM(cache_write),0)
FROM llm_usage
WHERE worker = 'judge'`).Scan(&u.Calls, &u.InputTokens, &u.OutputTokens,
		&u.CacheReadTokens, &u.CacheWriteTokens)
	if err != nil {
		return JudgeUsage{}, err
	}
	rows, err := d.Query(`
SELECT to_char(ts AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day,
       COUNT(*), COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0)
FROM llm_usage
WHERE worker = 'judge' AND ts >= now() - ($1 * interval '1 day')
GROUP BY day
ORDER BY day`, days)
	if err != nil {
		return JudgeUsage{}, err
	}
	defer rows.Close()
	u.Daily = []JudgeDayUsage{}
	for rows.Next() {
		var day JudgeDayUsage
		if err := rows.Scan(&day.Date, &day.Calls, &day.InputTokens, &day.OutputTokens); err != nil {
			return JudgeUsage{}, err
		}
		u.Daily = append(u.Daily, day)
	}
	if err := rows.Err(); err != nil {
		return JudgeUsage{}, err
	}
	return u, nil
}

// ParseExpID turns the exploration-id segment parsed from a session string into an
// int64 (0 when empty/non-numeric, e.g. chat sessions keyed by conversation id).
func ParseExpID(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// applyCostEur fills CostEur on each profile bucket from the stored per-profile
// prices (EUR per 1M tokens). Profiles without any price keep CostEur nil. The
// join is by profile name (llm_usage records the name, not the id); the first
// matching profile wins, and duplicate names are a configuration error the
// operator sees as a weird number, not a crash.
func applyCostEur(d *DB, out []ProfileUsage) error {
	rows, err := d.Query(`SELECT name, COALESCE(price_input_per_m,0), COALESCE(price_output_per_m,0), COALESCE(price_cache_read_per_m,0), COALESCE(price_cache_write_per_m,0) FROM llm_profiles`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type prices struct{ in, outp, cr, cw float64 }
	byName := map[string]prices{}
	seen := map[string]bool{}
	for rows.Next() {
		var n string
		var pr prices
		if err := rows.Scan(&n, &pr.in, &pr.outp, &pr.cr, &pr.cw); err != nil {
			return err
		}
		if !seen[n] {
			byName[n] = pr
			seen[n] = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range out {
		pr, ok := byName[out[i].ProfileName]
		if !ok || (pr.in == 0 && pr.outp == 0 && pr.cr == 0 && pr.cw == 0) {
			continue
		}
		// InputTokens already includes both cached subsets: Norma normalizes it to
		// input + cache read + cache write (OpenAI prompt_tokens semantics). The
		// fresh share is therefore input minus cache reads minus cache writes;
		// charging either subset at full input price as well bills it twice.
		// Clamped at zero for gateways that report the buckets disjointly.
		fresh := max(out[i].InputTokens-out[i].CacheReadTokens-out[i].CacheWriteTokens, 0)
		cost := float64(fresh)/1e6*pr.in + float64(out[i].OutputTokens)/1e6*pr.outp +
			float64(out[i].CacheReadTokens)/1e6*pr.cr + float64(out[i].CacheWriteTokens)/1e6*pr.cw
		c := cost
		out[i].CostEur = &c
	}
	return nil
}
