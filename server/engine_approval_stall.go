package server

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
)

// Approval stall stop: a task that stays blocked on a pending operator
// approval is stopped instead of waiting forever. The bound is the age of the
// oldest pending approval request of the task (ARTEX_APPROVAL_STALL_AFTER,
// default 30m, "off" disables the rule). It reuses the settle sequence of the
// ROI stop with end_reason="approval_wait". Pure Go: no LLM call.

const defaultApprovalStallAfter = 30 * time.Minute

func approvalStallAfterFromEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("ARTEX_APPROVAL_STALL_AFTER"))
	if raw == "" {
		return defaultApprovalStallAfter
	}
	if strings.EqualFold(raw, "off") {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return defaultApprovalStallAfter
	}
	return d
}

// approvalStallStop is the planner-round enforcement point of the approval
// stall stop. It reports that the normal round must not run.
func (e *Engine) approvalStallStop(ctx context.Context, t *Task) bool {
	after := approvalStallAfterFromEnv()
	if after <= 0 || e.m == nil || e.m.pg == nil {
		return false
	}
	since, ok, err := e.m.pg.PendingApprovalSince(t.ID)
	if err != nil || !ok {
		return false
	}
	waited := time.Since(since)
	if waited < after {
		return false
	}
	log.Printf("[approval] task %s blocked on a pending approval for %s (request since %s, bound %s), stopping",
		t.ID, waited.Round(time.Second), since.UTC().Format(time.RFC3339), after)
	if id, perr := strconv.ParseInt(t.ID, 10, 64); perr == nil && e.m.interceptor != nil {
		_ = e.m.interceptor.CloseTargetRequests(db.TargetScopeRef{TaskID: id},
			"task stopped after waiting too long for an approval decision")
	}
	e.settleTask(ctx, t, db.EndReasonApprovalWait)
	return true
}
