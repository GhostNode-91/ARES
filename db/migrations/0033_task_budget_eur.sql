-- Per-task cost budget in EUR (same unit as llm_profiles.price_*_per_m).
-- 0 = no cost budget. The engine wraps the task up when the priced llm_usage
-- cost reaches this amount.
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS budget_eur DOUBLE PRECISION NOT NULL DEFAULT 0;
