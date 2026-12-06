// Design: docs/architecture/fleet-interface.md -- the zem fleet manager build
// Related: root_launcher_test.go -- the launcher fixture and fake binaries these tests reuse
//
// VALIDATES: the zem personality of the root ze script builds cmd/ze with its
// own tag line only, links no gated feature outside that line, creates its
// store once, and passes every other call to bin/zem with that store.
// PREVENTS: a protocol linked into the manager, a second copy of its tag list,
// and a later ./zem overwriting the hub config the operator changed.
package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// zeModule is the module path the manifest's relative package paths sit under.
const zeModule = "github.com/ze-software/ze"

// zemTagPrefix starts the one line of the root ze script that declares the
// build tags of zem.
const zemTagPrefix = "zem_tags="

// zemTags answers the build tags the root ze script gives zem. A script with
// no such line, or with two, fails the test: either one would leave the tests
// below checking a list the launcher does not build.
func zemTags(t *testing.T, root string) []string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(root, "ze"))
	if err != nil {
		t.Fatalf("read the root ze script: %v", err)
	}
	var declared []string
	for line := range strings.SplitSeq(string(script), "\n") {
		if value, ok := strings.CutPrefix(line, zemTagPrefix); ok {
			declared = append(declared, value)
		}
	}
	if len(declared) != 1 {
		t.Fatalf("the root ze script declares %s on %d lines, want exactly one", zemTagPrefix, len(declared))
	}
	tags := strings.Split(declared[0], ",")
	if slices.Contains(tags, "") {
		t.Fatalf("the root ze script's %s%s holds an empty tag", zemTagPrefix, declared[0])
	}
	return tags
}

// TestZemLinksOnlyItsOwnGates lists the dependencies of cmd/ze under the zem
// tags and refuses every package feature-gates.txt gates behind a tag zem does
// not carry. The gates come from the manifest, so a new protocol joins the
// check without an edit here.
//
// The fleet package and the sample registration must be linked. Without them
// the listing never reached the hub's fleet import, and the absences above
// would prove nothing.
func TestZemLinksOnlyItsOwnGates(t *testing.T) {
	root := personalityRepoRoot(t)
	// zem is a link to the ze script, so the two launchers keep one body.
	target, err := os.Readlink(filepath.Join(root, "zem"))
	if err != nil {
		t.Fatalf("the root zem is not a link to the ze script: %v", err)
	}
	if target != "ze" {
		t.Errorf("the root zem links to %q, want ze", target)
	}
	tags := zemTags(t, root)
	gates, err := repofeaturetags.Gates(root)
	if err != nil {
		t.Fatalf("read the feature manifest: %v", err)
	}
	if len(gates) == 0 {
		t.Fatal("feature-gates.txt declares no gate, so the check read nothing")
	}

	deps := personalityDeps(t, root, tags)
	for _, gate := range gates {
		if slices.Contains(tags, gate.Tag) {
			continue
		}
		gated := zeModule + "/" + gate.Package
		if slices.Contains(deps, gated) {
			t.Errorf("zem (%v) links %s, which feature-gates.txt gates behind %s", tags, gated, gate.Tag)
		}
	}
	for _, want := range []string{fleetUIImport, fleetSampleRegister} {
		if !slices.Contains(deps, want) {
			t.Errorf("zem (%v) does not link %s, so the fleet pages have no source", tags, want)
		}
	}
}

// fakeZemBinary stands in for bin/zem. It records each call, with its working
// directory and store, and acts the part of init and config import that the
// launcher depends on: init creates the store and reads its answers, and
// import keeps the file it was given. The directory is the physical one, as
// physicalDir answers it, because a temporary directory can sit under a link.
const fakeZemBinary = `#!/bin/sh
{
	printf 'call\n'
	printf 'cwd=%s\n' "$(pwd -P)"
	printf 'store=%s\n' "${ZE_CONFIG_DIR-unset}"
	for arg do
		printf 'arg=%s\n' "$arg"
	done
} >>"$ZE_EXEC_RECORD"
case "${1-}" in
init)
	mkdir -p "$ZE_CONFIG_DIR"
	cat >"$ZE_CONFIG_DIR/init.answers"
	;;
config)
	for arg do
		imported=$arg
	done
	cp "$imported" "$ZE_CONFIG_DIR/imported.conf"
	;;
esac
`

