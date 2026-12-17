BEGIN;

CREATE TABLE employers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL CHECK (btrim(name) <> ''),
    website_url text,
    logo_url text,
    description text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE contacts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text,
    email text,
    phone text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (coalesce(btrim(name), '') <> ''
        OR coalesce(btrim(email), '') <> ''
        OR coalesce(btrim(phone), '') <> '')
);

CREATE TABLE locations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    street_address text,
    postal_code text,
    locality text NOT NULL CHECK (btrim(locality) <> ''),
    region text,
    country_code text CHECK (country_code ~ '^[A-Z]{2}$'),
    latitude numeric(9, 6) CHECK (latitude BETWEEN -90 AND 90),
    longitude numeric(9, 6) CHECK (longitude BETWEEN -180 AND 180),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((latitude IS NULL) = (longitude IS NULL)),
    UNIQUE NULLS NOT DISTINCT (country_code, region, locality, postal_code, street_address)
);

CREATE TABLE jobs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employer_id bigint NOT NULL REFERENCES employers (id),
    title text NOT NULL CHECK (btrim(title) <> ''),
    description text,
    education_requirements text,
    experience_requirements text,
    minimum_years_experience numeric(5, 2) CHECK (minimum_years_experience >= 0),
    work_arrangement text CHECK (work_arrangement IN ('onsite', 'hybrid', 'remote')),
    employment_term text CHECK (employment_term IN ('permanent', 'fixed_term', 'temporary')),
    date_posted date,
    valid_through date,
    start_date date,
    immediate_start boolean,
    application_url text,
    status text NOT NULL DEFAULT 'unknown'
        CHECK (status IN ('unknown', 'active', 'expired', 'removed')),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (valid_through >= date_posted)
);

CREATE INDEX jobs_employer_id_idx ON jobs (employer_id);
CREATE INDEX jobs_status_date_posted_idx ON jobs (status, date_posted DESC);

CREATE TABLE job_locations (
    job_id bigint NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    location_id bigint NOT NULL REFERENCES locations (id),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (job_id, location_id)
);

CREATE INDEX job_locations_location_id_idx ON job_locations (location_id);

CREATE TABLE job_contacts (
    job_id bigint NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    contact_id bigint NOT NULL REFERENCES contacts (id),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (job_id, contact_id)
);

CREATE INDEX job_contacts_contact_id_idx ON job_contacts (contact_id);

CREATE TABLE job_employment_types (
    job_id bigint NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    employment_type text NOT NULL CHECK (employment_type IN (
        'FULL_TIME', 'PART_TIME', 'CONTRACTOR', 'TEMPORARY',
        'INTERN', 'VOLUNTEER', 'PER_DIEM', 'OTHER'
    )),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (job_id, employment_type)
);

CREATE INDEX job_employment_types_type_idx ON job_employment_types (employment_type);

CREATE TABLE job_compensations (
    job_id bigint PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
    minimum_amount numeric(14, 2) CHECK (minimum_amount >= 0),
    maximum_amount numeric(14, 2) CHECK (maximum_amount >= 0),
    currency_code text NOT NULL CHECK (currency_code ~ '^[A-Z]{3}$'),
    unit text NOT NULL CHECK (unit IN ('HOUR', 'DAY', 'WEEK', 'MONTH', 'YEAR')),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (minimum_amount IS NOT NULL OR maximum_amount IS NOT NULL),
    CHECK (maximum_amount >= minimum_amount)
);

CREATE TABLE sources (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL CHECK (btrim(name) <> ''),
    base_url text NOT NULL UNIQUE CHECK (btrim(base_url) <> ''),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE job_sources (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_id bigint NOT NULL REFERENCES jobs (id),
    source_id bigint NOT NULL REFERENCES sources (id),
    external_id text CHECK (btrim(external_id) <> ''),
    url text NOT NULL CHECK (btrim(url) <> ''),
    first_seen_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    status text NOT NULL DEFAULT 'unknown'
        CHECK (status IN ('unknown', 'active', 'expired', 'removed')),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (last_seen_at >= first_seen_at),
    UNIQUE (source_id, external_id),
    UNIQUE (source_id, url)
);

CREATE INDEX job_sources_job_id_idx ON job_sources (job_id);

CREATE TABLE crawl_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source_id bigint NOT NULL REFERENCES sources (id),
    started_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at timestamptz,
    status text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'succeeded', 'failed')),
    jobs_seen integer NOT NULL DEFAULT 0 CHECK (jobs_seen >= 0),
    error_message text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (finished_at >= started_at),
    CHECK ((status = 'running') = (finished_at IS NULL))
);

CREATE INDEX crawl_runs_source_started_idx ON crawl_runs (source_id, started_at DESC);

CREATE TABLE job_source_snapshots (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_source_id bigint NOT NULL REFERENCES job_sources (id) ON DELETE CASCADE,
    captured_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    raw_json_ld jsonb,
    raw_html text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (jsonb_typeof(raw_json_ld) IN ('object', 'array')),
    CHECK (raw_json_ld IS NOT NULL OR coalesce(btrim(raw_html), '') <> ''),
    UNIQUE (job_source_id, captured_at)
);

