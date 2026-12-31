package workflowcheck

// These tests pin the GitHub workflow contract at its permanent native command
// boundary: schedules and privileges stay attached to the evidence they enable,
// while every repository action resolves through the live LE registry.

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	leroot "github.com/ze-software/ze/internal/le/le/root"

	_ "github.com/ze-software/ze/internal/le/build/hostdriver"
	_ "github.com/ze-software/ze/internal/le/build/memorylibrary"
	_ "github.com/ze-software/ze/internal/le/build/preview"
	_ "github.com/ze-software/ze/internal/le/build/release"
	_ "github.com/ze-software/ze/internal/le/go/stdpatch"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	_ "github.com/ze-software/ze/internal/le/perf"
	_ "github.com/ze-software/ze/internal/le/repo/codeql"
	_ "github.com/ze-software/ze/internal/le/setup"
	_ "github.com/ze-software/ze/internal/le/setup/docker/host"
	_ "github.com/ze-software/ze/internal/le/setup/docker/kernel"
	_ "github.com/ze-software/ze/internal/le/test/containerseed"
	_ "github.com/ze-software/ze/internal/le/test/deployment"
	_ "github.com/ze-software/ze/internal/le/test/fuzz"
	_ "github.com/ze-software/ze/internal/le/test/integration"
	_ "github.com/ze-software/ze/internal/le/test/qemu"
	_ "github.com/ze-software/ze/internal/le/verify"
	_ "github.com/ze-software/ze/internal/le/verify/deps"
	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"

	"github.com/ze-software/ze/internal/component/command/commandtest"
)

const workflowsDir = ".github/workflows"

func repoRoot(t *testing.T) string {
	t.Helper()
	// go test runs a test binary in its package directory. runtime.Caller is
	// not a path under -trimpath, which every le-driven go command sets
	// (gotoolchain.TrimpathGoFlags): it answers a module-path-prefixed name.
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("read the package directory: %v", err)
	}
	return filepath.Clean(filepath.Join(dir, "..", "..", ".."))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func workflowSource(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join(repoRoot(t), workflowsDir, name))
}

func workflowNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(repoRoot(t), workflowsDir))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || (filepath.Ext(entry.Name()) != ".yml" && filepath.Ext(entry.Name()) != ".yaml") {
			continue
		}
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	if len(names) == 0 {
		t.Fatal("workflow directory contains no workflow")
	}
	return names
}

func stripComments(source string) string {
	lines := strings.Split(source, "\n")
	for index, line := range lines {
		lines[index], _, _ = strings.Cut(line, "#")
	}
	return strings.Join(lines, "\n")
}

func leadingSpace(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

func topLevelBlock(t *testing.T, name, key string) string {
	t.Helper()
	lines := strings.Split(stripComments(workflowSource(t, name)), "\n")
	for index, line := range lines {
		if strings.TrimRight(line, " \t") != key+":" {
			continue
		}
		var body []string
		for _, next := range lines[index+1:] {
			if strings.TrimSpace(next) != "" && leadingSpace(next) == 0 {
				break
			}
			body = append(body, next)
		}
		joined := strings.Join(body, "\n")
		if strings.TrimSpace(joined) == "" {
			t.Fatalf("%s has an empty %s block", name, key)
		}
		return joined
	}
	t.Fatalf("%s has no top-level %s block", name, key)
	return ""
}

func onBlock(t *testing.T, name string) string {
	t.Helper()
	return topLevelBlock(t, name, "on")
}

type jobBlock struct {
	name string
	body string
	// continueOnError is the GitHub key that makes a failed job report
	// success. It is not the same thing as advisory: a scheduled workflow is
	// advisory because it gates no merge, whatever its jobs say here.
	continueOnError bool
}

func jobBlocks(t *testing.T, name string) []jobBlock {
	t.Helper()
	body := topLevelBlock(t, name, "jobs")
	lines := strings.Split(body, "\n")
	jobIndent := -1
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		jobIndent = leadingSpace(line)
		break
	}
	if jobIndent < 0 {
		t.Fatalf("%s has no job", name)
	}

	var jobs []jobBlock
	for index := 0; index < len(lines); {
		line := lines[index]
		trimmed := strings.TrimSpace(line)
		if leadingSpace(line) != jobIndent || !strings.HasSuffix(trimmed, ":") {
			index++
			continue
		}
		jobName := strings.TrimSuffix(trimmed, ":")
		end := index + 1
		for end < len(lines) {
			next := strings.TrimSpace(lines[end])
			if next != "" && leadingSpace(lines[end]) == jobIndent && strings.HasSuffix(next, ":") {
				break
			}
			end++
		}
		jobBody := strings.Join(lines[index+1:end], "\n")
		directIndent := -1
		for _, candidate := range lines[index+1 : end] {
			if strings.TrimSpace(candidate) == "" {
				continue
			}
			directIndent = leadingSpace(candidate)
			break
		}
		continueOnError := false
		for _, candidate := range lines[index+1 : end] {
			if leadingSpace(candidate) == directIndent && strings.TrimSpace(candidate) == "continue-on-error: true" {
				continueOnError = true
			}
		}
		jobs = append(jobs, jobBlock{name: jobName, body: jobBody, continueOnError: continueOnError})
		index = end
	}
	if len(jobs) == 0 {
		t.Fatalf("%s has no parsed job", name)
	}
	return jobs
}

// nativeActionPattern reads up to four words after le, because a command may
// be a namespace and its member before its verb: `le verify deps vulnerability`
// is one command of two words and one verb, and `le setup docker kernel check`
// one command of three words and one verb. The public launcher can consume a
// leading --name <name> or --name=<name> before those command words; its name
// is not an action. Noncapturing groups preserve the command-word offsets.
var nativeActionPattern = regexp.MustCompile(
	`(?m)(^|[[:space:];&|])(\./)?le[[:space:]]+(?:--name(?:[[:blank:]]+|=)(?:[A-Za-z0-9._-]+|"[A-Za-z0-9._-]+"|'[A-Za-z0-9._-]+')[[:space:]]+)?([a-z0-9-]+)[[:space:]]+([a-z0-9-]+)([[:space:]]+([a-z0-9-]+))?([[:space:]]+([a-z0-9-]+))?`,
)

