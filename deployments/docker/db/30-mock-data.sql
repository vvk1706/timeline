-- MOCK DATA for local development of db, db-companion and (later) store.
-- Not part of the schema and not a migration: spec D7 says a real installation starts with
-- empty dictionaries. Remove this file from the init directory (or `make db-reset`) for that.
-- Ids are explicit so that the rows can reference each other; sequences are reset at the end.
-- Authority ids are real where the author was sure, otherwise left NULL. Texts are short mocks.

BEGIN;

-- ---------------------------------------------------------------------------
-- LOCATIONS (dictionary 2)
-- ---------------------------------------------------------------------------
INSERT INTO location (id, kind, name, geom, geom_type, precision, geonames_id, pleiades_id, significance, status) VALUES
 (1,  'city',         'Milan',       ST_SetSRID(ST_MakePoint(  9.1900, 45.4642), 4326), 'point', 'exact',       3173435, NULL,     80, 'verified'),
 (2,  'city',         'Rome',        ST_SetSRID(ST_MakePoint( 12.4964, 41.9028), 4326), 'point', 'exact',       3169070, NULL,     95, 'verified'),
 (3,  'city',         'Istanbul',    ST_SetSRID(ST_MakePoint( 28.9784, 41.0082), 4326), 'point', 'exact',        745044, NULL,     95, 'verified'),
 (4,  'country_area', 'Italy',       ST_GeomFromText('POLYGON((6.6 44.0,7.5 45.9,10.5 46.9,13.7 46.5,13.8 45.6,12.3 44.9,13.6 43.5,16.0 41.9,18.5 40.2,16.5 38.0,15.7 38.0,15.6 40.0,12.0 41.8,10.2 43.9,8.0 43.8,6.6 44.0))', 4326),
                                                                                       'polygon', 'area',      3175395, NULL,     85, 'verified'),
 (5,  'city',         'Mainz',       ST_SetSRID(ST_MakePoint(  8.2711, 50.0000), 4326), 'point', 'exact',       2874225, NULL,     50, 'auto'),
 (6,  'city',         'Wittenberg',  ST_SetSRID(ST_MakePoint( 12.6483, 51.8667), 4326), 'point', 'exact',       NULL,    NULL,     55, 'auto'),
 (7,  'city',         'London',      ST_SetSRID(ST_MakePoint( -0.1276, 51.5072), 4326), 'point', 'exact',       2643743, NULL,     90, 'verified'),
 (8,  'site',         'Babylon',     ST_SetSRID(ST_MakePoint( 44.4209, 32.5364), 4326), 'point', 'approximate', NULL,    '893951',  75, 'verified'),
 (9,  'site',         'Cape Canaveral', ST_SetSRID(ST_MakePoint(-80.6040, 28.3922), 4326), 'point', 'exact',     NULL,    NULL,     60, 'auto'),
 (10, 'city',         'Geneva',      ST_SetSRID(ST_MakePoint(  6.1432, 46.2044), 4326), 'point', 'exact',       2660646, NULL,     70, 'verified'),
 (11, 'city',         'Ravenna',     ST_SetSRID(ST_MakePoint( 12.2035, 44.4184), 4326), 'point', 'exact',       NULL,    NULL,     55, 'auto'),
 (12, 'site',         'Waterloo',    ST_SetSRID(ST_MakePoint(  4.3985, 50.6800), 4326), 'point', 'approximate', NULL,    NULL,     55, 'auto'),
 (13, 'city',         'Vinci',       ST_SetSRID(ST_MakePoint( 10.9264, 43.7872), 4326), 'point', 'exact',       NULL,    NULL,     30, 'auto'),
 (14, 'sea',          'Mediterranean Sea',
                                     ST_GeomFromText('POLYGON((-5.6 36.0,36.0 36.0,36.0 31.0,10.0 31.0,-5.6 35.5,-5.6 36.0))', 4326),
                                                                                       'polygon', 'area',      NULL,    NULL,     90, 'auto'),
 (15, 'region',       'Lombardy',    ST_SetSRID(ST_MakeEnvelope(8.5, 44.7, 11.4, 46.6), 4326), 'polygon', 'area', NULL,  NULL,     60, 'auto'),
 (16, 'site',         'Pella',       ST_SetSRID(ST_MakePoint( 22.5233, 40.7617), 4326), 'point', 'approximate', NULL,    NULL,     40, 'auto'),
 (17, 'site',         'Moon (Sea of Tranquility)',
                                     ST_SetSRID(ST_MakePoint( 23.4730,  0.6740), 4326), 'point', 'exact',       NULL,    NULL,     80, 'auto'),
 (18, 'site',         'Lascaux',     ST_SetSRID(ST_MakePoint(  1.1706, 45.0536), 4326), 'point', 'exact',       NULL,    NULL,     65, 'auto'),
 (19, 'city',         'Florence',    ST_SetSRID(ST_MakePoint( 11.2558, 43.7696), 4326), 'point', 'exact',       3176959, NULL,     80, 'verified');

