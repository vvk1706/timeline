-- Owned and written by the store container only (G12). web and agents have
-- no connection to this database.
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TYPE entity_kind AS ENUM
  ('person','country','empire','dynasty','organisation','people','religion','work','other');
CREATE TYPE location_kind AS ENUM
  ('city','site','region','country_area','sea','river','mountain','island','route','other');
CREATE TYPE cohort_status AS ENUM ('draft','published','rejected','needs_review');
CREATE TYPE dict_status   AS ENUM ('verified','auto','disputed');
CREATE TYPE precision_t   AS ENUM
  ('day','month','year','decade','century','millennium','approximate');

-- Time bucket of the gauge (section 2, D10): 10 years from -3000 on, then
-- 100 / 1000 / 10000 years going back. Year 0 does not exist.
-- 1994 -> 1990, -44 -> -50, -3000 -> -3000, -3001 -> -3100,
-- -10001 -> -11000, -100001 -> -110000.
CREATE FUNCTION time_bucket(y int) RETURNS int
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE
    WHEN y >= -3000   THEN (floor(y / 10.0)    * 10)::int
    WHEN y >= -10000  THEN (floor(y / 100.0)   * 100)::int
    WHEN y >= -100000 THEN (floor(y / 1000.0)  * 1000)::int
    ELSE                   (floor(y / 10000.0) * 10000)::int
  END
$$;

-- ---------------------------------------------------------------------------
-- CATEGORY: editable list (D12), replaces the former fixed enum
-- ---------------------------------------------------------------------------
CREATE TABLE category (
  id         serial PRIMARY KEY,
  slug       text UNIQUE NOT NULL,            -- stable; used in URLs and by the extractor
  name       text NOT NULL,
  description text,                           -- shown to the extractor in its prompt; no length limit (D22)
  colour     text NOT NULL DEFAULT '#888888', -- #rrggbb
  glyph      text NOT NULL DEFAULT 'circle',  -- one of the shipped SVG symbols (12.4)
  sort_order int  NOT NULL DEFAULT 0,
  parent_id  int  REFERENCES category(id),    -- optional, one level
  is_active  boolean NOT NULL DEFAULT true,   -- false = archived (hidden from pickers)
  merged_into_id int REFERENCES category(id), -- redirect of an old slug after a merge
  created_at timestamptz NOT NULL DEFAULT now()
);
-- Starter set (first migration): "other" is the fallback and cannot be deleted
INSERT INTO category (slug, name, colour, glyph, sort_order) VALUES
  ('politics','Politics','#1f77b4','square',1),   ('war','War','#d62728','swords',2),
  ('science','Science','#17a2a2','star',3),       ('technology','Technology','#ff7f0e','star',4),
  ('art','Art','#7e57c2','book',5),               ('religion','Religion','#c9a227','cross',6),
  ('economy','Economy','#2ca02c','square',7),     ('exploration','Exploration','#00acc1','arrow',8),
  ('migration','Migration','#8d6e63','arrow',9),  ('disaster','Disaster','#8b1a1a','triangle',10),
  ('society','Society','#e377c2','circle',11),    ('other','Other','#7f7f7f','circle',99);

-- ---------------------------------------------------------------------------
-- KEY DICTIONARY 1: entity (person / country / organisation ...)
-- ---------------------------------------------------------------------------
CREATE TABLE entity (
  id              bigserial PRIMARY KEY,
  kind            entity_kind NOT NULL,
  name            text NOT NULL,
  description     text,                      -- no length limit (D22)
  wikidata_id     text UNIQUE,
  wikipedia_url   text,
  image_url       text,
  start_year      int, start_month smallint, start_day smallint,   -- born / founded
  end_year        int, end_month   smallint, end_day   smallint,   -- died / dissolved
  home_location_id bigint,                                         -- FK added below
  significance    smallint NOT NULL DEFAULT 0 CHECK (significance BETWEEN 0 AND 100),
  status          dict_status NOT NULL DEFAULT 'auto',
  merged_into_id  bigint REFERENCES entity(id),
  created_by_job  bigint,                                          -- job that created the row (D7)
  created_at      timestamptz NOT NULL DEFAULT now(),
  edited_by       text,                                            -- v0.5 (0002): person who last edited it by hand
  edited_at       timestamptz                                      -- v0.5 (0002): when; NULL = never edited by hand
);
CREATE INDEX entity_name_trgm ON entity USING gin (name gin_trgm_ops);
CREATE INDEX entity_lifespan  ON entity (start_year, end_year);   -- pick the state alive in a year (D8)

