package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/haikoschol/job-hunter/internal/deployment"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 2 && args[0] == "validate-env" {
		return deployment.ValidateEnvironment(args[1])
	}
	if len(args) == 2 && args[0] == "queue" {
		return deployment.Enqueue(deployment.Queue, args[1])
	}
	if os.Geteuid() != 0 {
		return errors.New("deployment commands require root")
	}
	w := deployment.NewWorker()
	if len(args) == 1 && args[0] == "rollback" {
		return w.Rollback(ctx)
	}
	if len(args) == 1 && args[0] == "process" {
		return w.Process(ctx)
	}
	if len(args) == 2 && (args[0] == "deploy" || args[0] == "bootstrap") {
		return w.Deploy(ctx, args[1], args[0] == "bootstrap")
	}
	return errors.New("usage: job-hunter-deploy validate-env FILE | queue TAG | process | deploy TAG | bootstrap TAG | rollback")
}
