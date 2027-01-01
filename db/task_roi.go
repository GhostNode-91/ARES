package db

import (
	"database/sql"
	"time"
)

// TaskROIMarkers holds the timestamps that drive the ROI stop
// (server/engine_roi.go): the start of the current run, the newest useful
// finding (severity medium/high/critical) and the newest intent node.
// A missing timestamp comes back as the zero time.
type TaskROIMarkers struct {
	RunStartedAt time.Time // tasks.run_budget_since, else first_run_at
	LastUsefulAt time.Time // newest finding with severity medium/high/critical
	LastHighAt   time.Time // newest finding with severity high/critical (stop-loss clock)
	LastIntentAt time.Time // newest intent node of this task
}

// TaskSeverityCounts is the per-severity finding count of one task, used by the
// value-based stop-loss (critical/high extend the allowed spend, medium a little).
type TaskSeverityCounts struct {
	Critical int
	High     int
	Medium   int
	Low      int
}

// TaskROIMarkers reads the ROI timestamps of a task in one query. Low findings,
// facts and other node kinds do not count as useful. The run start is
// run_budget_since (reset on every revive/admission), so an earlier run never
// makes a revived run look idle.
func (d *DB) TaskROIMarkers(taskID int64) (TaskROIMarkers, error) {
	var runStart, useful, high, intent sql.NullTime
	err := d.QueryRow(`SELECT
  COALESCE(t.run_budget_since, t.first_run_at),
  (SELECT MAX(f.created_at) FROM findings f
    WHERE f.task_id=t.id AND lower(btrim(f.severity)) IN ('medium','high','critical')),
  (SELECT MAX(f.created_at) FROM findings f
    WHERE f.task_id=t.id AND lower(btrim(f.severity)) IN ('high','critical')),
  (SELECT MAX(n.created_at) FROM exploration_nodes n
    WHERE n.exploration_id=t.exploration_id AND n.kind='intent')
FROM tasks t WHERE t.id=$1`, taskID).Scan(&runStart, &useful, &high, &intent)
	if err != nil {
		return TaskROIMarkers{}, err
	}
	var m TaskROIMarkers
	if runStart.Valid {
		m.RunStartedAt = runStart.Time
	}
	if useful.Valid {
		m.LastUsefulAt = useful.Time
	}
	if high.Valid {
		m.LastHighAt = high.Time
	}
	if intent.Valid {
		m.LastIntentAt = intent.Time
	}
	return m, nil
}

// TaskFindingSeverityCounts counts a task's findings by severity for the
// value-based stop-loss. Unknown/empty severities are ignored.
func (d *DB) TaskFindingSeverityCounts(taskID int64) (TaskSeverityCounts, error) {
	var c TaskSeverityCounts
	if d == nil || taskID <= 0 {
		return c, nil
	}
	err := d.QueryRow(`SELECT
  COALESCE(SUM(CASE WHEN lower(btrim(severity))='critical' THEN 1 ELSE 0 END),0),
  COALESCE(SUM(CASE WHEN lower(btrim(severity))='high' THEN 1 ELSE 0 END),0),
  COALESCE(SUM(CASE WHEN lower(btrim(severity))='medium' THEN 1 ELSE 0 END),0),
  COALESCE(SUM(CASE WHEN lower(btrim(severity))='low' THEN 1 ELSE 0 END),0)
FROM findings WHERE task_id=$1`, taskID).Scan(&c.Critical, &c.High, &c.Medium, &c.Low)
	return c, err
}
