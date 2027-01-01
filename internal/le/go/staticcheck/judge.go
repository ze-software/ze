// Design: docs/architecture/testing/tracked-build-gate.md -- running Staticcheck over the matrix
//
// judge.go is the half of this gate that leaves the process: it hands the
// derived matrix to standalone Staticcheck on stdin and reads its verdict.
//
// Every way the run can end WITHOUT a verdict answers 2, apart from the tree
// failing to type-check, which answers 1. Staticcheck missing, Staticcheck
// exceeding the deadline, Staticcheck matching no package, and Staticcheck
// exiting a code that is not 1 are each "the matrix could not be judged", which
// a caller must be able to tell apart from "the matrix was judged and it
// failed".

package gostaticcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/job"
)

// DeadlineKey is the dot-notation spelling of ZE_STATICCHECK_DEADLINE. It
// replaces the script's --deadline=D flag, which no caller passed: the tree is
// the checkout and the rendering is a pipe operator, so this command takes a
// keyword and no value of its own.
const DeadlineKey = "ze.staticcheck.deadline"

// deadlinePerRow bounds ONE row of the matrix. A run past its bound is a hung
// process rather than a slow one.
//
// The bound is per row because a run's SIZE is a choice: `check` on its own
// judges every row, a verify run judges the rows its change set can move, and a
// CI piece judges the rows dealt to it. One flat bound over all three either
// strangles the widest run or stops detecting a hang in the narrowest. The flat
// 25 minutes this replaces was set on 2026-08-17 against a matrix that reached
// 38 rows on 2026-07-24, and CI run 33450825487 measured 23m36s inside it.
//
// 90s is about two and a half times the widest cost one row has been measured
// at: 23m36s over 38 rows is 37.3s a row in CI, and a cold local run of
// 1142.63s over the same rows is 30.1s a row. That leaves a shared runner room
// to be slow and still calls a stuck Staticcheck stuck.
const deadlinePerRow = 90 * time.Second

// deadlineCold is the floor a run gets when it starts from a cold Staticcheck
// cache (CacheCold).
//
// deadlinePerRow holds only for a cache that already answers the packages
// every row shares. Each row loads the same dependency closure under other
// tags, so a cold run pays for analyzing that closure once, whatever its row
// count: a 38-row measurement amortized it, and a 6-row CI piece pays it
// alone. Verify run 41071626530 started every piece on a runner with an empty
// cache, and each one exceeded its 9m0s or 10m30s bound.
//
// The floor was 59m until 2026-12-18, two and a half times the 23m36s the whole
// matrix took in CI run 33450825487. A piece costs more than that now: over the
// verify runs of 17 and 18 December 2026 a 6 or 7-row piece that reached its
// verdict took 43 to 67 minutes with the compile of warmBuildCache, and piece 2
// of run 50208795881 was killed at 59m, a red that named no defect. 85 minutes
// clears the slowest of them, and with compileDeadline in front of it a hung
// piece still ends inside the 150 minutes a verify shard gives its stages
// (.github/workflows/verify.yml).
const deadlineCold = 85 * time.Minute

var deadlineEntry = env.MustRegister(env.EnvEntry{
	Key:  DeadlineKey,
	Type: "duration",
	// No default value: an unset key derives the bound from the number of rows
	// the run judges, which a fixed string cannot state.
	Default:     "",
	Description: "an absolute bound on one Staticcheck run over the feature matrix; unset allows 90s per judged row, and at least 1h25m from a cache no earlier verdict over the same inputs and rows marked, before the matrix is declared unjudgeable",
	// Private keeps the key out of `ze env list`. It bounds a build-host tool
	// and an operator has nothing to do with it.
	Private: true,
})

// Deadline answers the bound one Staticcheck run over rows may take, and the
// reason a declared value could not be used. cold is whether the run starts
// from a cache no earlier verdict over its own Scope marked (CacheCold).
func Deadline(rows int, cold bool) (time.Duration, error) {
	return DeadlineFrom(env.Get(deadlineEntry.Key), rows, cold)
}