-- Hierarchy (parents are created lazily, up to country level; D7)
UPDATE location SET parent_id = 15 WHERE id = 1;     -- Milan   -> Lombardy
UPDATE location SET parent_id = 4  WHERE id IN (2, 11, 13, 15, 19);   -- Rome, Ravenna, Vinci, Lombardy, Florence -> Italy

-- Historical and multilingual names, with validity (D5)
INSERT INTO location_name (location_id, name, lang, valid_from_year, valid_to_year, is_primary) VALUES
 (3, 'Byzantium',      'en', -657,  329, false),
 (3, 'Constantinople', 'en',  330, 1929, false),
 (3, 'Istanbul',       'en', 1930, NULL, true),
 (3, 'Konstantinoupolis', 'el', 330, 1453, false),
 (3, 'İstanbul',       'tr', 1930, NULL, false),
 (1, 'Mediolanum',     'la', -222,  539, false),
 (1, 'Milano',         'it', NULL, NULL, true),
 (2, 'Roma',           'it', NULL, NULL, true),
 (7, 'Londinium',      'la',   47,  410, false),
 (10,'Genève',         'fr', NULL, NULL, true),
 (19,'Firenze',        'it', NULL, NULL, true),
 (8, 'Babili',         'akk', -1894, -539, false);