CREATE TABLE entity_name (
  entity_id       bigint NOT NULL REFERENCES entity(id) ON DELETE CASCADE,
  name            text   NOT NULL,
  lang            text,
  valid_from_year int,
  valid_to_year   int,
  is_primary      boolean NOT NULL DEFAULT false
);
CREATE INDEX entity_name_alias_trgm ON entity_name USING gin (name gin_trgm_ops);

CREATE TABLE entity_ext_id (
  entity_id bigint NOT NULL REFERENCES entity(id) ON DELETE CASCADE,
  scheme    text   NOT NULL,                -- viaf, gnd, ...
  value     text   NOT NULL,
  PRIMARY KEY (scheme, value)
);

CREATE TABLE entity_relation (             -- state lineages (D8): Roman Republic <- Roman Empire ...
  from_entity_id bigint NOT NULL REFERENCES entity(id) ON DELETE CASCADE,
  relation       text   NOT NULL
                 CHECK (relation IN ('successor_of','part_of','split_from','merged_into',
                                     'ruler_of','member_of','parent_of')),
  to_entity_id   bigint NOT NULL REFERENCES entity(id) ON DELETE CASCADE,
  from_year      int,
  to_year        int,
  status         dict_status NOT NULL DEFAULT 'auto',   -- disputed successions are marked
  source_id      bigint,                                -- FK to source(id) added below
  created_by_job bigint,
  PRIMARY KEY (from_entity_id, relation, to_entity_id)
);

-- Cache of authority lookups (D7): one name is asked at Wikidata/GeoNames/Pleiades only once
CREATE TABLE authority_lookup (
  scheme     text NOT NULL,                -- wikidata | geonames | pleiades
  query      text NOT NULL,                -- normalised name + kind + year hint
  result     jsonb NOT NULL,               -- candidates with ids and scores
  fetched_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (scheme, query)
);

-- ---------------------------------------------------------------------------
-- KEY DICTIONARY 2: location (place and its names)
-- ---------------------------------------------------------------------------
CREATE TABLE location (
  id             bigserial PRIMARY KEY,
  kind           location_kind NOT NULL,
  name           text NOT NULL,
  geom           geometry(Geometry,4326),
  geom_type      text CHECK (geom_type IN ('point','line','polygon')),
  precision      text NOT NULL DEFAULT 'approximate',  -- exact | approximate | area
  parent_id      bigint REFERENCES location(id),
  geonames_id    bigint UNIQUE,
  pleiades_id    text   UNIQUE,
  wikidata_id    text   UNIQUE,
  significance   smallint NOT NULL DEFAULT 0,
  status         dict_status NOT NULL DEFAULT 'auto',
  merged_into_id bigint REFERENCES location(id),
  created_by_job bigint,                                           -- job that created the row (D7)
  created_at     timestamptz NOT NULL DEFAULT now(),
  edited_by      text,                                             -- v0.5 (0002)
  edited_at      timestamptz
);
CREATE INDEX location_geom     ON location USING gist (geom);
CREATE INDEX location_name_trgm ON location USING gin (name gin_trgm_ops);
ALTER TABLE entity ADD FOREIGN KEY (home_location_id) REFERENCES location(id);

