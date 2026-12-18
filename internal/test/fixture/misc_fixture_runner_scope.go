// Design: docs/architecture/testing/verify-freshness-scope.md -- verify scope freshness and selector functional fixtures

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

func init() {
	Register("runner/verify-scope-freshness-scoped", verifyScopeFreshnessDriver)
	Register("runner/verify-scope-selector", verifyScopeSelectorDriver)
	Register("runner/verify-scope-suite-map", verifyScopeSuiteMapDriver)
}

func verifyScopeFreshnessDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("freshness fixture takes no arguments")
	}
	repo, err := os.MkdirTemp("", "ze-verify-scope-freshness-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(repo) //nolint:errcheck // fixture cleanup
	if err := gitFixture(ctx, repo, map[string]string{fileGoMod: "module fixture/freshness\n\ngo 1.24\n", fileFeatureGates: contentFeatureGate, fileGitIgnore: contentGitIgnoreTmp, fileRunnerMine: "mine\n", "theirs.txt": "theirs\n"}); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(repo, fileRunnerMine), []byte("mine\nmy edit\n"), 0o600); err != nil {
		return err
	}
	le, err := nativeLEBinary()
	if err != nil {
		return err
	}
	env := envRootedAt(repo)
	run := func(arguments ...string) (string, int, error) {
		return rawCommand(ctx, repo, env, le, leArgv(arguments)...)
	}
	recordOut, recordCode, recordErr := run("verify status", "record", "exit-code", "0", "mode", "full")
	if recordErr != nil {
		return fmt.Errorf("the record of a green run did not run: %w\n%s", recordErr, recordOut)
	}
	if recordCode != 0 {
		return fmt.Errorf("the record of a green run exited %d, want 0\n%s", recordCode, recordOut)
	}
	fmt.Fprintln(os.Stdout, "scratch-repo-ready") //nolint:errcheck // progress output
	if err := os.WriteFile(filepath.Join(repo, "theirs.txt"), []byte("theirs\ntheir edit\n"), 0o600); err != nil {
		return err
	}
	mineOut, mineCode, mineErr := run("verify status", "check", "path", fileRunnerMine)
	if mineErr != nil {
		return fmt.Errorf("the check of my path did not run: %w\n%s", mineErr, mineOut)
	}
	if mineCode != 0 {
		return fmt.Errorf("the check of my path exited %d, want 0\n%s", mineCode, mineOut)
	}
	if !strings.Contains(mineOut, "FRESH") {
		return fmt.Errorf("the check of my path exited 0 without saying FRESH\n%s", mineOut)
	}
	fmt.Fprintln(os.Stdout, "scoped-fresh-for-my-path") //nolint:errcheck // progress output
	wholeOut, wholeCode, wholeErr := run("verify status", "check")
	if wholeErr != nil {
		return fmt.Errorf("the check of the whole tree did not run: %w\n%s", wholeErr, wholeOut)
	}
	if wholeCode == 0 {
		return fmt.Errorf("the check of the whole tree exited 0 after their edit\n%s", wholeOut)
	}
	fmt.Fprintln(os.Stdout, "unscoped-still-whole-tree") //nolint:errcheck // progress output
	theirsOut, theirsCode, theirsErr := run("verify status", "check", "path", "theirs.txt")
	if theirsErr != nil {
		return fmt.Errorf("the check of their path did not run: %w\n%s", theirsErr, theirsOut)
	}
	if theirsCode == 0 {
		return fmt.Errorf("the check of their path exited 0 after their edit\n%s", theirsOut)
	}
	fmt.Fprintln(os.Stdout, "scoped-stale-for-their-path") //nolint:errcheck // progress output
	if err := os.WriteFile(filepath.Join(repo, fileRunnerMine), []byte("mine\nmy second edit\n"), 0o600); err != nil {
		return err
	}
	ownOut, ownCode, ownErr := run("verify status", "check", "path", fileRunnerMine)
	if ownErr != nil {
		return fmt.Errorf("the check of my path after my second edit did not run: %w\n%s", ownErr, ownOut)
	}
	if ownCode == 0 {
		return fmt.Errorf("the check of my path exited 0 after my second edit\n%s", ownOut)
	}
	fmt.Fprintln(os.Stdout, "scoped-stale-for-my-own-edit") //nolint:errcheck // progress output
	if err := os.WriteFile(filepath.Join(repo, fileRunnerMine), []byte("mine\nmy edit\n"), 0o600); err != nil {
		return err
	}
	revertedOut, revertedCode, revertedErr := run("verify status", "check", "path", fileRunnerMine)
	if revertedErr != nil {
		return fmt.Errorf("the check of my path with the second edit undone did not run: %w\n%s", revertedErr, revertedOut)
	}
	if revertedCode != 0 {
		return fmt.Errorf("the check of my path with the second edit undone exited %d, want 0\n%s", revertedCode, revertedOut)
	}
	manifest := filepath.Join(repo, "tmp", "ze-verify-manifest.txt")
	body, err := os.ReadFile(manifest) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return err
	}
	lines := strings.Split(string(body), "\n")
	found := false
	for index, line := range lines {
		if strings.HasSuffix(line, " mine.txt") {
			lines[index] = "MOVED-DURING-RUN mine.txt"
			found = true
		}
	}
	if !found {
		return errors.New("mine.txt missing from verify manifest")
	}
	if err := os.WriteFile(manifest, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		return err
	}
	out, code, err := run("verify status", "check", "path", fileRunnerMine)
	if err != nil {
		return fmt.Errorf("the check of a path that moved during the run did not run: %w\n%s", err, out)
	}
	if code == 0 {
		return fmt.Errorf("the check of a path that moved during the run exited 0\n%s", out)
	}
	if !strings.Contains(out, "moved while the run was in flight") {
		return fmt.Errorf("the check exited %d without saying that the path moved during the run\n%s", code, out)
	}
	fmt.Fprintln(os.Stdout, "moved-path-stays-stale") //nolint:errcheck // progress output
	out, code, err = run("verify status", "record", "exit-code", "1", "mode", "full")
	if err != nil {
		return fmt.Errorf("the record of a red run did not run: %w\n%s", err, out)
	}
	if code != 0 {
		return fmt.Errorf("the record of a red run exited %d, want 0\n%s", code, out)
	}
	redOut, redCode, redErr := run("verify status", "check", "path", fileRunnerMine)
	if redErr != nil {
		return fmt.Errorf("the check of my path after a red run did not run: %w\n%s", redErr, redOut)
	}
	if redCode == 0 {
		return fmt.Errorf("the check of my path exited 0 after a red run\n%s", redOut)
	}
	fmt.Fprintln(os.Stdout, "red-run-stale-for-every-scope") //nolint:errcheck // progress output
	return nil
}

func verifyScopeSelectorDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("selector fixture takes no arguments")
	}
	le, err := nativeLEBinary()
	if err != nil {
		return err
	}
	root := os.Getenv("ZE_REPO_ROOT")
	work, err := os.MkdirTemp("", "ze-verify-scope-selector-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup
	// envRootedAt over the REAL root, not os.Environ(): this scenario asks the
	// selector about this checkout, so ZE_REPO_ROOT keeps its value, and the
	// other two inherited variables still have to go (inheritedDropped).
	env := envRootedAt(root)
	run := func(path, printing string, options ...string) (string, string, int, error) {
		input := filepath.Join(work, "scope.paths")
		if err := os.WriteFile(input, []byte(path+"\n"), 0o600); err != nil {
			return "", "", -1, err
		}
		argv := append([]string{"repo", "changed", "scope", "print", printing, "paths-from", input}, options...)
		return rawCommandStreams(ctx, root, env, le, argv...)
	}
	// Both streams: a refusal from le itself prints on stderr and leaves stdout
	// empty, so reporting stdout alone answered "exit=2" with nothing after it.
	const sshSource = "internal/component/ssh/ssh.go"
	direct, diagnostics, code, err := run(sshSource, "packages", "depth", "1")
	if err != nil {
		return fmt.Errorf("SSH selector at depth 1 did not run: %w\n%s%s", err, direct, diagnostics)
	}
	if code != 0 {
		return fmt.Errorf("SSH selector at depth 1 exited %d, want 0\n%s%s", code, direct, diagnostics)
	}
	// Depth 1 is the package and its direct importers, so the set is exact and
	// the same on every host. Two link ssh: ./cmd/ze/hub, and the composition
	// root ./internal/component/plugin/all, which blank-imports it because ssh
	// registers a login service (all_ze_ssh.go). Two import it from test files
	// alone: ./internal/component/config/cli (validate_corpus_ssh_test.go) and
	// ./internal/component/doctor (all_import_ze_ssh_test.go).
	const wantDirect = "./cmd/ze/hub\n./internal/component/config/cli\n./internal/component/doctor\n" +
		"./internal/component/plugin/all\n./internal/component/ssh"
	if got := strings.TrimSpace(direct); got != wantDirect {
		return fmt.Errorf("SSH direct importers changed: %s, want %s", got, wantDirect)
	}
	out, diagnostics, code, err := run(sshSource, "both")
	if err != nil {
		return fmt.Errorf("SSH selector did not run: %w\n%s%s", err, out, diagnostics)
	}
	if code != 0 {
		return fmt.Errorf("SSH selector exited %d, want 0\n%s%s", code, out, diagnostics)
	}
	sections := strings.Split(out, "# tags\n")
	if len(sections) != 2 {
		return fmt.Errorf("bad selector output: %s", out)
	}
	packages := strings.Split(strings.TrimSpace(strings.TrimPrefix(sections[0], "# packages\n")), "\n")
	// The default depth is 2, so it holds every direct importer and each
	// package that imports ./cmd/ze/hub or the composition root. Every test
	// that links the whole product imports that root, so this set grows with
	// the tree and is proven from both sides instead of listed. ./cmd/ze links
	// the hub, and ./internal/appliance imports it from
	// kernelreq_enrolled_linux_test.go, which a Darwin host does not build.
	required := append(strings.Split(wantDirect, "\n"), "./cmd/ze")
	if runtime.GOOS == "linux" {
		required = append(required, "./internal/appliance")
	}
	for _, name := range required {
		if !slices.Contains(packages, name) {
			return fmt.Errorf("SSH packages lost %s: %s", name, strings.Join(packages, " "))
		}
	}
	// ssh imports the two core packages, and nothing that imports ssh is
	// imported by them, so a walk that follows the import edge the wrong way
	// selects them. ./internal/component/doctor/cmd links doctor's compiled
	// files and not the test file that imports ssh, so a walk that goes past a
	// test import selects it.
	for _, name := range []string{
		"./internal/core/sourceaccess", "./internal/core/textbuf", "./internal/component/doctor/cmd",
	} {
		if slices.Contains(packages, name) {
			return fmt.Errorf("SSH packages gained %s, which the change does not reach: %s", name, strings.Join(packages, " "))
		}
	}
	if strings.TrimSpace(sections[1]) != "ze_ssh" {
		return fmt.Errorf("SSH tags changed: %s", sections[1])
	}
	fmt.Fprintln(os.Stdout, "ssh-selects-its-gated-importer") //nolint:errcheck // progress output
	fmt.Fprintln(os.Stdout, "ssh-reaches-one-feature")        //nolint:errcheck // progress output
	const unclassified = "demos/terminal/rpki/demo.cast"
	out, diagnostics, code, err = run(unclassified, "packages")
	if err != nil {
		return fmt.Errorf("unclassified selector did not run: %w\n%s%s", err, out, diagnostics)
	}
	if code != 0 {
		return fmt.Errorf("unclassified selector exited %d, want 0\n%s%s", code, out, diagnostics)
	}
	// The stderr line is the whole guarantee for a kind no rule names: the
	// answer is never silently narrow, and the operator holds the path that
	// would need a rule. Reading stdout alone would let the naming disappear
	// with this scenario still green.
	if !strings.Contains(diagnostics, "no rule names "+unclassified) {
		return fmt.Errorf("the selector did not name %s on stderr: %s", unclassified, diagnostics)
	}
	fmt.Fprintln(os.Stdout, "unclassified-path-is-named") //nolint:errcheck // progress output
	if strings.TrimSpace(out) == "./..." {
		return errors.New("unclassified path selected every package")
	}
	fmt.Fprintln(os.Stdout, "unclassified-path-narrows-to-its-readers") //nolint:errcheck // progress output
	for _, path := range []string{fileGoMod, "go.sum", "vendor/example.com/dep/dep.go"} {
		out, diagnostics, code, err = run(path, "packages")
		if err != nil {
			return fmt.Errorf("dependency selector for %s did not run: %w\n%s%s", path, err, out, diagnostics)
		}
		if code != 0 {
			return fmt.Errorf("dependency selector for %s exited %d, want 0\n%s%s", path, code, out, diagnostics)
		}
		if strings.TrimSpace(out) != "./..." {
			return fmt.Errorf("dependency %s did not widen to ./...: %s", path, out)
		}
		if !strings.Contains(diagnostics, path+" changed, so a dependency moved") {
			return fmt.Errorf("the selector did not name %s as the move: %s", path, diagnostics)
		}
	}
	fmt.Fprintln(os.Stdout, "dependency-move-widens-and-names-the-path") //nolint:errcheck // progress output
	return nil
}

