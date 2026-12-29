// Design: docs/architecture/core-design.md -- exact subprocess contracts for component-group unit tests
package testunit

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/go/toolchain/toolchaintest"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

const fixtureTags = "ze_core ze_ai ze_anomaly ze_as112 ze_bfd ze_bgp ze_bmp ze_container ze_copp ze_cos ze_ddos ze_dhcpserver ze_exabgp ze_flowexport ze_geodns ze_gnmi ze_grpc ze_ike ze_isis ze_l2tp ze_ldp ze_lg ze_mcp ze_mpls ze_ntp ze_ospf ze_policyroute ze_pxe ze_radius ze_rest ze_rsvpte ze_ssh ze_tacacs ze_telemetry ze_trafficusage ze_vpp ze_vrrp ze_web"

// fixtureTestTemp is the GOTMPDIR TestMain makes every test run answer. No
// test creates it: the children that see it never call t.TempDir.
const fixtureTestTemp = "/fixture/.cache/zt"

func fixtureToolchain() gotoolchain.Toolchain {
	return gotoolchain.Toolchain{
		Root:        "/checkout",
		Features:    strings.Fields(strings.TrimPrefix(fixtureTags, "ze_core ")),
		GoToolchain: "go1.26.6",
		Procs:       8,
		Timeout:     "20m",
	}
}

// TestTablePinsEveryUnitGroup protects the producer's population, order,
// package patterns, reasons, and non-writing contract.
func TestTablePinsEveryUnitGroup(t *testing.T) {
	want := []Group{
		{Verb: "bgp", Pattern: "./internal/component/bgp/...", Race: true, Summary: "test the BGP component group",
			Why: "the BGP component group: reactor, fsm, wire, message, attribute (~1:30)"},
		{Verb: "core", Pattern: "./internal/core/...", Race: true, Summary: "test the core leaf libraries",
			Why: "the core leaf libraries every tier above depends on (~30s)"},
		{Verb: "plugins", Pattern: "./internal/plugins/...", Race: true, Summary: "test the system plugins",
			Why: "the system plugins: DHCP, NTP, static, firewall, the CLI verb providers (~40s)"},
		{Verb: "config", Pattern: "./internal/component/config/...", Race: true, Summary: "test the config pipeline",
			Why: "the YANG-modeled config pipeline: file, tree, resolve (~20s)"},
		{Verb: "cli", Pattern: "./internal/component/cli/...", Race: true, Summary: "test the CLI group",
			Why: "the CLI: modes, completion, diff, commit, dashboard (~10s)"},
		{Verb: "installer", Pattern: "./internal/install/...", Tags: []string{"ze_installer"}, GOOS: "linux", Summary: "test the installer initrd logic",
			Why: "the installer initrd's own logic behind the ze_installer tag: bootstrap, console, fault, rescue, initrd (~10s)"},
	}
	if got := Table(); !reflect.DeepEqual(got, want) {
		t.Fatalf("unit group table differs:\n got: %#v\nwant: %#v", got, want)
	}

	// The listing carries one row for each group, then `pkg`, which runs the
	// packages a line names, then `all`, which runs the groups and is therefore
	// not one of them (actions.go, Actions).
	list := Actions()
	if list.Area != Area || len(list.Actions) != len(want)+2 {
		t.Fatalf("action population is area %q with %d rows, want %q with %d", list.Area, len(list.Actions), Area, len(want)+2)
	}
	if pkg := list.Actions[len(want)]; pkg.Verb != pkgVerb || len(pkg.Parameters) != 6 {
		t.Errorf("the row after the groups is %#v, want %q with its six keywords", pkg, pkgVerb)
	}
	for index, row := range list.Actions {
		if index < len(want) && (row.Verb != want[index].Verb || row.Why != want[index].Why) {
			t.Errorf("action %d differs: %#v", index, row)
		}
		if row.Writes {
			t.Errorf("action %s claims to write", row.Verb)
		}
	}
	// The reason `all` prints is what a session reads before deciding the run
	// covers its work, so it is pinned here with the group reasons above it.
	wantWhy := "the whole checkout race-instrumented, then each group above whose build tags hide its tests from that run"
	last := list.Actions[len(list.Actions)-1]
	if last.Verb != allVerb || last.Why != wantWhy {
		t.Errorf("the listing ends with %#v, want %q reasoned %q", last, allVerb, wantWhy)
	}
}

