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
