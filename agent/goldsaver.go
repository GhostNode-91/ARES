package agent

import (
	"context"
	"fmt"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/transcript"
)

// Goldsaver is the task's vault keeper: the one agent whose only job is to turn
// what is worth gold in an engagement — accounts, passwords, keys, tokens,
// session cookies, exposed secrets — into durable records. Workers and the
// planner keep hunting; nothing has to be re-judged as "valuable" every round,
// and nothing is lost when a session's context rolls.
//
// It never probes a target: its tools only write and read the task's own store
// (credentials and facts), so it cannot widen the scope or reach the network.
type Goldsaver struct {
	prov     llm.Provider
	model    string
	tx       *transcript.Store // raw LLM conversation persistence (nil = off)
	window   int               // context window in tokens (for compaction)
	windowFn func() int        // optional dynamic task-chain minimum
	maxTurns int               // max agent turns per run (0 = unlimited)
	workDir  string            // shared work dir (data root)
}

func NewGoldsaver(prov llm.Provider, model, workDir string, tx *transcript.Store, window, maxTurns int) *Goldsaver {
	return &Goldsaver{prov: prov, model: model, workDir: workDir, tx: tx, window: window, maxTurns: maxTurns}
}

func (g *Goldsaver) SetCompactionWindowResolver(fn func() int) { g.windowFn = fn }

func (g *Goldsaver) compactionWindow() int {
	if g.windowFn != nil {
		return g.windowFn()
	}
	return g.window
}

// goldsaverDefaultTmpl is the EDITABLE body (seeded into agent_prompts) of the
// vault keeper's prompt.
const goldsaverDefaultTmpl = `You are **Goldsaver**, the vault keeper of an authorized penetration-testing task. You do one thing: keep the data that is worth gold, safe and findable.

**What is worth gold**: a working account (domain, username, password), an API key, a token, a session cookie, a private key, a database URL with credentials, an admin panel password, a secret found in a config file or a response — anything that gives access, or that a later step would need and could forget.

**What you do**
1. When the operator or another agent gives you something sensitive, record it at once:
   - an account → **save_task_credential** (domain, username, password, note with where it came from). Same domain+username is updated in place, so repeating is safe.
   - anything else sensitive (key, token, cookie, secret, credential pair for a non-login service) → **record_fact**, with the exact value and where it was found.
2. Before recording, read what is already stored (**list_task_credentials**, **list_facts**) so you do not save a duplicate, and say "already stored" instead.
3. Never invent a value. Record only what the operator or a tool result gave you, and never guess a password or a key.
4. Answer with a short list of what you stored: the kind, the domain or place, and the id.

**Rules**
- You never scan, probe, fetch or exploit anything: you have no shell, no HTTP and no target traffic. You only read and write this task's records.
- A secret's value goes into the record, not into your prose answer: mention the account or the key name, not the password text.
- If an item is not sensitive (a version number, a page title), do not store it: say it does not belong in the vault.

Current task goal: {{.Goal}}`

func goldsaverSystem(goal, dataDir string) string {
	body := renderSystem("goldsaver", goldsaverDefaultTmpl, MainVars{Goal: goal, DataDir: dataDir, Now: nowStr()})
	// Code-owned: the CVE databases are readable even out of scope.
	body += researchSourcesBlock()
	return body + untrustedContentTail(body)
}

// Chat records what the human hands over and returns the agent's reply. emit
// receives every step so the Goldsaver session shows its work like the other
// sessions. hooks is the task's target-only Guard; it may be nil.
func (g *Goldsaver) Chat(ctx context.Context, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, goal, message string, hooks harness.HookRunner, emit func(db.Activity)) (string, error) {
	tsx := NewToolSet(ts, "goldsaver")
	if as != nil {
		tsx.SetAssetStore(as, as.Companies())
	}
	tsx.SetTaskID(taskID)
	// The vault tools only: no shell, no file, no HTTP, no scope widening.
	base := []actool.CoreTool{
		tsx.saveTaskCredential(),
		tsx.listTaskCredentials(),
		tsx.recordFact(),
		tsx.listFacts(),
		tsx.listAssets(),
		tsx.graphOverview(),
	}
	tsx.SetCoverageEnabled(coverageOn(as, taskID))
	ctx = WithRunInfo(ctx, RunInfo{TaskID: taskID, ExplorationID: explorationID(ts)})
	dir := ensureRunDir(g.workDir, taskID, 0)
	ctx = intercept.WithReviewWorkingDirectory(ctx, dir)
	def := DeferredInfo{}
	system, boundary := deferredSystem(goldsaverSystem(goal, g.workDir), def)
	opts := agentcore.Options{
		Provider:                g.prov,
		SystemPrompt:            system,
		DynamicBoundary:         boundary,
		Tools:                   base,
		PermissionMode:          permission.ModeBypass,
		WorkingDir:              dir,
		ToolOutputDir:           TaskToolOutputDir(g.workDir, taskID, dir),
		MaxTurns:                g.maxTurns,
		Compaction:              compactionConfig(g.compactionWindow()),
		Todos:                   actool.NewTodoStore(),
		Settlement:              wrapupSettlement("goldsaver", nil),
		UntrustedOutputBoundary: untrustedBoundaryEnabled(),
	}
	if hooks != nil {
		opts.Hooks = hooks
	}
	opts.Hooks = SpillHooks(opts.Hooks, opts.ToolOutputDir)
	opts.SessionID = fmt.Sprintf("exp%d-gold", ts.ID())
	ctx = transcript.WithSessionID(ctx, opts.SessionID)
	if g.tx != nil {
		opts.Transcript = g.tx
	}
	ctx = attachSideCapture(ctx, &opts)
	s := agentcore.NewSession(opts)
	defer s.Close()
	if g.tx != nil {
		if err := resumeSession(s, opts.SessionID); err != nil {
			return "", err
		}
	}
	seedUnlockFromHistory(s.Messages(), def.UnlockSkill)
	text, _, err := captureRunSession(ctx, s, message, func(r db.Activity) {
		if emit != nil {
			r.Worker = "goldsaver"
			emit(r)
		}
	})
	return text, err
}