CREATE TABLE location_name (               -- Byzantium / Constantinople / Istanbul
  location_id     bigint NOT NULL REFERENCES location(id) ON DELETE CASCADE,
  name            text   NOT NULL,
  lang            text,
  valid_from_year int,
  valid_to_year   int,
  is_primary      boolean NOT NULL DEFAULT false
);
CREATE INDEX location_name_alias_trgm ON location_name USING gin (name gin_trgm_ops);

CREATE TABLE location_control (            -- who held the place, when (territory overlay)
  location_id bigint NOT NULL REFERENCES location(id) ON DELETE CASCADE,
  entity_id   bigint NOT NULL REFERENCES entity(id)   ON DELETE CASCADE,
  from_year   int NOT NULL,
  to_year     int NOT NULL,
  geom        geometry(MultiPolygon,4326),
  PRIMARY KEY (location_id, entity_id, from_year)
);

-- ---------------------------------------------------------------------------
-- COHORT: entity -> what -> location -> when (precise + decade)
-- ---------------------------------------------------------------------------
CREATE TABLE cohort (
  id              bigserial PRIMARY KEY,
  title           text NOT NULL,
  summary         text NOT NULL,             -- the description of the cohort; no length limit (D22)
  category_id     int NOT NULL REFERENCES category(id),
  tags            text[] NOT NULL DEFAULT '{}',

  -- WHEN: precise year / date ...
  year_from       int      NOT NULL,         -- -44 = 44 BCE, no year 0; prehistory down to -300000
  year_to         int      NOT NULL,
  month_from      smallint CHECK (month_from BETWEEN 1 AND 12),
  day_from        smallint CHECK (day_from   BETWEEN 1 AND 31),
  month_to        smallint CHECK (month_to   BETWEEN 1 AND 12),
  day_to          smallint CHECK (day_to     BETWEEN 1 AND 31),
  calendar        text NOT NULL DEFAULT 'gregorian' CHECK (calendar IN ('gregorian','julian')),
  calendar_inferred boolean NOT NULL DEFAULT false,  -- true: chosen by the 1582 rule, not stated
  precision_from  precision_t NOT NULL DEFAULT 'year',
  precision_to    precision_t NOT NULL DEFAULT 'year',
  display_date    text,                      -- as written: "c. 1495-1498"
  -- ... and the time bucket ("decade", derived, never typed in; D10)
  decade_from     int GENERATED ALWAYS AS (time_bucket(year_from)) STORED,
  decade_to       int GENERATED ALWAYS AS (time_bucket(year_to))   STORED,

  significance    smallint NOT NULL DEFAULT 0 CHECK (significance BETWEEN 0 AND 100),
  confidence      real     NOT NULL DEFAULT 0 CHECK (confidence BETWEEN 0 AND 1),
  status          cohort_status NOT NULL DEFAULT 'draft',
  generated       boolean NOT NULL DEFAULT false,
  created_by_run  bigint,                    -- extraction_run.id
  created_at      timestamptz NOT NULL DEFAULT now(),
  edited_by       text,                      -- v0.5 (0002): person who last edited it by hand
  edited_at       timestamptz,
  duplicate_of    bigint REFERENCES cohort(id) ON DELETE SET NULL,  -- v0.7 (0005): the cohort this candidate repeats
  CHECK (year_from <> 0 AND year_to <> 0),
  CHECK (year_from <= year_to),
  CHECK (year_from >= -300000),                              -- start of prehistory (D10)
  CHECK (year_from >= -3000 OR (month_from IS NULL AND day_from IS NULL))  -- no month/day before 3000 BCE
);
CREATE INDEX cohort_years    ON cohort (year_from, year_to);
CREATE INDEX cohort_category ON cohort (category_id);
CREATE INDEX cohort_tags     ON cohort USING gin (tags);

CREATE TABLE cohort_entity (               -- the "who": ids from the entity dictionary
  cohort_id bigint NOT NULL REFERENCES cohort(id) ON DELETE CASCADE,
  entity_id bigint NOT NULL REFERENCES entity(id),
  role      text   NOT NULL DEFAULT 'actor',
  ordinal   smallint NOT NULL DEFAULT 0,
  PRIMARY KEY (cohort_id, entity_id, role)
);
CREATE INDEX cohort_entity_by_entity ON cohort_entity (entity_id);