// nativeActionsIn answers each `le` invocation in a workflow as command/verb,
// or as a bare two-word command with no verb.
//
// Which words are the command is a question only the registry can answer, so
// the two-word reading is tried first and the one-word reading is the
// fallback. Guessing from the text would make `le verify deps vulnerability`
// read as the verb `deps` of the command `verify`, which exists and does
// something else. A two-word command with nothing after it, as
// `le build host-driver` is, is its own identity and carries no slash.
//
// An action whose keyword carries another le command line, as `test qemu
// docker-lab lab "<words>"` does (leaction.KindWords), runs that command
// too, so the nested command is answered after the wrapper.
//
// A command that forwards its words to its own program (leroot.Forwards), as
// `le test container-seed fetch` does, publishes no action table: the words
// after its name are that program's command line. It is answered as the bare
// command, which actionExists judges by registration.
func nativeActionsIn(source string) []string {
	matches := nativeActionPattern.FindAllStringSubmatchIndex(source, -1)
	actions := make([]string, 0, len(matches))
	for _, match := range matches {
		first, second := source[match[6]:match[7]], source[match[8]:match[9]]
		third, fourth := "", ""
		if match[12] >= 0 {
			third = source[match[12]:match[13]]
		}
		if match[16] >= 0 {
			fourth = source[match[16]:match[17]]
		}
		if third != "" && leroot.LookupCommand(first+" "+second+" "+third) != nil {
			command := first + " " + second + " " + third
			if fourth == "" {
				actions = append(actions, command)
				continue
			}
			if leroot.Forwards(command) {
				actions = append(actions, command)
				continue
			}
			actions = append(actions, command+"/"+fourth)
			actions = append(actions, nestedLeActions(command, fourth, lineAfter(source, match[17]))...)
			continue
		}
		// The fourth word was read only for a three-word command; a shorter
		// command's nested line starts after its verb.
		if third == "" {
			match[1] = match[9]
		} else {
			match[1] = match[13]
		}
		if leroot.LookupCommand(first+" "+second) != nil {
			if third == "" {
				actions = append(actions, first+" "+second)
				continue
			}
			if leroot.Forwards(first + " " + second) {
				actions = append(actions, first+" "+second)
				continue
			}
			actions = append(actions, first+" "+second+"/"+third)
			actions = append(actions, nestedLeActions(first+" "+second, third, lineAfter(source, match[1]))...)
			continue
		}
		actions = append(actions, first+"/"+second)
		actions = append(actions, nestedLeActions(first, second, lineAfter(source, match[1]))...)
	}
	return actions
}

// lineAfter answers the rest of the line that holds offset.
func lineAfter(source string, offset int) string {
	line, _, _ := strings.Cut(source[offset:], "\n")
	return line
}

// nestedLeActions answers the actions of the le command line that command's
// verb carries in the rest of its line, read from the keyword its action table
// declares, and nothing when it declares none.
func nestedLeActions(command, verb, rest string) []string {
	list, declared := leroot.ActionsOf(command)
	if !declared {
		return nil
	}
	keyword, nests := list.NestedLeKeyword(verb)
	if !nests {
		return nil
	}
	pattern := regexp.MustCompile(`(^|[[:space:]])` + regexp.QuoteMeta(keyword) + `[[:space:]]+["']([^"']*)["']`)
	value := pattern.FindStringSubmatch(rest)
	if value == nil {
		return nil
	}
	return nativeActionsIn("le " + value[2])
}

func nativeActions(t *testing.T, name string) []string {
	t.Helper()
	return nativeActionsIn(stripComments(workflowSource(t, name)))
}

func actionExists(t *testing.T, identity string) {
	t.Helper()
	area, verb, ok := strings.Cut(identity, "/")
	if !ok {
		// A bare command runs when named, so it is judged by registration
		// alone. Its handler is never called here, because calling it would
		// run the build or the gate. A command with an action table answers
		// its bare name with a listing, which no workflow step wants. A
		// pass-through table (leaction.PassesWords) holds no action to name:
		// its bare name hands the words to its program.
		if leroot.LookupCommand(identity) == nil {
			t.Fatalf("native command %q is not registered", identity)
		}
		if list, declared := leroot.ActionsOf(identity); declared && !list.PassesWords {
			t.Fatalf("native command %q is named without one of its actions", identity)
		}
		return
	}
	if area == "" || verb == "" {
		t.Fatalf("invalid native action identity %q", identity)
	}
	handler := leroot.LookupCommand(area)
	if handler == nil {
		t.Fatalf("native root %q is not registered", area)
	}
	// `help` asks every tabled area for its listing. A bare name is no longer
	// that question: an area with one action runs it bare (D-P3-bare), so a
	// bare call here would run `build host-driver`.
	payloadAnswer := handler(commandtest.Args("help"))
	payload, code := payloadAnswer.Payload, payloadAnswer.Code
	list, ok := payload.(leaction.List)
	if !ok {
		t.Fatalf("native root %q answered %T with code %d, want leaction.List", area, payload, code)
	}
	if code != 0 && code != 2 {
		t.Fatalf("native root %q refused its action listing with %d", area, code)
	}
	if !slices.ContainsFunc(list.Actions, func(row leaction.Row) bool { return row.Verb == verb }) {
		t.Fatalf("native action %q does not exist; %s verbs: %v", identity, area, list.Actions)
	}
}

// TestEveryWorkflowParsesAsYAML proves each workflow file is a YAML mapping
// with a jobs mapping. Every other test here reads the files as text, and
// GitHub answers a file it cannot parse by running none of its jobs, which a
// text search cannot see. METHOD: unmarshal each file with yaml.v3.
func TestEveryWorkflowParsesAsYAML(t *testing.T) {
	for _, name := range workflowNames(t) {
		var document struct {
			Jobs map[string]any `yaml:"jobs"`
		}
		if err := yaml.Unmarshal([]byte(workflowSource(t, name)), &document); err != nil {
			t.Errorf("%s does not parse as YAML: %v", name, err)
			continue
		}
		if len(document.Jobs) == 0 {
			t.Errorf("%s declares no job", name)
		}
	}
}

func TestEveryWorkflowNativeActionExists(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range workflowNames(t) {
		for _, identity := range nativeActions(t, name) {
			if seen[identity] {
				continue
			}
			seen[identity] = true
			actionExists(t, identity)
		}
	}
	if len(seen) == 0 {
		t.Fatal("workflow set invokes no native action")
	}
}

func TestNativeActionExtractorHandlesWorkflowCommands(t *testing.T) {
	source := "run: sudo -E env PATH=$PATH ./le test integration iface && ./le verify deps vulnerability\n" +
		"# ./le test integration absent-action\n" +
		"run: ./le test container-seed fetch\n"
	// Both areas are two words, so the extractor must ask the registry where
	// each area ends rather than take the first word as the area. The seed
	// forwards its words to its own program, so `fetch` is no action of a
	// table and the command is answered bare.
	want := []string{"test integration/iface", "verify deps/vulnerability", "test container-seed"}
	if got := nativeActionsIn(stripComments(source)); !slices.Equal(got, want) {
		t.Fatalf("actions = %v, want %v", got, want)
	}
}

