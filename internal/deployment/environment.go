package deployment

import (
	"bufio"
	"errors"
	"net/url"
	"os"
	"strings"
)

func ValidateEnvironment(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.New("cannot open application environment file")
	}
	defer func() { _ = f.Close() }()
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || seen[key] || (key != "DATABASE_URL" && key != "LOG_LEVEL") {
			return errors.New("app.env allows only one DATABASE_URL and an optional LOG_LEVEL, without shell syntax")
		}
		seen[key] = true
		if key == "LOG_LEVEL" {
			if value != "DEBUG" && value != "INFO" && value != "WARN" && value != "ERROR" {
				return errors.New("invalid LOG_LEVEL")
			}
			continue
		}
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
			(u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || u.Port() != "5432" ||
			u.User == nil || u.User.Username() == "" || u.Path != "/job_hunter" || u.Fragment != "" {
			return errors.New("DATABASE_URL must use the local job_hunter database on loopback port 5432")
		}
		if _, present := u.User.Password(); present {
			return errors.New("use the protected pgpass credential instead of a password in DATABASE_URL")
		}
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(query) != 2 || len(query["sslmode"]) != 1 || query.Get("sslmode") != "disable" ||
			len(query["connect_timeout"]) != 1 || query.Get("connect_timeout") != "5" {
			return errors.New("DATABASE_URL requires exactly sslmode=disable and connect_timeout=5")
		}
	}
	if scanner.Err() != nil || !seen["DATABASE_URL"] {
		return errors.New("cannot read a complete DATABASE_URL from app.env")
	}
	return nil
}
