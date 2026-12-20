package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/haikoschol/job-hunter/internal/config"
	"github.com/haikoschol/job-hunter/migrations"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 2 && args[0] == "manifest" {
		m, err := migrations.Manifest(args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	}
	valid := (len(args) == 1 && args[0] == "check") || (len(args) == 2 && args[0] == "deploy")
	if !valid {
		return errors.New("usage: db-migrate manifest COMMIT | check | deploy PREVIOUS_MANIFEST")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	previous := ""
	if len(args) == 2 {
		previous = args[1]
	}
	return migrations.Run(cfg.DatabaseURL, args[0], previous)
}
