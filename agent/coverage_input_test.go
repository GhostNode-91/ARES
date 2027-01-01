package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeRecordCoverageInputRepairsModelSlips(t *testing.T) {
	in := json.RawMessage(`{
		"surface": "` + strings.Repeat("a", 250) + `",
		"risk_area": "route_discovery",
		"outcome": "no_issue_found",
		"evidence": "fact 1",
		"reason": "` + strings.Repeat("r", 520) + `",
		"discovery_artifact": {
			"wordlist_run": {"wordlist": "api.txt", "entries_tested": "120", "discovered": 7},
			"nested_paths": "/api/v1",
			"parameters_tested": 3,
			"method_matrix": ["GET", 2],
			"static_docs_js_reviewed": "app.js"
		}
	}`)
	fixed := normalizeRecordCoverageInput(in)
	var raw struct {
		Surface           string             `json:"surface"`
		RiskArea          string             `json:"risk_area"`
		Reason            string             `json:"reason"`
		DiscoveryArtifact *DiscoveryArtifact `json:"discovery_artifact"`
	}
	if err := json.Unmarshal(fixed, &raw); err != nil {
		t.Fatalf("normalized input still invalid: %v", err)
	}
	if len([]rune(raw.Surface)) != coverageSurfaceMax {
		t.Fatalf("surface len = %d, want %d", len([]rune(raw.Surface)), coverageSurfaceMax)
	}
	if len([]rune(raw.Reason)) != coverageReasonMax {
		t.Fatalf("reason len = %d, want %d", len([]rune(raw.Reason)), coverageReasonMax)
	}
	if raw.DiscoveryArtifact == nil {
		t.Fatal("discovery_artifact missing")
	}
	if raw.DiscoveryArtifact.WordlistRun.EntriesTested != 120 {
		t.Fatalf("entries_tested = %d, want 120", raw.DiscoveryArtifact.WordlistRun.EntriesTested)
	}
	if got := raw.DiscoveryArtifact.WordlistRun.Discovered; len(got) != 1 || got[0] != "7" {
		t.Fatalf("discovered = %v, want [7]", got)
	}
	if got := raw.DiscoveryArtifact.NestedPaths; len(got) != 1 || got[0] != "/api/v1" {
		t.Fatalf("nested_paths = %v", got)
	}
	if got := raw.DiscoveryArtifact.MethodMatrix; len(got) != 2 || got[0] != "GET" || got[1] != "2" {
		t.Fatalf("method_matrix = %v", got)
	}
}
