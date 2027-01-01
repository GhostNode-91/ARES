package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Task transfer bundle (handoff between ARES instances): export a task's target
// definition, scope, assets, exploration graph, findings, credentials and a
// handoff brief, and import it as a fresh paused task on another instance.
const (
	TaskTransferFormat  = "ares-task-bundle"
	TaskTransferVersion = 1
)

type TaskTransfer struct {
	Format        string           `json:"format"`
	Version       int              `json:"version"`
	ExportedAt    time.Time        `json:"exported_at"`
	SourceVersion string           `json:"source_version,omitempty"`
	Task          TransferTask     `json:"task"`
	Handoff       string           `json:"handoff,omitempty"`
	Scope         json.RawMessage  `json:"scope"`
	Assets        json.RawMessage  `json:"assets"`
	Nodes         json.RawMessage  `json:"nodes"`
	Edges         json.RawMessage  `json:"edges"`
	Anchors       json.RawMessage  `json:"anchors"`
	Findings      json.RawMessage  `json:"findings"`
	Credentials   []TaskCredential `json:"credentials"`
}

type TransferTask struct {
	Name                 string  `json:"name,omitempty"`
	CategoryName         string  `json:"category_name,omitempty"`
	Description          string  `json:"description"`
	Goal                 string  `json:"goal"`
	TimeoutSeconds       int     `json:"timeout_seconds,omitempty"`
	PlanHeartbeatSeconds int     `json:"plan_heartbeat_seconds,omitempty"`
	PlanQuietMode        bool    `json:"plan_quiet_mode"`
	CoverageEnabled      bool    `json:"coverage_enabled"`
	EgressAllowAll       bool    `json:"egress_allow_all"`
	BudgetEur            float64 `json:"budget_eur,omitempty"`
	TargetGate           bool    `json:"target_gate"`
	LLMRotate            bool    `json:"llm_rotate,omitempty"`
}

type TaskTransferCounts struct {
	Nodes       int `json:"nodes"`
	Edges       int `json:"edges"`
	Anchors     int `json:"anchors"`
	Findings    int `json:"findings"`
	AssetsNew   int `json:"assets_new"`
	AssetsMerge int `json:"assets_merged"`
	Scope       int `json:"scope"`
	Credentials int `json:"credentials"`
}

