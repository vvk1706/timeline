-- 0008_snapshots (v0.7): a snapshot is the set of filters applied on the Map tab at one moment,
-- saved by the person with a name and an optional description, and restored later with Load Snapshot.
-- filters holds the query of the Map tab as URL parameters: {"f": ["1"], "cat": ["war", "trade"],
-- "ent": [...], "loc": [...], "from": ["-500"], "to": ["200"], "q": ["text"], "hall": ["1"], "hc": ["12"]}.
-- Written by the store only (command snapshot.save.v1). Idempotent: safe to run again.

CREATE TABLE IF NOT EXISTS snapshot (
  id          bigserial PRIMARY KEY,
  name        text NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 200),   -- default: the timestamp of the save
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 2000),
  filters     jsonb NOT NULL CHECK (jsonb_typeof(filters) = 'object'),
  created_by  text,                                                                   -- person id (D11: a configured id)
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS snapshot_by_time ON snapshot (created_at DESC, id DESC);
