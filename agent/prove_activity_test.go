package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestProveGoalFindingEvidenceBackedByToolResult(t *testing.T) {
	d := testDB(t)
	t.Cleanup(func() { _ = d.Close() })
	ensureTestSecrets(t, d)
	task, err := d.CreateTaskWithOptions("evidence proof", "prove goal from tool output", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	store := d.Exploration(task.ExplorationID)
	goal := addGuardNode(t, store, db.KindGoal, map[string]any{"text": "gain RCE via Tomcat Manager"}, "open")
	intent := addGuardNode(t, store, db.KindIntent, map[string]any{"text": "test WAR deploy"}, "running")
	if _, err := store.AppendActivity(db.Activity{
		NodeID: &intent, Worker: "worker-1", Kind: "tool_result", Tool: "Bash",
		Detail: "OK - Deployed application at context path [/pz7k]\nPZ7K-RCE-PROOF pseudonym=pz7k\nuid=0(root) gid=0(root) groups=0(root)",
	}); err != nil {
		t.Fatal(err)
	}
	planner := NewToolSet(store, "planner")
	planner.SetTaskID(task.ID)
	planner.SetAssetStore(d.Assets(), d.Companies())
	repIn, _ := json.Marshal(map[string]any{
		"vulnclass": "rce",
		"name":      "Tomcat Manager WAR RCE",
		"severity":  "critical",
		"summary":   "WAR deployed and JSP executed as root",
		"evidence":  "PZ7K-RCE-PROOF pseudonym=pz7k\nuid=0(root) gid=0(root) groups=0(root)",
	})
	res := callGuardTool(t, planner.addFinding(), string(repIn))
	if res.IsError {
		t.Fatalf("report_finding failed: %s", res.Flatten())
	}
	lines := strings.SplitN(res.Flatten(), "\n", 2)
	var rec struct {
		FindingID int64 `json:"finding_id,string"`
		NodeID    int64 `json:"finding_node_id,string"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &rec); err != nil {
		t.Fatalf("parse report_finding JSON: %v (%s)", err, res.Flatten())
	}
	proveIn, _ := json.Marshal(map[string]any{"goal_id": goal, "evidence_id": rec.NodeID, "reason": "RCE proven by tool output"})
	res = callGuardTool(t, planner.proveGoal(), string(proveIn))
	if res.IsError || nodeState(t, store, goal) != "met" || !planner.GoalMet {
		t.Fatalf("tool-output-backed finding should close goal: IsError=%v state=%q GoalMet=%v %q",
			res.IsError, nodeState(t, store, goal), planner.GoalMet, res.Flatten())
	}
}
