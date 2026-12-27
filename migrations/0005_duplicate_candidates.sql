-- 0005_duplicate_candidates (v0.7): a candidate that repeats a cohort already in the database.
-- cohort.duplicate_of points at the cohort the candidate repeats (same title ignoring case, start
-- year within 1). NULL = an ordinary candidate or cohort. The store sets it when an agent proposes
-- a cohort that matches a published one; the person then chooses Replace, Merge, Reject or Delete.
-- If the existing cohort is deleted the column goes back to NULL and the candidate is ordinary.
-- Written by the store only. Idempotent: safe to run again. A fresh database gets it as an init
-- script after 0004; an existing one needs it once (make db-migrate in deployments/docker or
-- deployments/k8s).

ALTER TABLE cohort ADD COLUMN IF NOT EXISTS duplicate_of bigint REFERENCES cohort(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS cohort_by_duplicate_of ON cohort (duplicate_of) WHERE duplicate_of IS NOT NULL;
