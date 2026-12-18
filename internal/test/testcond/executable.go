// Design: docs/contributing/testing.md -- a test binary another user can start
// Related: os.go -- OS-conditional test skipping helper

package testcond

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// ExecutableForAnyUser answers a copy of the running test binary that any user
// can start, removed when the test ends.
//
// A test that starts itself again under another uid cannot use os.Args[0].
// `go test` builds the binary below a directory os.MkdirTemp creates 0700
// (/tmp/go-build*), so only the user running go can reach it, and the fork
// answers "permission denied" before the child's first instruction. t.TempDir
// is 0700 above for the same reason, so the copy has a directory of its own.
func ExecutableForAnyUser(t testing.TB) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("name the running test binary: %v", err)
	}
	dir, err := os.MkdirTemp("", "ze-test-binary-")
	if err != nil {
		t.Fatalf("create a directory for the test binary: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("remove the copied test binary: %v", err)
		}
	})
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // another uid must reach the copy, and only the owner writes there
		t.Fatalf("let every user enter %s: %v", dir, err)
	}
	target := filepath.Join(dir, filepath.Base(self))
	if err := copyExecutable(target, self); err != nil {
		t.Fatalf("copy the test binary to %s: %v", target, err)
	}
	return target
}

// copyExecutable writes source's bytes to a new file every user can run.
func copyExecutable(target, source string) (err error) {
	in, err := os.Open(source) //nolint:gosec // the running test binary
	if err != nil {
		return err
	}
	defer in.Close()                                                          //nolint:errcheck // read-only
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755) //nolint:gosec // another uid must run the copy
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	// OpenFile's mode passes through the umask, so the mode is set again.
	return out.Chmod(0o755)
}
