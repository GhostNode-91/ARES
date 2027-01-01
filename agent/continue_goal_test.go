package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestMainAgentFollowUpIntentAddsOpenGoalAndRevives(t *testing.T) {
	d := testDB(t)
	t.Cleanup(func() { _ = d.Close() })
	ensureTestSecrets(t, d)
	task, err := d.CreateTaskWithOptions("follow-up", "initial goal", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	store := d.Exploration(task.ExplorationID)
	addGuardNode(t, store, db.KindGoal, map[string]any{"text": "initial goal"}, "met")
	tsx := NewToolSet(store, "human")
	tsx.SetTaskID(task.ID)
	resumes, goals := 0, 0
	tsx.SetResumeTask(func() { resumes++ })
	tsx.SetNotifyGoal(func([]string) { goals++ })
	in, _ := json.Marshal(map[string]any{"summary": "continue the data extraction"})
	res := callGuardTool(t, tsx.addIntent(), string(in))
	if res.IsError {
		t.Fatalf("add_intent failed: %s", res.Flatten())
	}
	if resumes != 1 || goals != 1 {
		t.Fatalf("resume=%d goalNotify=%d, want 1/1", resumes, goals)
	}
	all, err := store.ListByKind(db.KindGoal, 100)
	if err != nil {
		t.Fatal(err)
	}
	var open int
	for _, g := range all {
		if g.State == "open" {
			open++
			if !strings.Contains(string(g.Payload), "Operator follow-up") {
				t.Fatalf("unexpected follow-up goal payload: %s", g.Payload)
			}
		}
	}
	if open != 1 {
		t.Fatalf("open goals = %d, want 1 follow-up goal (total %d)", open, len(all))
	}
}
