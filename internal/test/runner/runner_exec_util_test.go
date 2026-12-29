// VALIDATES: the orchestrated .ci runner awaits foreground quick-exit ze
//            subcommands (config/show/format/...) but not daemons (`ze -`,
//            web servers, hub/start/cli/monitor), via isQuickExitZeCommand.
// PREVENTS: (1) the race where two un-awaited quick-exit ze steps share the
//            client stdout/stderr buffers and a later step clobbers an earlier
//            step's output (isis-config, pipe-operators); (2) the inverse
//            regression where a daemon (e.g. `ze --web ... --insecure-web`) is
//            mis-classified as quick-exit and awaited, hanging the loop forever.

package runner

import (
	"bytes"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/test/tmpfs"
)

// TestWithParallelHeadroom checks that per-test timeouts are widened only when
// the Run executes tests concurrently (concurrency > 1), leaving serial runs
// (-p 1 or a single selected test) and the unset/zero state untouched so a real
// slowdown still surfaces against the authored timeout.
func TestWithParallelHeadroom(t *testing.T) {
	const base = 10 * time.Second
	cases := []struct {
		name        string
		concurrency int
		want        time.Duration
	}{
		{"zero (outside a Run) unchanged", 0, base},
		{"serial run unchanged", 1, base},
		{"parallel run widened", 2, base * ParallelTimeoutHeadroom},
		{"high concurrency widened", 20, base * ParallelTimeoutHeadroom},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &Runner{concurrency: c.concurrency}
			if got := r.withParallelHeadroom(base); got != c.want {
				t.Fatalf("concurrency=%d: got %v, want %v", c.concurrency, got, c.want)
			}
		})
	}
}

// TestParallelFactor checks the integer multiplier used for COUNT-based inner
// budgets (the HTTP readiness-poll retry count). It must match the concurrency
// gate withParallelHeadroom uses for durations: 1 serial, ParallelTimeoutHeadroom
// concurrent. The two must agree so the fixed inner readiness gates (bind barrier,
// daemon.ready wait, HTTP wait/retry) scale identically and stay tight serially.
func TestParallelFactor(t *testing.T) {
	const base = 4 * time.Second
	cases := []struct {
		name        string
		concurrency int
		wantFactor  int
	}{
		{"zero (outside a Run) not widened", 0, 1},
		{"serial run not widened", 1, 1},
		{"parallel run widened", 2, ParallelTimeoutHeadroom},
		{"high concurrency widened", 20, ParallelTimeoutHeadroom},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &Runner{concurrency: c.concurrency}
			if got := r.parallelFactor(); got != c.wantFactor {
				t.Fatalf("concurrency=%d: parallelFactor()=%d, want %d", c.concurrency, got, c.wantFactor)
			}
			// The duration and count budgets must scale by the same factor, or a
			// widened wait would poll a still-tight number of times.
			wantDur := base * time.Duration(c.wantFactor)
			if got := r.withParallelHeadroom(base); got != wantDur {
				t.Fatalf("concurrency=%d: withParallelHeadroom(%v)=%v, want %v", c.concurrency, base, got, wantDur)
			}
		})
	}
}

// TestFirstZeSubcommand checks that the ze verb is found past leading flags and
// that the daemon "read config from stdin" sentinel "-" is not treated as a verb.
func TestFirstZeSubcommand(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"plain verb", []string{"config", "validate", "-"}, "config"},
		{"leading flags skipped", []string{"-d", "--color", "doctor", "config", "x.conf"}, "doctor"},
		{"bare dash is not a verb", []string{"-"}, ""},
		{"dash then nothing", []string{"--debug", "-"}, ""},
		{"isis verb", []string{"isis"}, "isis"},
		{"empty args", nil, ""},
		{"web daemon", []string{"--web", "8080", "x.conf"}, "8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := firstZeSubcommand(c.args); got != c.want {
				t.Fatalf("firstZeSubcommand(%q) = %q, want %q", c.args, got, c.want)
			}
		})
	}
}

