package backup

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const snapshotHost = "job-hunter-db"
const snapshotTag = "job-hunter-postgres"

type Config struct {
	DatabaseURL string
	StateDir    string
}

func Load(local bool) (Config, error) {
	cfg := Config{DatabaseURL: os.Getenv("DATABASE_URL"), StateDir: StateDir()}
	if _, err := connectionConfig(cfg.DatabaseURL); err != nil {
		return Config{}, err
	}
	repository := os.Getenv("RESTIC_REPOSITORY")
	if local {
		if !filepath.IsAbs(repository) || filepath.Clean(repository) == "/" {
			return Config{}, errors.New("local test repository must be an absolute directory path")
		}
	} else {
		u, err := url.Parse(strings.TrimPrefix(repository, "s3:"))
		if err != nil || !strings.HasPrefix(repository, "s3:") || u.Scheme != "https" ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" ||
			!strings.HasSuffix(u.Hostname(), ".r2.cloudflarestorage.com") ||
			strings.Trim(u.Path, "/") == "" {
			return Config{}, errors.New("RESTIC_REPOSITORY must use a dedicated Cloudflare R2 bucket over HTTPS")
		}
		bucket := strings.Split(strings.Trim(u.Path, "/"), "/")[0]
		if bucket == "job-hunter-tf-state" {
			return Config{}, errors.New("database backups must not use the infrastructure state bucket")
		}
		if os.Getenv("AWS_ACCESS_KEY_ID") == "" || os.Getenv("AWS_SECRET_ACCESS_KEY") == "" {
			return Config{}, errors.New("dedicated R2 access credentials are required")
		}
	}
	if err := protectedFile(os.Getenv("RESTIC_PASSWORD_FILE")); err != nil {
		return Config{}, errors.New("RESTIC_PASSWORD_FILE must name a protected, nonempty regular file (mode 0600 or stricter)")
	}
	password, err := os.ReadFile(os.Getenv("RESTIC_PASSWORD_FILE"))
	line := strings.TrimSuffix(string(password), "\n")
	if err != nil || len(line) < 32 || len(line) > 4096 || strings.ContainsAny(line, "\r\n\x00") {
		return Config{}, errors.New("restic password file must contain one line with at least 32 characters")
	}
	if err := protectedFile(os.Getenv("PGPASSFILE")); err != nil {
		return Config{}, errors.New("PGPASSFILE must name a protected, nonempty regular file (mode 0600 or stricter)")
	}
	return cfg, nil
}

func StateDir() string {
	if value := os.Getenv("BACKUP_STATE_DIRECTORY"); value != "" {
		return value
	}
	return "/var/lib/job-hunter-backup"
}

func connectionConfig(value string) (*pgx.ConnConfig, error) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, errors.New("an explicit PostgreSQL connection URL is required")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection parameters")
	}
	_, passwordInURL := u.User.Password()
	if passwordInURL || query.Has("password") || query.Has("sslpassword") || query.Has("passfile") ||
		query.Has("service") || query.Has("servicefile") || query.Has("dbname") {
		return nil, errors.New("use PGPASSFILE for passwords; connection indirection is not supported")
	}
	if (u.Hostname() == "" && query.Get("host") == "") ||
		(u.User.Username() == "" && query.Get("user") == "") || strings.Trim(u.Path, "/") == "" {
		return nil, errors.New("PostgreSQL URL must specify host, user and database")
	}
	cfg, err := pgx.ParseConfig(value)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	cfg.ConnectTimeout = 5 * time.Second
	return cfg, nil
}

func protectedFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() == 0 {
		return errors.New("unsafe credential file")
	}
	return nil
}

func childEnvironment() []string {
	var env []string
	for _, key := range []string{
		"PATH", "HOME", "TMPDIR", "SSL_CERT_FILE", "SSL_CERT_DIR",
		"RESTIC_REPOSITORY", "RESTIC_PASSWORD_FILE", "PGPASSFILE",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_DEFAULT_REGION",
	} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return append(env, "PGCONNECT_TIMEOUT=5", "PGAPPNAME=job-hunter-backup", "LC_ALL=C", "GOMAXPROCS=2")
}