// The suite names and the package this scenario reasons about. Each is written
// six times below, in the map the fixture records and in the answers it judges,
// so each is named once here.
const (
	suiteMapEncode     = "encode"
	suiteMapParse      = "parse"
	suiteMapUI         = "ui"
	suiteMapWeb        = "web"
	suiteMapSSHPackage = "./internal/component/ssh"
)

// suiteMapScenario is one question put to `le test functional preview`: the change
// set a verify run published, and what the answer must say about it.
type suiteMapScenario struct {
	// name is the progress word the .ci asserts on.
	name string
	// packages is the change-set answer this scenario publishes.
	packages []string
	// skipSuites is the operator override, empty for every scenario but one.
	skipSuites string
	// narrowed says whether the map must have ruled a suite out.
	narrowed bool
	// runs and ruledOut name suites the answer must place, and says means the
	// printed reason must hold that text.
	runs     []string
	ruledOut []string
	says     string
}

// verifyScopeSuiteMapDriver drives the REAL `le test functional preview` over a
// scratch checkout holding a suite map this fixture wrote.
//
// What it proves is the SELECTION: a recorded map plus a change set, in, and
// the run list a gating run would start, out. It deliberately proves nothing
// about the RECORDING, which is a whole instrumented functional run and is
// asserted by the reduction's own tests. A map this fixture writes by hand is
// not a recording and never stands in for one.
//
// The change set arrives through ZE_VERIFY_SCOPE_PACKAGES, which is the file a
// verify run publishes before its first stage. That keeps the scenario about
// the intersection: which packages a change reaches is the change-set
// selector's own question, and runner/verify-scope-selector already drives it.
func verifyScopeSuiteMapDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("suite map fixture takes no arguments")
	}
	le, err := nativeLEBinary()
	if err != nil {
		return err
	}
	repo, err := os.MkdirTemp("", "ze-verify-scope-suite-map-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(repo) //nolint:errcheck // fixture cleanup

	if err := gitFixture(ctx, repo, map[string]string{
		fileGoMod:                       "module fixture/suitemap\n\ngo 1.24\n",
		fileFeatureGates:                contentFeatureGate,
		fileGitIgnore:                   contentGitIgnoreTmp,
		"internal/component/ssh/ssh.go": "package ssh\n",
		"internal/component/cli/cli.go": "package cli\n",
	}); err != nil {
		return err
	}
	head, err := headOf(ctx, repo)
	if err != nil {
		return err
	}

	// encode reaches a package this change set never names, ui and parse reach
	// the one it does, and every other gating suite is absent from the map.
	// An absent suite is UNKNOWN and always runs, so encode is the suite the
	// selection has to rule out.
	if err := writeSuiteMapFixture(repo, head, map[string][]string{
		suiteMapEncode: {"./internal/component/cli"},
		suiteMapUI:     {suiteMapSSHPackage},
		suiteMapParse:  {suiteMapSSHPackage},
	}); err != nil {
		return err
	}

	for _, scenario := range []suiteMapScenario{
		{
			name: "map-narrows-to-the-suites-that-reached-the-package", narrowed: true,
			packages: []string{suiteMapSSHPackage},
			runs:     []string{suiteMapUI, suiteMapParse, suiteMapWeb}, ruledOut: []string{suiteMapEncode},
		},
		{
			name:     "unknown-package-runs-every-suite-and-is-named",
			packages: []string{"./internal/component/nowhere"},
			runs:     []string{suiteMapUI, suiteMapParse, suiteMapEncode, suiteMapWeb},
			says:     "records no suite reaching ./internal/component/nowhere",
		},
		{
			name: "operator-skip-outranks-the-map", narrowed: true,
			packages: []string{suiteMapSSHPackage}, skipSuites: suiteMapParse,
			runs: []string{suiteMapUI}, ruledOut: []string{suiteMapEncode},
		},
	} {
		if err := checkSuiteMapScenario(ctx, le, repo, scenario); err != nil {
			return err
		}
	}

	// A commit after the recording moves the package out of the map's reach,
	// and the answer must widen and name it.
	if err := os.WriteFile(filepath.Join(repo, dirInternal, "component", "ssh", "ssh.go"),
		[]byte("package ssh\n\nfunc Listen() {}\n"), 0o600); err != nil {
		return err
	}
	if err := commitFixture(ctx, repo, "ssh moved under the map"); err != nil {
		return err
	}
	if err := checkSuiteMapScenario(ctx, le, repo, suiteMapScenario{
		name:     "a-commit-since-the-recording-makes-the-package-unknown",
		packages: []string{suiteMapSSHPackage},
		runs:     []string{suiteMapUI, suiteMapParse, suiteMapEncode},
		says:     "touched ./internal/component/ssh",
	}); err != nil {
		return err
	}

	// No map at all is the state of every fresh checkout and every CI shard.
	if err := os.Remove(filepath.Join(repo, suiteMapArtifact)); err != nil {
		return err
	}
	return checkSuiteMapScenario(ctx, le, repo, suiteMapScenario{
		name:     "an-absent-map-runs-every-suite",
		packages: []string{suiteMapSSHPackage},
		runs:     []string{suiteMapUI, suiteMapParse, suiteMapEncode, suiteMapWeb},
		says:     "records no suite map",
	})
}