CREATE TABLE skills (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL CHECK (btrim(name) <> ''),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX skills_name_idx ON skills (lower(btrim(name)));

CREATE TABLE job_skills (
    job_id bigint NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    skill_id bigint NOT NULL REFERENCES skills (id),
    requirement_level text CHECK (requirement_level IN ('required', 'preferred')),
    minimum_years_experience numeric(5, 2) CHECK (minimum_years_experience >= 0),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (job_id, skill_id)
);

CREATE INDEX job_skills_skill_id_idx ON job_skills (skill_id);

CREATE TABLE applications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_id bigint NOT NULL REFERENCES jobs (id),
    application_url text,
    application_method text CHECK (application_method IN ('website', 'email', 'post', 'other')),
    follow_up_on date,
    notes text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX applications_job_id_idx ON applications (job_id);
CREATE INDEX applications_follow_up_on_idx ON applications (follow_up_on)
    WHERE follow_up_on IS NOT NULL;

CREATE TABLE application_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    application_id bigint NOT NULL REFERENCES applications (id) ON DELETE CASCADE,
    occurred_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    status text CHECK (status IN (
        'bookmarked', 'preparing', 'submitted', 'in_selection',
        'offer_received', 'accepted', 'rejected', 'withdrawn', 'offer_declined'
    )),
    note text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (status IS NOT NULL OR coalesce(btrim(note), '') <> '')
);

CREATE INDEX application_events_timeline_idx
    ON application_events (application_id, occurred_at DESC, id DESC);

CREATE VIEW application_status AS
SELECT
    applications.*,
    coalesce(latest_event.status, 'bookmarked') AS status,
    coalesce(latest_event.occurred_at, applications.created_at) AS status_changed_at,
    submitted.submitted_at
FROM applications
LEFT JOIN LATERAL (
    SELECT status, occurred_at
    FROM application_events
    WHERE application_id = applications.id AND status IS NOT NULL
    ORDER BY occurred_at DESC, id DESC
    LIMIT 1
) AS latest_event ON true
LEFT JOIN LATERAL (
    SELECT min(occurred_at) AS submitted_at
    FROM application_events
    WHERE application_id = applications.id AND status = 'submitted'
) AS submitted ON true;

CREATE TABLE interviews (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    application_id bigint NOT NULL REFERENCES applications (id) ON DELETE CASCADE,
    title text NOT NULL DEFAULT 'Interview' CHECK (btrim(title) <> ''),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz,
    format text CHECK (format IN ('onsite', 'video', 'phone', 'other')),
    location_id bigint REFERENCES locations (id),
    location_details text,
    meeting_url text,
    status text NOT NULL DEFAULT 'scheduled'
        CHECK (status IN ('scheduled', 'completed', 'cancelled')),
    preparation_notes text,
    outcome_notes text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (ends_at > starts_at)
);

CREATE INDEX interviews_application_id_idx ON interviews (application_id);
CREATE INDEX interviews_scheduled_starts_at_idx ON interviews (starts_at)
    WHERE status = 'scheduled';
CREATE INDEX interviews_location_id_idx ON interviews (location_id)
    WHERE location_id IS NOT NULL;

CREATE TABLE interview_contacts (
    interview_id bigint NOT NULL REFERENCES interviews (id) ON DELETE CASCADE,
    contact_id bigint NOT NULL REFERENCES contacts (id),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (interview_id, contact_id)
);

CREATE INDEX interview_contacts_contact_id_idx ON interview_contacts (contact_id);

CREATE TABLE application_documents (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    application_id bigint NOT NULL REFERENCES applications (id) ON DELETE CASCADE,
    document_type text NOT NULL
        CHECK (document_type IN ('cv', 'cover_letter', 'certificate', 'other')),
    filename text NOT NULL CHECK (btrim(filename) <> ''),
    storage_uri text NOT NULL CHECK (btrim(storage_uri) <> ''),
    sha256 text CHECK (sha256 ~ '^[a-f0-9]{64}$'),
    submitted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX application_documents_application_id_idx ON application_documents (application_id);

CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := clock_timestamp();
    RETURN NEW;
END;
$$;

DO $$
DECLARE
    table_name text;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'employers', 'contacts', 'locations', 'jobs', 'job_locations',
        'job_contacts', 'job_employment_types', 'job_compensations',
        'sources', 'job_sources', 'crawl_runs', 'job_source_snapshots',
        'skills', 'job_skills', 'applications', 'application_events',
        'interviews', 'interview_contacts', 'application_documents'
    ] LOOP
        EXECUTE format(
            'CREATE TRIGGER set_updated_at BEFORE UPDATE ON %I '
            'FOR EACH ROW EXECUTE FUNCTION set_updated_at()', table_name
        );
    END LOOP;
END;
$$;

COMMIT;