// TestIsQuickExitZeCommand verifies that quick-exit ze subcommands (awaited in
// the loop) are distinguished from daemon invocations (started, not awaited).
// The quick cases mirror real .ci command shapes across the isis/parse/ui
// suites; the daemon cases mirror the config-file invocations used by
// ldp/rsvpte/static/reload (`ze -`, `ze x.conf`) plus the explicit daemon verbs
// so a future edit cannot silently start awaiting a daemon (which would hang).
func TestIsQuickExitZeCommand(t *testing.T) {
	quick := [][]string{
		{"config", "validate", "-"},
		{"show", "bgp", "peer", "list"},
		{"show", "diagnostic", "doctor-isis-net-missing"},
		{"doctor", "--json", "config", "isis-mismatch.conf"}, // .conf is an arg to a verb, not the daemon config
		{"isis", "decode"},
		{"schema", "tree"},
		{"version"},
		{"completion", "bash"},
		{"bgp", "decode", "deadbeef"}, // offline bgp tool, not a daemon
		{"pipe", "json"},              // pipe-operators race source
		{"debug"},                     // ze debug help
		{"env"},
		{"run", "help"}, // run help is quick-exit, unlike a run daemon
		{"interface", "list"},
		{"-d", "config", "validate", "-"}, // leading flag, still quick
		// `ze cli -c` sends one command over SSH, prints the answer and exits.
		// Classed as a daemon it is never awaited, and teardown kills the
		// daemon it is talking to before the answer lands.
		{"cli", "-c", "show firewall ruleset | limit name pr | json"},
		{"cli", "-c", "show config dump - | json"},
		{"cli", "-c=show bgp peer"}, // inline flag spelling, still one command
	}
	for _, a := range quick {
		if !isQuickExitZeCommand(a) {
			t.Errorf("isQuickExitZeCommand(%q) = false, want true", a)
		}
	}

	daemon := [][]string{
		{"-"},                                  // ze -  (config from stdin)
		{"x.conf"},                             // ze config-file
		{"ze-bgp.conf"},                        // bare config filename used by reload tests
		{"hub.conf"},                           // config file named hub.conf, not the hub verb
		{"--plugin", "ze.bgp-adj-rib-in", "-"}, // config from stdin with plugins
		{"--web", "8080", "x.conf"},            // web daemon with a config file
		{"--web", "8081", "--insecure-web"},    // web-server daemon, no config file (web-tool-decode)
		{"--pprof", "127.0.0.1:9000", "-"},     // pprof + config from stdin
		{"hub"},                                // explicit daemon verb
		{"start"},                              // explicit daemon verb
		{"cli"},                                // interactive, blocks on stdin
		{"monitor", "bgp"},                     // continuous streaming
		// `ze cli -c "monitor ..."` streams until the connection drops, so it is
		// a daemon carrying -c. Awaited, it would run to the test deadline.
		{"cli", "-c", "monitor event"},
		{"cli", "-c", "monitor traffic stat | json"},
		{"cli", "-c=monitor interface rate"},
		{"cli", "-c"}, // -c with no value: the shape is unknown, so not awaited
	}
	for _, a := range daemon {
		if isQuickExitZeCommand(a) {
			t.Errorf("isQuickExitZeCommand(%q) = true, want false", a)
		}
	}
}

func TestSyncWriterCapsOutput(t *testing.T) {
	sw := &syncWriter{patterns: []string{"needle"}}

	// Fill to exactly the cap with a first write.
	half := make([]byte, maxOutputBytes/2)
	for i := range half {
		half[i] = 'a'
	}
	n1, err := sw.Write(half)
	if err != nil {
		t.Fatalf("first Write error: %v", err)
	}
	if n1 != len(half) {
		t.Fatalf("first Write returned %d, want %d", n1, len(half))
	}

	// Second write overflows the cap; buffer should stop at maxOutputBytes.
	overflow := make([]byte, maxOutputBytes)
	for i := range overflow {
		overflow[i] = 'b'
	}
	n2, err := sw.Write(overflow)
	if err != nil {
		t.Fatalf("second Write error: %v", err)
	}
	// Write MUST report the caller's full length even though the cap truncated
	// what it stored. This assertion previously demanded the truncated count,
	// which encoded a real bug: os/exec's per-stream io.Copy goroutine treats a
	// short count as io.ErrShortWrite, aborts the copy, and the child then dies
	// on EPIPE while cmd.Wait() reports "short write" -- read by an
	// expect=exit:code=0 as a test failure. The cap bounds memory; it must never
	// signal. Assertion strengthened, not relaxed: it still pins an exact value.
	if n2 != len(overflow) {
		t.Fatalf("second Write returned %d, want %d (the caller's full length)", n2, len(overflow))
	}

	// The cap bounds content at maxOutputBytes and then says so exactly once, so
	// a reader can tell a truncated capture from a complete one.
	got := sw.String()
	if want := maxOutputBytes + len(truncationMarker); len(got) != want {
		t.Fatalf("buffered output = %d bytes, want %d (cap + one truncation marker)", len(got), want)
	}
	if n := strings.Count(got, truncationMarker); n != 1 {
		t.Fatalf("truncation marker appears %d times, want exactly 1", n)
	}

	// A further overflowing write must not append a second marker.
	if _, err := sw.Write(overflow); err != nil {
		t.Fatalf("third Write error: %v", err)
	}
	if n := strings.Count(sw.String(), truncationMarker); n != 1 {
		t.Fatalf("after a second overflow the marker appears %d times, want 1", n)
	}
}

