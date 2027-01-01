package server

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
)

// ROI stop (D1): a task that spends tokens without a useful result is settled
// like a run-budget wrap-up (same settle sequence, end_reason="roi").
// A useful result is a finding with severity medium, high or critical; low
// findings, facts and other notes do not count. The decision is pure Go: it
// reads timestamps from Postgres and never calls the LLM.
//
// Two rules, both in running time (paused time does not count):
//   - idle: no useful finding for ARTEX_ROI_IDLE_AFTER (30m), whatever the new
//     intents; ARTEX_ROI_INTENT_QUIET (default off) adds an optional extra
//     condition "no new intent for that long";
//   - hard: no useful finding for ARTEX_ROI_HARD_AFTER (60m), whatever the intents.
//
// ARTEX_ROI_DISABLED=1 turns the stop off; a threshold set to "off" disables
// that single rule.

const (
	defaultROIIdleAfter   = 30 * time.Minute
	defaultROIIntentQuiet = 0 // off: new intents alone do not keep a task alive
	defaultROIHardAfter   = 60 * time.Minute

	// Value-based stop-loss (ROI v2): the exploration floor every task gets, the
	// credit earned by each finding severity, the default safety ceiling, and the
	// no-high/critical clock. All amounts are in the priced spend unit (USD base,
	// same unit as llm_profiles.price_*_per_m and tasks.budget_eur).
	// The safety ceiling must sit above what real findings earn: $2.50 cut a task
	// with 1 critical + 6 high findings (allowed $11.50) and caused repeated
	// immediate stop-loss on revive. A task's explicit budget still overrides it.
	defaultSLBaseUSD     = 1.00
	defaultSLCriticalUSD = 3.00
	defaultSLHighUSD     = 1.00
	defaultSLMediumUSD   = 0.30
	defaultSLHardUSD     = 15.00
	defaultSLNoHighAfter = 40 * time.Minute
)

type roiConfig struct {
	disabled    bool
	idleAfter   time.Duration
	intentQuiet time.Duration
	hardAfter   time.Duration
	// stop-loss v2
	slDisabled    bool
	slBaseUSD     float64
	slCriticalUSD float64
	slHighUSD     float64
	slMediumUSD   float64
	slHardUSD     float64
	slNoHighAfter time.Duration
}

// roiConfigFromEnv reads the ROI thresholds from the env. Invalid values keep
// the default.
func roiConfigFromEnv() roiConfig {
	c := roiConfig{
		idleAfter: defaultROIIdleAfter, intentQuiet: defaultROIIntentQuiet, hardAfter: defaultROIHardAfter,
		slBaseUSD: defaultSLBaseUSD, slCriticalUSD: defaultSLCriticalUSD, slHighUSD: defaultSLHighUSD,
		slMediumUSD: defaultSLMediumUSD, slHardUSD: defaultSLHardUSD, slNoHighAfter: defaultSLNoHighAfter,
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ARTEX_ROI_DISABLED"))) {
	case "1", "true", "yes":
		c.disabled = true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ARTEX_ROI_SL_DISABLED"))) {
	case "1", "true", "yes":
		c.slDisabled = true
	}
	c.idleAfter = roiEnvDuration("ARTEX_ROI_IDLE_AFTER", c.idleAfter)
	c.intentQuiet = roiEnvDuration("ARTEX_ROI_INTENT_QUIET", c.intentQuiet)
	c.hardAfter = roiEnvDuration("ARTEX_ROI_HARD_AFTER", c.hardAfter)
	c.slBaseUSD = roiEnvFloat("ARTEX_ROI_SL_BASE_USD", c.slBaseUSD)
	c.slCriticalUSD = roiEnvFloat("ARTEX_ROI_SL_CRITICAL_USD", c.slCriticalUSD)
	c.slHighUSD = roiEnvFloat("ARTEX_ROI_SL_HIGH_USD", c.slHighUSD)
	c.slMediumUSD = roiEnvFloat("ARTEX_ROI_SL_MEDIUM_USD", c.slMediumUSD)
	c.slHardUSD = roiEnvFloat("ARTEX_ROI_SL_HARD_USD", c.slHardUSD)
	c.slNoHighAfter = roiEnvDuration("ARTEX_ROI_SL_NO_HIGH_AFTER", c.slNoHighAfter)
	return c
}

func roiEnvFloat(name string, def float64) float64 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 {
		return def
	}
	return v
}

func roiEnvDuration(name string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	if strings.EqualFold(raw, "off") {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return def
	}
	return d
}

// roiInterval is one user-pause interval [start, end).
type roiInterval struct {
	start time.Time
	end   time.Time
}

