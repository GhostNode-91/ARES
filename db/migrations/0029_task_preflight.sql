-- Automatic pre-flight check (TCP reachability) run before a task's first
-- planning round. One row per candidate host, so the operator and the planner
-- can see which targets answered and which were dropped without spending work.
CREATE TABLE IF NOT EXISTS task_preflight (
    task_id     BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    host        TEXT NOT NULL,
    status      TEXT NOT NULL CHECK (status IN ('alive','dead')),
    open_ports  INTEGER[] NOT NULL DEFAULT '{}',
    detail      TEXT NOT NULL DEFAULT '',
    checked_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, host)
);