// TestLockedBuilderConcurrentWrites drives lockedBuilder the way os/exec does:
// one copy goroutine per stream per client process, all appending to the same
// accumulator.
//
// VALIDATES: every line written by every concurrent producer survives, so an
// expect=stderr:pattern= sees output the process really printed.
// PREVENTS: regressing the runner-side half of the bmp-locrib (test 97) flake.
// clientStdout/clientStderr were a bare strings.Builder shared by the ze daemon
// and every background helper. Concurrent appends dropped whole lines, so a
// collector's sentinel vanished from the capture and the test failed under load
// claiming a pattern the collector had in fact printed.
func TestLockedBuilderConcurrentWrites(t *testing.T) {
	var b lockedBuilder

	const producers = 8
	const linesEach = 500

	var wg sync.WaitGroup
	wg.Add(producers)
	for p := range producers {
		go func() {
			defer wg.Done()
			line := []byte("PRODUCER-" + strconv.Itoa(p) + "\n")
			for range linesEach {
				if _, err := b.Write(line); err != nil {
					t.Errorf("Write: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()

	got := b.String()
	for p := range producers {
		want := "PRODUCER-" + strconv.Itoa(p) + "\n"
		if n := strings.Count(got, want); n != linesEach {
			t.Errorf("producer %d wrote %d lines, capture has %d", p, linesEach, n)
		}
	}
}

// TestLockedBuilderCapsOutput mirrors TestSyncWriterCapsOutput: the cap bounds
// memory, but Write still reports the caller's full length so io.Copy does not
// abort with ErrShortWrite and truncate the rest of a process's output.
func TestLockedBuilderCapsOutput(t *testing.T) {
	var b lockedBuilder

	half := bytes.Repeat([]byte{'a'}, maxOutputBytes/2)
	n1, err := b.Write(half)
	if err != nil {
		t.Fatalf("first Write error: %v", err)
	}
	if n1 != len(half) {
		t.Fatalf("first Write returned %d, want %d", n1, len(half))
	}

	overflow := bytes.Repeat([]byte{'b'}, maxOutputBytes)
	n2, err := b.Write(overflow)
	if err != nil {
		t.Fatalf("second Write error: %v", err)
	}
	if n2 != len(overflow) {
		t.Fatalf("second Write returned %d, want %d (the caller's full length)", n2, len(overflow))
	}

	// The orchestrated clientStdout/clientStderr were UNCAPPED bare builders
	// before lockedBuilder replaced them, so this cap is new. It must announce
	// itself: otherwise a positive expect=stdout:pattern= whose needle lands past
	// 10 MB fails over a capture that looks complete (ai/rules/evidence.md).
	got := b.String()
	if want := maxOutputBytes + len(truncationMarker); len(got) != want {
		t.Fatalf("buffered output = %d bytes, want %d (cap + one truncation marker)", len(got), want)
	}
	if n := strings.Count(got, truncationMarker); n != 1 {
		t.Fatalf("truncation marker appears %d times, want exactly 1", n)
	}
}

// TestResolveOrchestratedTimeout verifies the precedence of the three timeout
// sources for orchestrated (cmd=) tests, and in particular that the record-level
// `option=timeout:value=` is honored at all.
//
// VALIDATES: a declared .ci timeout takes effect on the cmd= path.
// PREVENTS: the regression this fixed -- `option=timeout:` was read only on the
// non-orchestrated path, so every cmd= test silently ran on the global default
// while its .ci claimed a budget. test/appliance/vpp-hugepages-qemu.ci was
// killed at 15s despite declaring 900s.
func TestResolveOrchestratedTimeout(t *testing.T) {
	const suggested = 15 * time.Second
	fg := func(to string) []RunCommand {
		return []RunCommand{{Mode: modeForeground, Timeout: to}}
	}

	for _, tc := range []struct {
		name   string
		record string
		cmds   []RunCommand
		want   time.Duration
	}{
		{"nothing declared falls back", "", nil, suggested},
		{"record-level option wins over the fallback", "900s", nil, 900 * time.Second},
		{"per-command timeout wins over the record option", "900s", fg("30s"), 30 * time.Second},
		{"per-command timeout alone", "", fg("42s"), 42 * time.Second},
		{"unparseable record option is ignored", "later", nil, suggested},
		{"unparseable per-command timeout keeps the record option", "900s", fg("soon"), 900 * time.Second},
		{"background commands do not set the budget", "", []RunCommand{{Mode: modeBackground, Timeout: "99s"}}, suggested},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveOrchestratedTimeout(suggested, tc.record, cmdPointers(tc.cmds)); got != tc.want {
				t.Errorf("resolveOrchestratedTimeout(%v, %q, %v) = %v, want %v", suggested, tc.record, tc.cmds, got, tc.want)
			}
		})
	}
}

// VALIDATES: childEnv carries GOTRACEBACK=all and preserves caller entries, AND
// that every exec site in this package routes through it -- the helper being
// correct is worth nothing if a launch path bypasses it.
// PREVENTS: the bypass this test was added without and did not catch. The first
// version wired childEnv into runTest's two sites only; every .ci carrying `cmd=`
// directives (all of test/ospf, including the ospf-ldp-sync-restore crash this
// came from) returns early to runOrchestrated, whose exec site was still building
// its own env. 82 ze daemons in one ze-functional-ospf-test run, none with the variable set.
//
// NOTE on what the variable is for: a runtime THROW ("fatal error: ...") already
// dumps every goroutine without it. It matters for a user-level runtime panic,
// which otherwise prints only the panicking goroutine. See childEnv's doc.
func TestChildEnvCarriesGotraceback(t *testing.T) {
	env := childEnv()
	if !slices.Contains(env, "GOTRACEBACK=all") {
		t.Fatalf("childEnv() must set GOTRACEBACK=all, got %d entries without it", len(env))
	}

	// Caller entries come AFTER, so a caller that sets its own GOTRACEBACK wins:
	// os/exec dedups its Env keeping the LAST occurrence (exec.go, dedupEnvCase).
	env = childEnv("ze_test_bgp_port=1179", "GOTRACEBACK=single")
	last := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "GOTRACEBACK=") {
			last = kv
		}
	}
	if last != "GOTRACEBACK=single" {
		t.Errorf("caller override must win, last GOTRACEBACK entry = %q", last)
	}
	if !slices.Contains(env, "ze_test_bgp_port=1179") {
		t.Error("childEnv dropped a caller entry")
	}
}

// VALIDATES: childEnv is the functional .ci command boundary and forces every
// child, including nested go test and go run commands, to compile without cgo.
// PREVENTS: an inherited or test-supplied CGO_ENABLED=1 escaping into a child.
func TestChildEnvDisablesCGO(t *testing.T) {
	t.Setenv("CGO_ENABLED", "1")

	env := childEnv("ZE_CHILD_ENV_PROBE=preserved", "CGO_ENABLED=1")
	last := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "CGO_ENABLED=") {
			last = kv
		}
	}
	if last != "CGO_ENABLED=0" {
		t.Fatalf("childEnv must force the final child value to zero, got %q", last)
	}
	if !slices.Contains(env, "ZE_CHILD_ENV_PROBE=preserved") {
		t.Error("childEnv dropped a caller entry")
	}
	if got := os.Getenv("CGO_ENABLED"); got != "1" {
		t.Fatalf("childEnv mutated the parent environment: CGO_ENABLED=%q", got)
	}
}

