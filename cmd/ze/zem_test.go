// Design: docs/architecture/fleet-interface.md -- the zem and zem-demo fleet manager builds
// Related: root_launcher_test.go -- the launcher fixture and fake binaries these tests reuse
//
// VALIDATES: the root zem and zem-demo scripts are scripts of their own, build
// cmd/ze with their own tag line only, link no gated feature outside that line
// (zem no sample estate, zem-demo the sample estate), create their store once
// on their own ports, and pass every other call to their binary with that store.
// PREVENTS: a protocol or the sample estate linked into the manager, a second
// copy of a tag list, a manager that is a link to another launcher, and a later
// start overwriting the hub config the operator changed.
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

// rootManager is one fleet manager launcher at the checkout root: the script,
// which is also the name of its binary under bin/ and of its store under tmp/,
// the line that declares its build tags, and the ports its starter config and
// start use.
type rootManager struct {
	name      string
	tagPrefix string
	sshPort   string
	hubPort   string
	fleetPort string
	webPort   string
}

// zemManager is the real manager, and zemDemoManager the one whose fleet pages
// show the sample estate. Their ports differ so both run at once.
var (
	zemManager = rootManager{
		name: "zem", tagPrefix: "zem_tags=",
		sshPort: "7022", hubPort: "7790", fleetPort: "7791", webPort: "7443",
	}
	zemDemoManager = rootManager{
		name: "zem-demo", tagPrefix: "zem_demo_tags=",
		sshPort: "7023", hubPort: "7792", fleetPort: "7793", webPort: "7444",
	}
	rootManagers = []rootManager{zemManager, zemDemoManager}
)

// managerTags answers the build tags the manager's root script declares. A
// script with no such line, or with two, fails the test: either one would leave
// the tests below checking a list the launcher does not build.
func managerTags(t *testing.T, root string, manager rootManager) []string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(root, manager.name))
	if err != nil {
		t.Fatalf("read the root %s script: %v", manager.name, err)
	}
	var declared []string
	for line := range strings.SplitSeq(string(script), "\n") {
		if value, ok := strings.CutPrefix(line, manager.tagPrefix); ok {
			declared = append(declared, value)
		}
	}
	if len(declared) != 1 {
		t.Fatalf("the root %s script declares %s on %d lines, want exactly one", manager.name, manager.tagPrefix, len(declared))
	}
	tags := strings.Split(declared[0], ",")
	if slices.Contains(tags, "") {
		t.Fatalf("the root %s script's %s%s holds an empty tag", manager.name, manager.tagPrefix, declared[0])
	}
	return tags
}

// TestRootManagersAreScriptsOfTheirOwn refuses a manager launcher that is a
// link, such as a link to the ze script choosing its personality by name, or
// that cannot be run.
func TestRootManagersAreScriptsOfTheirOwn(t *testing.T) {
	root := personalityRepoRoot(t)
	for _, manager := range rootManagers {
		info, err := os.Lstat(filepath.Join(root, manager.name))
		if err != nil {
			t.Fatalf("stat the root %s: %v", manager.name, err)
		}
		if !info.Mode().IsRegular() {
			t.Errorf("the root %s is not a regular file (mode %v), want a script of its own", manager.name, info.Mode())
			continue
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("the root %s is not executable (mode %v)", manager.name, info.Mode())
		}
	}
}

// managerDeps lists the dependencies of cmd/ze under the manager's tags and
// refuses every package feature-gates.txt gates behind a tag the manager does
// not carry. The gates come from the manifest, so a new protocol joins the
// check without an edit here. It answers the dependencies for the checks of
// the sample packages, which the manifest does not gate.
func managerDeps(t *testing.T, root string, manager rootManager) []string {
	t.Helper()
	tags := managerTags(t, root, manager)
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
			t.Errorf("%s (%v) links %s, which feature-gates.txt gates behind %s", manager.name, tags, gated, gate.Tag)
		}
	}
	// Without the fleet package the listing never reached the hub's fleet
	// import, and every absence checked here would prove nothing.
	if !slices.Contains(deps, fleetUIImport) {
		t.Errorf("%s (%v) does not link %s, so the listing never reached the fleet interface", manager.name, tags, fleetUIImport)
	}
	if !slices.Contains(deps, fleetSchemaImport) {
		t.Errorf("%s (%v) does not link %s, so it refuses the settings of the fleet interface", manager.name, tags, fleetSchemaImport)
	}
	return deps
}

