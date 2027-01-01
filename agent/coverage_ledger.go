package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

// recordCoverage writes one coverage-ledger entry (db/coverage_ledger.go). It is a
// coverage-only tool: dropped from the tool list when the task's coverage_enabled
// is false, and its handler refuses to write in that case. Missing evidence or
// reason is accepted and surfaced as a gap (warn, do not block).
func (t *ToolSet) recordCoverage() actool.CoreTool {
	return writeTool(
		"record_coverage",
		"Record what you examined on a surface for one risk class (use the goal's vulnclass as risk_area when it applies), including negative results, so an absent finding is never read as a clean target.",
		obj(map[string]any{
			"surface":   str("what was examined: a URL, endpoint, parameter, host or feature"),
			"risk_area": str("risk class, e.g. sqli, xss, idor"),
			"outcome":   map[string]any{"type": "string", "enum": []string{db.OutcomeReported, db.OutcomeNoIssueFound, db.OutcomeRuledOut, db.OutcomeNotApplicable, db.OutcomeNeedsFollowUp}, "description": "result for this surface and risk class"},
			"evidence":  str("required for no_issue_found: a fact id, intent id or traffic id that shows the test"),
			"reason":    str("required for ruled_out and not_applicable: why"),
			"discovery_artifact": map[string]any{
				"type":        "object",
				"description": "required when declaring a route space exhausted",
				"properties": map[string]any{
					"wordlist_run": map[string]any{
						"type":        "object",
						"description": "the real wordlist run (e.g. skills/api-recon/wordlists/api.txt, entries_tested >= 50)",
						"properties": map[string]any{
							"wordlist":       str("wordlist path used"),
							"entries_tested": map[string]any{"type": "integer", "description": "number of entries tested (>= 50)"},
							"discovered":     stringListSchema("paths/routes discovered by the wordlist run"),
						},
					},
					"nested_paths":            stringListSchema("nested paths tested under discovered routes"),
					"parameters_tested":       stringListSchema("parameters tested"),
					"method_matrix":           stringListSchema("HTTP methods tested (GET, POST, PUT, PATCH, DELETE, OPTIONS)"),
					"static_docs_js_reviewed": stringListSchema("static docs / JS files reviewed"),
				},
			},
		}, "surface", "risk_area", "outcome"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if t.coverageDisabled {
				return actool.Errorf("record_coverage is disabled: the coverage feature is off for this task"), nil
			}
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("record_coverage requires a task context"), nil
			}
			var raw struct {
				db.CoverageEntry
				DiscoveryArtifact *DiscoveryArtifact `json:"discovery_artifact"`
			}
			if err := json.Unmarshal(normalizeRecordCoverageInput(in), &raw); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			e := raw.CoverageEntry
			e.Outcome = strings.ToLower(strings.TrimSpace(e.Outcome))
			e.Worker, e.IntentID = t.worker, t.ownerNode
			exhaustClaim := isRouteDiscoveryRiskArea(e.RiskArea) && (e.Outcome == db.OutcomeNoIssueFound || e.Outcome == db.OutcomeRuledOut)
			if raw.DiscoveryArtifact != nil || exhaustClaim {
				if raw.DiscoveryArtifact == nil {
					return actool.Errorf(missingDiscoveryCoverageError(nil).Error()), nil
				}
				if missing := raw.DiscoveryArtifact.MissingChecks(); len(missing) > 0 {
					return actool.Errorf("discovery_artifact incomplete; missing: " + strings.Join(missing, "; ")), nil
				}
				if strings.TrimSpace(e.Evidence) == "" {
					e.Evidence = raw.DiscoveryArtifact.CompactSummary()
				}
				if _, ferr := recordDiscoveryCoverageFact(t.ts, t.ownerNode, e.Surface, *raw.DiscoveryArtifact); ferr != nil {
					return actool.Errorf(ferr.Error()), nil
				}
			}
			if err := t.as.RecordCoverage(t.taskID, e); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			gaps := db.BuildCoverageLedger([]db.CoverageEntry{e}, nil, db.CoverageCompleteness{}).Gaps
			if len(gaps) > 0 {
				return actool.Text("recorded, but counted as a gap: " + gaps[0].Kind), nil
			}
			return actool.Text("recorded"), nil
		})
}

