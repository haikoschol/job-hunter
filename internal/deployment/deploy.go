package deployment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/haikoschol/job-hunter/internal/release"
)

type Worker struct {
	root    string
	queue   string
	github  github
	command func(context.Context, ...string) error
	health  func(context.Context) error
	logger  *slog.Logger
}

func NewWorker() *Worker {
	return &Worker{
		root: Root, queue: Queue, github: newGitHub(), logger: slog.Default(),
		command: systemctl, health: healthy,
	}
}

func systemctl(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("systemctl %s failed", strings.Join(args, " "))
	}
	return nil
}

func healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	consecutive := 0
	for {
		ok := systemctl(ctx, "is-active", "--quiet", "job-hunter.service") == nil
		for _, route := range []string{"/health/live", "/health/ready"} {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080"+route, nil)
			if err != nil {
				return err
			}
			resp, err := client.Do(req)
			if err != nil {
				ok = false
				continue
			}
			_ = resp.Body.Close()
			ok = ok && resp.StatusCode == http.StatusOK
		}
		if ok {
			consecutive++
		} else {
			consecutive = 0
		}
		if consecutive == 3 {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("service did not pass three consecutive liveness and readiness checks")
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *Worker) Deploy(ctx context.Context, tag string, bootstrap bool) error {
	f, err := lock(w.root)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return w.deploy(ctx, tag, bootstrap)
}

func (w *Worker) deploy(ctx context.Context, tag string, bootstrap bool) error {
	verified, err := w.github.verify(ctx, tag)
	if errors.Is(err, errStale) {
		if bootstrap {
			return err
		}
		w.logger.Info("skipping outdated release", "tag", tag)
		return nil
	}
	if err != nil {
		return err
	}
	previous, err := current(w.root)
	if err != nil && (!bootstrap || !errors.Is(err, os.ErrNotExist)) {
		return errors.New("a managed current release is required; use bootstrap for the first installation")
	}
	if bootstrap && previous != "" && previous != tag {
		return errors.New("bootstrap cannot replace an existing release")
	}
	if previous != "" {
		if err := w.command(ctx, "start", "job-hunter-schema-check.service"); err != nil {
			return err
		}
		if err := w.health(ctx); err != nil {
			return errors.New("current release is not healthy; refusing automatic update")
		}
		if previous == tag {
			w.logger.Info("release is already healthy", "tag", tag)
			return nil
		}
	}
	next, err := w.github.download(ctx, w.root, tag, verified)
	if err != nil {
		return err
	}
	if previous != "" {
		old, err := release.ReadManifest(filepath.Join(w.root, "releases", previous, "manifest.json"))
		if err != nil {
			return err
		}
		if err := old.AllowsUpdate(next); err != nil {
			return err
		}
	}
	if err := w.github.checkMain(ctx, verified.commit); err != nil {
		if errors.Is(err, errStale) {
			if bootstrap {
				return err
			}
			w.logger.Info("main advanced during download; skipping release", "tag", tag)
			return nil
		}
		return err
	}
	updateErr := w.command(ctx, "stop", "job-hunter.service")
	if updateErr == nil {
		updateErr = w.activate(ctx, tag)
	}
	if updateErr != nil {
		w.logger.Error("deployment failed; attempting application recovery", "tag", tag, "error", updateErr)
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		if err := w.rollback(recovery, previous); err != nil {
			return errors.Join(updateErr, fmt.Errorf("automatic recovery failed; manual intervention required: %w", err))
		}
		return updateErr
	}
	w.logger.Info("release deployed and healthy", "tag", tag)
	if previous != "" {
		if err := selectLink(w.root, "previous", previous); err != nil {
			return fmt.Errorf("release is healthy but recording its rollback version failed: %w", err)
		}
	}
	if err := prune(w.root, tag, previous); err != nil {
		w.logger.Warn("healthy release retained; old release cleanup failed", "error", err)
	}
	return nil
}

func (w *Worker) activate(ctx context.Context, tag string) error {
	if err := w.command(ctx, "start", "job-hunter-migrate@"+tag+".service"); err != nil {
		return err
	}
	if err := selectRelease(w.root, tag); err != nil {
		return err
	}
	if err := w.restart(ctx); err != nil {
		return err
	}
	return w.health(ctx)
}

func (w *Worker) restart(ctx context.Context) error {
	if w.command(ctx, "is-failed", "--quiet", "job-hunter.service") == nil {
		if err := w.command(ctx, "reset-failed", "job-hunter.service"); err != nil {
			return err
		}
	}
	return w.command(ctx, "restart", "job-hunter.service")
}

func (w *Worker) rollback(ctx context.Context, previous string) error {
	if err := w.command(ctx, "stop", "job-hunter.service"); err != nil {
		return err
	}
	if previous == "" {
		if err := os.Remove(filepath.Join(w.root, "current")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := syncDir(w.root); err != nil {
			return err
		}
		return errors.New("first installation failed; no previous release exists")
	}
	if err := selectRelease(w.root, previous); err != nil {
		return err
	}
	if err := w.command(ctx, "start", "job-hunter-schema-check.service"); err != nil {
		return errors.New("database is dirty or incompatible; application remains stopped")
	}
	if err := w.restart(ctx); err != nil {
		return err
	}
	if err := w.health(ctx); err != nil {
		return err
	}
	w.logger.Warn("previous application restored; database was not rolled back", "tag", previous)
	return nil
}

func (w *Worker) Process(ctx context.Context) error {
	f, err := lock(w.root)
	for err != nil {
		if !errors.Is(err, errLocked) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.New("deployment queue stopped while waiting for the deployment lock")
		case <-time.After(time.Second):
		}
		f, err = lock(w.root)
	}
	defer func() { _ = f.Close() }()
	entries, err := os.ReadDir(w.queue)
	if err != nil {
		return err
	}
	var failures []error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.HasPrefix(entry.Name(), "pending-") {
			continue
		}
		tag := strings.TrimPrefix(entry.Name(), "pending-")
		path := filepath.Join(w.queue, entry.Name())
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || !release.TagPattern.MatchString(tag) {
			failures = append(failures, errors.New("discarded invalid queue entry"))
			if err := os.Remove(path); err != nil {
				return errors.Join(append(failures, err)...)
			}
			continue
		}
		processing := filepath.Join(w.queue, "processing-"+tag)
		if _, err := os.Lstat(processing); !errors.Is(err, os.ErrNotExist) {
			if err := os.Remove(path); err != nil {
				return err
			}
			failures = append(failures, errors.New("interrupted deployment marker exists; inspect it before manual redelivery"))
			continue
		}
		if err := os.Rename(path, processing); err != nil {
			return err
		}
		if err := syncDir(w.queue); err != nil {
			return err
		}
		if err := w.deploy(ctx, tag, false); err != nil {
			w.logger.Error("release processing failed; redeliver manually after fixing the cause", "tag", tag, "error", err)
			failures = append(failures, fmt.Errorf("%s: %w", tag, err))
		}
		if err := os.Remove(processing); err != nil {
			return err
		}
		if err := syncDir(w.queue); err != nil {
			return err
		}
	}
	return errors.Join(errors.Join(failures...), syncDir(w.queue))
}

func (w *Worker) Rollback(ctx context.Context) error {
	f, err := lock(w.root)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	active, err := current(w.root)
	if err != nil {
		return err
	}
	previous, err := selected(w.root, "previous")
	if err != nil {
		return errors.New("no managed previous release is available")
	}
	if err := w.rollback(ctx, previous); err != nil {
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		return errors.Join(err, w.rollback(recovery, active))
	}
	return selectLink(w.root, "previous", active)
}
