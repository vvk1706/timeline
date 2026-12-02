-- MOCK DATA, part 2: sources, cohorts, connections, job projections, bookkeeping.
-- Depends on 30-mock-data.sql (dictionaries). See the header there.

BEGIN;

-- ---------------------------------------------------------------------------
-- SOURCES
-- ---------------------------------------------------------------------------
INSERT INTO raw_document (id, url, http_status, content_type, body, content_hash)
SELECT encode(sha256(convert_to(b, 'UTF8')), 'hex'), u, 200, 'text/plain', b,
       encode(sha256(convert_to(b, 'UTF8')), 'hex')
FROM (VALUES
  ('https://en.wikipedia.org/wiki/Leonardo_da_Vinci',
   'Leonardo da Vinci (1452-1519) was an Italian polymath of the High Renaissance. The Last Supper was painted in Milan between about 1495 and 1498.'),
  ('https://en.wikipedia.org/wiki/Gutenberg_Bible',
   'The Gutenberg Bible is an early printed edition of the Latin Vulgate, produced in Mainz in the 1450s using movable type.')
) AS t(u, b);

INSERT INTO source (id, url, title, publisher, license, retrieved_at, raw_document_id) VALUES
 (1,  'https://en.wikipedia.org/wiki/Leonardo_da_Vinci',          'Leonardo da Vinci',               'Wikipedia', 'CC BY-SA 4.0', now(), encode(sha256(convert_to('Leonardo da Vinci (1452-1519) was an Italian polymath of the High Renaissance. The Last Supper was painted in Milan between about 1495 and 1498.', 'UTF8')), 'hex')),
 (2,  'https://www.wikidata.org/wiki/Q762',                       'Leonardo da Vinci (Q762)',        'Wikidata',  'CC0',          now(), NULL),
 (3,  'https://en.wikipedia.org/wiki/Julius_Caesar',              'Julius Caesar',                   'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (4,  'https://en.wikipedia.org/wiki/Edict_of_Milan',             'Edict of Milan',                  'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (5,  'https://en.wikipedia.org/wiki/Hagia_Sophia',               'Hagia Sophia',                    'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (6,  'https://en.wikipedia.org/wiki/Fall_of_Constantinople',     'Fall of Constantinople',          'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (7,  'https://en.wikipedia.org/wiki/Gutenberg_Bible',            'Gutenberg Bible',                 'Wikipedia', 'CC BY-SA 4.0', now(), encode(sha256(convert_to('The Gutenberg Bible is an early printed edition of the Latin Vulgate, produced in Mainz in the 1450s using movable type.', 'UTF8')), 'hex')),
 (8,  'https://en.wikipedia.org/wiki/Ninety-five_Theses',         'Ninety-five Theses',              'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (9,  'https://en.wikipedia.org/wiki/Alexander_the_Great',        'Alexander the Great',             'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (10, 'https://en.wikipedia.org/wiki/Charlemagne',                'Charlemagne',                     'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (11, 'https://en.wikipedia.org/wiki/Battle_of_Waterloo',         'Battle of Waterloo',              'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (12, 'https://en.wikipedia.org/wiki/Philosophi%C3%A6_Naturalis_Principia_Mathematica', 'Principia', 'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (13, 'https://en.wikipedia.org/wiki/On_the_Origin_of_Species',   'On the Origin of Species',        'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (14, 'https://en.wikipedia.org/wiki/Apollo_11',                  'Apollo 11',                       'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (15, 'https://home.cern/science/computing/birth-web',            'The birth of the Web',            'CERN',      'CERN terms of use', now(), NULL),
 (16, 'https://en.wikipedia.org/wiki/Lascaux',                    'Lascaux',                         'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (17, 'https://en.wikipedia.org/wiki/Fall_of_the_Western_Roman_Empire', 'Fall of the Western Roman Empire', 'Wikipedia', 'CC BY-SA 4.0', now(), NULL),
 (18, 'https://en.wikipedia.org/wiki/House_of_Medici',            'House of Medici',                 'Wikipedia', 'CC BY-SA 4.0', now(), NULL);

-- ---------------------------------------------------------------------------
-- DICTIONARY RELATIONS (D8) and territorial control
-- ---------------------------------------------------------------------------
INSERT INTO entity_relation (from_entity_id, relation, to_entity_id, from_year, to_year, status, source_id) VALUES
 (3,  'successor_of', 2,  -27,  -27, 'verified', NULL),
 (4,  'split_from',   3,  395,  395, 'verified', 17),
 (5,  'split_from',   3,  395,  395, 'verified', 5),
 (12, 'successor_of', 5, 1453, 1453, 'disputed', 6),
 (6,  'successor_of', 4,  476, 1861, 'disputed', NULL),
 (7,  'successor_of', 6, 1946, 1946, 'verified', NULL),
 (11, 'ruler_of',     12, 1444, 1481, 'verified', 6);

INSERT INTO location_control (location_id, entity_id, from_year, to_year) VALUES
 (2,  2,  -509,  -27),
 (2,  3,   -27,  476),
 (3,  5,   330, 1453),
 (3,  12, 1453, 1922),
 (11, 4,   402,  476);

-- ---------------------------------------------------------------------------
-- COHORTS (month/day only from 3000 BCE on; decade_from/to are generated)
-- ---------------------------------------------------------------------------
INSERT INTO cohort (id, title, summary, category_id, tags, year_from, year_to, month_from, day_from, month_to, day_to,
                    calendar, calendar_inferred, precision_from, precision_to, display_date, significance, confidence, status, generated)
SELECT v.id, v.title, v.summary, (SELECT id FROM category WHERE slug = v.cat), v.tags,
       v.yf, v.yt, v.mf, v.df, v.mt, v.dt, v.cal, v.cal_inf, v.pf::precision_t, v.pt::precision_t, v.disp, v.sig, v.conf, v.st::cohort_status, v.gen
FROM (VALUES
 (1,  'The Last Supper painted',                  'Leonardo da Vinci paints the mural of the Last Supper on the refectory wall of Santa Maria delle Grazie in Milan, commissioned by Ludovico Sforza.',
      'art',         ARRAY['renaissance','mural'],           1495, 1498, NULL, NULL, NULL, NULL, 'julian',    true,  'year', 'year', 'c. 1495-1498',      80, 0.93, 'published', false),
 (2,  'Assassination of Julius Caesar',           'Julius Caesar is stabbed to death by a group of senators in the Theatre of Pompey on the Ides of March.',
      'politics',    ARRAY['roman republic'],                 -44,  -44, 3, 15, 3, 15,      'julian',    true,  'day',  'day',  '15 March 44 BCE',   85, 0.97, 'published', false),
 (3,  'Edict of Milan',                           'Constantine and Licinius agree to treat Christians benevolently in the Roman Empire.',
      'religion',    ARRAY['christianity','toleration'],      313,  313, 2, NULL, 6, NULL,  'julian',    true,  'month','month','February-June 313',  65, 0.90, 'published', false),
 (4,  'Hagia Sophia completed',                   'Justinian I inaugurates the great church of Constantinople, the largest cathedral for almost a thousand years.',
      'art',         ARRAY['byzantine','architecture'],       537,  537, 12, 27, 12, 27,    'julian',    true,  'day',  'day',  '27 December 537',   65, 0.92, 'published', false),
 (5,  'Fall of Constantinople',                   'Mehmed II takes Constantinople after a siege of 53 days; the Byzantine Empire ends.',
      'war',         ARRAY['siege','ottoman'],               1453, 1453, 5, 29, 5, 29,      'julian',    true,  'day',  'day',  '29 May 1453',       85, 0.98, 'published', false),
 (6,  'Gutenberg prints the Bible',               'Johannes Gutenberg completes the first major book printed in Europe with movable metal type.',
      'technology',  ARRAY['printing'],                      1454, 1455, NULL, NULL, NULL, NULL, 'julian',  true,  'year', 'year', 'c. 1454-1455',      90, 0.88, 'published', false),
 (7,  'Luther''s Ninety-five Theses',             'Martin Luther publishes his disputation on indulgences; the Reformation begins.',
      'religion',    ARRAY['reformation'],                   1517, 1517, 10, 31, 10, 31,    'julian',    true,  'day',  'day',  '31 October 1517',   80, 0.90, 'published', false),
 (8,  'Conquests of Alexander the Great',         'Alexander leads the Macedonian army from Pella to Babylon and India, and builds an empire from Greece to the Indus.',
      'war',         ARRAY['macedon','persia'],              -334, -323, NULL, NULL, NULL, NULL, 'julian',  true,  'year', 'year', '334-323 BCE',       90, 0.95, 'published', false),
 (9,  'Coronation of Charlemagne',                'Pope Leo III crowns Charlemagne emperor in Saint Peter''s Basilica on Christmas Day.',
      'politics',    ARRAY['carolingian'],                    800,  800, 12, 25, 12, 25,    'julian',    true,  'day',  'day',  '25 December 800',   80, 0.95, 'published', false),
 (10, 'Battle of Waterloo',                       'The Anglo-allied and Prussian armies defeat Napoleon, ending the Hundred Days.',
      'war',         ARRAY['napoleonic wars'],               1815, 1815, 6, 18, 6, 18,      'gregorian', false, 'day',  'day',  '18 June 1815',      75, 0.99, 'published', false),
 (11, 'Newton publishes the Principia',           'Isaac Newton publishes the Philosophiae Naturalis Principia Mathematica with the laws of motion and universal gravitation.',
      'science',     ARRAY['physics'],                       1687, 1687, 7, 5, 7, 5,        'julian',    false, 'day',  'day',  '5 July 1687 (O.S.)',90, 0.95, 'published', false),
 (12, 'Darwin publishes On the Origin of Species','Charles Darwin presents the theory of evolution by natural selection.',
      'science',     ARRAY['biology','evolution'],           1859, 1859, 11, 24, 11, 24,    'gregorian', false, 'day',  'day',  '24 November 1859',  90, 0.97, 'published', false),
 (13, 'Apollo 11 lands on the Moon',              'Neil Armstrong and Buzz Aldrin land the lunar module in the Sea of Tranquility; the launch was from Cape Canaveral.',
      'exploration', ARRAY['space','nasa'],                  1969, 1969, 7, 20, 7, 20,      'gregorian', false, 'day',  'day',  '20 July 1969',      95, 0.99, 'published', false),
 (14, 'World Wide Web proposed',                  'Tim Berners-Lee proposes a hypertext information system at CERN.',
      'technology',  ARRAY['internet','hypertext'],          1989, 1989, 3, NULL, 3, NULL,  'gregorian', false, 'month','month','March 1989',        85, 0.90, 'published', false),
 (15, 'Cave paintings at Lascaux',                'Palaeolithic people paint more than six hundred animals on the walls of the Lascaux cave.',
      'art',         ARRAY['prehistory','cave art'],       -17000,-15000, NULL, NULL, NULL, NULL, 'gregorian', false, 'approximate', 'approximate', 'c. 17,000-15,000 BCE', 70, 0.70, 'published', false),
 (16, 'Fall of the Western Roman Empire',         'The last western emperor, Romulus Augustulus, is deposed by Odoacer at Ravenna.',
      'politics',    ARRAY['late antiquity'],                 476,  476, 9, 4, 9, 4,        'julian',    true,  'day',  'day',  '4 September 476',   85, 0.85, 'published', false),
 (17, 'Medici rule in Florence',                  'The Medici family dominates the politics and banking of Florence for sixty years.',
      'politics',    ARRAY['renaissance','banking'],         1434, 1494, NULL, NULL, NULL, NULL, 'julian',  true,  'year', 'year', '1434-1494',         60, 0.60, 'needs_review', true),
 (18, 'Last Supper painted (duplicate candidate)','An agent proposed this near-duplicate of cohort 1; review rejected it.',
      'art',         ARRAY['duplicate'],                     1495, 1495, NULL, NULL, NULL, NULL, 'julian',  true,  'year', 'year', '1495',              10, 0.30, 'rejected', true)
) AS v(id, title, summary, cat, tags, yf, yt, mf, df, mt, dt, cal, cal_inf, pf, pt, disp, sig, conf, st, gen);

INSERT INTO cohort_entity (cohort_id, entity_id, role, ordinal) VALUES
 (1, 1, 'author', 0), (1, 25, 'participant', 1),
 (2, 8, 'target', 0),
 (3, 9, 'actor', 0),
 (4, 10, 'actor', 0),
 (5, 11, 'actor', 0), (5, 5, 'target', 1),
 (6, 14, 'author', 0),
 (7, 15, 'author', 0),
 (8, 13, 'actor', 0),
 (9, 22, 'target', 0),
 (10, 18, 'target', 0),
 (11, 16, 'author', 0),
 (12, 17, 'author', 0),
 (13, 19, 'actor', 0),
 (14, 20, 'author', 0), (14, 21, 'participant', 1),
 (15, 23, 'actor', 0),
 (16, 4, 'target', 0),
 (17, 24, 'ruler', 0),
 (18, 1, 'author', 0);

INSERT INTO cohort_location (cohort_id, location_id, role, ordinal) VALUES
 (1, 1, 'where', 0), (2, 2, 'where', 0), (3, 1, 'where', 0), (4, 3, 'where', 0), (5, 3, 'where', 0),
 (6, 5, 'where', 0), (7, 6, 'where', 0),
 (8, 16, 'from', 0), (8, 8, 'to', 1),
 (9, 2, 'where', 0), (10, 12, 'where', 0), (11, 7, 'where', 0), (12, 7, 'where', 0),
 (13, 17, 'where', 0), (13, 9, 'from', 1),
 (14, 10, 'where', 0), (15, 18, 'where', 0), (16, 11, 'where', 0), (17, 19, 'where', 0), (18, 1, 'where', 0);

-- A route that is not a dictionary object (spec: cohort may add its own geometry)
UPDATE cohort_location SET geom_override =
  ST_SetSRID(ST_GeomFromText('LINESTRING(22.5233 40.7617, 26.0 40.4, 29.0 41.0, 35.0 36.0, 44.4209 32.5364)'), 4326)
WHERE cohort_id = 8 AND role = 'to';

-- Time buckets in which a cohort is visible: one row per bucket and location
INSERT INTO cohort_decade (decade, cohort_id, cohort_location_id)
SELECT DISTINCT time_bucket(y), cl.cohort_id, cl.id
FROM cohort c
JOIN cohort_location cl ON cl.cohort_id = c.id
CROSS JOIN LATERAL generate_series(c.year_from, c.year_to) AS y;

INSERT INTO cohort_source (cohort_id, source_id, quote) VALUES
 (1, 1, 'The Last Supper was painted in Milan between about 1495 and 1498.'),
 (1, 2, NULL),
 (2, 3, 'Caesar was assassinated by a group of rebellious senators on the Ides of March.'),
 (3, 4, NULL), (4, 5, NULL), (5, 6, NULL), (6, 7, 'Produced in Mainz in the 1450s using movable type.'),
 (7, 8, NULL), (8, 9, NULL), (9, 10, NULL), (10, 11, NULL), (11, 12, NULL), (12, 13, NULL),
 (13, 14, NULL), (14, 15, NULL), (15, 16, NULL), (16, 17, NULL), (17, 18, NULL), (18, 1, NULL);

-- ---------------------------------------------------------------------------
-- CONNECTIONS (D25). The category list is illustrative (Q19); starter set for the mock only.
-- ---------------------------------------------------------------------------
INSERT INTO connection_category (id, slug, name, description, is_directed, colour, sort_order) VALUES
 (1, 'cause',        'Cause',        'The from-cohort is a reason the to-cohort happened.',                 true,  '#d62728', 1),
 (2, 'consequence',  'Consequence',  'The to-cohort follows from the from-cohort.',                         true,  '#ff7f0e', 2),
 (3, 'influence',    'Influence',    'The from-cohort shaped ideas or work in the to-cohort.',              true,  '#1f77b4', 3),
 (4, 'parallel',     'Parallel',     'Two cohorts that belong together or happened side by side.',          false, '#2ca02c', 4),
 (5, 'continuation', 'Continuation', 'The to-cohort continues what the from-cohort started.',               true,  '#7e57c2', 5);

INSERT INTO connection (id, from_cohort_id, to_cohort_id, direction, category_id, description, effect, effect_reverse, status, confidence, generated, created_by_job) VALUES
 (1, 5, 6,  'forward', 1,
     'After Constantinople fell in 1453, Greek scholars and manuscripts moved to Italy and western Europe, increasing demand for books.',
     'Raised the demand for texts and so helped printing with movable type spread quickly.',
     NULL, 'published', 0.55, false, NULL),
 (2, 6, 7,  'forward', 2,
     'Printing made it possible to spread Luther''s writings across the German lands within weeks.',
     'The Theses and the pamphlets that followed reached a mass audience, which turned a local dispute into the Reformation.',
     NULL, 'published', 0.80, false, NULL),
 (3, 3, 4,  'forward', 3,
     'Constantine''s refounding of the city and his patronage of Christian building set the tradition that Justinian continued.',
     'Created the Christian imperial capital in which Hagia Sophia was later built.',
     NULL, 'needs_review', 0.45, true, 'job-mock-0001'),
 (4, 16, 5, 'forward', 5,
     'The Eastern half of the Roman Empire survived the fall of the West and ended with the fall of Constantinople.',
     'The line of Roman emperors continued in the East for almost a thousand years more.',
     NULL, 'published', 0.70, false, NULL),
 (5, 11, 12,'both', 4,
     'Both works changed how natural phenomena are explained: by mathematical law and by natural selection.',
     'Newton''s work set the model of a law-governed nature that Darwin extended to living beings.',
     'Darwin''s theory challenged the idea of a fixed order of nature that Newton''s physics had made popular.',
     'published', 0.40, true, 'job-mock-0001'),
 (6, 2, 16, 'forward', 1,
     'The end of the Republic after Caesar''s death led to the Principate, whose western half ended in 476.',
     'Started the chain of civil wars from which the imperial system arose.',
     NULL, 'needs_review', 0.35, true, 'job-mock-0002');

INSERT INTO connection_source (connection_id, source_id, quote) VALUES
 (1, 6, NULL), (2, 7, NULL), (2, 8, NULL), (4, 17, NULL);

-- ---------------------------------------------------------------------------
-- JOB PROJECTIONS, agent status, bookkeeping
-- ---------------------------------------------------------------------------
INSERT INTO job (id, type, params, origin, requested_by, status, progress, last_error, created_at, started_at, finished_at) VALUES
 ('job-mock-0001', 'build_connections', '{"scope":"published"}',                                'scheduled', NULL,    'done',    100, NULL,
     now() - interval '3 hours', now() - interval '3 hours', now() - interval '2 hours 50 minutes'),
 ('job-mock-0002', 'research_entity',   '{"name":"Julius Caesar"}',                             'manual',    'local', 'done',    100, NULL,
     now() - interval '2 hours', now() - interval '2 hours', now() - interval '1 hour 55 minutes'),
 ('job-mock-0003', 'fetch_url',         '{"url":"https://en.wikipedia.org/wiki/Lascaux"}',      'follow_up', NULL,    'failed',   40, 'HTTP 503 from upstream',
     now() - interval '1 hour', now() - interval '1 hour', now() - interval '55 minutes'),
 ('job-mock-0004', 'research_decade',   '{"decade":1490}',                                      'manual',    'local', 'running',  60, NULL,
     now() - interval '10 minutes', now() - interval '9 minutes', NULL);
UPDATE job SET parent_job_id = 'job-mock-0002' WHERE id = 'job-mock-0003';

INSERT INTO job_event (job_id, message_id, at, level, step, message, data) VALUES
 ('job-mock-0001', '00000000-0000-4000-8000-000000000001', now() - interval '3 hours',                 'info',  'start',   'Connection builder started over published cohorts', NULL),
 ('job-mock-0001', '00000000-0000-4000-8000-000000000002', now() - interval '2 hours 55 minutes',      'info',  'propose', 'Proposed 3 candidate connections',                  '{"candidates":3}'),
 ('job-mock-0001', '00000000-0000-4000-8000-000000000003', now() - interval '2 hours 50 minutes',      'info',  'done',    'Finished',                                          NULL),
 ('job-mock-0003', '00000000-0000-4000-8000-000000000004', now() - interval '1 hour',                  'info',  'fetch',   'Fetching https://en.wikipedia.org/wiki/Lascaux',    NULL),
 ('job-mock-0003', '00000000-0000-4000-8000-000000000005', now() - interval '55 minutes',              'error', 'fetch',   'HTTP 503 from upstream, retry later',               '{"status":503}'),
 ('job-mock-0004', '00000000-0000-4000-8000-000000000006', now() - interval '9 minutes',               'info',  'start',   'Researching decade 1490',                           NULL);

INSERT INTO job_result (job_id, kind, ref_id, action, note, decision) VALUES
 ('job-mock-0001', 'connection', 3, 'created', 'Candidate: Constantine to Justinian, influence.', NULL),
 ('job-mock-0001', 'connection', 5, 'created', 'Candidate: Newton and Darwin, parallel.',          'approved'),
 ('job-mock-0002', 'entity',     8, 'matched', 'Matched by Wikidata id Q1048.',                    'approved'),
 ('job-mock-0002', 'cohort',     2, 'created', NULL,                                               'approved'),
 ('job-mock-0002', 'connection', 6, 'created', 'Candidate: end of the Republic to the fall of the West.', NULL),
 ('job-mock-0002', 'cohort',    18, 'rejected','Near-duplicate of cohort 1.',                      'rejected');

INSERT INTO agent_status (agent_id, agent_type, last_seen, current_job_id, stats) VALUES
 ('agent-mock-1', 'researcher', now(),                       'job-mock-0004', '{"jobs_done":2,"tokens":18400}'),
 ('agent-mock-2', 'connection-builder', now() - interval '3 minutes', NULL,   '{"jobs_done":1,"tokens":9100}');

INSERT INTO outbox (topic, key, message_id, payload, created_at, sent_at) VALUES
 ('cohort.published', '1', '10000000-0000-4000-8000-000000000001', '{"cohort_id":1}', now() - interval '2 hours', now() - interval '2 hours'),
 ('cohort.published', '2', '10000000-0000-4000-8000-000000000002', '{"cohort_id":2}', now() - interval '2 hours', now() - interval '2 hours'),
 ('cohort.published', '5', '10000000-0000-4000-8000-000000000003', '{"cohort_id":5}', now() - interval '1 minute', NULL);

INSERT INTO processed_message (message_id, consumer) VALUES
 ('20000000-0000-4000-8000-000000000001', 'store.commands'),
 ('20000000-0000-4000-8000-000000000002', 'store.commands');

INSERT INTO authority_lookup (scheme, query, result) VALUES
 ('wikidata', 'leonardo da vinci|person|1452', '[{"id":"Q762","score":0.99}]'),
 ('geonames', 'milan|city',                    '[{"id":3173435,"score":0.98}]');

INSERT INTO setting (key, value, updated_by) VALUES
 ('llm.provider',           '"openai-compatible"', 'mock'),
 ('llm.model',              '"mock-model"',         'mock'),
 ('llm.daily_token_budget', '2000000',              'mock'),
 ('agents.scheduler',       'false',                'mock');

INSERT INTO saved_view (slug, title, query) VALUES
 ('renaissance-art', 'Renaissance art', 'cat=art&from=1400&to=1600'),
 ('byzantium-end',   'End of Byzantium', 'ent=Mehmed+II&from=1400&to=1500');

-- Explicit ids were used above: move every sequence past the highest id.
SELECT setval(pg_get_serial_sequence('location',            'id'), (SELECT max(id) FROM location));
SELECT setval(pg_get_serial_sequence('entity',              'id'), (SELECT max(id) FROM entity));
SELECT setval(pg_get_serial_sequence('source',              'id'), (SELECT max(id) FROM source));
SELECT setval(pg_get_serial_sequence('cohort',              'id'), (SELECT max(id) FROM cohort));
SELECT setval(pg_get_serial_sequence('connection_category', 'id'), (SELECT max(id) FROM connection_category));
SELECT setval(pg_get_serial_sequence('connection',          'id'), (SELECT max(id) FROM connection));

COMMIT;
