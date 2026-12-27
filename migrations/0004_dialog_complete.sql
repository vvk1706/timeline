-- 0004_dialog_complete (v0.7): a person can complete a dialog on the Agents tab. The messages are
-- already stored (conversation_message, 0003); completing marks the conversation as finished and
-- web starts a new one. The Command Centre lists the completed dialogs for review.
-- Written by the store only, on the command conversation.complete.v1.
-- Idempotent: safe to run again. A fresh database gets it as an init script after 0003; an
-- existing one needs it once (make db-migrate in deployments/docker or deployments/k8s).

ALTER TABLE conversation ADD COLUMN IF NOT EXISTS completed_at timestamptz;  -- NULL = still open
ALTER TABLE conversation ADD COLUMN IF NOT EXISTS completed_by text;         -- person id that completed it

CREATE INDEX IF NOT EXISTS conversation_by_completed ON conversation (completed_at DESC) WHERE completed_at IS NOT NULL;
