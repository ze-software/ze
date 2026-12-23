// Design: docs/contributing/running-commands.md -- "When the disk is full", the go-temp and system-temp rows
// Overview: storetrim.go -- trimStoresWith, which runs these rows after the test temp row
// Related: livetrim.go -- trimTempEntries, the judgement the three temp rows share

package scratch

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// The rows for the directories a go command falls back to, and the Go setting
// that names the first.
const (
	goTempStore     = "go-temp"
	systemTempStore = "system-temp"
	goTempKey       = "GOTMPDIR"
)

// fallbackTempRows answers the rows, untouched, of the directories a go
// command keeps its work directory in when it does not use le's own base: the
// GOTMPDIR this user set, and the system temp directory. le falls back to them
// when its base is unusable (gotoolchain.TestTempDir), and a go command
// started outside le uses them always, so a killed one leaves its work
// directory where the test temp row never looks.
//
// goTemp is what `go env GOTMPDIR` answered, empty when it is not set, and
// goTempErr why it could not be read. A directory an earlier row already
// trims, the test temp row included, is a skip that names that row.
func fallbackTempRows(testTemp StoreTrim, goTemp string, goTempErr error, systemTemp string) []StoreTrim {
	goRow := StoreTrim{Name: goTempStore, Path: goTemp}
	switch {
	case goTempErr != nil:
		goRow.Error = goTempErr.Error()
	case goTemp == "":
		goRow.Skipped = goTempKey + " is not set, so a go command outside le uses the " + systemTempStore + " row's directory"
	case !filepath.IsAbs(goTemp):
		goRow.Skipped = goTempKey + " is not an absolute path, so it names a different directory for each command; set it to an absolute path"
	default:
		skipSameDirectory(&goRow, testTemp)
	}
	systemRow := StoreTrim{Name: systemTempStore, Path: systemTemp}
	skipSameDirectory(&systemRow, testTemp)
	skipSameDirectory(&systemRow, goRow)
	return []StoreTrim{goRow, systemRow}
}

// skipSameDirectory makes row a skip when earlier trims the same directory,
// and an error when that cannot be told. An earlier row that is itself a skip
// or an error trims nothing, so it covers nothing.
func skipSameDirectory(row *StoreTrim, earlier StoreTrim) {
	if earlier.Skipped != "" {
		return
	}
	if earlier.Error != "" {
		return
	}
	same, err := SameDirectory(row.Path, earlier.Path)
	if err != nil {
		row.Error = err.Error()
		return
	}
	if same {
		row.Skipped = "the " + earlier.Name + " row already trims this directory"
	}
}

// trimFallbackTemp trims one fallback row. Its directory is not le's: other
// programs, and on Linux other users, keep files there. So it judges only
// what goWorkDirOwned answers for, and leaves the rest uncounted.
func trimFallbackTemp(ctx context.Context, row *StoreTrim, pass *livenessPass) {
	if row.Error != "" {
		return
	}
	trimTempEntries(ctx, row, pass, true)
}

// goWorkDirOwned answers whether an entry of a shared temp directory is a go
// command's work directory that this user owns: a real directory, never a
// link, named go-build and then digits only, which is how cmd/go names $WORK.
// A tool's own `go-build-cache` is not one.
func goWorkDirOwned(info fs.FileInfo) bool {
	if !info.IsDir() {
		return false
	}
	number, found := strings.CutPrefix(info.Name(), goBuildPrefix)
	if !found {
		return false
	}
	if number == "" {
		return false
	}
	if strings.Trim(number, "0123456789") != "" {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return int64(stat.Uid) == int64(os.Geteuid())
}

// goTempDir answers the GOTMPDIR a go command in this environment uses, from
// the environment or from `go env -w`, and "" when neither sets one.
func goTempDir(ctx context.Context) (string, error) {
	output, err := exec.CommandContext(ctx, "go", "env", goTempKey).Output()
	if err != nil {
		return "", fmt.Errorf("go env %s: %w", goTempKey, err)
	}
	return strings.TrimSpace(string(output)), nil
}
