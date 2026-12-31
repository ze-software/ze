package vpp

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/cpulist"
	"github.com/ze-software/ze/internal/core/env"
)

// TestGenerateStartupConfEmptyNetnsOmitsDirective verifies an empty vpp.lcp.netns
// produces NO `default netns` line.
//
// What is VERIFIED in the vendored source: with no directive,
// lcp_main.default_namespace stays NULL (lcp_main is zero-initialized,
// third_party/vpp-linux-cp/src/lcp.c) and lcp_itf_pair_create opens no namespace
// at all (third_party/vpp-linux-cp/src/lcp_interface.c). So omitting the line IS
// the empty-namespace behavior, and that is what this test pins.
//
// What is INFERRED: that writing `default netns` with an empty value would fail
// VPP startup, because lcp_itf_pair_config matches `default netns %v` and an
// unmatched arm returns "interfaces not found". Whether %v consumes an empty
// value lives in vppinfra, which is not vendored here.
//
// VALIDATES: the empty leaf, which every doctor-vpp-lcp-netns surface recommends,
// yields a startup.conf VPP can parse.
// PREVENTS: `default netns ` with no value breaking VPP startup for the operator
// who followed ze doctor.
func TestGenerateStartupConfEmptyNetnsOmitsDirective(t *testing.T) {
	s := &VPPSettings{
		Enabled:   true,
		APISocket: "/run/vpp/api.sock",
		Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
		Stats:     StatsSettings{SegmentSize: "512M", SocketPath: "/run/vpp/stats.sock"},
		LCP:       LCPSettings{Enabled: true, Sync: true, AutoSubint: true, Netns: ""},
	}

	var buf bytes.Buffer
	if err := GenerateStartupConf(&buf, s, testHostInventory()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "default netns") {
		t.Errorf("an empty netns emitted a default netns directive VPP cannot parse:\n%s", out)
	}
	// The rest of the linux-cp stanza is unaffected: only the one directive goes.
	if !strings.Contains(out, "linux-cp {") {
		t.Errorf("linux-cp section missing:\n%s", out)
	}
	if !strings.Contains(out, "lcp-sync") {
		t.Errorf("lcp-sync missing:\n%s", out)
	}
}

