package pgconsole

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

const (
	domain      = "pgconsole.jh.zeropatience.net"
	accountName = "job_hunter_pgconsole"
	configDir   = "/etc/job-hunter-pgconsole"
	installDir  = "/opt/job-hunter-pgconsole"
	caddyPath   = "/etc/caddy/Caddyfile"
	sitePath    = "/etc/caddy/job-hunter-pgconsole.caddy"
	psql        = "/usr/lib/postgresql/18/bin/psql"
)

//go:embed assets/*
var assets embed.FS

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Secret   string `json:"secret"`
}

func Run(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "--help" {
		fmt.Println("Usage (root, on server): job-hunter-pgconsole setup|start|check|check-public|activate|stop")
		return nil
	}
	if len(args) != 1 || os.Geteuid() != 0 || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("use --help; commands require root on the Linux/amd64 database server")
	}
	lock, err := os.OpenFile("/run/lock/job-hunter-pgconsole.lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return errors.New("cannot open pgconsole lock")
	}
	defer func() { _ = lock.Close() }()
	if info, err := lock.Stat(); err != nil || !info.Mode().IsRegular() {
		return errors.New("unsafe pgconsole lock")
	} else if stat, ok := info.Sys().(*syscall.Stat_t); !ok || stat.Uid != 0 {
		return errors.New("pgconsole lock must belong to root")
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another pgconsole command is running")
	}
	switch args[0] {
	case "setup":
		return setup(ctx)
	case "start":
		if _, err := installedCredentials(); err != nil {
			return err
		}
		if err := compose(ctx, "up", "-d", "--wait", "--wait-timeout", "90"); err != nil {
			return err
		}
		return checkInstalled(ctx, false)
	case "check":
		return checkInstalled(ctx, false)
	case "check-public":
		return checkInstalled(ctx, true)
	case "activate":
		return activate(ctx)
	case "stop":
		return compose(ctx, "stop")
	default:
		return errors.New("unknown command; use --help")
	}
}

func command(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8"}
	output, err := cmd.Output()
	if err != nil {
		// Subprocess errors can include credentials or production SQL output.
		return nil, fmt.Errorf("%s failed; inspect the service privately on the server", filepath.Base(name))
	}
	return bytes.TrimSpace(output), nil
}

func compose(ctx context.Context, args ...string) error {
	_, err := command(ctx, nil, "docker", append([]string{"compose", "--project-name", "job-hunter-pgconsole",
		"--env-file", configDir + "/runtime.env", "-f", installDir + "/compose.yaml"}, args...)...)
	return err
}

func database(ctx context.Context, sql []byte) ([]byte, error) {
	return command(ctx, sql, "runuser", "-u", "postgres", "--", psql, "-X", "-qAt", "-1",
		"-v", "ON_ERROR_STOP=1", "-h", "/var/run/postgresql", "-p", "5432", "-d", "job_hunter")
}

