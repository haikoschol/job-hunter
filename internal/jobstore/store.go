package jobstore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound       = errors.New("job posting not found")
	ErrSourceConflict = errors.New("source identifiers refer to different postings")
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Save replaces the job's fields, locations, contacts and employment types.
// Identity comes from source; IDs and Sources in job are read-only output.
func (s *Store) Save(ctx context.Context, source SourcePosting, job Job) (int64, error) {
	if strings.TrimSpace(source.BaseURL) == "" || strings.TrimSpace(source.Name) == "" || strings.TrimSpace(source.URL) == "" {
		return 0, errors.New("source base URL, name and posting URL are required")
	}
	var jobID int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var sourceID int64
		// Updating this row also serializes imports from the same source.
		if err := tx.QueryRow(ctx, `
			INSERT INTO sources (name, base_url) VALUES ($1, $2)
			ON CONFLICT (base_url) DO UPDATE SET name = EXCLUDED.name
			RETURNING id`, source.Name, source.BaseURL).Scan(&sourceID); err != nil {
			return fmt.Errorf("save source: %w", err)
		}
		known, err := findSource(ctx, tx, source.SourceKey)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil {
			jobID = known.jobID
			if err := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE id = $1 FOR UPDATE`, jobID).Scan(&jobID); err != nil {
				return fmt.Errorf("lock job: %w", err)
			}
		}
		employerID, err := saveEmployer(ctx, tx, job.Employer)
		if err != nil {
			return err
		}
		jobID, err = saveJob(ctx, tx, jobID, employerID, job)
		if err != nil {
			return err
		}
		if err := saveRelations(ctx, tx, jobID, job); err != nil {
			return err
		}
		if source.Status == "" {
			source.Status = "unknown"
		}
		if known.id != 0 {
			_, err = tx.Exec(ctx, `
				UPDATE job_sources SET external_id = COALESCE(NULLIF($2, ''), external_id),
				url = $3, status = $4, last_seen_at = GREATEST(last_seen_at, clock_timestamp())
				WHERE id = $1`, known.id, source.ExternalID, source.URL, source.Status)
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO job_sources (job_id, source_id, external_id, url, status)
				VALUES ($1, $2, NULLIF($3, ''), $4, $5)`, jobID, sourceID, source.ExternalID, source.URL, source.Status)
		}
		if err != nil {
			return fmt.Errorf("save source posting: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return jobID, nil
}

type sourceMatch struct {
	id         int64
	jobID      int64
	externalID string
}

func findSource(ctx context.Context, tx pgx.Tx, key SourceKey) (sourceMatch, error) {
	rows, err := tx.Query(ctx, `
		SELECT js.id, js.job_id, COALESCE(js.external_id, '')
		FROM job_sources js JOIN sources s ON s.id = js.source_id
		WHERE s.base_url = $1 AND
			(($2 <> '' AND js.external_id = $2) OR ($3 <> '' AND js.url = $3))
		ORDER BY js.id`, key.BaseURL, key.ExternalID, key.URL)
	if err != nil {
		return sourceMatch{}, fmt.Errorf("find source posting: %w", err)
	}
	defer rows.Close()
	var match sourceMatch
	for rows.Next() {
		if match.id != 0 {
			return sourceMatch{}, ErrSourceConflict
		}
		if err := rows.Scan(&match.id, &match.jobID, &match.externalID); err != nil {
			return sourceMatch{}, fmt.Errorf("read source identity: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return sourceMatch{}, fmt.Errorf("find source posting: %w", err)
	}
	if match.id == 0 {
		return sourceMatch{}, ErrNotFound
	}
	if key.ExternalID != "" && match.externalID != "" && key.ExternalID != match.externalID {
		return sourceMatch{}, ErrSourceConflict
	}
	return match, nil
}
