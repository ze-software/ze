// Design: docs/architecture/hub-architecture.md -- PID file lifecycle
// Related: main.go -- calls writePIDFile post-drop after eng.Start / removePIDFile at shutdown
//
// Writes `ze.pid.file` when set (operator-supplied path or YANG
// `environment { daemon { pid "..."; } }` plumbed by config.ApplyEnvConfig).
// Runs after the early privilege drop so both creation and shutdown removal
// execute under the daemon user; directories unwritable by that user fail
// closed with an operator error advising a daemon-writable directory.
// Refuses to overwrite an existing file (symlink attack defense).

package hub

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// writePIDFile creates the PID file named by ze.pid.file with the current PID.
// Returns (path, nil) when the file was written, ("", nil) when the env var is
// unset, or ("", err) on failure. Fails closed on permission / existence
// errors so the operator sees the problem at startup, returning an
// *opererr.Error when the parent directory is not writable by the daemon user.
func writePIDFile() (string, error) {
	path := env.Get("ze.pid.file")
	if path == "" {
		return "", nil
	}
	return writePIDFileWithOpener(path, os.OpenFile)
}

// writePIDFileWithOpener creates path with openFn and writes the current PID.
// Splitting the file-open call lets unit tests exercise the EACCES operator
// error even when running as uid 0, where the kernel bypasses 0500 directory
// permissions.
func writePIDFileWithOpener(path string, openFn func(string, int, os.FileMode) (*os.File, error)) (string, error) {
	// O_CREATE|O_EXCL|O_WRONLY refuses to overwrite an existing file;
	// this blocks a symlink-pointed-at-arbitrary-target attack and also
	// surfaces accidental concurrent starts.
	f, err := openFn(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", opererr.Wrap(err,
				fmt.Sprintf("create pid file %q", path),
				fmt.Sprintf("ze writes its PID file after dropping privileges, so %q must be writable by the daemon user", filepath.Dir(path)),
				"configure environment daemon pid in a directory writable by the daemon user, such as /run/ze/ze.pid",
			)
		}
		return "", fmt.Errorf("create pid file %q: %w", path, err)
	}
	pidCleanupFix := "remove " + path + " before restarting ze"
	pid := os.Getpid()
	var tb textbuf.Buffer
	if _, werr := f.WriteString(tb.Int(int64(pid)).Byte('\n').Slice()); werr != nil {
		if closeErr := f.Close(); closeErr != nil {
			warn := opererr.Wrap(closeErr,
				"warning: close pid file "+path+" after write failure",
				"a partial PID file could not be closed cleanly during startup cleanup",
				pidCleanupFix,
			)
			fmt.Fprintln(os.Stderr, warn.Error())
		}
		if rmErr := os.Remove(path); rmErr != nil {
			warn := opererr.Wrap(rmErr,
				"warning: remove pid file "+path+" after write failure",
				"a stale partial PID file will block the next ze start",
				pidCleanupFix,
			)
			fmt.Fprintln(os.Stderr, warn.Error())
		}
		return "", fmt.Errorf("write pid file %q: %w", path, werr)
	}
	if cerr := f.Close(); cerr != nil {
		if rmErr := os.Remove(path); rmErr != nil {
			warn := opererr.Wrap(rmErr,
				"warning: remove pid file "+path+" after close failure",
				"a stale PID file will block the next ze start",
				pidCleanupFix,
			)
			fmt.Fprintln(os.Stderr, warn.Error())
		}
		return "", fmt.Errorf("close pid file %q: %w", path, cerr)
	}
	return path, nil
}

// removePIDFile removes the PID file previously written by writePIDFile.
// Quietly ignores ENOENT (the file is already gone). Other errors are logged
// to stderr because the caller is on a shutdown path where recovery is not
// possible.
func removePIDFile(path string) {
	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "warning: remove pid file %q: %v\n", path, err)
	}
}