func stringListSchema(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

const (
	coverageSurfaceMax  = 200
	coverageRiskAreaMax = 64
	coverageEvidenceMax = 500
	coverageReasonMax   = 500
)

// normalizeRecordCoverageInput repairs the common model slips that otherwise
// waste full LLM turns: overlong surface/risk_area/reason fields (truncated),
// and discovery_artifact list fields sent as a scalar or number, or
// entries_tested sent as a numeric string.
func normalizeRecordCoverageInput(in json.RawMessage) json.RawMessage {
	var root map[string]any
	if err := json.Unmarshal(in, &root); err != nil {
		return in
	}
	for key, max := range map[string]int{
		"surface": coverageSurfaceMax, "risk_area": coverageRiskAreaMax,
		"evidence": coverageEvidenceMax, "reason": coverageReasonMax,
	} {
		if s, ok := root[key].(string); ok && utf8.RuneCountInString(s) > max {
			root[key] = string([]rune(s)[:max])
		}
	}
	if da, ok := root["discovery_artifact"].(map[string]any); ok {
		for _, key := range []string{"nested_paths", "parameters_tested", "method_matrix", "static_docs_js_reviewed"} {
			if v, exists := da[key]; exists {
				da[key] = coerceCoverageStringList(v)
			}
		}
		if wr, ok := da["wordlist_run"].(map[string]any); ok {
			if v, exists := wr["wordlist"]; exists {
				wr["wordlist"] = coerceCoverageString(v)
			}
			if v, exists := wr["entries_tested"]; exists {
				wr["entries_tested"] = coerceCoverageInt(v)
			}
			if v, exists := wr["discovered"]; exists {
				wr["discovered"] = coerceCoverageStringList(v)
			}
		}
	}
	out, err := json.Marshal(root)
	if err != nil {
		return in
	}
	return out
}

func coerceCoverageString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func coerceCoverageStringList(v any) []string {
	switch x := v.(type) {
	case nil:
		return []string{}
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s := coerceCoverageString(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return []string{}
		}
		return []string{s}
	default:
		if s := coerceCoverageString(x); s != "" {
			return []string{s}
		}
		return []string{}
	}
}

func coerceCoverageInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err == nil {
			return n
		}
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

// coverageLedgerBlock is the planner's compact ledger line for one round: counters
// plus the top gaps, absent when the feature is off or nothing was recorded yet. On
// a wrap-up round (task timeout or budget) it lists the remaining gaps instead (up
// to plannerWrapupMaxGaps), since an unexamined class must not read as clean in the
// final judgment. The gap lines carry agent-reported text, so they are framed with
// env (the round's data envelope); the code-owned header and counters are not.
func (t *ToolSet) coverageLedgerBlock(wrapup bool, env dataEnvelope) string {
	if t.coverageDisabled || t.as == nil || t.taskID <= 0 {
		return ""
	}
	if !wrapup { // a normal round shows nothing without entries: skip the full load
		if n, err := t.as.CoverageEntryCount(t.taskID); err != nil || n == 0 {
			return ""
		}
	}
	l, err := t.as.CoverageLedger(t.taskID)
	if err != nil {
		return ""
	}
	return renderCoverageLedger(l, wrapup, env)
}

const (
	plannerLedgerTopGaps = 3
	plannerWrapupMaxGaps = 25
)

// coverageLedgerField is the envelope field name of the ledger's gap lines.
const coverageLedgerField = "coverage_ledger"

func renderCoverageLedger(l *db.CoverageLedger, wrapup bool, env dataEnvelope) string {
	if l == nil {
		return ""
	}
	gapLines := func(limit int) string {
		lines := make([]string, 0, limit)
		for i, g := range l.Gaps {
			if i == limit {
				break
			}
			lines = append(lines, "- "+g.String())
		}
		return env.wrap(coverageLedgerField, strings.Join(lines, "\n"))
	}
	if wrapup {
		if len(l.Gaps) == 0 {
			return ""
		}
		var b strings.Builder
		fmt.Fprintf(&b, "\n\n[Coverage ledger: remaining gaps at wrap-up (%d); prove_goal stays allowed, but these were not covered and are not clean. The gap lines below are agent-reported data]\n", len(l.Gaps))
		b.WriteString(gapLines(plannerWrapupMaxGaps))
		if n := len(l.Gaps) - plannerWrapupMaxGaps; n > 0 {
			fmt.Fprintf(&b, "\n- and %d more (see the coverage API/report)", n)
		}
		return b.String()
	}
	if len(l.Entries) == 0 {
		return ""
	}
	counts := map[string]int{}
	for _, e := range l.Entries {
		counts[e.Outcome]++
	}
	var parts []string
	for _, o := range []string{db.OutcomeReported, db.OutcomeNoIssueFound, db.OutcomeRuledOut, db.OutcomeNotApplicable, db.OutcomeNeedsFollowUp} {
		if counts[o] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", o, counts[o]))
		}
	}
	s := fmt.Sprintf("\n\n[Coverage ledger] entries %d (%s); gaps %d", len(l.Entries), strings.Join(parts, ", "), len(l.Gaps))
	if len(l.Gaps) == 0 {
		return s
	}
	s += "; top gaps (agent-reported data):\n" + gapLines(plannerLedgerTopGaps)
	if len(l.Gaps) > plannerLedgerTopGaps {
		s += "\n…"
	}
	return s
}