// ExportTaskTransfer snapshots the portable state of one task in a repeatable
// read transaction. Raw DB rows are carried as JSON so the import can reuse
// json_populate_record and stay aligned with schema migrations.
func (d *DB) ExportTaskTransfer(taskID int64, handoff, sourceVersion string) (*TaskTransfer, error) {
	if d == nil || taskID <= 0 {
		return nil, errors.New("invalid task id")
	}
	tx, err := d.BeginTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := coordinateWithSchemaMigration(tx); err != nil {
		return nil, err
	}
	var expID int64
	if err := tx.QueryRow(`SELECT exploration_id FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&expID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTaskArchiveNotFound
		}
		return nil, err
	}
	tr := &TaskTransfer{
		Format: TaskTransferFormat, Version: TaskTransferVersion,
		ExportedAt: time.Now().UTC(), SourceVersion: sourceVersion, Handoff: handoff,
	}
	err = tx.QueryRow(`SELECT COALESCE(t.name,''), COALESCE(c.name,''), t.description, t.goal,
       t.timeout_seconds, t.plan_heartbeat_seconds, t.plan_quiet_mode, t.coverage_enabled,
       t.egress_allow_all, COALESCE(t.budget_eur,0), t.target_gate, t.llm_rotate
FROM tasks t LEFT JOIN task_categories c ON c.id=t.category_id WHERE t.id=$1`, taskID).Scan(
		&tr.Task.Name, &tr.Task.CategoryName, &tr.Task.Description, &tr.Task.Goal,
		&tr.Task.TimeoutSeconds, &tr.Task.PlanHeartbeatSeconds, &tr.Task.PlanQuietMode,
		&tr.Task.CoverageEnabled, &tr.Task.EgressAllowAll, &tr.Task.BudgetEur,
		&tr.Task.TargetGate, &tr.Task.LLMRotate)
	if err != nil {
		return nil, err
	}
	queries := []struct {
		key   string
		dst   *json.RawMessage
		query string
		args  []any
	}{
		{"nodes", &tr.Nodes, `SELECT * FROM exploration_nodes WHERE exploration_id=$1 ORDER BY id`, []any{expID}},
		{"edges", &tr.Edges, `SELECT * FROM exploration_edges WHERE exploration_id=$1 ORDER BY src_id,dst_id,rel`, []any{expID}},
		{"anchors", &tr.Anchors, `SELECT anchor.* FROM exploration_anchors anchor JOIN exploration_nodes node ON node.id=anchor.node_id WHERE node.exploration_id=$1 ORDER BY node_id,asset_id`, []any{expID}},
		{"scope", &tr.Scope, `SELECT * FROM task_scope WHERE task_id=$1 ORDER BY id`, []any{taskID}},
		{"findings", &tr.Findings, `SELECT * FROM findings WHERE task_id=$1 ORDER BY id`, []any{taskID}},
		{"assets", &tr.Assets, `SELECT asset.* FROM assets asset WHERE asset.id IN (` + archiveAssetIDsQuery() + `) ORDER BY asset.id`, []any{taskID, expID}},
	}
	for _, q := range queries {
		raw, _, err := queryArchiveRows(tx, q.query, q.args...)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", q.key, err)
		}
		*q.dst = raw
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	creds, err := d.TaskCredentials(taskID)
	if err != nil {
		return nil, err
	}
	if creds == nil {
		creds = []TaskCredential{}
	}
	tr.Credentials = creds
	return tr, nil
}

// ImportTaskTransfer writes the bundle into an already-created task/exploration
// (created by the server with CreateTaskWithOptions), remapping node/asset IDs.
// The destination task starts paused. Returns per-table counts and warnings.
func (d *DB) ImportTaskTransfer(dstTaskID, dstExpID int64, tr *TaskTransfer) (TaskTransferCounts, []string, error) {
	var counts TaskTransferCounts
	warnings := []string{}
	if tr == nil || tr.Format != TaskTransferFormat || tr.Version != TaskTransferVersion {
		return counts, warnings, fmt.Errorf("unsupported task bundle format/version")
	}
	if dstTaskID <= 0 || dstExpID <= 0 {
		return counts, warnings, errors.New("invalid destination task")
	}
	tx, err := d.Begin()
	if err != nil {
		return counts, warnings, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := coordinateWithSchemaMigration(tx); err != nil {
		return counts, warnings, err
	}
	// New origin node created by CreateTaskWithOptions; map the exported origin
	// fact to it so edges continue to hang off the task root.
	var originID int64
	if err := tx.QueryRow(`SELECT id FROM exploration_nodes WHERE exploration_id=$1 AND kind='fact' AND state='origin' ORDER BY id LIMIT 1`, dstExpID).Scan(&originID); err != nil {
		return counts, warnings, fmt.Errorf("destination origin node: %w", err)
	}

	// 1) Assets: merge by natural key or insert a fresh row linked only to the new task.
	assetMapping := map[int64]int64{}
	assetRows, err := decodeArchiveRows(tr.Assets)
	if err != nil {
		return counts, warnings, fmt.Errorf("decode assets: %w", err)
	}
	for _, row := range assetRows {
		oldID, ok := jsonInt64(row["id"])
		if !ok || oldID <= 0 {
			return counts, warnings, errors.New("bundle asset has invalid id")
		}
		if cid, ok := jsonInt64(row["company_id"]); ok && cid > 0 && !rowExists(tx, "companies", cid) {
			row["company_id"] = nil
			row["company_source"] = "explicit"
		}
		if typeName, _ := row["type"].(string); typeName == "service" || typeName == "endpoint" {
			if rawURL, ok := row["url"].(string); ok {
				row["url"] = normalizeURL(rawURL)
			}
		}
		if existing, found, err := findArchiveAssetNaturalID(tx, row); err != nil {
			return counts, warnings, err
		} else if found {
			assetMapping[oldID] = existing
			if _, err := tx.Exec(`UPDATE assets SET task_ids=CASE WHEN $1=ANY(task_ids) THEN task_ids ELSE array_append(task_ids,$1) END WHERE id=$2`, dstTaskID, existing); err != nil {
				return counts, warnings, err
			}
			counts.AssetsMerge++
			continue
		}
		var candidate int64
		if err := tx.QueryRow(`SELECT nextval(pg_get_serial_sequence('assets','id'))`).Scan(&candidate); err != nil {
			return counts, warnings, err
		}
		row["id"] = candidate
		row["task_ids"] = []int64{dstTaskID}
		assetRaw, _ := json.Marshal(row)
		res, err := tx.Exec(`INSERT INTO assets SELECT * FROM json_populate_record(NULL::assets,$1::json) ON CONFLICT DO NOTHING`, string(assetRaw))
		if err != nil {
			return counts, warnings, fmt.Errorf("insert asset %d: %w", oldID, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			existing, found, ferr := findArchiveAssetNaturalID(tx, row)
			if ferr != nil || !found {
				return counts, warnings, errors.Join(ferr, fmt.Errorf("could not import asset %d", oldID))
			}
			candidate = existing
			if _, err := tx.Exec(`UPDATE assets SET task_ids=CASE WHEN $1=ANY(task_ids) THEN task_ids ELSE array_append(task_ids,$1) END WHERE id=$2`, dstTaskID, existing); err != nil {
				return counts, warnings, err
			}
			counts.AssetsMerge++
		} else {
			counts.AssetsNew++
		}
		assetMapping[oldID] = candidate
	}

	// 2) Exploration graph: remap node IDs, map origin to the new task root,
	// reset running claims to open so workers can reclaim after resume.
	nodeMapping := map[int64]int64{}
	nodeRows, err := decodeArchiveRows(tr.Nodes)
	if err != nil {
		return counts, warnings, fmt.Errorf("decode nodes: %w", err)
	}
	for _, row := range nodeRows {
		oldID, ok := jsonInt64(row["id"])
		if !ok || oldID <= 0 {
			return counts, warnings, errors.New("bundle node has invalid id")
		}
		kind, _ := row["kind"].(string)
		state, _ := row["state"].(string)
		if kind == "fact" && state == "origin" {
			nodeMapping[oldID] = originID
			continue
		}
		var newID int64
		if err := tx.QueryRow(`SELECT nextval(pg_get_serial_sequence('exploration_nodes','id'))`).Scan(&newID); err != nil {
			return counts, warnings, err
		}
		row["id"] = newID
		row["exploration_id"] = dstExpID
		row["unclaim_token"] = nil
		row["last_heartbeat_at"] = nil
		if state == "running" {
			row["state"] = "open"
		}
		if payloadRaw, ok := row["payload"]; ok {
			if payload, ok := payloadRaw.(map[string]any); ok {
				remapPayloadAssets(payload, assetMapping)
				row["payload"] = payload
			}
		}
		raw, _ := json.Marshal(row)
		if _, err := tx.Exec(`INSERT INTO exploration_nodes SELECT * FROM json_populate_record(NULL::exploration_nodes,$1::json)`, string(raw)); err != nil {
			return counts, warnings, fmt.Errorf("insert node %d: %w", oldID, err)
		}
		nodeMapping[oldID] = newID
		counts.Nodes++
	}

	edgeRows, err := decodeArchiveRows(tr.Edges)
	if err != nil {
		return counts, warnings, fmt.Errorf("decode edges: %w", err)
	}
	for _, row := range edgeRows {
		src, _ := jsonInt64(row["src_id"])
		dst, _ := jsonInt64(row["dst_id"])
		rel, _ := row["rel"].(string)
		ns, ok1 := nodeMapping[src]
		nd, ok2 := nodeMapping[dst]
		if !ok1 || !ok2 || ns == nd || rel == "" {
			continue
		}
		createdAt, _ := row["created_at"].(string)
		var created any
		if strings.TrimSpace(createdAt) != "" {
			created = createdAt
		}
		if _, err := tx.Exec(`INSERT INTO exploration_edges(exploration_id,src_id,dst_id,rel,created_at)
VALUES($1,$2,$3,$4,COALESCE($5::timestamptz,now())) ON CONFLICT DO NOTHING`, dstExpID, ns, nd, rel, created); err != nil {
			return counts, warnings, fmt.Errorf("insert edge: %w", err)
		}
		counts.Edges++
	}

	anchorRows, err := decodeArchiveRows(tr.Anchors)
	if err != nil {
		return counts, warnings, fmt.Errorf("decode anchors: %w", err)
	}
	for _, row := range anchorRows {
		oldNode, _ := jsonInt64(row["node_id"])
		oldAsset, _ := jsonInt64(row["asset_id"])
		nn, ok1 := nodeMapping[oldNode]
		na, ok2 := assetMapping[oldAsset]
		if !ok1 || !ok2 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO exploration_anchors(node_id,asset_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, nn, na); err != nil {
			return counts, warnings, err
		}
		counts.Anchors++
	}

	// 3) Findings: remap task/node/asset references and keep report/evidence.
	findingRows, err := decodeArchiveRows(tr.Findings)
	if err != nil {
		return counts, warnings, fmt.Errorf("decode findings: %w", err)
	}
	for _, row := range findingRows {
		oldID, _ := jsonInt64(row["id"])
		var newID int64
		if err := tx.QueryRow(`SELECT nextval(pg_get_serial_sequence('findings','id'))`).Scan(&newID); err != nil {
			return counts, warnings, err
		}
		row["id"] = newID
		row["task_id"] = dstTaskID
		if oldNode, ok := jsonInt64(row["node_id"]); ok && oldNode > 0 {
			if nn, ok := nodeMapping[oldNode]; ok {
				row["node_id"] = nn
			} else {
				row["node_id"] = nil
			}
		}
		if rawAids, ok := row["asset_ids"]; ok {
			row["asset_ids"] = remapAssetIDList(rawAids, assetMapping)
		}
		raw, _ := json.Marshal(row)
		if _, err := tx.Exec(`INSERT INTO findings SELECT * FROM json_populate_record(NULL::findings,$1::json)`, string(raw)); err != nil {
			return counts, warnings, fmt.Errorf("insert finding %d: %w", oldID, err)
		}
		counts.Findings++
	}

	// 4) Scope rows: copy domain/IP/CIDR/keyword rows; company rows only when the
	// same company name exists on this instance.
	scopeRows, err := decodeArchiveRows(tr.Scope)
	if err != nil {
		return counts, warnings, fmt.Errorf("decode scope: %w", err)
	}
	for _, row := range scopeRows {
		kind, _ := row["kind"].(string)
		domain, _ := row["domain"].(string)
		netStr, _ := row["net"].(string)
		value, _ := row["value"].(string)
		source, _ := row["source"].(string)
		reason, _ := row["reason"].(string)
		expanded, _ := row["expanded"].(bool)
		approved, _ := row["approved_by_operator"].(bool)
		var companyID any
		if kind == "company" {
			cid, _ := jsonInt64(row["company_id"])
			if cid <= 0 || !rowExists(tx, "companies", cid) {
				warnings = append(warnings, fmt.Sprintf("company scope %d does not exist on this instance; skipped", cid))
				continue
			}
			companyID = cid
		}
		if source == "" {
			source = "auto"
		}
		res, err := tx.Exec(`INSERT INTO task_scope(task_id,kind,company_id,domain,net,value,source,reason,expanded,approved_by_operator)
VALUES($1,$2,$3,NULLIF($4,''),NULLIF($5,'')::cidr,NULLIF($6,''),$7,NULLIF($8,''),$9,$10) ON CONFLICT DO NOTHING`,
			dstTaskID, kind, companyID, domain, netStr, value, source, reason, expanded, approved)
		if err != nil {
			return counts, warnings, fmt.Errorf("insert scope %s: %w", kind, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			counts.Scope++
		}
	}

	// 5) Credentials (decrypted in the bundle; re-sealed at rest here).
	for _, c := range tr.Credentials {
		if strings.TrimSpace(c.Domain) == "" || strings.TrimSpace(c.Username) == "" {
			continue
		}
		src := c.Source
		if src != "agent" {
			src = "user"
		}
		pass, err := sealSecret(colCredPass, c.Password)
		if err != nil {
			return counts, warnings, fmt.Errorf("seal credential %s: %w", c.Domain, err)
		}
		_, err = tx.Exec(`INSERT INTO task_credentials(task_id,domain,username,password,source,note)
VALUES($1,$2,$3,$4,$5,$6)
ON CONFLICT (task_id,domain,username) DO UPDATE SET password=EXCLUDED.password, source=EXCLUDED.source,
  note=CASE WHEN EXCLUDED.note='' THEN task_credentials.note ELSE EXCLUDED.note END, updated_at=now()`,
			dstTaskID, c.Domain, c.Username, pass, src, c.Note)
		if err != nil {
			return counts, warnings, fmt.Errorf("insert credential: %w", err)
		}
		counts.Credentials++
	}

	// 6) Task settings + handoff hint. The task starts paused.
	if _, err := tx.Exec(`UPDATE tasks SET
  name=$2, description=$3, goal=$4, timeout_seconds=$5, plan_heartbeat_seconds=$6,
  plan_quiet_mode=$7, coverage_enabled=$8, egress_allow_all=$9, budget_eur=$10,
  target_gate=$11, target_gate_opt_out=$12, llm_rotate=$13, paused=true, status='created'
WHERE id=$1`, dstTaskID, tr.Task.Name, tr.Task.Description, tr.Task.Goal, tr.Task.TimeoutSeconds,
		tr.Task.PlanHeartbeatSeconds, tr.Task.PlanQuietMode, tr.Task.CoverageEnabled, tr.Task.EgressAllowAll,
		tr.Task.BudgetEur, tr.Task.TargetGate, !tr.Task.TargetGate, tr.Task.LLMRotate); err != nil {
		return counts, warnings, fmt.Errorf("update imported task: %w", err)
	}
	if strings.TrimSpace(tr.Handoff) != "" {
		payload, _ := json.Marshal(map[string]any{"text": tr.Handoff, "origin": "transfer"})
		if _, err := tx.Exec(`INSERT INTO exploration_nodes(exploration_id,kind,payload,priority,state,origin)
VALUES($1,'hint',$2,0,'active','transfer')`, dstExpID, string(payload)); err != nil {
			return counts, warnings, fmt.Errorf("insert handoff hint: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return counts, warnings, err
	}
	return counts, warnings, nil
}

func remapAssetIDList(raw any, mapping map[int64]int64) []int64 {
	out := []int64{}
	convert := func(v any) {
		if id, ok := jsonInt64(v); ok {
			if m, ok := mapping[id]; ok {
				out = append(out, m)
			}
		}
	}
	switch list := raw.(type) {
	case []any:
		for _, v := range list {
			convert(v)
		}
	case []int64:
		for _, id := range list {
			if m, ok := mapping[id]; ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// remapPayloadAssets rewrites asset_ids / target_asset_ids / asset_id fields in
// a node payload when present; unknown IDs are dropped so the imported graph
// never points at an asset of the source instance.
func remapPayloadAssets(payload map[string]any, mapping map[int64]int64) {
	for _, key := range []string{"asset_ids", "target_asset_ids", "assets"} {
		if v, ok := payload[key]; ok {
			payload[key] = remapAssetIDList(v, mapping)
		}
	}
	if v, ok := payload["asset_id"]; ok {
		if id, ok := jsonInt64(v); ok {
			if m, ok2 := mapping[id]; ok2 {
				payload["asset_id"] = m
			} else {
				delete(payload, "asset_id")
			}
		}
	}
}