func TestGenerateStartupConf(t *testing.T) {
	// VALIDATES: AC-1 -- startup.conf generated with correct sections
	// PREVENTS: startup.conf generation regression
	s := &VPPSettings{
		Enabled:   true,
		APISocket: "/run/vpp/api.sock",
		CPU: CPUSettings{
			MainCore: new(uint8(0)),
			Workers:  new(uint8(3)),
		},
		Memory: MemorySettings{
			MainHeap:     "1536M",
			HugepageSize: "2M",
			Buffers:      128000,
		},
		DPDK: DPDKSettings{
			Interfaces: []DPDKInterface{
				{PCIAddress: "0000:03:00.0", Name: "xe0", RxQueues: new(uint8(4)), TxQueues: new(uint8(4))},
				{PCIAddress: "0000:03:00.1", Name: "xe1"},
			},
		},
		Stats: StatsSettings{
			SegmentSize: "1G",
			SocketPath:  "/run/vpp/stats.sock",
		},
		LCP: LCPSettings{
			Enabled:    true,
			Sync:       true,
			AutoSubint: true,
			Netns:      "dataplane",
		},
	}

	var buf bytes.Buffer
	if err := GenerateStartupConf(&buf, s, testHostInventory()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := buf.String()

	checks := []struct {
		name     string
		contains string
	}{
		{"unix section", "unix {"},
		{"nodaemon", "nodaemon"},
		{"cli-listen", "cli-listen /run/ze-vpp/cli.sock"},
		{"full-coredump", "full-coredump"},
		{"cpu section", "cpu {"},
		{"main-core", "main-core 0"},
		{"corelist-workers", "corelist-workers 1-3"},
		{"buffers section", "buffers {"},
		{"buffers-per-numa", "buffers-per-numa 128000"},
		{"default data-size", "default data-size 2048"},
		{"dpdk section", "dpdk {"},
		{"dev xe0", "dev 0000:03:00.0 {"},
		{"name xe0", "name xe0"},
		{"rx-queues", "num-rx-queues 4"},
		{"tx-queues", "num-tx-queues 4"},
		{"dev xe1", "dev 0000:03:00.1 {"},
		{"name xe1", "name xe1"},
		{"plugins section", "plugins {"},
		{"plugin default disable", "plugin default {"},
		{"dpdk enable", "plugin dpdk_plugin.so {"},
		{"urpf enable", "plugin urpf_plugin.so {"},
		{"tap enable", "plugin tap_plugin.so {"},
		{"linux_cp enable", "plugin linux_cp_plugin.so {"},
		{"linux_nl enable", "plugin linux_nl_plugin.so {"},
		{"linux-cp section", "linux-cp {"},
		{"lcp-sync", "lcp-sync"},
		{"lcp-auto-subint", "lcp-auto-subint"},
		{"default netns", "default netns dataplane"},
		{"linux-nl section", "linux-nl {"},
		{"nl-rx-buffer-size", "nl-rx-buffer-size 67108864"},
		{"memory section", "memory {"},
		{"main-heap-size", "main-heap-size 1536M"},
		{"statseg section", "statseg {"},
		{"statseg size", "size 1G"},
	}
	if got := strings.Count(out, "  page-size default-hugepage\n"); got != 2 {
		t.Errorf("buffer and stats sections must each select default hugepages, got %d:\n%s", got, out)
	}

	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(out, c.contains) {
				t.Errorf("output missing %q:\n%s", c.contains, out)
			}
		})
	}
}

