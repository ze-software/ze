// Related: alltests.go -- integrationPackages, optionalPackages, excludedIntegrationPackages

package testqemu

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/population"
	"github.com/ze-software/ze/internal/le/test/buildtag"
	testintegration "github.com/ze-software/ze/internal/le/test/integration"
)

// treeRoot walks up from the working directory to the checkout holding go.mod.
func treeRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("read the working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod above %s", dir)
		}
		dir = parent
	}
}

// integrationTestPackages answers every package directory, relative to root and
// slash-separated, holding a _test.go file whose build constraint names the
// integration tag. The scan is buildtag's, which the docker-peers verb shares.
func integrationTestPackages(t *testing.T, root string) []string {
	t.Helper()

	packages, err := buildtag.Packages(root, "integration")
	if err != nil {
		t.Fatalf("scan the integration-tagged tests: %v", err)
	}
	return packages
}

// covered reports whether a package directory is reached by one of the go test
// patterns the run passes, honoring the `/...` suffix.
func covered(dir string, patterns []string) bool {
	for _, pattern := range patterns {
		p := strings.TrimPrefix(pattern, "./")
		if prefix, ok := strings.CutSuffix(p, "/..."); ok {
			if dir == prefix || strings.HasPrefix(dir, prefix+"/") {
				return true
			}
			continue
		}
		if dir == p {
			return true
		}
	}
	return false
}

// VALIDATES: every package holding an integration-tagged test is either named
// by the run or excluded with a written reason.
// PREVENTS: an integration test that compiles and executes nowhere.
//
// This is verifySuiteCoverage's guarantee for the other list in this file. That
// one derives its population from testfunctional.Suites, which is compiled in; this
// population lives in the tree, so the derivation is a walk and the guard is a
// test rather than a run-time refusal.
//
// It found 19 such packages on 2026-08-29, of 36 holding integration tests:
// cmd/ze/hub, chaos/peer, ike/dataplane, l2tp, l2tp/pppoeclient,
// telemetry/collector, core/dnsserver, core/smart, exabgp/bridge,
// flowexport/conntrack, flowexport/sampling, iface/dhcp, iface/netlink,
// iface/ra, ldp, ntp, ospf, static and trafficusage. Every one compiled under
// GOOS=linux -tags integration, so nothing announced their absence: the lint
// matrix type-checks that tag and no runner executed them.
func TestEveryIntegrationPackageIsNamed(t *testing.T) {
	root := treeRoot(t)

	found := integrationTestPackages(t, root)
	if len(found) == 0 {
		t.Fatal("no integration-tagged test package was found, so this test asserted nothing")
	}

	patterns := append(append([]string{}, integrationPackages...), optionalPackages...)
	holding := make(map[string]bool, len(found))
	named := make(map[string]bool, len(found))
	for _, dir := range found {
		holding[dir] = true
		if covered(dir, patterns) {
			named[dir] = true
		}
	}

	claim := population.Claim{
		Subject:         "integration-tagged test package",
		Population:      holding,
		Walked:          named,
		Excused:         excludedIntegrationPackages,
		UnexcusedReason: "NAMED BY NO RUNNER",
	}
	coverage, err := claim.Assess()
	if err != nil {
		t.Fatalf("integration package coverage: %v", err)
	}
	for _, dir := range coverage.Unexcused {
		t.Errorf("%s holds integration-tagged tests and no runner names it, so they execute nowhere; "+
			"add it to integrationPackages or give excludedIntegrationPackages a reason", dir)
	}
	// A stale exclusion is the half this test was blind to until 2026-09-02. An
	// entry whose package a runner now names, or whose package no longer holds
	// an integration-tagged test, is a statement nobody rechecked.
	for _, dir := range coverage.Healed {
		t.Errorf("excludedIntegrationPackages still names %s, which a runner now covers or which"+
			" holds no integration-tagged test; delete the entry", dir)
	}
}