// TestAllSweepsTheCheckoutThenTheTagGuardedGroups pins the population behind
// the one word a session runs and then reads as "the unit tests passed".
// VALIDATES: `all` runs the whole checkout, then each group whose own build
// tags compile its test files out of that run.
// PREVENTS: `all` narrowing to a list of component prefixes, which is the shape
// that answered green over every package outside them.
func TestAllSweepsTheCheckoutThenTheTagGuardedGroups(t *testing.T) {
	want := []Group{
		{Verb: "tree", Pattern: "./...", Race: true,
			Why: "every package of the checkout, race-instrumented, under the feature tag set"},
		{Verb: "installer", Pattern: "./internal/install/...", Tags: []string{"ze_installer"}, GOOS: "linux", Summary: "test the installer initrd logic",
			Why: "the installer initrd's own logic behind the ze_installer tag: bootstrap, console, fault, rescue, initrd (~10s)"},
	}
	got := allGroups()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the all sweep differs:\n got: %#v\nwant: %#v", got, want)
	}

	// A group naming a tag outside the feature manifest compiles its own test
	// files out of the whole-checkout run, so that run says nothing about them
	// and the sweep carries the group as well. Deriving the set from Tags is
	// what keeps a new tag-guarded group in the sweep with nobody remembering
	// to put it there.
	for _, group := range Table() {
		if len(group.Tags) == 0 {
			continue
		}
		if !slices.ContainsFunc(got, func(row Group) bool { return row.Verb == group.Verb }) {
			t.Errorf("group %q hides its tests behind %q, and the all sweep does not run it", group.Verb, group.Tags)
		}
	}
}

// TestAllCoversEveryGoDirectoryOfTheCheckout compares the population `all` runs
// against the directories the checkout holds, so a package no pattern selects
// is a red rather than a silent pass.
// VALIDATES: every Go source directory of the checkout is inside a pattern the
// `all` sweep runs.
// PREVENTS: `le test unit all` answering green over packages it never compiled.
// Six component prefixes did that to 38 of the 43 components, to every package
// under internal/le, internal/appliance, internal/test, pkg and cmd, and it
// took a spec whose two packages were outside all six to notice
// (plan/journal/gate-excludes-part-of-its-population.md, 2026-09-03).
func TestAllCoversEveryGoDirectoryOfTheCheckout(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("locate the checkout: %v", err)
	}
	scratch := filepath.Join(root, "tmp")

	rows := allGroups()
	patterns := make([]string, 0, len(rows))
	for _, group := range rows {
		patterns = append(patterns, group.Pattern)
	}

	seen := make(map[string]bool, goDirectoryFloor)
	uncovered := make([]string, 0)
	walk := func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path == root {
				return nil
			}
			// No pattern selects any of these, so their absence from the sweep
			// is not a hole. The go command itself skips a vendor directory, a
			// testdata directory, and any name starting with a dot or an
			// underscore. The checkout's tmp is the session scratch tree
			// (internal/le/scratch), which holds build output rather than
			// source and costs a walk of every artifact every session wrote.
			name := entry.Name()
			if path == scratch || name == "vendor" || name == "testdata" ||
				strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return fs.SkipDir
			}
			// A directory holding its own go.mod is a MODULE of its own, and
			// `go test ./...` stops at it, so no pattern here can select what is
			// under it and its contents are not this checkout's population.
			// third_party/gokrazy/modcache is one: it is a gitignored Go module cache of
			// 12,040 Go directories, present on a developer machine that has
			// built an appliance image and absent from every fresh clone and
			// every `git worktree add --detach` the gate materializes. Counting
			// it made this walk answer 14,334 here and 798 inside the gate for
			// one and the same commit.
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(entry.Name()) != ".go" {
			return nil
		}
		directory, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		directory = filepath.ToSlash(directory)
		if seen[directory] {
			return nil
		}
		seen[directory] = true
		if !covered(patterns, directory) {
			uncovered = append(uncovered, directory)
		}
		return nil
	}
	if err := filepath.WalkDir(root, walk); err != nil {
		t.Fatalf("walk the checkout: %v", err)
	}

	// A walk that found nothing would report every pattern as sufficient, so
	// the floor is what stops this test passing over an empty population.
	if len(seen) < goDirectoryFloor {
		t.Fatalf("the walk found %d Go directories under %s, want at least %d: this is not the checkout", len(seen), root, goDirectoryFloor)
	}
	if len(uncovered) != 0 {
		slices.Sort(uncovered)
		t.Errorf("`le test unit all` selects none of these %d Go directories, so it answers green without compiling them:\n%s",
			len(uncovered), strings.Join(uncovered, "\n"))
	}
}

