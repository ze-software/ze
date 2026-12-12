// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 Phase 2 Host command contract tests
// Related: show_host.go -- lazy structured `show host` handler
// Related: show_trend.go -- `show host trend` metadata
// Related: show_kernel_log.go -- `show system kernel-log` metadata and pipes

package cmd

import (
	"encoding/json"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

type spyHostDetector struct {
	mu    sync.Mutex
	calls map[string]int
}

func newSpyHostDetector() *spyHostDetector {
	return &spyHostDetector{calls: make(map[string]int)}
}

func (s *spyHostDetector) record(section string) {
	s.mu.Lock()
	s.calls[section]++
	s.mu.Unlock()
}

func (s *spyHostDetector) snapshot() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int, len(s.calls))
	maps.Copy(out, s.calls)
	return out
}

func (s *spyHostDetector) DetectHost() (*host.HostInfo, error) {
	s.record("host")
	return &host.HostInfo{Hostname: "edge-router-01", UptimeSeconds: 86400, Timezone: "UTC"}, nil
}

func (s *spyHostDetector) DetectPlatform() (*host.PlatformInfo, error) {
	s.record("platform")
	return &host.PlatformInfo{
		Type:                      host.PlatformPlainLinux,
		ReadOnlyRoot:              false,
		RebootAllowed:             true,
		PersistentStorageWritable: true,
		FDLimitSoftCurrent:        1024,
		FDLimitHardMax:            65536,
		FDLimitRaisable:           true,
	}, nil
}

func (s *spyHostDetector) DetectKernel() (*host.KernelInfo, error) {
	s.record("kernel")
	return &host.KernelInfo{
		Release:      "6.12.0-ze",
		Architecture: "amd64",
		Cmdline:      "console=ttyS0 hugepages=64",
		BootTimeUnix: 1700000000,
	}, nil
}

func (s *spyHostDetector) DetectCPU() (*host.CPUInfo, error) {
	s.record("cpu")
	return &host.CPUInfo{
		Vendor:        host.CPUVendorIntel,
		ModelName:     "Xeon Test CPU",
		LogicalCPUs:   8,
		PhysicalCores: 4,
		Hybrid:        false,
		ScalingDriver: host.ScalingDriverIntelPState,
	}, nil
}

func (s *spyHostDetector) DetectMemory() (*host.MemoryInfo, error) {
	s.record("memory")
	return &host.MemoryInfo{
		TotalBytes:        16 * 1024 * 1024 * 1024,
		AvailableBytes:    12 * 1024 * 1024 * 1024,
		HugepagesTotal:    64,
		HugepagesFree:     32,
		HugepageSizeBytes: 2 * 1024 * 1024,
		ECCPresent:        true,
	}, nil
}

func (s *spyHostDetector) DetectNICs() ([]host.NICInfo, error) {
	s.record("nics")
	return []host.NICInfo{
		{Name: "eth0", Driver: "igc", Transport: host.NICTransportPCI, LinkSpeedMbps: 2500, Carrier: true},
		{Name: "eth1", Driver: "igc", Transport: host.NICTransportPCI, LinkSpeedMbps: 0, Carrier: false},
	}, nil
}

func (s *spyHostDetector) DetectStorage() (*host.StorageInfo, error) {
	s.record("storage")
	return &host.StorageInfo{
		Devices: []host.StorageDevice{
			{Name: "nvme0n1", SizeBytes: 256 * 1024 * 1024 * 1024, Transport: "nvme", Rotational: false},
		},
	}, nil
}

func (s *spyHostDetector) DetectThermal() (*host.ThermalInfo, error) {
	s.record("thermal")
	return &host.ThermalInfo{
		Sensors: []host.SensorReading{{Name: "pkg0", TempMC: 42000}},
	}, nil
}

func (s *spyHostDetector) DetectDMI() (*host.DMIInfo, error) {
	s.record("dmi")
	return &host.DMIInfo{SystemVendor: "Ze Hardware", SystemProduct: "ZR-100"}, nil
}

