// Design: docs/architecture/testing/tracked-build-gate.md -- content-addressed vendor cache and unpack serialization for export.Commit
//
// Related: export.go -- Commit, CommitBuildInputs, CommitExcluding, which call resolveVendorSymlink and acquireExportLock
// Related: ../../../../le -- export_commit, which shares cache/export-vendor/<tree-sha>

package export

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	// vendorCacheDir holds immutable read-only extractions of commit:vendor
	// keyed by the git tree SHA, under <repo>/cache/.
	vendorCacheDir = "export-vendor"
	// vendorCacheMax bounds how many distinct vendor tree SHAs stay cached
	// under cache/export-vendor/.
	vendorCacheMax = 4
	// exportLockFile serializes the git archive | tar unpack step across
	// concurrent commits so overlapping sessions do not contend on filesystem
	// metadata locks at the same time.
	exportLockFile = "export.lock"
	// lockPollInterval is how often a waiting process retries a non-blocking
	// flock while still honoring ctx cancellation.
	lockPollInterval = 25 * time.Millisecond
)

// resolveVendorSymlink returns an absolute directory holding commit's exact
// vendor/ tree that the caller can symlink into dest/vendor, skipping the
// ~132 MB vendor extraction:
//
//  1. When commit:vendor matches HEAD:vendor and repo/vendor has no uncommitted
//     changes, it returns repo/vendor directly (zero extra disk space).
//  2. Otherwise, when repo/cache exists as a directory, it materializes
//     commit:vendor once under repo/cache/export-vendor/<tree-sha> (keyed by
//     git's immutable tree object ID, never the working tree) and returns that
//     cached directory. Uncommitted edits under repo/vendor never disable this
//     shortcut and can never leak into an export.
//  3. Otherwise (no vendor tree in commit, no repo/cache directory, or cache
//     materialization failed), it returns ("", false) so the caller extracts
//     vendor/ from git archive directly.
func resolveVendorSymlink(ctx context.Context, repo, commit string) (string, bool) {
	commitTree, ok := gitTreeObject(ctx, repo, commit+":vendor")
	if !ok {
		return "", false
	}
	if canSymlinkWorkingVendor(ctx, repo, commitTree) {
		src, err := filepath.Abs(filepath.Join(repo, "vendor"))
		if err == nil {
			return src, true
		}
	}
	if !cacheDirExists(repo) {
		return "", false
	}
	cached, err := ensureCachedVendor(ctx, repo, commitTree)
	if err != nil {
		// refuse-by-default: guards Commit -- cache failure falls back to extracting vendor/ directly
		return "", false
	}
	return cached, true
}

// canSymlinkWorkingVendor reports whether commitTree matches HEAD:vendor and
// repo holds an unmodified working-tree vendor/ directory on disk.
func canSymlinkWorkingVendor(ctx context.Context, repo, commitTree string) bool {
	vendorDir := filepath.Join(repo, "vendor")
	info, err := os.Lstat(vendorDir)
	// refuse-by-default: guards resolveVendorSymlink -- no working-tree vendor directory to link
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return false
	}
	headTree, ok := gitTreeObject(ctx, repo, "HEAD:vendor")
	if !ok {
		return false
	}
	if commitTree != headTree {
		return false
	}
	return workingVendorClean(ctx, repo)
}

