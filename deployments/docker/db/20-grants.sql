-- Roles from spec db#access / db-companion#readonly (D23).
--   store_rw     : DML on the schema, no DDL (the running store)
--   companion_ro : SELECT only, read-only sessions, timeouts (the db-companion)

REVOKE ALL ON DATABASE chronomap FROM PUBLIC;
GRANT CONNECT ON DATABASE chronomap TO store_rw, companion_ro;
GRANT USAGE   ON SCHEMA public      TO store_rw, companion_ro;

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES    IN SCHEMA public TO store_rw;
GRANT USAGE, SELECT                  ON ALL SEQUENCES IN SCHEMA public TO store_rw;
GRANT SELECT                         ON ALL TABLES    IN SCHEMA public TO companion_ro;

-- Tables created by later migrations (run as chronomap) get the same grants.
ALTER DEFAULT PRIVILEGES FOR ROLE chronomap IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO store_rw;
ALTER DEFAULT PRIVILEGES FOR ROLE chronomap IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO store_rw;
ALTER DEFAULT PRIVILEGES FOR ROLE chronomap IN SCHEMA public
  GRANT SELECT ON TABLES TO companion_ro;

ALTER ROLE companion_ro SET default_transaction_read_only = on;
ALTER ROLE companion_ro SET statement_timeout = '30s';
ALTER ROLE companion_ro SET idle_in_transaction_session_timeout = '60s';
ALTER ROLE companion_ro CONNECTION LIMIT 5;
