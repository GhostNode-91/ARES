package db

import (
	"context"
	"database/sql"
	"errors"
)

// TaskTimeBreakdown summarizes where a task's wall-clock time went, from the
// always-on llm_usage latency and the paired tool_use/tool_result activity rows.
type TaskTimeBreakdown struct {
	WallSeconds        float64 `json:"wall_seconds"`
	LLMSeconds         float64 `json:"llm_seconds"`
	BashSeconds        float64 `json:"bash_seconds"`
	WaitLeaseSeconds   float64 `json:"wait_lease_seconds"`
	WebFetchSeconds    float64 `json:"webfetch_seconds"`
	OtherToolSeconds   float64 `json:"other_tool_seconds"`
	BashCalls          int     `json:"bash_calls"`
	WaitLeaseCalls     int     `json:"wait_lease_calls"`
	LLMCalls           int     `json:"llm_calls"`
}

// TaskTimeBreakdown computes the breakdown for one task id. Missing task gives
// zero values. Tool durations are the sum of tool_use→tool_result spans (a
// parallel tool batch contributes the sum of its spans, not the wall overlap).
func (d *DB) TaskTimeBreakdown(taskID string) (TaskTimeBreakdown, error) {
	var out TaskTimeBreakdown
	if d == nil || taskID == "" {
		return out, nil
	}
	var expID int64
	var completed sql.NullTime
	err := d.QueryRowContext(context.Background(), `SELECT exploration_id, completed_at FROM tasks WHERE id::text=$1 AND deleted_at IS NULL`, taskID).Scan(&expID, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	// Wall clock from the first real run (or creation) to completion/now,
	// excluding backend downtime recorded on the task.
	var wall float64
	if err := d.QueryRow(`
SELECT GREATEST(COALESCE(EXTRACT(EPOCH FROM (COALESCE($2::timestamptz, now()) - COALESCE(first_run_at, created_at))),0) - COALESCE(downtime_seconds,0), 0)
FROM tasks WHERE id::text=$1`, taskID, completed).Scan(&wall); err == nil && wall > 0 {
		out.WallSeconds = wall
	}
	// LLM latency sum.
	if err := d.QueryRow(`
SELECT COALESCE(SUM(latency_ms),0)::double precision/1000, COUNT(*)
FROM llm_usage WHERE task_id=$1`, taskID).Scan(&out.LLMSeconds, &out.LLMCalls); err != nil {
		return out, err
	}
	// Tool spans by tool name.
	rows, err := d.Query(`
SELECT COALESCE(u.tool,''),
       COUNT(*),
       COALESCE(SUM(GREATEST(EXTRACT(EPOCH FROM (r.created_at - u.created_at)), 0)),0)
FROM activity u
JOIN activity r ON r.exploration_id=u.exploration_id AND r.tool_use_id=u.tool_use_id AND r.kind='tool_result'
WHERE u.exploration_id=$1 AND u.kind='tool_use' AND u.tool_use_id IS NOT NULL
GROUP BY u.tool`, expID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var tool string
		var calls int
		var secs float64
		if err := rows.Scan(&tool, &calls, &secs); err != nil {
			return out, err
		}
		switch tool {
		case "Bash":
			out.BashSeconds += secs
			out.BashCalls += calls
		case "wait_for_lease", "sleep":
			out.WaitLeaseSeconds += secs
			out.WaitLeaseCalls += calls
		case "WebFetch":
			out.WebFetchSeconds += secs
		default:
			out.OtherToolSeconds += secs
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, nil
}