// goDirectoryFloor is the smallest Go directory count this checkout can hold.
//
// The population is the COMMITTED tree: the walk above stops at a nested module
// and at a vendor, testdata, dotted or underscored name, which is what
// `go test ./...` selects too. That was 798 directories on 2026-09-13, measured
// both in the checkout and in a detached worktree of the same commit, and it
// only grows.
//
// The figure this constant carried until 2026-09-13 was 1800, a fifth of a
// 9026-directory count taken on 2026-09-03 in a checkout whose gitignored
// third_party/gokrazy/modcache contributed 12,040 of the directories. No worktree and no
// fresh clone can reach that floor, so the guard failed the gate on every run
// while passing on the machine that wrote it.
const goDirectoryFloor = 600

// covered answers whether any `go test` package pattern selects a directory,
// both spelled relative to the module root. A pattern ending in `...` selects
// the directory it names and every directory under it.
func covered(patterns []string, directory string) bool {
	for _, pattern := range patterns {
		prefix := strings.TrimSuffix(strings.TrimPrefix(pattern, "./"), "...")
		prefix = strings.TrimSuffix(prefix, "/")
		if prefix == "" || directory == prefix || strings.HasPrefix(directory, prefix+"/") {
			return true
		}
	}
	return false
}

// TestAllRefusesToRunBesideAGroup holds the other half of what `all` means.
// VALIDATES: `le test unit all core` is refused with code 2 and runs nothing,
// while `le test unit all` on its own still runs.
// PREVENTS: the group named beside `all` running twice, once inside the sweep
// `all` performs and once beside it. The same shape in `functional` runs the 24
// gating suites and then one more (leaction.Action.Alone).
func TestAllRefusesToRunBesideAGroup(t *testing.T) {
	tc := fixtureToolchain()
	var issued []string
	run := func(verb string, _ []string, _ string, _ []string, tally io.Writer) int {
		issued = append(issued, verb)
		_, _ = io.WriteString(tally, "ok  \tgithub.com/ze-software/ze/internal/core/env\t0.01s\n") //nolint:errcheck // test writer
		return 0
	}
	root := func() (string, error) { return tc.Root, nil }
	load := func(string) (gotoolchain.Toolchain, error) { return tc, nil }

	group := Table()[0].Verb
	for _, line := range [][]string{{allVerb, group}, {group, allVerb}} {
		answer, code := answer(line, root, load, run)
		if code != 2 {
			t.Errorf("%q answered %d, want 2", line, code)
		}
		if answer != nil {
			t.Errorf("%q answered a payload: %v", line, answer)
		}
	}
	if len(issued) != 0 {
		t.Errorf("the refused line ran %q", issued)
	}

	if _, code := answer([]string{allVerb}, root, load, run); code != 0 {
		t.Errorf("`le test unit all` on its own answered %d, want 0", code)
	}
	if len(issued) == 0 {
		t.Error("`le test unit all` on its own ran nothing")
	}
}