func requireScheduledOnly(t *testing.T, name string) {
	t.Helper()
	on := onBlock(t, name)
	if !strings.Contains(on, "schedule:") {
		t.Errorf("%s must be scheduled", name)
	}
	for _, forbidden := range []string{"push:", "pull_request:"} {
		if strings.Contains(on, forbidden) {
			t.Errorf("%s must not contain %s", name, forbidden)
		}
	}
}

// requireEveryJobStatesItsOwnVerdict refuses `continue-on-error: true`, which
// makes a failed job report success.
//
// This replaces a check that DEMANDED the key on every job. It read advisory
// and continue-on-error as one thing. They are not. A scheduled workflow is
// advisory because no merge waits on it, and requireScheduledOnly proves that.
//
// Commit 7682286f9b removed the key from evidence-nightly.yml on 2026-09-02.
// The workflow had reported success while five of its six jobs failed. The run
// the RFC ledger cited as interop evidence had not passed in a week. The old
// assertion would have refused that repair.
func requireEveryJobStatesItsOwnVerdict(t *testing.T, name string) {
	t.Helper()
	for _, job := range jobBlocks(t, name) {
		if job.continueOnError {
			t.Errorf("%s job %q carries continue-on-error: true, so a failed run reports success", name, job.name)
		}
	}
}

func TestVerifyWorkflowIsTheFastMergeGate(t *testing.T) {
	on := onBlock(t, "verify.yml")
	for _, trigger := range []string{"push:", "pull_request:"} {
		if !strings.Contains(on, trigger) {
			t.Errorf("verify.yml lacks %s", trigger)
		}
	}
	if strings.Contains(on, "schedule:") {
		t.Error("verify.yml must not be scheduled")
	}
	actions := nativeActions(t, "verify.yml")
	if !slices.Equal(actions, []string{"setup/appliance-modules", "verify/scope", "verify/list"}) {
		t.Fatalf("verify.yml native actions = %v, want [setup/appliance-modules verify/scope verify/list]", actions)
	}
	source := workflowSource(t, "verify.yml")
	if !strings.Contains(source, "./le verify list full") {
		t.Error("verify.yml must consume the full native verifier list")
	}
	if !strings.Contains(source, "fail-fast: false") {
		t.Error("a red shard must not cancel its siblings")
	}
}

// TestCIStagesRunUnderTheFullPopulationScope validates AC-6: the stage loop of
// verify.yml publishes the full population's change scope and exports
// ZE_VERIFY_SCOPE_PACKAGES and ZE_VERIFY_SCOPE_TAGS before running any stage.
func TestCIStagesRunUnderTheFullPopulationScope(t *testing.T) {
	body := workflowSource(t, "verify.yml")
	scopePos := strings.Index(body, "./le verify scope dir")
	if scopePos < 0 {
		t.Fatal("verify.yml does not publish the full population scope via `./le verify scope dir`")
	}
	listPos := strings.Index(body, "./le verify list full")
	if listPos < 0 || scopePos > listPos {
		t.Fatal("verify.yml must publish the full population scope before listing stages")
	}
	for _, key := range []string{"ZE_VERIFY_SCOPE_PACKAGES", "ZE_VERIFY_SCOPE_TAGS"} {
		if !strings.Contains(body, "export "+key+"=") {
			t.Errorf("verify.yml does not export %s for the stage loop", key)
		}
	}
}

var shardMatrix = regexp.MustCompile(`(?m)^\s*shard:\s*\[([0-9,\s]+)]\s*$`)

func shardIndices(t *testing.T, source string) []int {
	t.Helper()
	match := shardMatrix.FindStringSubmatch(source)
	if len(match) != 2 {
		t.Fatal("verify.yml must declare one numeric shard matrix")
	}
	var indices []int
	for raw := range strings.SplitSeq(match[1], ",") {
		value, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			t.Fatal(err)
		}
		indices = append(indices, value)
	}
	for index, value := range indices {
		if value != index+1 {
			t.Fatalf("shards = %v, want contiguous 1..N", indices)
		}
	}
	return indices
}

func TestVerifyShardsCoverEveryNativeStage(t *testing.T) {
	source := workflowSource(t, "verify.yml")
	indices := shardIndices(t, source)
	if !strings.Contains(source, "NR % n == i % n") {
		t.Fatal("verify.yml must retain the round-robin selection rule")
	}
	stages := verifyengine.StagesForMode(verifyengine.Mode)
	if len(stages) == 0 {
		t.Fatal("native full verifier lists no stage")
	}
	seen := map[string]int{}
	for number, stage := range stages {
		for _, shard := range indices {
			if (number+1)%len(indices) == shard%len(indices) {
				seen[stage.Identity.Name]++
			}
		}
	}
	for _, stage := range stages {
		if seen[stage.Identity.Name] != 1 {
			t.Errorf("native stage %q appears in %d shards", stage.Identity.Name, seen[stage.Identity.Name])
		}
	}
}

// TestEachShardRunsOnePieceOfTheStaticcheckMatrix holds two counts in agreement:
// the pieces the matrix is cut into (verifyengine.staticcheckParts) and the
// shards this workflow runs. TestEachHeavyStageHasAShardOfItsOwn asks the same of
// every heavy stage, of which the pieces are six.
//
// One Staticcheck run type-checks the whole module once per matrix row, and the
// undivided stage took 23m36s of a job. Two pieces on one shard put most of that
// back on one clock, which is the pressure the cut exists to remove. Coverage is
// not what this guards: the test above already proves every piece runs, and
// internal/le/go/staticcheck proves the pieces hold every row.
func TestEachShardRunsOnePieceOfTheStaticcheckMatrix(t *testing.T) {
	indices := shardIndices(t, workflowSource(t, "verify.yml"))
	pieces := map[int]int{}
	for number, stage := range verifyengine.StagesForMode(verifyengine.Mode) {
		if stage.Identity.Command != "go staticcheck" {
			continue
		}
		pieces[(number+1)%len(indices)]++
	}
	if len(pieces) == 0 {
		t.Fatal("the full verifier runs no piece of the Staticcheck feature matrix")
	}
	for shard, count := range pieces {
		if count != 1 {
			t.Errorf("shard %d runs %d pieces of the Staticcheck matrix, want 1: "+
				"the cut has more pieces than this workflow has shards", shard, count)
		}
	}
}

// shardLoopSeparators reads the IFS the shard loop splits each stage line with.
var shardLoopSeparators = regexp.MustCompile(`while IFS='([^']*)' read -r -a action`)

