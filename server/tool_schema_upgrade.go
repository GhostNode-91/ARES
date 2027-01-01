package server

import (
	"encoding/json"
	"log"

	"github.com/Autumn-27/artex/agent"
)

// seedNodeDetailBatchSchema publishes the node_detail ids:[...] batch parameter
// on databases whose tools row still holds the old single-id schema (SeedTool is
// first-insert-only and ToolResolve serves the stored schema, so without this
// the model keeps getting "missing required property id" when it sends ids).
// Idempotent and preserves a row that already has ids (operator edit or newer).
func (s *Server) seedNodeDetailBatchSchema() {
	const flag = "node_detail_ids_batch_v1"
	if v, _, _ := s.m.pg.GetSetting(flag); v == "true" {
		return
	}
	for _, sd := range agent.BuiltinToolSeeds() {
		if sd.Key != "node_detail" {
			continue
		}
		raw, err := json.Marshal(sd.Schema)
		if err != nil {
			log.Printf("[tools] node_detail schema: %v", err)
			return
		}
		if _, err := s.m.pg.Exec(`UPDATE tools SET description=$1, schema=$2::jsonb, updated_at=now()
WHERE key='node_detail' AND system AND NOT (COALESCE(schema->'properties','{}'::jsonb) ? 'ids')`,
			sd.Desc, string(raw)); err != nil {
			log.Printf("[tools] upgrade node_detail schema: %v", err)
			return
		}
		_ = s.m.pg.SetSetting(flag, "true")
		log.Printf("[tools] node_detail schema upgraded with ids:[...] batch support")
		return
	}
}

// seedRecordCoverageSchema publishes the typed discovery_artifact schema
// (string arrays / integer entries_tested) on existing databases whose tools
// row only has the prose description. Idempotent; preserves rows that already
// carry nested discovery_artifact properties.
func (s *Server) seedRecordCoverageSchema() {
	const flag = "record_coverage_schema_v2"
	if v, _, _ := s.m.pg.GetSetting(flag); v == "true" {
		return
	}
	for _, sd := range agent.BuiltinToolSeeds() {
		if sd.Key != "record_coverage" {
			continue
		}
		raw, err := json.Marshal(sd.Schema)
		if err != nil {
			log.Printf("[tools] record_coverage schema: %v", err)
			return
		}
		if _, err := s.m.pg.Exec(`UPDATE tools SET description=$1, schema=$2::jsonb, updated_at=now()
WHERE key='record_coverage' AND system AND NOT (COALESCE(schema->'properties'->'discovery_artifact','{}'::jsonb) ? 'properties')`,
			sd.Desc, string(raw)); err != nil {
			log.Printf("[tools] upgrade record_coverage schema: %v", err)
			return
		}
		_ = s.m.pg.SetSetting(flag, "true")
		log.Printf("[tools] record_coverage schema upgraded with typed discovery_artifact fields")
		return
	}
}

// seedProveGoalEvidenceNote updates the stored prove_goal description so
// existing DBs advertise the recorded-tool_result evidence path for findings
// that cannot have a bound traffic_ref (Bash-proven RCE/SQL dumps).
func (s *Server) seedProveGoalEvidenceNote() {
	const flag = "prove_goal_evidence_activity_v1"
	if v, _, _ := s.m.pg.GetSetting(flag); v == "true" {
		return
	}
	for _, sd := range agent.BuiltinToolSeeds() {
		if sd.Key != "prove_goal" {
			continue
		}
		if _, err := s.m.pg.Exec(`UPDATE tools SET description=$1, updated_at=now()
WHERE key='prove_goal' AND system AND description LIKE '%server-verified bound traffic_ref%' AND description NOT LIKE '%recorded tool_result activity%'`, sd.Desc); err != nil {
			log.Printf("[tools] upgrade prove_goal description: %v", err)
			return
		}
		_ = s.m.pg.SetSetting(flag, "true")
		log.Printf("[tools] prove_goal description upgraded with tool_result evidence path")
		return
	}
}
