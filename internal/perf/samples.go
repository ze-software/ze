// Design: docs/functional-tests.md -- allocation-ceiling verification and hot-path performance samples
// Related: allocgate.go -- legacy allocs/op ceiling map and verifier entry point
// Related: samples_history.go -- NDJSON time-series history and regression comparison
//
// Package perf defines the curated hot-path Go benchmark loops ("performance
// samples") tracked across Ze's core and protocol packages. Each sample carries
// machine-independent memory ceilings (allocs/op and B/op) enforced on every
// CI push by `./le verify deps alloc` and `./le perf samples check`, while
// timing (ns/op) is tracked over time on a known host via `./le perf samples
// record`.
package perf

import (
	"bufio"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// PerfSample registers one hot-path Go benchmark loop in the curated sample
// suite, together with its package pattern and memory regression ceilings.
type PerfSample struct {
	// Name is the bare benchmark name without the "-N" GOMAXPROCS suffix
	// (sub-benchmarks keep their slash, e.g. "BenchmarkSplitCIDR/ipv4").
	Name string
	// Package is the module-relative package pattern that defines Name.
	Package string
	// MaxAllocsPerOp is the maximum allocs/op tolerated by the gate.
	MaxAllocsPerOp int
	// MaxBytesPerOp is the maximum B/op tolerated by the gate.
	MaxBytesPerOp int64
}

// PerfSamples is the single source of truth for the curated hot-path Go
// performance samples. Both `./le verify deps alloc` and `./le perf samples`
// read their package population and memory ceilings from this table.
var PerfSamples = []PerfSample{
	// BGP reactor hot paths.
	{Name: "BenchmarkBufMuxGetReturn", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 256},
	{Name: "BenchmarkFwdPoolTryDispatch", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 256},
	{Name: "BenchmarkForwardDirect", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 6, MaxBytesPerOp: 1024},
	{Name: "BenchmarkCheckPrefixLimitsOffered", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkCheckPrefixLimitsInstalled", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 16},
	{Name: "BenchmarkCheckPrefixLimitsInstalledChurn", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 2, MaxBytesPerOp: 64},
	{Name: "BenchmarkFilterModifyEgress", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 6, MaxBytesPerOp: 4096},
	{Name: "BenchmarkFilterDispatch_ZeroAlloc", Package: "./internal/component/bgp/reactor/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},

	// BGP wire update hot paths.
	{Name: "BenchmarkCollapseAS4FastPath", Package: "./internal/component/bgp/wireu/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkNewWireUpdate", Package: "./internal/component/bgp/wireu/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkWireUpdateEnsureParsed", Package: "./internal/component/bgp/wireu/...", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},

	// Plugin RPC answer streaming hot path (zero allocs per row).
	{Name: "BenchmarkRecordAnswerRows", Package: "./internal/component/plugin", MaxAllocsPerOp: 0, MaxBytesPerOp: 128},

	// Core BGP attribute text formatting hot paths.
	{Name: "BenchmarkAppendTextCommunity", Package: "./internal/core/bgp/attribute", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkAppendTextAggregator", Package: "./internal/core/bgp/attribute", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkAppendTextASPath", Package: "./internal/core/bgp/attribute", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},

	// Core BGP NLRI CIDR splitting hot paths.
	{Name: "BenchmarkSplitCIDR/ipv4", Package: "./internal/core/bgp/nlri/nlrisplit", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkSplitCIDR/ipv6", Package: "./internal/core/bgp/nlri/nlrisplit", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},

	// Core textbuf wire-line parsing hot paths.
	{Name: "BenchmarkBufferParseUpdLineBytes", Package: "./internal/core/textbuf", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkBufferParseUpdLineString", Package: "./internal/core/textbuf", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},

	// Protocol packet codec hot paths (BFD and VRRP).
	{Name: "BenchmarkRoundTrip", Package: "./internal/component/bfd/packet", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkDecode", Package: "./internal/plugins/vrrp/packet", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	{Name: "BenchmarkEncode", Package: "./internal/plugins/vrrp/packet", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
}

// SamplePackages returns the deduplicated list of package patterns required to
// build and run every sample in PerfSamples, in declaration order.
func SamplePackages() []string {
	seen := make(map[string]bool, len(PerfSamples))
	packages := make([]string, 0, len(PerfSamples))
	for _, sample := range PerfSamples {
		if seen[sample.Package] {
			continue
		}
		seen[sample.Package] = true
		packages = append(packages, sample.Package)
	}
	return packages
}

// SampleAllocCeilings returns a fresh map of benchmark name to allocs/op ceiling
// derived from PerfSamples.
func SampleAllocCeilings() map[string]int {
	out := make(map[string]int, len(PerfSamples))
	for _, sample := range PerfSamples {
		out[sample.Name] = sample.MaxAllocsPerOp
	}
	return out
}

// SampleBytesCeilings returns a fresh map of benchmark name to B/op ceiling
// derived from PerfSamples.
func SampleBytesCeilings() map[string]int64 {
	out := make(map[string]int64, len(PerfSamples))
	for _, sample := range PerfSamples {
		out[sample.Name] = sample.MaxBytesPerOp
	}
	return out
}

// BenchmarkResult holds one parsed line from `go test -benchmem` output.
type BenchmarkResult struct {
	Name        string
	Iterations  int64
	NsPerOp     float64
	HasNs       bool
	BytesPerOp  int64
	HasBytes    bool
	AllocsPerOp int
	HasAllocs   bool
}

const (
	unitNsPerOp     = "ns/op"
	unitBytesPerOp  = "B/op"
	unitAllocsPerOp = "allocs/op"
)

// ParseBenchmarkOutput extracts every benchmark line from `go test -benchmem`
// output, stripping the trailing "-N" GOMAXPROCS suffix from benchmark names.
func ParseBenchmarkOutput(text string) []BenchmarkResult {
	var out []BenchmarkResult
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 {
			continue
		}
		if !strings.HasPrefix(fields[0], "Benchmark") {
			continue
		}
		iters, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		result := BenchmarkResult{
			Name:       stripProcSuffix(fields[0]),
			Iterations: iters,
		}
		for i := 3; i < len(fields); i++ {
			switch fields[i] {
			case unitNsPerOp:
				if ns, parseErr := strconv.ParseFloat(fields[i-1], 64); parseErr == nil {
					result.NsPerOp = ns
					result.HasNs = true
				}
			case unitBytesPerOp:
				if b, parseErr := strconv.ParseInt(fields[i-1], 10, 64); parseErr == nil {
					result.BytesPerOp = b
					result.HasBytes = true
				}
			case unitAllocsPerOp:
				if a, parseErr := strconv.Atoi(fields[i-1]); parseErr == nil {
					result.AllocsPerOp = a
					result.HasAllocs = true
				}
			}
		}
		if !result.HasNs && !result.HasBytes && !result.HasAllocs {
			continue
		}
		out = append(out, result)
	}
	return out
}

// ParseBenchmarkCPU returns the first "cpu: ..." header line printed by go test,
// or an empty string if none appears.
func ParseBenchmarkCPU(text string) string {
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		if cpu, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "cpu:"); ok {
			return strings.TrimSpace(cpu)
		}
	}
	return ""
}

// SampleVerdict records the ceiling check result for one registered sample.
type SampleVerdict struct {
	Name          string `json:"name"`
	AllocsPerOp   int    `json:"allocs-per-op"`
	AllocsCeiling int    `json:"allocs-ceiling"`
	BytesPerOp    int64  `json:"bytes-per-op"`
	BytesCeiling  int64  `json:"bytes-ceiling"`
	Missing       bool   `json:"missing,omitempty"`
	Passed        bool   `json:"passed"`
	Message       string `json:"message,omitempty"`
}

// CheckSampleCeilings parses `go test -benchmem` output and checks every sample
// against its allocs/op and B/op ceilings, using the worst (highest) observed
// sample across repeated runs. Absent samples fail closed.
func CheckSampleCeilings(text string, samples []PerfSample) []SampleVerdict {
	worstAllocs := make(map[string]int, len(samples))
	seenAllocs := make(map[string]bool, len(samples))
	worstBytes := make(map[string]int64, len(samples))
	seenBytes := make(map[string]bool, len(samples))

	for _, res := range ParseBenchmarkOutput(text) {
		if res.HasAllocs {
			if cur, ok := worstAllocs[res.Name]; !ok || res.AllocsPerOp > cur {
				worstAllocs[res.Name] = res.AllocsPerOp
			}
			seenAllocs[res.Name] = true
		}
		if res.HasBytes {
			if cur, ok := worstBytes[res.Name]; !ok || res.BytesPerOp > cur {
				worstBytes[res.Name] = res.BytesPerOp
			}
			seenBytes[res.Name] = true
		}
	}

	sorted := slices.Clone(samples)
	slices.SortFunc(sorted, func(a, b PerfSample) int {
		return strings.Compare(a.Name, b.Name)
	})

	verdicts := make([]SampleVerdict, 0, len(sorted))
	var msg textbuf.Buffer
	for _, sample := range sorted {
		verdict := SampleVerdict{
			Name:          sample.Name,
			AllocsPerOp:   worstAllocs[sample.Name],
			AllocsCeiling: sample.MaxAllocsPerOp,
			BytesPerOp:    worstBytes[sample.Name],
			BytesCeiling:  sample.MaxBytesPerOp,
		}
		if !seenAllocs[sample.Name] {
			verdict.Missing = true
			verdict.Message = missingSampleMessage(&msg, sample)
			verdicts = append(verdicts, verdict)
			continue
		}
		if !seenBytes[sample.Name] {
			verdict.Missing = true
			verdict.Message = missingSampleMessage(&msg, sample)
			verdicts = append(verdicts, verdict)
			continue
		}

		allocExceeded := verdict.AllocsPerOp > sample.MaxAllocsPerOp
		bytesExceeded := verdict.BytesPerOp > sample.MaxBytesPerOp
		switch {
		case allocExceeded && bytesExceeded:
			verdict.Message = msg.Reset().Str(sample.Name).Str(": ").
				Int(int64(verdict.AllocsPerOp)).Str(" allocs/op exceeds ceiling ").Int(int64(sample.MaxAllocsPerOp)).
				Str(" and ").Int(verdict.BytesPerOp).Str(" B/op exceeds ceiling ").Int(sample.MaxBytesPerOp).String()
		case allocExceeded:
			verdict.Message = msg.Reset().Str(sample.Name).Str(": ").
				Int(int64(verdict.AllocsPerOp)).Str(" allocs/op exceeds ceiling ").Int(int64(sample.MaxAllocsPerOp)).String()
		case bytesExceeded:
			verdict.Message = msg.Reset().Str(sample.Name).Str(": ").
				Int(verdict.BytesPerOp).Str(" B/op exceeds ceiling ").Int(sample.MaxBytesPerOp).String()
		default:
			verdict.Passed = true
		}
		verdicts = append(verdicts, verdict)
	}
	return verdicts
}

func missingSampleMessage(msg *textbuf.Buffer, sample PerfSample) string {
	return msg.Reset().Str(sample.Name).
		Str(": absent from benchmark output (expected allocs/op <= ").Int(int64(sample.MaxAllocsPerOp)).
		Str(", B/op <= ").Int(sample.MaxBytesPerOp).
		Str("; did the benchmark build and run with -benchmem?)").String()
}
