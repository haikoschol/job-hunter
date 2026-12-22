package pgconsole

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func activate(ctx context.Context) (result error) {
	if err := checkInstalled(ctx, false); err != nil {
		return err
	}
	if err := dnsReady(ctx); err != nil {
		return err
	}
	if _, err := command(ctx, nil, "systemctl", "is-active", "--quiet", "caddy"); err != nil {
		return err
	}
	if err := protected(caddyPath, 0644); err != nil {
		return err
	}
	if err := protected(installDir+"/site.caddy", 0644); err != nil {
		return err
	}
	previous, err := os.ReadFile(caddyPath)
	if err != nil {
		return errors.New("cannot read existing Caddyfile")
	}
	site, err := os.ReadFile(installDir + "/site.caddy")
	if err != nil {
		return errors.New("cannot read prepared pgconsole site")
	}
	var oldSite []byte
	if err := protected(sitePath, 0644); err == nil {
		oldSite, err = os.ReadFile(sitePath)
		if err != nil || !bytes.Equal(oldSite, site) {
			return errors.New("existing pgconsole Caddy site differs")
		}
	} else if _, statErr := os.Lstat(sitePath); !errors.Is(statErr, os.ErrNotExist) {
		return err
	}
	backupRoot := "/var/backups/job-hunter-pgconsole"
	if err := directory(backupRoot, 0700, 0); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(backupRoot, "activation-"+time.Now().UTC().Format("20060102T150405Z")+"-")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(backup, "Caddyfile"), previous, 0600, 0); err != nil {
		return err
	}
	if oldSite != nil {
		if err := writeFile(filepath.Join(backup, "site.caddy"), oldSite, 0600, 0); err != nil {
			return err
		}
	}
	defer func() {
		if result == nil {
			return
		}
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		restoreErr := writeFile(caddyPath, previous, 0644, 0)
		if oldSite != nil {
			restoreErr = errors.Join(restoreErr, writeFile(sitePath, oldSite, 0644, 0))
		} else {
			if err := os.Remove(sitePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				restoreErr = errors.Join(restoreErr, err)
			}
		}
		_, reloadErr := command(rollbackCtx, nil, "systemctl", "reload", "caddy")
		if errors.Join(restoreErr, reloadErr) != nil {
			result = fmt.Errorf("%w; restore Caddy manually from %s", result, backup)
		} else {
			result = fmt.Errorf("%w; previous Caddy configuration restored (backup: %s)", result, backup)
		}
	}()
	if err := writeFile(sitePath, site, 0644, 0); err != nil {
		return err
	}
	candidate := append([]byte(nil), previous...)
	line := "import " + sitePath
	found := false
	for _, existing := range strings.Split(string(previous), "\n") {
		if strings.TrimSpace(existing) == line {
			found = true
		}
	}
	if !found {
		candidate = append(candidate, []byte("\n"+line+"\n")...)
	}
	pending, err := os.CreateTemp("/etc/caddy", ".pgconsole-candidate-")
	if err != nil {
		return err
	}
	pendingPath := pending.Name()
	if err := pending.Close(); err != nil {
		return err
	}
	defer func() { _ = os.Remove(pendingPath) }()
	if err := writeFile(pendingPath, candidate, 0644, 0); err != nil {
		return err
	}
	if _, err := command(ctx, nil, "runuser", "-u", "caddy", "--", "caddy", "validate", "--config", pendingPath, "--adapter", "caddyfile"); err != nil {
		return err
	}
	if err := writeFile(caddyPath, candidate, 0644, 0); err != nil {
		return err
	}
	if _, err := command(ctx, nil, "systemctl", "reload", "caddy"); err != nil {
		return err
	}
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	for {
		if err := publicReady(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("HTTPS did not become ready")
		case <-time.After(3 * time.Second):
		}
	}
	if err := checkInstalled(ctx, true); err != nil {
		return err
	}
	if err := applicationReady(ctx); err != nil {
		return err
	}
	fmt.Println("pgconsole HTTPS activated; existing Job Hunter readiness is healthy. Caddy backup: " + backup)
	return nil
}

func dnsReady(ctx context.Context) error {
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, domain)
	if err != nil || len(addresses) == 0 {
		return errors.New("pgconsole DNS is not ready")
	}
	interfaces, err := net.InterfaceAddrs()
	if err != nil {
		return errors.New("cannot inspect local IP addresses")
	}
	for _, address := range addresses {
		found := false
		for _, local := range interfaces {
			ip, _, err := net.ParseCIDR(local.String())
			if err == nil && address.IP.Equal(ip) {
				found = true
			}
		}
		if !found {
			return errors.New("all pgconsole DNS addresses must point to this server")
		}
	}
	return nil
}

func publicReady(ctx context.Context) error {
	return healthy(ctx, "https://"+domain+"/api/auth/session")
}
func applicationReady(ctx context.Context) error {
	return healthy(ctx, "https://jh.zeropatience.net/health/ready")
}

func healthy(ctx context.Context, url string) error {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errors.New("cannot create health request")
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("HTTPS health request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errors.New("HTTPS health request was not successful")
	}
	return nil
}