func newShowHostTestDispatcher(t *testing.T) (*pluginserver.Dispatcher, *pluginserver.CommandContext) {
	t.Helper()
	d := pluginserver.NewDispatcher()
	require.NoError(t, d.Register(cmdShowHost, handleShowHost, "Hardware inventory for this box."))
	require.NoError(t, d.Register(cmdShowHostTrend, handleShowTrend, "Show host resources heading for exhaustion."))
	require.NoError(t, d.Register(cmdShowKernelLog, handleShowSystemKernelLog, "Show kernel log messages."))
	ctx := &pluginserver.CommandContext{
		Sender:               plugin.OperatorSender(),
		RendersResidualChain: true,
	}
	return d, ctx
}

func dispatchHostJSON(t *testing.T, d *pluginserver.Dispatcher, ctx *pluginserver.CommandContext, line string) []byte {
	t.Helper()
	resp, err := d.Dispatch(ctx, line)
	require.NoError(t, err, "dispatch %q failed", line)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusDone, resp.Status, "dispatch %q returned status=%s err=%s", line, resp.Status, resp.Error)
	if raw, ok := resp.Data.(plugin.RawJSON); ok {
		return []byte(raw)
	}
	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	return encoded
}

// VALIDATES: spec-cli-command-rationalization-families AC-2 -- bare `show host`,
// `| status`, `| summary`, and `| depth 1` invoke only the five fast overview
// detectors (host, platform, kernel, cpu, memory) and skip heavy hardware probes
// (nics, storage, thermal, dmi); `| depth 2` and `| recursive` collect all nine.
// PREVENTS: eager collection of slow NIC/SMART/hwmon/DMI probes on bare `show host`.
func TestShowHostLazyOverviewAndRecursive(t *testing.T) {
	d, ctx := newShowHostTestDispatcher(t)

	for _, line := range []string{
		"show host | json",
		"show host | depth 1 | json",
		"show host | status | json",
		"show host | summary | json",
	} {
		t.Run(line, func(t *testing.T) {
			spy := newSpyHostDetector()
			t.Cleanup(setShowHostDetectorForTest(spy))

			raw := dispatchHostJSON(t, d, ctx, line)
			calls := spy.snapshot()

			for _, fast := range []string{"host", "platform", "kernel", "cpu", "memory"} {
				assert.Equal(t, 1, calls[fast], "%s must call fast detector %q once", line, fast)
			}
			for _, heavy := range []string{"nics", "storage", "thermal", "dmi"} {
				assert.Equal(t, 0, calls[heavy], "%s must NOT call lazy detector %q", line, heavy)
			}

			var doc map[string]any
			require.NoError(t, json.Unmarshal(raw, &doc))
			assert.NotEmpty(t, doc)
		})
	}

	// Verify Gate 4 payload contract on bare `show host`.
	spy := newSpyHostDetector()
	t.Cleanup(setShowHostDetectorForTest(spy))
	bareRaw := dispatchHostJSON(t, d, ctx, "show host | json")
	commandtest.AssertCommandPayloadContract(t, cmdShowHost, bareRaw)

	for _, line := range []string{"show host | recursive | json", "show host | depth 2 | json"} {
		t.Run(line, func(t *testing.T) {
			spy := newSpyHostDetector()
			t.Cleanup(setShowHostDetectorForTest(spy))

			raw := dispatchHostJSON(t, d, ctx, line)
			calls := spy.snapshot()
			for _, sec := range host.TreeBranchNamesForTest() {
				assert.Equal(t, 1, calls[sec], "%s must collect section %q", line, sec)
			}

			var doc map[string]any
			require.NoError(t, json.Unmarshal(raw, &doc))
			for _, key := range []string{"host", "platform", "kernel", "cpu", "memory", "nics", "storage", "thermal", "dmi"} {
				assert.Contains(t, doc, key, "%s must include %q", line, key)
			}
		})
	}
}

