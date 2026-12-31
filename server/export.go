package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/report"
)

// normalizeExportDir validates the operator-chosen export directory. It is
// always relative to the data directory (mounted as /app/data in Docker, ./data
// on the host), so it can never escape it or overwrite internal subtrees.
func normalizeExportDir(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "exports", nil
	}
	raw = strings.ReplaceAll(raw, "\\", "/")
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("invalid export directory")
	}
	if strings.HasPrefix(raw, "/") {
		return "", errors.New("export directory must be relative to the data directory")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", errors.New("export directory cannot contain ..")
		}
	}
	clean := path.Clean(raw)
	if clean == "/" {
		clean = "."
	}
	first := strings.Split(clean, "/")[0]
	if first == "traffic" || first == "archives" {
		return "", errors.New("export directory cannot be inside " + first)
	}
	return clean, nil
}

func (s *Server) exportDirSetting() string {
	v, _, _ := s.m.pg.GetSetting(settingExportDir)
	dir, err := normalizeExportDir(v)
	if err != nil {
		return "exports"
	}
	return dir
}

// exportData writes an export file inside the data directory so the operator
// can pick the destination folder manually (default exports/) and find it on
// the host under ./data/<dir/> or in the Workspace page.
func (s *Server) exportData(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
		Dir  string `json:"dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	dir, err := normalizeExportDir(req.Dir)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	now := time.Now()
	stamp := now.Format("20060102-150405")
	var (
		filename string
		content  []byte
	)
	switch req.Kind {
	case "findings-md", "findings-html", "findings-csv", "findings-json", "findings-zip":
		fs, err := s.m.pg.ListFindingsForExport(db.FindingFilter{}, nil)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		switch req.Kind {
		case "findings-md":
			filename = "findings-" + stamp + ".md"
			content = []byte(report.FindingsMarkdown(fs, now))
		case "findings-html":
			filename = "findings-" + stamp + ".html"
			content = report.FindingsHTML(fs, now)
		case "findings-csv":
			filename = "findings-" + stamp + ".csv"
			content = report.FindingsCSV(fs)
		case "findings-json":
			assets := s.resolveFindingAssets(fs)
			out := make([]FindingDTO, 0, len(fs))
			for _, f := range fs {
				for i := range f.TrafficBindings {
					f.TrafficBindings[i].Snapshot.ReqHead = ""
					f.TrafficBindings[i].Snapshot.RespHead = ""
				}
				out = append(out, findingFromDB(f, assets))
			}
			filename = "findings-" + stamp + ".json"
			content, err = json.MarshalIndent(out, "", "  ")
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		case "findings-zip":
			stage, err := os.MkdirTemp("", "artex-finding-export-")
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			defer os.RemoveAll(stage)
			if err := s.evidenceStore().StageFindingsExport(r.Context(), fs, stage, true); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			zipPath := filepath.Join(stage, "findings.zip")
			if err := buildFindingsEvidenceZip(zipPath, fs, stage, now); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			filename = "findings-" + stamp + ".zip"
			content, err = os.ReadFile(zipPath)
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
	case "tasks-json":
		tasks, err := s.m.pg.ListTasks()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if tasks == nil {
			tasks = []*db.Task{}
		}
		filename = "tasks-" + stamp + ".json"
		content, err = json.MarshalIndent(tasks, "", "  ")
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	default:
		writeErr(w, 400, "unknown export kind: "+req.Kind)
		return
	}

	rel := filename
	if dir != "." {
		rel = path.Join(dir, filename)
	}
	if err := wsWriteInRoot(s.m.dir, filepath.FromSlash(rel), content); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"filename":  filename,
		"path":      rel,
		"data_path": path.Join("/app/data", rel),
		"host_path": path.Join("./data", rel),
		"bytes":     len(content),
	})
}