// TestAllRunsTheCheckoutThenTheTagGuardedGroups drives the word a session types
// down to the process runner and reads the argv that arrives there.
// VALIDATES: `le test unit all` issues one whole-checkout race command, then one
// command for each group whose build tags hide its tests from it, and answers
// the first failure's own code.
// PREVENTS: `all` running a list of component prefixes, which compiled five of
// the 43 components and nothing under internal/le, cmd or pkg, and still
// answered green (plan/journal/gate-excludes-part-of-its-population.md).
func TestAllRunsTheCheckoutThenTheTagGuardedGroups(t *testing.T) {
	tc := fixtureToolchain()
	type command struct {
		verb string
		argv []string
	}
	issued := make([]command, 0, 2)
	run := func(verb string, argv []string, _ string, _ []string, tally io.Writer) int {
		issued = append(issued, command{verb: verb, argv: slices.Clone(argv)})
		if verb == "installer" {
			return 5
		}
		_, _ = io.WriteString(tally, "ok  \tgithub.com/ze-software/ze/internal/core/env\t0.01s\n") //nolint:errcheck // test writer
		return 0
	}

	result, code := answer(
		[]string{allVerb},
		func() (string, error) { return tc.Root, nil },
		func(string) (gotoolchain.Toolchain, error) { return tc, nil },
		run,
	)
	if code != 5 {
		t.Fatalf("all answered %d, want the failing group's 5", code)
	}

	// The tag set is spelled out rather than asked of the toolchain, so this
	// assertion is about the argv this package builds.
	// TestFixtureTagsMatchTheFeatureManifest keeps that spelling current.
	installer := []string{"go", "test", "-timeout", "20m", "-tags", "ze_core ze_installer", "./internal/install/..."}
	if runtime.GOOS != "linux" {
		installer = []string{"go", "vet", "-tags", "ze_core ze_installer", "./internal/install/..."}
	}
	want := []command{
		{verb: "tree", argv: []string{"go", "test", "-timeout", "20m", "-tags", fixtureTags, "-race", "./..."}},
		{verb: "installer", argv: installer},
	}
	if !reflect.DeepEqual(issued, want) {
		t.Fatalf("the commands all issued differ:\n got: %#v\nwant: %#v", issued, want)
	}

	outer, ok := result.(leaction.Sweep)
	if !ok {
		t.Fatalf("all returned %T, want leaction.Sweep", result)
	}
	if len(outer.Ran) != 1 || outer.Ran[0].Verb != allVerb || !reflect.DeepEqual(outer.Failed, []string{allVerb}) {
		t.Fatalf("the outer sweep differs: %#v", outer)
	}
	inner, ok := outer.Ran[0].Answer.(leaction.Sweep)
	if !ok {
		t.Fatalf("the all row answered %T, want the sweep of what it ran", outer.Ran[0].Answer)
	}
	if !reflect.DeepEqual(inner.Failed, []string{"installer"}) {
		t.Errorf("the inner sweep failed %q, want the group that failed named", inner.Failed)
	}
}

// TestFixtureTagsMatchTheFeatureManifest keeps the argv assertions in this file
// honest. Each of them spells the tag set as fixtureTags rather than asking the
// toolchain to build it, which is what makes them assertions about the argv
// this package produces. That holds only while the fixture is the set the
// checkout declares, and feature-gates.txt is where it is declared.
func TestFixtureTagsMatchTheFeatureManifest(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("locate the checkout: %v", err)
	}
	features, err := repofeaturetags.DaemonTags(root)
	if err != nil {
		t.Fatalf("read the feature manifest: %v", err)
	}
	want := strings.Join(append([]string{"ze_core"}, features...), " ")
	if fixtureTags != want {
		t.Errorf("fixtureTags is stale against feature-gates.txt:\n got: %q\nwant: %q", fixtureTags, want)
	}
}

// TestBareCommandListsAndRunsNothing proves that typing the area name reads the
// surface instead of starting a test run.
// VALIDATES: `le test unit` answers the listing, reaches neither the checkout
// nor the toolchain nor the process runner, and names `all` as the run.
// PREVENTS: a developer opening the help and waiting on six race-instrumented
// suites (owner directive, 2026-09-02).
func TestBareCommandListsAndRunsNothing(t *testing.T) {
	resolveRoot := func() (string, error) {
		t.Error("the bare command read the checkout")
		return "/checkout", nil
	}
	loadToolchain := func(string) (gotoolchain.Toolchain, error) {
		t.Error("the bare command resolved the toolchain")
		return fixtureToolchain(), nil
	}
	run := func(string, []string, string, []string, io.Writer) int {
		t.Error("the bare command started a process")
		return 0
	}

	result, code := answer(nil, resolveRoot, loadToolchain, run)
	if code != 0 {
		t.Fatalf("the bare command answered %d, want 0", code)
	}
	listing, ok := result.(leaction.List)
	if !ok {
		t.Fatalf("the bare command returned %T, want leaction.List", result)
	}
	verbs := make([]string, 0, len(listing.Actions))
	for _, row := range listing.Actions {
		verbs = append(verbs, row.Verb)
	}
	want := append(groupVerbs(), pkgVerb, allVerb)
	if !reflect.DeepEqual(verbs, want) {
		t.Fatalf("the listing names %q, want %q", verbs, want)
	}
	for _, row := range listing.Actions {
		if row.Why == "" {
			t.Errorf("action %q states no reason, so the listing renders it blank", row.Verb)
		}
	}

	// The listing and the help hint are two surfaces on one command, and the
	// reader who typed `--help` never sees the listing, so both name the run.
	if !strings.HasSuffix(Subs(), "| "+allVerb) {
		t.Errorf("the help hint is %q, and it must end by naming %q", Subs(), allVerb)
	}
}

