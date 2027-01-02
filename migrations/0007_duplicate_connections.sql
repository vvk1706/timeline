-- 0007_duplicate_connections (v0.7): a connection candidate that repeats a connection already in the database.
-- connection.duplicate_of points at the published connection the candidate repeats (same pair of cohorts,
-- regardless of direction or category). NULL = an ordinary connection or candidate.
-- Written by the store only. Idempotent: safe to run again.

ALTER TABLE connection ADD COLUMN IF NOT EXISTS duplicate_of bigint REFERENCES connection(id) ON DELETE SET NULL;

DROP INDEX IF EXISTS connection_unique;
CREATE UNIQUE INDEX connection_unique ON connection (from_cohort_id, to_cohort_id, category_id) WHERE duplicate_of IS NULL;

CREATE INDEX IF NOT EXISTS connection_by_duplicate_of ON connection (duplicate_of) WHERE duplicate_of IS NOT NULL;
