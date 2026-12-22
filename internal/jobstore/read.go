package jobstore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *Store) Get(ctx context.Context, id int64) (Job, error) {
	return s.read(ctx, func(context.Context, pgx.Tx) (int64, error) { return id, nil })
}

func (s *Store) GetBySource(ctx context.Context, key SourceKey) (Job, error) {
	if strings.TrimSpace(key.BaseURL) == "" || (key.ExternalID == "" && key.URL == "") {
		return Job{}, errors.New("source base URL and an external ID or posting URL are required")
	}
	return s.read(ctx, func(ctx context.Context, tx pgx.Tx) (int64, error) {
		match, err := findSource(ctx, tx, key)
		return match.jobID, err
	})
}

func (s *Store) read(ctx context.Context, identify func(context.Context, pgx.Tx) (int64, error)) (Job, error) {
	var job Job
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{
		IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly,
	}, func(tx pgx.Tx) error {
		id, err := identify(ctx, tx)
		if err != nil {
			return err
		}
		job, err = readJob(ctx, tx, id)
		return err
	})
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

func readJob(ctx context.Context, tx pgx.Tx, id int64) (Job, error) {
	var job Job
	err := tx.QueryRow(ctx, `SELECT j.id, j.title, COALESCE(j.description, ''),
		COALESCE(j.education_requirements, ''), COALESCE(j.experience_requirements, ''),
		j.minimum_years_experience, COALESCE(j.work_arrangement, ''), COALESCE(j.employment_term, ''),
		j.date_posted, j.valid_through, j.start_date, j.immediate_start,
		COALESCE(j.application_url, ''), j.status, j.created_at, j.updated_at,
		e.id, e.name, COALESCE(e.website_url, ''), COALESCE(e.logo_url, ''), COALESCE(e.description, '')
		FROM jobs j JOIN employers e ON e.id = j.employer_id WHERE j.id = $1`, id).Scan(
		&job.ID, &job.Title, &job.Description, &job.EducationRequirements, &job.ExperienceRequirements,
		&job.MinimumYearsExperience, &job.WorkArrangement, &job.EmploymentTerm,
		&job.DatePosted, &job.ValidThrough, &job.StartDate, &job.ImmediateStart,
		&job.ApplicationURL, &job.Status, &job.CreatedAt, &job.UpdatedAt,
		&job.Employer.ID, &job.Employer.Name, &job.Employer.WebsiteURL, &job.Employer.LogoURL, &job.Employer.Description)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, fmt.Errorf("read job: %w", err)
	}
	job.Locations, err = readLocations(ctx, tx, id)
	if err != nil {
		return Job{}, fmt.Errorf("read job locations: %w", err)
	}
	job.Contacts, err = readContacts(ctx, tx, id)
	if err != nil {
		return Job{}, fmt.Errorf("read job contacts: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT employment_type FROM job_employment_types WHERE job_id = $1 ORDER BY employment_type`, id)
	if err != nil {
		return Job{}, fmt.Errorf("read employment types: %w", err)
	}
	job.EmploymentTypes, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return Job{}, fmt.Errorf("read employment types: %w", err)
	}
	job.Sources, err = readSources(ctx, tx, id)
	if err != nil {
		return Job{}, fmt.Errorf("read job sources: %w", err)
	}
	return job, nil
}

func readLocations(ctx context.Context, tx pgx.Tx, jobID int64) ([]Location, error) {
	rows, err := tx.Query(ctx, `SELECT l.id, COALESCE(l.street_address, ''), COALESCE(l.postal_code, ''),
		l.locality, COALESCE(l.region, ''), COALESCE(l.country_code, ''), l.latitude, l.longitude
		FROM locations l JOIN job_locations jl ON jl.location_id = l.id
		WHERE jl.job_id = $1 ORDER BY l.id`, jobID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Location, error) {
		var location Location
		err := row.Scan(&location.ID, &location.StreetAddress, &location.PostalCode,
			&location.Locality, &location.Region, &location.CountryCode, &location.Latitude, &location.Longitude)
		return location, err
	})
}

func readContacts(ctx context.Context, tx pgx.Tx, jobID int64) ([]Contact, error) {
	rows, err := tx.Query(ctx, `SELECT c.id, COALESCE(c.name, ''), COALESCE(c.email, ''), COALESCE(c.phone, '')
		FROM contacts c JOIN job_contacts jc ON jc.contact_id = c.id
		WHERE jc.job_id = $1 ORDER BY c.id`, jobID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Contact, error) {
		var contact Contact
		err := row.Scan(&contact.ID, &contact.Name, &contact.Email, &contact.Phone)
		return contact, err
	})
}

func readSources(ctx context.Context, tx pgx.Tx, jobID int64) ([]SourcePosting, error) {
	rows, err := tx.Query(ctx, `SELECT js.id, s.id, s.name, s.base_url,
		COALESCE(js.external_id, ''), js.url, js.status, js.first_seen_at, js.last_seen_at
		FROM job_sources js JOIN sources s ON s.id = js.source_id
		WHERE js.job_id = $1 ORDER BY js.id`, jobID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SourcePosting, error) {
		var source SourcePosting
		err := row.Scan(&source.ID, &source.SourceID, &source.Name, &source.BaseURL,
			&source.ExternalID, &source.URL, &source.Status, &source.FirstSeenAt, &source.LastSeenAt)
		return source, err
	})
}
