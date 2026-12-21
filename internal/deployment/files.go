package deployment

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/haikoschol/job-hunter/internal/release"
)

const Root = "/opt/job-hunter"
const Queue = "/var/lib/job-hunter-webhook"

var errLocked = errors.New("another deployment is running")

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return f.Sync()
}

func Enqueue(dir, tag string) error {
	if !release.TagPattern.MatchString(tag) {
		return errors.New("invalid release tag")
	}
	path := filepath.Join(dir, "pending-"+tag)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		info, statErr := os.Lstat(path)
		if statErr == nil && info.Mode().IsRegular() {
			return syncDir(dir)
		}
		return errors.New("queue entry is not a regular file")
	}
	if err != nil {
		return err
	}
	err = f.Sync()
	err = errors.Join(err, f.Close())
	return errors.Join(err, syncDir(dir))
}

func lock(root string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(root, ".deploy.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLocked
		}
		return nil, err
	}
	return f, nil
}

func current(root string) (string, error) {
	return selected(root, "current")
}

func selected(root, name string) (string, error) {
	target, err := os.Readlink(filepath.Join(root, name))
	if err != nil {
		return "", err
	}
	tag := filepath.Base(target)
	if !release.TagPattern.MatchString(tag) || target != filepath.Join("releases", tag) {
		return "", errors.New("release link points outside the managed releases")
	}
	info, err := os.Lstat(filepath.Join(root, target))
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("current release directory is invalid")
	}
	return tag, nil
}

func selectRelease(root, tag string) error {
	return selectLink(root, "current", tag)
}

func selectLink(root, name, tag string) error {
	if !release.TagPattern.MatchString(tag) {
		return errors.New("invalid release selection")
	}
	path := filepath.Join(root, "."+name+"-new")
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink == 0 {
			return errors.New("temporary release link is not a symlink")
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Symlink(filepath.Join("releases", tag), path); err != nil {
		return err
	}
	defer func() { _ = os.Remove(path) }()
	if err := os.Rename(path, filepath.Join(root, name)); err != nil {
		return err
	}
	return syncDir(root)
}

func prune(root, active, previous string) error {
	dir := filepath.Join(root, "releases")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !release.TagPattern.MatchString(entry.Name()) || !entry.IsDir() ||
			entry.Name() == active || entry.Name() == previous {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		children, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, child := range children {
			if _, ok := assetNames[child.Name()]; !ok && child.Name() != "SHA256SUMS" {
				return fmt.Errorf("refusing to prune unexpected file in %s", entry.Name())
			}
			info, err := child.Info()
			if err != nil || !info.Mode().IsRegular() {
				return errors.New("refusing to prune unexpected release entry")
			}
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return syncDir(dir)
}
