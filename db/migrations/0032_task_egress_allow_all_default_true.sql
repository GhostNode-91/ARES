-- Allow all egress by default: a task's sandbox proxy accepts every public
-- host and IP without a scope row, so the operator (and the agent) no longer
-- has to add each discovered target to the task scope before a tool call.
-- Private, loopback, link-local and metadata addresses stay denied.
ALTER TABLE tasks ALTER COLUMN egress_allow_all SET DEFAULT true;
-- Existing tasks were created under the old deny-by-default setting; turn the
-- switch on for them too. It stays toggleable per task.
UPDATE tasks SET egress_allow_all = true WHERE egress_allow_all = false;