func TestStartupConfCPU(t *testing.T) {
	// VALIDATES: AC-1 -- cpu section varies with config
	// PREVENTS: missing cpu section when omitted
	tests := []struct {
		name     string
		cpu      CPUSettings
		contains []string
		absent   []string
	}{
		{
			name:     "both set",
			cpu:      CPUSettings{MainCore: new(uint8(0)), Workers: new(uint8(3))},
			contains: []string{"main-core 0", "corelist-workers 1-3"},
		},
		{
			name:   "omitted",
			cpu:    CPUSettings{},
			absent: []string{"main-core", "corelist-workers"},
		},
		{
			name:     "main only",
			cpu:      CPUSettings{MainCore: new(uint8(2))},
			contains: []string{"main-core 2"},
			absent:   []string{"corelist-workers"},
		},
		{
			name:     "workers only (main-core nil defaults to 0)",
			cpu:      CPUSettings{Workers: new(uint8(3))},
			contains: []string{"corelist-workers 1-3"},
			absent:   []string{"main-core"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := defaultTestSettings()
			s.CPU = tt.cpu
			out := generateToString(t, s)

			for _, c := range tt.contains {
				if !strings.Contains(out, c) {
					t.Errorf("missing %q in output", c)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(out, a) {
					t.Errorf("unexpected %q in output", a)
				}
			}
		})
	}
}

func TestStartupConfDPDK(t *testing.T) {
	// VALIDATES: AC-1 -- dpdk section with interfaces
	// PREVENTS: missing dpdk section when no interfaces
	t.Run("no interfaces", func(t *testing.T) {
		s := defaultTestSettings()
		s.DPDK.Interfaces = nil
		out := generateToString(t, s)
		if strings.Contains(out, "dpdk {") {
			t.Error("dpdk section should be absent when no interfaces")
		}
	})

	t.Run("interface without queues", func(t *testing.T) {
		s := defaultTestSettings()
		s.DPDK.Interfaces = []DPDKInterface{
			{PCIAddress: "0000:05:00.0", Name: "e0"},
		}
		out := generateToString(t, s)
		if !strings.Contains(out, "dev 0000:05:00.0 {") {
			t.Error("missing dev entry")
		}
		if !strings.Contains(out, "name e0") {
			t.Error("missing name")
		}
		if strings.Contains(out, "num-rx-queues") {
			t.Error("unexpected rx-queues when not configured")
		}
	})
}

func TestStartupConfLCPEnabled(t *testing.T) {
	// VALIDATES: AC-8 -- LCP enabled includes linux-cp and linux-nl sections
	s := defaultTestSettings()
	s.LCP.Enabled = true
	out := generateToString(t, s)

	for _, want := range []string{"linux-cp {", "linux-nl {", "tap_plugin.so", "linux_cp_plugin.so", "linux_nl_plugin.so", "ppp_plugin.so", "osi_plugin.so"} {
		if !strings.Contains(out, want) {
			t.Errorf("LCP enabled but missing %q", want)
		}
	}
}

func TestStartupConfLCPDisabled(t *testing.T) {
	// VALIDATES: AC-9 -- LCP disabled omits linux-cp and linux-nl sections
	s := defaultTestSettings()
	s.LCP.Enabled = false
	out := generateToString(t, s)

	for _, absent := range []string{"linux-cp {", "linux-nl {", "tap_plugin.so", "linux_cp_plugin.so", "linux_nl_plugin.so", "ppp_plugin.so", "osi_plugin.so"} {
		if strings.Contains(out, absent) {
			t.Errorf("LCP disabled but found %q", absent)
		}
	}
}

func TestStartupConfBuffers(t *testing.T) {
	// VALIDATES: AC-1 -- buffer count and hugepage size
	s := defaultTestSettings()
	s.Memory.Buffers = 256000
	s.Memory.HugepageSize = "1G"
	out := generateToString(t, s)

	if !strings.Contains(out, "buffers-per-numa 256000") {
		t.Error("wrong buffer count")
	}
	if !strings.Contains(out, "page-size 1G") {
		t.Error("1G hugepage should produce page-size 1G")
	}
}

// TestStartupConfConsumerGrammar pins the complete corrected sections against
// VPP v26.06 consumers, not the generator's choice of directive names.
// Sources: https://github.com/FDio/vpp/blob/v26.06/src/vlib/buffer.c
// and https://github.com/FDio/vpp/blob/v26.06/src/plugins/linux-cp/lcp_nl.c.
// Page tokens: https://github.com/FDio/vpp/blob/v26.06/src/vppinfra/std-formats.c.
// MUTATION: Emit default-data-size or rx-buffer-size, move a directive to another
// section, drop a section, or replace either hugepage token with default or 4K.
func TestStartupConfConsumerGrammar(t *testing.T) {
	for _, tt := range []struct {
		hugepage string
		page     string
	}{
		{hugepage: "2M", page: "default-hugepage"},
		{hugepage: "1G", page: "1G"},
	} {
		t.Run(tt.hugepage, func(t *testing.T) {
			s := defaultTestSettings()
			s.Memory.HugepageSize = tt.hugepage
			out := generateToString(t, s)
			for _, section := range []string{
				"buffers {\n  buffers-per-numa 128000\n  default data-size 2048\n  page-size " + tt.page + "\n}\n",
				"linux-nl {\n  nl-rx-buffer-size 67108864\n}\n",
				"memory {\n  main-heap-size 1G\n}\n",
				"statseg {\n  size 512M\n  page-size " + tt.page + "\n  socket-name /run/ze-vpp/stats.sock\n}\n",
			} {
				if !strings.Contains(out, section) {
					t.Errorf("missing VPP v26.06 section %q:\n%s", section, out)
				}
			}
			for _, invalid := range []string{
				"default-data-size", "\n  rx-buffer-size ", "heapsize {", "default-hugepage-size",
			} {
				if strings.Contains(out, invalid) {
					t.Errorf("unsupported generated grammar %q:\n%s", invalid, out)
				}
			}
		})
	}
}

// TestWorkerCoreListNoIsolation pins the placement Ze uses on a host that
// isolated no CPU: the contiguous block after main-core, which is what Ze
// emitted before it read the isolated set.
//
// VALIDATES: AC-6 -- a host with no isolation gets the behavior it had before.
// PREVENTS: isolated sourcing silently changing the core list on the hosts that
// never configured isolcpus, which is most of them.
func TestWorkerCoreListNoIsolation(t *testing.T) {
	inv := CPUInventory{Online: []uint8{0, 1, 2, 3, 4, 5, 6, 7}, IsolationKnown: true}
	tests := []struct {
		main  uint8
		count uint8
		want  string
	}{
		{0, 1, "1"},
		{0, 3, "1-3"},
		{2, 2, "3-4"},
		{0, 7, "1-7"},
	}
	for _, tt := range tests {
		cpu := CPUSettings{MainCore: new(tt.main), Workers: new(tt.count)}
		cores, err := resolveWorkerCores(&cpu, inv)
		if err != nil {
			t.Fatalf("resolveWorkerCores(main %d, workers %d): %v", tt.main, tt.count, err)
		}
		if got := cpulist.Format(cores); got != tt.want {
			t.Errorf("main %d workers %d = %q, want %q", tt.main, tt.count, got, tt.want)
		}
	}
}

// TestWorkerCoresFromIsolatedSet proves AC-1: with cores isolated at boot, the
// corelist-workers line names those cores rather than the block after
// main-core.
//
// VALIDATES: AC-1 -- worker cores are sourced from
// /sys/devices/system/cpu/isolated, main-core excluded.
// PREVENTS: a busy-polling VPP worker landing on a CPU the Linux scheduler
// still owns while the operator reserved other CPUs for exactly this.
func TestWorkerCoresFromIsolatedSet(t *testing.T) {
	// isolated 2-4, so naive main-core+1 arithmetic would answer 1-2 and place
	// one worker on core 1, which Linux still schedules.
	inv := CPUInventory{
		Online:         []uint8{0, 1, 2, 3, 4, 5, 6, 7},
		Isolated:       []uint8{2, 3, 4},
		IsolationKnown: true,
	}

	tests := []struct {
		name string
		cpu  CPUSettings
		want string
	}{
		{
			name: "main-core outside the isolated set",
			cpu:  CPUSettings{MainCore: new(uint8(0)), Workers: new(uint8(2))},
			want: "2-3",
		},
		{
			name: "main-core inside the isolated set is excluded",
			cpu:  CPUSettings{MainCore: new(uint8(2)), Workers: new(uint8(2))},
			want: "3-4",
		},
		{
			name: "the whole isolated set",
			cpu:  CPUSettings{MainCore: new(uint8(0)), Workers: new(uint8(3))},
			want: "2-4",
		},
		{
			name: "an explicit list wins over the isolated set",
			cpu:  CPUSettings{MainCore: new(uint8(0)), WorkerCores: []uint8{5, 6}},
			want: "5-6",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cores, err := resolveWorkerCores(&tt.cpu, inv)
			if err != nil {
				t.Fatalf("resolveWorkerCores: %v", err)
			}
			if got := cpulist.Format(cores); got != tt.want {
				t.Errorf("corelist = %q, want %q", got, tt.want)
			}

			s := defaultTestSettings()
			s.CPU = tt.cpu
			out := generateToStringOn(t, s, inv)
			if !strings.Contains(out, "corelist-workers "+tt.want) {
				t.Errorf("startup.conf missing corelist-workers %s:\n%s", tt.want, out)
			}
		})
	}
}

