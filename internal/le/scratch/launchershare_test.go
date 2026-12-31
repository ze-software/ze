package scratch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// namedBuild writes bin/le-<name>/le with its own mode and age, ages the
// directory too, and answers the path of the build.
func namedBuild(t *testing.T, root, name, content string, mode fs.FileMode, age time.Duration) string {
	t.Helper()
	path := filepath.Join(gotoolchain.NamedLauncherDir(root, name), launcherBinary)
	stamp := time.Now().Add(-age)
	agedFile(t, path, stamp, 0)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	agedDir(t, filepath.Dir(path), stamp, 0)
	return path
}

// copyingClone stands in for the filesystem's clone where the test host may
// have none. It records each source, and gives the target neither the mode nor
// the time of the source, so the step has to set both.
func copyingClone(sources *[]string) func(source, target string) error {
	return func(source, target string) error {
		content, err := os.ReadFile(source) //nolint:gosec // a build this test wrote
		if err != nil {
			return err
		}
		*sources = append(*sources, source)
		return os.WriteFile(target, content, 0o600)
	}
}

// shareRow runs the sharing step over root.
func shareRow(t *testing.T, root string, operations buildOperations) StoreTrim {
	t.Helper()
	row := StoreTrim{Name: launcherShareStore, Path: filepath.Join(root, "bin")}
	shareLaunchers(t.Context(), root, &row, operations)
	return row
}

func readBuild(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path) //nolint:gosec // a build this test wrote
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func infoOf(t *testing.T, path string) fs.FileInfo {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// assertOnlyBuild fails when a build's directory holds anything but le.
func assertOnlyBuild(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != launcherBinary {
			t.Errorf("%s was left beside the build", filepath.Join(filepath.Dir(path), entry.Name()))
		}
	}
}

// VALIDATES: each identical named build becomes a clone of one kept file, with
// its own mode, its own modification time and its directory's time unchanged,
// and the row counts the builds and the bytes. A different build of the same
// size keeps its file.
// PREVENTS: sharing on size alone, and a sharing step that makes every build
// look used today, which would stop trimLaunchers from ever removing one.
func TestShareLaunchersReplacesIdenticalBuilds(t *testing.T) {
	root := t.TempDir()
	kept := namedBuild(t, root, "a", "same", 0o700, time.Hour)
	second := namedBuild(t, root, "b", "same", 0o755, 2*time.Hour)
	third := namedBuild(t, root, "c", "same", 0o700, 3*time.Hour)
	sameSize := namedBuild(t, root, "d", "diff", 0o700, time.Hour)
	otherSize := namedBuild(t, root, "e", "longer", 0o700, time.Hour)
	all := []string{kept, second, third, sameSize, otherSize}
	builds, directories := map[string]fs.FileInfo{}, map[string]fs.FileInfo{}
	for _, path := range all {
		builds[path] = infoOf(t, path)
		directories[path] = infoOf(t, filepath.Dir(path))
	}

	var sources []string
	row := shareRow(t, root, buildOperations{clone: copyingClone(&sources), hash: hashFile})

	if row.Shared != 2 || row.SharedBytes != 8 || row.Kept != 3 || row.EntriesRemoved != 0 || row.Error != "" || row.Skipped != "" {
		t.Errorf("row = %+v, want 2 builds and 8 bytes shared, 3 kept, none removed", row)
	}
	for _, path := range all {
		replaced := path == second || path == third
		after := infoOf(t, path)
		if os.SameFile(builds[path], after) == replaced {
			t.Errorf("%s: replaced = %v, want %v", path, !replaced, replaced)
		}
		if after.Mode() != builds[path].Mode() || !after.ModTime().Equal(builds[path].ModTime()) {
			t.Errorf("%s is %v %v, want its own %v %v", path, after.Mode(), after.ModTime(), builds[path].Mode(), builds[path].ModTime())
		}
		if got, want := infoOf(t, filepath.Dir(path)).ModTime(), directories[path].ModTime(); !got.Equal(want) {
			t.Errorf("the directory of %s is dated %v, want %v", path, got, want)
		}
		assertOnlyBuild(t, path)
	}
	for path, want := range map[string]string{kept: "same", second: "same", third: "same", sameSize: "diff", otherSize: "longer"} {
		if got := readBuild(t, path); got != want {
			t.Errorf("%s holds %q, want %q", path, got, want)
		}
	}
	report := trimReport{Automatic: storeTrimOn, Stores: []StoreTrim{row}}
	if text := report.Text(); !strings.Contains(text, "2 now sharing") {
		t.Errorf("the report does not say how many builds were shared:\n%s", text)
	}
}