// TestVerifyShardSplitsEachStageIntoItsCommandWords proves the shard loop hands
// le the argv each stage declares. Method: read the separators the loop's IFS
// names, split every full-population stage name with them as bash does, and
// compare with the stage's command words followed by its arguments. PREVENTS:
// a multi-word command ("go lint") reaching le as one word, which le refuses
// as an unknown command, so the shard runs nothing and every stage is red.
func TestVerifyShardSplitsEachStageIntoItsCommandWords(t *testing.T) {
	match := shardLoopSeparators.FindStringSubmatch(workflowSource(t, "verify.yml"))
	if match == nil {
		t.Fatal("verify.yml no longer reads each stage with `while IFS='<separators>' read -r -a action`")
	}
	separators := match[1]
	for _, stage := range verifyengine.StagesForMode(verifyengine.Mode) {
		got := strings.FieldsFunc(stage.Identity.Name, func(r rune) bool {
			return strings.ContainsRune(separators, r)
		})
		want := append(strings.Fields(stage.Identity.Command), stage.Identity.Args...)
		if !slices.Equal(got, want) {
			t.Errorf("stage %q splits into %q with IFS %q, want %q",
				stage.Identity.Name, got, separators, want)
		}
	}
}

func TestVerifyShardRunsNativeActionsAndContinuesAfterFailures(t *testing.T) {
	source := workflowSource(t, "verify.yml")
	for _, required := range []string{
		`./le "${action[@]}" || code=$?`,
		`status="$code"`,
		`exit "$status"`,
		`ZE_VERIFY_MODE: "1"`,
	} {
		if !strings.Contains(source, required) {
			t.Errorf("verify.yml lacks %q", required)
		}
	}
	if strings.Contains(source, "set -e") {
		t.Error("the stage loop must continue after a red action")
	}
}

func TestVerifyProvisionsLoopbackBeforeReadingStages(t *testing.T) {
	source := workflowSource(t, "verify.yml")
	address := strings.Index(source, "sudo ip -6 addr add fd00::2/128 dev lo")
	stages := strings.Index(source, "./le verify list full")
	if address < 0 || stages < 0 || address > stages {
		t.Fatalf("loopback step index %d, stage-list index %d", address, stages)
	}
}

// TestVerifyPreparesTheRunnerKernelBeforeReadingStages pins the two host
// preparations every shard owes before its first stage, because any stage can
// land on any shard. VALIDATES: the AppArmor user-namespace restriction is
// lifted, and the kernel modules, the L2TP ones among them, are loaded by a step
// that exits non-zero when one is missing. PREVENTS: the netns unit tests failing
// "lo up: operation not permitted", and the functional groups being refused for
// a kernel capability the hosted kernel can load (owner decision, 2026-10-17).
// Which modules the step owes is TestVerifyLoadsEveryEnrolledKernelModule's
// question, which only a Linux build can answer.
func TestVerifyPreparesTheRunnerKernelBeforeReadingStages(t *testing.T) {
	source := stripComments(workflowSource(t, "verify.yml"))
	stages := strings.Index(source, "./le verify list full")
	if stages < 0 {
		t.Fatal("verify.yml no longer reads its stage list")
	}
	for _, required := range []string{
		"if [ -e /proc/sys/kernel/apparmor_restrict_unprivileged_userns ]; then",
		"sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0",
		kernelModuleLoop,
		"l2tp_core l2tp_netlink l2tp_ppp",
		`if ! sudo modprobe "$module"; then`,
	} {
		index := strings.Index(source, required)
		if index < 0 {
			t.Errorf("verify.yml lacks %q", required)
			continue
		}
		if index > stages {
			t.Errorf("verify.yml runs %q after it reads the stage list", required)
		}
	}
	step := verifyStepBlock(t, source, "name: "+kernelModuleStep)
	if !strings.Contains(step, "exit 1") {
		t.Error("the module step must fail the job when a module is missing, not continue")
	}
}

const (
	// kernelModuleStep is the verify.yml step that loads the kernel modules.
	kernelModuleStep = "Load the kernel modules Ze's capabilities name"
	// kernelModuleLoop opens that step's list, which runs to "; do".
	kernelModuleLoop = "for module in \\\n"
)

