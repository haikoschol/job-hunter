package config

import (
	"errors"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
)

type Config struct {
	DatabaseURL string
	HTTPAddr    string
	LogLevel    slog.Level
}

func Load() (Config, error) {
	cfg := Config{HTTPAddr: "127.0.0.1:8080", LogLevel: slog.LevelInfo}
	if value, ok := os.LookupEnv("HTTP_ADDR"); ok {
		cfg.HTTPAddr = value
	}
	_, port, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		return Config{}, errors.New("HTTP_ADDR must be a host:port address")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return Config{}, errors.New("HTTP_ADDR must contain a port between 1 and 65535")
	}
	if value, ok := os.LookupEnv("LOG_LEVEL"); ok {
		if err := cfg.LogLevel.UnmarshalText([]byte(value)); err != nil {
			return Config{}, errors.New("LOG_LEVEL must be a slog level such as DEBUG, INFO, WARN or ERROR")
		}
	}

	if value, ok := os.LookupEnv("DATABASE_URL"); ok {
		if value == "" {
			return Config{}, errors.New("DATABASE_URL must not be empty")
		}
		cfg.DatabaseURL = value
	} else {
		runtime := os.Getenv("DEVENV_RUNTIME")
		if !filepath.IsAbs(runtime) {
			return Config{}, errors.New("DATABASE_URL is required outside the devenv environment")
		}
		currentUser, err := user.Current()
		if err != nil {
			return Config{}, errors.New("cannot determine the local database user; set DATABASE_URL explicitly")
		}
		values := url.Values{
			"host":    {filepath.Join(runtime, "postgres")},
			"user":    {currentUser.Username},
			"port":    {"5432"},
			"sslmode": {"disable"},
		}
		if value, ok := os.LookupEnv("PGPORT"); ok {
			values.Set("port", value)
		}
		cfg.DatabaseURL = "postgresql:///job_hunter?" + values.Encode()
	}
	parsed, err := url.Parse(cfg.DatabaseURL)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		return Config{}, errors.New("DATABASE_URL must be a valid postgres:// or postgresql:// connection URL")
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return Config{}, errors.New("DATABASE_URL contains invalid connection parameters")
	}
	username := ""
	if parsed.User != nil {
		username = parsed.User.Username()
	}
	if (parsed.Hostname() == "" && query.Get("host") == "") ||
		(username == "" && query.Get("user") == "") ||
		((parsed.Path == "" || parsed.Path == "/") && query.Get("dbname") == "") {
		return Config{}, errors.New("DATABASE_URL must specify a host, user and database")
	}
	return cfg, nil
}
