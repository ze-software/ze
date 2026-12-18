package testcond

import (
	"os"
	"path/filepath"
	"testing"
)

// VALIDATES: the copy is the running test binary, and every user can enter its
// directory and run it.
// PREVENTS: a test that re-executes itself under another uid failing with
// "permission denied" below go test's own 0700 build directory.
func TestExecutableForAnyUserIsReachableByEveryUser(t *testing.T) {
	path := ExecutableForAnyUser(t)

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(self)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Size() != want.Size() {
		t.Errorf("the copy holds %d bytes, the running binary %d", got.Size(), want.Size())
	}
	if mode := got.Mode().Perm(); mode != 0o755 {
		t.Errorf("the copy's mode is %o, want 755", mode)
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if mode := dir.Mode().Perm(); mode != 0o755 {
		t.Errorf("the copy's directory mode is %o, want 755", mode)
	}
}
