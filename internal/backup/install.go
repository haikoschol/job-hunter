package backup

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
)

//go:embed units/*
var units embed.FS

func Install(ctx context.Context) error {
	if os.Geteuid() != 0 {
		return errors.New("install requires root on the database server")
	}
	if err := loadInstalledEnvironment(); err != nil {
		return err
	}
	if _, err := Load(false); err != nil {
		return err
	}
	for _, name := range []string{"restic", "pg_dump", "pg_restore", "systemctl", "getent", "useradd"} {
		if _, err := exec.LookPath(name); err != nil {
			return errors.New("install requires restic, PostgreSQL clients, systemd and user management tools")
		}
	}
	var help boundedBuffer
	if err := execute(command(ctx, "restic", "backup", "--help"), &help); err != nil ||
		!strings.Contains(help.String(), "--stdin-from-command") {
		return errors.New("installed restic must support backup --stdin-from-command")
	}
	for _, name := range []string{"job-hunter-backup@run.service", "job-hunter-backup@init.service", "job-hunter-backup@check.service", "job-hunter-backup@snapshots.service", "job-hunter-backup.timer", "job-hunter-backup-status.service", "job-hunter-backup-status.timer"} {
		cmd := command(ctx, "systemctl", "is-active", "--quiet", name)
		if err := cmd.Run(); err == nil {
			return errors.New("stop backup services and timers before reinstalling")
		} else {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || (exit.ExitCode() != 3 && exit.ExitCode() != 4) {
				return errors.New("cannot establish backup service state")
			}
		}
	}
	account, err := user.Lookup("job-hunter-backup")
	if err != nil {
		var missing user.UnknownUserError
		if !errors.As(err, &missing) {
			return errors.New("cannot inspect backup service account")
		}
		if err := execute(command(ctx, "useradd", "--system", "--user-group", "--home-dir", "/var/lib/job-hunter-backup",
			"--no-create-home", "--shell", "/usr/sbin/nologin", "job-hunter-backup"), io.Discard); err != nil {
			return err
		}
		account, err = user.Lookup("job-hunter-backup")
	}
	group, groupErr := user.LookupGroup("job-hunter-backup")
	if err != nil || groupErr != nil || account.Uid == "0" || account.Gid != group.Gid || account.HomeDir != "/var/lib/job-hunter-backup" {
		return errors.New("backup service account has unexpected privileges or home directory")
	}
	for _, dir := range []string{"/usr/local/libexec", "/etc/systemd/system"} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return errors.New("unsafe backup installation directory")
		}
	}
	binaryPath, err := os.Executable()
	if err != nil {
		return err
	}
	binary, err := os.ReadFile(binaryPath)
	if err != nil {
		return err
	}
	if err := installFile("/usr/local/libexec/job-hunter-backup", binary, 0755); err != nil {
		return err
	}
	entries, err := units.ReadDir("units")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		data, err := units.ReadFile("units/" + entry.Name())
		if err != nil {
			return err
		}
		if err := installFile(filepath.Join("/etc/systemd/system", entry.Name()), data, 0644); err != nil {
			return err
		}
	}
	return execute(command(ctx, "systemctl", "daemon-reload"), io.Discard)
}

func installFile(path string, data []byte, mode os.FileMode) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("refusing to replace non-regular installation file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".backup-install-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, writeErr := f.Write(data)
	err = errors.Join(writeErr, f.Chmod(mode), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func loadInstalledEnvironment() error {
	info, err := os.Lstat("/etc/job-hunter")
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("/etc/job-hunter must be a root-owned private directory (mode 0700)")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return errors.New("/etc/job-hunter must belong to root")
	}
	path := "/etc/job-hunter/backup.env"
	if err := protectedFile(path); err != nil {
		return errors.New("/etc/job-hunter/backup.env must be a protected regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 65536 {
		return errors.New("cannot read backup environment file")
	}
	allowed := map[string]bool{"DATABASE_URL": true, "RESTIC_REPOSITORY": true,
		"AWS_ACCESS_KEY_ID": true, "AWS_SECRET_ACCESS_KEY": true, "AWS_DEFAULT_REGION": true}
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !allowed[key] || seen[key] || value == "" || strings.ContainsAny(value, "\"'`\\ \t\r\x00") {
			return errors.New("backup.env requires unique, unquoted, nonempty KEY=value entries from backup.env.example")
		}
		seen[key] = true
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	if scanner.Err() != nil {
		return errors.New("cannot parse backup.env")
	}
	for key := range allowed {
		if key != "AWS_DEFAULT_REGION" && !seen[key] {
			return errors.New("backup.env is missing a required entry")
		}
	}
	if err := os.Setenv("PGPASSFILE", "/etc/job-hunter/backup.pgpass"); err != nil {
		return err
	}
	return os.Setenv("RESTIC_PASSWORD_FILE", "/etc/job-hunter/backup.password")
}