// DeadlineFrom is the parse, apart from where the value came from.
//
// It is exported for the same reason DeriveScoped is: env.Get caches the whole
// environment on its first call, so a test that sets the variable afterwards
// would be reading a value that is no longer there.
//
// A declared value is ABSOLUTE and bounds the run whatever its size, because a
// person who names a duration is bounding the wall clock they are waiting on.
// An unset value scales with rows, and a cold run is never bounded below
// deadlineCold.
func DeadlineFrom(declared string, rows int, cold bool) (time.Duration, error) {
	if rows < 1 {
		var tb textbuf.Buffer
		return 0, errors.New(tb.Str("a deadline needs at least one row to judge, got ").
			Int(int64(rows)).Str("; matrix could not be judged").String())
	}
	raw := strings.TrimSpace(declared)
	if raw == "" {
		scaled := time.Duration(rows) * deadlinePerRow
		if cold {
			return max(scaled, deadlineCold), nil
		}
		return scaled, nil
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return 0, &badDeadlineError{value: raw}
	}
	return parsed, nil
}

// badDeadlineError is a declared deadline the run cannot use. It is a type
// rather than a formatted string so the caller can answer 2 for it without
// matching on message text.
type badDeadlineError struct{ value string }

// Error states the declared value and what was wanted.
func (e *badDeadlineError) Error() string {
	var tb textbuf.Buffer
	return tb.Str(DeadlineKey).Str(" needs a positive duration, got ").
		Quoted(e.value).Str("; matrix could not be judged").String()
}

// cacheKey is the variable Staticcheck reads for the directory of its cache.
const cacheKey = "STATICCHECK_CACHE"

// CacheDir answers the Staticcheck cache the matrix over tree uses:
// cache/staticcheck-matrix, owned by this gate and never shared with an ad-hoc
// Staticcheck run. A verify worktree's cache/ links to the per-user target, so
// every worktree's matrix shares that one directory.
//
// Staticcheck trims its cache in DiskCache.Close, after the verdict exists, at
// most once a day, and records the trim in trim.txt only when the trim ends.
// The trim is a walk over the whole cache, so its cost grows with the cache.
// Over the shared ~/.cache/staticcheck, which every ad-hoc run on the machine
// fills, one trim was measured at 120s on 2026-09-24: past the deadline, so the
// run was killed after its verdict existed, trim.txt was never written, and
// every later run started the same trim again. The verdict then depended on the
// day and the disk (plan/journal/gate-verdict-depends-on-the-machine.md). A cache
// only this gate fills holds only the matrix's own entries, so the trim walks a
// bounded population and the deadline measures the type check.
//
// Staticcheck's trim keeps five days of entries, so the population is bounded
// only by le: the store trim holds both matrix caches to
// ze.le.store.staticcheck-cache-budget and `le scratch clean` cleans
// them (internal/le/scratch, cleanTargets), each sparing entries younger than
// three hours.
func CacheDir(tree string) string {
	return filepath.Join(tree, "cache", "staticcheck-matrix")
}

// judgedMarker is the file Judge keeps in the cache while the last Staticcheck
// run over it reached a verdict. It holds the Scope that verdict covered. Judge
// removes it before Staticcheck starts and writes it back only once a verdict
// exists, so a run killed at its deadline leaves the cache unmarked.
//
// Staticcheck writes each package's result to the cache as it finishes it, so
// a killed run leaves entries behind, and an entry proves nothing about the
// rest of the tree. CI restores the cache the previous run saved
// (.github/workflows/verify.yml), and from 01f31c1ed3 every saved cache was
// one a run killed at its 9m0s bound had left: one entry made it warm, the
// next run was bounded at 90s a row again, and it was killed again. Every
// shard of verify runs 41289750811 and 41295105997 restored 62 to 91 MB and
// exceeded its 9m0s or 10m30s bound. Staticcheck's trim walks only its
// two-character subdirectories, so it never removes this file.
//
// A mark alone was not enough either. Verify run 41356999610 at 3819ae5430
// reached its verdict in every piece and saved a marked cache; run 41379939815
// at 8653bf598c restored it, read it as warm, and every piece exceeded its 9m0s
// or 10m30s bound, because the commits between the two moved packages most of
// the module imports and the cache answered few of them. Run 41418800289 at
// e7b1fb3d0c then restored the unmarked cache the killed run saved, got the
// cold floor, and finished: one verify in two failed. The mark therefore names
// what its verdict covered, and a cache is warm only for that same scope.
const judgedMarker = "ze-judged"

