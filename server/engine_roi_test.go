package server

import (
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

func roiTestConfig() roiConfig {
	return roiConfig{idleAfter: 30 * time.Minute, intentQuiet: 15 * time.Minute, hardAfter: 60 * time.Minute}
}

func at(h, m int) time.Time {
	return time.Date(2026, 12, 29, h, m, 0, 0, time.UTC)
}

// Task 56 timeline (LimaTTC): run 22:00, 57 facts, 0 useful finding, last
// intent created at 23:11, now 23:19. No useful finding for 79 min → hard stop.
func TestROIVerdictTask56Stops(t *testing.T) {
	m := db.TaskROIMarkers{RunStartedAt: at(22, 0), LastIntentAt: at(23, 11)}
	stop, reason, idle, _ := roiVerdict(roiTestConfig(), at(23, 19), m, nil, time.Time{})
	if !stop || reason != "hard" {
		t.Fatalf("stop=%v reason=%q, want hard stop", stop, reason)
	}
	if idle != 79*time.Minute {
		t.Fatalf("idle=%s, want 79m", idle)
	}
}

func TestROIVerdictIdleRuleNeedsBothTimers(t *testing.T) {
	cfg := roiTestConfig()
	m := db.TaskROIMarkers{RunStartedAt: at(22, 0), LastUsefulAt: at(23, 0), LastIntentAt: at(23, 20)}

	// 34 min without useful, but a new intent only 14 min ago → keep running.
	if stop, _, _, _ := roiVerdict(cfg, at(23, 34), m, nil, time.Time{}); stop {
		t.Fatal("stopped while a new intent is recent")
	}
	// At 23:35: idle 35 min (< 60 hard, >= 30) and no new intent for 15 min (>= 15) → idle stop.
	if stop, reason, _, _ := roiVerdict(cfg, at(23, 35), m, nil, time.Time{}); !stop || reason != "idle" {
		t.Fatalf("at 23:35 stop=%v reason=%q, want idle stop", stop, reason)
	}
}

func TestROIVerdictDefaultStopsAtIdleEvenWithRecentIntents(t *testing.T) {
	// Task 58 (FranceNIgga): run 01:30, only a low finding, new intent at
	// 01:56. At 02:01 (31 min without useful finding) the default config stops
	// the task even though the new intent is recent.
	m := db.TaskROIMarkers{RunStartedAt: at(1, 30), LastIntentAt: at(1, 56)}
	cfg := roiConfig{idleAfter: defaultROIIdleAfter, intentQuiet: defaultROIIntentQuiet, hardAfter: defaultROIHardAfter}
	stop, reason, idle, _ := roiVerdict(cfg, at(2, 1), m, nil, time.Time{})
	if !stop || reason != "idle" || idle != 31*time.Minute {
		t.Fatalf("stop=%v reason=%q idle=%s, want idle stop at 31m", stop, reason, idle)
	}
}

func TestROIVerdictHardCapIgnoresRecentIntents(t *testing.T) {
	m := db.TaskROIMarkers{RunStartedAt: at(22, 0), LastUsefulAt: at(23, 0), LastIntentAt: at(23, 55)}
	stop, reason, _, _ := roiVerdict(roiTestConfig(), at(24, 1), m, nil, time.Time{})
	if !stop || reason != "hard" {
		t.Fatalf("stop=%v reason=%q, want hard stop after 61m without useful finding", stop, reason)
	}
}

func TestROIVerdictRunStartIsTheFloor(t *testing.T) {
	// Markers from an earlier run (before RunStartedAt) must not count: a revived
	// run starts with a full window.
	m := db.TaskROIMarkers{RunStartedAt: at(22, 0), LastUsefulAt: at(21, 0), LastIntentAt: at(21, 30)}
	if stop, _, _, _ := roiVerdict(roiTestConfig(), at(22, 20), m, nil, time.Time{}); stop {
		t.Fatal("revived run stopped on timestamps of the earlier run")
	}
	// No run start yet → never stop.
	if stop, _, _, _ := roiVerdict(roiTestConfig(), at(23, 19), db.TaskROIMarkers{}, nil, time.Time{}); stop {
		t.Fatal("stopped without a run start")
	}
}

func TestROIVerdictPauseDoesNotCount(t *testing.T) {
	// Start 22:00, last useful finding and last intent 22:50, user pause
	// 23:00–23:40, now 23:40: running idle = 50 min − 40 min of pause = 10 min
	// → no stop.
	m := db.TaskROIMarkers{RunStartedAt: at(22, 0), LastUsefulAt: at(22, 50), LastIntentAt: at(22, 50)}
	pauses := []roiInterval{{start: at(23, 0), end: at(23, 40)}}
	if stop, _, idle, _ := roiVerdict(roiTestConfig(), at(23, 40), m, pauses, time.Time{}); stop || idle != 10*time.Minute {
		t.Fatalf("stop=%v idle=%s, want keep running with 10m idle", stop, idle)
	}
}

func TestROIVerdictResumeRestartsWindow(t *testing.T) {
	// Task resumed now after a long idle run: the resume floor restarts the
	// window, so it is not stopped at once.
	m := db.TaskROIMarkers{RunStartedAt: at(21, 0), LastIntentAt: at(21, 10)}
	if stop, _, _, _ := roiVerdict(roiTestConfig(), at(23, 45), m, nil, at(23, 40)); stop {
		t.Fatal("resumed task stopped on its pre-pause idle time")
	}
}

func TestROIVerdictDisabledAndOff(t *testing.T) {
	m := db.TaskROIMarkers{RunStartedAt: at(22, 0)}
	cfg := roiTestConfig()
	cfg.disabled = true
	if stop, _, _, _ := roiVerdict(cfg, at(23, 59), m, nil, time.Time{}); stop {
		t.Fatal("disabled config still stopped")
	}
	off := roiConfig{idleAfter: 0, intentQuiet: 0, hardAfter: 0}
	if stop, _, _, _ := roiVerdict(off, at(23, 59), m, nil, time.Time{}); stop {
		t.Fatal("all rules off still stopped")
	}
}

func TestROIEnvConfig(t *testing.T) {
	t.Setenv("ARTEX_ROI_DISABLED", "")
	t.Setenv("ARTEX_ROI_IDLE_AFTER", "")
	t.Setenv("ARTEX_ROI_INTENT_QUIET", "")
	t.Setenv("ARTEX_ROI_HARD_AFTER", "")
	cfg := roiConfigFromEnv()
	if cfg.disabled || cfg.idleAfter != 30*time.Minute || cfg.intentQuiet != 0 || cfg.hardAfter != 60*time.Minute {
		t.Fatalf("defaults = %+v", cfg)
	}
	t.Setenv("ARTEX_ROI_IDLE_AFTER", "20m")
	t.Setenv("ARTEX_ROI_HARD_AFTER", "off")
	t.Setenv("ARTEX_ROI_INTENT_QUIET", "bad")
	cfg = roiConfigFromEnv()
	if cfg.idleAfter != 20*time.Minute || cfg.hardAfter != 0 || cfg.intentQuiet != 0 {
		t.Fatalf("overrides = %+v", cfg)
	}
}

func TestROIObservePauseIntervals(t *testing.T) {
	e := NewEngine(nil)
	e.roiObserve("42", true, at(23, 0))
	e.roiObserve("42", true, at(23, 5)) // still paused: one interval
	e.roiObserve("42", false, at(23, 20))
	pauses, floor := e.roiSnapshot("42", at(23, 30))
	if len(pauses) != 1 || !pauses[0].start.Equal(at(23, 0)) || !pauses[0].end.Equal(at(23, 20)) {
		t.Fatalf("pauses = %+v, want one 23:00–23:20 interval", pauses)
	}
	if !floor.Equal(at(23, 20)) {
		t.Fatalf("floor = %v, want the resume time 23:20", floor)
	}
	e.resetSettledRun("42")
	if _, ok := e.roiStates.Load("42"); ok {
		t.Fatal("revive kept the ROI pause state")
	}
}