// TestVerifyKeepsLeBuildCachesBetweenRuns pins how a shard keeps le's Go build
// and golangci-lint caches. le builds through ~/.cache/ze/go-cache and lints
// through ~/.cache/ze/golangci-lint-cache (gotoolchain.GoCache, LintCache),
// which setup-go's cache never covers, so every shard compiled and linted
// cold: shard 1 of verify run 41295105997 spent 79 minutes in `go lint run`
// and was canceled at the 120-minute job bound.
//
// VALIDATES: the shard restores a build cache and a lint cache, two entries,
// each under a key naming the toolchain, go.sum and both patch sets, per
// shard; backdates what it restored before the first stage, so an entry the run uses gets a fresh
// mtime (Go and golangci-lint refresh an entry older than an hour when they
// use it); after the stage loop deletes every entry no newer than the stamp
// taken after that backdating, so what is saved is what the run used, with no
// native action of its own (TestVerifyWorkflowIsTheFastMergeGate); saves only
// from a push to the default branch and only within the byte limit; and deletes
// the shard's previous entries before saving, the Staticcheck one included, so
// the repository holds one entry per saving shard rather than one per push.
// What a shard keeps and deletes is run, not read, in verify_shard_test.go.
// METHOD: read verify.yml with its comments stripped and order the steps.
func TestVerifyKeepsLeBuildCachesBetweenRuns(t *testing.T) {
	source := stripComments(workflowSource(t, "verify.yml"))
	for _, required := range []string{
		"~/.cache/ze/go-cache",
		"~/.cache/ze/golangci-lint-cache",
		"ze-go-build-${{ runner.os }}-go${{ steps.setup-go.outputs.go-version }}-" +
			"${{ hashFiles('go.sum', 'internal/le/go/stdpatch/patches/**', 'internal/le/vendorpatch/patches/**') }}-" +
			"shard${{ matrix.shard }}of${{ strategy.job-total }}-",
		"ze-lint-${{ runner.os }}-shard${{ matrix.shard }}of${{ strategy.job-total }}-go${{ steps.setup-go.outputs.go-version }}-" +
			"${{ hashFiles('go.sum', 'internal/le/go/stdpatch/patches/**', 'internal/le/vendorpatch/patches/**') }}-",
		"GO_CACHE_SAVE_LIMIT_MIB:",
		"actions: write",
	} {
		if !strings.Contains(source, required) {
			t.Errorf("verify.yml lacks %q", required)
		}
	}
	order := []string{
		"name: Restore le's Go build cache",
		"name: Restore the golangci-lint cache",
		"name: Mark the restored build cache entries unused",
		`exit "$status"`,
		"name: Decide which caches this shard keeps",
		`-mindepth 2 -type f ! -newer "$STAMP" -delete`,
		"name: Measure the build caches against the save limit",
		"name: Remove this shard's previous cache entries",
		"name: Save the Staticcheck matrix cache",
		"name: Save le's Go build cache",
		"name: Save the golangci-lint cache",
	}
	last := -1
	for _, marker := range order {
		index := strings.Index(source, marker)
		if index < 0 {
			t.Errorf("verify.yml lacks %q", marker)
			continue
		}
		if index < last {
			t.Errorf("verify.yml runs %q out of order", marker)
		}
		last = index
	}
	defaultBranch := "github.ref_name == github.event.repository.default_branch"
	guards := map[string][]string{
		"name: Decide which caches this shard keeps":       nil,
		"name: Remove this shard's previous cache entries": {"steps.keeps.outputs.staticcheck == 'yes'", "steps.go-cache-size.outputs.fits == 'yes'", "steps.go-cache-size.outputs.lint-fits == 'yes'"},
		"name: Save the Staticcheck matrix cache":          {"steps.keeps.outputs.staticcheck == 'yes'", "steps.cache-prune.outcome == 'success'"},
		"name: Save le's Go build cache":                   {"steps.go-cache-size.outputs.fits == 'yes'", "steps.cache-prune.outcome == 'success'"},
		"name: Save the golangci-lint cache":               {"steps.go-cache-size.outputs.lint-fits == 'yes'", "steps.cache-prune.outcome == 'success'"},
	}
	for step, own := range guards {
		block := verifyStepBlock(t, source, step)
		for _, guard := range append([]string{"github.event_name == 'push'", defaultBranch}, own...) {
			if !strings.Contains(block, guard) {
				t.Errorf("verify.yml step %q is not guarded by %q", step, guard)
			}
		}
	}
	// An entry an overlapping run already deleted is answered 404, which is the
	// end the delete exists to reach; any other refusal still fails the step.
	prune := verifyStepBlock(t, source, "name: Remove this shard's previous cache entries")
	for _, required := range []string{`*"(HTTP 404)"*)`, "exit 1"} {
		if !strings.Contains(prune, required) {
			t.Errorf("verify.yml's previous-entry delete lacks %q: a 404 must pass and any other refusal must fail", required)
		}
	}
}

// verifyStepBlock answers one step of verify.yml, from its name to the next
// step, or fails the test when the step is gone.
func verifyStepBlock(t *testing.T, source, step string) string {
	t.Helper()
	start := strings.Index(source, step)
	if start < 0 {
		t.Fatalf("verify.yml lacks %q", step)
	}
	block := source[start:]
	if next := strings.Index(block[1:], "- name:"); next >= 0 {
		block = block[:next+1]
	}
	return block
}

// TestVerifyStageLoopEndsInsideTheJobAndLintsOnEveryCore pins the two
// conditions under which shard 1 can finish `go lint run` and keep its caches.
// VALIDATES: the stage loop has a bound of its own below the job's, so a
// shard that overruns fails that step and its cache steps (which run unless
// the job is canceled) still run; and the loop exports ZE_LINT_JOBS and
// ZE_LINT_MEMLIMIT from the runner, so golangci-lint, which sets GOMAXPROCS
// to its -j, gets every core.
// PREVENTS: shard 1 of verify run 47314763648, which linted on one core of
// four for 80 minutes a pass, was canceled at the job bound, saved nothing,
// and so started every run cold.
// METHOD: read verify.yml with its comments stripped and compare the bounds.
func TestVerifyStageLoopEndsInsideTheJobAndLintsOnEveryCore(t *testing.T) {
	source := stripComments(workflowSource(t, "verify.yml"))
	bound := regexp.MustCompile(`timeout-minutes: (\d+)`)
	jobStart := strings.Index(source, "\n  verify:")
	if jobStart < 0 {
		t.Fatal("verify.yml has no verify job")
	}
	job := bound.FindStringSubmatch(source[jobStart:])
	if job == nil {
		t.Fatal("the verify job declares no timeout-minutes")
	}
	loop := verifyStepBlock(t, source, "name: Run this shard's native verify actions")
	step := bound.FindStringSubmatch(loop)
	if step == nil {
		t.Fatal("the stage loop declares no timeout-minutes, so a shard that overruns is canceled and saves no cache")
	}
	jobMinutes, err := strconv.Atoi(job[1])
	if err != nil {
		t.Fatal(err)
	}
	stepMinutes, err := strconv.Atoi(step[1])
	if err != nil {
		t.Fatal(err)
	}
	if stepMinutes >= jobMinutes {
		t.Errorf("the stage loop's bound (%d minutes) must end inside the job's (%d) so the cache steps after it run", stepMinutes, jobMinutes)
	}
	// `rfc check` compiles from a cold cache too, so its vet gets every core
	// (ZE_VET_JOBS): one core did not finish in run 50361754971.
	for _, required := range []string{`ZE_LINT_JOBS="$(nproc)"`, `ZE_VET_JOBS="$(nproc)"`, "ZE_LINT_MEMLIMIT=", "export ZE_LINT_JOBS ZE_VET_JOBS ZE_LINT_MEMLIMIT"} {
		if !strings.Contains(loop, required) {
			t.Errorf("the stage loop lacks %q", required)
		}
	}
}

func TestVerifyInstallsPinnedNativeTools(t *testing.T) {
	source := stripComments(workflowSource(t, "verify.yml"))
	for _, command := range []string{
		"go install -mod=vendor github.com/golangci/golangci-lint/v2/cmd/golangci-lint\n",
		"go install -mod=vendor honnef.co/go/tools/cmd/staticcheck\n",
		vendoredGovulncheck,
	} {
		if strings.Count(source, command) != 1 {
			t.Errorf("verify.yml must install %q exactly once", command)
		}
	}
	// A vendored install builds the version go.mod requires, so that version
	// must be vendored for the install to have one.
	modules := readFile(t, filepath.Join(repoRoot(t), "vendor", "modules.txt"))
	if !strings.Contains(modules, "\n# golang.org/x/vuln ") {
		t.Error("vendor/modules.txt vendors no golang.org/x/vuln, so the vendored govulncheck install has no pinned version")
	}
}

