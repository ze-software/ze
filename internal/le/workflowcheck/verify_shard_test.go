// Design: docs/architecture/testing/ci-workflows.md -- the stage loop and what a shard keeps
// Related: workflowcheck_test.go -- the shape of the same steps
// Related: automation_test.go -- workflowStepRun

package workflowcheck

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"
)

const (
	stageLoopStep = "Run this shard's native verify actions"
	keepsStep     = "Decide which caches this shard keeps"
	measureStep   = "Measure the build caches against the save limit"
	pruneStep     = "Remove this shard's previous cache entries"
)

// shardOf answers the shard, counted from one, that the workflow's round-robin
// rule gives the stage at number, counted from one.
func shardOf(number, shards int) int {
	return (number-1)%shards + 1
}

// TestEachHeavyStageHasAShardOfItsOwn holds the shard count and the heavy stages
// (verifyengine.HeavyStages: lint, the Staticcheck pieces, the cached and race
// unit pieces, the gating suites) in agreement.
//
// Two heavy stages on one shard put two parts of an hour or more on one clock,
// and the second was cut off at the bound: shard 1 of verify run 50208795881 ran
// lint, a Staticcheck piece and the cached unit pass, which never finished.
// Coverage is not what this guards: TestVerifyShardsCoverEveryNativeStage does.
// METHOD: deal the full population by the workflow's rule and refuse a shard
// holding two heavy stages, and a heavy stage the population does not hold.
func TestEachHeavyStageHasAShardOfItsOwn(t *testing.T) {
	shards := len(shardIndices(t, workflowSource(t, "verify.yml")))
	heavy := map[string]bool{}
	for _, stage := range verifyengine.HeavyStages() {
		heavy[stage.Identity.Name] = true
	}
	if len(heavy) == 0 {
		t.Fatal("the verifier names no heavy stage")
	}
	held := map[int][]string{}
	for index, stage := range verifyengine.StagesForMode(verifyengine.Mode) {
		if !heavy[stage.Identity.Name] {
			continue
		}
		delete(heavy, stage.Identity.Name)
		shard := shardOf(index+1, shards)
		held[shard] = append(held[shard], stage.Identity.Name)
	}
	for name := range heavy {
		t.Errorf("heavy stage %q is not in the full population", name)
	}
	for shard, names := range held {
		if len(names) != 1 {
			t.Errorf("shard %d of %d runs the heavy stages %v, want one: add a shard to the matrix of verify.yml for each heavy stage past the count",
				shard, shards, names)
		}
	}
}

// runStep runs one step of verify.yml's verify job as GitHub runs a step with no
// shell key (`bash -e {0}`), in dir, with the programs of bin ahead of the
// host's, and answers its output and exit code.
func runStep(t *testing.T, step, dir, bin string, environment ...string) (string, int) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "step.sh")
	if err := os.WriteFile(script, []byte(workflowStepRun(t, "verify.yml", "verify", step)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "bash", "-e", script) // #nosec G204 -- the script is this repository's own workflow step.
	command.Dir = dir
	command.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	command.Env = append(command.Env, environment...)
	output, err := command.CombinedOutput()
	if err == nil {
		return string(output), 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("run the %q step: %v\n%s", step, err, output)
	}
	return string(output), exit.ExitCode()
}

// writeProgram writes an executable shell script a step calls.
func writeProgram(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil { //nolint:gosec // the step executes it
		t.Fatal(err)
	}
}

// shardRun is one run of the stage loop over a fixture le.
type shardRun struct {
	output  string
	code    int
	table   string
	summary string
}

