// Design: docs/architecture/cli/plugin-modes.md -- install refuses a prefix that holds no Ze.
// Related: native.go -- ze install
// Related: cmd_install.go -- ze install local

package local

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	launcherExecuteBits = 0o111
	placementWhy        = "installation sets up the state and the service of a Ze that a release archive already placed, and it copies no program itself"
)

// requirePlacedZe refuses a prefix whose launcher, or the version the launcher
// starts, is absent. The installers never copy a binary, so without this check
// they would announce a command that does not exist. It changes nothing, and a
// caller MUST run it before its first change to the host.
func requirePlacedZe(prefix string) error {
	launcher := installlayout.LauncherPath(prefix)
	hasLauncher, err := isPlacedLauncher(launcher)
	if err != nil {
		return err
	}
	zeHome := installlayout.ZeHome(prefix)
	versions, err := installlayout.ListVersions(zeHome)
	if err != nil {
		return err
	}
	if hasLauncher && len(versions) > 0 {
		return nil
	}

	var problem textbuf.Buffer
	problem.Str("Ze is not in place under ").Str(prefix).Str(": ")
	if !hasLauncher {
		problem.Str("no launcher at ").Str(launcher)
	}
	if len(versions) == 0 {
		if !hasLauncher {
			problem.Str(" and ")
		}
		problem.Str("no version in ").Str(zeHome)
	}
	return opererr.New(problem.String(), placementWhy, placementFix(prefix))
}

func isPlacedLauncher(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, opererr.Wrap(err, "cannot inspect the launcher "+path,
			"installation must confirm that Ze is in place before it changes this host", "ze doctor")
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	return info.Mode().Perm()&launcherExecuteBits != 0, nil
}

// placementFix is the command that places Ze under prefix. Every member of an
// archive is stored below usr/local, so another prefix drops those two parts.
// The distribution owns / and /usr, so there the fix names /usr/local instead.
func placementFix(prefix string) string {
	prefix = filepath.Clean(prefix)
	switch prefix {
	case "/", distributionPrefix:
		return "sudo ze install local --prefix /usr/local"
	}
	var fix textbuf.Buffer
	if prefix == defaultPrefix {
		fix.Str("sudo tar -C / -xzf ")
	} else {
		quoted := nativeShellWord(prefix)
		fix.Str("sudo mkdir -p ").Str(quoted).
			Str(" && sudo tar -C ").Str(quoted).Str(" --strip-components=2 -xzf ")
	}
	return fix.Str("ze_<release>_").Str(runtime.GOOS).Byte('_').Str(runtime.GOARCH).Str(".tar.gz").String()
}

// placementNote says in a dry run what the real run would refuse. A dry run
// changes nothing, so it reports the refusal and still shows the paths.
func placementNote(prefix string) string {
	err := requirePlacedZe(prefix)
	if err == nil {
		return ""
	}
	var note textbuf.Buffer
	return note.Str("would refuse: ").Err(err).Byte('\n').String()
}