// vendoredGovulncheck is the one install line both verify.yml and
// govulncheck.yml run, so the nightly scanner is the version verification uses.
const vendoredGovulncheck = "go install -mod=vendor golang.org/x/vuln/cmd/govulncheck\n"

func TestEvidenceNightlyScheduleActionsAndPrivileges(t *testing.T) {
	const name = "evidence-nightly.yml"
	requireScheduledOnly(t, name)
	requireEveryJobStatesItsOwnVerdict(t, name)
	want := []string{
		"test fuzz/run",
		"test integration/iface", "test integration/fib", "test integration/firewall",
		"test integration/traffic", "test integration/gtsm", "test integration/as112",
		"test integration/kernel-module", "test integration/geodns",
		"test integration/interop", "test integration/interop-ipsec", "test integration/interop-radius",
		"test deployment/docker-l2tp-ppp", "test deployment/docker-pppoe-accel",
		"test qemu/docker-lab", "setup docker kernel/check", "setup/appliance-modules",
		"test integration/docker-peers", "test integration/live-rpki",
		"setup/install", "build memory-library/check",
	}
	actions := nativeActions(t, name)
	for _, action := range want {
		if !slices.Contains(actions, action) {
			t.Errorf("%s lacks native action %q; found %v", name, action, actions)
		}
	}
	// The Docker labs run in the Ze-kernel guest (owner D-6); every other VM
	// proof stays in qemu-nightly.yml.
	if slices.ContainsFunc(actions, func(action string) bool {
		return strings.HasPrefix(action, "test qemu/") && action != "test qemu/docker-lab"
	}) {
		t.Errorf("%s must leave VM evidence other than the Docker labs to qemu-nightly.yml: %v", name, actions)
	}
	// Every interop lab stages a ze that enrolls every kernel capability, so
	// each one is refused on the hosted runner's kernel and runs in the guest:
	// radius included, because interoplab.Suite.Run checks the staged ze's
	// Docker kernel for every suite whatever the lab itself needs.
	dockerLabs := map[string]string{
		"interop":        "test integration interop",
		"ipsec-interop":  "test integration interop-ipsec",
		"radius-interop": "test integration interop-radius",
		"l2tp-interop":   "test deployment docker-l2tp-ppp",
		"pppoe-interop":  "test deployment docker-pppoe-accel",
	}
	for _, job := range jobBlocks(t, name) {
		lab, isLab := dockerLabs[job.name]
		if !isLab {
			if strings.Contains(job.body, "docker-lab") {
				t.Errorf("%s job %q runs in the Ze-kernel guest but is not one of the Docker labs", name, job.name)
			}
			continue
		}
		delete(dockerLabs, job.name)
		for _, required := range []string{
			`./le test qemu docker-lab lab "` + lab + `"`,
			"actions/cache/restore@55cc8345863c7cc4c66a329aec7e433d2d1c52a9", "actions/cache/save@55cc8345863c7cc4c66a329aec7e433d2d1c52a9",
			"./le build host-driver",
			"./bin/ze-host appliance kernel --target runtime --arch amd64",
			"./le setup docker kernel check ze tmp/qemu/linux-amd64/ze",
			"hashFiles('tmp/qemu/linux-amd64/ze') != ''",
		} {
			if !strings.Contains(job.body, required) {
				t.Errorf("%s job %q runs its Docker lab without %q", name, job.name, required)
			}
		}
		// The docker-host image builds under GOPROXY=off over third_party/gokrazy/modcache,
		// so the cache fill MUST run before the lab, never after it.
		fill := strings.Index(job.body, "run: ./le setup appliance-modules")
		labStep := strings.Index(job.body, "./le test qemu docker-lab")
		if fill < 0 {
			t.Errorf("%s job %q builds the docker-host image without filling the module cache", name, job.name)
		}
		if fill > labStep {
			t.Errorf("%s job %q fills the module cache after its Docker lab", name, job.name)
		}
	}
	for job := range dockerLabs {
		t.Errorf("%s has no %q job running its Docker lab in the Ze-kernel guest", name, job)
	}
	for _, job := range jobBlocks(t, name) {
		if job.name == "integration" && !strings.Contains(job.body, `sudo -E env "PATH=$PATH"`) {
			t.Error("kernel integration must preserve the toolchain under sudo")
		}
	}
	// The package-test containers run no Ze, so the Ze-kernel check does not
	// apply and they use the hosted runner's own Docker (spec Q-10, AC-26):
	// each verb has its own job, runs as the runner user, and stays out of the
	// guest, which the loop above already refuses for any non-lab job.
	ownDocker := map[string]string{
		"docker-peers": "./le test integration docker-peers",
		"live-rpki":    "./le test integration live-rpki",
	}
	for _, job := range jobBlocks(t, name) {
		command, isOwnDocker := ownDocker[job.name]
		if !isOwnDocker {
			continue
		}
		delete(ownDocker, job.name)
		if !ownDockerCommandRunsAsRunner(t, workflowSource(t, name), job.name, command) {
			t.Errorf("%s job %q must run exactly %q as the runner user; its containers need only the runner's Docker group", name, job.name, command)
		}
	}
	for job := range ownDocker {
		t.Errorf("%s has no %q job running on the hosted runner's own Docker", name, job)
	}
}

