-- Per-task backend downtime excluded from the displayed run duration.
-- Filled at startup from the gap between the last activity and the restart.
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS downtime_seconds BIGINT NOT NULL DEFAULT 0;