// Scope names what one Staticcheck verdict over the matrix covered: the Go
// inputs of the checkout and the rows the run judged, as one digest. A cache is
// warm for a run only when the last verdict over it had that run's Scope. The
// zero Scope names nothing and matches no mark.
type Scope string

// ScopeOf answers the Scope of a run over matrix in tree.
//
// The inputs are the ones `le go lint run` declares (job.InputHash under
// job.LintLabel): Staticcheck loads the same Go packages lint does, so the
// trees lint never reads hold nothing this verdict reads either, and a journal
// row another session writes does not cool the cache. The rows are part of the
// digest because a verdict over one piece says nothing of another, and every
// piece run on one machine shares this cache.
//
// An error means the checkout's inputs could not be named, and the run is not
// judged on a guess.
func ScopeOf(tree string, matrix Matrix) (Scope, error) {
	inputs, err := job.InputHash(tree, job.LintLabel)
	if err != nil {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("could not name the inputs Staticcheck reads: ").Err(err).
			Str("; matrix could not be judged; run it from a git checkout").String())
	}
	rendered, err := matrix.Render()
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	sum.Write([]byte(inputs)) //nolint:errcheck // hash.Hash.Write never returns an error
	sum.Write([]byte{0})      //nolint:errcheck // hash.Hash.Write never returns an error
	sum.Write(rendered)       //nolint:errcheck // hash.Hash.Write never returns an error
	return Scope(hex.EncodeToString(sum.Sum(nil))), nil
}

// CacheCold answers whether the Staticcheck cache at dir is cold for a run of
// scope: no run reached its verdict over it, or the last verdict covered other
// inputs or other rows, so the run may analyze most of the dependency closure
// again. An absent directory is cold, so is a cache full of entries that a
// killed run left, and so is one a verdict at another commit marked.
func CacheCold(dir string, scope Scope) (bool, error) {
	marked, err := os.ReadFile(filepath.Join(dir, judgedMarker)) //nolint:gosec // the gate's own cache directory (CacheDir) and a constant file name
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		var tb textbuf.Buffer
		return false, errors.New(tb.Str("could not read the Staticcheck cache: ").Err(err).
			Str("; matrix could not be judged").String())
	}
	if scope == "" {
		// The zero Scope names no inputs, so no verdict can have covered it.
		return true, nil
	}
	return string(marked) != string(scope), nil
}

// unmarkJudged removes judgedMarker from cache before a run, so the cache
// reads cold until this run reaches a verdict. An absent marker is already the
// state it wants.
func unmarkJudged(cache string) error {
	err := os.Remove(filepath.Join(cache, judgedMarker))
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var tb textbuf.Buffer
	return errors.New(tb.Str("could not clear the verdict mark of the Staticcheck cache: ").Err(err).
		Str("; matrix could not be judged; check the permissions of ").Str(cache).String())
}

// markJudged writes judgedMarker into cache once Staticcheck has reached a
// verdict over it, holding the scope that verdict covered.
func markJudged(cache string, scope Scope) error {
	if err := os.WriteFile(filepath.Join(cache, judgedMarker), []byte(scope), 0o600); err != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("Staticcheck reached its verdict, but the verdict mark of its cache could not be written: ").
			Err(err).Str("; matrix could not be judged; free space under ").Str(cache).Str(" and retry").String())
	}
	return nil
}

