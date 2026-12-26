-- 0003_conversations (v0.6): the dialog between people and agents, and the agents' log.
-- Written by the store only, from the Kafka topics chat.messages and agent.log. Kafka is the
-- log; these tables are its queryable copy. message_id is the envelope id of the Kafka message
-- and makes every write idempotent (a redelivered message is a no-op).
-- Idempotent: safe to run again. A fresh database gets it as an init script after 0002; an
-- existing one needs it once (make db-migrate in deployments/docker).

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