-- ---------------------------------------------------------------------------
-- ENTITIES (dictionary 1)
-- ---------------------------------------------------------------------------
INSERT INTO entity (id, kind, name, description, wikidata_id, start_year, start_month, start_day, end_year, end_month, end_day, home_location_id, significance, status) VALUES
 (1,  'person',       'Leonardo da Vinci', 'Italian polymath of the High Renaissance: painter, engineer, anatomist.', 'Q762',   1452, 4, 15, 1519, 5, 2, 13, 98, 'verified'),
 (2,  'country',      'Roman Republic',    'The Roman state between the end of the monarchy and the rise of the Principate.', 'Q17167', -509, NULL, NULL, -27, NULL, NULL, 2, 80, 'verified'),
 (3,  'empire',       'Roman Empire',      'The Roman state under emperors, from Augustus to the division of 395.', 'Q2277', -27, NULL, NULL, 395, NULL, NULL, 2, 92, 'verified'),
 (4,  'country',      'Western Roman Empire', 'Western half of the Roman Empire after the division of 395.', NULL, 395, NULL, NULL, 476, 9, 4, 11, 60, 'auto'),
 (5,  'empire',       'Byzantine Empire',  'Eastern Roman Empire with its capital at Constantinople.', 'Q12544', 395, NULL, NULL, 1453, 5, 29, 3, 85, 'verified'),
 (6,  'country',      'Kingdom of Italy',  'Unified Italian monarchy under the House of Savoy.', NULL, 1861, 3, 17, 1946, 6, 2, 2, 50, 'auto'),
 (7,  'country',      'Italy',             'The modern Italian Republic.', 'Q38', 1946, 6, 2, NULL, NULL, NULL, 2, 80, 'verified'),
 (8,  'person',       'Julius Caesar',     'Roman general and statesman; dictator until his assassination.', 'Q1048', -100, 7, 12, -44, 3, 15, 2, 95, 'verified'),
 (9,  'person',       'Constantine I',     'Roman emperor who legalised Christianity and refounded Byzantium as Constantinople.', 'Q8413', 272, 2, 27, 337, 5, 22, NULL, 85, 'verified'),
 (10, 'person',       'Justinian I',       'Byzantine emperor, builder of Hagia Sophia, codifier of Roman law.', NULL, 482, NULL, NULL, 565, 11, 14, NULL, 80, 'auto'),
 (11, 'person',       'Mehmed II',         'Ottoman sultan who conquered Constantinople.', NULL, 1432, 3, 30, 1481, 5, 3, NULL, 80, 'auto'),
 (12, 'empire',       'Ottoman Empire',    'Turkish empire spanning southeast Europe, western Asia and North Africa.', 'Q12560', 1299, NULL, NULL, 1922, 11, 1, 3, 88, 'verified'),
 (13, 'person',       'Alexander the Great', 'King of Macedon who created one of the largest empires of antiquity.', 'Q8409', -356, 7, 20, -323, 6, 10, 16, 95, 'verified'),
 (14, 'person',       'Johannes Gutenberg', 'German goldsmith, introducer of movable-type printing to Europe.', 'Q60', 1400, NULL, NULL, 1468, 2, 3, 5, 85, 'verified'),
 (15, 'person',       'Martin Luther',     'German theologian whose Theses started the Reformation.', 'Q9554', 1483, 11, 10, 1546, 2, 18, NULL, 88, 'verified'),
 (16, 'person',       'Isaac Newton',      'English mathematician and physicist.', 'Q935', 1643, 1, 4, 1727, 3, 31, NULL, 95, 'verified'),
 (17, 'person',       'Charles Darwin',    'English naturalist, author of the theory of evolution by natural selection.', 'Q1035', 1809, 2, 12, 1882, 4, 19, NULL, 93, 'verified'),
 (18, 'person',       'Napoleon Bonaparte','French general and emperor.', 'Q517', 1769, 8, 15, 1821, 5, 5, NULL, 95, 'verified'),
 (19, 'organisation', 'NASA',              'United States civil space agency.', 'Q23548', 1958, 7, 29, NULL, NULL, NULL, 9, 85, 'verified'),
 (20, 'person',       'Tim Berners-Lee',   'British computer scientist, inventor of the World Wide Web.', 'Q80', 1955, 6, 8, NULL, NULL, NULL, 7, 80, 'verified'),
 (21, 'organisation', 'CERN',              'European Organization for Nuclear Research.', 'Q42944', 1954, 9, 29, NULL, NULL, NULL, 10, 80, 'verified'),
 (22, 'person',       'Charlemagne',       'King of the Franks, crowned emperor in Rome in 800.', 'Q3044', 748, NULL, NULL, 814, 1, 28, NULL, 90, 'verified'),
 (23, 'people',       'Cro-Magnon people', 'Early modern humans of the European Upper Palaeolithic.', NULL, -40000, NULL, NULL, -10000, NULL, NULL, 18, 60, 'auto'),
 (24, 'dynasty',      'House of Medici',   'Florentine banking family and political dynasty.', NULL, 1434, NULL, NULL, 1737, 7, 9, 19, 75, 'auto'),
 (25, 'work',         'The Last Supper',   'Mural by Leonardo da Vinci in Santa Maria delle Grazie, Milan.', NULL, 1495, NULL, NULL, 1498, NULL, NULL, 1, 85, 'auto');

UPDATE entity SET wikipedia_url = 'https://en.wikipedia.org/wiki/Leonardo_da_Vinci' WHERE id = 1;
UPDATE entity SET wikipedia_url = 'https://en.wikipedia.org/wiki/Roman_Empire'      WHERE id = 3;

INSERT INTO entity_name (entity_id, name, lang, valid_from_year, valid_to_year, is_primary) VALUES
 (1,  'Leonardo di ser Piero da Vinci', 'it', NULL, NULL, false),
 (1,  'Леонардо да Винчи',        'ru', NULL, NULL, false),
 (3,  'Imperium Romanum',         'la', -27, 395, false),
 (5,  'Eastern Roman Empire',     'en', 395, 1453, false),
 (5,  'Byzantium',                'en', 395, 1453, false),
 (5,  'Basileia Rhomaion',        'el', 395, 1453, false),
 (7,  'Italia',                   'it', NULL, NULL, true),
 (8,  'Gaius Iulius Caesar',      'la', NULL, NULL, false),
 (9,  'Constantine the Great',    'en', NULL, NULL, false),
 (12, 'Osmanli Imparatorlugu',    'tr', 1299, 1922, false),
 (13, 'Alexander III of Macedon', 'en', NULL, NULL, false),
 (18, 'Napoleon I',               'en', 1804, 1821, false),
 (20, 'Sir Tim Berners-Lee',      'en', NULL, NULL, false),
 (21, 'Conseil Europeen pour la Recherche Nucleaire', 'fr', 1954, NULL, false);

INSERT INTO entity_ext_id (entity_id, scheme, value) VALUES
 (1,  'viaf', '24604287'),
 (16, 'gnd',  '118016245'),
 (1,  'gnd',  '118640445'),
 (16, 'viaf', '34456125');

COMMIT;
