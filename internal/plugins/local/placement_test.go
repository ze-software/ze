// Design: docs/architecture/cli/plugin-modes.md -- install refuses a prefix that holds no Ze.

package local

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/paths"
)

const stagedRelease = "26.49.41"

// missingPlacements takes a complete prefix apart and answers the paths a
// refusal has to name.
var missingPlacements = map[string]func(t *testing.T, prefix string) []string{
	"nothing in place": func(t *testing.T, prefix string) []string {
		t.Helper()
		removePlaced(t, installlayout.LauncherPath(prefix))
		removePlaced(t, installlayout.ZeHome(prefix))
		return []string{installlayout.LauncherPath(prefix), installlayout.ZeHome(prefix)}
	},
	"no launcher": func(t *testing.T, prefix string) []string {
		t.Helper()
		removePlaced(t, installlayout.LauncherPath(prefix))
		return []string{installlayout.LauncherPath(prefix)}
	},
	"launcher not executable": func(t *testing.T, prefix string) []string {
		t.Helper()
		if err := os.Chmod(installlayout.LauncherPath(prefix), 0o644); err != nil {
			t.Fatal(err)
		}
		return []string{installlayout.LauncherPath(prefix)}
	},
	"no version": func(t *testing.T, prefix string) []string {
		t.Helper()
		removePlaced(t, installlayout.VersionDir(prefix, stagedRelease))
		return []string{installlayout.ZeHome(prefix)}
	},
}

func removePlaced(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
}

func assertPlacementRefusal(t *testing.T, output, prefix string, missing []string) {
	t.Helper()
	for _, path := range missing {
		if !strings.Contains(output, path) {
			t.Errorf("refusal does not name %s:\n%s", path, output)
		}
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	want := "fix: sudo mkdir -p '" + prefix + "' && sudo tar -C '" + prefix +
		"' --strip-components=2 -xzf ze_<release>_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	if last := lines[len(lines)-1]; last != want {
		t.Errorf("last line = %q, want %q", last, want)
	}
	if _, err := os.Lstat(filepath.Join(prefix, "etc")); !os.IsNotExist(err) {
		t.Errorf("refused install created the config directory: %v", err)
	}
}

// captureStderr answers what run wrote to os.Stderr.
func captureStderr(t *testing.T, run func()) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stderr")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = saved }()
	run()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// VALIDATES: `ze install local` refuses a prefix that lacks the launcher or a
// version before it creates the config directory.
// PREVENTS: a config directory for an installation that cannot start.
func TestInstallLocalRefusesPrefixWithoutZe(t *testing.T) {
	for name, remove := range missingPlacements {
		t.Run(name, func(t *testing.T) {
			prefix, _ := stageVersionedPrefix(t, stagedRelease)
			missing := remove(t, prefix)
			var code int
			output := captureStderr(t, func() { code = cmdInstall([]string{"--prefix", prefix}) })
			if code != exitError {
				t.Fatalf("install local=%d, want a refusal: %s", code, output)
			}
			assertPlacementRefusal(t, output, prefix, missing)
		})
	}
}

// VALIDATES: `ze install local` creates the config directory of a prefix that
// holds the launcher and a version.
// PREVENTS: the refusal reaching a complete installation.
func TestInstallLocalAcceptsPlacedZe(t *testing.T) {
	prefix, _ := stageVersionedPrefix(t, stagedRelease)
	if code := cmdInstall([]string{"--prefix", prefix}); code != exitOK {
		t.Fatalf("install local=%d", code)
	}
	configDir := paths.ConfigDirFromBinary(installlayout.LauncherPath(prefix))
	if _, err := os.Stat(configDir); err != nil {
		t.Fatalf("install local created no config directory: %v", err)
	}
}

// VALIDATES: the fix names the right command for each prefix the installer offers.
// PREVENTS: an operator extracting an archive into the distribution's own /usr.
func TestPlacementFixFollowsPrefix(t *testing.T) {
	archive := "ze_<release>_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	for prefix, want := range map[string]string{
		"/usr/local":  "sudo tar -C / -xzf " + archive,
		"/usr/local/": "sudo tar -C / -xzf " + archive,
		"/usr":        "sudo ze install local --prefix /usr/local",
		"/usr/":       "sudo ze install local --prefix /usr/local",
		"/":           "sudo ze install local --prefix /usr/local",
		"/opt/ze":     "sudo mkdir -p '/opt/ze' && sudo tar -C '/opt/ze' --strip-components=2 -xzf " + archive,
	} {
		if got := placementFix(prefix); got != want {
			t.Errorf("placementFix(%s) = %q, want %q", prefix, got, want)
		}
	}
}
