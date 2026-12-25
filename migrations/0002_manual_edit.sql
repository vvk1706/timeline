-- 0002_manual_edit (v0.5): who edited a row by hand, and when.
-- NULL = never edited by a person. Set by the store when a command carries
-- edited_by (entity.upsert, location.upsert, cohort.upsert, connection.upsert);
-- agent writes leave the two columns as they are. Idempotent: safe to run again.
-- A fresh database gets it as an init script right after 0001; an existing one
-- needs it once (make db-migrate in deployments/docker).
ALTER TABLE entity     ADD COLUMN IF NOT EXISTS edited_by text, ADD COLUMN IF NOT EXISTS edited_at timestamptz;
ALTER TABLE location   ADD COLUMN IF NOT EXISTS edited_by text, ADD COLUMN IF NOT EXISTS edited_at timestamptz;
ALTER TABLE cohort     ADD COLUMN IF NOT EXISTS edited_by text, ADD COLUMN IF NOT EXISTS edited_at timestamptz;
ALTER TABLE connection ADD COLUMN IF NOT EXISTS edited_by text, ADD COLUMN IF NOT EXISTS edited_at timestamptz;
