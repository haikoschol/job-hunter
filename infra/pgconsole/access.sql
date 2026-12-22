DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'job_hunter_pgconsole') THEN
    CREATE ROLE job_hunter_pgconsole LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE
      NOREPLICATION NOBYPASSRLS NOINHERIT CONNECTION LIMIT 8 PASSWORD NULL;
  END IF;
  IF EXISTS (
    SELECT FROM pg_roles WHERE rolname = 'job_hunter_pgconsole'
      AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
  ) OR EXISTS (
    SELECT FROM pg_auth_members WHERE member = 'job_hunter_pgconsole'::regrole
  ) OR EXISTS (
    SELECT FROM pg_database WHERE datdba = 'job_hunter_pgconsole'::regrole
  ) OR EXISTS (
    SELECT FROM pg_class WHERE relowner = 'job_hunter_pgconsole'::regrole
  ) OR EXISTS (
    SELECT FROM pg_namespace WHERE nspowner = 'job_hunter_pgconsole'::regrole
  ) THEN
    RAISE EXCEPTION 'Refusing unexpectedly privileged pgconsole role';
  END IF;
END $$;

ALTER ROLE job_hunter_pgconsole SET statement_timeout = '30s';
ALTER ROLE job_hunter_pgconsole SET lock_timeout = '5s';
ALTER ROLE job_hunter_pgconsole SET default_transaction_read_only = on;
REVOKE ALL ON DATABASE job_hunter FROM job_hunter_pgconsole;
GRANT CONNECT ON DATABASE job_hunter TO job_hunter_pgconsole;

-- For read-write access, add INSERT, UPDATE, DELETE to both table grants,
-- USAGE to both sequence grants, and set default_transaction_read_only to off.
DO $$
DECLARE
  schema_name text;
BEGIN
  FOR schema_name IN
    SELECT nspname FROM pg_namespace
    WHERE nspname !~ '^pg_' AND nspname <> 'information_schema'
  LOOP
    EXECUTE format('REVOKE CREATE ON SCHEMA %I FROM job_hunter_pgconsole', schema_name);
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO job_hunter_pgconsole', schema_name);
    EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA %I FROM job_hunter_pgconsole', schema_name);
    EXECUTE format('REVOKE ALL ON ALL SEQUENCES IN SCHEMA %I FROM job_hunter_pgconsole', schema_name);
    EXECUTE format('GRANT SELECT ON ALL TABLES IN SCHEMA %I TO job_hunter_pgconsole', schema_name);
    EXECUTE format('GRANT SELECT ON ALL SEQUENCES IN SCHEMA %I TO job_hunter_pgconsole', schema_name);
  END LOOP;
END $$;

-- Global defaults here apply only inside job_hunter, for the actual migration role.
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role"
  GRANT USAGE ON SCHEMAS TO job_hunter_pgconsole;
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role"
  REVOKE ALL ON TABLES FROM job_hunter_pgconsole;
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role"
  REVOKE ALL ON SEQUENCES FROM job_hunter_pgconsole;
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role"
  GRANT SELECT ON TABLES TO job_hunter_pgconsole;
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role"
  GRANT SELECT ON SEQUENCES TO job_hunter_pgconsole;
