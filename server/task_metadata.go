package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
)

const (
	maxTaskNameRunes           = 200
	maxTaskMetadataRequestSize = 16 << 10
)

// taskTimeBreakdown returns where a task's wall-clock time went (LLM latency,
// Bash, lease waits, WebFetch, other tools) for the Overview card.
func (s *Server) taskTimeBreakdown(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if _, ok := s.m.Task(taskID); !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if s.m.pg == nil {
		writeJSON(w, 200, db.TaskTimeBreakdown{})
		return
	}
	out, err := s.m.pg.TaskTimeBreakdown(taskID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, out)
}

// updateTaskMetadata changes list-only task metadata. It intentionally does not
// touch lifecycle state, scheduling, or the task's immutable description/goal.
func (s *Server) updateTaskMetadata(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if _, ok := s.m.Task(taskID); !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxTaskMetadataRequestSize)
	var request struct {
		Name                  *string  `json:"name"`
		Pinned                *bool    `json:"pinned"`
		PlanQuietMode         *bool    `json:"plan_quiet_mode"`
		TargetGate            *bool    `json:"target_gate"`
		AgentScopeAutoApprove *bool    `json:"agent_scope_auto_approve"`
		EgressAllowAll        *bool    `json:"egress_allow_all"`
		BudgetEur             *float64 `json:"budget_eur"`
	}
	if err := decode(w, r, &request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	if request.Name == nil && request.Pinned == nil && request.PlanQuietMode == nil && request.TargetGate == nil && request.AgentScopeAutoApprove == nil && request.EgressAllowAll == nil && request.BudgetEur == nil {
		writeErr(w, http.StatusBadRequest, "at least one of name, pinned, plan_quiet_mode, target_gate, agent_scope_auto_approve, egress_allow_all or budget_eur must be provided")
		return
	}
	if request.BudgetEur != nil {
		if *request.BudgetEur < 0 || *request.BudgetEur > 1_000_000 {
			writeErr(w, http.StatusBadRequest, "budget_eur must be between 0 and 1,000,000 (0 = no cost budget)")
			return
		}
	}
	if request.Name != nil {
		name := strings.TrimSpace(*request.Name)
		if name == "" {
			writeErr(w, http.StatusBadRequest, "task name cannot be empty")
			return
		}
		if utf8.RuneCountInString(name) > maxTaskNameRunes {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("task name must be at most %d characters", maxTaskNameRunes))
			return
		}
		request.Name = &name
	}
	patch := db.TaskPatch{Name: request.Name, Pinned: request.Pinned, PlanQuietMode: request.PlanQuietMode, TargetGate: request.TargetGate, AgentScopeAutoApprove: request.AgentScopeAutoApprove, EgressAllowAll: request.EgressAllowAll, BudgetEur: request.BudgetEur}
	if patch.TargetGate != nil {
		patch.ChangedBy = s.approver(r)
		patch.ClientIP = clientIP(r, s.trustedProxies)
	}
	task, err := s.m.UpdateTaskMetadata(taskID, patch)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if task == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	writeJSON(w, http.StatusOK, taskDTO(task, s.resolvedTaskStatus(task)))
}