// TestWireguardStartupConf verifies AC-5: the wireguard plugin is emitted in
// startup.conf only when vpp.plugins.wireguard is enabled ("enable only what's
// used"), consistent with the plugin default { disable } doctrine.
func TestWireguardStartupConf(t *testing.T) {
	t.Run("disabled_by_default", func(t *testing.T) {
		out := generateToString(t, defaultTestSettings())
		if strings.Contains(out, "wireguard_plugin.so") {
			t.Errorf("wireguard_plugin.so must not appear when the toggle is off:\n%s", out)
		}
	})
	t.Run("enabled_emits_plugin", func(t *testing.T) {
		s := defaultTestSettings()
		s.Plugins.Wireguard = true
		out := generateToString(t, s)
		if !strings.Contains(out, "plugin wireguard_plugin.so {") || !strings.Contains(out, "enable") {
			t.Errorf("expected wireguard_plugin.so enable block:\n%s", out)
		}
	})
}

func TestLACPStartupConf(t *testing.T) {
	t.Run("disabled_by_default", func(t *testing.T) {
		out := generateToString(t, defaultTestSettings())
		if strings.Contains(out, "lacp_plugin.so") {
			t.Errorf("lacp_plugin.so must not appear when the toggle is off:\n%s", out)
		}
	})
	t.Run("enabled_emits_plugin", func(t *testing.T) {
		s := defaultTestSettings()
		s.Plugins.LACP = true
		out := generateToString(t, s)
		if !strings.Contains(out, "plugin lacp_plugin.so {") || !strings.Contains(out, "enable") {
			t.Errorf("expected lacp_plugin.so enable block:\n%s", out)
		}
	})
}

