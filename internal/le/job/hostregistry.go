// Design: docs/contributing/running-commands.md -- host-wide job slot registry across checkouts and worktrees

package job

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// RegistryDirKey overrides the job registry directory for tests or custom
// host-wide coordination roots. When unset, a checkout's tmp/.ze-jobs links
// to HostRegistryDir.
const RegistryDirKey = "ze.job.registry.dir"

var registryDirEntry = env.MustRegister(env.EnvEntry{
	Key:         RegistryDirKey,
	Type:        typeString,
	Default:     "",
	Description: "override the directory holding shared job slot entries",
	Private:     true,
})

// HostRegistryDir answers the durable per-user directory where every checkout
// and worktree on this host shares job slots: $XDG_STATE_HOME/ze/jobs, else
// $HOME/.local/state/ze/jobs.
func HostRegistryDir(environ []string) (string, error) {
	if xdg := envLookup(environ, "XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "ze", "jobs"), nil
	}
	home := envLookup(environ, "HOME")
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(home, ".local", "state", "ze", "jobs"), nil
}

// EnsureHostRegistry links root/tmp/.ze-jobs to HostRegistryDir so every
// worktree and checkout of ze on this host shares one admission pool.
//
// An existing symlink (including a dangling one inside a QEMU guest) is left
// untouched. A real directory with no live entries is moved aside before
// linking; one with active entries is left alone so live jobs are undisturbed.
func EnsureHostRegistry(root string, environ []string) error {
	if override := envLookup(environ, "ZE_JOB_REGISTRY_DIR"); override != "" {
		return os.MkdirAll(override, 0o700)
	}
	target, err := HostRegistryDir(environ)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}

	linkPath := filepath.Join(root, filepath.FromSlash(JobsDir))
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o750); err != nil {
		return err
	}

	info, err := os.Lstat(linkPath)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Symlink(target, linkPath)
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	if !info.IsDir() {
		return nil
	}
	if hasLiveJobEntry(root, linkPath) {
		return nil
	}

	var tb textbuf.Buffer
	stale := tb.Str(linkPath).Str(".stale-").
		Str(time.Now().UTC().Format("20060102T150405Z")).
		Byte('-').Int(int64(os.Getpid())).String()
	if renameErr := os.Rename(linkPath, stale); renameErr != nil {
		if after, statErr := os.Lstat(linkPath); statErr == nil && after.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		return renameErr
	}
	return os.Symlink(target, linkPath)
}

// hasLiveJobEntry reports whether dir holds any live or unreadable .job entry.
func hasLiveJobEntry(root, dir string) bool {
	listed, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	adm := &Admission{Root: root}
	for _, entry := range listed {
		if !strings.HasSuffix(entry.Name(), entrySuffix) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		held, ok := adm.readEntry(path)
		if !ok {
			return true
		}
		running, err := entryAlive(context.Background(), held)
		if err != nil || running {
			return true
		}
	}
	return false
}

// envLookup finds the last value of key in an os.Environ-style slice.
func envLookup(environ []string, key string) string {
	prefix := key + "="
	val := ""
	for _, item := range environ {
		if trimmed, ok := strings.CutPrefix(item, prefix); ok {
			val = trimmed
		}
	}
	return val
}

// formatInt64 formats v in base 10.
func formatInt64(v int64) string {
	return strconv.FormatInt(v, 10)
}