// VALIDATES: every package the run names is a directory that exists.
// PREVENTS: a `go test` pattern that resolves to nothing, which is how
// "./cmd/ze/doctor" made every run print `FAIL ./cmd/ze/doctor [setup failed]`
// while the check it was supposed to run never executed.
//
// It asserts existence, NOT that the package holds an integration-tagged test.
// Naming a package here means "run this package inside the VM under -tags
// integration", and the two VPP backends, ./internal/plugins/firewall/vpp/...
// and ./internal/plugins/traffic/vpp/..., are the standing examples of
// legitimate entries whose tests carry only //go:build linux.
//
// That pair is also why TestEveryIntegrationPackageIsNamed cannot find them:
// it derives its population from //go:build integration, which neither carries,
// so a linux-only backend enters this list by hand or not at all. The traffic
// one did not, and its reply-timeout tests ran in no VM until 2026-08-29.
//
// optionalPackages is exempt: it is defined as added when the directory is
// there, so an absent one is its stated behavior rather than a stale entry.
func TestEveryNamedIntegrationPackageExists(t *testing.T) {
	root := treeRoot(t)

	for _, pattern := range integrationPackages {
		rel := strings.TrimSuffix(strings.TrimPrefix(pattern, "./"), "/...")
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("%s names %s, which the tree does not hold: %v", pattern, rel, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("%s names %s, which is not a directory", pattern, rel)
		}
	}
}

// VALIDATES: the iface package is in the guest's integration population, not
// excluded from it, and runs under the cap the `iface` row of
// `./le test integration` declares (testintegration.Table), not a second one.
// PREVENTS: its PPPoE client end-to-end tests reaching no verdict. They need
// Ze's original-resource PPP support, so on the hosted runner's kernel they
// skip and only this phase runs them, and the package outran the old guest-wide
// 120 s cap (the iface row's comment in gates.go), which kills the binary with
// no verdict.
func TestIfaceIntegrationRunsInTheGuest(t *testing.T) {
	const iface = "./internal/component/iface/..."
	if !slices.Contains(integrationPackages, iface) {
		t.Errorf("integrationPackages does not name %s; the iface integration tests then run nowhere", iface)
	}
	if reason, excluded := excludedIntegrationPackages[strings.TrimSuffix(strings.TrimPrefix(iface, "./"), "/...")]; excluded {
		t.Errorf("excludedIntegrationPackages holds the iface package (%s); the iface integration tests then run nowhere", reason)
	}

	var declared *testintegration.KernelSuite
	for _, action := range testintegration.Table() {
		if action.Verb == "iface" {
			declared = action.Kernel
		}
	}
	if declared == nil {
		t.Fatal("the iface row of `./le test integration` declares no kernel suite, so no cap for the package")
	}
	runs, err := vmFixture(t).integrationArgs()
	if err != nil {
		t.Fatalf("integrationArgs: %v", err)
	}
	carrying := 0
	for _, run := range runs {
		if !slices.Contains(run.Packages, iface) {
			continue
		}
		carrying++
		if run.Timeout != declared.Timeout {
			t.Errorf("the guest runs %s under %v, but its `./le test integration iface` row declares %v",
				iface, run.Timeout, declared.Timeout)
		}
		at := slices.Index(run.Argv, "-timeout")
		if at < 0 || at+1 >= len(run.Argv) || run.Argv[at+1] != testintegration.GoTestTimeout(declared.Timeout) {
			t.Errorf("the guest command for %s does not pass -timeout %s: %v",
				iface, testintegration.GoTestTimeout(declared.Timeout), run.Argv)
		}
	}
	if carrying != 1 {
		t.Errorf("%d guest integration commands run %s, want exactly 1", carrying, iface)
	}
}