CREATE TABLE cohort_location (             -- the "where": ids from the location dictionary
  id            bigserial PRIMARY KEY,
  cohort_id     bigint NOT NULL REFERENCES cohort(id) ON DELETE CASCADE,
  location_id   bigint NOT NULL REFERENCES location(id),
  role          text   NOT NULL DEFAULT 'where',   -- where | from | to | via | area
  ordinal       smallint NOT NULL DEFAULT 0,
  geom_override geometry(Geometry,4326)            -- route / front line, optional
);
CREATE INDEX cohort_location_by_location ON cohort_location (location_id);
CREATE INDEX cohort_location_geom        ON cohort_location USING gist (geom_override);

CREATE TABLE cohort_decade (               -- which time buckets a cohort is visible in
                                           -- (store writes one row per bucket of the era, section 6.2)
  decade             int    NOT NULL,
  cohort_id          bigint NOT NULL REFERENCES cohort(id) ON DELETE CASCADE,
  cohort_location_id bigint NOT NULL REFERENCES cohort_location(id) ON DELETE CASCADE,
  PRIMARY KEY (decade, cohort_id, cohort_location_id)
);

-- ---------------------------------------------------------------------------
-- Sources and agent bookkeeping
-- ---------------------------------------------------------------------------
CREATE TABLE raw_document (
  id           text PRIMARY KEY,             -- sha256 of the cleaned text, computed by the agent (4.4)
  url          text NOT NULL,
  fetched_at   timestamptz NOT NULL DEFAULT now(),
  http_status  int,
  content_type text,
  body         text,
  content_hash text UNIQUE
);

CREATE TABLE source (
  id              bigserial PRIMARY KEY,
  url             text NOT NULL,
  title           text,
  publisher       text,
  license         text,
  retrieved_at    timestamptz,
  raw_document_id text REFERENCES raw_document(id)
);
ALTER TABLE entity_relation ADD FOREIGN KEY (source_id) REFERENCES source(id);

CREATE TABLE cohort_source (
  cohort_id         bigint REFERENCES cohort(id) ON DELETE CASCADE,
  source_id         bigint REFERENCES source(id) ON DELETE CASCADE,
  quote             text,
  extraction_run_id bigint,
  PRIMARY KEY (cohort_id, source_id)
);

-- ---------------------------------------------------------------------------
-- CONNECTION: a link between two cohorts (D25). Draft at architecture level;
-- column types, the effect vocabulary and the category list are decided later
-- (Q19, Q20). Written by store only, proposed by the connection builder agent (D26).
-- ---------------------------------------------------------------------------
CREATE TYPE connection_direction AS ENUM ('forward','both');   -- one-way or two-way