// Judge runs Staticcheck over the rendered matrix in tree and answers what it
// said. It runs with CacheDir(tree) as its cache, whatever the caller's
// environment names.
//
// scope is what the verdict covers (ScopeOf, taken before the run), and the
// mark a verdict leaves holds it.
//
// The bool is whether the matrix was JUDGED at all. False means the answer is
// exit code 2 and the error says why; it is not a type-check failure.
func Judge(tree string, matrix Matrix, scope Scope, deadline time.Duration) (Verdict, bool, error) {
	rendered, err := matrix.Render()
	if err != nil {
		return Verdict{}, false, err
	}

	cache := CacheDir(tree)
	if err := os.MkdirAll(cache, 0o750); err != nil {
		var tb textbuf.Buffer
		return Verdict{}, false, errors.New(tb.Str("could not create the Staticcheck cache: ").Err(err).
			Str("; matrix could not be judged").String())
	}

	environ, err := judgeEnvironment(os.Environ(), cache, tree)
	if err != nil {
		var tb textbuf.Buffer
		return Verdict{}, false, errors.New(tb.Str("could not set the Staticcheck environment: ").Err(err).
			Str("; matrix could not be judged").String())
	}
	if err := warmBuildCache(tree, matrix, environ); err != nil {
		return Verdict{}, false, err
	}
	if err := unmarkJudged(cache); err != nil {
		return Verdict{}, false, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()

	cmd := exec.CommandContext(ctx, "staticcheck", "-checks=-all", "-matrix", "./...")
	cmd.Dir = tree
	cmd.Env = environ
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = killGroup(cmd)
	cmd.Stdin = bytes.NewReader(rendered)

	var toolStdout, toolStderr bytes.Buffer
	cmd.Stdout = &toolStdout
	cmd.Stderr = &toolStderr

	if err := cmd.Start(); err != nil {
		return Verdict{}, false, startFailure(ctx, err, deadline)
	}
	runErr := cmd.Wait()

	verdict := Verdict{
		Rows:        len(matrix),
		Names:       matrix.Names(),
		Diagnostics: splitLines(toolStdout.String()),
		Tool:        toolStderr.String(),
	}

	// Staticcheck reports an empty selection on its own streams and exits 0,
	// which reads as a clean tree and is the emptiest possible false green.
	if strings.Contains(toolStdout.String(), "matched no packages") ||
		strings.Contains(toolStderr.String(), "matched no packages") {
		return verdict, false, errors.New(
			"staticcheck matched no packages; matrix could not be judged; run from a Go module containing the selected packages")
	}

	if runErr == nil {
		if err := markJudged(cache, scope); err != nil {
			return verdict, false, err
		}
		verdict.Passed = true
		return verdict, true, nil
	}

	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) && exitErr.ExitCode() == 1 {
		if err := markJudged(cache, scope); err != nil {
			return verdict, false, err
		}
		return verdict, true, nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		var tb textbuf.Buffer
		return verdict, false, errors.New(tb.Str("Staticcheck exceeded the ").Str(deadline.String()).
			Str(" deadline; matrix could not be judged, so retry after resolving the timeout").String())
	}
	if errors.As(runErr, &exitErr) {
		var tb textbuf.Buffer
		return verdict, false, errors.New(tb.Str("Staticcheck exited ").Int(int64(exitErr.ExitCode())).
			Str(" without a type-check verdict; verify that standalone Staticcheck supports -checks=-all and -matrix; matrix could not be judged").String())
	}
	var tb textbuf.Buffer
	return verdict, false, errors.New(tb.Str("Staticcheck did not complete: ").Err(runErr).
		Str("; matrix could not be judged").String())
}

// compileDeadline bounds the compile warmBuildCache runs before the Staticcheck
// deadline starts.
//
// It was 30 minutes, the default stall window of the job registry, until ten of
// the 42 pieces of seven verify runs (52979216238 to 53113173789, 3619475225 to
// 8ae5da6c6c) reached it. Those compiles were slow and not hung: the row
// without_ze_ai was stopped in four of the runs and reached its verdict in the
// other three, and each of pieces 1 to 5 was stopped in some runs and finished
// in others. In every run that stopped one, all six pieces had restored the same
// build cache. In run 53113173789 one identical step, the YANG generator, took
// 17s on the fastest runner and 28s on the slowest. 45 minutes is half as much
// again; no run has measured how long a stopped compile would have taken. A hung
// piece then ends after 130 minutes at the latest with deadlineCold behind it,
// and the other stages of a shard that judges a piece took under 8 minutes in
// that run, inside the 150 minutes a verify shard gives its stages
// (.github/workflows/verify.yml).
const compileDeadline = 45 * time.Minute