// roiState is the pause bookkeeping of one task: paused time must not count as
// idle time.
type roiState struct {
	mu          sync.Mutex
	pausedSince time.Time
	pauses      []roiInterval
	// floor is the resume time of the last observed pause: a resumed task gets a
	// fresh ROI window (the idle clock of the run before the pause does not count).
	floor time.Time
}

func (e *Engine) roiStateFor(taskID string) *roiState {
	v, _ := e.roiStates.LoadOrStore(taskID, &roiState{})
	return v.(*roiState)
}

// roiObserve records pause/resume transitions for the task. Called on every
// planner-loop pass (including heartbeats while paused) with the user pause flag.
func (e *Engine) roiObserve(taskID string, paused bool, now time.Time) {
	st := e.roiStateFor(taskID)
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case paused && st.pausedSince.IsZero():
		st.pausedSince = now
	case !paused && !st.pausedSince.IsZero():
		st.pauses = append(st.pauses, roiInterval{st.pausedSince, now})
		if len(st.pauses) > 64 {
			st.pauses = st.pauses[len(st.pauses)-64:]
		}
		st.pausedSince = time.Time{}
		st.floor = now
	}
}

func (e *Engine) roiMarkRestart(taskID string, now time.Time) {
	st := e.roiStateFor(taskID)
	st.mu.Lock()
	defer st.mu.Unlock()
	// Backend downtime is not running time: start a fresh ROI window after a
	// restart instead of counting the outage as idle time and stopping the task.
	st.floor = now
	st.pausedSince = time.Time{}
}

func (e *Engine) roiSnapshot(taskID string, now time.Time) (pauses []roiInterval, floor time.Time) {
	st := e.roiStateFor(taskID)
	st.mu.Lock()
	defer st.mu.Unlock()
	pauses = append([]roiInterval(nil), st.pauses...)
	if !st.pausedSince.IsZero() {
		pauses = append(pauses, roiInterval{st.pausedSince, now})
	}
	return pauses, st.floor
}

// roiVerdict is the ROI decision for one check: now is the wall clock, m the DB
// markers, pauses the pause intervals of the run, floor the resume time of the
// last observed pause (zero = none). It returns stop, the rule that fired
// ("idle" or "hard"), the time since the last useful finding and the time since
// the last new intent, both in running time.
func roiVerdict(cfg roiConfig, now time.Time, m db.TaskROIMarkers, pauses []roiInterval, floor time.Time) (stop bool, reason string, idle, intentQuiet time.Duration) {
	if cfg.disabled || m.RunStartedAt.IsZero() {
		return false, "", 0, 0
	}
	// Nothing before the current run starts counts, and a resume after a user
	// pause restarts the window.
	base := m.RunStartedAt
	if floor.After(base) {
		base = floor
	}
	lastUseful := base
	if m.LastUsefulAt.After(lastUseful) {
		lastUseful = m.LastUsefulAt
	}
	lastIntent := base
	if m.LastIntentAt.After(lastIntent) {
		lastIntent = m.LastIntentAt
	}
	idle = roiActiveSince(now, lastUseful, pauses)
	intentQuiet = roiActiveSince(now, lastIntent, pauses)
	if cfg.hardAfter > 0 && idle >= cfg.hardAfter {
		return true, "hard", idle, intentQuiet
	}
	if cfg.idleAfter > 0 && idle >= cfg.idleAfter && (cfg.intentQuiet <= 0 || intentQuiet >= cfg.intentQuiet) {
		return true, "idle", idle, intentQuiet
	}
	return false, "", idle, intentQuiet
}

// roiSeverityCounts is the stop-loss view of a task's findings.
type roiSeverityCounts struct {
	Critical int
	High     int
	Medium   int
	Low      int
}

// roiStopLossAllowance returns the stop-loss budget: the exploration floor plus
// the credits earned by findings, capped by the task's explicit cost budget when
// set, else by the default hard cap.
func roiStopLossAllowance(cfg roiConfig, taskBudgetUSD float64, counts roiSeverityCounts) (base, credits, hardCap, allowed float64) {
	base = cfg.slBaseUSD
	credits = float64(counts.Critical)*cfg.slCriticalUSD +
		float64(counts.High)*cfg.slHighUSD +
		float64(counts.Medium)*cfg.slMediumUSD
	hardCap = cfg.slHardUSD
	if taskBudgetUSD > 0 {
		hardCap = taskBudgetUSD
	}
	allowed = base + credits
	if hardCap > 0 && allowed > hardCap {
		allowed = hardCap
	}
	return base, credits, hardCap, allowed
}