// TestStartupConfPollSleep verifies AC-1/AC-2: poll-sleep-usec is emitted inside
// the unix section (NOT the cpu section) when the leaf is set (including an
// explicit 0), and is absent when unset (leaving startup.conf byte-identical).
func TestStartupConfPollSleep(t *testing.T) {
	unixBlock := func(t *testing.T, out string) string {
		t.Helper()
		start := strings.Index(out, "unix {")
		if start < 0 {
			t.Fatalf("no unix section:\n%s", out)
		}
		rel := strings.Index(out[start:], "}")
		if rel < 0 {
			t.Fatalf("unterminated unix section:\n%s", out)
		}
		return out[start : start+rel]
	}

	t.Run("unset omits directive", func(t *testing.T) {
		s := defaultTestSettings()
		s.CPU.PollSleepMicroseconds = nil
		out := generateToString(t, s)
		if strings.Contains(out, "poll-sleep") {
			t.Errorf("poll-sleep must be absent when unset:\n%s", out)
		}
	})

	t.Run("set emits inside unix section", func(t *testing.T) {
		s := defaultTestSettings()
		s.CPU.PollSleepMicroseconds = new(uint32(100))
		out := generateToString(t, s)
		if !strings.Contains(out, "poll-sleep-usec 100") {
			t.Errorf("expected poll-sleep-usec 100:\n%s", out)
		}
		if !strings.Contains(unixBlock(t, out), "poll-sleep-usec 100") {
			t.Errorf("poll-sleep-usec must be inside the unix section:\n%s", out)
		}
		// It must NOT be in the cpu section (VPP rejects it there).
		cpuStart := strings.Index(out, "cpu {")
		if cpuStart >= 0 {
			rel := strings.Index(out[cpuStart:], "}")
			if rel >= 0 && strings.Contains(out[cpuStart:cpuStart+rel], "poll-sleep") {
				t.Errorf("poll-sleep-usec must NOT be in the cpu section:\n%s", out)
			}
		}
	})

	t.Run("explicit zero is emitted", func(t *testing.T) {
		s := defaultTestSettings()
		s.CPU.PollSleepMicroseconds = new(uint32(0))
		out := generateToString(t, s)
		if !strings.Contains(unixBlock(t, out), "poll-sleep-usec 0") {
			t.Errorf("explicit 0 must be emitted in the unix section:\n%s", out)
		}
	})

	t.Run("parsed config reaches emission (chain)", func(t *testing.T) {
		s, err := ParseSettings(json.RawMessage(`{"enabled":"true","cpu":{"poll-sleep":"25ms"}}`))
		if err != nil {
			t.Fatalf("ParseSettings: %v", err)
		}
		out := generateToString(t, s)
		if !strings.Contains(unixBlock(t, out), "poll-sleep-usec 25000") {
			t.Errorf("config JSON did not reach unix poll-sleep-usec (25ms=25000us):\n%s", out)
		}
	})
}