// TestZemLinksOnlyItsOwnGates refuses, in the real manager, every gated package
// outside its tag line and both sample packages: zem serves the hub's own data
// or no fleet page, never the sample estate as if it were the estate.
func TestZemLinksOnlyItsOwnGates(t *testing.T) {
	root := personalityRepoRoot(t)
	deps := managerDeps(t, root, zemManager)
	if !slices.Contains(deps, fleetHistoryImport) {
		t.Errorf("zem does not link %s, so its fleet dashboards would lack hub history", fleetHistoryImport)
	}
	for _, sample := range fleetSamplePackages {
		if slices.Contains(deps, sample) {
			t.Errorf("zem links the sample package %s, so its fleet pages would show the sample as its estate", sample)
		}
	}
}

// TestZemDemoLinksOnlyItsOwnGates refuses, in the demo manager, every gated
// package outside its tag line, refuses the live hub history package, and
// requires both sample packages: without them the fleet pages have no source
// and are not mounted.
func TestZemDemoLinksOnlyItsOwnGates(t *testing.T) {
	root := personalityRepoRoot(t)
	deps := managerDeps(t, root, zemDemoManager)
	if slices.Contains(deps, fleetHistoryImport) {
		t.Errorf("zem-demo links the live history package %s, instead of the sample", fleetHistoryImport)
	}
	for _, sample := range fleetSamplePackages {
		if !slices.Contains(deps, sample) {
			t.Errorf("zem-demo does not link %s, so the fleet pages have no source", sample)
		}
	}
}

// fakeZemBinary stands in for a manager's binary. It records each call, with
// its working directory and store, and acts the part of init and config import
// that the launcher depends on: init creates the store and reads its answers,
// and import keeps the file it was given. The directory is the physical one, as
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

