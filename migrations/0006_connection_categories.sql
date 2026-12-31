-- 0006_connection_categories (v0.7): the connection categories "response" and "following".
-- A connection links two cohorts and has a category. The starter set had cause, consequence,
-- influence, parallel and continuation; a response (one cohort answers another) and a following
-- (one cohort comes after another in the same line) are added. More categories can be added in
-- the Agents tab. The connection builder agent reads name and description of each category in
-- its prompt.
-- Written by the store only. Idempotent: safe to run again. A fresh database gets it as an init
-- script AFTER the mock data (32-, the mock data inserts categories with fixed ids 1-5); an
-- existing one needs it once (make db-migrate in deployments/docker or deployments/k8s).

INSERT INTO connection_category (slug, name, description, is_directed, colour, sort_order) VALUES
  ('response',  'Response',  'The to-cohort is a reaction to the from-cohort: an answer, a reply, a counter-move or a protest.', true, '#17a2a2', 6),
  ('following', 'Following', 'The to-cohort follows the from-cohort: a successor, a disciple, an imitation or a later step on the same path.', true, '#8d6e63', 7)
ON CONFLICT (slug) DO NOTHING;