// VALIDATES: spec-cli-command-rationalization-families AC-2 -- all eight short
// branch aliases (`| cpu`, `| nics`, `| memory`, `| storage`, `| thermal`,
// `| dmi`, `| kernel`, `| platform`) and `| get <branch>` invoke ONLY that
// single section's detector, return identical payloads, wrap `nics` in a named
// envelope, and compose with generic row operators (`| where`, `| count`).
// PREVENTS: collecting unrelated sections on branch pipes, alias/get drift, or
// bare JSON array responses on `| nics`.
func TestShowHostBranchAliasesAndGetAreSingleSectionLazy(t *testing.T) {
	d, ctx := newShowHostTestDispatcher(t)

	branches := []struct {
		name      string
		wantField string
	}{
		{"cpu", "logical-cpus"},
		{"nics", "nics"},
		{"memory", "hugepages-total"},
		{"storage", "devices"},
		{"thermal", "sensors"},
		{"dmi", "system-vendor"},
		{"kernel", "cmdline"},
		{"platform", "fd-limit-hard-max"},
	}

	for _, tc := range branches {
		t.Run(tc.name, func(t *testing.T) {
			spyAlias := newSpyHostDetector()
			restoreAlias := setShowHostDetectorForTest(spyAlias)
			aliasRaw := dispatchHostJSON(t, d, ctx, "show host | "+tc.name+" | json")
			restoreAlias()

			assert.Equal(t, map[string]int{tc.name: 1}, spyAlias.snapshot(),
				"show host | %s must call ONLY detector %q", tc.name, tc.name)

			spyGet := newSpyHostDetector()
			restoreGet := setShowHostDetectorForTest(spyGet)
			getRaw := dispatchHostJSON(t, d, ctx, "show host | get "+tc.name+" | json")
			restoreGet()

			assert.Equal(t, map[string]int{tc.name: 1}, spyGet.snapshot(),
				"show host | get %s must call ONLY detector %q", tc.name, tc.name)

			assert.JSONEq(t, string(aliasRaw), string(getRaw),
				"short alias | %s and | get %s must return identical JSON", tc.name, tc.name)

			var doc map[string]any
			require.NoError(t, json.Unmarshal(aliasRaw, &doc),
				"show host | %s must return a JSON object envelope, got %s", tc.name, string(aliasRaw))
			assert.Contains(t, doc, tc.wantField)
		})
	}

	t.Run("dotted get path calls only root detector", func(t *testing.T) {
		spy := newSpyHostDetector()
		t.Cleanup(setShowHostDetectorForTest(spy))

		raw := dispatchHostJSON(t, d, ctx, "show host | get host.hostname | json")
		assert.Equal(t, map[string]int{"host": 1}, spy.snapshot())
		assert.JSONEq(t, `"edge-router-01"`, string(raw))
	})

	t.Run("nics and storage compose with generic row pipes on ShapeDoc", func(t *testing.T) {
		spy := newSpyHostDetector()
		t.Cleanup(setShowHostDetectorForTest(spy))

		// Pipe chain validation must allow | where and | count after | nics / | storage
		// because branch aliases expand to | get <branch> (setting didGet=true).
		_, format, prepErr := command.ProcessPipesDefaultFormatResult("show host | nics | where carrier = true | json", "")
		require.Empty(t, prepErr)

		nicsRaw := dispatchHostJSON(t, d, ctx, "show host | nics | json")
		rendered, pipeErr := format(string(nicsRaw))
		require.Empty(t, pipeErr)
		var filtered map[string]any
		require.NoError(t, json.Unmarshal([]byte(rendered), &filtered))
		rows, ok := filtered["nics"].([]any)
		require.True(t, ok)
		require.Len(t, rows, 1)
		row0, ok := rows[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "eth0", row0["name"])

		_, countFmt, countPrepErr := command.ProcessPipesDefaultFormatResult("show host | storage | count", "")
		require.Empty(t, countPrepErr)
		storageRaw := dispatchHostJSON(t, d, ctx, "show host | storage | json")
		counted, countErr := countFmt(string(storageRaw))
		require.Empty(t, countErr)
		assert.JSONEq(t, `1`, counted)
	})
}

