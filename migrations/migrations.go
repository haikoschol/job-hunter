package migrations

import (
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/haikoschol/job-hunter/internal/release"
)

//go:embed *.up.sql compatibility.json
var files embed.FS

func Manifest(commit string) (release.Manifest, error) {
	m := release.Manifest{Commit: commit, Migrations: make(map[string]string)}
	policy, err := files.ReadFile("compatibility.json")
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(policy, &m.Compatibility); err != nil {
		return m, err
	}
	entries, err := files.ReadDir(".")
	if err != nil {
		return m, err
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		version, _, ok := strings.Cut(entry.Name(), "_")
		n, err := strconv.ParseUint(version, 10, 64)
		if !ok || err != nil || n == 0 {
			return m, errors.New("invalid migration filename")
		}
		if _, exists := m.Migrations[version]; exists {
			return m, errors.New("duplicate migration version")
		}
		data, err := files.ReadFile(entry.Name())
		if err != nil {
			return m, err
		}
		digest := sha256.Sum256(data)
		m.Migrations[version] = hex.EncodeToString(digest[:])
		m.Schema = max(m.Schema, uint(n))
	}
	return m, m.Validate()
}

func Run(databaseURL, action, previousPath string) error {
	m, err := Manifest(strings.Repeat("0", 40))
	if err != nil {
		return err
	}
	var previous *release.Manifest
	if action == "deploy" {
		old, err := release.ReadManifest(previousPath)
		if err == nil {
			if err := old.AllowsUpdate(m); err != nil {
				return err
			}
			previous = &old
		} else if !errors.Is(err, os.ErrNotExist) {
			return errors.New("cannot read previous release policy")
		}
	}
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return errors.New("cannot configure migration database")
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(2)
	driver, err := pgx.WithInstance(db, &pgx.Config{StatementTimeout: 2 * time.Minute})
	if err != nil {
		return errors.New("cannot open migration database")
	}
	source, err := iofs.New(files, ".")
	if err != nil {
		return errors.New("cannot open embedded migrations")
	}
	runner, err := migrate.NewWithInstance("iofs", source, "pgx5", driver)
	if err != nil {
		return errors.New("cannot initialize migrations")
	}
	defer func() { _, _ = runner.Close() }()
	runner.LockTimeout = 30 * time.Second
	version, dirty, err := runner.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return errors.New("cannot read database schema version")
	}
	if dirty {
		return errors.New("database schema is dirty; manual recovery required")
	}
	if action == "check" {
		if !m.Compatibility.Supports(version) {
			return errors.New("database schema is incompatible with this release")
		}
		return nil
	}
	if action != "deploy" {
		return errors.New("unsupported migration action")
	}
	if previous != nil && !previous.Compatibility.Supports(version) {
		return errors.New("database schema is incompatible with the previous release")
	}
	if version > m.Schema {
		return errors.New("refusing a database downgrade")
	}
	if version != 0 {
		if _, ok := m.Migrations[strconv.FormatUint(uint64(version), 10)]; !ok {
			return errors.New("database has an unknown migration version")
		}
	}
	if err := runner.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return errors.New("forward migration failed; inspect database state before recovery")
	}
	version, dirty, err = runner.Version()
	if err != nil || dirty || version != m.Schema {
		return errors.New("migration did not reach the expected clean schema")
	}
	fmt.Printf("database schema %d is ready\n", version)
	return nil
}
