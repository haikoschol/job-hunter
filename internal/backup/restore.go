package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/jackc/pgx/v5"
)

var restoreName = regexp.MustCompile(`^job_hunter_restore_[a-z0-9_]+$`)

type Recovery struct {
	SnapshotID   string `json:"snapshot_id"`
	Jobs         int64  `json:"jobs"`
	Applications int64  `json:"applications"`
	Interviews   int64  `json:"interviews"`
}

func Restore(ctx context.Context, cfg Config, selection, targetURL string) (Recovery, error) {
	source, err := connectionConfig(cfg.DatabaseURL)
	if err != nil {
		return Recovery{}, err
	}
	target, err := connectionConfig(targetURL)
	if err != nil {
		return Recovery{}, err
	}
	if !restoreName.MatchString(target.Database) || target.Database == source.Database {
		return Recovery{}, errors.New("restore requires a separate database named job_hunter_restore_<name>")
	}
	if selection != "latest" && !snapshotID.MatchString(selection) {
		return Recovery{}, errors.New("select latest or a full 64-character snapshot ID")
	}
	l, err := lock(cfg.StateDir)
	if err != nil {
		return Recovery{}, err
	}
	defer func() { _ = l.Close() }()
	conn, err := pgx.ConnectConfig(ctx, target)
	if err != nil {
		return Recovery{}, errors.New("cannot connect to the separate recovery database")
	}
	defer closeConnection(conn)
	var occupied bool
	if err := conn.QueryRow(ctx, `SELECT
		EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		        WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema') OR
		EXISTS (SELECT FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		        WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema') OR
		EXISTS (SELECT FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
		        WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema') OR
		EXISTS (SELECT FROM pg_namespace WHERE nspname !~ '^pg_'
		        AND nspname NOT IN ('public', 'information_schema'))`).Scan(&occupied); err != nil || occupied {
		return Recovery{}, errors.New("recovery database must be empty; existing objects will never be replaced")
	}
	if err := unlockStale(ctx); err != nil {
		return Recovery{}, err
	}
	snapshots, err := Snapshots(ctx)
	if err != nil {
		return Recovery{}, err
	}
	sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].Time.After(snapshots[j].Time) })
	var selected Snapshot
	for _, candidate := range snapshots {
		if selection == "latest" || candidate.ID == selection {
			selected = candidate
			break
		}
	}
	if !snapshotID.MatchString(selected.ID) || len(selected.Paths) != 1 || selected.Paths[0] != "/database.dump" {
		return Recovery{}, errors.New("no matching database backup with the expected archive path")
	}
	dir, err := os.MkdirTemp(cfg.StateDir, "restore-")
	if err != nil {
		return Recovery{}, errors.New("cannot create private recovery directory")
	}
	defer func() { _ = os.RemoveAll(dir) }()
	archive := filepath.Join(dir, "database.dump")
	f, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return Recovery{}, errors.New("cannot create private recovery archive")
	}
	dumpErr := execute(command(ctx, "restic", "--no-cache", "dump", selected.ID, "/database.dump"), f)
	if err := errors.Join(dumpErr, f.Close()); err != nil {
		return Recovery{}, errors.New("cannot retrieve and decrypt the selected recovery archive")
	}
	if err := execute(command(ctx, "pg_restore", "--dbname", targetURL,
		"--single-transaction", "--exit-on-error", "--no-owner", "--no-acl", "--no-password", archive), nil); err != nil {
		return Recovery{}, err
	}
	result := Recovery{SnapshotID: selected.ID}
	if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM public.jobs),
		(SELECT count(*) FROM public.applications), (SELECT count(*) FROM public.interviews)`).Scan(
		&result.Jobs, &result.Applications, &result.Interviews); err != nil {
		return result, errors.New("restore completed but the expected application tables could not be verified")
	}
	return result, nil
}