// VALIDATES: every test child receives le's automatic store trim switched off,
// in exactly one spelling, whatever spelling the runner inherited. The external
// TestChildEnvStoreTrimKeyMatchesScratch checks compatibility with le's key.
// PREVENTS: an le under test starting a detached trim that writes
// tmp/store-trim/ into a tree a fixture compares (le-vendor-web-answers,
// le-docvalid-answers and le-discovery-answers went red on it, 2026-10-05).
func TestChildEnvTurnsTheStoreTrimOff(t *testing.T) {
	t.Setenv("ze.le.store.trim", "on")
	t.Setenv("ZE_LE_STORE_TRIM", "on")

	var spellings []string
	for _, entry := range childEnv("ZE_CHILD_ENV_PROBE=preserved") {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(strings.ReplaceAll(name, ".", "_"), storeTrimVariable) {
			spellings = append(spellings, entry)
		}
	}
	if len(spellings) != 1 || spellings[0] != storeTrimOffEntry {
		t.Fatalf("child environment carries %q, want exactly %q", spellings, storeTrimOffEntry)
	}
}

// VALIDATES: childEnv defaults ZE_TEST_VPP_SYSTEMD=off when neither inherited
// nor extra sets ZE_TEST_VPP_SYSTEMD or ze.test.vpp.systemd, and preserves any
// inherited or extra override while keeping CGO_ENABLED=0 last.
// PREVENTS: .ci VPP tests probing host systemd by default or having their
// option=env override overwritten by a trailing default.
func TestChildEnvDefaultsVPPSystemdOffAndAllowsOverride(t *testing.T) {
	t.Setenv("ZE_TEST_VPP_SYSTEMD", "")
	t.Setenv("ze.test.vpp.systemd", "")
	// Ensure neither spelling appears in os.Environ() for the default case.
	_ = os.Unsetenv("ZE_TEST_VPP_SYSTEMD")
	_ = os.Unsetenv("ze.test.vpp.systemd")

	vppSystemdEntries := func(env []string) []string {
		var found []string
		for _, entry := range env {
			if isVPPSystemdEntry(entry) {
				found = append(found, entry)
			}
		}
		return found
	}

	defEnv := childEnv()
	if got := vppSystemdEntries(defEnv); !slices.Equal(got, []string{"ZE_TEST_VPP_SYSTEMD=off"}) {
		t.Fatalf("default childEnv VPP systemd entries = %q, want [ZE_TEST_VPP_SYSTEMD=off]", got)
	}
	if defEnv[len(defEnv)-1] != "CGO_ENABLED=0" {
		t.Fatalf("last entry = %q, want CGO_ENABLED=0", defEnv[len(defEnv)-1])
	}

	extraUnderscore := childEnv("ZE_TEST_VPP_SYSTEMD=on")
	if got := vppSystemdEntries(extraUnderscore); !slices.Equal(got, []string{"ZE_TEST_VPP_SYSTEMD=on"}) {
		t.Fatalf("extra ZE_TEST_VPP_SYSTEMD=on entries = %q, want [ZE_TEST_VPP_SYSTEMD=on]", got)
	}
	if extraUnderscore[len(extraUnderscore)-1] != "CGO_ENABLED=0" {
		t.Fatalf("last entry = %q, want CGO_ENABLED=0", extraUnderscore[len(extraUnderscore)-1])
	}

	extraDotted := childEnv("ze.test.vpp.systemd=on")
	if got := vppSystemdEntries(extraDotted); !slices.Equal(got, []string{"ze.test.vpp.systemd=on"}) {
		t.Fatalf("extra ze.test.vpp.systemd=on entries = %q, want [ze.test.vpp.systemd=on]", got)
	}

	t.Setenv("ZE_TEST_VPP_SYSTEMD", "on")
	inheritedEnv := childEnv()
	if got := vppSystemdEntries(inheritedEnv); !slices.Equal(got, []string{"ZE_TEST_VPP_SYSTEMD=on"}) {
		t.Fatalf("inherited ZE_TEST_VPP_SYSTEMD=on entries = %q, want [ZE_TEST_VPP_SYSTEMD=on]", got)
	}
}