// TestZemFirstStartCreatesItsStoreOnce runs each manager with no argument twice
// over a fixture whose binary is fakeZemBinary. The first run initializes the
// store with a random password, imports the starter hub config with random
// secrets on the manager's ports, saves the password, and starts the web
// interface on the manager's port from inside the store. The second run only
// starts it.
func TestZemFirstStartCreatesItsStoreOnce(t *testing.T) {
	root := personalityRepoRoot(t)
	for _, manager := range rootManagers {
		t.Run(manager.name, func(t *testing.T) {
			fixture := launcherFixture(t, root, manager.name)
			writeExecutable(t, filepath.Join(fixture, "bin", manager.name), fakeZemBinary)
			launcher := filepath.Join(fixture, manager.name)
			store := filepath.Join(fixture, "tmp", manager.name)
			record := filepath.Join(fixture, "exec.record")
			env := append(launcherEnv(), "ZE_EXEC_RECORD="+record)

			if code, stderr := launcherRun(t, fixture, launcher, env, nil); code != 0 {
				t.Fatalf("first ./%s exit = %d, want 0\n%s", manager.name, code, stderr)
			}
			start := []string{"call", "cwd=" + physicalDir(t, store), "store=" + store, "arg=start", "arg=--web", "arg=" + manager.webPort, "arg=--insecure-web"}
			starter := filepath.Join(store, manager.name+"-hub-starter.conf")
			caller := "cwd=" + physicalDir(t, fixture)
			assertLauncherRecord(t, record, slices.Concat(
				[]string{"call", caller, "store=" + store, "arg=init"},
				[]string{"call", caller, "store=" + store, "arg=config", "arg=import", "arg=--yes", "arg=--name", "arg=" + manager.name + "-hub.conf", "arg=" + starter},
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
			if want := "admin\n" + password + "\n127.0.0.1\n" + manager.sshPort + "\n" + manager.name + "-hub\n"; answers != want {
				t.Errorf("init read %q, want %q", answers, want)
			}

			imported := readZemFile(t, filepath.Join(store, "imported.conf"))
			for _, want := range []string{
				"port " + manager.sshPort + ";", "port " + manager.hubPort + ";", "port " + manager.fleetPort + ";",
				"client edge-lon", "client edge-par",
			} {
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
				t.Fatalf("second ./%s exit = %d, want 0\n%s", manager.name, code, stderr)
			}
			assertLauncherRecord(t, record, start)
			if again := readZemFile(t, filepath.Join(store, "admin-password")); again != saved {
				t.Errorf("the second ./%s changed admin-password from %q to %q", manager.name, saved, again)
			}
		})
	}
}

// TestZemRefusesAnUnfinishedStore leaves out the file a first start writes
// last, and expects each manager to refuse the store with the command that
// replaces it, rather than start a daemon on whatever config init left.
func TestZemRefusesAnUnfinishedStore(t *testing.T) {
	root := personalityRepoRoot(t)
	for _, manager := range rootManagers {
		t.Run(manager.name, func(t *testing.T) {
			fixture := launcherFixture(t, root, manager.name)
			writeExecutable(t, filepath.Join(fixture, "bin", manager.name), fakeZemBinary)
			store := filepath.Join(fixture, "tmp", manager.name)
			if err := os.MkdirAll(store, 0o700); err != nil {
				t.Fatal(err)
			}
			record := filepath.Join(fixture, "exec.record")
			env := append(launcherEnv(), "ZE_EXEC_RECORD="+record)

			launcher := filepath.Join(fixture, manager.name)
			code, stderr := launcherRun(t, fixture, launcher, env, nil)
			if code != 1 {
				t.Fatalf("./%s over an unfinished store exit = %d, want 1\n%s", manager.name, code, stderr)
			}
			if want := `rm -rf "` + store + `" && "` + launcher + `"`; !strings.Contains(stderr, want) {
				t.Errorf("the refusal does not name %s:\n%s", want, stderr)
			}
			if _, err := os.Stat(record); !os.IsNotExist(err) {
				t.Errorf("./%s ran its binary over an unfinished store: %v", manager.name, err)
			}
		})
	}
}

// TestZemPassesItsArgumentsWithItsStore runs each manager with arguments and
// expects its binary to receive them unchanged, from the caller's directory,
// with the manager's store as its configuration directory whatever the caller
// set.
func TestZemPassesItsArgumentsWithItsStore(t *testing.T) {
	root := personalityRepoRoot(t)
	for _, manager := range rootManagers {
		t.Run(manager.name, func(t *testing.T) {
			fixture := launcherFixture(t, root, manager.name)
			writeExecutable(t, filepath.Join(fixture, "bin", manager.name), fakeZemBinary)
			store := filepath.Join(fixture, "tmp", manager.name)
			record := filepath.Join(fixture, "exec.record")
			env := append(launcherEnv(), "ZE_EXEC_RECORD="+record, "ZE_CONFIG_DIR="+filepath.Join(fixture, "elsewhere"))

			code, stderr := launcherRun(t, fixture, filepath.Join(fixture, manager.name), env, []string{"show", "fleet", "devices"})
			if code != 0 {
				t.Fatalf("./%s show fleet devices exit = %d, want 0\n%s", manager.name, code, stderr)
			}
			assertLauncherRecord(t, record, []string{"call", "cwd=" + physicalDir(t, fixture), "store=" + store, "arg=show", "arg=fleet", "arg=devices"})
			if _, err := os.Stat(store); !os.IsNotExist(err) {
				t.Errorf("./%s with arguments created the store: %v", manager.name, err)
			}
		})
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
