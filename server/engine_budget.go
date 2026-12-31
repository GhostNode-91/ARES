package server

import (
	"context"
	"log"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/llmrec"
)

// Hierarchical run budgets (agent/budget.go), off unless an ARTEX_*_BUDGET_* env
// var is set. Every helper here is a no-op when budgetFor returns nil.

// budgetFor returns the task's budget ledger, created on first use from the env
// (or unlimited when only a per-task cost budget is configured); nil when no
// budget is configured (passthrough).
func (e *Engine) budgetFor(taskID string) *agent.BudgetLedger {
	if v, ok := e.budgets.Load(taskID); ok {
		if l := v.(*agent.BudgetLedger); l != nil {
			return l
		}
	}
	created := agent.NewBudgetLedger(agent.BudgetsFromEnv())
	if created == nil && e.m != nil {
		if t, ok := e.m.Task(taskID); ok && t.BudgetEur > 0 {
			created = agent.NewUnlimitedBudgetLedger()
		}
	}
	if created == nil {
		return nil
	}
	e.seedBudget(taskID, created)
	v, loaded := e.budgets.LoadOrStore(taskID, created)
	if loaded {
		if l := v.(*agent.BudgetLedger); l != nil {
			return l
		}
		e.budgets.Store(taskID, created)
	}
	return created
}

type costBudgetCache struct {
	at      time.Time
	reached bool
}

// costBudgetReached reports whether the task has a cost budget and its priced
// llm_usage spend has reached it. Results are cached for a few seconds so the
// worker claim loop does not query the ledger every second.
func (e *Engine) costBudgetReached(taskID string) bool {
	if e == nil || e.m == nil || e.m.pg == nil {
		return false
	}
	t, ok := e.m.Task(taskID)
	if !ok || t.BudgetEur <= 0 {
		return false
	}
	now := time.Now()
	if v, ok := e.costCache.Load(taskID); ok {
		if c := v.(costBudgetCache); now.Sub(c.at) < 3*time.Second {
			return c.reached
		}
	}
	reached := false
	if cost, err := e.m.pg.TaskCostEur(taskID); err == nil && cost != nil && *cost >= t.BudgetEur {
		reached = true
	}
	e.costCache.Store(taskID, costBudgetCache{at: now, reached: reached})
	return reached
}

// seedBudget rebuilds spent tokens and turns from llm_usage for every new
// ledger. budgetFor calls it on first use, and again after resetSettledRun or
// StopTask deletes the ledger in this same process. The in-memory sink runs
// before the row is inserted, so a call that happens after this seed is
// counted once. A nil ledger means no budget is configured and nothing is read.
// Only the current run counts (tasks.run_budget_since), so a revive starts with
// a full allowance instead of the lifetime spend that had already exhausted the
// cap and refused every revive. The restore does not rebuild per-worker
// averages, so the next worker estimate starts from the defaults until a worker
// finishes against this ledger.
func (e *Engine) seedBudget(taskID string, ledger *agent.BudgetLedger) {
	if ledger == nil || e == nil || e.m == nil || e.m.pg == nil || taskID == "" {
		return
	}
	tokens, turns, err := e.m.pg.TaskRunLLMSpend(taskID)
	if err != nil {
		log.Printf("[budget] task %s: cannot restore spend from llm_usage: %v", taskID, err)
		return
	}
	if tokens == 0 && turns == 0 {
		return
	}
	ledger.RestoreSpend(agent.Spend{Tokens: tokens, Turns: turns})
	log.Printf("[budget] task %s restored %d tokens / %d turns from llm_usage", taskID, tokens, turns)
}

// budgetStop is the enforcement point of a planner round: it logs the remaining
// budget and, once no planner+worker cycle can be afforded any more, starts the
// forced wrap-up (exactly once: the settle sequence with the budget words) and
// reports that the normal round must not run. ctx is the planner loop's context.
func (e *Engine) budgetStop(ctx context.Context, t *Task) bool {
	if e.costBudgetReached(t.ID) {
		l := e.budgetFor(t.ID)
		if l != nil && l.BeginWrapup() {
			log.Printf("[budget] task %s cost budget of %.2f EUR reached, forced wrap-up", t.ID, t.BudgetEur)
			e.settleTask(ctx, t, db.EndReasonBudget)
		}
		return true
	}
	l := e.budgetFor(t.ID)
	if l == nil {
		return false
	}
	st := l.State()
	log.Printf("[budget] task %s planner round: %s", t.ID, st.Line())
	if st.Plan {
		return false
	}
	if l.BeginWrapup() {
		log.Printf("[budget] task %s cannot afford another planner+worker cycle (planner estimate %d tokens / %d turns, worker estimate %d tokens / %d turns), forced wrap-up",
			t.ID, st.PlannerEstimate.Tokens, st.PlannerEstimate.Turns, st.Estimate.Tokens, st.Estimate.Turns)
		e.settleTask(ctx, t, db.EndReasonBudget)
	}
	return true
}

// budgetRoundCtx attaches a planner round's budget (the one-line remaining
// budget, the wrap-up flag, and its per-round meter) and meters the round's
// own calls into both the round meter and the task ledger.
func (e *Engine) budgetRoundCtx(ctx context.Context, t *Task, wrapup bool) context.Context {
	l := e.budgetFor(t.ID)
	if l == nil {
		return ctx
	}
	m := l.StartPlannerRound(wrapup)
	ctx = agent.WithBudgetRound(ctx, agent.BudgetRound{Line: l.State().Line(), WrapUp: wrapup, Meter: m})
	return llmrec.WithUsageSink(ctx, m.Record)
}

// budgetBlocksClaim reports whether a worker must not claim a new intent: the
// remaining task budget is below one worker's cost estimate, or the wrap-up started.
func (e *Engine) budgetBlocksClaim(taskID string) bool {
	if e.costBudgetReached(taskID) {
		return true
	}
	l := e.budgetFor(taskID)
	return l != nil && !l.State().Dispatch
}

// budgetBlocksPlan reports whether a normal planner round (or terminal revival)
// must not start: the remaining task budget cannot cover a planner+worker cycle,
// or the wrap-up has already started.
func (e *Engine) budgetBlocksPlan(taskID string) bool {
	if e.costBudgetReached(taskID) {
		return true
	}
	l := e.budgetFor(taskID)
	return l != nil && !l.State().Plan
}

// budgetHardExhausted reports whether lifetime task spend has exceeded the
// configured task budget plus its wrap-up reserve (circuit breaker).
func (e *Engine) budgetHardExhausted(taskID string) bool {
	l := e.budgetFor(taskID)
	return l != nil && l.State().HardExhausted
}

// budgetIntent opens the meter of one worker run: ctx meters its calls and
// clamps its turns; the returned meter feeds the tool hook. nil = no budget.
func (e *Engine) budgetIntent(ctx context.Context, taskID string) (context.Context, *agent.IntentMeter) {
	l := e.budgetFor(taskID)
	if l == nil {
		return ctx, nil
	}
	m := l.StartIntent()
	return llmrec.WithUsageSink(agent.WithIntentMeter(ctx, m), m.Record), m
}