// VALIDATES: with the real clone of this filesystem, builds that share their
// content stay independent when one is rewritten in place.
// PREVENTS: a hard link, under which one session's rewrite changes another's.
func TestSharedLaunchersStayIndependent(t *testing.T) {
	root := t.TempDir()
	first := namedBuild(t, root, "a", "same", 0o700, time.Hour)
	second := namedBuild(t, root, "b", "same", 0o700, time.Hour)
	row := shareRow(t, root, buildOperations{clone: cloneFile, hash: hashFile})
	if strings.Contains(row.Skipped, "cannot clone") {
		t.Skipf("this host's temporary directory has no clone: %s", row.Skipped)
	}
	if row.Shared != 1 || row.Error != "" {
		t.Fatalf("row = %+v, want 1 build shared", row)
	}
	if err := os.WriteFile(second, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readBuild(t, first); got != "same" {
		t.Errorf("rewriting one build changed the other to %q", got)
	}
	if got := readBuild(t, second); got != "mine" {
		t.Errorf("the rewritten build holds %q", got)
	}
}

// VALIDATES: a build that is rewritten, published again, or being built while
// the step works on it is left exactly as the session made it, nothing stays
// beside it, and the next trim shares it once it is quiet.
// PREVENTS: the trim putting an old build back over a new one.
func TestShareLaunchersLeavesAChangingBuildAlone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, build string)
		want   string
	}{
		{"rewritten in place", func(t *testing.T, build string) {
			t.Helper()
			if err := os.WriteFile(build, []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "mine"},
		{"published again", func(t *testing.T, build string) {
			t.Helper()
			staged := filepath.Join(filepath.Dir(build), launcherStagingPrefix+"1")
			if err := os.WriteFile(staged, []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(staged, build); err != nil {
				t.Fatal(err)
			}
		}, "mine"},
		{"being built", func(t *testing.T, build string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(filepath.Dir(build), launcherStagingPrefix+"1"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, "same"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			kept := namedBuild(t, root, "a", "same", 0o700, time.Hour)
			build := namedBuild(t, root, "b", "same", 0o700, time.Hour)
			var afterChange fs.FileInfo
			var sources []string
			copyBuild := copyingClone(&sources)
			row := shareRow(t, root, buildOperations{hash: hashFile, clone: func(source, target string) error {
				if err := copyBuild(source, target); err != nil {
					return err
				}
				if filepath.Dir(target) == filepath.Dir(build) {
					tc.change(t, build)
					afterChange = infoOf(t, build)
				}
				return nil
			}})
			if afterChange == nil {
				t.Fatal("the step never tried to share the build, so this proves nothing")
			}
			if row.Shared != 0 || row.Contended != build || row.Error != "" {
				t.Errorf("row = %+v, want nothing shared and %s named as contended", row, build)
			}
			if !os.SameFile(afterChange, infoOf(t, build)) {
				t.Error("the build was replaced after it changed")
			}
			if got := readBuild(t, build); got != tc.want {
				t.Errorf("the build holds %q, want %q", got, tc.want)
			}
			if exists(t, filepath.Join(filepath.Dir(build), shareStaging)) {
				t.Error("the staged clone was left behind")
			}
			assertOnlyBuild(t, kept)

			if err := removeIfPresent(filepath.Join(filepath.Dir(build), launcherStagingPrefix+"1")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(build, []byte("same"), 0o600); err != nil {
				t.Fatal(err)
			}
			if again := shareRow(t, root, buildOperations{clone: copyBuild, hash: hashFile}); again.Shared != 1 {
				t.Errorf("the next trim's row = %+v, want the quiet build shared", again)
			}
		})
	}
}

// VALIDATES: a filesystem without clones changes no file, is a skip that says
// so and exits 0, and costs one refused clone and no hash.
// PREVENTS: a fallback to a hard link or a plain copy, and reading every build
// each hour for nothing.
func TestShareLaunchersWithoutClonesChangesNothing(t *testing.T) {
	root := t.TempDir()
	first := namedBuild(t, root, "a", "same", 0o700, time.Hour)
	second := namedBuild(t, root, "b", "same", 0o700, time.Hour)
	before := map[string]fs.FileInfo{first: infoOf(t, first), second: infoOf(t, second)}
	calls := 0
	row := shareRow(t, root, buildOperations{
		clone: func(_, target string) error {
			calls++
			// FICLONE needs an open target, so a refusal leaves an empty one.
			if err := os.WriteFile(target, nil, 0o600); err != nil {
				return err
			}
			return errors.ErrUnsupported
		},
		hash: func(_ context.Context, path string) (string, error) {
			t.Errorf("%s was hashed though nothing here can be cloned", path)
			return "", nil
		},
	})
	if calls != 1 || row.Shared != 0 || row.Error != "" || !strings.Contains(row.Skipped, "cannot clone") {
		t.Errorf("%d clone calls, row = %+v; want 1 call and a skip that says the filesystem cannot clone", calls, row)
	}
	if code := (trimReport{Stores: []StoreTrim{row}}).verdict(); code != 0 {
		t.Errorf("verdict = %d, want 0", code)
	}
	for path, info := range before {
		if !os.SameFile(info, infoOf(t, path)) {
			t.Errorf("%s was replaced", path)
		}
		assertOnlyBuild(t, path)
	}
}

// VALIDATES: a later trim reads no build it already judged, and reads only the
// new one when a build arrives, which it shares with the recorded content.
// PREVENTS: the hourly trim hashing gigabytes of unchanged builds.
func TestShareLaunchersReadsAnUnchangedBuildOnce(t *testing.T) {
	root := t.TempDir()
	namedBuild(t, root, "a", "same", 0o700, time.Hour)
	namedBuild(t, root, "b", "same", 0o700, time.Hour)
	namedBuild(t, root, "c", "diff", 0o700, time.Hour)
	var sources, read []string
	operations := buildOperations{clone: copyingClone(&sources), hash: func(ctx context.Context, path string) (string, error) {
		read = append(read, path)
		return hashFile(ctx, path)
	}}
	if row := shareRow(t, root, operations); row.Shared != 1 || len(read) == 0 {
		t.Fatalf("first row = %+v after reading %v, want 1 build shared", row, read)
	}

	sources, read = nil, nil
	if row := shareRow(t, root, operations); row.Shared != 0 || row.Kept != 3 || row.Error != "" {
		t.Errorf("second row = %+v, want nothing left to share", row)
	}
	if len(read) != 0 || len(sources) != 0 {
		t.Errorf("the second trim read %v and cloned %v, want neither", read, sources)
	}

	added := namedBuild(t, root, "z", "same", 0o700, time.Hour)
	if row := shareRow(t, root, operations); row.Shared != 1 || row.Error != "" {
		t.Errorf("third row = %+v, want the new build shared", row)
	}
	for _, path := range read {
		if filepath.Dir(path) != filepath.Dir(added) {
			t.Errorf("%s was read again", path)
		}
	}
}

// VALIDATES: a step that runs out of time says so, exits 0, and leaves every
// build in place.
// PREVENTS: a bounded step that reports a full pass it did not make.
func TestShareLaunchersReportsItsTimeLimit(t *testing.T) {
	root := t.TempDir()
	first := namedBuild(t, root, "a", "same", 0o700, time.Hour)
	second := namedBuild(t, root, "b", "same", 0o700, time.Hour)
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	var sources []string
	row := StoreTrim{Name: launcherShareStore, Path: filepath.Join(root, "bin")}
	shareLaunchers(ended, root, &row, buildOperations{clone: copyingClone(&sources), hash: hashFile})
	if row.Unfinished == "" || row.Shared != 0 || row.Error != "" {
		t.Errorf("row = %+v, want it unfinished with nothing shared", row)
	}
	report := trimReport{Stores: []StoreTrim{row}}
	if code := report.verdict(); code != 0 || !strings.Contains(report.Text(), "unfinished") {
		t.Errorf("verdict = %d, want 0 and a report that says unfinished:\n%s", code, report.Text())
	}
	assertOnlyBuild(t, first)
	assertOnlyBuild(t, second)
}
