package server

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"golang.org/x/crypto/scrypt"
)

const (
	taskBundleMagic    = "ARESBNDL1"
	maxTaskBundleBytes = 512 << 20
)

func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " …"
}

func taskBundleEncrypt(plain []byte, passphrase string) ([]byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key, err := scrypt.Key([]byte(passphrase), salt, 32768, 8, 1, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(taskBundleMagic)+len(salt)+len(nonce)+len(plain)+16)
	out = append(out, taskBundleMagic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	return gcm.Seal(out, nonce, plain, []byte(taskBundleMagic)), nil
}

func taskBundleDecrypt(data []byte, passphrase string) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte(taskBundleMagic)) {
		return nil, errors.New("not an encrypted ARES task bundle")
	}
	rest := data[len(taskBundleMagic):]
	if len(rest) < 16+12 {
		return nil, errors.New("truncated encrypted task bundle")
	}
	salt := rest[:16]
	nonce := rest[16:28]
	ct := rest[28:]
	key, err := scrypt.Key([]byte(passphrase), salt, 32768, 8, 1, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ct, []byte(taskBundleMagic))
	if err != nil {
		return nil, errors.New("wrong passphrase or corrupted bundle")
	}
	return plain, nil
}

func taskBundleDecode(data []byte, passphrase string) (*db.TaskTransfer, []byte, error) {
	zipBytes := data
	if bytes.HasPrefix(data, []byte(taskBundleMagic)) {
		if strings.TrimSpace(passphrase) == "" {
			return nil, nil, errors.New("this bundle is encrypted: a passphrase is required")
		}
		plain, err := taskBundleDecrypt(data, passphrase)
		if err != nil {
			return nil, nil, err
		}
		zipBytes = plain
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, nil, errors.New("invalid bundle archive")
	}
	var transfer *db.TaskTransfer
	var handoff []byte
	for _, f := range zr.File {
		switch f.Name {
		case "bundle.json":
			rc, err := f.Open()
			if err != nil {
				return nil, nil, err
			}
			raw, err := io.ReadAll(io.LimitReader(rc, maxTaskBundleBytes))
			_ = rc.Close()
			if err != nil {
				return nil, nil, err
			}
			var t db.TaskTransfer
			if err := json.Unmarshal(raw, &t); err != nil {
				return nil, nil, fmt.Errorf("invalid bundle.json: %w", err)
			}
			transfer = &t
		case "contexte/handoff.md", "handoff.md":
			rc, err := f.Open()
			if err == nil {
				handoff, _ = io.ReadAll(io.LimitReader(rc, 2<<20))
				_ = rc.Close()
			}
		}
	}
	if transfer == nil {
		return nil, nil, errors.New("bundle.json is missing from the archive")
	}
	if transfer.Format != db.TaskTransferFormat || transfer.Version != db.TaskTransferVersion {
		return nil, nil, fmt.Errorf("unsupported bundle %q version %d", transfer.Format, transfer.Version)
	}
	if strings.TrimSpace(transfer.Handoff) == "" && len(handoff) > 0 {
		transfer.Handoff = string(handoff)
	}
	return transfer, handoff, nil
}

