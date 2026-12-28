package agent

import (
	"strings"
	"testing"
)

// TestSystemPromptsCarryResearchSourcesBlock checks that every agent system prompt
// carries the code-owned rule: the public vulnerability databases are readable
// outside the task scope. Without it the model reads "operate only within the
// authorized scope" and refuses to open a CVE page it just found.
func TestSystemPromptsCarryResearchSourcesBlock(t *testing.T) {
	prompts := map[string]string{
		"worker":    workerSystem("", "", "/data", "/run"),
		"planner":   plannerSystem("goal", "/data", "/work"),
		"mainagent": mainAgentSystem("goal", "/data", "/work"),
		"auto":      chatSystem("auto", "/data", "/work"),
		"rochester": chatSystem("rochester", "/data", "/work"),
	}
	for key, out := range prompts {
		if !strings.Contains(out, "Reference lookups outside the scope") {
			t.Errorf("%s: prompt lacks the research-source rule", key)
		}
		if !strings.Contains(out, "cve.org") || !strings.Contains(out, "nvd.nist.gov") {
			t.Errorf("%s: prompt does not name the databases", key)
		}
	}
	// Only Rochester may turn a pick into a running task, and its prompt must
	// name the tool; the other chat agents must not carry that rule.
	if !strings.Contains(prompts["rochester"], "create_target_task") {
		t.Error("rochester: prompt lacks the create_target_task rule")
	}
	for key, out := range prompts {
		if key != "rochester" && strings.Contains(out, "create_target_task") {
			t.Errorf("%s: prompt names create_target_task", key)
		}
	}
}
