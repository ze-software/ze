// Design: docs/architecture/testing/test-health.md -- the loop-only and sleep detectors, proved
// Related: selftest.go -- the runner, and the cases of the first two detectors
//
// selftest_timing.go holds the fixtures of the loop-only and unexplained-sleep
// detectors. Each case states the property it pins.

package testsensitivity

import (
	"go/ast"
	"go/parser"
	"go/token"

	"github.com/ze-software/ze/internal/core/textbuf"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// loopFixtureModule is the module the loop cases import product packages from.
const loopFixtureModule = "example.test"

// loopCases pins the loop-only detector.
var loopCases = []assertCase{
	{"every check in a loop over another package's answer is loop-only", `package p
import ("testing"; "example.test/registry")
func TestA(t *testing.T) { for _, r := range registry.All() { if r == "" { t.Error("x") } } }`, 1},
	{"a variable that holds the answer is followed", `package p
import "testing"
func TestA(t *testing.T) { got := visible(); for _, r := range got { if r == "" { t.Error("x") } } }`, 1},
	{"a length check before the loop ends the finding", `package p
import "testing"
func TestA(t *testing.T) { got := visible(); if len(got) == 0 { t.Fatal("empty") }; for _, r := range got { if r == "" { t.Error("x") } } }`, 0},
	{"an error check beside the answer ends the finding", `package p
import "testing"
func TestA(t *testing.T) { got, err := read(); if err != nil { t.Fatal(err) }; for _, r := range got { if r == "" { t.Error("x") } } }`, 0},
	{"a check after the loop ends the finding", `package p
import "testing"
func TestA(t *testing.T) { n := 0; for range visible() { n++; t.Log(n) }; if n != 3 { t.Fatal(n) } }`, 0},
	{"a loop over a table in the test is not loop-only", `package p
import "testing"
func TestA(t *testing.T) { for _, c := range []string{"a"} { if c == "" { t.Error("x") } } }`, 0},
	{"a loop over a test helper's table is not loop-only", `package p
import "testing"
func cases() []string { return []string{"a"} }
func TestA(t *testing.T) { for _, c := range cases() { if c == "" { t.Error("x") } } }`, 0},
	{"a loop over the standard library's answer is not loop-only", `package p
import ("testing"; "strings")
func TestA(t *testing.T) { for _, c := range strings.Fields("a b") { if c == "" { t.Error("x") } } }`, 0},
	{"a loop over a test-support package's answer is not loop-only", `package p
import ("testing"; "example.test/internal/test/engine")
func TestA(t *testing.T) { for _, c := range engine.Transports() { if c == "" { t.Error("x") } } }`, 0},
	{"a subtest inside the loop is still inside the loop", `package p
import ("testing"; "example.test/registry")
func TestA(t *testing.T) { for _, r := range registry.All() { t.Run(r, func(t *testing.T) { t.Error("x") }) } }`, 1},
	{"a name that also holds a declared table is not followed", `package p
import "testing"
func TestA(t *testing.T) { got := visible(); got = []string{"a"}; for _, r := range got { if r == "" { t.Error("x") } } }`, 0},
	{"a loop over a closure the test declares is not loop-only", `package p
import "testing"
func TestA(t *testing.T) { names := func() []string { return []string{"a"} }; for _, r := range names() { if r == "" { t.Error("x") } } }`, 0},
	{"a loop over a closure in a var declaration is not loop-only", `package p
import "testing"
func TestA(t *testing.T) { var names = func() []string { return []string{"a"} }; for _, r := range names() { if r == "" { t.Error("x") } } }`, 0},
	{"a helper's own loop is the helper's", `package p
import ("testing"; "example.test/registry")
func check(t *testing.T) { for _, r := range registry.All() { t.Error(r) } }
func TestA(t *testing.T) { check(t) }`, 0},
}

// sleepCases pins the unexplained-sleep detector.
var sleepCases = []assertCase{
	{"a bare sleep is unexplained", `package p
import ("testing"; "time")
func TestA(t *testing.T) { time.Sleep(time.Second); t.Error("x") }`, 1},
	{"an aliased time package is still time", `package p
import ("testing"; clock "time")
func TestA(t *testing.T) { clock.Sleep(1) }`, 1},
	{"another package's Sleep is not a sleep", `package p
import ("testing"; "example.test/time2")
func TestA(t *testing.T) { time2.Sleep(1) }`, 0},
	{"a marker above the sleep explains it", `package p
import ("testing"; "time")
func TestA(t *testing.T) {
	// sleep(timer): the delay is the retry interval that the test asserts on,
	// so nothing shorter shows it.
	time.Sleep(time.Second)
}`, 0},
	{"a marker beside the sleep explains it", `package p
import ("testing"; "time")
func TestA(t *testing.T) {
	time.Sleep(time.Second) // sleep(timer): the retry interval
}`, 0},
	{"a marker with no reason explains nothing", `package p
import ("testing"; "time")
func TestA(t *testing.T) {
	// sleep(timer):
	time.Sleep(time.Second)
}`, 1},
	{"a marker explains one sleep, not the next", `package p
import ("testing"; "time")
func TestA(t *testing.T) {
	time.Sleep(time.Second) // sleep(timer): the retry interval
	t.Log("between")
	time.Sleep(time.Second)
}`, 1},
	{"a marker beside a sleep does not explain the sleep on the next line", `package p
import ("testing"; "time")
func TestA(t *testing.T) {
	time.Sleep(time.Second) // sleep(timer): the retry interval
	time.Sleep(time.Second)
}`, 1},
	{"the two kinds of a Go test explain a sleep, and an unknown kind does not", `package p
import ("testing"; "time")
func TestA(t *testing.T) {
	// sleep(test-clock): the caller runs this helper in its bubble
	time.Sleep(time.Second)
	// sleep(load-model): the stub is slow on purpose
	time.Sleep(time.Second)
	// sleep(settle): the command has to start first
	time.Sleep(time.Second)
}`, 1},
	{"a sleep in a synctest bubble moves a fake clock", `package p
import ("testing"; "testing/synctest"; "time")
func TestA(t *testing.T) { synctest.Test(t, func(t *testing.T) { time.Sleep(time.Hour) }) }`, 0},
	{"a loop that returns on its condition is a wait", `package p
import ("testing"; "time")
func TestA(t *testing.T) { for range 50 { if ready() { return }; time.Sleep(1) }; t.Fatal("x") }`, 0},
	{"a loop on a condition alone is a wait", `package p
import ("testing"; "time")
func TestA(t *testing.T) { for !ready() { time.Sleep(1) } }`, 0},
	{"a loop on the clock alone is a wait only when its body can leave, and t.Fatal does not leave", `package p
import ("testing"; "time")
func waits(end time.Time) { for time.Now().Before(end) { if ready() { return }; time.Sleep(1) } }
func TestA(t *testing.T) { end := time.Now().Add(9); for time.Now().Before(end) { if ready() { t.Fatal("x") }; time.Sleep(1) } }`, 1},
	{"the time since a start is the clock alone too", `package p
import ("testing"; "time")
func TestA(t *testing.T) { start := time.Now(); for !(time.Since(start) > 9) { send(); time.Sleep(1) } }`, 1},
	{"a condition whose post clause is the sleep is a wait", `package p
import ("testing"; "time")
func TestA(t *testing.T) { for ; !ready(); time.Sleep(1) { } }`, 0},
	{"a condition beside the clock is a wait, with the sleep as the post clause", `package p
import ("testing"; "time")
func TestA(t *testing.T) { done := false; for end := time.Now().Add(9); !done && time.Now().Before(end); time.Sleep(1) { done = ready() } }`, 0},
	{"a counted loop that cannot leave is not a wait", `package p
import ("testing"; "time")
func TestA(t *testing.T) { for i := 0; i < 3; i++ { send(); time.Sleep(1) } }`, 1},
	{"a break that ends a select does not end the loop", `package p
import ("testing"; "time")
func TestA(t *testing.T) { for range 3 { select { default: break }; time.Sleep(1) } }`, 1},
	{"a labeled break out of a select ends the loop", `package p
import ("testing"; "time")
func TestA(t *testing.T) {
wait:
	for range 3 { select { case <-done: break wait; default: }; time.Sleep(1) }
}`, 0},
	{"a loop outside the function literal is not the literal's wait", `package p
import ("testing"; "time")
func TestA(t *testing.T) { for !ready() { run(func() { time.Sleep(1) }) } }`, 1},
	{"a stub's delay is reported in the stub", `package p
import "time"
type slow struct{}
func (slow) Read() { time.Sleep(time.Second) }`, 1},
}

// judgeCount runs one case of a detector that counts findings in one source.
func judgeCount(testCase assertCase, detector string, count func(string) (int, error)) leroot.SelftestResult {
	var tb textbuf.Buffer
	got, err := count(testCase.src)
	if err != nil {
		return leroot.Fail(testCase.name, tb.Str("parse: ").Err(err).String())
	}
	if got == testCase.want {
		return leroot.Pass(testCase.name)
	}
	return leroot.Fail(testCase.name, tb.Str(detector).Str(": got ").Int(int64(got)).
		Str(", want ").Int(int64(testCase.want)).String())
}

// countLoopOnly answers how many Test functions of one source are loop-only.
func countLoopOnly(src string) (int, error) {
	file, err := parseSource(src)
	if err != nil {
		return 0, err
	}
	sc := fixtureScope(file, &pkgIndex{module: loopFixtureModule, cache: map[string]map[string]pkgHelper{}})
	count := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if !isTestFunc(fn) {
			continue
		}
		judged := sc.withTesting(testingIdents(fn, sc.imports))
		if canFail(fn.Body, judged, helperDepth) && loopOnly(fn.Body, judged) {
			count++
		}
	}
	return count, nil
}

// countSleeps answers how many sleeps of one source are unexplained.
func countSleeps(src string) (int, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x_test.go", src, parser.ParseComments)
	if err != nil {
		return 0, err
	}
	return len(unexplainedSleeps(fset, file)), nil
}