// VALIDATES: spec-cli-command-rationalization-families AC-2, AC-6 -- the
// retired `show host` section RPCs and `show system platform` are
// unregistered, and a word after `show host` that names no view of it is
// refused by the daemon dispatcher before any detector runs: the declared
// retired spellings `all` and `nic` with their pipe fix (AC-11), any other
// word with the generic leftover refusal and the bare command as its fix
// (AC-10). A word that names a view (`cpu`, `dmi`, ...) runs as that view
// (AC-9, Choice B): TestShowHostLoneViewWordRunsAsTheView.
// PREVENTS: hidden aliases or silent positional execution of retired paths.
func TestShowHostRetiredPathsAndRPCsRefused(t *testing.T) {
	retiredMethods := map[string]bool{
		"ze-host:show-cpu":            true,
		"ze-host:show-nic":            true,
		"ze-host:show-dmi":            true,
		"ze-host:show-memory":         true,
		"ze-host:show-thermal":        true,
		"ze-host:show-storage":        true,
		"ze-host:show-kernel":         true,
		"ze-host:show-platform":       true,
		"ze-cmd:show-system-platform": true,
	}
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		assert.False(t, retiredMethods[reg.WireMethod], "retired wire method %q must not be registered", reg.WireMethod)
	}

	d, ctx := newShowHostTestDispatcher(t)
	cases := []struct {
		input   string
		wantFix string
	}{
		{"show host all", "show host | recursive"},
		{"show host nic", "show host | nics"},
		// show host declares no default selector, so the fix of a word that
		// is none of its views is the command with its first view.
		{"show host bogus", "show host | cpu"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			spy := newSpyHostDetector()
			restore := setShowHostDetectorForTest(spy)
			resp, err := d.Dispatch(ctx, tc.input)
			restore()
			assert.Empty(t, spy.snapshot(), "%s must be refused before any detector runs", tc.input)
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)

			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr)
			assert.Equal(t, tc.wantFix, opErr.Fix())
			assert.Contains(t, resp.Error, "fix: "+tc.wantFix)
		})
	}
}

// VALIDATES: spec-cli-command-rationalization-families AC-9, Choice B -- the
// one word after `show host` that names one of its section views (`cpu`,
// `dmi`, `memory`, `thermal`, `storage`, `kernel`, `platform`) runs as that
// view through the daemon dispatcher: it answers Done, calls that section's
// detector alone, and answers the same JSON as the pipe form
// `show host | <word>`.
// PREVENTS: a view word refused with a pipe-form hint, read as an argument, or
// answered by a second implementation that drifts from the pipe form.
func TestShowHostLoneViewWordRunsAsTheView(t *testing.T) {
	d, ctx := newShowHostTestDispatcher(t)

	for _, view := range []string{"cpu", "dmi", "memory", "thermal", "storage", "kernel", "platform"} {
		t.Run(view, func(t *testing.T) {
			spyWord := newSpyHostDetector()
			restoreWord := setShowHostDetectorForTest(spyWord)
			wordRaw := dispatchHostJSON(t, d, ctx, "show host "+view)
			restoreWord()

			assert.Equal(t, map[string]int{view: 1}, spyWord.snapshot(),
				"show host %s must call ONLY detector %q", view, view)

			spyPipe := newSpyHostDetector()
			restorePipe := setShowHostDetectorForTest(spyPipe)
			pipeRaw := dispatchHostJSON(t, d, ctx, "show host | "+view)
			restorePipe()

			assert.JSONEq(t, string(pipeRaw), string(wordRaw),
				"show host %s must answer what show host | %s answers", view, view)
		})
	}
}