func defaultTestSettings() *VPPSettings {
	return &VPPSettings{
		Enabled:   true,
		APISocket: DefaultAPISocket,
		Memory: MemorySettings{
			MainHeap:     "1G",
			HugepageSize: "2M",
			Buffers:      128000,
		},
		Stats: StatsSettings{
			SegmentSize: "512M",
			SocketPath:  DefaultStatsSocket,
		},
		LCP: LCPSettings{
			Enabled:    true,
			Sync:       true,
			AutoSubint: true,
			Netns:      "dataplane",
		},
	}
}

func generateToString(t *testing.T, s *VPPSettings) string {
	t.Helper()
	return generateToStringOn(t, s, testHostInventory())
}

// generateToStringOn renders startup.conf for a stated host, so a test that
// cares about CPU placement declares the host instead of reading the machine
// the test runs on.
func generateToStringOn(t *testing.T, s *VPPSettings, inv CPUInventory) string {
	t.Helper()
	var buf bytes.Buffer
	if err := GenerateStartupConf(&buf, s, inv); err != nil {
		t.Fatalf("GenerateStartupConf: %v", err)
	}
	return buf.String()
}

// testHostInventory is an eight-CPU host that isolated nothing. IsolationKnown
// is true, so this is a host that answered "no CPU is isolated" rather than a
// host that could not answer, and worker placement takes the contiguous block
// after main-core.
func testHostInventory() CPUInventory {
	return CPUInventory{Online: []uint8{0, 1, 2, 3, 4, 5, 6, 7}, IsolationKnown: true}
}

// TestStartupConfPerNodeCounters verifies AC-5: per-node-counters emits
// `per-node-counters on` inside statseg only when true, and leaves default
// startup.conf output byte-identical when false or omitted.
//
// VALIDATES: AC-5 -- statseg per-node-counters directive emission and omission.
// PREVENTS: unintended startup.conf churn on default configs or missing directive
// when operators enable per-node-counters.
func TestStartupConfPerNodeCounters(t *testing.T) {
	statsegBlock := func(t *testing.T, out string) string {
		t.Helper()
		start := strings.Index(out, "statseg {")
		if start < 0 {
			t.Fatalf("no statseg section:\n%s", out)
		}
		rel := strings.Index(out[start:], "}")
		if rel < 0 {
			t.Fatalf("unterminated statseg section:\n%s", out)
		}
		return out[start : start+rel]
	}

	t.Run("false omits directive and stays byte-identical to default", func(t *testing.T) {
		omitted := defaultTestSettings()
		explicitFalse := defaultTestSettings()
		explicitFalse.Stats.PerNodeCounters = false

		outOmitted := generateToString(t, omitted)
		outFalse := generateToString(t, explicitFalse)
		if outOmitted != outFalse {
			t.Fatalf("explicit false differs from omitted default:\nomitted:\n%s\nfalse:\n%s", outOmitted, outFalse)
		}
		if strings.Contains(outOmitted, "per-node-counters") {
			t.Errorf("per-node-counters must be omitted when false:\n%s", outOmitted)
		}
	})

	t.Run("true emits per-node-counters on inside statseg", func(t *testing.T) {
		s := defaultTestSettings()
		s.Stats.PerNodeCounters = true
		out := generateToString(t, s)
		block := statsegBlock(t, out)
		if !strings.Contains(block, "  per-node-counters on\n") {
			t.Errorf("statseg block missing 'per-node-counters on':\n%s", block)
		}
	})

	t.Run("parsed config JSON reaches statseg emission", func(t *testing.T) {
		s, err := ParseSettings(json.RawMessage(`{"enabled":"true","stats":{"per-node-counters":"true"}}`))
		if err != nil {
			t.Fatalf("ParseSettings: %v", err)
		}
		out := generateToString(t, s)
		if !strings.Contains(statsegBlock(t, out), "  per-node-counters on\n") {
			t.Errorf("parsed per-node-counters true did not reach statseg:\n%s", out)
		}
	})
}

