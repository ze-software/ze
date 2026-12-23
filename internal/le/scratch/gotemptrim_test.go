package scratch

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/procscan"
)

// TestTrimFallbackTempTakesOnlyDeadGoWorkDirs proves what a fallback temp row
// may remove from a directory other programs share.
//
// VALIDATES: an old go-build<digits> directory no process names is removed. A
// young one, and an old one a process names under another parent, are kept and
// counted. Every other entry, however old, is neither removed nor counted: a
// file, a link, another program's directory, and a name that only starts with
// go-build. A pass that cannot read the process table removes nothing.
// PREVENTS: the store trim deleting another program's files from the system
// temp directory, or the directory a long test executes from.
func TestTrimFallbackTempTakesOnlyDeadGoWorkDirs(t *testing.T) {
	now := time.Now()
	base := t.TempDir()
	old := goBuildIdleAge + time.Hour
	ancient := 100 * 24 * time.Hour
	dead := agedDir(t, filepath.Join(base, "go-build111"), now, old)
	young := agedDir(t, filepath.Join(base, "go-build222"), now, 30*time.Minute)
	running := agedDir(t, filepath.Join(base, "go-build333"), now, old)
	file := filepath.Join(base, "go-build444")
	agedFile(t, file, now, ancient)
	program := agedDir(t, filepath.Join(base, "com.example.app"), now, ancient)
	link := filepath.Join(base, "go-build555")
	if err := os.Symlink(program, link); err != nil {
		t.Fatal(err)
	}
	kept := []string{
		young, running, file, program, link,
		agedDir(t, filepath.Join(base, "TestKilled123"), now, ancient),
		agedDir(t, filepath.Join(base, "go-build"), now, ancient),
		agedDir(t, filepath.Join(base, "go-build-cache"), now, ancient),
		agedDir(t, filepath.Join(base, "go-build12x"), now, ancient),
	}
	processes := []procscan.Process{
		{PID: 10, Start: "x", Argv: []string{"/linked/elsewhere/go-build333/b001/pkg.test", "-test.timeout=0"}},
		{PID: 11, Start: "x", Argv: []string{"/linked/elsewhere/go-build1112/b001/pkg.test"}},
	}

	for _, blind := range []*livenessPass{
		{scope: procscan.ScopeAnswer{Scope: procscan.ProcessScopeIsolated, Reason: "in a container"}},
		{scope: hostScope(), scanError: "process scan: ps failed"},
	} {
		blind.now, blind.remove = now, refusingRemove(t)
		row := StoreTrim{Name: systemTempStore, Path: base}
		trimFallbackTemp(t.Context(), &row, blind)
		if row.Skipped == "" && row.Error == "" {
			t.Errorf("row without a process table = %+v, want it to say why it removed nothing", row)
		}
	}

	var removed []string
	row := StoreTrim{Name: systemTempStore, Path: base}
	trimFallbackTemp(t.Context(), &row, &livenessPass{
		now: now, scope: hostScope(), processes: processes, remove: recordingRemove(t, &removed),
	})
	if !slices.Equal(removed, []string{dead}) {
		t.Errorf("removed %v, want only %s", removed, dead)
	}
	for _, path := range kept {
		if !exists(t, path) {
			t.Errorf("%s was removed", path)
		}
	}
	if row.EntriesRemoved != 1 || row.Kept != 2 || row.Error != "" || row.Skipped != "" {
		t.Errorf("row = %+v, want 1 removed, 2 kept, no error and no skip", row)
	}
}

// TestFallbackTempRowsNameEachDirectoryOnce proves which directories the
// fallback rows cover.
//
// VALIDATES: each directory is trimmed by one row, compared through links; an
// unset or relative GOTMPDIR is a skip and an unreadable one an error; a test
// temp row that is a skip hides no directory.
// PREVENTS: a test temp base le refuses, while go falls back to a directory no
// row names and killed builds pile up there.
func TestFallbackTempRowsNameEachDirectoryOnce(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	refusedBase := StoreTrim{Name: testTempStore, Skipped: "the base is too long"}
	for _, tc := range []struct {
		name                   string
		testTemp               StoreTrim
		goTemp                 string
		goTempErr              error
		goSkip, goErr, sysSkip string
	}{
		{name: "le's base is unusable", testTemp: refusedBase, goTemp: first},
		{name: "GOTMPDIR is le's base", testTemp: StoreTrim{Name: testTempStore, Path: first}, goTemp: link, goSkip: testTempStore},
		{name: "GOTMPDIR is the system directory", testTemp: refusedBase, goTemp: second, sysSkip: goTempStore},
		{name: "GOTMPDIR unset", testTemp: refusedBase, goSkip: "not set"},
		{name: "GOTMPDIR relative", testTemp: refusedBase, goTemp: "tmp", goSkip: "absolute"},
		{name: "GOTMPDIR unreadable", testTemp: refusedBase, goTempErr: errors.New("no go"), goErr: "no go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := fallbackTempRows(tc.testTemp, tc.goTemp, tc.goTempErr, second)
			goRow, systemRow := rowNamed(t, rows, goTempStore), rowNamed(t, rows, systemTempStore)
			for _, check := range []struct{ what, got, want string }{
				{"go-temp skip", goRow.Skipped, tc.goSkip},
				{"go-temp error", goRow.Error, tc.goErr},
				{"system-temp skip", systemRow.Skipped, tc.sysSkip},
				{"system-temp error", systemRow.Error, ""},
			} {
				if check.want == "" && check.got != "" {
					t.Errorf("%s = %q, want none", check.what, check.got)
				}
				if !strings.Contains(check.got, check.want) {
					t.Errorf("%s = %q, want it to say %q", check.what, check.got, check.want)
				}
			}
		})
	}
}