// TestNamedSweepPreservesSelectionOrder proves that an explicit selection is
// neither expanded to the default nor deduplicated.
// VALIDATES: selected test unit actions retain their order and repetitions.
// PREVENTS: applying the `all` expansion or deduplication to named actions.
func TestNamedSweepPreservesSelectionOrder(t *testing.T) {
	tc := fixtureToolchain()
	rows := table(tc, func(string, []string, string, []string, io.Writer) int {
		return 0
	}).Actions().Actions
	selected := []string{rows[2].Verb, rows[0].Verb, rows[2].Verb}
	called := make([]string, 0, len(selected))
	command := table(tc, func(name string, argv []string, _ string, _ []string, tally io.Writer) int {
		called = append(called, name)
		_, _ = io.WriteString(tally, "ok  \tgithub.com/ze-software/ze/internal/core/env\t0.01s\n") //nolint:errcheck // test writer
		return 0
	})

	if _, code := command.Sweep(selected, leaction.RunEveryAction); code != 0 {
		t.Fatalf("named sweep answered %d", code)
	}
	want := []string{Table()[2].Verb, Table()[0].Verb, Table()[2].Verb}
	if !reflect.DeepEqual(called, want) {
		t.Errorf("named sweep calls differ: got %q, want %q", called, want)
	}
}

// TestEachActionPinsArgvAndEnvironment proves that every package pattern runs
// with the full feature set, race detector, cgo, test temp dir and concurrency
// cap, and that the cross-targeted group carries its own tag, platform and
// command instead. The overrides are the environment's tail, compared whole,
// so an added or a lost entry (GOCACHE included) fails rather than shifting
// the window.
func TestEachActionPinsArgvAndEnvironment(t *testing.T) {
	tc := fixtureToolchain()
	// A root that exists, so Go answers its effective GOFLAGS and the
	// environment carries the -trimpath entry the check pins.
	tc.Root = t.TempDir()

	for _, group := range Table() {
		t.Run(group.Verb, func(t *testing.T) {
			wantEnvironment := []string{
				"GOCACHE=" + filepath.Join(tc.Root, "cache", "go-cache"),
				"GOLANGCI_LINT_CACHE=" + filepath.Join(tc.Root, "cache", "golangci-lint-cache"),
				"CGO_ENABLED=1",
				"GOTMPDIR=" + fixtureTestTemp,
				"GOMAXPROCS=8",
			}
			if group.GOOS != "" {
				// The detector needs cgo, which a cross build cannot have, so
				// the platform group runs without either and pins its GOOS.
				wantEnvironment = []string{
					"GOCACHE=" + filepath.Join(tc.Root, "cache", "go-cache"),
					"GOLANGCI_LINT_CACHE=" + filepath.Join(tc.Root, "cache", "golangci-lint-cache"),
					"CGO_ENABLED=0",
					"GOTMPDIR=" + fixtureTestTemp,
					"GOMAXPROCS=8",
					"GOOS=" + group.GOOS,
				}
			}
			var gotArgv, gotEnvironment []string
			run := func(name string, argv []string, root string, environment []string, tally io.Writer) int {
				if name != group.Verb {
					t.Errorf("runner received action %q, want %q", name, group.Verb)
				}
				if root != tc.Root {
					t.Errorf("runner root is %q, want %q", root, tc.Root)
				}
				gotArgv = slices.Clone(argv)
				gotEnvironment = slices.Clone(environment)
				_, _ = io.WriteString(tally, "ok  \tgithub.com/ze-software/ze/internal/core/env\t0.01s\n") //nolint:errcheck // test writer
				return 0
			}

			answer, code := table(tc, run).Answer([]string{group.Verb})
			if code != 0 {
				t.Fatalf("action answered %d, want 0", code)
			}
			report, ok := answer.(*PkgReport)
			if !ok || report.Action != group.Verb || report.Code != 0 {
				t.Fatalf("action report differs: %#v", answer)
			}

			wantArgv := []string{"go", "test", "-timeout", "20m", "-tags", fixtureTags, "-race", group.Pattern}
			if group.GOOS != "" {
				// A group whose platform is not the host is type-checked, and
				// a group naming its own tags takes the bare core set.
				wantArgv = []string{"go", "test", "-timeout", "20m", "-tags", "ze_core ze_installer", group.Pattern}
				if group.GOOS != runtime.GOOS {
					wantArgv = []string{"go", "vet", "-tags", "ze_core ze_installer", group.Pattern}
				}
			}
			if !reflect.DeepEqual(gotArgv, wantArgv) {
				t.Errorf("argv differs:\n got: %q\nwant: %q", gotArgv, wantArgv)
			}
			// The toolchain is the process's (stdpatch.Activate), so the action
			// pins no GOTOOLCHAIN of its own.
			if slices.Contains(gotEnvironment, "GOTOOLCHAIN="+tc.GoToolchain) {
				t.Errorf("environment pins GOTOOLCHAIN=%s; the toolchain is the process's", tc.GoToolchain)
			}
			toolchaintest.CheckEnvironmentTail(t, "environment", gotEnvironment, wantEnvironment, tc.Root)
		})
	}
}

