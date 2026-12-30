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
	LastIntentAt time.Time // newest intent node of this task
}

// TaskROIMarkers reads the ROI timestamps of a task in one query. Low findings,
// facts and other node kinds do not count as useful. The run start is
// run_budget_since (reset on every revive/admission), so an earlier run never
// makes a revived run look idle.
func (d *DB) TaskROIMarkers(taskID int64) (TaskROIMarkers, error) {
	var runStart, useful, intent sql.NullTime
	err := d.QueryRow(`SELECT
  COALESCE(t.run_budget_since, t.first_run_at),
  (SELECT MAX(f.created_at) FROM findings f
    WHERE f.task_id=t.id AND lower(btrim(f.severity)) IN ('medium','high','critical')),
  (SELECT MAX(n.created_at) FROM exploration_nodes n
    WHERE n.exploration_id=t.exploration_id AND n.kind='intent')
FROM tasks t WHERE t.id=$1`, taskID).Scan(&runStart, &useful, &intent)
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
	if intent.Valid {
		m.LastIntentAt = intent.Time
	}
	return m, nil
}