// VALIDATES: the integration pass runs every package exactly once, in the
// command of its own cap, each command passing that cap, and states one
// planned phase per cap.
// PREVENTS: one cap for the whole pass returning, a package run twice or
// dropped when the pass splits by cap, and a cap's phase that runs without
// being planned, which would read as a phase nobody expected.
func TestEachIntegrationPackageRunsUnderItsOwnCap(t *testing.T) {
	runs, err := vmFixture(t).integrationArgs()
	if err != nil {
		t.Fatalf("integrationArgs: %v", err)
	}
	planned := plannedPhases()
	seen := map[string]int{}
	for _, run := range runs {
		if !slices.Contains(planned, integrationPhaseName(run.Timeout)) {
			t.Errorf("the pass runs a %v phase the run does not plan: %v", run.Timeout, planned)
		}
		at := slices.Index(run.Argv, "-timeout")
		if at < 0 || at+1 >= len(run.Argv) || run.Argv[at+1] != testintegration.GoTestTimeout(run.Timeout) {
			t.Errorf("the %v command does not pass its cap: %v", run.Timeout, run.Argv)
		}
		for _, pkg := range run.Packages {
			seen[pkg]++
			if limit := integrationTimeout(pkg); limit != run.Timeout {
				t.Errorf("%s runs in the %v command, but its cap is %v", pkg, run.Timeout, limit)
			}
		}
	}
	for _, pkg := range integrationPackages {
		if seen[pkg] != 1 {
			t.Errorf("%s runs in %d integration commands, want exactly 1", pkg, seen[pkg])
		}
	}
	if len(runs) < 2 {
		t.Errorf("the pass runs %d commands; the 600 s iface and gtsm caps and the %v default need at least 2",
			len(runs), integrationTimeoutDefault)
	}
}

// VALIDATES: AC-23 and R-12: no _test.go names both the docker and the
// integration tag, whatever the operators. The integration population runs in
// the QEMU guest, which has no Docker, and docker-peers selects only files that
// need docker. `docker && integration` needs both and runs nowhere; `docker ||
// integration` and `(docker && linux) || integration` need neither, so
// docker-peers never lists them and the guest skips them; `integration &&
// !docker` ties the file to both runners by negation. Each is a test that gates
// nothing, so a constraint naming both tags is refused outright.
// PREVENTS: a Docker test that compiles everywhere and runs nowhere.
func TestDockerTagNeverJoinsIntegration(t *testing.T) {
	refused, scanned := dockerIntegrationOverlap(t, treeRoot(t))
	if scanned == 0 {
		t.Fatal("no build-tagged test file was found, so this test asserted nothing")
	}
	for _, path := range refused {
		t.Errorf("%s has a //go:build constraint naming both the docker and the integration tag"+
			" (a negation such as `!docker` still counts, because it ties the file to both runners):"+
			" the integration population runs in the QEMU guest, which has no Docker, and"+
			" `./le test integration docker-peers` lists only files that need docker, so this file"+
			" gates nothing. Split it into a `//go:build docker` file and a `//go:build integration`"+
			" file", path)
	}

	// The negative case: a fixture tree holding files that name docker alone,
	// integration alone, or both under every operator shape. The check MUST
	// refuse exactly the files naming both, or the scan above proves nothing.
	fixture := t.TempDir()
	cases := map[string]string{
		"both_test.go":            "docker && integration",
		"docker_test.go":          "docker",
		"integration_test.go":     "integration",
		"notdocker_test.go":       "!docker",
		"integrationonly_test.go": "integration && !docker",
		"either_test.go":          "docker || integration",
		"linuxeither_test.go":     "(docker && linux) || integration",
		"negated_test.go":         "!docker && integration",
	}
	for name, constraint := range cases {
		dir := filepath.Join(fixture, "internal", "fixture")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		body := "//go:build " + constraint + "\n\npackage fixture\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refused, scanned = dockerIntegrationOverlap(t, fixture)
	if scanned != len(cases) {
		t.Fatalf("the fixture tree scanned %d tagged files, want %d", scanned, len(cases))
	}
	want := []string{
		"internal/fixture/both_test.go",
		"internal/fixture/either_test.go",
		"internal/fixture/integrationonly_test.go",
		"internal/fixture/linuxeither_test.go",
		"internal/fixture/negated_test.go",
	}
	slices.Sort(refused)
	if !slices.Equal(refused, want) {
		t.Errorf("the fixture tree refused %v, want exactly %v", refused, want)
	}
}

// dockerIntegrationOverlap answers the tagged test files under root whose
// constraint names both the docker and the integration tag, and how many
// tagged files it read.
func dockerIntegrationOverlap(t *testing.T, root string) ([]string, int) {
	t.Helper()
	files, err := buildtag.TestFiles(root)
	if err != nil {
		t.Fatalf("scan the tagged tests under %s: %v", root, err)
	}
	var refused []string
	for _, file := range files {
		if file.Names("docker") && file.Names("integration") {
			refused = append(refused, file.Path)
		}
	}
	return refused, len(files)
}
