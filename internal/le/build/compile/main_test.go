package buildcompile

import (
	"os"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// TestMain keeps every build environment this package pins free of the
// developer's own temp dir: the toolchain sets GOTMPDIR on every Go command,
// and a pinned environment must depend neither on the developer's cache home
// nor on whether the temp dir is usable. No test here creates the user's real
// one. The process exits after the run, so nothing restores the resolver.
// internal/le/go/toolchain proves the GOTMPDIR entry itself
// (TestEveryGoCommandKeepsItsTempDirsOnTheTempDir).
func TestMain(m *testing.M) {
	_ = gotoolchain.SetTestTempDirForTest("")
	os.Exit(m.Run())
}
