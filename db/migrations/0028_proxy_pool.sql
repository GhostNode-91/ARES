-- Outbound proxy pool (operator-managed). Addresses live encrypted at rest
-- (secrets.go colProxyAddr); only the masked form ever leaves the server.
-- At most one row is active: the partial unique index is the invariant.
CREATE TABLE IF NOT EXISTS proxy_pool (
    id               BIGSERIAL PRIMARY KEY,
    label            TEXT NOT NULL DEFAULT '',
    address          TEXT NOT NULL,
    enabled          BOOLEAN NOT NULL DEFAULT true,
    active           BOOLEAN NOT NULL DEFAULT false,
    last_check_at    TIMESTAMPTZ,
    last_check_ok    BOOLEAN,
    last_check_error TEXT NOT NULL DEFAULT '',
    exit_ip          TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS proxy_pool_one_active ON proxy_pool (active) WHERE active;
