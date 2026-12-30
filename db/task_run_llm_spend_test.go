package db

import (
	"strconv"
	"testing"
)

// A run budget counts from the start of the current run: the restart seed must
// read the rows of that window only. Reading the whole lifetime is what made an
// exhausted task refuse every revive, since its spend could only grow.
func TestTaskRunLLMSpendCountsCurrentRunOnly(t *testing.T) {
	d, err := Open(scratchDSN(t, "run_budget_window"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	var expID int64
	if err := d.QueryRow(`INSERT INTO explorations(goal) VALUES ('run budget window fixture') RETURNING id`).Scan(&expID); err != nil {
		t.Fatalf("insert exploration: %v", err)
	}
	var taskID int64
	if err := d.QueryRow(`INSERT INTO tasks(name, description, goal, exploration_id)
		VALUES ('budget window', 'budget window', 'budget window', $1) RETURNING id`, expID).Scan(&taskID); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM llm_usage WHERE task_id=$1`, taskID)
		_, _ = d.Exec(`DELETE FROM tasks WHERE id=$1`, taskID)
		_, _ = d.Exec(`DELETE FROM explorations WHERE id=$1`, expID)
	})
	id := strconv.FormatInt(taskID, 10)
	insert := func(ageInterval string, in, out int) {
		t.Helper()
		if _, err := d.Exec(`INSERT INTO llm_usage(ts, task_id, worker, input_tokens, output_tokens, status)
			VALUES (now() - $1::interval, $2, 'planner', $3, $4, 'ok')`,
			ageInterval, id, in, out); err != nil {
			t.Fatalf("insert usage: %v", err)
		}
	}
	insert("2 hours", 400, 100)  // previous run
	insert("30 minutes", 30, 10) // current run

	if _, err := d.Exec(`UPDATE tasks SET run_budget_since = now() - interval '1 hour' WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	tokens, turns, err := d.TaskRunLLMSpend(id)
	if err != nil {
		t.Fatal(err)
	}
	if tokens != 40 || turns != 1 {
		t.Fatalf("windowed spend tokens=%d turns=%d, want 40 tokens and 1 turn (current run only)", tokens, turns)
	}
	lifetime, lifetimeTurns, err := d.TaskLLMSpend(id)
	if err != nil {
		t.Fatal(err)
	}
	if lifetime != 540 || lifetimeTurns != 2 {
		t.Fatalf("lifetime spend tokens=%d turns=%d, want 540 tokens and 2 turns", lifetime, lifetimeTurns)
	}

	// A row written before the column existed has no window: lifetime accounting.
	if _, err := d.Exec(`UPDATE tasks SET run_budget_since = NULL WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	tokens, turns, err = d.TaskRunLLMSpend(id)
	if err != nil {
		t.Fatal(err)
	}
	if tokens != 540 || turns != 2 {
		t.Fatalf("no window: tokens=%d turns=%d, want the lifetime total 540 / 2", tokens, turns)
	}
}