// VALIDATES: spec-cli-command-rationalization-families AC-2, AC-6, AC-8 --
// `show host`, `show host trend`, and `show system kernel-log` satisfy Gate 1
// metadata, Gate 3 pipe naming and alias checks, child-boundary isolation, and
// Gate 4 payload contracts.
// PREVENTS: metadata drift, pipe leakage from `show host` onto `show host trend`,
// or Gate 3 N1/N2 regressions.
func TestHostFamilyDisplayGatesAndMetadata(t *testing.T) {
	// Child boundary prevents `show host` pipes and aliases from leaking onto `show host trend`.
	trendShape, declared := command.ShapeForCommand(cmdShowHostTrend)
	require.True(t, declared)
	assert.Equal(t, command.ShapeTab, trendShape)
	assert.Empty(t, command.PipeFiltersForCommand(cmdShowHostTrend))
	assert.Empty(t, command.AliasesForCommand(cmdShowHostTrend))

	hostDeclared := command.DeclaredForCommand(cmdShowHost)
	trendDeclared := command.DeclaredForCommand(cmdShowHostTrend)
	klogDeclared := command.DeclaredForCommand(cmdShowKernelLog)

	metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{
		{
			Command:          cmdShowHost,
			PipeLayerReached: true,
			ShapeDeclared:    hostDeclared.ShapeDeclared,
			Shape:            hostDeclared.Shape,
			ColumnOrders:     len(hostDeclared.Columns),
		},
		{
			Command:          cmdShowHostTrend,
			PipeLayerReached: true,
			ShapeDeclared:    trendDeclared.ShapeDeclared,
			Shape:            trendDeclared.Shape,
			ColumnOrders:     len(trendDeclared.Columns),
		},
		{
			Command:          cmdShowKernelLog,
			PipeLayerReached: true,
			ShapeDeclared:    klogDeclared.ShapeDeclared,
			Shape:            klogDeclared.Shape,
			ColumnOrders:     len(klogDeclared.Columns),
		},
	})
	assert.Empty(t, metaFindings, "Gate 1 CheckDisplayMetadata findings: %+v", metaFindings)

	pipeFindings := grammar.CheckPipeNaming([]grammar.PipeNamingEntry{
		{Command: cmdShowHost, Operations: hostDeclared.Operations},
		{Command: cmdShowHostTrend, Operations: trendDeclared.Operations},
		{Command: cmdShowKernelLog, Operations: klogDeclared.Operations},
	})
	assert.Empty(t, pipeFindings, "Gate 3 CheckPipeNaming findings: %+v", pipeFindings)

	aliasFindings := grammar.CheckPipeAliasFields([]grammar.PipeAliasEntry{
		{Command: cmdShowHost, Aliases: hostDeclared.Aliases, ColumnOrders: hostDeclared.Columns},
		{Command: cmdShowHostTrend, Aliases: trendDeclared.Aliases, ColumnOrders: trendDeclared.Columns},
		{Command: cmdShowKernelLog, Aliases: klogDeclared.Aliases, ColumnOrders: klogDeclared.Columns},
	})
	assert.Empty(t, aliasFindings, "Gate 3 CheckPipeAliasFields findings: %+v", aliasFindings)

	// Gate 4 payload contract on representative `show host trend` and `show system kernel-log` payloads.
	trendPayload := []byte(`{"rules":[{"name":"kernel-memory","state":"active","level":536870912,"limit":1073741824,"unit":"bytes","growth":1048576,"exhaustion-seconds":3600,"observed-seconds":21600,"growth-window-seconds":3600,"warning":"growing","failure-source":"procfs","failure-cause":"none"}]}`)
	commandtest.AssertCommandPayloadContract(t, cmdShowHostTrend, trendPayload)

	klogPayload := []byte(`{"entries":[{"level":"warning","level-num":4,"sequence":1,"timestamp-us":1000,"message":"eth0 link up"}],"count":1}`)
	commandtest.AssertCommandPayloadContract(t, cmdShowKernelLog, klogPayload)

	// Verify `show system kernel-log` refuses retired positional args.
	d, ctx := newShowHostTestDispatcher(t)
	for _, tc := range []struct {
		line    string
		wantFix string
	}{
		// A retired `count <n>` is answered with the usage fix: `| first` is no
		// `| limit` key, so no typed placeholder binds the count and AC-11
		// never copies an unjudged word into a fix.
		{"show system kernel-log count 5", "show system kernel-log | first <n>"},
		{"show system kernel-log level warning", "show system kernel-log | limit level warning"},
	} {
		resp, err := d.Dispatch(ctx, tc.line)
		require.Error(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.True(t, strings.Contains(resp.Error, tc.wantFix), "refusal %q must mention %q", resp.Error, tc.wantFix)
	}
}