// TestNLRxBufferSizeSingleDeclaration verifies that the VPP netlink receive
// buffer size constant (67108864) is declared once in startupconf.go and
// drives GenerateStartupConf as well as VPP's sysctl floor and verifier.
//
// VALIDATES: AC-6 -- single declaration of nlRxBufferSize across non-test Go
// files in internal/component/vpp.
// PREVENTS: duplicating 67108864 in startupconf.go, sysctl_floor.go, or vpp.go
// where the values could drift apart.
func TestNLRxBufferSizeSingleDeclaration(t *testing.T) {
	if got := NLRxBufferSize(); got != 67108864 {
		t.Fatalf("NLRxBufferSize() = %d, want 67108864", got)
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}

	const targetLiteral = "67108864"
	fset := token.NewFileSet()
	var intMatches []string

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, perr := parser.ParseFile(fset, name, nil, 0)
		if perr != nil {
			t.Fatalf("parse %s: %v", name, perr)
		}

		// Track whether each integer literal sits directly inside `const nlRxBufferSize = ...`.
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			stack = append(stack, n)
			lit, ok := n.(*ast.BasicLit)
			if !ok {
				return true
			}
			pos := fset.Position(lit.Pos())
			if lit.Kind == token.STRING && strings.Contains(lit.Value, targetLiteral) {
				t.Errorf("%s:%d embeds %s in string literal %s; reference nlRxBufferSize instead",
					pos.Filename, pos.Line, targetLiteral, lit.Value)
				return true
			}
			if lit.Kind != token.INT || lit.Value != targetLiteral {
				return true
			}
			intMatches = append(intMatches, pos.Filename+":"+strconv.Itoa(pos.Line))
			if name != "startupconf.go" {
				t.Errorf("%s:%d duplicates literal %s; reference nlRxBufferSize from startupconf.go",
					pos.Filename, pos.Line, targetLiteral)
				return true
			}
			if !isNLRxBufferSizeValueSpec(stack) {
				t.Errorf("%s:%d uses literal %s outside const nlRxBufferSize declaration",
					pos.Filename, pos.Line, targetLiteral)
			}
			return true
		})
	}

	if len(intMatches) != 1 {
		t.Fatalf("found %d occurrences of %s in non-test files (%v), want exactly 1 in startupconf.go",
			len(intMatches), targetLiteral, intMatches)
	}

	out := generateToString(t, defaultTestSettings())
	wantLine := "nl-rx-buffer-size " + strconv.Itoa(NLRxBufferSize())
	if !strings.Contains(out, wantLine) {
		t.Errorf("GenerateStartupConf output missing %q:\n%s", wantLine, out)
	}
}

func isNLRxBufferSizeValueSpec(stack []ast.Node) bool {
	for _, n := range slices.Backward(stack) {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			continue
		}
		if len(spec.Names) == 1 && spec.Names[0].Name == "nlRxBufferSize" {
			return true
		}
		return false
	}
	return false
}

