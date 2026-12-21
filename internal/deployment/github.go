package deployment

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/haikoschol/job-hunter/internal/release"
)

const repository = "haikoschol/job-hunter"
const api = "https://api.github.com/repos/" + repository

var assetNames = map[string]string{
	"job-hunter":    "job-hunter-linux-amd64",
	"importer":      "importer-linux-amd64",
	"db-migrate":    "db-migrate-linux-amd64",
	"manifest.json": "manifest.json",
}

var errStale = errors.New("release is no longer the current main commit")

type github struct {
	client *http.Client
	apiURL string
}

type verifiedRelease struct {
	commit string
	assets map[string]int64
}

func newGitHub() github {
	return github{
		apiURL: api,
		client: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.Scheme != "https" {
				return errors.New("unsafe asset redirect")
			}
			return nil
		}},
	}
}

func (g github) get(ctx context.Context, url string, limit int64, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("cannot construct GitHub request")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "job-hunter-deploy")
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, errors.New("GitHub request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("GitHub response exceeds size limit or is incomplete")
	}
	return data, nil
}

func (g github) json(ctx context.Context, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, err := g.get(ctx, g.apiURL+path, 1024*1024, "application/vnd.github+json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("invalid GitHub API response")
	}
	return nil
}

func (g github) verify(ctx context.Context, tag string) (verifiedRelease, error) {
	var verified verifiedRelease
	if !release.TagPattern.MatchString(tag) {
		return verified, errors.New("invalid release tag")
	}
	var info struct {
		Tag       string `json:"tag_name"`
		Commit    string `json:"target_commitish"`
		Draft     bool   `json:"draft"`
		Preview   bool   `json:"prerelease"`
		Published string `json:"published_at"`
		Assets    []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := g.json(ctx, "/releases/tags/"+tag, &info); err != nil {
		return verified, err
	}
	if info.Draft || info.Preview || info.Published == "" || info.Tag != tag ||
		!release.CommitPattern.MatchString(info.Commit) || tag != "jh-"+info.Commit[:12] {
		return verified, errors.New("release is not a published stable release of its declared commit")
	}
	var ref struct {
		Object struct {
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"object"`
	}
	if err := g.json(ctx, "/git/ref/tags/"+tag, &ref); err != nil {
		return verified, err
	}
	if ref.Object.Type != "commit" || ref.Object.SHA != info.Commit {
		return verified, errors.New("release tag does not point to the declared commit")
	}
	if err := g.checkMain(ctx, info.Commit); err != nil {
		return verified, err
	}
	verified.commit = info.Commit
	verified.assets = make(map[string]int64)
	wanted := map[string]bool{"SHA256SUMS": true}
	for _, name := range assetNames {
		wanted[name] = true
	}
	for _, asset := range info.Assets {
		if !wanted[asset.Name] {
			continue
		}
		if asset.ID <= 0 || verified.assets[asset.Name] != 0 {
			return verified, errors.New("invalid or duplicate release asset")
		}
		verified.assets[asset.Name] = asset.ID
	}
	if len(verified.assets) != len(wanted) {
		return verified, errors.New("release assets are incomplete")
	}
	return verified, nil
}

func (g github) checkMain(ctx context.Context, commit string) error {
	var branch struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if err := g.json(ctx, "/branches/main", &branch); err != nil {
		return err
	}
	if branch.Commit.SHA != commit {
		return errStale
	}
	return nil
}

func checksums(data []byte) (map[string]string, error) {
	want := make(map[string]bool)
	for _, name := range assetNames {
		want[name] = true
	}
	result := make(map[string]string)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "  ")
		if len(fields) != 2 || !want[fields[1]] {
			return nil, errors.New("unexpected checksum entry")
		}
		digest, err := hex.DecodeString(fields[0])
		if err != nil || len(digest) != sha256.Size || result[fields[1]] != "" {
			return nil, errors.New("invalid or duplicate checksum")
		}
		result[fields[1]] = fields[0]
	}
	if scanner.Err() != nil || len(result) != len(want) {
		return nil, errors.New("incomplete checksums")
	}
	return result, nil
}

func (g github) download(ctx context.Context, root, tag string, verified verifiedRelease) (release.Manifest, error) {
	var manifest release.Manifest
	assetURL := func(name string) string {
		return g.apiURL + "/releases/assets/" + strconv.FormatInt(verified.assets[name], 10)
	}
	sums, err := g.get(ctx, assetURL("SHA256SUMS"), 4096, "application/octet-stream")
	if err != nil {
		return manifest, err
	}
	expected, err := checksums(sums)
	if err != nil {
		return manifest, err
	}
	dir, err := os.MkdirTemp(filepath.Join(root, "releases"), ".download-")
	if err != nil {
		return manifest, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, asset := range assetNames {
		limit := int64(128 * 1024 * 1024)
		mode := os.FileMode(0555)
		if name == "manifest.json" {
			limit, mode = 256*1024, 0444
		}
		path := filepath.Join(dir, name)
		if err := g.downloadFile(ctx, assetURL(asset), path, expected[asset], limit, mode); err != nil {
			return manifest, err
		}
		if name == "manifest.json" {
			manifest, err = release.ReadManifest(path)
			if err != nil || manifest.Commit != verified.commit {
				return manifest, errors.New("manifest does not match the verified release commit")
			}
		}
	}
	if err := writeSynced(filepath.Join(dir, "SHA256SUMS"), sums, 0444); err != nil {
		return manifest, err
	}
	if err := os.Chmod(dir, 0755); err != nil {
		return manifest, err
	}
	if err := syncDir(dir); err != nil {
		return manifest, err
	}
	destination := filepath.Join(root, "releases", tag)
	if info, err := os.Lstat(destination); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return manifest, errors.New("existing release is not a managed directory")
		}
		for name, asset := range assetNames {
			path := filepath.Join(destination, name)
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() || info.Size() > 128*1024*1024 {
				return manifest, errors.New("existing release has an invalid asset")
			}
			digest, err := fileDigest(path)
			if err != nil || digest != expected[asset] {
				return manifest, errors.New("refusing to replace an immutable release")
			}
		}
		return manifest, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return manifest, err
	}
	if err := os.Rename(dir, destination); err != nil {
		return manifest, err
	}
	return manifest, syncDir(filepath.Join(root, "releases"))
}

func (g github) downloadFile(ctx context.Context, url, path, digest string, limit int64, mode os.FileMode) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errors.New("cannot construct asset request")
	}
	req.Header.Set("User-Agent", "job-hunter-deploy")
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := g.client.Do(req)
	if err != nil {
		return errors.New("release asset download failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("asset download returned HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, limit+1))
	if err != nil || n > limit {
		return errors.New("release asset is too large or incomplete")
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("release asset checksum mismatch")
	}
	if err := f.Chmod(mode); err != nil {
		return err
	}
	return f.Sync()
}

func fileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func writeSynced(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Chmod(mode))
	err = errors.Join(err, f.Sync())
	return errors.Join(err, f.Close())
}
