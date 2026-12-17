BEGIN;

DROP VIEW application_status;
DROP TABLE application_documents;
DROP TABLE interview_contacts;
DROP TABLE interviews;
DROP TABLE application_events;
DROP TABLE applications;
DROP TABLE job_skills;
DROP TABLE skills;
DROP TABLE job_source_snapshots;
DROP TABLE crawl_runs;
DROP TABLE job_sources;
DROP TABLE sources;
DROP TABLE job_compensations;
DROP TABLE job_employment_types;
DROP TABLE job_contacts;
DROP TABLE job_locations;
DROP TABLE jobs;
DROP TABLE locations;
DROP TABLE contacts;
DROP TABLE employers;
DROP FUNCTION set_updated_at();

COMMIT;
