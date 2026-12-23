-- Database roles for Alur v2. Run once per database as a superuser or the database owner,
-- BEFORE the first "alur migrate", with the passwords supplied from the secret store:
--
--   psql "$ADMIN_URL" -v migrator_password="'...'" -v app_password="'...'" -v worker_password="'...'" \
--        -v dbname=alur -f deploy/db-roles.sql
--
-- migrator  owns the schema and runs migrations (MIGRATION_DATABASE_URL). Not used by the running app.
-- alur_app    runtime for "alur server": data changes only, no DDL.
-- alur_worker runtime for "alur worker": the same rights; a separate role so its access can be tightened
--             and audited on its own.
-- Backups use their own read-only role (see backup/README.md), not these.

CREATE ROLE alur_migrator LOGIN PASSWORD :migrator_password NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE ROLE alur_app      LOGIN PASSWORD :app_password      NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE ROLE alur_worker   LOGIN PASSWORD :worker_password   NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;

REVOKE ALL ON DATABASE :"dbname" FROM PUBLIC;
GRANT CONNECT ON DATABASE :"dbname" TO alur_migrator, alur_app, alur_worker;
GRANT CREATE ON DATABASE :"dbname" TO alur_migrator;  -- extensions and schemas in migrations

-- The migrator owns everything in public; nobody else may create objects there.
ALTER SCHEMA public OWNER TO alur_migrator;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO alur_app, alur_worker;

-- Objects the migrator creates from now on (tables, sequences, River's tables) are usable
-- by the runtime roles without a grant step after each migration.
ALTER DEFAULT PRIVILEGES FOR ROLE alur_migrator IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO alur_app, alur_worker;
ALTER DEFAULT PRIVILEGES FOR ROLE alur_migrator IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO alur_app, alur_worker;
ALTER DEFAULT PRIVILEGES FOR ROLE alur_migrator IN SCHEMA public
    GRANT EXECUTE ON FUNCTIONS TO alur_app, alur_worker;