CREATE TABLE connection_category (         -- editable list, like category (D12)
  id         serial PRIMARY KEY,
  slug       text UNIQUE NOT NULL,
  name       text NOT NULL,
  description text,                         -- shown to the connection builder in its prompt; no length limit
  is_directed boolean NOT NULL DEFAULT true,-- hint: the category is naturally one-way (cause) or two-way (parallel)
  colour     text NOT NULL DEFAULT '#888888',
  sort_order int  NOT NULL DEFAULT 0,
  is_active  boolean NOT NULL DEFAULT true,
  merged_into_id int REFERENCES connection_category(id),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE connection (
  id              bigserial PRIMARY KEY,
  from_cohort_id  bigint NOT NULL REFERENCES cohort(id),   -- for 'both': the lower cohort id
  to_cohort_id    bigint NOT NULL REFERENCES cohort(id),
  direction       connection_direction NOT NULL DEFAULT 'forward',
  category_id     int    NOT NULL REFERENCES connection_category(id),
  description     text   NOT NULL,                         -- why they are connected; no length limit (D22)
  effect          text   NOT NULL,                         -- effect of "from" on "to" (Q20)
  effect_reverse  text,                                    -- 'both' only: effect of "to" on "from"; NULL = the same
  status          cohort_status NOT NULL DEFAULT 'needs_review',
  confidence      real   NOT NULL DEFAULT 0 CHECK (confidence BETWEEN 0 AND 1),
  generated       boolean NOT NULL DEFAULT false,          -- proposed by an agent, not typed by a person
  created_by_job  text,
  created_by_run  bigint,                                  -- extraction_run.id
  created_at      timestamptz NOT NULL DEFAULT now(),
  edited_by       text,                                    -- v0.5 (0002)
  edited_at       timestamptz,
  CHECK (from_cohort_id <> to_cohort_id),
  CHECK (direction = 'forward' OR from_cohort_id < to_cohort_id),   -- a two-way link is stored once
  CHECK (direction = 'both' OR effect_reverse IS NULL)
);
CREATE UNIQUE INDEX connection_unique  ON connection (from_cohort_id, to_cohort_id, category_id);
CREATE INDEX connection_by_from        ON connection (from_cohort_id);
CREATE INDEX connection_by_to          ON connection (to_cohort_id);
CREATE INDEX connection_by_category    ON connection (category_id);

CREATE TABLE connection_source (           -- evidence: where the link is stated or supported
  connection_id     bigint REFERENCES connection(id) ON DELETE CASCADE,
  source_id         bigint REFERENCES source(id) ON DELETE CASCADE,
  quote             text,
  extraction_run_id bigint,
  PRIMARY KEY (connection_id, source_id)
);

-- JOB PROJECTIONS (v0.3). The queue itself is Kafka (jobs.manual, jobs.scheduled).
-- store consumes the job and job.events topics and keeps these tables so the
-- console can list and review jobs. No locking, priority or run_after here.
CREATE TABLE job (
  id            text PRIMARY KEY,          -- job_id from the Kafka envelope (uuid)
  type          text NOT NULL,             -- research_entity, research_location, ...
  params        jsonb NOT NULL DEFAULT '{}',
  origin        text NOT NULL DEFAULT 'scheduled',   -- manual | scheduled | follow_up
  requested_by  text,                      -- 'local' while there is one user (D11)
  status        text NOT NULL DEFAULT 'queued',
  progress      smallint NOT NULL DEFAULT 0,
  last_error    text,
  parent_job_id text REFERENCES job(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  started_at    timestamptz,
  finished_at   timestamptz,
  last_event_offset bigint                 -- how far the projection has read
);
CREATE INDEX job_by_status ON job (status, created_at DESC);

CREATE TABLE job_event (                   -- projection of job.events (the log the console shows)
  id         bigserial PRIMARY KEY,
  job_id     text NOT NULL REFERENCES job(id) ON DELETE CASCADE,
  message_id uuid NOT NULL UNIQUE,         -- makes the projection idempotent
  at         timestamptz NOT NULL DEFAULT now(),
  level      text NOT NULL DEFAULT 'info',
  step       text,
  message    text NOT NULL,
  data       jsonb
);
CREATE INDEX job_event_by_job ON job_event (job_id, id);

CREATE TABLE job_result (                  -- what the job produced, for review
  id      bigserial PRIMARY KEY,
  job_id  text   NOT NULL REFERENCES job(id) ON DELETE CASCADE,
  kind    text   NOT NULL,                 -- cohort | entity | location | connection
  ref_id  bigint NOT NULL,
  action  text   NOT NULL,                 -- created | matched | merged | rejected
  note    text,                            -- no length limit (D22)
  decision text                            -- NULL | approved | rejected
);

CREATE TABLE agent_status (                -- projection of agent.heartbeat ("agent online")
  agent_id   text PRIMARY KEY,
  agent_type text,
  last_seen  timestamptz NOT NULL DEFAULT now(),
  current_job_id text,
  stats      jsonb
);

-- CONVERSATIONS AND AGENT LOG (v0.6, migrations/0003_conversations.sql; D28)

CREATE TABLE IF NOT EXISTS conversation (
  id              text PRIMARY KEY,            -- uuid made by web, kept in the browser cookie
  started_by      text,                        -- person id of the first user message (D11: a configured id)
  created_at      timestamptz NOT NULL DEFAULT now(),
  last_message_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS conversation_message (
  id                bigserial PRIMARY KEY,
  message_id        uuid NOT NULL UNIQUE,      -- envelope message_id: idempotency key
  conversation_id   text NOT NULL REFERENCES conversation(id) ON DELETE CASCADE,
  at                timestamptz NOT NULL,      -- envelope created_at
  sender_kind       text NOT NULL CHECK (sender_kind IN ('user','agent')),
  sender            text NOT NULL,             -- person id, or agent name: concierge, researcher, resolver
  recipient         text,                      -- NULL = the other side of the dialog
  kind              text NOT NULL CHECK (kind IN ('message','handoff','llm_call','error')),
  content           text NOT NULL,             -- no length limit (D22)
  job_id            text,                      -- job this message belongs to (job.id; no foreign key, the job
                                               -- projection is filled later)
  model             text,                      -- llm_call: the model that answered
  prompt_tokens     integer,
  completion_tokens integer,
  latency_ms        integer,
  data              jsonb
);
CREATE INDEX IF NOT EXISTS conversation_message_by_conversation ON conversation_message (conversation_id, at, id);
CREATE INDEX IF NOT EXISTS conversation_message_by_job ON conversation_message (job_id) WHERE job_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS agent_log (         -- operational log of the agents (topic agent.log)
  id              bigserial PRIMARY KEY,
  message_id      uuid NOT NULL UNIQUE,
  at              timestamptz NOT NULL,
  level           text NOT NULL CHECK (level IN ('debug','info','warn','error')),
  agent           text NOT NULL,
  instance        text,
  event           text NOT NULL,               -- short machine name: started, job.failed, llm.error
  message         text NOT NULL,
  conversation_id text,                        -- no foreign key: a log line may exist without a dialog
  job_id          text,
  data            jsonb
);
CREATE INDEX IF NOT EXISTS agent_log_by_time ON agent_log (at DESC);
CREATE INDEX IF NOT EXISTS agent_log_by_agent ON agent_log (agent, at DESC);
CREATE INDEX IF NOT EXISTS agent_log_by_conversation ON agent_log (conversation_id, at) WHERE conversation_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS agent_log_by_job ON agent_log (job_id, at) WHERE job_id IS NOT NULL;

-- COMPLETED DIALOGS (v0.7, migrations/0004_dialog_complete.sql; D30)
ALTER TABLE conversation ADD COLUMN IF NOT EXISTS completed_at timestamptz;  -- NULL = still open
ALTER TABLE conversation ADD COLUMN IF NOT EXISTS completed_by text;         -- person id that completed it
CREATE INDEX IF NOT EXISTS conversation_by_completed ON conversation (completed_at DESC) WHERE completed_at IS NOT NULL;

-- MESSAGING BOOKKEEPING (store only, section 4.5)
CREATE TABLE outbox (                      -- transactional outbox: written in the same
  id         bigserial PRIMARY KEY,        -- transaction as the change it announces
  topic      text  NOT NULL,
  key        text,
  message_id uuid  NOT NULL UNIQUE,
  payload    jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  sent_at    timestamptz                   -- NULL until the relay has published it
);
CREATE INDEX outbox_unsent ON outbox (id) WHERE sent_at IS NULL;

CREATE TABLE processed_message (           -- idempotency: a redelivered command has no 2nd effect
  message_id   uuid NOT NULL,
  consumer     text NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (message_id, consumer)
);

CREATE TABLE setting (                     -- runtime configuration (D9); LLM provider, model, budget
  key        text PRIMARY KEY,             -- e.g. llm.model, llm.daily_token_budget
  value      jsonb NOT NULL,               -- never holds secrets such as API keys
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by text
);

CREATE TABLE saved_view (
  id         bigserial PRIMARY KEY,
  slug       text UNIQUE NOT NULL,
  title      text NOT NULL,
  query      text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- Example queries
-- ---------------------------------------------------------------------------

-- All queries below run inside the store container only. web sends a query AST
-- on query.requests; store compiles it to parameterised SQL like this and
-- answers on query.replies (section 11.5).

-- Main map: decade 1490, filtered to art cohorts of entity 1042 and anything
-- located in Milan (id 77) or its children
WITH loc AS (
  SELECT id FROM location WHERE id = 77 OR parent_id = 77
)
SELECT c.id, c.title, cat.slug AS category, cat.colour, cat.glyph, c.significance,
       c.year_from, c.month_from, c.day_from, c.display_date,
       en.id AS entity_id, en.name AS entity_name,
       l.id  AS location_id,
       COALESCE(ln.name, l.name) AS location_name,    -- name valid at the time
       ST_AsGeoJSON(COALESCE(cl.geom_override, l.geom)) AS geom
FROM   cohort_decade d
JOIN   cohort c            ON c.id = d.cohort_id AND c.status = 'published'
JOIN   category cat        ON cat.id = c.category_id
JOIN   cohort_location cl  ON cl.id = d.cohort_location_id
JOIN   location l          ON l.id = cl.location_id
LEFT   JOIN location_name ln
       ON ln.location_id = l.id
      AND c.year_from BETWEEN COALESCE(ln.valid_from_year, -100000)
                          AND COALESCE(ln.valid_to_year,   100000)
JOIN   cohort_entity ce    ON ce.cohort_id = c.id
JOIN   entity en           ON en.id = ce.entity_id
WHERE  d.decade = 1490
  AND  cat.slug = ANY ($1::text[])                    -- cat=art
  AND  ce.entity_id = ANY ($2::bigint[])              -- entity=1042
  AND  cl.location_id IN (SELECT id FROM loc)         -- loc=77+children
ORDER  BY c.significance DESC
LIMIT  300;

-- Density strip for the same query: cohorts per time bucket
-- (the web container scales wide prehistoric buckets to "per 10 years" when drawing)
SELECT d.decade, count(DISTINCT d.cohort_id)
FROM   cohort_decade d
JOIN   cohort c ON c.id = d.cohort_id AND c.status = 'published'
JOIN   cohort_entity ce ON ce.cohort_id = c.id AND ce.entity_id = ANY ($1)
GROUP  BY d.decade ORDER BY d.decade;

-- Facet: categories under the current selection (active categories only)
SELECT cat.slug, cat.name, cat.colour, count(*)
FROM   cohort c JOIN category cat ON cat.id = c.category_id AND cat.is_active
WHERE  c.status = 'published' AND c.year_from <= $2 AND c.year_to >= $1
GROUP  BY cat.id ORDER BY 4 DESC;

-- Command handling in store: idempotent write + outbox, one transaction
--   BEGIN;
--   INSERT INTO processed_message (message_id, consumer) VALUES ($1, 'store.commands')
--     ON CONFLICT DO NOTHING;            -- 0 rows inserted => duplicate, skip the rest
--   ... INSERT/UPDATE cohort, entity, ... ;
--   INSERT INTO outbox (topic, key, message_id, payload)
--     VALUES ('cohort.published', $cohort_id, gen_random_uuid(), $payload);
--   COMMIT;                              -- then the Kafka offset is committed

-- Outbox relay in store (publishes, then marks sent)
SELECT id, topic, key, message_id, payload FROM outbox
WHERE  sent_at IS NULL ORDER BY id LIMIT 100;
-- after Kafka acknowledges: UPDATE outbox SET sent_at = now() WHERE id = ANY($1);