// suiteMapArtifact is where the map lives inside a checkout. The fixture writes
// this path because it is the one the tool reads (suiteMapPath,
// internal/le/test/functional/suitemap.go).
const suiteMapArtifact = "tmp/ze-suite-map.json"

// checkSuiteMapScenario publishes one change set, asks the real `le test functional
// select` what a gating run would start, and judges the answer.
func checkSuiteMapScenario(ctx context.Context, le, repo string, scenario suiteMapScenario) error {
	scopeFile := filepath.Join(repo, "tmp", "scope-packages.txt")
	if err := repochanged.WriteScopePackages(scopeFile, repo, scenario.packages); err != nil {
		return err
	}
	environment := suiteMapEnvironment(repo, scopeFile, scenario.skipSuites)

	// Both streams: a refusal from le prints on stderr and leaves stdout empty.
	out, diagnostics, code, err := rawCommandStreams(ctx, repo, environment, le, "test", "functional", "preview", "|", renderJSON)
	if err != nil {
		return fmt.Errorf("%s: le test functional preview did not run: %w\n%s%s", scenario.name, err, out, diagnostics)
	}
	if code != 0 {
		return fmt.Errorf("%s: le test functional preview exited %d, want 0\n%s%s", scenario.name, code, out, diagnostics)
	}

	var answer struct {
		Reason   string   `json:"reason"`
		Narrowed bool     `json:"narrowed"`
		Running  []string `json:"running"`
		Skipped  []string `json:"skipped"`
		RuledOut []string `json:"ruled-out"`
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		return fmt.Errorf("%s: the answer is not JSON: %w %s", scenario.name, err, out)
	}

	if answer.Narrowed != scenario.narrowed {
		return fmt.Errorf("%s: narrowed=%v, want %v: %s", scenario.name, answer.Narrowed, scenario.narrowed, answer.Reason)
	}
	for _, suite := range scenario.runs {
		if !slices.Contains(answer.Running, suite) {
			return fmt.Errorf("%s: the run list is %v, and it must hold %s", scenario.name, answer.Running, suite)
		}
	}
	for _, suite := range scenario.ruledOut {
		if !slices.Contains(answer.RuledOut, suite) {
			return fmt.Errorf("%s: the ruled-out suites are %v, and they must hold %s",
				scenario.name, answer.RuledOut, suite)
		}
		if slices.Contains(answer.Running, suite) {
			return fmt.Errorf("%s: %s both runs and is ruled out", scenario.name, suite)
		}
	}
	if scenario.says != "" && !strings.Contains(answer.Reason, scenario.says) {
		return fmt.Errorf("%s: the reason is %q, which does not say %q", scenario.name, answer.Reason, scenario.says)
	}
	if scenario.skipSuites != "" {
		if !slices.Contains(answer.Skipped, scenario.skipSuites) {
			return fmt.Errorf("%s: the operator skips are %v, want %s",
				scenario.name, answer.Skipped, scenario.skipSuites)
		}
		if slices.Contains(answer.Running, scenario.skipSuites) {
			return fmt.Errorf("%s: the map added back the suite the operator skipped", scenario.name)
		}
	}

	fmt.Fprintln(os.Stdout, scenario.name) //nolint:errcheck // progress output
	return nil
}

