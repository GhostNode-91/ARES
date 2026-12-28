package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/norma/transcript"
)

// Goldsaver: the task's vault keeper. One message per turn, run like the main
// agent's chat but with the vault tools only (credentials and facts). Its steps
// stream as worker="goldsaver", which the web renders as its own session.
const goldsaverBusySuffix = "#gold"

var (
	errGoldsaverBusy     = errors.New("Goldsaver is still processing the previous message, please wait")
	errGoldsaverDeleting = errors.New("task is being deleted; cannot send a new message")
)

// goldsaverChat admits one human message to the task's Goldsaver agent and runs
// it in the background; the steps and answer stream back as activity.
func (s *Server) goldsaverChat(w http.ResponseWriter, r *http.Request) {
	t := s.m.ResolveTask(r.PathValue("id"))
	if t == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	var req struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Message) == 0 {
		writeErr(w, http.StatusBadRequest, "message is required")
		return
	}
	busyKey := t.ID + goldsaverBusySuffix
	s.chatMu.Lock()
	if s.engine.IsDeleting(t.ID) {
		s.chatMu.Unlock()
		writeErr(w, http.StatusConflict, errGoldsaverDeleting.Error())
		return
	}
	if s.chatBusy[busyKey] {
		s.chatMu.Unlock()
		writeErr(w, http.StatusConflict, errGoldsaverBusy.Error())
		return
	}
	ctx, cancel := context.WithCancelCause(s.ctx)
	ctx = intercept.WithReviewContext(ctx, "", intercept.ReviewBackground{Source: intercept.BackgroundUserMessage, Text: req.Message})
	s.chatBusy[busyKey] = true
	s.chatCancel[busyKey] = cancel
	s.chatMu.Unlock()

	// The human turn goes through the same activity stream, so the transcript
	// survives a reload and the agent sees who handed it what.
	s.engine.emitActivity(t, userActivityWithAttachments("goldsaver", req.Message, nil))

	runtime := &taskLLMRuntime{s: s, taskID: t.ID, agentKey: "goldsaver"}
	tx := transcript.NewStore(filepath.Join(s.m.dir, "transcripts"))
	gold := agent.NewGoldsaver(runtime, "task-router", s.m.dir, tx, runtime.CompactionWindow(), s.agentMaxTurns("goldsaver"))
	gold.SetCompactionWindowResolver(runtime.CompactionWindow)

	taskID, _ := strconv.ParseInt(t.ID, 10, 64)
	go func() {
		defer cancel(agent.AbortChatTurnFinished)
		defer func() {
			s.chatMu.Lock()
			delete(s.chatBusy, busyKey)
			delete(s.chatCancel, busyKey)
			s.chatMu.Unlock()
		}()
		emit := func(rec db.Activity) {
			rec.Worker = "goldsaver"
			s.engine.emitActivity(t, rec)
		}
		gctx := intercept.WithTaskContext(ctx, t.ID, "goldsaver", emit)
		gctx = intercept.WithTargetScope(gctx, t.targetScope(intercept.DefaultTargetWaitBound))
		s.engine.BeginLLMCall(t.ID)
		_, err := gold.Chat(gctx, taskID, s.m.Assets(), t.Store, t.Goal, req.Message, t.TargetGuard.Hooks(), emit)
		s.engine.EndLLMCall(t.ID)
		if err != nil && ctx.Err() == nil {
			s.engine.emitActivity(t, db.Activity{Worker: "goldsaver", Kind: "text", IsError: true,
				Summary: "(goldsaver error: " + err.Error() + ")"})
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "accepted"})
}

// goldsaverStatus reports whether a Goldsaver turn is running for the task.
func (s *Server) goldsaverStatus(w http.ResponseWriter, r *http.Request) {
	t := s.m.ResolveTask(r.PathValue("id"))
	if t == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	s.chatMu.Lock()
	running := s.chatBusy[t.ID+goldsaverBusySuffix]
	s.chatMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"running": running})
}

// goldsaverStop aborts the in-flight Goldsaver turn; the planner and workers are
// not affected.
func (s *Server) goldsaverStop(w http.ResponseWriter, r *http.Request) {
	t := s.m.ResolveTask(r.PathValue("id"))
	if t == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	key := t.ID + goldsaverBusySuffix
	s.chatMu.Lock()
	cancel := s.chatCancel[key]
	if cancel != nil {
		cancel(agent.AbortChatStoppedByUser)
	}
	s.chatMu.Unlock()
	if cancel == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "idle"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "stopping"})
}