// taskBundleHandoff builds a compact handoff brief (markdown) from the current
// graph so the recipient's planner sees where the scan stopped.
func (s *Server) taskBundleHandoff(t *Task) string {
	var b strings.Builder
	now := time.Now().UTC().Format(time.RFC3339)
	fmt.Fprintf(&b, "# ARES task handoff — task #%s\n\n", t.ID)
	fmt.Fprintf(&b, "- Exported at: %s\n", now)
	if t.Name != "" {
		fmt.Fprintf(&b, "- Name: %s\n", t.Name)
	}
	fmt.Fprintf(&b, "- Description: %s\n", truncateText(t.Description, 600))
	fmt.Fprintf(&b, "- Goal: %s\n\n", truncateText(t.Goal, 1200))
	if t.Store != nil {
		if goals, err := t.Store.ListByKind(db.KindGoal, 50); err == nil && len(goals) > 0 {
			b.WriteString("## Goals\n")
			for _, n := range goals {
				var p struct {
					Text      string `json:"text"`
					VulnClass string `json:"vulnclass"`
				}
				_ = json.Unmarshal(n.Payload, &p)
				fmt.Fprintf(&b, "- [%s] %s\n", n.State, truncateText(strings.TrimSpace(p.Text), 300))
			}
			b.WriteString("\n")
		}
		if intents, err := t.Store.ListByKind(db.KindIntent, 300); err == nil {
			var open, paused []string
			for _, n := range intents {
				if n.State == "open" || n.State == "running" || n.State == "paused" {
					var p struct {
						Summary string `json:"summary"`
					}
					_ = json.Unmarshal(n.Payload, &p)
					line := fmt.Sprintf("#%d [%s] %s", n.ID, n.State, truncateText(strings.TrimSpace(p.Summary), 220))
					if n.State == "paused" {
						paused = append(paused, line)
					} else {
						open = append(open, line)
					}
				}
			}
			if len(open) > 0 {
				b.WriteString("## Open/running intents\n")
				for i, line := range open {
					if i >= 40 {
						fmt.Fprintf(&b, "- … and %d more\n", len(open)-i)
						break
					}
					fmt.Fprintf(&b, "- %s\n", line)
				}
				b.WriteString("\n")
			}
			if len(paused) > 0 {
				b.WriteString("## Paused intents\n")
				for i, line := range paused {
					if i >= 20 {
						fmt.Fprintf(&b, "- … and %d more\n", len(paused)-i)
						break
					}
					fmt.Fprintf(&b, "- %s\n", line)
				}
				b.WriteString("\n")
			}
		}
		if facts, err := t.Store.ListByKind(db.KindFact, 100); err == nil {
			var lines []string
			for _, n := range facts {
				if n.State == "origin" {
					continue
				}
				var p struct {
					Summary string `json:"summary"`
				}
				_ = json.Unmarshal(n.Payload, &p)
				if s := strings.TrimSpace(p.Summary); s != "" {
					lines = append(lines, fmt.Sprintf("#%d %s", n.ID, truncateText(s, 220)))
				}
				if len(lines) >= 30 {
					break
				}
			}
			if len(lines) > 0 {
				b.WriteString("## Recent facts\n")
				for _, line := range lines {
					fmt.Fprintf(&b, "- %s\n", line)
				}
				b.WriteString("\n")
			}
		}
	}
	if s.m != nil && s.m.pg != nil {
		if fs, err := s.m.pg.ListFindingsForExport(db.FindingFilter{TaskID: t.ID}, nil); err == nil && len(fs) > 0 {
			b.WriteString("## Findings\n")
			for i, f := range fs {
				if i >= 40 {
					fmt.Fprintf(&b, "- … and %d more\n", len(fs)-i)
					break
				}
				name := f.Name
				if strings.TrimSpace(name) == "" {
					name = f.VulnClass
				}
				fmt.Fprintf(&b, "- [%s] %s — %s\n", f.Severity, truncateText(name, 180), truncateText(f.Summary, 300))
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("## Import notes\n")
	b.WriteString("- This task was imported from another ARES instance. Target scope, assets, graph nodes/edges, findings, credentials and handoff brief were carried over.\n")
	b.WriteString("- The task is paused on import. Confirm you are authorized to test these targets, review the scope and credentials, then click Resume.\n")
	b.WriteString("- Continue from the existing findings/open intents/facts; do not repeat completed work. Rotate any real credentials after the test.\n")
	return b.String()
}

func (s *Server) exportTaskBundle(w http.ResponseWriter, r *http.Request) {
	idStr, ok := canonicalTaskID(r.PathValue("id"))
	if !ok {
		writeErr(w, 400, "invalid task id")
		return
	}
	t, ok := s.m.Task(idStr)
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	taskID, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || taskID <= 0 {
		writeErr(w, 500, "task id is not numeric")
		return
	}
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	handoff := s.taskBundleHandoff(t)
	tr, err := s.m.pg.ExportTaskTransfer(taskID, handoff, BuildVersion)
	if err != nil {
		writeErr(w, 500, "export task bundle: "+err.Error())
		return
	}
	bundleJSON, err := json.MarshalIndent(tr, "", "  ")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	add := func(name string, data []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.Modified = time.Now()
		f, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	if err := add("bundle.json", bundleJSON); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := add("contexte/handoff.md", []byte(handoff)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	readme := "ARES task bundle — transfert de tache entre instances ARES.\n" +
		"ATTENTION : ce bundle contient le scope, les findings, les identifiants (en clair) et le contexte de la tache.\n" +
		"Conservez-le chiffre/hors ligne, ne le partagez qu'avec la personne autorisee, verifiez l'autorisation avant de reprendre le scan.\n"
	if err := add("LISEZMOI.txt", []byte(readme)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := zw.Close(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	payload := zipBuf.Bytes()
	encrypted := strings.TrimSpace(req.Passphrase) != ""
	if encrypted {
		payload, err = taskBundleEncrypt(payload, req.Passphrase)
		if err != nil {
			writeErr(w, 500, "encrypt bundle: "+err.Error())
			return
		}
	}
	now := time.Now()
	filename := fmt.Sprintf("task-%s-bundle-%s.ares-task", t.ID, now.Format("20060102-150405"))
	dir := s.exportDirSetting()
	if dir != "." {
		filename = path.Join(dir, filename)
	}
	dataRoot, err := os.OpenRoot(s.m.dir)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer dataRoot.Close()
	if d := path.Dir(filename); d != "." {
		if err := ensureRootRealDir(dataRoot, d, 0o755); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	out, err := dataRoot.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if _, err := out.Write(payload); err != nil {
		_ = out.Close()
		writeErr(w, 500, err.Error())
		return
	}
	if err := out.Close(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	if sf, err := dataRoot.OpenFile(filename+".sha256", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600); err == nil {
		_, _ = fmt.Fprintf(sf, "%s  %s\n", hexSum, path.Base(filename))
		_ = sf.Close()
	}
	writeJSON(w, 200, map[string]any{
		"filename":  path.Base(filename),
		"path":      filename,
		"data_path": path.Join("/app/data", filename),
		"host_path": path.Join("./data", filename),
		"bytes":     len(payload),
		"sha256":    hexSum,
		"encrypted": encrypted,
	})
}

func (s *Server) importTaskBundle(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTaskBundleBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "invalid multipart upload: "+err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "file field is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTaskBundleBytes+1))
	if err != nil {
		writeErr(w, 400, "read bundle: "+err.Error())
		return
	}
	if len(data) == 0 {
		writeErr(w, 400, "bundle file is empty")
		return
	}
	if len(data) > maxTaskBundleBytes {
		writeErr(w, 413, "bundle is too large")
		return
	}
	passphrase := r.FormValue("passphrase")
	tr, _, err := taskBundleDecode(data, passphrase)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if strings.TrimSpace(tr.Task.Description) == "" {
		writeErr(w, 400, "bundle task description is empty")
		return
	}
	pt := tr.Task
	opts := db.TaskCreateOptions{
		Name:                 strings.TrimSpace(pt.Name),
		TimeoutSeconds:       pt.TimeoutSeconds,
		PlanHeartbeatSeconds: pt.PlanHeartbeatSeconds,
		PlanQuietMode:        &pt.PlanQuietMode,
		CoverageEnabled:      &pt.CoverageEnabled,
		LLMRotate:            &pt.LLMRotate,
		TargetGate:           &pt.TargetGate,
	}
	if strings.TrimSpace(opts.Name) == "" {
		opts.Name = strings.TrimSpace(pt.Description)
	}
	t, err := s.m.CreateTaskWithOptions(pt.Description, pt.Goal, opts)
	if err != nil {
		writeErr(w, 500, "create imported task: "+err.Error())
		return
	}
	taskID, _ := strconv.ParseInt(t.ID, 10, 64)
	counts, warnings, err := s.m.pg.ImportTaskTransfer(taskID, t.ExpID, tr)
	if err != nil {
		if _, derr := s.m.pg.DeleteTaskCascade(taskID, false, false); derr != nil {
			log.Printf("[bundle] cleanup failed for imported task %s: %v", t.ID, derr)
		}
		writeErr(w, 500, "import task bundle: "+err.Error())
		return
	}
	// Keep the live manager object in sync with the imported settings and force
	// the task into the paused state until the recipient confirms and resumes it.
	egress := pt.EgressAllowAll
	budget := pt.BudgetEur
	if _, err := s.m.UpdateTaskMetadata(t.ID, db.TaskPatch{EgressAllowAll: &egress, BudgetEur: &budget}); err != nil {
		log.Printf("[bundle] metadata sync warning for task %s: %v", t.ID, err)
	}
	if err := s.m.SetTaskPaused(t.ID, true); err != nil {
		log.Printf("[bundle] pause warning for task %s: %v", t.ID, err)
	} else {
		s.engine.Pause(t.ID, agent.AbortPausedOnReload)
		s.engine.startDeadlineCoordinator(s.ctx, t)
	}
	writeJSON(w, 201, map[string]any{
		"task":     taskDTO(t, s.resolvedTaskStatus(t)),
		"counts":   counts,
		"warnings": warnings,
		"status":   "paused",
	})
}
