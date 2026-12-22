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
    SELECT FROM pg_auth_members m JOIN pg_roles r ON m.member = r.oid
      WHERE r.rolname = 'job_hunter_pgconsole'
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
GRANT CONNECT ON DATABASE job_hunter TO job_hunter_pgconsole;
GRANT USAGE ON SCHEMA public TO job_hunter_pgconsole;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM job_hunter_pgconsole;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM job_hunter_pgconsole;

-- New tables need a deliberate access decision; migration metadata stays private.
GRANT SELECT ON TABLE
  public.employers, public.contacts, public.locations, public.jobs,
  public.job_locations, public.job_contacts, public.job_employment_types,
  public.job_compensations, public.sources, public.job_sources, public.crawl_runs,
  public.job_source_snapshots, public.skills, public.job_skills,
  public.applications, public.application_events, public.application_status,
  public.interviews, public.interview_contacts, public.application_documents
TO job_hunter_pgconsole;
