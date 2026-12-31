package buildmemorylibrary

import (
	"archive/tar"
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/zig"
)

// sourceDir is the committed library, seen from this package's folder.
var sourceDir = filepath.Join("..", "..", "..", "..", filepath.FromSlash(sourceRel))

// copySource puts the committed files into a folder a test may change.
func copySource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(sourceDir)); err != nil {
		t.Fatal(err)
	}
	return dir
}

// VALIDATES: AC-17 without a compiler. The committed libraries, their source and
// the record agree, and one changed byte in any of them is found and named.
// PREVENTS: a source that was edited and never built, and a committed binary
// that came from somewhere else.
func TestLibraryMatchesItsRecord(t *testing.T) {
	findings, err := judgeRecord(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("run `%s`:\n%s", updateFix, strings.Join(findings, "\n"))
	}

	for _, name := range []string{sourceName, scriptName, targets[0].library(), targets[1].library()} {
		t.Run(name, func(t *testing.T) {
			dir := copySource(t)
			path := filepath.Join(dir, name)
			content, err := os.ReadFile(path) //nolint:gosec // G304: the test's own copy
			if err != nil {
				t.Fatal(err)
			}
			content[len(content)/2] ^= 1
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
			findings, err := judgeRecord(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) != 1 || !strings.Contains(findings[0], name) {
				t.Errorf("one changed byte of %s gave %q", name, findings)
			}
		})
	}
}

// VALIDATES: the library imports the listed names of the C library alone, at
// versions the bundled glibc 2.39 and the hosts of the C tests have.
// PREVENTS: a compiler that adds a call of its own, such as memset, and a
// library that the loader refuses on the router.
func TestLibraryImportsOnlyListedSymbols(t *testing.T) {
	older := map[string][]string{
		"amd64": {"GLIBC_2.2.5", "GLIBC_2.14"},
		"arm64": {"GLIBC_2.17"},
	}
	names := []string{
		"__errno_location", "_exit", "dlsym", "fcntl", "memcpy", "pthread_once",
		"read", "strcmp", "strlen", "strncmp", "write",
	}
	for _, target := range targets {
		file := openLibrary(t, target)
		needed, err := file.ImportedLibraries()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(needed, []string{"libc.so.6"}) {
			t.Errorf("%s needs %v", target.library(), needed)
		}
		imports, err := file.ImportedSymbols()
		if err != nil {
			t.Fatal(err)
		}
		if len(imports) == 0 {
			t.Fatalf("%s imports nothing, so the reader looked at the wrong thing", target.library())
		}
		for _, symbol := range imports {
			allowed := older[target.arch]
			if symbol.Name == "dlsym" || symbol.Name == "pthread_once" {
				allowed = []string{"GLIBC_2.34"}
			}
			if !slices.Contains(names, symbol.Name) || !slices.Contains(allowed, symbol.Version) {
				t.Errorf("%s imports %s@%s", target.library(), symbol.Name, symbol.Version)
			}
		}
	}
}

// VALIDATES: the names the library exports are the calls that imports.go says it
// answers, and no name is in two lists.
// PREVENTS: a call that the census counts as answered and the library misses.
func TestLibraryExportsWhatItAnswers(t *testing.T) {
	for _, target := range targets {
		symbols, err := openLibrary(t, target).DynamicSymbols()
		if err != nil {
			t.Fatal(err)
		}
		var exported []string
		for _, symbol := range symbols {
			if symbol.Section != elf.SHN_UNDEF {
				exported = append(exported, symbol.Name)
			}
		}
		slices.Sort(exported)
		if !slices.Equal(exported, answered) {
			t.Errorf("%s exports %v\nand imports.go says it answers %v", target.library(), exported, answered)
		}
	}
	for _, name := range takesPath {
		if _, passed := passedOn[name]; passed || slices.Contains(answered, name) {
			t.Errorf("%s is in takesPath and in another list", name)
		}
	}
	for name := range passedOn {
		if slices.Contains(answered, name) {
			t.Errorf("%s is answered and passed on", name)
		}
	}
}

func openLibrary(t *testing.T, target target) *elf.File {
	t.Helper()
	file, err := elf.Open(filepath.Join(sourceDir, target.library()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	return file
}

// VALIDATES: with no zig, or with another version, both actions refuse, name the
// command that installs the pinned one, and write nothing.
// PREVENTS: a check that passes because it compiled nothing, and a library built
// by a compiler nobody pinned.
func TestLibraryBuildRefusesOtherZig(t *testing.T) {
	refusal := opererr.New("zig is not installed", "The memory library is compiled with it", zig.InstallCommand)
	for verb, action := range map[string]func(context.Context, string, findZig) (Report, error){
		updateVerb: update, checkVerb: check,
	} {
		t.Run(verb, func(t *testing.T) {
			dir := copySource(t)
			// A source that no longer matches: an action that went on would say so.
			if err := os.WriteFile(filepath.Join(dir, sourceName), []byte("changed"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := filesOf(t, dir)
			report, err := action(t.Context(), dir, func(context.Context) (string, error) { return "", refusal })
			if !errors.Is(err, refusal) {
				t.Fatalf("got %+v, %v, want the refusal", report, err)
			}
			if !strings.HasSuffix(err.Error(), "fix: "+zig.InstallCommand) {
				t.Errorf("the refusal does not end with the install command: %v", err)
			}
			if after := filesOf(t, dir); !slices.Equal(before, after) {
				t.Error("a refused action changed the folder")
			}
		})
	}
}

// filesOf answers the name and digest of each file directly in dir.
func filesOf(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, entry.Name())) //nolint:gosec // G304: the test's own copy
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, entry.Name()+" "+digest(content))
	}
	return files
}

