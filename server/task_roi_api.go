package server

import (
	"strconv"
	"time"
)

// TaskROIDTO is the stop-loss / ROI summary shown on the task Overview. Amounts
// are in the priced spend unit (USD base, like cost_eur); the UI converts them
// with the selected currency.
type TaskROIDTO struct {
	SpentUSD                   float64 `json:"spent_usd"`
	BaseUSD                    float64 `json:"base_usd"`
	CreditsUSD                 float64 `json:"credits_usd"`
	AllowedUSD                 float64 `json:"allowed_usd"`
	HardCapUSD                 float64 `json:"hard_cap_usd"`
	NoHighCriticalSeconds      int64   `json:"no_high_critical_seconds"`
	NoHighCriticalAfterSeconds int64   `json:"no_high_critical_after_seconds"`
	Critical                   int     `json:"critical"`
	High                       int     `json:"high"`
	Medium                     int     `json:"medium"`
	Low                        int     `json:"low"`
	StopLoss                   bool    `json:"stop_loss"`
	StopReason                 string  `json:"stop_reason,omitempty"`
}

// taskROIDTO builds the stop-loss summary for one task detail response. Returns
// nil when the stop-loss is disabled or the store is unavailable.
func (s *Server) taskROIDTO(t *Task) *TaskROIDTO {
	if t == nil || s.m == nil || s.m.pg == nil {
		return nil
	}
	cfg := roiConfigFromEnv()
	if cfg.disabled || cfg.slDisabled {
		return nil
	}
	id, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || id <= 0 {
		return nil
	}
	m, err := s.m.pg.TaskROIMarkers(id)
	if err != nil {
		return nil
	}
	sc, err := s.m.pg.TaskFindingSeverityCounts(id)
	if err != nil {
		return nil
	}
	spent := 0.0
	if c, err := s.m.pg.TaskRunCostEur(t.ID); err == nil && c != nil {
		spent = *c
	}
	counts := roiSeverityCounts{Critical: sc.Critical, High: sc.High, Medium: sc.Medium, Low: sc.Low}
	base, credits, hardCap, allowed := roiStopLossAllowance(cfg, t.BudgetEur, counts)
	now := time.Now()
	var pauses []roiInterval
	var floor time.Time
	if s.engine != nil {
		pauses, floor = s.engine.roiSnapshot(t.ID, now)
	}
	stop, reason, _, _, _, noHigh := stopLossVerdict(cfg, now, m, pauses, floor, spent, t.BudgetEur, counts)
	return &TaskROIDTO{
		SpentUSD:                   spent,
		BaseUSD:                    base,
		CreditsUSD:                 credits,
		AllowedUSD:                 allowed,
		HardCapUSD:                 hardCap,
		NoHighCriticalSeconds:      int64(noHigh / time.Second),
		NoHighCriticalAfterSeconds: int64(cfg.slNoHighAfter / time.Second),
		Critical:                   sc.Critical,
		High:                       sc.High,
		Medium:                     sc.Medium,
		Low:                        sc.Low,
		StopLoss:                   stop,
		StopReason:                 reason,
	}
}
