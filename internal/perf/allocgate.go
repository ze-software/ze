// Design: docs/functional-tests.md -- allocation-ceiling verification
//
// `./le verify deps alloc` parses `go test -benchmem` output for the hot-path
// ReportAllocs benchmarks selected in internal/le/verify/deps/verifydeps.go and
// asserts a per-benchmark allocs/op ceiling. allocs/op is machine-independent,
// so an integer ceiling is a stable regression signal without a stored baseline
// host.
package perf

import (
	"bufio"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// AllocCeilings is the registration point for the allocation-regression gate.
// It maps a hot-path benchmark (bare name, without the "-N" GOMAXPROCS suffix
// go test appends) to the maximum allocs/op the gate tolerates.
//
// Derived from PerfSamples (samples.go) so the allocs/op ceiling gate and the
// curated performance sample suite share one canonical population.
var AllocCeilings = SampleAllocCeilings()

// allocResult is one parsed allocs/op sample from `go test -benchmem` output.
type allocResult struct {
	Name        string // bare benchmark name, "-N" GOMAXPROCS suffix stripped
	AllocsPerOp int
}

// allocViolation records a benchmark that broke its ceiling or a registered
// benchmark absent from the benchmark output. Absence is a violation
// (fail-closed): a masked build/run failure that emits no benchmark lines must
// fail the gate, never pass silently.
type allocViolation struct {
	Name        string
	AllocsPerOp int
	Ceiling     int
	Missing     bool
	Message     string
}

// parseAllocsPerOp extracts the allocs/op column for every benchmark line in
// `go test -benchmem` output. Lines without an allocs/op column (PASS, ok,
// build errors, ns/op-only lines) are skipped.
func parseAllocsPerOp(text string) []allocResult {
	// A scan that stops early drops benchmarks from this list, and a ceiling
	// with no result becomes a Missing violation in checkAllocCeilings below. A
	// partial read therefore FAILS the gate; it cannot pass one.
	var out []allocResult
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || !strings.HasPrefix(fields[0], "Benchmark") {
			continue
		}
		allocs, ok := allocsFromFields(fields)
		if !ok {
			continue
		}
		out = append(out, allocResult{Name: stripProcSuffix(fields[0]), AllocsPerOp: allocs})
	}
	return out
}

// allocsFromFields returns the integer immediately preceding an "allocs/op"
// token, e.g. the "5" in "... 5 allocs/op".
func allocsFromFields(fields []string) (int, bool) {
	for i, f := range fields {
		if f != "allocs/op" || i == 0 {
			continue
		}
		n, err := strconv.Atoi(fields[i-1])
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// stripProcSuffix removes the trailing "-N" GOMAXPROCS suffix go test appends
// to benchmark names (BenchmarkForwardDirect-4 -> BenchmarkForwardDirect).
func stripProcSuffix(name string) string {
	i := strings.LastIndexByte(name, '-')
	if i <= 0 {
		return name
	}
	if _, err := strconv.Atoi(name[i+1:]); err != nil {
		return name
	}
	return name[:i]
}

// checkAllocCeilings parses `go test -benchmem` output and returns the
// violations against ceilings, in stable (sorted) order. Every registered
// benchmark MUST appear in the output; a missing one is reported as a
// fail-closed violation. When a benchmark appears more than once (e.g.
// `-count=N`), the worst (highest) allocs/op sample is used.
func checkAllocCeilings(text string, ceilings map[string]int) []allocViolation {
	worst := make(map[string]int, len(ceilings))
	seen := make(map[string]bool, len(ceilings))
	for _, r := range parseAllocsPerOp(text) {
		if cur, ok := worst[r.Name]; !ok || r.AllocsPerOp > cur {
			worst[r.Name] = r.AllocsPerOp
		}
		seen[r.Name] = true
	}

	names := make([]string, 0, len(ceilings))
	for n := range ceilings {
		names = append(names, n)
	}
	slices.Sort(names)

	var viol []allocViolation
	for _, name := range names {
		ceiling := ceilings[name]
		if !seen[name] {
			var tb textbuf.Buffer
			msg := tb.Str(name).Str(": absent from benchmark output (expected allocs/op <= ").Int(int64(ceiling)).Str("; did the benchmark build and run?)").String()
			viol = append(viol, allocViolation{Name: name, Ceiling: ceiling, Missing: true, Message: msg})
			continue
		}
		if got := worst[name]; got > ceiling {
			var tb textbuf.Buffer
			msg := tb.Str(name).Str(": ").Int(int64(got)).Str(" allocs/op exceeds ceiling ").Int(int64(ceiling)).String()
			viol = append(viol, allocViolation{Name: name, AllocsPerOp: got, Ceiling: ceiling, Message: msg})
		}
	}
	return viol
}