// ownDockerCommandRunsAsRunner reads the owning YAML run step, not preparation
// steps that may need sudo. Requiring the exact command and a built-in runner
// shell refuses wrappers and guest routing without interpreting arbitrary shell.
func ownDockerCommandRunsAsRunner(t *testing.T, source, jobName, command string) bool {
	t.Helper()
	type runDefaults struct {
		Run struct {
			Shell string `yaml:"shell"`
		} `yaml:"run"`
	}
	var document struct {
		Defaults runDefaults `yaml:"defaults"`
		Jobs     map[string]struct {
			Defaults runDefaults `yaml:"defaults"`
			Steps    []struct {
				Run   string `yaml:"run"`
				Shell string `yaml:"shell"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(source), &document); err != nil {
		t.Fatalf("parse workflow run steps: %v", err)
	}
	actions := nativeActionsIn(command)
	if len(actions) != 1 {
		t.Fatalf("expected one native action in %q; found %v", command, actions)
	}
	// A quoted native command may be a shell -c payload. Conservatively count
	// it as another owner rather than assume that the shell never executes it.
	quotes := strings.NewReplacer("'", " ", `"`, " ")
	owners := 0
	job := document.Jobs[jobName]
	for _, step := range job.Steps {
		stepActions := nativeActionsIn(step.Run)
		if !slices.Contains(stepActions, actions[0]) {
			stepActions = nativeActionsIn(quotes.Replace(step.Run))
		}
		if !slices.Contains(stepActions, actions[0]) {
			continue
		}
		owners++
		if strings.TrimSpace(step.Run) != command {
			return false
		}
		// GitHub selects the most specific shell: step, job, then workflow.
		// Custom templates are not proof of runner-owned execution.
		shell := step.Shell
		if shell == "" {
			shell = job.Defaults.Run.Shell
		}
		if shell == "" {
			shell = document.Defaults.Run.Shell
		}
		if shell != "" && shell != "bash" && shell != "sh" {
			return false
		}
	}
	return owners == 1
}

// TestOwnDockerCommandRunsAsRunner pins the privilege boundary with owned YAML
// fixtures: preparation may elevate, but every invocation of the test stays
// exactly the native command in its own unprivileged run step.
func TestOwnDockerCommandRunsAsRunner(t *testing.T) {
	const command = "./le test integration docker-peers"
	for _, test := range []struct {
		name     string
		workflow string
		job      string
		steps    string
		want     bool
	}{
		{
			name:  "privileged preparation",
			steps: "    - run: sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0\n    - run: " + command + "\n",
			want:  true,
		},
		{
			name:  "block run scalar",
			steps: "    - run: |\n        " + command + "\n",
			want:  true,
		},
		{
			name:  "sudo test",
			steps: "    - run: sudo -E env PATH=$PATH " + command + "\n",
		},
		{
			name:  "sudo test beside valid invocation",
			steps: "    - run: " + command + "\n    - run: sudo " + command + "\n",
		},
		{
			name:  "single-quoted sudo duplicate",
			steps: "    - run: " + command + "\n    - run: sudo bash -c '" + command + "'\n",
		},
		{
			name:  "double-quoted sudo duplicate",
			steps: "    - run: " + command + "\n    - run: sudo bash -c \"" + command + "\"\n",
		},
		{
			name:  "privileged step shell",
			steps: "    - run: " + command + "\n      shell: sudo -E bash {0}\n",
		},
		{
			name:  "privileged job shell",
			job:   "    defaults:\n      run:\n        shell: sudo -E bash {0}\n",
			steps: "    - run: " + command + "\n",
		},
		{
			name:     "privileged workflow shell",
			workflow: "defaults:\n  run:\n    shell: sudo -E bash {0}\n",
			steps:    "    - run: " + command + "\n",
		},
		{
			name:     "step shell overrides privileged defaults",
			workflow: "defaults:\n  run:\n    shell: sudo -E bash {0}\n",
			job:      "    defaults:\n      run:\n        shell: sudo -E bash {0}\n",
			steps:    "    - run: " + command + "\n      shell: bash\n",
			want:     true,
		},
		{
			name:     "job shell overrides privileged workflow default",
			workflow: "defaults:\n  run:\n    shell: sudo -E bash {0}\n",
			job:      "    defaults:\n      run:\n        shell: sh\n",
			steps:    "    - run: " + command + "\n",
			want:     true,
		},
		{
			name:  "privileged preparation shell",
			steps: "    - run: sysctl -w kernel.apparmor_restrict_unprivileged_userns=0\n      shell: sudo bash {0}\n    - run: " + command + "\n",
			want:  true,
		},
		{
			name:  "privileged test block",
			steps: "    - run: |\n        sudo " + command + "\n",
		},
		{
			name:  "guest wrapper",
			steps: "    - run: ./le test qemu docker-lab lab 'test integration docker-peers'\n",
		},
		{
			name:  "command only in step name",
			steps: "    - name: 'run: " + command + "'\n      run: echo no-test\n",
		},
		{
			name:  "different native action",
			steps: "    - run: ./le test integration live-rpki\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := test.workflow + "jobs:\n  docker-peers:\n" + test.job + "    steps:\n" + test.steps
			if got := ownDockerCommandRunsAsRunner(t, source, "docker-peers", command); got != test.want {
				t.Errorf("runner-owned test command = %t, want %t", got, test.want)
			}
		})
	}
}

func TestQEMUNightlyScheduleActionsCachesAndBudgets(t *testing.T) {
	const name = "qemu-nightly.yml"
	// Advisory is the schedule-only trigger, so requireScheduledOnly is the
	// whole of it, and each job states its own verdict: a job-level
	// `continue-on-error: true` would report a failed run as a success.
	//
	// MUTATION: (.github/workflows/qemu-nightly.yml,
	// "    runs-on: ubuntu-latest\n    timeout-minutes: 180",
	// "    runs-on: ubuntu-latest\n    continue-on-error: true\n    timeout-minutes: 180"):
	// the needs-linux job reports success when it fails, and this test refuses it.
	requireScheduledOnly(t, name)
	requireEveryJobStatesItsOwnVerdict(t, name)
	source := workflowSource(t, name)
	for _, budget := range []string{"timeout-minutes: 180", "timeout-minutes: 120", "timeout-minutes: 225"} {
		if !strings.Contains(source, budget) {
			t.Errorf("%s lacks %s", name, budget)
		}
	}
	for _, job := range jobBlocks(t, name) {
		if !strings.Contains(job.body, "actions/cache/restore@55cc8345863c7cc4c66a329aec7e433d2d1c52a9") || !strings.Contains(job.body, "actions/cache/save@55cc8345863c7cc4c66a329aec7e433d2d1c52a9") {
			t.Errorf("%s job %q must restore and save the runtime kernel cache", name, job.name)
		}
		if strings.Contains(job.body, "./le test qemu run") {
			for _, required := range []string{
				"./le build host-driver",
				"./bin/ze-host appliance kernel --target runtime --arch amd64",
				"kernel tmp/kernel/build/vmlinuz",
			} {
				if !strings.Contains(job.body, required) {
					t.Errorf("%s job %q runs a VM without %q", name, job.name, required)
				}
			}
		}
	}
	for _, proof := range []string{
		"test qemu all", "TestLDPInteropFRR", "TestISISInteropFRR",
		"test qemu vrrp-keepalived", "test deployment gokrazy-l2tp-ppp",
		"test qemu pppoe-accel", "test qemu pppoe", "TestAttachTCX_CountsTraffic",
	} {
		if !strings.Contains(source, proof) {
			t.Errorf("%s lacks proof %q", name, proof)
		}
	}
	for _, identity := range []string{
		"test qemu/all", "test qemu/vrrp-keepalived",
		"test qemu/pppoe-accel", "test qemu/pppoe",
	} {
		actionExists(t, identity)
	}
}

func TestCapabilityGatedTestsHaveANativeVMHome(t *testing.T) {
	source := workflowSource(t, "qemu-nightly.yml")
	if !strings.Contains(source, "ZE_QEMU_LINUX_ONLY=1") || !strings.Contains(source, "test qemu all") {
		t.Fatal("capability-gated fixtures need the Linux-only native VM run")
	}
	root := filepath.Join(repoRoot(t), "test")
	found := 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".ci" {
			return nil
		}
		fixture := readFile(t, path)
		if !strings.Contains(fixture, "option=needs-linux:caps=") {
			return nil
		}
		found++
		for line := range strings.SplitSeq(fixture, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "skip-env:") && strings.Contains(trimmed, "var=ZE_QEMU") {
				t.Errorf("%s opts out of its native VM home with %q", path, trimmed)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no capability-gated fixture found")
	}
}

func TestPerfNightlyRemainsScheduledAndNative(t *testing.T) {
	const name = "perf-nightly.yml"
	requireScheduledOnly(t, name)
	source := workflowSource(t, name)
	for _, required := range []string{"./le perf track --check test/perf/history/ze.ndjson"} {
		if !strings.Contains(source, required) {
			t.Errorf("%s lacks %q", name, required)
		}
	}
}

func TestVulnerabilityWorkflowRemainsScheduledAndUsesSharedAction(t *testing.T) {
	const name = "govulncheck.yml"
	requireScheduledOnly(t, name)
	if !strings.Contains(onBlock(t, name), "workflow_dispatch:") {
		t.Error("govulncheck.yml must retain manual dispatch")
	}
	if actions := nativeActions(t, name); !slices.Equal(actions, []string{"verify deps/vulnerability"}) {
		t.Fatalf("govulncheck.yml actions = %v", actions)
	}
	if strings.Count(stripComments(workflowSource(t, name)), vendoredGovulncheck) != 1 {
		t.Error("govulncheck.yml must install the scanner version used by verification")
	}
}

// TestDependabotBranchesGetTheVendorPatches pins the repair of a Dependabot Go
// update. Dependabot runs a plain `go mod vendor`, which returns every
// vendored file to upstream and drops Ze's vendor patches
// (internal/le/vendorpatch/patches): PR #38 lost the netlink library SrcPortMask
// patch, and every verify shard failed to build le. VALIDATES: a workflow
// runs on Dependabot's go_modules branches, applies every patch of the
// directory (never a list of its own) with the already-applied probe
// applyVendorPatches uses, pushes the result back, and dispatches verify on it,
// because a push made with the workflow token starts no workflow; verify.yml
// accepts that dispatch. METHOD: read both workflow files.
func TestDependabotBranchesGetTheVendorPatches(t *testing.T) {
	const name = "dependabot-vendor-patches.yml"
	on := onBlock(t, name)
	if !strings.Contains(on, "dependabot/go_modules/**") {
		t.Errorf("%s must run on Dependabot's go_modules branches", name)
	}
	source := stripComments(workflowSource(t, name))
	for _, required := range []string{
		"github.actor == 'dependabot[bot]'",
		"contents: write",
		"actions: write",
		"internal/le/vendorpatch/patches/*.patch",
		`git apply --reverse --check "$patch"`,
		`git apply "$patch"`,
		"git push",
		"gh workflow run verify.yml",
	} {
		if !strings.Contains(source, required) {
			t.Errorf("%s lacks %q", name, required)
		}
	}
	if !strings.Contains(onBlock(t, "verify.yml"), "workflow_dispatch:") {
		t.Error("verify.yml must accept workflow_dispatch, or the patched Dependabot commit is never verified")
	}
}

func TestCodeQLKeepsOnlyTheShippedLanguagePopulation(t *testing.T) {
	source := workflowSource(t, "codeql.yml")
	languageRow := regexp.MustCompile(`(?m)^\s*-\s+language:\s+([a-z-]+)\s*$`)
	var languages []string
	for _, match := range languageRow.FindAllStringSubmatch(source, -1) {
		languages = append(languages, match[1])
	}
	want := []string{"go", "javascript-typescript"}
	if !slices.Equal(languages, want) {
		t.Errorf("codeql.yml languages = %v, want %v", languages, want)
	}
	if !strings.Contains(source, "./le repo feature-tags update") {
		t.Error("CodeQL tag provenance must name the current native producer")
	}
}

// TestReleaseWorkflowCallsRegisteredActions pins the read-only CI witness
// contract of `.github/workflows/release-rebuild.yml` (spec-release-build AC-27).
// VALIDATES: tag trigger, top-level `contents: read` permission only with no
// job overrides, zero `secrets.` references, verdict preservation on every job,
// `release-hashes` upload of `hashes.json`, and every `./le` invocation
// resolving to a registered action in leroot.
// PREVENTS: privilege creep in the untrusted tag-triggered rebuild workflow or
// a broken CLI spelling that silently fails during a release.
func TestReleaseWorkflowCallsRegisteredActions(t *testing.T) {
	const name = "release-rebuild.yml"
	source := workflowSource(t, name)
	stripped := stripComments(source)

	var doc struct {
		On struct {
			Push struct {
				Tags []string `yaml:"tags"`
			} `yaml:"push"`
		} `yaml:"on"`
		Permissions map[string]string `yaml:"permissions"`
		Jobs        map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(source), &doc); err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}

	wantTagPattern := "[0-9][0-9].[0-9][0-9].[0-9][0-9]*"
	if !slices.Contains(doc.On.Push.Tags, wantTagPattern) {
		t.Errorf("%s push.tags = %v, want %q", name, doc.On.Push.Tags, wantTagPattern)
	}

	if len(doc.Permissions) != 1 || doc.Permissions["contents"] != "read" {
		t.Errorf("%s top-level permissions = %v, want only contents: read (AC-27)", name, doc.Permissions)
	}
	for jobName, job := range doc.Jobs {
		if len(job.Permissions) > 0 {
			t.Errorf("%s job %q declares extra permissions %v; only top-level contents: read is permitted", name, jobName, job.Permissions)
		}
	}
	if strings.Contains(stripped, "secrets.") {
		t.Errorf("%s must not reference any secrets (AC-27)", name)
	}

	requireEveryJobStatesItsOwnVerdict(t, name)

	actions := nativeActions(t, name)
	wantActions := []string{"build release/rebuild", "build release/smoke"}
	if !slices.Equal(actions, wantActions) {
		t.Fatalf("%s native actions = %v, want %v", name, actions, wantActions)
	}
	for _, identity := range actions {
		actionExists(t, identity)
	}

	for _, required := range []string{
		"name: release-hashes",
		"hashes.json",
		"if-no-files-found: error",
	} {
		if !strings.Contains(stripped, required) {
			t.Errorf("%s missing %q", name, required)
		}
	}
}