const childEnvProducerFile = "runner_exec_util.go"

// VALIDATES: childEnv is the only runner function that reads the inherited
// environment for a child process.
// PREVENTS: a launch path silently opting out of childEnv, which is exactly how
// runOrchestrated, the path every `cmd=`-driven .ci takes, was missed.
func TestEveryExecSiteUsesChildEnv(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		checked++
		for _, position := range unexpectedOSEnvironCalls(t, fset, name, file) {
			t.Errorf("%s:%d calls os.Environ outside canonical childEnv", name, position.Line)
		}
	}
	if checked == 0 {
		t.Fatal("scanned no source files; the test cannot be gating anything")
	}
}

func TestEveryExecSiteUsesChildEnvChecksAllSyntax(t *testing.T) {
	for _, tc := range []struct {
		name     string
		filename string
		src      string
		want     int
	}{
		{
			name:     "canonical producer",
			filename: childEnvProducerFile,
			src:      "package runner\nimport \"os\"\nfunc childEnv() []string { return os.Environ() }\n",
		},
		{
			name:     "package initializer",
			filename: childEnvProducerFile,
			src:      "package runner\nimport \"os\"\nvar inherited = os.Environ()\n",
			want:     1,
		},
		{
			name:     "aliased package initializer",
			filename: childEnvProducerFile,
			src:      "package runner\nimport stdos \"os\"\nvar inherited = stdos.Environ()\n",
			want:     1,
		},
		{
			name:     "dot-import package initializer",
			filename: childEnvProducerFile,
			src:      "package runner\nimport . \"os\"\nvar inherited = Environ()\n",
			want:     1,
		},
		{
			name:     "parenthesized default import",
			filename: "parenthesized_default.go",
			src:      "package runner\nimport \"os\"\nvar inherited = ((os.Environ))()\n",
			want:     1,
		},
		{
			name:     "parenthesized aliased import",
			filename: "parenthesized_alias.go",
			src:      "package runner\nimport stdos \"os\"\nvar inherited = ((stdos.Environ))()\n",
			want:     1,
		},
		{
			name:     "parenthesized dot import",
			filename: "parenthesized_dot.go",
			src:      "package runner\nimport . \"os\"\nvar inherited = ((Environ))()\n",
			want:     1,
		},
		{
			name:     "method named childEnv",
			filename: childEnvProducerFile,
			src:      "package runner\nimport \"os\"\ntype runner struct{}\nfunc (runner) childEnv() []string { return os.Environ() }\n",
			want:     1,
		},
		{
			name:     "dot-import method named childEnv",
			filename: childEnvProducerFile,
			src:      "package runner\nimport . \"os\"\ntype runner struct{}\nfunc (runner) childEnv() []string { return Environ() }\n",
			want:     1,
		},
		{
			name:     "producer name in another file",
			filename: "other.go",
			src:      "package runner\nimport \"os\"\nfunc childEnv() []string { return os.Environ() }\n",
			want:     1,
		},
		{
			name:     "locally shadowed Environ",
			filename: "shadow.go",
			src:      "package runner\nimport . \"os\"\nfunc probe() []string {\nEnviron := func() []string { return nil }\nreturn Environ()\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, tc.filename, tc.src, 0)
			if err != nil {
				t.Fatalf("parse injected source: %v", err)
			}
			if got := len(unexpectedOSEnvironCalls(t, fset, tc.filename, file)); got != tc.want {
				t.Fatalf("unexpected os.Environ calls = %d, want %d", got, tc.want)
			}
		})
	}
}