// TestZemFirstStartCreatesItsStoreOnce runs ./zem with no argument twice over
// a fixture whose bin/zem is fakeZemBinary. The first run initializes the
// store with a random password, imports the starter hub config with random
// secrets, saves the password, and starts the web interface from inside the
// store. The second run only starts it.
func TestZemFirstStartCreatesItsStoreOnce(t *testing.T) {
	root := personalityRepoRoot(t)
	fixture := launcherFixture(t, root, "zem")
	writeExecutable(t, filepath.Join(fixture, "bin", "zem"), fakeZemBinary)
	launcher := filepath.Join(fixture, "zem")
	store := filepath.Join(fixture, "tmp", "zem")
	record := filepath.Join(fixture, "exec.record")
	env := append(launcherEnv(), "ZE_EXEC_RECORD="+record)

	if code, stderr := launcherRun(t, fixture, launcher, env, nil); code != 0 {
		t.Fatalf("first ./zem exit = %d, want 0\n%s", code, stderr)
	}
	start := []string{"call", "cwd=" + physicalDir(t, store), "store=" + store, "arg=start", "arg=--web", "arg=7443", "arg=--insecure-web"}
	starter := filepath.Join(store, "zem-hub-starter.conf")
	caller := "cwd=" + physicalDir(t, fixture)
	assertLauncherRecord(t, record, slices.Concat(
		[]string{"call", caller, "store=" + store, "arg=init"},
		[]string{"call", caller, "store=" + store, "arg=config", "arg=import", "arg=--yes", "arg=--name", "arg=zem-hub.conf", "arg=" + starter},
		start,
	))

	saved := readZemFile(t, filepath.Join(store, "admin-password"))
	password := strings.TrimSuffix(saved, "\n")
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(password) {
		t.Errorf("admin-password holds %q, want 32 random hex digits", saved)
	}
	info, err := os.Stat(filepath.Join(store, "admin-password"))
	if err != nil {
		t.Fatalf("stat admin-password: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("admin-password mode = %v, want 0600", mode)
	}
	answers := readZemFile(t, filepath.Join(store, "init.answers"))
	if want := "admin\n" + password + "\n127.0.0.1\n7022\nzem-hub\n"; answers != want {
		t.Errorf("init read %q, want %q", answers, want)
	}

	imported := readZemFile(t, filepath.Join(store, "imported.conf"))
	for _, want := range []string{"port 7022;", "port 7790;", "port 7791;", "client edge-lon", "client edge-par"} {
		if !strings.Contains(imported, want) {
			t.Errorf("the starter hub config holds no %q:\n%s", want, imported)
		}
	}
	secrets := regexp.MustCompile(`secret "([^"]*)"`).FindAllStringSubmatch(imported, -1)
	distinct := map[string]bool{}
	for _, secret := range secrets {
		if !regexp.MustCompile(`^[0-9a-f]{48}$`).MatchString(secret[1]) {
			t.Errorf("the starter hub config holds secret %q, want 48 random hex digits", secret[1])
		}
		distinct[secret[1]] = true
	}
	if len(secrets) != 4 || len(distinct) != 4 {
		t.Errorf("the starter hub config holds %d secrets, %d distinct, want 4 distinct:\n%s", len(secrets), len(distinct), imported)
	}
	if _, err := os.Stat(starter); !os.IsNotExist(err) {
		t.Errorf("the starter hub config was left at %s after its import: %v", starter, err)
	}

	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if code, stderr := launcherRun(t, fixture, launcher, env, nil); code != 0 {
		t.Fatalf("second ./zem exit = %d, want 0\n%s", code, stderr)
	}
	assertLauncherRecord(t, record, start)
	if again := readZemFile(t, filepath.Join(store, "admin-password")); again != saved {
		t.Errorf("the second ./zem changed admin-password from %q to %q", saved, again)
	}
}

// TestZemRefusesAnUnfinishedStore leaves out the file a first start writes
// last, and expects ./zem to refuse the store with the command that replaces
// it, rather than start a daemon on whatever config init left.
func TestZemRefusesAnUnfinishedStore(t *testing.T) {
	root := personalityRepoRoot(t)
	fixture := launcherFixture(t, root, "zem")
	writeExecutable(t, filepath.Join(fixture, "bin", "zem"), fakeZemBinary)
	store := filepath.Join(fixture, "tmp", "zem")
	if err := os.MkdirAll(store, 0o700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(fixture, "exec.record")
	env := append(launcherEnv(), "ZE_EXEC_RECORD="+record)

	code, stderr := launcherRun(t, fixture, filepath.Join(fixture, "zem"), env, nil)
	if code != 1 {
		t.Fatalf("./zem over an unfinished store exit = %d, want 1\n%s", code, stderr)
	}
	if want := `rm -rf "` + store + `"`; !strings.Contains(stderr, want) {
		t.Errorf("the refusal does not name %s:\n%s", want, stderr)
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Errorf("./zem ran bin/zem over an unfinished store: %v", err)
	}
}

// TestZemPassesItsArgumentsWithItsStore runs ./zem with arguments and expects
// bin/zem to receive them unchanged, from the caller's directory, with the
// manager's store as its configuration directory whatever the caller set.
func TestZemPassesItsArgumentsWithItsStore(t *testing.T) {
	root := personalityRepoRoot(t)
	fixture := launcherFixture(t, root, "zem")
	writeExecutable(t, filepath.Join(fixture, "bin", "zem"), fakeZemBinary)
	store := filepath.Join(fixture, "tmp", "zem")
	record := filepath.Join(fixture, "exec.record")
	env := append(launcherEnv(), "ZE_EXEC_RECORD="+record, "ZE_CONFIG_DIR="+filepath.Join(fixture, "elsewhere"))

	code, stderr := launcherRun(t, fixture, filepath.Join(fixture, "zem"), env, []string{"show", "fleet", "devices"})
	if code != 0 {
		t.Fatalf("./zem show fleet devices exit = %d, want 0\n%s", code, stderr)
	}
	assertLauncherRecord(t, record, []string{"call", "cwd=" + physicalDir(t, fixture), "store=" + store, "arg=show", "arg=fleet", "arg=devices"})
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Errorf("./zem with arguments created the store: %v", err)
	}
}

// TestRootLauncherRefusesAnUnknownName runs the ze script under a third name
// and expects a refusal naming the two it answers to, before any build.
func TestRootLauncherRefusesAnUnknownName(t *testing.T) {
	root := personalityRepoRoot(t)
	fixture := launcherFixture(t, root, "ze")
	renamed := filepath.Join(fixture, "zx")
	if err := os.Rename(filepath.Join(fixture, "ze"), renamed); err != nil {
		t.Fatal(err)
	}

	code, stderr := launcherRun(t, fixture, renamed, launcherEnv(), nil)
	if code != 2 {
		t.Fatalf("the script run as zx exit = %d, want 2\n%s", code, stderr)
	}
	for _, want := range []string{"zx:", "ze or zem", filepath.Join(fixture, "zem")} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the refusal does not name %q:\n%s", want, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(fixture, "bin")); !os.IsNotExist(err) {
		t.Errorf("the script run as zx built something: %v", err)
	}
}

// physicalDir answers dir with every link resolved, the form pwd -P prints.
func physicalDir(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve %s: %v", dir, err)
	}
	return resolved
}

// readZemFile answers the contents of one file the fixture wrote.
func readZemFile(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path) //nolint:gosec // the test reads its own fixture
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(body)
}