// runStageLoop runs the stage loop as shard 1 of 2 over four stages, of which it
// is dealt the first and the third. The fixture le answers 7 for the stage
// `slow one`; availableMiB is what the fixture meminfo reports, and minutes is
// the time the loop gives its stages.
func runStageLoop(t *testing.T, availableMiB int, minutes string) shardRun {
	t.Helper()
	dir, bin := t.TempDir(), t.TempDir()
	writeProgram(t, filepath.Join(dir, "le"), `case "$*" in
"verify list full") printf 'big lint/run\nother/check\nslow/one\nother/last\n' ;;
"verify scope dir "*) mkdir -p "$4"; printf 'root %s\n./...\n' "$PWD" > "$4/scope-packages.txt"; printf 'core\n' > "$4/scope-tags.txt" ;;
"slow one") echo "ran slow one"; exit 7 ;;
*) sleep 3; echo "ran $*" ;;
esac
`)
	writeProgram(t, filepath.Join(bin, "nproc"), "echo 4\n")
	// The options name the kill delay and the bound; the rest is the stage.
	writeProgram(t, filepath.Join(bin, "timeout"), "shift 2\nexec \"$@\"\n")
	meminfo := filepath.Join(dir, "meminfo")
	content := "MemTotal:       16384000 kB\nMemAvailable:   " + strconv.Itoa(availableMiB*1024) + " kB\n"
	if err := os.WriteFile(meminfo, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	table, summary := filepath.Join(dir, "table"), filepath.Join(dir, "summary")
	output, code := runStep(t, stageLoopStep, dir, bin,
		"SHARD_INDEX=1", "SHARD_TOTAL=2", "STAGE_MINUTES="+minutes,
		"STAGE_LIST="+filepath.Join(dir, "stages"), "SHARD_LIST="+filepath.Join(dir, "share"),
		"STAGE_TABLE="+table, "SCOPE_DIR="+filepath.Join(dir, "verify-scope"),
		"GITHUB_STEP_SUMMARY="+summary,
		"MEMINFO="+meminfo, "MEM_LOWEST="+filepath.Join(dir, "lowest"),
		"MEM_FLOOR_MIB=2048", "MEM_SAMPLE_SECONDS=1")
	return shardRun{output: output, code: code, table: readFile(t, table), summary: readFile(t, summary)}
}

// TestVerifyStageLoopReportsEveryStage runs the stage loop over a fixture le.
// VALIDATES: the shard runs its share in reverse, so its heavy stage, which
// opens the list, runs last; a red stage does not stop the next one and its code
// is the step's; every stage leaves one line with its verdict, its time and the
// least memory available, in the log and on the summary page; and a shard that
// never runs short of memory prints no memory line.
// PREVENTS: a reader measuring stages from log timestamps, and a red stage
// hiding the ones after it.
func TestVerifyStageLoopReportsEveryStage(t *testing.T) {
	run := runStageLoop(t, 8000, "150")
	if run.code != 7 {
		t.Errorf("the step answered %d, want the red stage's 7:\n%s", run.code, run.output)
	}
	red, green := strings.Index(run.output, "ran slow one"), strings.Index(run.output, "ran big lint run")
	if red < 0 || green < red {
		t.Errorf("the shard ran its stages at %d and %d, want the last of its share first and both run:\n%s", red, green, run.output)
	}
	if strings.Contains(run.output, "ran other") {
		t.Errorf("shard 1 of 2 ran a stage of shard 2:\n%s", run.output)
	}
	rows := strings.Split(strings.TrimSpace(run.table), "\n")
	if len(rows) != 2 {
		t.Fatalf("the table holds %d rows, want one for each of the 2 stages:\n%s", len(rows), run.table)
	}
	for index, want := range []string{`^FAIL \(exit 7\) +0m\d\ds .* \./le slow one$`, `^pass +0m\d\ds  memory low +8000 MiB .* \./le big lint run$`} {
		if !regexp.MustCompile(want).MatchString(rows[index]) {
			t.Errorf("row %d is %q, want a match of %s", index+1, rows[index], want)
		}
	}
	if !strings.Contains(run.summary, run.table) {
		t.Errorf("the summary page lacks the table:\n%s", run.summary)
	}
	if strings.Contains(run.output, "low memory:") {
		t.Errorf("a shard above the floor printed a memory line:\n%s", run.output)
	}
}

// TestVerifyStageLoopNamesWhatUsesTheMemory runs the stage loop with available
// memory under the floor.
// VALIDATES: the log gets a line naming the available memory, the free disk and
// the largest processes while the stage still runs, and one line only while the
// figure does not fall further. PREVENTS: a lost runner leaving no trace of what
// used its memory, and a sampler that fills the log.
func TestVerifyStageLoopNamesWhatUsesTheMemory(t *testing.T) {
	run := runStageLoop(t, 900, "150")
	lines := regexp.MustCompile(`(?m)^low memory: 900 MiB available, \d+ MiB of disk free; largest processes:( \d+ MiB .+;)+$`).FindAllString(run.output, -1)
	if len(lines) != 1 {
		t.Errorf("the log holds %d memory lines, want 1:\n%s", len(lines), run.output)
	}
	if at, table := strings.Index(run.output, "low memory:"), strings.Index(run.output, "every stage:"); at < 0 || at > table {
		t.Errorf("the memory line is at %d and the closing table at %d, want it while a stage runs", at, table)
	}
}

// TestVerifyStageLoopNamesTheStagesItHadNoTimeFor runs the stage loop with no
// time left.
// VALIDATES: no stage starts, each is named as not run, and the step is red.
// PREVENTS: a shard that ran out of time reading as one that passed.
func TestVerifyStageLoopNamesTheStagesItHadNoTimeFor(t *testing.T) {
	run := runStageLoop(t, 8000, "0")
	if run.code == 0 {
		t.Error("a shard that ran no stage answered 0")
	}
	if strings.Contains(run.output, "ran ") {
		t.Errorf("a stage ran with no time left:\n%s", run.output)
	}
	if got := strings.Count(run.table, "NOT RUN (no time left)"); got != 2 {
		t.Errorf("the table names %d stages as not run, want 2:\n%s", got, run.table)
	}
}

// TestVerifyStageLoopStopsBeforeItsStep compares the three bounds of a shard.
// VALIDATES: the minutes the loop gives its stages end inside the step's bound.
// PREVENTS: the step's bound cutting the loop, which leaves the stage's
// processes writing into the caches the next steps read, and no table.
func TestVerifyStageLoopStopsBeforeItsStep(t *testing.T) {
	block := verifyStepBlock(t, stripComments(workflowSource(t, "verify.yml")), "name: "+stageLoopStep)
	number := func(pattern string) int {
		match := regexp.MustCompile(pattern).FindStringSubmatch(block)
		if match == nil {
			t.Fatalf("the stage loop's step holds no %s", pattern)
		}
		value, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	stages, step := number(`STAGE_MINUTES: "(\d+)"`), number(`timeout-minutes: (\d+)`)
	if stages >= step {
		t.Errorf("the loop gives its stages %d minutes inside a step of %d; it must stop them first", stages, step)
	}
}

// TestLintPassEndsInsideTheStageLoop compares the bound of one golangci-lint
// pass with the time a shard gives its stages.
// VALIDATES: .golangci.yml bounds a pass, and below STAGE_MINUTES. PREVENTS: a
// lint bound raised past the loop's, which would stop the stage without the
// message golangci-lint prints, and a bound of zero, which is none.
func TestLintPassEndsInsideTheStageLoop(t *testing.T) {
	var lint struct {
		Run struct {
			Timeout string `yaml:"timeout"`
		} `yaml:"run"`
	}
	if err := yaml.Unmarshal([]byte(readFile(t, filepath.Join(repoRoot(t), ".golangci.yml"))), &lint); err != nil {
		t.Fatal(err)
	}
	pass, err := time.ParseDuration(lint.Run.Timeout)
	if err != nil {
		t.Fatalf("read run.timeout of .golangci.yml: %v", err)
	}
	if pass <= 0 {
		t.Errorf("a golangci-lint pass has the bound %s, which is none", pass)
	}
	block := verifyStepBlock(t, stripComments(workflowSource(t, "verify.yml")), "name: "+stageLoopStep)
	match := regexp.MustCompile(`STAGE_MINUTES: "(\d+)"`).FindStringSubmatch(block)
	if match == nil {
		t.Fatal("the stage loop's step holds no STAGE_MINUTES")
	}
	minutes, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatal(err)
	}
	if stages := time.Duration(minutes) * time.Minute; pass >= stages {
		t.Errorf("a golangci-lint pass may take %s inside a loop of %s; it must end first", pass, stages)
	}
}

// TestVerifyKeepsCachesOfTheShardsThatEarnThem runs the keep decision for every
// shard over the real stage list.
// VALIDATES: each shard with a Staticcheck piece keeps its matrix cache and no
// other does; the shard of the first Staticcheck piece keeps its build cache
// and the lint shard its lint cache, and no other does, which is the count
// GO_CACHE_SAVE_LIMIT_MIB is sized for; the build cache every shard falls back
// to is the first piece's; and a rerun that restored its own entry keeps none.
// PREVENTS: thirteen shards filling the repository's 10 GB, a fallback that
// names a shard that saves nothing, and a lint shard that saves its Go cache
// with its lint results, which is too large, so that it saves neither.
func TestVerifyKeepsCachesOfTheShardsThatEarnThem(t *testing.T) {
	source := workflowSource(t, "verify.yml")
	shards := len(shardIndices(t, source))
	stages := verifyengine.StagesForMode(verifyengine.Mode)
	keeps := func(shard int, hit string) (staticcheck, build, lint bool) {
		dir := t.TempDir()
		var share []string
		for index, stage := range stages {
			if shardOf(index+1, shards) == shard {
				share = append(share, stage.Identity.Name)
			}
		}
		list, answer := filepath.Join(dir, "share"), filepath.Join(dir, "output")
		if err := os.WriteFile(list, []byte(strings.Join(share, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		output, code := runStep(t, keepsStep, dir, dir,
			"SHARD_LIST="+list, "GITHUB_OUTPUT="+answer, "STATICCHECK_HIT="+hit, "BUILD_HIT="+hit, "LINT_HIT="+hit)
		if code != 0 {
			t.Fatalf("shard %d's keep decision answered %d:\n%s", shard, code, output)
		}
		written := strings.Split(readFile(t, answer), "\n")
		return slices.Contains(written, "staticcheck=yes"), slices.Contains(written, "build=yes"), slices.Contains(written, "lint=yes")
	}
	var building, linting []int
	for shard := 1; shard <= shards; shard++ {
		judgesPiece, wantLint, firstPiece := false, false, false
		for index, stage := range stages {
			if shardOf(index+1, shards) != shard {
				continue
			}
			if stage.Identity.Command == "go staticcheck" {
				judgesPiece = true
				firstPiece = stage.Identity.Args[2] == "1"
			}
			if stage.Identity.Name == "go lint/run" {
				wantLint = true
			}
		}
		if firstPiece {
			fallback := "-shard" + strconv.Itoa(shard) + "of${{ strategy.job-total }}-\n"
			if strings.Count(source, fallback) != 1 {
				t.Errorf("verify.yml names the first Staticcheck piece's shard %d in %d build cache fallbacks, want 1 (%q)", shard, strings.Count(source, fallback), fallback)
			}
		}
		staticcheck, build, lint := keeps(shard, "false")
		if staticcheck != judgesPiece {
			t.Errorf("shard %d keeps its Staticcheck cache: %t, want %t", shard, staticcheck, judgesPiece)
		}
		if build != firstPiece {
			t.Errorf("shard %d keeps its build cache: %t, want %t", shard, build, firstPiece)
		}
		if lint != wantLint {
			t.Errorf("shard %d keeps its lint cache: %t, want %t", shard, lint, wantLint)
		}
		if build {
			building = append(building, shard)
		}
		if lint {
			linting = append(linting, shard)
		}
		if rerunStaticcheck, rerunBuild, rerunLint := keeps(shard, "true"); rerunStaticcheck || rerunBuild || rerunLint {
			t.Errorf("shard %d saves again what it restored under this commit", shard)
		}
	}
	if len(building) != 1 {
		t.Errorf("shards %v keep a build cache, want the 1 the save limit is sized for", building)
	}
	if len(linting) != 1 {
		t.Errorf("shards %v keep a lint cache, want the 1 the save limit is sized for", linting)
	}
}

// TestVerifyMeasuresWhatTheShardSaves runs the measuring step over a fixture
// cache directory holding 4 MiB of Go cache and 1 MiB of lint cache, with a zstd
// that does not compress.
// VALIDATES: the lint shard is judged on its lint cache alone and the build
// shard on its build cache, each against the limit, and a shard that left
// nothing, or directories with no entry in them, saves nothing. PREVENTS: the Go
// cache of the lint shard, which is past the limit, keeping its lint results from
// being saved (verify run 50361754971), and a lint stage that failed before its
// first pass replacing the saved entry with an empty one.
func TestVerifyMeasuresWhatTheShardSaves(t *testing.T) {
	for _, test := range []struct {
		name, build, lint, limit string
		// empty leaves no cache directory; dropped leaves what the drop step
		// leaves of one whose every entry is unused.
		empty, dropped bool
		want           string
	}{
		{name: "lint under a limit the Go cache passes", build: "no", lint: "yes", limit: "2", want: "lint-fits=yes"},
		{name: "lint past the limit", build: "no", lint: "yes", limit: "0", want: "lint-fits=no"},
		{name: "build under the limit", build: "yes", lint: "no", limit: "8", want: "fits=yes"},
		{name: "build past the limit", build: "yes", lint: "no", limit: "2", want: "fits=no"},
		{name: "nothing left to save", build: "no", lint: "yes", limit: "2", empty: true, want: "lint-fits=no"},
		{name: "every lint entry dropped", build: "no", lint: "yes", limit: "2", dropped: true, want: "lint-fits=no"},
		{name: "every build entry dropped", build: "yes", lint: "no", limit: "2", dropped: true, want: "fits=no"},
	} {
		t.Run(test.name, func(t *testing.T) {
			home, bin := t.TempDir(), t.TempDir()
			writeProgram(t, filepath.Join(bin, "zstd"), "exec cat\n")
			if !test.empty {
				for directory, mebibytes := range map[string]int{"go-cache": 4, "golangci-lint-cache": 1} {
					entries := filepath.Join(home, ".cache", "ze", directory, "ab")
					if err := os.MkdirAll(entries, 0o700); err != nil {
						t.Fatal(err)
					}
					if test.dropped {
						if err := os.WriteFile(filepath.Join(home, ".cache", "ze", directory, "trim.txt"), []byte("1\n"), 0o600); err != nil {
							t.Fatal(err)
						}
						continue
					}
					if err := os.WriteFile(filepath.Join(entries, "entry"), make([]byte, mebibytes<<20), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			answer := filepath.Join(home, "output")
			output, code := runStep(t, measureStep, home, bin, "HOME="+home, "GITHUB_OUTPUT="+answer,
				"GO_CACHE_SAVE_LIMIT_MIB="+test.limit, "BUILD="+test.build, "LINT="+test.lint)
			if code != 0 {
				t.Fatalf("the step answered %d:\n%s", code, output)
			}
			if got := strings.TrimSpace(readFile(t, answer)); got != test.want {
				t.Errorf("the step answered %q, want %q:\n%s", got, test.want, output)
			}
		})
	}
}

// cacheStep is one step of verify.yml's verify job that restores or saves a
// cache, with the inputs GitHub matches an entry by.
type cacheStep struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	Uses string `yaml:"uses"`
	With struct {
		Path        string `yaml:"path"`
		Key         string `yaml:"key"`
		RestoreKeys string `yaml:"restore-keys"`
	} `yaml:"with"`
}

// verifyCacheSteps answers the steps of verify.yml's verify job that restore a
// cache, by step id, and the steps that save one, in order.
func verifyCacheSteps(t *testing.T) (map[string]cacheStep, []cacheStep) {
	t.Helper()
	var document struct {
		Jobs map[string]struct {
			Steps []cacheStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(workflowSource(t, "verify.yml")), &document); err != nil {
		t.Fatal(err)
	}
	restores := map[string]cacheStep{}
	var saves []cacheStep
	for _, step := range document.Jobs["verify"].Steps {
		if strings.HasPrefix(step.Uses, "actions/cache/restore@") {
			restores[step.ID] = step
		}
		if strings.HasPrefix(step.Uses, "actions/cache/save@") {
			saves = append(saves, step)
		}
	}
	return restores, saves
}

// TestVerifySavesEachCacheUnderThePathsItRestores compares each save step with
// the restore step whose key it saves under.
// VALIDATES: the two name the same path list, and every restored cache is saved
// by one step. PREVENTS: a path list shortened on one side: GitHub matches an
// entry by its path list as well as its key, so no shard would find the saved
// entry and every one would start cold on every push, with nothing red.
func TestVerifySavesEachCacheUnderThePathsItRestores(t *testing.T) {
	restores, saves := verifyCacheSteps(t)
	if len(restores) == 0 {
		t.Fatal("verify.yml restores no cache")
	}
	primaryKey := regexp.MustCompile(`^\$\{\{ steps\.([a-z-]+)\.outputs\.cache-primary-key \}\}$`)
	saved := map[string]int{}
	for _, save := range saves {
		match := primaryKey.FindStringSubmatch(save.With.Key)
		if match == nil {
			t.Errorf("step %q saves under %q, want the primary key of a restore step", save.Name, save.With.Key)
			continue
		}
		id := match[1]
		restore, found := restores[id]
		if !found {
			t.Errorf("step %q saves under the key of step %q, which restores no cache", save.Name, id)
			continue
		}
		saved[id]++
		if save.With.Path != restore.With.Path {
			t.Errorf("step %q saves the paths %q and step %q restores %q; GitHub finds an entry only under the list it was saved with",
				save.Name, save.With.Path, restore.Name, restore.With.Path)
		}
	}
	for id, restore := range restores {
		if saved[id] != 1 {
			t.Errorf("%d steps save what step %q restores, want 1", saved[id], restore.Name)
		}
	}
}

// TestVerifyRestoresLintAndStaticcheckEntriesOfTheSameShardOnly reads the keys
// the two caches of one shard are restored under.
// VALIDATES: the key and every fallback name the shard. PREVENTS: a fallback that
// matches another shard's entry, which makes every shard download gigabytes it
// never reads.
func TestVerifyRestoresLintAndStaticcheckEntriesOfTheSameShardOnly(t *testing.T) {
	const shard = "-${{ runner.os }}-shard${{ matrix.shard }}of${{ strategy.job-total }}-"
	restores, _ := verifyCacheSteps(t)
	for id, kind := range map[string]string{"lint-cache": "ze-lint", "staticcheck-cache": "staticcheck-matrix"} {
		restore, found := restores[id]
		if !found {
			t.Errorf("verify.yml has no step %q that restores a cache", id)
			continue
		}
		fallbacks := strings.Split(strings.TrimSpace(restore.With.RestoreKeys), "\n")
		for _, key := range append([]string{restore.With.Key}, fallbacks...) {
			if !strings.HasPrefix(key, kind+shard) {
				t.Errorf("step %q restores under %q, want a key that begins with %q", restore.Name, key, kind+shard)
			}
		}
	}
}

// TestVerifyReplacesTheShardsOwnCacheEntries runs the delete step over a fixture
// gh that records its calls.
// VALIDATES: it lists only the kinds this shard is about to save, filters on
// this shard, deletes each entry by id, accepts a 404, and fails on any other
// refusal and on a list it cannot read. PREVENTS: an entry that is not replaced,
// which grew the repository past 10 GB by one Staticcheck set a push.
func TestVerifyReplacesTheShardsOwnCacheEntries(t *testing.T) {
	for _, test := range []struct {
		name                     string
		staticcheck, build, lint string
		list, remove             string
		code                     int
		deleted                  []string
		kinds                    []string
	}{
		{name: "lint alone", lint: "yes", list: "echo '11 one'", remove: "exit 0",
			deleted: []string{"11"}, kinds: []string{"ze-lint-"}},
		{name: "both kinds", staticcheck: "yes", build: "yes", list: "echo '11 one'; echo '12 two'", remove: "exit 0",
			deleted: []string{"11", "12", "11", "12"}, kinds: []string{"staticcheck-matrix-", "ze-go-build-"}},
		{name: "staticcheck alone", staticcheck: "yes", list: "echo '11 one'", remove: "exit 0",
			deleted: []string{"11"}, kinds: []string{"staticcheck-matrix-"}},
		{name: "nothing to replace", build: "yes", list: "exit 0", remove: "exit 0", kinds: []string{"ze-go-build-"}},
		{name: "already gone", staticcheck: "yes", list: "echo '11 one'; echo '12 two'", remove: "echo 'gh: Not Found (HTTP 404)' >&2; exit 1",
			deleted: []string{"11", "12"}, kinds: []string{"staticcheck-matrix-"}},
		{name: "refused", staticcheck: "yes", list: "echo '11 one'; echo '12 two'", remove: "echo 'gh: Forbidden (HTTP 403)' >&2; exit 1",
			code: 1, deleted: []string{"11"}, kinds: []string{"staticcheck-matrix-"}},
		{name: "no list", staticcheck: "yes", list: "exit 1", remove: "exit 0", code: 1, kinds: []string{"staticcheck-matrix-"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			calls := filepath.Join(dir, "calls")
			writeProgram(t, filepath.Join(dir, "gh"), `echo "$*" >> "`+calls+`"
case "$*" in
*DELETE*) `+test.remove+` ;;
*) `+test.list+` ;;
esac
`)
			output, code := runStep(t, pruneStep, dir, dir, "SHARD_INDEX=3", "SHARD_TOTAL=13",
				"STATICCHECK="+test.staticcheck, "BUILD="+test.build, "LINT="+test.lint,
				"GITHUB_REPOSITORY=ze-software/ze", "GITHUB_REF=refs/heads/main")
			if code != test.code {
				t.Errorf("the step answered %d, want %d:\n%s", code, test.code, output)
			}
			var deleted, kinds []string
			for call := range strings.SplitSeq(strings.TrimSpace(readFile(t, calls)), "\n") {
				if strings.Contains(call, "DELETE") {
					deleted = append(deleted, filepath.Base(call))
					continue
				}
				_, kind, _ := strings.Cut(call, "caches?key=")
				kind, _, _ = strings.Cut(kind, "&")
				kinds = append(kinds, kind)
				if !strings.Contains(call, `contains("-shard3of13-")`) {
					t.Errorf("the list is not filtered to this shard: %s", call)
				}
			}
			if !slices.Equal(deleted, test.deleted) {
				t.Errorf("deleted entries %v, want %v:\n%s", deleted, test.deleted, output)
			}
			if !slices.Equal(kinds, test.kinds) {
				t.Errorf("listed the kinds %v, want %v", kinds, test.kinds)
			}
		})
	}
}