// unexpectedOSEnvironCalls answers every os.Environ call in file outside the
// canonical childEnv. The single-file type check leaves every Ze import
// unresolved, so its errors are dropped; the one import it cannot do without is
// os, and a failure to import os fails the test, because every call would then
// type-check as unresolved and the guard would count zero in silence.
func unexpectedOSEnvironCalls(t *testing.T, fset *token.FileSet, filename string, file *ast.File) []token.Position {
	t.Helper()
	var osErr error
	info := &types.Info{Uses: make(map[*ast.Ident]types.Object)}
	config := &types.Config{
		Importer: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
			reader, err := osExportData(t, path)
			if path == "os" {
				osErr = err
			}
			return reader, err
		}),
		Error: func(error) {},
	}
	_, _ = config.Check("runnerguard", fset, []*ast.File{file}, info)
	if osErr != nil {
		t.Fatalf("the guard cannot resolve package os, so it would see no os.Environ call: %v", osErr)
	}

	exempt := make(map[*ast.CallExpr]struct{})
	if filepath.Base(filename) == childEnvProducerFile {
		for _, declaration := range file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "childEnv" {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok && isOSEnvironCall(call, info) {
					exempt[call] = struct{}{}
				}
				return true
			})
		}
	}

	var positions []token.Position
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !isOSEnvironCall(call, info) {
			return true
		}
		if _, ok := exempt[call]; !ok {
			positions = append(positions, fset.Position(call.Pos()))
		}
		return true
	})
	return positions
}

// osExportData opens the export data of os, asking the go command for it by
// import path. importer.Default asks for the package's GOROOT directory
// instead, and le's patched GOROOT is spelled through the checkout's cache/
// link, so the go command reads that directory as a package of the main module
// and answers nothing. Every other path is refused: the guard needs only os,
// and resolving a Ze import would build it.
func osExportData(t *testing.T, path string) (io.ReadCloser, error) {
	if path != "os" {
		return nil, os.ErrNotExist
	}
	out, err := exec.CommandContext(t.Context(), "go", "list", "-export", "-f", "{{.Export}}", path).Output()
	if err != nil {
		return nil, err
	}
	return os.Open(strings.TrimSpace(string(out)))
}