// VALIDATES: a C test that failed, or that never ran, is a finding, and so is a
// program that ended badly after its tests.
// PREVENTS: a check that passes because the test program stopped early.
func TestCheckNamesEachCTestThatDidNotPass(t *testing.T) {
	all := make([]string, 0, len(checkTests))
	for _, test := range checkTests {
		all = append(all, "ok "+test)
	}
	if got := judgeCheck("memlib-amd64.so", all, nil); len(got) != 0 {
		t.Errorf("all tests passed, and the check found %q", got)
	}
	if got := judgeCheck("memlib-amd64.so", all, errors.New("exit status 3")); len(got) != 1 {
		t.Errorf("a program that ended badly gave %q", got)
	}
	failed := slices.Clone(all)
	failed[1] = "FAIL " + checkTests[1]
	if got := judgeCheck("memlib-amd64.so", failed, errors.New("exit status 1")); len(got) != 1 || !strings.Contains(got[0], checkTests[1]) {
		t.Errorf("one failed test gave %q", got)
	}
	if got := judgeCheck("memlib-amd64.so", nil, nil); len(got) != len(checkTests) {
		t.Errorf("a program that ran no test gave %q", got)
	}

	source, err := os.ReadFile(filepath.Join(sourceDir, filepath.FromSlash(checkName)))
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, match := range regexp.MustCompile(`"(TestLibrary\w+)"`).FindAllSubmatch(source, -1) {
		named = append(named, string(match[1]))
	}
	want := slices.Clone(checkTests)
	slices.Sort(named)
	slices.Sort(want)
	if !slices.Equal(named, want) {
		t.Errorf("check.c holds the tests %v, and the check expects %v", named, want)
	}
}

// VALIDATES: AC-19, the first half: each function of the C library that takes a
// path, and that a file of a bundle imports, is answered or left alone on
// purpose. It reads the bundles of this host's cache.
// PREVENTS: a new bundle whose program finds none of its files and says nothing.
func TestBundleImportsAreAllClassified(t *testing.T) {
	cache, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if named := os.Getenv("XDG_CACHE_HOME"); named == "" {
		cache = filepath.Join(cache, ".cache", "ze")
	} else {
		cache = filepath.Join(named, "ze")
	}
	archives, err := filepath.Glob(filepath.Join(cache, "*-bundle", "*", "*-bundle.tar.zst"))
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) == 0 {
		t.Skip("no program bundle is in the Ze cache of this host; `./le build vpp bundle` runs the same check on the one it builds")
	}
	for _, archive := range archives {
		unclassified, programs, err := bundleImports(archive)
		if err != nil {
			t.Fatal(err)
		}
		if programs == 0 {
			t.Errorf("%s holds no ELF file, so nothing was judged", archive)
		}
		if len(unclassified) != 0 {
			t.Errorf("%s:\n%s", archive, strings.Join(unclassified, "\n"))
		}
	}
}

// VALIDATES: a call that nobody classified is refused with its name and its file.
func TestBundleCheckNamesAnUnclassifiedCall(t *testing.T) {
	library, err := os.ReadFile(filepath.Join(sourceDir, targets[0].library()))
	if err != nil {
		t.Fatal(err)
	}
	archive := bundleOf(t, "lib/program.so", library)
	if err := CheckBundleImports(archive); err != nil {
		t.Fatalf("a file with no such call was refused: %v", err)
	}
	// strncmp has as many letters as scandir, and scandir takes a path.
	altered := bytes.ReplaceAll(library, []byte("\x00strncmp\x00"), []byte("\x00scandir\x00"))
	if bytes.Equal(altered, library) {
		t.Fatal("the library names no strncmp to alter")
	}
	err = CheckBundleImports(bundleOf(t, "lib/program.so", altered))
	if err == nil {
		t.Fatal("scandir was accepted")
	}
	if !strings.Contains(err.Error(), "scandir in lib/program.so") {
		t.Errorf("the refusal does not name the call and the file: %v", err)
	}
}

func bundleOf(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.tar.zst")
	file, err := os.Create(path) //nolint:gosec // G304: in the test's own folder
	if err != nil {
		t.Fatal(err)
	}
	stream, err := zstd.NewWriter(file)
	if err != nil {
		t.Fatal(err)
	}
	entries := tar.NewWriter(stream)
	headerErr := entries.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(content))})
	_, writeErr := entries.Write(content)
	if err := errors.Join(headerErr, writeErr, entries.Close(), stream.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}
