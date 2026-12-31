package server

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/report"
)

// Task loot export: one ZIP per task containing everything an operator needs
// to keep or hand over: manifest with checksums, the task report, findings,
// credentials, assets, and the raw worker artefacts from data/tasks/<id>/.
//
// Two modes:
//   - "essentials": skips caches/dependencies and bulky noise (wordlists,
//     media, files > 32 MiB) so a normal report fits in a small archive.
//   - "full": includes every regular file written by the task's workers.
//
// The ZIP is written under the configured export directory (relative to the
// data dir, bind-mounted on the host as ./data/<dir>/), so it is immediately
// visible in Workspace and on the host disk. A .sha256 sidecar is written next
// to it. The archive contains credentials and target data in clear text; the
// LISEZMOI.txt and the UI warn about this.

const (
	lootFormat         = "ares-loot-v1"
	lootModeEssentials = "essentials"
	lootModeFull       = "full"
	lootMaxEssential   = 32 << 20 // 32 MiB per file in essentials mode
)

type lootFileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type lootSkippedEntry struct {
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
	Size   int64  `json:"size,omitempty"`
}

type lootFinding struct {
	ID                 int64  `json:"id"`
	Severity           string `json:"severity,omitempty"`
	Name               string `json:"name,omitempty"`
	VulnClass          string `json:"vulnclass,omitempty"`
	Status             string `json:"status,omitempty"`
	VerificationStatus string `json:"verification_status,omitempty"`
	Summary            string `json:"summary,omitempty"`
	Evidence           string `json:"evidence,omitempty"`
	Report             string `json:"report,omitempty"`
	Worker             string `json:"worker,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
}

type lootManifest struct {
	Format      string              `json:"format"`
	GeneratedAt string              `json:"generated_at"`
	Mode        string              `json:"mode"`
	TaskID      string              `json:"task_id"`
	Task        TaskDTO             `json:"task"`
	Goals       []GoalDTO           `json:"goals"`
	Findings    []lootFinding       `json:"findings"`
	Credentials []db.TaskCredential `json:"credentials"`
	Assets      []*db.Asset         `json:"assets"`
	Counts      map[string]any      `json:"counts"`
	Files       []lootFileEntry     `json:"files"`
	Skipped     []lootSkippedEntry  `json:"skipped,omitempty"`
}

// lootEssentialsSkipReason returns a non-empty reason when rel should be left
// out of the "essentials" archive. Full mode includes everything regular.
func lootEssentialsSkipReason(rel string, size int64, isDir bool) string {
	lower := strings.ToLower(filepath.ToSlash(rel))
	parts := strings.Split(lower, "/")
	for _, p := range parts {
		switch p {
		case "__pycache__", "node_modules", ".git", ".cache", ".venv", "venv", ".tox", ".mypy_cache":
			return "cache or dependency directory"
		}
	}
	if isDir {
		return ""
	}
	base := parts[len(parts)-1]
	if strings.HasPrefix(base, "rockyou") {
		return "bulk wordlist"
	}
	switch filepath.Ext(base) {
	case ".pyc", ".pyo", ".o", ".a", ".swp", ".tmp":
		return "build or temporary file"
	case ".mp4", ".mkv", ".avi", ".mov", ".webm":
		return "video media"
	}
	if size > lootMaxEssential {
		return fmt.Sprintf("larger than %d MiB", lootMaxEssential>>20)
	}
	return ""
}

func lootStoreExtension(rel string) bool {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".gz", ".zip", ".7z", ".rar", ".xz", ".bz2", ".jpg", ".jpeg", ".png", ".gif", ".webp", ".mp4", ".mkv", ".avi", ".mov", ".webm", ".pdf", ".woff", ".woff2":
		return true
	}
	return false
}

func lootZipHeader(name string, modified time.Time, store bool) *zip.FileHeader {
	h := &zip.FileHeader{Name: name, Method: zip.Deflate}
	if store {
		h.Method = zip.Store
	}
	if modified.IsZero() {
		modified = time.Now()
	}
	h.Modified = modified
	return h
}

func lootAddBytes(zw *zip.Writer, name string, data []byte, now time.Time) (string, error) {
	w, err := zw.CreateHeader(lootZipHeader(name, now, false))
	if err != nil {
		return "", err
	}
	if _, err := w.Write(data); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func lootAddFile(zw *zip.Writer, root *os.Root, rel, name string) (lootFileEntry, error) {
	clean := filepath.FromSlash(rel)
	fi, err := root.Lstat(clean)
	if err != nil {
		return lootFileEntry{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return lootFileEntry{}, errors.New("not a regular file")
	}
	f, err := root.Open(clean)
	if err != nil {
		return lootFileEntry{}, err
	}
	defer f.Close()
	w, err := zw.CreateHeader(lootZipHeader(name, fi.ModTime(), lootStoreExtension(rel)))
	if err != nil {
		return lootFileEntry{}, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), f)
	if err != nil {
		return lootFileEntry{}, err
	}
	return lootFileEntry{Path: rel, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

func lootReadme(task *Task, mode, generatedAt, filename string, included, skipped int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ARES - export du butin (loot) de la tache %s\n", task.ID)
	fmt.Fprintf(&b, "Genere le %s - mode : %s\n\n", generatedAt, mode)
	if task.Name != "" {
		fmt.Fprintf(&b, "Tache : %s\n", task.Name)
	}
	if task.Description != "" {
		fmt.Fprintf(&b, "Description : %s\n", task.Description)
	}
	if task.Goal != "" {
		fmt.Fprintf(&b, "Goal : %s\n", task.Goal)
	}
	fmt.Fprintf(&b, "\nContenu de l'archive :\n")
	fmt.Fprintf(&b, "  - manifest.json        metadonnees, goals, findings, credentials, assets, fichiers + sha256\n")
	fmt.Fprintf(&b, "  - rapport-tache.md     rapport complet de la tache\n")
	fmt.Fprintf(&b, "  - rapport-findings.md  findings detailles avec preuves\n")
	fmt.Fprintf(&b, "  - credentials.json     identifiants trouves (MOT DE PASSE EN CLAIR)\n")
	fmt.Fprintf(&b, "  - assets.json          actifs / hotes / services\n")
	fmt.Fprintf(&b, "  - fichiers/            artefacts bruts des workers (dumps, logs, captures, scripts)\n")
	fmt.Fprintf(&b, "  - SHA256SUMS           empreintes sha256 de chaque entree\n\n")
	fmt.Fprintf(&b, "Fichiers de tache inclus : %d - ignores : %d (mode %s).\n\n", included, skipped, mode)
	fmt.Fprintf(&b, "ATTENTION - DONNEES SENSIBLES\n")
	fmt.Fprintf(&b, "Cette archive contient des identifiants, des donnees personnelles et des\n")
	fmt.Fprintf(&b, "extractions de la cible EN CLAIR. Conservez-la sur un support chiffre ou\n")
	fmt.Fprintf(&b, "hors ligne, ne la partagez qu'avec les personnes autorisees, et faites\n")
	fmt.Fprintf(&b, "tourner les mots de passe des comptes reels apres le test.\n\n")
	fmt.Fprintf(&b, "Verification : sha256sum -c %s.sha256 (a cote du ZIP).\n", filename)
	return b.String()
}

// exportTaskLoot writes one task's loot ZIP under the export directory.
func (s *Server) exportTaskLoot(w http.ResponseWriter, r *http.Request) {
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
		Mode string `json:"mode"`
		Dir  string `json:"dir"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = lootModeEssentials
	}
	if mode != lootModeEssentials && mode != lootModeFull {
		writeErr(w, 400, "mode must be essentials or full")
		return
	}
	dirRaw := strings.TrimSpace(req.Dir)
	if dirRaw == "" {
		dirRaw = s.exportDirSetting()
	}
	dir, err := normalizeExportDir(dirRaw)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}

	now := time.Now()
	stamp := now.Format("20060102-150405")
	nowStr := now.Format(time.RFC3339)

	// Gather the structured data first: if the database read fails, fail loudly
	// instead of producing an archive that silently claims there are no findings.
	var (
		findingsForReport []*db.Node
		exportFindings    []*db.DBFinding
		creds             []db.TaskCredential
		assets            []*db.Asset
		goals             []GoalDTO
		counts            map[string]int
		ledger            *db.CoverageLedger
		quality           map[int64]db.FindingQuality
	)
	if t.Store != nil {
		findingsForReport, err = t.Store.ListAllByKind(db.KindFinding, 10000)
		if err != nil {
			writeErr(w, 500, "could not load findings: "+err.Error())
			return
		}
		nodeGoals, gerr := t.Store.ListByKind(db.KindGoal, 10000)
		if gerr != nil {
			writeErr(w, 500, "could not load goals: "+gerr.Error())
			return
		}
		goals = goalDTOs(nodeGoals)
	}
	if s.m.pg != nil {
		exportFindings, err = s.m.pg.ListFindingsForExport(db.FindingFilter{TaskID: t.ID}, nil)
		if err != nil {
			writeErr(w, 500, "could not load finding details: "+err.Error())
			return
		}
		creds, err = s.m.pg.TaskCredentials(taskID)
		if err != nil {
			writeErr(w, 500, "could not load credentials: "+err.Error())
			return
		}
		quality, err = s.m.pg.FindingQualityByNodeID(taskID)
		if err != nil {
			writeErr(w, 500, "could not load finding quality: "+err.Error())
			return
		}
	}
	if s.m.Assets() != nil {
		assets, err = s.m.Assets().QueryByTask(taskID, "", 100000, 0)
		if err != nil {
			writeErr(w, 500, "could not load assets: "+err.Error())
			return
		}
		counts, _ = s.m.Assets().CountsByTypeForTask(taskID)
	}
	if t.CoverageEnabled && s.m.Assets() != nil {
		ledger, _ = s.m.Assets().CoverageLedger(taskID)
	}

	findingsList := make([]lootFinding, 0, len(exportFindings))
	for _, f := range exportFindings {
		findingsList = append(findingsList, lootFinding{
			ID: f.ID, Severity: f.Severity, Name: f.Name, VulnClass: f.VulnClass,
			Status: f.Status, VerificationStatus: f.VerificationStatus,
			Summary: f.Summary, Evidence: f.Evidence, Report: f.Report,
			Worker: f.Worker, CreatedAt: f.CreatedAt.Format(time.RFC3339),
		})
	}
	if findingsList == nil {
		findingsList = []lootFinding{}
	}
	if creds == nil {
		creds = []db.TaskCredential{}
	}
	if assets == nil {
		assets = []*db.Asset{}
	}
	if goals == nil {
		goals = []GoalDTO{}
	}

	taskReportMD := report.Markdown(report.Input{
		Title: t.Description, Goal: t.Goal, GeneratedAt: now,
		AssetCounts: counts, Findings: findingsForReport, Coverage: ledger,
		Quality: quality,
	})
	findingsMD := report.FindingsMarkdown(exportFindings, now)
	credsJSON, _ := json.MarshalIndent(creds, "", "  ")
	assetsJSON, _ := json.MarshalIndent(assets, "", "  ")

	// Write the ZIP directly into the export directory through an os.Root so a
	// symlink swap cannot escape the data dir.
	dataRoot, err := os.OpenRoot(s.m.dir)
	if err != nil {
		writeErr(w, 500, "open data dir: "+err.Error())
		return
	}
	defer dataRoot.Close()
	if dir != "." {
		if err := ensureRootRealDir(dataRoot, filepath.FromSlash(dir), 0o755); err != nil {
			writeErr(w, 500, "create export dir: "+err.Error())
			return
		}
	}
	filename := fmt.Sprintf("loot-task-%s-%s-%s.zip", t.ID, mode, stamp)
	rel := path.Join(dir, filename)
	relOS := filepath.FromSlash(rel)
	tmpRel := rel + ".tmp"
	tmpOS := filepath.FromSlash(tmpRel)
	if _, err := dataRoot.Lstat(tmpOS); err == nil {
		_ = dataRoot.Remove(tmpOS)
	}
	out, err := dataRoot.OpenFile(tmpOS, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		writeErr(w, 500, "create export file: "+err.Error())
		return
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = out.Close()
			_ = dataRoot.Remove(tmpOS)
		}
	}()

	zipHash := sha256.New()
	zw := zip.NewWriter(io.MultiWriter(out, zipHash))
	entryHashes := map[string]string{}
	fileEntries := make([]lootFileEntry, 0)
	skipped := make([]lootSkippedEntry, 0)
	var includedBytes int64

	// Walk the task's artefact directory. Symlinks are never followed or included.
	taskDirAbs := filepath.Join(s.m.dir, "tasks", t.ID)
	taskDirRoot, rootErr := os.OpenRoot(taskDirAbs)
	if rootErr == nil {
		defer taskDirRoot.Close()
		walkErr := filepath.WalkDir(taskDirAbs, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				relp, _ := filepath.Rel(taskDirAbs, p)
				skipped = append(skipped, lootSkippedEntry{Path: filepath.ToSlash(relp), Reason: walkErr.Error()})
				return nil
			}
			if p == taskDirAbs {
				return nil
			}
			relp, err := filepath.Rel(taskDirAbs, p)
			if err != nil {
				return nil
			}
			relSlash := filepath.ToSlash(relp)
			if d.Type()&os.ModeSymlink != 0 {
				skipped = append(skipped, lootSkippedEntry{Path: relSlash, Reason: "symlink"})
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if mode == lootModeEssentials {
					if reason := lootEssentialsSkipReason(relSlash, 0, true); reason != "" {
						skipped = append(skipped, lootSkippedEntry{Path: relSlash + "/", Reason: reason})
						return filepath.SkipDir
					}
				}
				return nil
			}
			info, err := d.Info()
			if err != nil {
				skipped = append(skipped, lootSkippedEntry{Path: relSlash, Reason: err.Error()})
				return nil
			}
			if !info.Mode().IsRegular() {
				skipped = append(skipped, lootSkippedEntry{Path: relSlash, Reason: "not a regular file"})
				return nil
			}
			if mode == lootModeEssentials {
				if reason := lootEssentialsSkipReason(relSlash, info.Size(), false); reason != "" {
					skipped = append(skipped, lootSkippedEntry{Path: relSlash, Reason: reason, Size: info.Size()})
					return nil
				}
			}
			entry, err := lootAddFile(zw, taskDirRoot, relp, "fichiers/"+relSlash)
			if err != nil {
				skipped = append(skipped, lootSkippedEntry{Path: relSlash, Reason: "read failed: " + err.Error()})
				return nil
			}
			entry.Path = relSlash
			fileEntries = append(fileEntries, entry)
			entryHashes["fichiers/"+relSlash] = entry.SHA256
			includedBytes += entry.Size
			return nil
		})
		if walkErr != nil {
			_ = zw.Close()
			_ = out.Close()
			writeErr(w, 500, "walk task files: "+walkErr.Error())
			return
		}
	} else if !errors.Is(rootErr, os.ErrNotExist) {
		_ = zw.Close()
		_ = out.Close()
		writeErr(w, 500, "open task dir: "+rootErr.Error())
		return
	}

	dto := taskDTO(t, s.resolvedTaskStatus(t))
	manifest := lootManifest{
		Format: lootFormat, GeneratedAt: nowStr, Mode: mode, TaskID: t.ID,
		Task: dto, Goals: goals, Findings: findingsList, Credentials: creds,
		Assets: assets,
		Counts: map[string]any{
			"task_files_included": len(fileEntries),
			"task_files_skipped":  len(skipped),
			"task_files_bytes":    includedBytes,
			"findings":            len(findingsList),
			"credentials":         len(creds),
			"assets":              len(assets),
			"goals":               len(goals),
		},
		Files:   fileEntries,
		Skipped: skipped,
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		_ = out.Close()
		writeErr(w, 500, "encode manifest: "+err.Error())
		return
	}
	readme := lootReadme(t, mode, nowStr, filename, len(fileEntries), len(skipped))

	generated := []struct {
		name string
		data []byte
	}{
		{"LISEZMOI.txt", []byte(readme)},
		{"manifest.json", manifestJSON},
		{"rapport-tache.md", []byte(taskReportMD)},
		{"rapport-findings.md", []byte(findingsMD)},
		{"credentials.json", credsJSON},
		{"assets.json", assetsJSON},
	}
	for _, g := range generated {
		sum, err := lootAddBytes(zw, g.name, g.data, now)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			writeErr(w, 500, "write "+g.name+": "+err.Error())
			return
		}
		entryHashes[g.name] = sum
	}

	// SHA256SUMS lists every entry except itself.
	names := make([]string, 0, len(entryHashes))
	for name := range entryHashes {
		names = append(names, name)
	}
	sort.Strings(names)
	var sums strings.Builder
	for _, name := range names {
		fmt.Fprintf(&sums, "%s  %s\n", entryHashes[name], name)
	}
	if _, err := lootAddBytes(zw, "SHA256SUMS", []byte(sums.String()), now); err != nil {
		_ = zw.Close()
		_ = out.Close()
		writeErr(w, 500, "write SHA256SUMS: "+err.Error())
		return
	}
	if err := zw.Close(); err != nil {
		_ = out.Close()
		writeErr(w, 500, "finalize zip: "+err.Error())
		return
	}
	if err := out.Close(); err != nil {
		writeErr(w, 500, "close zip: "+err.Error())
		return
	}
	if err := dataRoot.Rename(tmpOS, relOS); err != nil {
		writeErr(w, 500, "move zip into place: "+err.Error())
		return
	}
	cleanupTmp = false

	zipSum := hex.EncodeToString(zipHash.Sum(nil))
	if sf, err := dataRoot.OpenFile(relOS+".sha256", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644); err == nil {
		_, _ = fmt.Fprintf(sf, "%s  %s\n", zipSum, filename)
		_ = sf.Close()
	}
	var size int64
	if fi, err := dataRoot.Stat(relOS); err == nil {
		size = fi.Size()
	}

	writeJSON(w, 200, map[string]any{
		"filename":  filename,
		"path":      rel,
		"data_path": path.Join("/app/data", rel),
		"host_path": path.Join("./data", rel),
		"bytes":     size,
		"mode":      mode,
		"files":     len(fileEntries),
		"skipped":   len(skipped),
		"sha256":    zipSum,
	})
}