func isOSEnvironCall(call *ast.CallExpr, info *types.Info) bool {
	fun := call.Fun
	for {
		paren, ok := fun.(*ast.ParenExpr)
		if !ok {
			break
		}
		fun = paren.X
	}

	var name *ast.Ident
	switch fun := fun.(type) {
	case *ast.Ident:
		name = fun
	case *ast.SelectorExpr:
		name = fun.Sel
	default:
		return false
	}
	if name.Name != "Environ" {
		return false
	}
	object := info.Uses[name]
	return object != nil && object.Pkg() != nil && object.Pkg().Path() == "os"
}

// TestSelfStopGraceStaysInsideTheBudget drives the derived grace at the budgets
// the plugin suite really uses.
//
// VALIDATES: the grace is a strict fraction of the wall-clock the daemon races,
// so it is reachable at every budget and always leaves the runner time to
// signal, reap and report inside the same deadline.
// PREVENTS: the constant this replaces. A wait unrelated to the deadline that
// kills the process is either never reached or larger than the whole run
// (`(*Runner).testBudgetEnv`, same reasoning).
// DISCRIMINATES: raise selfStopShare to 1.0 and the upper bound fails; drop it
// to 0 and the lower bound fails, which is terminateGracefully's behavior.
func TestSelfStopGraceStaysInsideTheBudget(t *testing.T) {
	for _, budget := range []time.Duration{
		time.Second, 15 * time.Second, 20 * time.Second, 2 * time.Minute,
	} {
		grace := selfStopGrace(budget)
		if grace <= 0 {
			t.Errorf("budget %v: grace %v is not a wait at all", budget, grace)
		}
		if grace >= budget {
			t.Errorf("budget %v: grace %v leaves the runner no time to tear down and report",
				budget, grace)
		}
	}
}