// warmBuildCache compiles every package and test variant of the widest row
// Staticcheck is about to load, so the Staticcheck deadline bounds the type
// check and not the compile.
//
// deadlinePerRow was sized against a whole-matrix cold run, whose one compile
// was shared by 38 rows. A verify cuts the matrix into pieces, and a change to a
// package most of the module imports gives every dependent a new action ID, so
// the first piece of the next run paid that whole compile alone: on 2026-10-16
// piece 1 exceeded 10m30s at 9858e07c8e, after f1cfbc2a60 changed
// internal/component/config. A compile is slow, not hung, so it gets its own
// bound.
//
// One row and not each: the rows differ only by feature tags, so the widest
// row compiles nearly every package the others load, and what a narrower row
// adds is its tag-gated files and their dependents, which stay inside the
// deadline as they did before the cut. A warm load still hashes the whole
// module, measured at about 26s a row on 2026-10-16, so warming all seven rows
// of a piece cost three minutes in a fresh tree whose cache was already warm.
//
// The arguments are the ones golang.org/x/tools/go/packages passes for
// Staticcheck's load mode (golistargs in go/packages/golist.go), and environ
// is the one Staticcheck runs under, so each compile here is the action
// Staticcheck would otherwise run, with the same action ID. A load that fails
// is not an answer here: Staticcheck repeats the same load and reports the
// failure as its verdict, so only the bound is an error.
func warmBuildCache(tree string, matrix Matrix, environ []string) error {
	row := widestRow(matrix)

	ctx, cancel := context.WithTimeout(context.Background(), compileDeadline)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", warmArguments(row)...) //nolint:gosec // the arguments are the fixed go/packages load flags plus the build tags of a matrix row Derive read from the checkout
	cmd.Dir = tree
	cmd.Env = environ
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = killGroup(cmd)
	cmd.Run() //nolint:errcheck // Staticcheck repeats this load and reports its failure as the verdict
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		var tb textbuf.Buffer
		return errors.New(tb.Str("compiling row ").Str(row.Name).Str(" for Staticcheck exceeded the ").
			Str(compileDeadline.String()).Str(" compile bound; matrix could not be judged").String())
	}
	return nil
}

// widestRow answers the row of matrix carrying the most feature tags, the
// first of them on a tie. Render has already refused an empty matrix.
func widestRow(matrix Matrix) Row {
	widest := matrix[0]
	for _, row := range matrix[1:] {
		if len(row.Tags) > len(widest.Tags) {
			widest = row
		}
	}
	return widest
}

// warmArguments answers the go list arguments Staticcheck's load runs for row.
// The tags are spelled as Render spells them for Staticcheck.
func warmArguments(row Row) []string {
	var tags textbuf.Buffer
	tags.Str("-tags=").Str(strings.Join(row.Tags, ","))
	return []string{"list", "-e", "-compiled=true", "-test=true", "-export=true",
		"-deps=true", "-find=false", "-buildvcs=false", "-pgo=off", tags.String(), "--", "./..."}
}

// killGroup answers the Cancel function that kills cmd's whole process group,
// so a go or Staticcheck child that outlives its deadline leaves no compiler
// behind. The command MUST set Setpgid.
func killGroup(cmd *exec.Cmd) func() error {
	return func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// judgeEnvironment answers the environment Staticcheck runs under: environ
// with the gate's own cache and with the toolchain's GOFLAGS entry, which
// carries -trimpath (gotoolchain.TrimpathGoFlags holds the measurement and
// why the deadline depends on it). The gate does not compose the flag itself:
// one declaration serves every le-driven Go command.
//
// The last entry for a key wins, so an inherited STATICCHECK_CACHE cannot
// point this run back at a shared cache. An error means Go could not say what
// its effective GOFLAGS are, and the matrix is not judged on a guess.
func judgeEnvironment(environ []string, cache, dir string) ([]string, error) {
	// Judge holds no signal root; the query keeps its own one-minute bound.
	flags, err := gotoolchain.TrimpathGoFlags(context.Background(), environ, dir)
	if err != nil {
		return nil, err
	}
	return append(slices.Clip(environ), cacheKey+"="+cache, flags), nil
}

// startFailure states why Staticcheck never ran, in the three forms a reader
// can act on: fix the clock, install the tool, or fix the executable.
func startFailure(ctx context.Context, err error, deadline time.Duration) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		var tb textbuf.Buffer
		return errors.New(tb.Str("Staticcheck could not start before the ").Str(deadline.String()).
			Str(" deadline; matrix could not be judged").String())
	case errors.Is(err, exec.ErrNotFound):
		return errors.New(
			"staticcheck was not found on PATH; install standalone Staticcheck, ensure it is on PATH, and retry; matrix could not be judged")
	default:
		var tb textbuf.Buffer
		return errors.New(tb.Str("could not start staticcheck: ").Err(err).
			Str("; verify the executable and PATH, then retry; matrix could not be judged").String())
	}
}

// splitLines answers one entry per non-empty line of a tool's output.
func splitLines(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}
