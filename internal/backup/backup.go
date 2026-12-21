package backup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

var snapshotID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func Init(ctx context.Context, cfg Config) error {
	l, err := lock(cfg.StateDir)
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()
	_, err = resticOutput(ctx, "init", "--repository-version", "2")
	return err
}

func Run(ctx context.Context, cfg Config) (result Result, runErr error) {
	l, err := lock(cfg.StateDir)
	if err != nil {
		return result, err
	}
	defer func() { _ = l.Close() }()
	result = Result{StartedAt: time.Now().UTC(), Outcome: "running"}
	if err := saveResult(cfg.StateDir, "last-run.json", result); err != nil {
		return result, errors.New("cannot record backup start")
	}
	defer func() {
		result.FinishedAt = time.Now().UTC()
		result.Outcome = "ok"
		if runErr != nil {
			result.Outcome = "failed"
			result.Error = runErr.Error()
		} else if err := saveResult(cfg.StateDir, "last-success.json", result); err != nil {
			runErr = errors.New("backup completed but its success status could not be saved")
			result.Outcome = "failed"
			result.Error = runErr.Error()
		}
		if err := saveResult(cfg.StateDir, "last-run.json", result); err != nil {
			runErr = errors.Join(runErr, errors.New("cannot save final backup status"))
		}
	}()
	if err := validateSource(ctx, cfg.DatabaseURL); err != nil {
		return result, err
	}
	if err := unlockStale(ctx); err != nil {
		return result, err
	}

	output, err := resticOutput(ctx,
		"backup", "--host", snapshotHost, "--tag", snapshotTag,
		"--stdin-filename", "database.dump", "--stdin-from-command", "--",
		"pg_dump", "--dbname", cfg.DatabaseURL, "--format=custom", "--no-owner", "--no-acl", "--no-password", "--lock-wait-timeout=30s")
	if err != nil {
		return result, fmt.Errorf("database export/upload: %w", err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		var summary struct {
			Type       string `json:"message_type"`
			SnapshotID string `json:"snapshot_id"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &summary); err == nil && summary.Type == "summary" {
			result.SnapshotID = summary.SnapshotID
		}
	}
	if scanner.Err() != nil || !snapshotID.MatchString(result.SnapshotID) {
		return result, errors.New("backup tool did not confirm a complete snapshot")
	}
	// Verify the repository before expiring any older recovery points.
	if err := Check(ctx, true); err != nil {
		return result, err
	}
	if _, err := resticOutput(ctx, "forget", "--host", snapshotHost, "--tag", snapshotTag,
		"--group-by", "host,tags", "--keep-within", "30d", "--keep-last", "1", "--prune"); err != nil {
		return result, fmt.Errorf("backup retention: %w", err)
	}
	return result, Check(ctx, false)
}

func validateSource(ctx context.Context, databaseURL string) error {
	config, err := connectionConfig(databaseURL)
	if err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return errors.New("cannot connect to the backup source database")
	}
	defer closeConnection(conn)
	var valid bool
	if err := conn.QueryRow(ctx, `SELECT count(*) = 1 AND coalesce(bool_and(NOT dirty), false) AND
		to_regclass('public.jobs') IS NOT NULL AND to_regclass('public.applications') IS NOT NULL AND
		to_regclass('public.interviews') IS NOT NULL FROM public.schema_migrations`).Scan(&valid); err != nil || !valid {
		return errors.New("backup source must contain the application tables and one clean migration version")
	}
	return nil
}

func closeConnection(conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = conn.Close(ctx)
}

func unlockStale(ctx context.Context) error {
	// Default unlock removes stale locks only; never use --remove-all.
	if _, err := resticOutput(ctx, "unlock"); err != nil {
		return fmt.Errorf("stale repository lock cleanup: %w", err)
	}
	return nil
}

func Check(ctx context.Context, readData bool) error {
	args := []string{"--no-cache", "--quiet", "check"}
	if readData {
		args = append(args, "--read-data")
	}
	if err := execute(command(ctx, "restic", args...), io.Discard); err != nil {
		return fmt.Errorf("repository integrity check: %w", err)
	}
	return nil
}

type Snapshot struct {
	ID    string    `json:"id"`
	Time  time.Time `json:"time"`
	Paths []string  `json:"paths"`
}

func Snapshots(ctx context.Context) ([]Snapshot, error) {
	output, err := resticOutput(ctx, "snapshots", "--host", snapshotHost, "--tag", snapshotTag)
	if err != nil {
		return nil, err
	}
	var snapshots []Snapshot
	if err := json.Unmarshal(output, &snapshots); err != nil {
		return nil, errors.New("cannot decode backup snapshots")
	}
	return snapshots, nil
}