// TestSweepRunsEveryGroupAndReturnsTheFirstFailure pins the sweep contract: every
// selected group runs, and the first non-zero status wins. It names the groups
// rather than typing `all`, which runs the whole checkout instead of them.
func TestSweepRunsEveryGroupAndReturnsTheFirstFailure(t *testing.T) {
	tc := fixtureToolchain()
	codes := map[string]int{
		"bgp":     0,
		"core":    7,
		"plugins": 3,
		"config":  0,
		"cli":     9,
	}
	called := make([]string, 0, len(codes))
	run := func(name string, argv []string, _ string, _ []string, tally io.Writer) int {
		called = append(called, name)
		code := codes[name]
		if code == 0 {
			_, _ = io.WriteString(tally, "ok  \tgithub.com/ze-software/ze/internal/core/env\t0.01s\n") //nolint:errcheck // test writer
		}
		return code
	}

	result, code := answer(
		groupVerbs(),
		func() (string, error) { return tc.Root, nil },
		func(string) (gotoolchain.Toolchain, error) { return tc, nil },
		run,
	)
	if code != 7 {
		t.Fatalf("sweep answered %d, want first failure 7", code)
	}
	wantOrder := groupVerbs()
	if !reflect.DeepEqual(called, wantOrder) {
		t.Fatalf("sweep call order differs: got %q, want %q", called, wantOrder)
	}
	report, ok := result.(leaction.Sweep)
	if !ok {
		t.Fatalf("sweep returned %T, want leaction.Sweep", result)
	}
	wantFailed := []string{"core", "plugins", "cli"}
	if !reflect.DeepEqual(report.Failed, wantFailed) {
		t.Errorf("failed groups differ: got %q, want %q", report.Failed, wantFailed)
	}
	if len(report.Ran) != len(wantOrder) {
		t.Fatalf("sweep reports %d runs, want %d", len(report.Ran), len(wantOrder))
	}
	for _, row := range report.Ran {
		pkgReport, ok := row.Answer.(*PkgReport)
		if !ok || row.Code != codes[row.Verb] || pkgReport.Code != row.Code {
			t.Errorf("structured report lost status for %s: %#v", row.Verb, row)
		}
	}
}

func groupVerbs() []string {
	groups := Table()
	verbs := make([]string, len(groups))
	for index, group := range groups {
		verbs[index] = group.Verb
	}
	return verbs
}

// TestAnswerFailsClosedBeforeStartingGo proves that an unreadable checkout or
// toolchain manifest cannot turn into a reduced test surface.
func TestAnswerFailsClosedBeforeStartingGo(t *testing.T) {
	runnerCalled := false
	run := func(string, []string, string, []string, io.Writer) int {
		runnerCalled = true
		return 0
	}

	result, code := answer(
		[]string{"core"},
		func() (string, error) { return "", errors.New("root unavailable") },
		func(string) (gotoolchain.Toolchain, error) { return fixtureToolchain(), nil },
		run,
	)
	if result != nil || code != 1 || runnerCalled {
		t.Fatalf("root failure returned answer=%#v code=%d runnerCalled=%v", result, code, runnerCalled)
	}

	result, code = answer(
		[]string{"core"},
		func() (string, error) { return "/checkout", nil },
		func(string) (gotoolchain.Toolchain, error) {
			return gotoolchain.Toolchain{}, errors.New("feature manifest unavailable")
		},
		run,
	)
	if result != nil || code != 1 || runnerCalled {
		t.Fatalf("toolchain failure returned answer=%#v code=%d runnerCalled=%v", result, code, runnerCalled)
	}
}