// suiteMapEnvironment answers the environment one scenario runs `le` under.
//
// Every variable the selection reads is REPLACED rather than appended. The
// harness runs inside a checkout whose session may already export any of them,
// and a second copy in the child's environment leaves which one wins to the C
// library. ZE_COVER decides it outright: a recording run runs every suite, so
// an inherited one would widen every scenario here.
func suiteMapEnvironment(repo, scopeFile, skip string) []string {
	replaced := []string{"ZE_VERIFY_SCOPE_PACKAGES", "ZE_VERIFY_SCOPE_TAGS", "ZE_SKIP_SUITES", "ZE_COVER"}
	inherited := envRootedAt(repo)
	kept := make([]string, 0, len(inherited)+2)
	for _, entry := range inherited {
		name, _, found := strings.Cut(entry, "=")
		if found && slices.ContainsFunc(replaced, func(key string) bool {
			return environmentKeyReading(name) == environmentKeyReading(key)
		}) {
			continue
		}
		kept = append(kept, entry)
	}
	return append(kept, "ZE_VERIFY_SCOPE_PACKAGES="+scopeFile, "ZE_SKIP_SUITES="+skip)
}

// writeSuiteMapFixture writes the map a whole recording run would have
// published at head.
func writeSuiteMapFixture(repo, head string, reached map[string][]string) error {
	body, err := json.Marshal(map[string]any{"head": head, "reached": reached})
	if err != nil {
		return err
	}
	path := filepath.Join(repo, suiteMapArtifact)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o600)
}

// headOf answers the commit the scratch checkout sits on.
func headOf(ctx context.Context, repo string) (string, error) {
	out, code, err := rawCommand(ctx, repo, os.Environ(), "git", "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %w %s", err, out)
	}
	if code != 0 {
		return "", fmt.Errorf("git rev-parse exit=%d: %s", code, out)
	}
	return strings.TrimSpace(out), nil
}

// commitFixture commits everything in the scratch checkout under one message.
func commitFixture(ctx context.Context, repo, message string) error {
	for _, args := range [][]string{{argAdd, "-A"}, {argCommit, "-q", "-m", message}} {
		if err := runFixtureGit(ctx, repo, args); err != nil {
			return err
		}
	}
	return nil
}