// stopLossVerdict applies the value-based stop-loss (ROI v2):
//   - no_high: no high/critical finding for slNoHighAfter running time and the
//     exploration floor has been spent → stop (low/medium do NOT reset this clock);
//   - budget: spent >= allowed (floor + severity credits, capped by hard cap).
//
// It returns the same noHigh running time for display.
func stopLossVerdict(cfg roiConfig, now time.Time, m db.TaskROIMarkers, pauses []roiInterval, floor time.Time, spentUSD, taskBudgetUSD float64, counts roiSeverityCounts) (stop bool, reason string, base, credits, allowed float64, noHigh time.Duration) {
	if cfg.disabled || cfg.slDisabled || m.RunStartedAt.IsZero() {
		return false, "", 0, 0, 0, 0
	}
	anchor := m.RunStartedAt
	if floor.After(anchor) {
		anchor = floor
	}
	base, credits, _, allowed = roiStopLossAllowance(cfg, taskBudgetUSD, counts)
	highSince := anchor
	if m.LastHighAt.After(highSince) {
		highSince = m.LastHighAt
	}
	noHigh = roiActiveSince(now, highSince, pauses)
	if cfg.slNoHighAfter > 0 && noHigh >= cfg.slNoHighAfter && spentUSD >= base && spentUSD > 0 {
		return true, "no_high", base, credits, allowed, noHigh
	}
	if allowed > 0 && spentUSD >= allowed {
		return true, "budget", base, credits, allowed, noHigh
	}
	return false, "", base, credits, allowed, noHigh
}

// roiActiveSince is the running time since ts: wall time minus the part of the
// pause intervals that falls inside [ts, now].
func roiActiveSince(now, ts time.Time, pauses []roiInterval) time.Duration {
	if !now.After(ts) {
		return 0
	}
	d := now.Sub(ts)
	for _, p := range pauses {
		start, end := p.start, p.end
		if start.Before(ts) {
			start = ts
		}
		if end.IsZero() || end.After(now) {
			end = now
		}
		if end.After(start) {
			d -= end.Sub(start)
		}
	}
	if d < 0 {
		d = 0
	}
	return d
}

// roiStop is the planner-round enforcement point of the ROI stop. It reads the
// task markers from Postgres, applies roiVerdict and, on a stop, starts the
// settle sequence with end_reason="roi" (once). It reports that the normal
// round must not run. No LLM call is made for the decision.
func (e *Engine) roiStop(ctx context.Context, t *Task) bool {
	cfg := roiConfigFromEnv()
	if cfg.disabled || e.m == nil || e.m.pg == nil {
		return false
	}
	id, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil {
		return false
	}
	m, err := e.m.pg.TaskROIMarkers(id)
	if err != nil {
		log.Printf("[roi] task %s cannot read ROI markers: %v", t.ID, err)
		return false
	}
	now := time.Now()
	pauses, floor := e.roiSnapshot(t.ID, now)
	stop, reason, idle, intentQuiet := roiVerdict(cfg, now, m, pauses, floor)
	if stop {
		log.Printf("[roi] task %s stop (%s): no useful finding for %s, no new intent for %s",
			t.ID, reason, idle.Round(time.Second), intentQuiet.Round(time.Second))
		e.settleTask(ctx, t, db.EndReasonROI)
		return true
	}
	// Stop-loss v2 (value-based): spend relative to findings, and a clock on
	// high/critical findings only (low/medium do not extend the run forever).
	spent := 0.0
	if c, cerr := e.m.pg.TaskRunCostEur(t.ID); cerr == nil && c != nil {
		spent = *c
	}
	sc, cerr := e.m.pg.TaskFindingSeverityCounts(id)
	if cerr != nil {
		log.Printf("[roi] task %s cannot read severity counts: %v", t.ID, cerr)
		return false
	}
	stopSL, slReason, _, credits, allowed, noHigh := stopLossVerdict(cfg, now, m, pauses, floor, spent, t.BudgetEur, roiSeverityCounts{
		Critical: sc.Critical, High: sc.High, Medium: sc.Medium, Low: sc.Low,
	})
	if !stopSL {
		return false
	}
	log.Printf("[roi] task %s stop-loss (%s): spent=$%.2f allowed=$%.2f credits=$%.2f, no high/critical for %s, findings crit=%d high=%d med=%d low=%d",
		t.ID, slReason, spent, allowed, credits, noHigh.Round(time.Second), sc.Critical, sc.High, sc.Medium, sc.Low)
	e.settleTask(ctx, t, db.EndReasonROI)
	return true
}
