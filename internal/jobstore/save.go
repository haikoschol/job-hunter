package jobstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func saveJob(ctx context.Context, tx pgx.Tx, id, employerID int64, job Job) (int64, error) {
	if job.Status == "" {
		job.Status = "unknown"
	}
	args := []any{employerID, job.Title, job.Description, job.EducationRequirements,
		job.ExperienceRequirements, job.MinimumYearsExperience, job.WorkArrangement,
		job.EmploymentTerm, job.DatePosted, job.ValidThrough, job.StartDate,
		job.ImmediateStart, job.ApplicationURL, job.Status}
	query := `INSERT INTO jobs (
		employer_id, title, description, education_requirements, experience_requirements,
		minimum_years_experience, work_arrangement, employment_term, date_posted,
		valid_through, start_date, immediate_start, application_url, status)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), $6,
		NULLIF($7, ''), NULLIF($8, ''), $9, $10, $11, $12, NULLIF($13, ''), $14)
		RETURNING id`
	if id != 0 {
		query = `UPDATE jobs SET employer_id = $1, title = $2, description = NULLIF($3, ''),
			education_requirements = NULLIF($4, ''), experience_requirements = NULLIF($5, ''),
			minimum_years_experience = $6, work_arrangement = NULLIF($7, ''),
			employment_term = NULLIF($8, ''), date_posted = $9, valid_through = $10,
			start_date = $11, immediate_start = $12, application_url = NULLIF($13, ''),
			status = $14 WHERE id = $15 RETURNING id`
		args = append(args, id)
	}
	if err := tx.QueryRow(ctx, query, args...).Scan(&id); err != nil {
		return 0, fmt.Errorf("save job: %w", err)
	}
	return id, nil
}

func saveEmployer(ctx context.Context, tx pgx.Tx, employer Employer) (int64, error) {
	var id int64
	// Reuse exact records without changing employers shared by other jobs.
	err := tx.QueryRow(ctx, `SELECT id FROM employers WHERE name = $1
		AND website_url IS NOT DISTINCT FROM NULLIF($2, '')
		AND logo_url IS NOT DISTINCT FROM NULLIF($3, '')
		AND description IS NOT DISTINCT FROM NULLIF($4, '') ORDER BY id LIMIT 1`,
		employer.Name, employer.WebsiteURL, employer.LogoURL, employer.Description).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO employers (name, website_url, logo_url, description)
			VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), NULLIF($4, '')) RETURNING id`,
			employer.Name, employer.WebsiteURL, employer.LogoURL, employer.Description).Scan(&id)
	}
	if err != nil {
		return 0, fmt.Errorf("save employer: %w", err)
	}
	return id, nil
}

func saveRelations(ctx context.Context, tx pgx.Tx, jobID int64, job Job) error {
	for _, query := range []string{
		`DELETE FROM job_locations WHERE job_id = $1`,
		`DELETE FROM job_contacts WHERE job_id = $1`,
		`DELETE FROM job_employment_types WHERE job_id = $1`,
	} {
		if _, err := tx.Exec(ctx, query, jobID); err != nil {
			return fmt.Errorf("replace job relationships: %w", err)
		}
	}
	for _, location := range job.Locations {
		id, err := saveLocation(ctx, tx, location)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO job_locations (job_id, location_id)
			VALUES ($1, $2) ON CONFLICT DO NOTHING`, jobID, id); err != nil {
			return fmt.Errorf("link job location: %w", err)
		}
	}
	for _, contact := range job.Contacts {
		id, err := saveContact(ctx, tx, contact)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO job_contacts (job_id, contact_id)
			VALUES ($1, $2) ON CONFLICT DO NOTHING`, jobID, id); err != nil {
			return fmt.Errorf("link job contact: %w", err)
		}
	}
	for _, employmentType := range job.EmploymentTypes {
		if _, err := tx.Exec(ctx, `INSERT INTO job_employment_types (job_id, employment_type)
			VALUES ($1, $2) ON CONFLICT DO NOTHING`, jobID, employmentType); err != nil {
			return fmt.Errorf("save employment type: %w", err)
		}
	}
	return nil
}

func saveLocation(ctx context.Context, tx pgx.Tx, location Location) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO locations (
		street_address, postal_code, locality, region, country_code, latitude, longitude)
		VALUES (NULLIF($1, ''), NULLIF($2, ''), $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7)
		ON CONFLICT (country_code, region, locality, postal_code, street_address)
		DO UPDATE SET latitude = COALESCE(EXCLUDED.latitude, locations.latitude),
		longitude = COALESCE(EXCLUDED.longitude, locations.longitude)
		RETURNING id`, location.StreetAddress, location.PostalCode, location.Locality,
		location.Region, location.CountryCode, location.Latitude, location.Longitude).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("save location: %w", err)
	}
	return id, nil
}

func saveContact(ctx context.Context, tx pgx.Tx, contact Contact) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM contacts WHERE
		name IS NOT DISTINCT FROM NULLIF($1, '') AND email IS NOT DISTINCT FROM NULLIF($2, '')
		AND phone IS NOT DISTINCT FROM NULLIF($3, '') ORDER BY id LIMIT 1`,
		contact.Name, contact.Email, contact.Phone).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO contacts (name, email, phone)
			VALUES (NULLIF($1, ''), NULLIF($2, ''), NULLIF($3, '')) RETURNING id`,
			contact.Name, contact.Email, contact.Phone).Scan(&id)
	}
	if err != nil {
		return 0, fmt.Errorf("save contact: %w", err)
	}
	return id, nil
}