// TestTmpfsRequestsDaemonShutdown reads the marker out of the shapes an observer
// really writes it in.
//
// VALIDATES: a .ci whose embedded observer asks the daemon to stop is
// recognized, and one that never does is not.
// PREVENTS: giving the self-exit grace to the ~105 plugin .ci files whose daemon
// never stops itself, which would add the whole grace to each of their runs.
func TestTmpfsRequestsDaemonShutdown(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]tmpfs.File
		want  bool
	}{
		{"no tmpfs at all", nil, false},
		{
			"observer dispatches it",
			map[string]tmpfs.File{"obs.run": {Content: []byte("dispatch(api, 'request shutdown')\n")}},
			true,
		},
		{
			"second file carries it",
			map[string]tmpfs.File{
				"helper.py": {Content: []byte("def noop():\n    return None\n")},
				"obs.run":   {Content: []byte("api._call_engine('x', {'command': 'request shutdown'})\n")},
			},
			true,
		},
		{
			"observer never stops the daemon",
			map[string]tmpfs.File{"obs.run": {Content: []byte("dispatch(api, 'show bgp')\n")}},
			false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tmpfsRequestsDaemonShutdown(tc.files); got != tc.want {
				t.Errorf("tmpfsRequestsDaemonShutdown = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestTerminateAfterSelfExitLetsTheProcessFinish drives both arms against real
// children.
//
// VALIDATES: a process that exits on its own inside the grace is reaped without
// a signal, and one that never exits is still torn down.
// PREVENTS: the failure this function exists for -- the runner signaling the
// daemon while the observer inside it was mid-RPC, which surfaced as
// "no response for ze-plugin-engine:dispatch-command" on six .ci files whose
// wire expectations had already passed.
// DISCRIMINATES: pass grace 0 and the first case's child is signaled before it
// can write its own exit status, which is what the assertion reads.
func TestTerminateAfterSelfExitLetsTheProcessFinish(t *testing.T) {
	t.Run("self exit inside the grace is not signaled", func(t *testing.T) {
		// Exits 7 on its own. A SIGTERM would make the status 143 instead, so
		// the exit code IS the evidence that no signal was sent.
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", "sleep 0.2; exit 7") //nolint:gosec // fixed argv
		owned := startOwnedTestProcess(t, cmd)
		terminateAfterSelfExit(owned, 10*time.Second)
		if code := cmd.ProcessState.ExitCode(); code != 7 {
			t.Errorf("exit code = %d, want 7 (the child's own status, unsignaled)", code)
		}
	})

	t.Run("a daemon that never stops is still torn down", func(t *testing.T) {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", "sleep 300") //nolint:gosec // fixed argv
		owned := startOwnedTestProcess(t, cmd)
		start := time.Now()
		terminateAfterSelfExit(owned, 50*time.Millisecond)
		if elapsed := time.Since(start); elapsed > 30*time.Second {
			t.Errorf("teardown took %v; the grace is not bounding anything", elapsed)
		}
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() == 0 {
			t.Error("a child that never exits must be signaled, not reported as a clean exit")
		}
	})
}

// TestParallelFactorEnvPublishesTheRunnerFactor pins the producer half of the
// contention factor a child applies to its own in-binary deadlines.
//
// VALIDATES: the entry carries (*Runner).parallelFactor, so a serial run hands
// the child 1 and a concurrent run hands it ParallelTimeoutHeadroom -- the same
// number withParallelHeadroom applies to the budgets this runner measures the
// child against. One source of truth, two consumers.
//
// Mutation that must break it: publish a constant (any constant) instead of
// r.parallelFactor(), and one of the two cases below disagrees.
func TestParallelFactorEnvPublishesTheRunnerFactor(t *testing.T) {
	name := strings.ReplaceAll(ParallelFactorEnv, ".", "_")
	serial := (&Runner{concurrency: 1}).parallelFactorEnv()
	if want := name + "=1"; serial != want {
		t.Errorf("serial run published %q, want %q: a single test must keep the deadline its author wrote", serial, want)
	}
	parallel := (&Runner{concurrency: 8}).parallelFactorEnv()
	if want := name + "=" + strconv.Itoa(ParallelTimeoutHeadroom); parallel != want {
		t.Errorf("concurrent run published %q, want %q", parallel, want)
	}
}

// TestParallelFactorEnvSurvivesAShell starts a child the way a daemon starts a
// plugin's `run` string, through /bin/sh -c, and reads the factor back.
//
// VALIDATES: the published factor reaches a child that runs as a plugin.
// PREVENTS: a name dash drops (a dot or a hyphen in it), so a plugin child's
// ChildParallelFactor answered 1 in silence under any contention.
// DISCRIMINATES: publish ParallelFactorEnv verbatim, or put a hyphen back in
// the key, and the shell's child reads no factor at all.
func TestParallelFactorEnvSurvivesAShell(t *testing.T) {
	r := &Runner{concurrency: 8}
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", "exec env")
	cmd.Env = []string{r.parallelFactorEnv()}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("run /bin/sh: %v", err)
	}
	want := strings.ReplaceAll(ParallelFactorEnv, ".", "_")
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.ReplaceAll(key, ".", "_"), want) {
			if value != strconv.Itoa(ParallelTimeoutHeadroom) {
				t.Fatalf("factor = %q, want %d", value, ParallelTimeoutHeadroom)
			}
			return
		}
	}
	t.Fatalf("the factor did not survive /bin/sh -c; child env:\n%s", out)
}

// cmdPointers adapts a table's []RunCommand to the []*RunCommand the runner
// passes, which is one sorted slice aliasing Record.RunCommands so each command
// can record its own output span.
func cmdPointers(cmds []RunCommand) []*RunCommand {
	out := make([]*RunCommand, len(cmds))
	for i := range cmds {
		out[i] = &cmds[i]
	}
	return out
}

// TestTestBudgetEnvSurvivesAShell starts a child the way a daemon starts a
// plugin's `run` string, through /bin/sh -c, and reads the budget back.
//
// VALIDATES: the published budget reaches a fixture that runs as a plugin.
// PREVENTS: the dot spelling, which dash drops as a non-identifier name, so
// every WaitBudget in a plugin fixture answered its fallback in silence.
// DISCRIMINATES: publish TestBudgetEnv verbatim and the shell's child reads no
// budget at all.
func TestTestBudgetEnvSurvivesAShell(t *testing.T) {
	r := &Runner{}
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", "exec env")
	cmd.Env = []string{r.testBudgetEnv(30 * time.Second)}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("run /bin/sh: %v", err)
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.ReplaceAll(key, ".", "_"), strings.ReplaceAll(TestBudgetEnv, ".", "_")) {
			if value != "30s" {
				t.Fatalf("budget = %q, want 30s", value)
			}
			return
		}
	}
	t.Fatalf("the budget did not survive /bin/sh -c; child env:\n%s", out)
}
