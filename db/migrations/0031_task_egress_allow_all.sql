-- Per-task egress allow-all switch for the sandbox proxy.
-- true = the proxy accepts every public host and IP without a scope row.
-- Private, loopback and metadata addresses stay denied. Default false.
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS egress_allow_all BOOLEAN NOT NULL DEFAULT false;
