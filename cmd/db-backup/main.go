package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/haikoschol/job-hunter/internal/backup"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func printJSON(value any) error {
	return json.NewEncoder(os.Stdout).Encode(value)
}

func run(ctx context.Context, args []string) error {
	local := len(args) > 0 && args[0] == "--local-repository"
	if local {
		args = args[1:]
	}
	if len(args) == 1 && args[0] == "status" {
		result, err := backup.Status(backup.StateDir(), time.Now().UTC())
		return errors.Join(printJSON(result), err)
	}
	if len(args) == 1 && args[0] == "install" {
		return backup.Install(ctx)
	}
	if len(args) == 0 || (len(args) != 1 && (len(args) != 2 || args[0] != "restore")) {
		return usage()
	}
	if args[0] != "init" && args[0] != "run" && args[0] != "check" && args[0] != "snapshots" && args[0] != "restore" {
		return usage()
	}
	cfg, err := backup.Load(local)
	if err != nil {
		return err
	}
	switch args[0] {
	case "init":
		return backup.Init(ctx, cfg)
	case "run":
		result, err := backup.Run(ctx, cfg)
		return errors.Join(printJSON(result), err)
	case "check":
		return backup.Check(ctx, true)
	case "snapshots":
		result, err := backup.Snapshots(ctx)
		return errors.Join(printJSON(result), err)
	case "restore":
		if len(args) != 2 {
			return usage()
		}
		result, err := backup.Restore(ctx, cfg, args[1], os.Getenv("RESTORE_DATABASE_URL"))
		return errors.Join(printJSON(result), err)
	}
	return usage()
}

func usage() error {
	return errors.New("usage: db-backup [--local-repository] init | run | check | snapshots | restore SNAPSHOT_ID_OR_latest | status | install")
}