func setup(ctx context.Context) error {
	for _, tool := range []string{"docker", "runuser", "useradd", "getent", "id", "caddy", "systemctl", psql} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("missing prerequisite: %s", tool)
		}
	}
	options, err := command(ctx, nil, "docker", "info", "--format", "{{json .SecurityOptions}}")
	if err != nil {
		return err
	}
	if bytes.Contains(options, []byte("userns")) || bytes.Contains(options, []byte("rootless")) {
		return errors.New("PostgreSQL peer authentication requires Docker without UID remapping")
	}
	if _, err := command(ctx, nil, "docker", "compose", "version"); err != nil {
		return err
	}
	if info, err := os.Stat("/var/run/postgresql/.s.PGSQL.5432"); err != nil || info.Mode()&os.ModeSocket == 0 {
		return errors.New("PostgreSQL socket is unavailable")
	}
	role, err := database(ctx, []byte("SELECT 1 FROM pg_roles WHERE rolname='job_hunter_pgconsole';"))
	if err != nil {
		return err
	}
	_, credentialErr := os.Lstat(configDir + "/login.json")
	if len(role) != 0 && credentialErr != nil {
		return errors.New("refusing an unmanaged pgconsole database role")
	}
	account, err := user.Lookup(accountName)
	if err != nil {
		var missing user.UnknownUserError
		if !errors.As(err, &missing) {
			return errors.New("cannot inspect pgconsole account")
		}
		if _, err := command(ctx, nil, "useradd", "--system", "--user-group", "--home-dir", "/nonexistent",
			"--no-create-home", "--shell", "/usr/sbin/nologin", accountName); err != nil {
			return err
		}
		account, err = user.Lookup(accountName)
	}
	if err != nil {
		return errors.New("cannot look up pgconsole account")
	}
	group, err := user.LookupGroup(accountName)
	if err != nil || account.Uid == "0" || group.Gid == "0" || account.Gid != group.Gid || account.HomeDir != "/nonexistent" {
		return errors.New("unexpected pgconsole service account")
	}
	ids, err := command(ctx, nil, "id", "-G", accountName)
	if err != nil || string(ids) != group.Gid {
		return errors.New("pgconsole account must have only its dedicated group")
	}
	passwd, err := command(ctx, nil, "getent", "passwd", accountName)
	if err != nil || !strings.HasSuffix(string(passwd), ":/usr/sbin/nologin") {
		return errors.New("unexpected pgconsole login shell")
	}
	gid, err := strconv.Atoi(group.Gid)
	if err != nil {
		return errors.New("invalid pgconsole group")
	}
	for _, dir := range []string{configDir, installDir, "/usr/local/libexec"} {
		mode, ownerGroup := os.FileMode(0755), 0
		if dir == configDir {
			mode, ownerGroup = 0750, gid
		}
		if err := directory(dir, mode, ownerGroup); err != nil {
			return err
		}
	}
	var login credentials
	if errors.Is(credentialErr, os.ErrNotExist) {
		if _, err := os.Lstat(configDir + "/pgconsole.toml"); !errors.Is(err, os.ErrNotExist) {
			return errors.New("existing configuration without managed credentials; review privately")
		}
		login = credentials{Email: "admin@jh.zeropatience.net", Password: randomSecret(), Secret: randomSecret()}
		data, err := json.Marshal(login)
		if err != nil {
			return errors.New("cannot encode credentials")
		}
		if err := writeFile(configDir+"/login.json", data, 0600, 0); err != nil {
			return err
		}
	} else {
		login, err = loadCredentials()
		if err != nil {
			return err
		}
	}
	config := renderConfig(login)
	if current, err := os.ReadFile(configDir + "/pgconsole.toml"); err == nil && !bytes.Equal(current, config) {
		return errors.New("existing pgconsole configuration differs; review privately instead of overwriting")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot inspect pgconsole configuration")
	}
	files := []struct {
		path string
		data []byte
		mode os.FileMode
		gid  int
	}{
		{configDir + "/pgconsole.toml", config, 0640, gid},
		{configDir + "/login", []byte("URL: https://" + domain + "\nEmail: " + login.Email + "\nPassword: " + login.Password + "\n"), 0600, 0},
		{configDir + "/runtime.env", []byte("PGCONSOLE_UID=" + account.Uid + "\nPGCONSOLE_GID=" + group.Gid + "\n"), 0600, 0},
		{installDir + "/site.caddy", []byte(domain + " {\n\treverse_proxy 127.0.0.1:9876\n}\n"), 0644, 0},
	}
	composeFile, err := assets.ReadFile("assets/compose.yaml")
	if err != nil {
		return err
	}
	files = append(files, struct {
		path string
		data []byte
		mode os.FileMode
		gid  int
	}{installDir + "/compose.yaml", composeFile, 0644, 0})
	for _, file := range files {
		if err := writeFile(file.path, file.data, file.mode, file.gid); err != nil {
			return err
		}
	}
	sql, err := assets.ReadFile("assets/access.sql")
	if err != nil {
		return err
	}
	if _, err := database(ctx, sql); err != nil {
		return err
	}
	identity, err := command(ctx, nil, "runuser", "-u", accountName, "--", psql, "-X", "-qAt",
		"-h", "/var/run/postgresql", "-p", "5432", "-d", "job_hunter", "-c", "SELECT current_user")
	if err != nil || string(identity) != accountName {
		return errors.New("PostgreSQL peer authentication failed")
	}
	if err := compose(ctx, "config", "--quiet"); err != nil {
		return err
	}
	binaryPath, err := os.Executable()
	if err != nil {
		return err
	}
	binary, err := os.ReadFile(binaryPath)
	if err != nil {
		return err
	}
	if err := writeFile("/usr/local/libexec/job-hunter-pgconsole", binary, 0755, 0); err != nil {
		return err
	}
	fmt.Println("pgconsole prepared; login: /etc/job-hunter-pgconsole/login (root only). Use start, then activate after DNS is ready.")
	return nil
}

func randomSecret() string {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic("system random source unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(value[:])
}

func renderConfig(login credentials) []byte {
	quote := strconv.Quote
	return []byte(fmt.Sprintf(`[general]
external_url = %s

[general.banner]
text = "Job Hunter production — read-only access to live data."
color = "#dc2626"

[[connections]]
id = "job_hunter"
name = "Job Hunter production (read only)"
host = "/var/run/postgresql"
port = 5432
database = "job_hunter"
username = "job_hunter_pgconsole"
ssl_mode = "disable"
lock_timeout = "5s"
statement_timeout = "30s"

[auth]
jwt_secret = %s
signin_expiry = "8h"

[[users]]
email = %s
password = %s

[[iam]]
connection = "job_hunter"
permissions = ["read", "explain", "export"]
members = [%s]
`, quote("https://"+domain), quote(login.Secret), quote(login.Email), quote(login.Password), quote("user:"+login.Email)))
}

func loadCredentials() (credentials, error) {
	var login credentials
	if err := protected(configDir+"/login.json", 0600); err != nil {
		return login, err
	}
	data, err := os.ReadFile(configDir + "/login.json")
	if err != nil || len(data) > 4096 {
		return login, errors.New("cannot read pgconsole credentials")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&login); err != nil || login.Email != "admin@jh.zeropatience.net" || !secretValid(login.Password) || !secretValid(login.Secret) {
		return credentials{}, errors.New("invalid pgconsole credentials; review privately")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return credentials{}, errors.New("invalid credential file")
	}
	return login, nil
}

func secretValid(value string) bool {
	data, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(data) == 32
}

func protected(path string, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != mode {
		return errors.New("unexpected pgconsole file type or permissions: " + path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return errors.New("pgconsole installation must belong to root")
	}
	return nil
}

func directory(path string, mode os.FileMode, gid int) error {
	if info, err := os.Lstat(path); err == nil && !info.IsDir() {
		return errors.New("unexpected directory: " + path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(path, mode); err != nil {
		return err
	}
	if err := os.Chown(path, 0, gid); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func writeFile(path string, data []byte, mode os.FileMode, gid int) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("refusing non-regular file: " + path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".pgconsole-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, writeErr := f.Write(data)
	err = errors.Join(writeErr, f.Chown(0, gid), f.Chmod(mode), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
