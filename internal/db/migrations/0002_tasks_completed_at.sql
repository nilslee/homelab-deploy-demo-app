-- Expand step: a nullable column with no default, so the previous release (which does
-- not know the column) keeps working during the rollout and after a rollback.
ALTER TABLE tasks ADD COLUMN completed_at timestamptz;

CREATE INDEX tasks_created_at_idx ON tasks (created_at DESC);
