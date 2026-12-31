-- Pre-flight verdicts gain "unverified": a host probed only on the default port
-- list that answered on none of them is not declared dead and keeps its scope
-- row. Only a host with a declared port that stays closed is "dead".
ALTER TABLE task_preflight DROP CONSTRAINT IF EXISTS task_preflight_status_check;
ALTER TABLE task_preflight ADD CONSTRAINT task_preflight_status_check
    CHECK (status IN ('alive','dead','unverified'));
