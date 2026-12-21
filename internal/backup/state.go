package backup

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type Result struct {
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	Outcome    string    `json:"outcome"`
	SnapshotID string    `json:"snapshot_id,omitempty"`
	Error      string    `json:"error,omitempty"`
}

func openState(dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) == "/" {
		return errors.New("backup state directory must be an absolute directory path")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("cannot create backup state directory")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("backup state directory must be a private directory (mode 0700)")
	}
	return nil
}

func lock(dir string) (*os.File, error) {
	if err := openState(dir); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, errors.New("cannot open backup lock")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errors.New("another backup or recovery command is running")
	}
	return f, nil
}

func saveResult(dir, name string, result Result) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".status-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, writeErr := f.Write(append(data, '\n'))
	err = errors.Join(writeErr, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

func readResult(dir, name string) (Result, error) {
	var result Result
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return result, errors.New("no readable backup status; investigate the backup service")
	}
	defer func() { _ = f.Close() }()
	if err := json.NewDecoder(f).Decode(&result); err != nil {
		return result, errors.New("invalid backup status; investigate the backup service")
	}
	return result, nil
}

func Status(dir string, now time.Time) (Result, error) {
	last, err := readResult(dir, "last-run.json")
	if err != nil {
		return Result{}, err
	}
	if last.Outcome == "failed" {
		return last, errors.New("the most recent backup failed; inspect last-run.json and the backup service journal")
	}
	if last.Outcome != "ok" && (last.Outcome != "running" || now.Sub(last.StartedAt) > time.Hour) {
		return last, errors.New("the backup was interrupted or has exceeded its one-hour limit")
	}
	success, err := readResult(dir, "last-success.json")
	if err != nil {
		return last, err
	}
	if success.Outcome != "ok" || success.SnapshotID == "" || success.StartedAt.After(now) ||
		now.Sub(success.StartedAt) > 26*time.Hour {
		return last, errors.New("no successful backup from the last 26 hours; investigate the timer and service")
	}
	return last, nil
}