// TestRunnerStreamsTheGroupOutputAndPreservesStatus executes the real gaterun
// path against this test binary acting as Go. The fixture refuses a missing
// race flag, wrong package group, cgo setting, or concurrency cap.
func TestRunnerStreamsTheGroupOutputAndPreservesStatus(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test executable: %v", err)
	}
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatalf("create fixture bin: %v", err)
	}
	if err := os.Symlink(executable, filepath.Join(bin, "go")); err != nil {
		t.Fatalf("link fixture go: %v", err)
	}

	group := Table()[3]
	tc := gotoolchain.Toolchain{
		Root: root, Features: []string{"ze_fixture"}, GoToolchain: "go1.fixture", Procs: 3, Timeout: "41s",
	}
	t.Setenv("PATH", bin)
	t.Setenv("TESTUNIT_GO_FIXTURE", "1")
	t.Setenv("TESTUNIT_FIXTURE_PATTERN", group.Pattern)
	t.Setenv("TESTUNIT_FIXTURE_TIMEOUT", tc.Timeout)
	t.Setenv("TESTUNIT_FIXTURE_TAGS", tc.TestTags())
	t.Setenv("TESTUNIT_FIXTURE_GOCACHE", filepath.Join(root, "cache", "go-cache"))
	t.Setenv("TESTUNIT_FIXTURE_PROCS", "3")
	t.Setenv("TESTUNIT_FIXTURE_CODE", "23")

	var answer any
	var code int
	stdout, stderr := captureOutput(t, func() {
		answer, code = table(tc, runGroupStream).Answer([]string{group.Verb})
	})
	if code != 23 {
		t.Fatalf("runner answered %d, want 23", code)
	}
	report, ok := answer.(*PkgReport)
	if !ok || report.Code != 23 || report.Action != group.Verb {
		t.Fatalf("runner report differs: %#v", answer)
	}
	if want := "unit fixture stdout: " + group.Pattern + "\n"; stdout != want {
		t.Errorf("stdout differs:\n got: %q\nwant: %q", stdout, want)
	}
	wantStderr := "==> " + group.Verb + "\nunit fixture stderr: " + group.Pattern + "\n"
	if stderr != wantStderr {
		t.Errorf("stderr differs:\n got: %q\nwant: %q", stderr, wantStderr)
	}
}

// TestAUnitGroupThatRanNoTestIsNotAPass proves AC-4: a unit group whose go test
// exits 0 with zero passed packages answers outcomeNoTestRan and exit 1.
func TestAUnitGroupThatRanNoTestIsNotAPass(t *testing.T) {
	tc := fixtureToolchain()
	run := func(_ string, _ []string, _ string, _ []string, tally io.Writer) int {
		_, _ = io.WriteString(tally, "?   \tgithub.com/ze-software/ze/internal/core/empty\t[no test files]\n") //nolint:errcheck // test writer
		return 0
	}
	result, code := table(tc, run).Answer([]string{"core"})
	if code != 1 {
		t.Fatalf("zero-passed unit group answered exit %d, want 1", code)
	}
	report, ok := result.(*PkgReport)
	if !ok {
		t.Fatalf("answered %T, want *PkgReport", result)
	}
	if report.Outcome != outcomeNoTestRan {
		t.Fatalf("Outcome = %v, want outcomeNoTestRan", report.Outcome)
	}
	if !strings.Contains(report.Text(), "no test ran") {
		t.Fatalf("Text() missing no test ran:\n%s", report.Text())
	}
}