// ensureCachedVendor materializes the git tree vendorTree into
// <repo>/cache/export-vendor/<vendorTree> if absent and returns its absolute
// path. Concurrent callers serialize cold extraction on a lock file and publish
// the directory atomically by rename.
func ensureCachedVendor(ctx context.Context, repo, vendorTree string) (string, error) {
	if !isHexTreeID(vendorTree) {
		return "", fmt.Errorf("invalid vendor tree id %q", vendorTree)
	}
	cacheRoot := filepath.Join(repo, "cache", vendorCacheDir)
	target := filepath.Join(cacheRoot, vendorTree)
	if dirExists(target) {
		touchDir(target)
		return filepath.Abs(target)
	}
	if err := os.MkdirAll(cacheRoot, 0o750); err != nil {
		return "", fmt.Errorf("create vendor cache root: %w", err)
	}
	release, err := acquireFileLock(ctx, filepath.Join(cacheRoot, ".lock"))
	if err != nil {
		return "", err
	}
	defer release()

	if dirExists(target) {
		touchDir(target)
		return filepath.Abs(target)
	}

	tmpDir, err := os.MkdirTemp(cacheRoot, ".tmp-"+vendorTree+"-")
	if err != nil {
		return "", fmt.Errorf("create vendor cache staging dir: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	if err := streamGitArchive(ctx, repo, vendorTree, tmpDir, nil, false); err != nil {
		return "", fmt.Errorf("extract vendor tree %s: %w", vendorTree, err)
	}
	if err := os.Rename(tmpDir, target); err != nil {
		// Another process without this lock (such as the shell launcher) may
		// have published the exact same immutable tree concurrently.
		if !dirExists(target) {
			return "", fmt.Errorf("publish vendor cache %s: %w", vendorTree, err)
		}
	} else {
		cleanup = false
	}
	touchDir(target)
	pruneVendorCache(cacheRoot, vendorTree, vendorCacheMax)
	return filepath.Abs(target)
}

// pruneVendorCache removes the oldest cached vendor trees beyond keep, never
// removing active or lock/staging entries.
func pruneVendorCache(cacheRoot, active string, keep int) {
	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		return
	}
	type cachedEntry struct {
		name  string
		mtime time.Time
	}
	var cached []cachedEntry
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() {
			continue
		}
		if strings.HasPrefix(name, ".") {
			continue
		}
		if name == active {
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		cached = append(cached, cachedEntry{name: name, mtime: info.ModTime()})
	}
	// Reserve one slot for active.
	limit := max(keep-1, 0)
	if len(cached) <= limit {
		return
	}
	slices.SortFunc(cached, func(a, b cachedEntry) int {
		if b.mtime.After(a.mtime) {
			return 1
		}
		if a.mtime.After(b.mtime) {
			return -1
		}
		return strings.Compare(a.name, b.name)
	})
	for _, stale := range cached[limit:] {
		_ = os.RemoveAll(filepath.Join(cacheRoot, stale.name))
	}
}

// acquireExportLock serializes the unpack phase across concurrent commits when
// <repo>/cache resolves to an existing directory (including a symlinked cache/
// directory). Minimal repositories without a cache/ directory skip the lock so
// no untracked directory is created inside a fixture working tree.
func acquireExportLock(ctx context.Context, repo string) (func(), error) {
	if !cacheDirExists(repo) {
		return func() {}, nil
	}
	return acquireFileLock(ctx, filepath.Join(repo, "cache", exportLockFile))
}

// acquireFileLock takes an exclusive advisory flock on path, polling while
// honoring ctx cancellation so a bounded caller is never stuck past its
// deadline.
func acquireFileLock(ctx context.Context, path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // lock path is constructed under repo/cache
	if err != nil {
		return nil, fmt.Errorf("open export lock %s: %w", path, err)
	}
	for {
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // file descriptor fits an int
		if err == nil {
			return func() {
				_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) //nolint:gosec // file descriptor fits an int
				_ = file.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close()
			return nil, fmt.Errorf("flock %s: %w", path, err)
		}
		timer := time.NewTimer(lockPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = file.Close()
			return nil, fmt.Errorf("wait for export lock %s: %w", path, ctx.Err())
		case <-timer.C:
		}
	}
}

// cacheDirExists reports whether <repo>/cache resolves to an existing
// directory, following a symlink (Ze's checkout symlinks cache -> per-user
// cache directory).
func cacheDirExists(repo string) bool {
	info, err := os.Stat(filepath.Join(repo, "cache"))
	return err == nil && info.IsDir()
}

// dirExists reports whether path exists as a real directory (Lstat avoids
// trusting a dangling or unexpected symlink inside cache/export-vendor/).
func dirExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// touchDir updates path's modification time so LRU pruning keeps active caches.
func touchDir(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// isHexTreeID reports whether id is a valid 40- or 64-character lowercase hex
// git object id.
func isHexTreeID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	for i := range len(id) {
		c := id[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