// TestVPPWriteStartupConfSkipsOverMaxQueues verifies VPPManager.writeStartupConf
// omits over-maximum num-rx-queues/num-tx-queues directives while preserving
// valid queue directives, leaving m.settings unmutated, and logging Warn under
// doctor-vpp-dpdk-queues-skipped.
//
// VALIDATES: AC-12, D-1 -- daemon startup skips over-max DPDK queues with Warn
// instead of failing boot.
// PREVENTS: lowered NIC queue limits breaking VPP startup.conf or boot.
func TestVPPWriteStartupConfSkipsOverMaxQueues(t *testing.T) {
	cpuRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(cpuRoot, "online"), []byte("0-3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpuRoot, "isolated"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(cpuRootEnv, cpuRoot)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	origProbe := probeDPDKQueueBounds
	probeDPDKQueueBounds = func(pci string) dpdkNICQueueProbe {
		switch pci {
		case "0000:03:00.0":
			return dpdkNICQueueProbe{
				state:  dpdkKernelDriver,
				driver: "ixgbe",
				netdev: "eth0",
				bounds: host.NICChannelBounds{MaxRx: 4, MaxTx: 4},
			}
		case "0000:04:00.0":
			return dpdkNICQueueProbe{
				state:  dpdkKernelDriver,
				driver: "ixgbe",
				netdev: "eth1",
				bounds: host.NICChannelBounds{MaxRx: 4, MaxTx: 2},
			}
		default:
			return dpdkNICQueueProbe{}
		}
	}
	t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

	var logBuf bytes.Buffer
	origLogger := logger()
	setVPPLogger(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setVPPLogger(origLogger) })

	confDir := t.TempDir()
	confPath := filepath.Join(confDir, "startup.conf")
	s := &VPPSettings{
		Enabled:   true,
		APISocket: "/run/vpp/api.sock",
		Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
		Stats:     StatsSettings{SegmentSize: "512M", SocketPath: "/run/vpp/stats.sock", PollInterval: 30},
		DPDK: DPDKSettings{
			Interfaces: []DPDKInterface{
				{PCIAddress: "0000:03:00.0", Name: "xe0", RxQueues: new(uint8(8)), TxQueues: new(uint8(2))},
				{PCIAddress: "0000:04:00.0", Name: "xe1", RxQueues: new(uint8(2)), TxQueues: new(uint8(6))},
			},
		},
	}
	mgr := NewVPPManager(s, confDir, "/usr/bin/vpp")
	if err := mgr.writeStartupConf(confPath); err != nil {
		t.Fatalf("writeStartupConf: %v", err)
	}

	if s.DPDK.Interfaces[0].RxQueues == nil || *s.DPDK.Interfaces[0].RxQueues != 8 {
		t.Fatalf("writeStartupConf mutated original RxQueues in place: %v", s.DPDK.Interfaces[0].RxQueues)
	}
	if s.DPDK.Interfaces[1].TxQueues == nil || *s.DPDK.Interfaces[1].TxQueues != 6 {
		t.Fatalf("writeStartupConf mutated original TxQueues in place: %v", s.DPDK.Interfaces[1].TxQueues)
	}

	raw, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("read startup.conf: %v", err)
	}
	out := string(raw)
	if strings.Contains(out, "num-rx-queues 8") {
		t.Errorf("startup.conf emitted over-max num-rx-queues 8:\n%s", out)
	}
	if !strings.Contains(out, "num-tx-queues 2") {
		t.Errorf("startup.conf missing valid num-tx-queues 2:\n%s", out)
	}
	if strings.Contains(out, "num-tx-queues 6") {
		t.Errorf("startup.conf emitted over-max num-tx-queues 6:\n%s", out)
	}
	if !strings.Contains(out, "num-rx-queues 2") {
		t.Errorf("startup.conf missing valid num-rx-queues 2:\n%s", out)
	}
	warnText := logBuf.String()
	for _, want := range []string{
		doctorVPPDPDKQueuesSkippedCode,
		"0000:03:00.0",
		"set vpp dpdk interface 0000:03:00.0 rx-queues 4",
		"0000:04:00.0",
		"set vpp dpdk interface 0000:04:00.0 tx-queues 2",
	} {
		if !strings.Contains(warnText, want) {
			t.Errorf("warn log %q missing %q", warnText, want)
		}
	}
}