// TestACrossTargetedGroupAnswersVet proves AC-4's survivor: a cross-targeted
// group (GOOS != host GOOS, e.g. installer on darwin or non-matching host) runs
// go vet and stays green under the vet outcome with zero package test lines.
func TestACrossTargetedGroupAnswersVet(t *testing.T) {
	otherOS := "linux"
	if runtime.GOOS == "linux" {
		otherOS = "darwin"
	}
	tc := fixtureToolchain()
	cross := Group{
		Verb:    "installer",
		Pattern: "./internal/install/...",
		GOOS:    otherOS,
		Tags:    []string{"ze_installer"},
		Summary: "check installer group",
		Why:     "cross-targeted installer vet test",
	}
	run := func(_ string, argv []string, _ string, _ []string, _ io.Writer) int {
		if len(argv) < 2 || argv[1] != "vet" {
			t.Errorf("cross-targeted group ran %v, want go vet", argv)
		}
		return 0
	}
	area := leaction.New(Area, actionsFor(tc, []Group{cross}, run)...)
	result, code := area.Answer([]string{"installer"})
	if code != 0 {
		t.Fatalf("cross-targeted vet group answered %d, want 0", code)
	}
	report, ok := result.(*PkgReport)
	if !ok {
		t.Fatalf("answered %T, want *PkgReport", result)
	}
	if !report.Vet || report.Outcome != outcomeRan {
		t.Fatalf("report Vet=%v Outcome=%v, want true/ran", report.Vet, report.Outcome)
	}
	if !strings.Contains(report.Text(), "vet") {
		t.Fatalf("Text() missing vet:\n%s", report.Text())
	}
}

func captureOutput(t *testing.T, action func()) (string, string) {
	t.Helper()
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		t.Fatalf("open stdout capture: %v", err)
	}
	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		t.Fatalf("open stderr capture: %v", err)
	}
	oldStdout, oldStderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdoutWriter, stderrWriter
	action()
	os.Stdout, os.Stderr = oldStdout, oldStderr
	if err := stdoutWriter.Close(); err != nil {
		t.Fatalf("close stdout capture: %v", err)
	}
	if err := stderrWriter.Close(); err != nil {
		t.Fatalf("close stderr capture: %v", err)
	}
	stdout, err := io.ReadAll(stdoutReader)
	if err != nil {
		t.Fatalf("read stdout capture: %v", err)
	}
	stderr, err := io.ReadAll(stderrReader)
	if err != nil {
		t.Fatalf("read stderr capture: %v", err)
	}
	return string(stdout), string(stderr)
}

func TestMain(m *testing.M) {
	if os.Getenv("TESTUNIT_GO_FIXTURE") == "1" {
		os.Exit(runGoFixture())
	}
	// Every test run's GOTMPDIR is the fixture's, so the pinned environment
	// holds no developer HOME and no test creates the real temp dir of the user. The process
	// exits after the run, so nothing restores it.
	_ = gotoolchain.SetTestTempDirForTest(fixtureTestTemp)
	os.Exit(m.Run())
}

func runGoFixture() int {
	pattern := os.Getenv("TESTUNIT_FIXTURE_PATTERN")
	wantArgv := []string{
		"test", "-timeout", os.Getenv("TESTUNIT_FIXTURE_TIMEOUT"),
		"-tags", os.Getenv("TESTUNIT_FIXTURE_TAGS"), "-race", pattern,
	}
	if !slices.Equal(os.Args[1:], wantArgv) {
		_, _ = fmt.Fprintf(os.Stderr, "fixture argv differs: got %q, want %q\n", os.Args[1:], wantArgv)
		return 96
	}
	if got := os.Getenv("CGO_ENABLED"); got != "1" {
		_, _ = fmt.Fprintf(os.Stderr, "fixture CGO_ENABLED=%q, want 1\n", got)
		return 96
	}
	if got := os.Getenv("GOMAXPROCS"); got != os.Getenv("TESTUNIT_FIXTURE_PROCS") {
		_, _ = fmt.Fprintf(os.Stderr, "fixture GOMAXPROCS=%q, want %q\n", got, os.Getenv("TESTUNIT_FIXTURE_PROCS"))
		return 96
	}
	if got := os.Getenv("GOCACHE"); got != os.Getenv("TESTUNIT_FIXTURE_GOCACHE") {
		_, _ = fmt.Fprintf(os.Stderr, "fixture GOCACHE=%q, want %q\n", got, os.Getenv("TESTUNIT_FIXTURE_GOCACHE"))
		return 96
	}

	_, _ = fmt.Fprintf(os.Stdout, "unit fixture stdout: %s\n", pattern)
	_, _ = fmt.Fprintf(os.Stderr, "unit fixture stderr: %s\n", pattern)
	code, err := strconv.Atoi(os.Getenv("TESTUNIT_FIXTURE_CODE"))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "fixture code: %v\n", err)
		return 96
	}
	return code
}
