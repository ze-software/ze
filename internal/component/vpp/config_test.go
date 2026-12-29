package vpp

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/cpulist"
	"github.com/ze-software/ze/internal/core/opererr"
)

func TestParseSettings(t *testing.T) {
	// VALIDATES: AC-1 -- YANG config parsed into settings struct
	// PREVENTS: config parsing regression
	tests := []struct {
		name    string
		input   string
		check   func(*testing.T, *VPPSettings)
		wantErr bool
	}{
		{
			name:  "minimal enabled",
			input: `{"enabled":"true"}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if !s.Enabled {
					t.Error("expected enabled=true")
				}
				if s.APISocket != DefaultAPISocket {
					t.Errorf("api-socket default: got %q, want %q", s.APISocket, DefaultAPISocket)
				}
				if s.Memory.Buffers != 128000 {
					t.Errorf("buffers default: got %d", s.Memory.Buffers)
				}
				if s.Memory.HugepageSize != "2M" {
					t.Errorf("hugepage-size default: got %q", s.Memory.HugepageSize)
				}
				if !s.LCP.Enabled {
					t.Error("lcp.enabled default should be true")
				}
				if s.LCP.Netns != "" {
					t.Errorf("lcp.netns default: got %q, want empty", s.LCP.Netns)
				}
			},
		},
		{
			name:  "disabled",
			input: `{"enabled":"false"}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.Enabled {
					t.Error("expected enabled=false")
				}
			},
		},
		{
			name:  "custom api-socket",
			input: `{"enabled":"true","api-socket":"/tmp/vpp.sock"}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.APISocket != "/tmp/vpp.sock" {
					t.Errorf("api-socket: got %q", s.APISocket)
				}
			},
		},
		{
			name:  "cpu settings",
			input: `{"cpu":{"main-core":"0","workers":"3"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.CPU.MainCore == nil || *s.CPU.MainCore != 0 {
					t.Errorf("main-core: got %v", s.CPU.MainCore)
				}
				if s.CPU.Workers == nil || *s.CPU.Workers != 3 {
					t.Errorf("workers: got %v", s.CPU.Workers)
				}
			},
		},
		{
			name:  "cpu omitted leaves nil",
			input: `{}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.CPU.MainCore != nil {
					t.Error("main-core should be nil when omitted")
				}
				if s.CPU.Workers != nil {
					t.Error("workers should be nil when omitted")
				}
			},
		},
		{
			name:  "memory settings",
			input: `{"memory":{"main-heap":"1536M","hugepage-size":"1G","buffers":"256000"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.Memory.MainHeap != "1536M" {
					t.Errorf("main-heap: got %q", s.Memory.MainHeap)
				}
				if s.Memory.HugepageSize != "1G" {
					t.Errorf("hugepage-size: got %q", s.Memory.HugepageSize)
				}
				if s.Memory.Buffers != 256000 {
					t.Errorf("buffers: got %d", s.Memory.Buffers)
				}
			},
		},
		{
			name:    "invalid hugepage size",
			input:   `{"memory":{"hugepage-size":"4K"}}`,
			wantErr: true,
		},
		{
			name:  "dpdk interface",
			input: `{"dpdk":{"interface":{"0000:03:00.0":{"name":"xe0","rx-queues":"4","tx-queues":"4"}}}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if len(s.DPDK.Interfaces) != 1 {
					t.Fatalf("expected 1 interface, got %d", len(s.DPDK.Interfaces))
				}
				iface := s.DPDK.Interfaces[0]
				if iface.PCIAddress != "0000:03:00.0" {
					t.Errorf("pci: got %q", iface.PCIAddress)
				}
				if iface.Name != "xe0" {
					t.Errorf("name: got %q", iface.Name)
				}
				if iface.RxQueues == nil || *iface.RxQueues != 4 {
					t.Errorf("rx-queues: got %v", iface.RxQueues)
				}
				if iface.TxQueues == nil || *iface.TxQueues != 4 {
					t.Errorf("tx-queues: got %v", iface.TxQueues)
				}
			},
		},
		{
			name:  "dpdk interface without queues",
			input: `{"dpdk":{"interface":{"0000:05:00.1":{"name":"e1"}}}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if len(s.DPDK.Interfaces) != 1 {
					t.Fatalf("expected 1 interface, got %d", len(s.DPDK.Interfaces))
				}
				if s.DPDK.Interfaces[0].RxQueues != nil {
					t.Error("rx-queues should be nil when omitted")
				}
			},
		},
		{
			name:  "stats settings",
			input: `{"stats":{"segment-size":"1G","socket-path":"/tmp/stats.sock","poll-interval":"10"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.Stats.SegmentSize != "1G" {
					t.Errorf("segment-size: got %q", s.Stats.SegmentSize)
				}
				if s.Stats.SocketPath != "/tmp/stats.sock" {
					t.Errorf("socket-path: got %q", s.Stats.SocketPath)
				}
				if s.Stats.PollInterval != 10 {
					t.Errorf("poll-interval: got %d, want 10", s.Stats.PollInterval)
				}
			},
		},
		{
			name:  "stats poll-interval default",
			input: `{"stats":{}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.Stats.PollInterval != 30 {
					t.Errorf("default poll-interval: got %d, want 30", s.Stats.PollInterval)
				}
			},
		},
		{
			name:  "lcp disabled",
			input: `{"lcp":{"enabled":"false","sync":"false","auto-subint":"false","netns":"mgmt"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.LCP.Enabled {
					t.Error("lcp.enabled should be false")
				}
				if s.LCP.Sync {
					t.Error("lcp.sync should be false")
				}
				if s.LCP.AutoSubint {
					t.Error("lcp.auto-subint should be false")
				}
				if s.LCP.Netns != "mgmt" {
					t.Errorf("lcp.netns: got %q", s.LCP.Netns)
				}
			},
		},
		{
			name:    "invalid json",
			input:   `{broken`,
			wantErr: true,
		},
		{
			name:    "unknown top-level key rejected",
			input:   `{"enabled":"true","typo-key":"value"}`,
			wantErr: true,
		},
		{
			name:    "unknown cpu key rejected",
			input:   `{"cpu":{"main-core":"0","bogus":"1"}}`,
			wantErr: true,
		},
		{
			name:    "unknown lcp key rejected",
			input:   `{"lcp":{"enabled":"true","unknown":"yes"}}`,
			wantErr: true,
		},
		{
			name:    "poll-interval zero rejected",
			input:   `{"stats":{"poll-interval":"0"}}`,
			wantErr: true,
		},
		{
			name:    "poll-interval 3601 rejected",
			input:   `{"stats":{"poll-interval":"3601"}}`,
			wantErr: true,
		},
		{
			name:  "poll-interval last valid 3600",
			input: `{"stats":{"poll-interval":"3600"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.Stats.PollInterval != 3600 {
					t.Errorf("poll-interval: got %d, want 3600", s.Stats.PollInterval)
				}
			},
		},
		{
			name:  "poll-interval first valid 1",
			input: `{"stats":{"poll-interval":"1"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.Stats.PollInterval != 1 {
					t.Errorf("poll-interval: got %d, want 1", s.Stats.PollInterval)
				}
			},
		},
		{
			// VALIDATES: omitted recovery block receives DefaultRecoverySettings()
			// PREVENTS: zero-value recovery timers disabling liveness and recovery bounds
			name:  "recovery defaults when omitted",
			input: `{"enabled":"true"}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.Recovery != DefaultRecoverySettings() {
					t.Errorf("recovery = %+v, want %+v", s.Recovery, DefaultRecoverySettings())
				}
			},
		},
		{
			// VALIDATES: explicit vpp recovery settings parse through ParseSettings
			// PREVENTS: recovery leaves silently dropped or misparsed
			name:  "recovery explicit values",
			input: `{"enabled":"true","recovery":{"alive-time":"5","verify-time":"15","deadline":"90","long-read-time":"30","crash-loop":{"count":"4","window":"1200"}}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				want := RecoverySettings{
					AliveTime:    5,
					VerifyTime:   15,
					Deadline:     90,
					LongReadTime: 30,
					CrashLoop:    CrashLoopSettings{Count: 4, Window: 1200},
				}
				if s.Recovery != want {
					t.Errorf("recovery = %+v, want %+v", s.Recovery, want)
				}
			},
		},
		{
			name:    "unknown recovery key rejected",
			input:   `{"enabled":"true","recovery":{"typo":"10"}}`,
			wantErr: true,
		},
		{
			name:    "unknown recovery crash-loop key rejected",
			input:   `{"enabled":"true","recovery":{"crash-loop":{"typo":"3"}}}`,
			wantErr: true,
		},
	}

	runParseCases(t, tests)
}

// TestParseCPUPollSleepBounds verifies AC-6: cpu poll-sleep parses ms values into
// microseconds (0ms..100ms), rejects out-of-range, non-numeric, and non-ms
// values, and the key is added to the cpu whitelist without loosening it.
func TestParseCPUPollSleepBounds(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		check   func(*testing.T, *VPPSettings)
		wantErr bool
	}{
		{
			name:  "0ms -> 0 usec",
			input: `{"cpu":{"poll-sleep":"0ms"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.CPU.PollSleepMicroseconds == nil || *s.CPU.PollSleepMicroseconds != 0 {
					t.Errorf("poll-sleep: got %v usec, want 0", s.CPU.PollSleepMicroseconds)
				}
			},
		},
		{
			name:  "10ms -> 10000 usec",
			input: `{"cpu":{"poll-sleep":"10ms"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.CPU.PollSleepMicroseconds == nil || *s.CPU.PollSleepMicroseconds != 10000 {
					t.Errorf("poll-sleep: got %v usec, want 10000", s.CPU.PollSleepMicroseconds)
				}
			},
		},
		{
			name:  "100ms -> 100000 usec (last valid)",
			input: `{"cpu":{"poll-sleep":"100ms"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.CPU.PollSleepMicroseconds == nil || *s.CPU.PollSleepMicroseconds != 100000 {
					t.Errorf("poll-sleep: got %v usec, want 100000", s.CPU.PollSleepMicroseconds)
				}
			},
		},
		{
			name:  "unset leaves nil",
			input: `{"cpu":{"main-core":"0"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.CPU.PollSleepMicroseconds != nil {
					t.Errorf("poll-sleep should be nil when omitted, got %v", *s.CPU.PollSleepMicroseconds)
				}
			},
		},
		{
			name:    "101ms rejected (over 100ms)",
			input:   `{"cpu":{"poll-sleep":"101ms"}}`,
			wantErr: true,
		},
		{
			name:    "missing ms unit rejected",
			input:   `{"cpu":{"poll-sleep":"100"}}`,
			wantErr: true,
		},
		{
			name:    "wrong unit rejected",
			input:   `{"cpu":{"poll-sleep":"10ns"}}`,
			wantErr: true,
		},
		{
			name:    "non-numeric rejected",
			input:   `{"cpu":{"poll-sleep":"fastms"}}`,
			wantErr: true,
		},
		{
			name:    "unknown cpu key still rejected",
			input:   `{"cpu":{"poll-sleep":"1ms","typo":"2"}}`,
			wantErr: true,
		},
	}

	runParseCases(t, tests)
}

// runParseCases runs a ParseSettings table (shared by TestParseSettings and
// TestParseCPUPollSleepBounds).
func runParseCases(t *testing.T, tests []struct {
	name    string
	input   string
	check   func(*testing.T, *VPPSettings)
	wantErr bool
}) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := ParseSettings(json.RawMessage(tt.input))
			if tt.wantErr {
				if err == nil {
					t.Error("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.check != nil {
				tt.check(t, s)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	// VALIDATES: AC-10 -- invalid PCI address rejected
	// PREVENTS: bad config reaching VPP startup

	// validBase returns a fully valid VPPSettings for modification in test cases.
	validBase := func() VPPSettings {
		return VPPSettings{
			Enabled:   true,
			APISocket: DefaultAPISocket,
			Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
			Stats:     StatsSettings{SegmentSize: "512M", SocketPath: DefaultStatsSocket, PollInterval: 30},
			LCP:       LCPSettings{Enabled: true, Netns: "dataplane"},
			DPDK: DPDKSettings{
				Interfaces: []DPDKInterface{
					{PCIAddress: "0000:03:00.0", Name: "xe0"},
				},
			},
		}
	}

	tests := []struct {
		name    string
		modify  func(*VPPSettings)
		wantErr bool
	}{
		{
			name:   "disabled passes",
			modify: func(s *VPPSettings) { s.Enabled = false },
		},
		{
			name:   "valid enabled",
			modify: func(_ *VPPSettings) {},
		},
		{
			name:    "empty api-socket",
			modify:  func(s *VPPSettings) { s.APISocket = "" },
			wantErr: true,
		},
		{
			name:    "relative api-socket",
			modify:  func(s *VPPSettings) { s.APISocket = "relative/path.sock" },
			wantErr: true,
		},
		{
			name:    "api-socket path traversal",
			modify:  func(s *VPPSettings) { s.APISocket = "/run/../etc/passwd" },
			wantErr: true,
		},
		{
			name:    "zero buffers",
			modify:  func(s *VPPSettings) { s.Memory.Buffers = 0 },
			wantErr: true,
		},
		{
			name:    "invalid main-heap format",
			modify:  func(s *VPPSettings) { s.Memory.MainHeap = "not-a-size" },
			wantErr: true,
		},
		{
			name:    "invalid stats segment-size",
			modify:  func(s *VPPSettings) { s.Stats.SegmentSize = "; rm -rf /" },
			wantErr: true,
		},
		{
			name:    "invalid stats socket-path",
			modify:  func(s *VPPSettings) { s.Stats.SocketPath = "not-absolute" },
			wantErr: true,
		},
		{
			name:    "netns with path separator",
			modify:  func(s *VPPSettings) { s.LCP.Netns = "../escape" },
			wantErr: true,
		},
		{
			// An empty netns is the ONE value that leaves the LCP TAPs in the
			// namespace ze runs in (lcp_set_default_ns NULLs the global default,
			// third_party/vpp-linux-cp/src/lcp.c). This row asserted the
			// opposite until 2026-08-07, which made the validator refuse the
			// exact config `ze doctor` tells the operator to write.
			name:   "empty netns is accepted: it is the remedy doctor prints",
			modify: func(s *VPPSettings) { s.LCP.Netns = "" },
		},
		{
			name:    "invalid pci address",
			modify:  func(s *VPPSettings) { s.DPDK.Interfaces[0].PCIAddress = "not-a-pci-addr" },
			wantErr: true,
		},
		{
			name:    "missing interface name",
			modify:  func(s *VPPSettings) { s.DPDK.Interfaces[0].Name = "" },
			wantErr: true,
		},
		{
			name:   "lcp disabled skips netns validation",
			modify: func(s *VPPSettings) { s.LCP.Enabled = false; s.LCP.Netns = "" },
		},
		{
			name:    "interface name with spaces (injection)",
			modify:  func(s *VPPSettings) { s.DPDK.Interfaces[0].Name = "xe0 ; rm -rf /" },
			wantErr: true,
		},
		{
			name:    "interface name too long",
			modify:  func(s *VPPSettings) { s.DPDK.Interfaces[0].Name = "abcdefghijklmnop" },
			wantErr: true,
		},
		{
			name:   "interface name at max length (15 chars)",
			modify: func(s *VPPSettings) { s.DPDK.Interfaces[0].Name = "abcdefghijklmno" },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := validBase()
			tt.modify(&s)
			err := s.Validate()
			if tt.wantErr && err == nil {
				t.Error("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

// TestEmptyNetnsSurvivesParseAndValidate drives the operator's route end to end:
// they read `ze doctor`, write `netns ""`, and commit. ParseSettings must keep the
// empty string and Validate must accept it.
//
// A table row alone would not prove this. The seed lives in ParseSettings and the
// refusal lived in ValidateLCPNetns, so only the pair proves the config an operator
// can actually type reaches the daemon.
// VALIDATES: the remedy every doctor-vpp-lcp-netns surface names is expressible.
// PREVENTS: two guards contradicting each other -- doctor telling the operator to
// empty the leaf and config validation rejecting the result.
func TestEmptyNetnsSurvivesParseAndValidate(t *testing.T) {
	cfg, err := ParseSettings([]byte(`{"enabled":"true","lcp":{"enabled":"true","netns":""}}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cfg.LCP.Netns != "" {
		t.Errorf("netns = %q, want the empty string the operator wrote", cfg.LCP.Netns)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("an empty netns is the remedy ze doctor prints, and Validate refused it: %v", err)
	}

	// The omitted leaf means the same as the empty one: Ze names no namespace
	// to VPP, so the TAPs are in the namespace VPP runs in.
	omitted, err := ParseSettings([]byte(`{"enabled":"true","lcp":{"enabled":"true"}}`))
	if err != nil {
		t.Fatalf("parse omitted: %v", err)
	}
	if omitted.LCP.Netns != "" {
		t.Errorf("omitted netns = %q, want the empty default", omitted.LCP.Netns)
	}

	// A name the operator wrote is never replaced by the default.
	named, err := ParseSettings([]byte(`{"enabled":"true","lcp":{"enabled":"true","netns":"dataplane"}}`))
	if err != nil {
		t.Fatalf("parse named: %v", err)
	}
	if named.LCP.Netns != "dataplane" {
		t.Errorf("explicit netns = %q, want dataplane", named.LCP.Netns)
	}
}

// TestValidateNetnsRefusesWhatVPPCannotCarry drives the whole accepted set
// rather than one character, because the leaf reaches VPP through
// unformat(line_input, "netns %s", &ns) (third_party/vpp-linux-cp/src/lcp_cli.c)
// and VPP's unformat_string ends a %s at whitespace. A name with a space is
// TRUNCATED at the space, not refused, so ze accepts a config VPP then applies
// as a different namespace and LCP pair creation fails.
//
// VALIDATES: ze refuses a netns VPP cannot carry, instead of accepting one it
// will silently truncate.
// PREVENTS: the operator-visible failure of a config ze validated and VPP
// rejected at startup.
func TestValidateNetnsRefusesWhatVPPCannotCarry(t *testing.T) {
	accepted := []string{
		"",                       // the YANG default, and the remedy ze doctor prints
		"dataplane",              // the name IPng's deployment uses
		"ns-1_a.b",               // punctuation a namespace name may legitimately carry
		strings.Repeat("n", 255), // the last accepted length
	}
	for _, name := range accepted {
		if err := ValidateLCPNetns(name); err != nil {
			t.Errorf("ValidateLCPNetns(%q) = %v, want accepted", name, err)
		}
	}

	refused := []struct {
		name string
		why  string
	}{
		{"my ns", "a space truncates the name at VPP's unformat"},
		{"a\tb", "a tab truncates the same way"},
		{"a\nb", "a newline truncates the same way"},
		{"a\rb", "a carriage return truncates the same way"},
		{" lead", "leading whitespace is consumed before the name"},
		{"trail ", "trailing whitespace ends the name early"},
		{"a\x00b", "a NUL cannot appear in the /var/run/netns path"},
		{"a\x01b", "a control character makes an unusable filename"},
		{"a/b", "a path separator escapes /var/run/netns"},
		{`a\b`, "a backslash separator does the same"},
		{".", "it is the directory /var/run/netns itself, never a namespace"},
		{"..", "it is the parent directory, never a namespace"},
		{strings.Repeat("n", 256), "one past the accepted length"},
	}
	for _, tc := range refused {
		if err := ValidateLCPNetns(tc.name); err == nil {
			t.Errorf("ValidateLCPNetns(%q) accepted it, want refused: %s", tc.name, tc.why)
		}
	}
}

func TestValidatePCIAddress(t *testing.T) {
	// VALIDATES: AC-10 -- PCI address validation
	// PREVENTS: path traversal via malformed PCI address in sysfs writes
	tests := []struct {
		addr    string
		wantErr bool
	}{
		{"0000:03:00.0", false},
		{"0000:ff:1f.7", false},
		{"abcd:12:34.5", false},
		{"ABCD:12:34.5", false},
		// Invalid
		{"", true},
		{"03:00.0", true},                // missing domain
		{"0000:03:00", true},             // missing function
		{"0000:03:00.8", true},           // function > 7
		{"0000:03:00.0/../../etc", true}, // path traversal attempt
		{"not-a-pci-addr", true},
		{"0000:GG:00.0", true}, // non-hex
	}

	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			err := validatePCIAddress(tt.addr)
			if tt.wantErr && err == nil {
				t.Errorf("expected error for %q", tt.addr)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("unexpected error for %q: %v", tt.addr, err)
			}
		})
	}
}

// TestParseConfigSection locks the plugin-server wrapping contract that
// the fib-vpp-plugin-load .ci test surfaced. ExtractConfigSubtree in
// internal/component/plugin/server/startup.go wraps every subtree in
// its path structure, so the vpp plugin receives `{"vpp": {...}}` at
// runtime. Before the fix, OnConfigure called ParseSettings(s.Data)
// directly on the wrapped JSON, which rejected the outer "vpp" key as
// unknown, returned an error, left `settings` nil, and caused
// NewVPPManager to deref-panic in OnStarted. This test guards both the
// unwrap and the "inner parse failure wraps cleanly" behaviors.
//
// VALIDATES: live plugin OnConfigure path. spec-vpp-1-lifecycle wiring.
// PREVENTS:  regression to the pre-2026-04-17 state where live ze with
//
//	a vpp { ... } config crashed the plugin on startup.
func TestParseConfigSection(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string // substring; empty means expect success
		check   func(*testing.T, *VPPSettings)
	}{
		{
			name:  "wrapped minimal config",
			input: `{"vpp":{"enabled":"true"}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if !s.Enabled {
					t.Error("expected enabled=true after unwrap")
				}
				if s.APISocket != DefaultAPISocket {
					t.Errorf("api-socket default: got %q, want %q", s.APISocket, DefaultAPISocket)
				}
			},
		},
		{
			name:  "wrapped full config",
			input: `{"vpp":{"enabled":"true","api-socket":"/tmp/vpp.sock","cpu":{"main-core":"0","workers":"3"}}}`,
			check: func(t *testing.T, s *VPPSettings) {
				t.Helper()
				if s.APISocket != "/tmp/vpp.sock" {
					t.Errorf("api-socket: got %q", s.APISocket)
				}
				if s.CPU.MainCore == nil || *s.CPU.MainCore != 0 {
					t.Errorf("main-core: got %v", s.CPU.MainCore)
				}
			},
		},
		{
			name:    "missing vpp root",
			input:   `{"not-vpp":{}}`,
			wantErr: "missing 'vpp' root",
		},
		{
			name:    "malformed JSON",
			input:   `{not valid json`,
			wantErr: "parse wrapped config",
		},
		{
			name:    "inner parse failure propagates",
			input:   `{"vpp":{"memory":{"hugepage-size":"4K"}}}`,
			wantErr: "parse config",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseConfigSection(tt.input)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got == nil {
				t.Fatal("expected non-nil settings")
			}
			if tt.check != nil {
				tt.check(t, got)
			}
		})
	}
}

// (dead helpers removed; tests use strings.Contains directly)

// eightCoreHostWithIsolation is the host the CPU validation tests state: eight
// online CPUs, of which 2, 3 and 4 were isolated at boot.
func eightCoreHostWithIsolation() CPUInventory {
	return CPUInventory{
		Online:         []uint8{0, 1, 2, 3, 4, 5, 6, 7},
		Isolated:       []uint8{2, 3, 4},
		IsolationKnown: true,
	}
}

// TestCPUValidateOverlap proves AC-3: a core given to a worker and to the main
// thread is refused, because a busy-polling worker sharing the main thread's
// CPU starves the thread that answers the CLI and the API.
func TestCPUValidateOverlap(t *testing.T) {
	cpu := CPUSettings{MainCore: new(uint8(3)), WorkerCores: []uint8{2, 3, 4}}
	err := cpu.validateAgainst(eightCoreHostWithIsolation())
	if err == nil {
		t.Fatal("validate accepted main-core 3 inside worker-cores 2-4")
	}
	if !strings.Contains(err.Error(), "main-core") {
		t.Errorf("error = %q, want it to name the overlap with main-core", err)
	}
}

// TestCPUValidateInsufficientCores proves AC-2: a worker count larger than the
// isolated CPUs left after main-core is refused at verify, rather than
// producing a core list that names CPUs the operator did not reserve.
func TestCPUValidateInsufficientCores(t *testing.T) {
	inv := eightCoreHostWithIsolation()

	t.Run("more workers than isolated cores", func(t *testing.T) {
		cpu := CPUSettings{MainCore: new(uint8(0)), Workers: new(uint8(4))}
		err := cpu.validateAgainst(inv)
		if err == nil {
			t.Fatal("validate accepted 4 workers on a host with 3 isolated CPUs")
		}
		if !strings.Contains(err.Error(), "isolated 2-4") {
			t.Errorf("error = %q, want it to name the isolated set the operator has", err)
		}
	})

	t.Run("main-core takes one of the isolated cores", func(t *testing.T) {
		cpu := CPUSettings{MainCore: new(uint8(2)), Workers: new(uint8(3))}
		if err := cpu.validateAgainst(inv); err == nil {
			t.Fatal("validate accepted 3 workers when main-core holds one of the 3 isolated CPUs")
		}
	})

	t.Run("the last valid count is accepted", func(t *testing.T) {
		cpu := CPUSettings{MainCore: new(uint8(0)), Workers: new(uint8(3))}
		if err := cpu.validateAgainst(inv); err != nil {
			t.Fatalf("validate refused 3 workers on 3 isolated CPUs: %v", err)
		}
	})
}

// TestCPUValidateUnknownCore proves AC-4: a core the host does not hold online
// is refused, whether the operator named it as main-core or in worker-cores.
func TestCPUValidateUnknownCore(t *testing.T) {
	inv := eightCoreHostWithIsolation()

	t.Run("main-core off the host", func(t *testing.T) {
		cpu := CPUSettings{MainCore: new(uint8(9))}
		err := cpu.validateAgainst(inv)
		if err == nil {
			t.Fatal("validate accepted main-core 9 on an eight-CPU host")
		}
		if !strings.Contains(err.Error(), "online 0-7") {
			t.Errorf("error = %q, want it to name the CPUs the host has", err)
		}
	})

	t.Run("worker core off the host", func(t *testing.T) {
		cpu := CPUSettings{MainCore: new(uint8(0)), WorkerCores: []uint8{2, 200}}
		if err := cpu.validateAgainst(inv); err == nil {
			t.Fatal("validate accepted worker core 200 on an eight-CPU host")
		}
	})

	t.Run("the last core on the host is accepted", func(t *testing.T) {
		cpu := CPUSettings{MainCore: new(uint8(7))}
		if err := cpu.validateAgainst(inv); err != nil {
			t.Fatalf("validate refused main-core 7 on an eight-CPU host: %v", err)
		}
	})

	t.Run("a contiguous fallback that runs off the host is refused", func(t *testing.T) {
		// No isolation configured, so placement is the block after main-core.
		// Cores 8 and 9 do not exist, and the count must not be accepted only
		// because the host has enough CPUs somewhere else.
		noIsolation := CPUInventory{Online: []uint8{0, 1, 2, 3, 4, 5, 6, 7}, IsolationKnown: true}
		cpu := CPUSettings{MainCore: new(uint8(6)), Workers: new(uint8(3))}
		err := cpu.validateAgainst(noIsolation)
		if err == nil {
			t.Fatal("validate accepted workers on cores 7, 8 and 9 of an eight-CPU host")
		}
		if !strings.Contains(err.Error(), "core 8") {
			t.Errorf("error = %q, want it to name the first core off the host", err)
		}
	})
}

// TestParseCPUWorkerCores proves the worker-cores leaf reaches CPUSettings as a
// parsed, ascending core list rather than the operator's raw string.
func TestParseCPUWorkerCores(t *testing.T) {
	s, err := ParseSettings([]byte(`{"cpu":{"worker-cores":"7,2-3"}}`))
	if err != nil {
		t.Fatalf("ParseSettings: %v", err)
	}
	if got := cpulist.Format(s.CPU.WorkerCores); got != "2-3,7" {
		t.Errorf("worker-cores = %q, want %q", got, "2-3,7")
	}

	if _, err := ParseSettings([]byte(`{"cpu":{"worker-cores":"3-1"}}`)); err == nil {
		t.Error("ParseSettings accepted a core range that counts down")
	}
}

// TestParseStatsGroupsAndPerNodeCounters proves vpp stats groups, per-node-counters,
// and poll-interval parsing, defaults, canonical deduplication, and boundary refusals.
//
// VALIDATES: AC-1, AC-2, AC-5 -- default 6 groups when omitted (excluding workers),
// explicit groups replace defaults (both single-string and JSON array leaf-list forms),
// duplicates deduplicated in canonical order, unknown/empty groups refused,
// per-node-counters accepts bool and string forms, and poll-interval bounds 1..3600.
// PREVENTS: silent drop of single-member YANG leaf-list, unknown stat group accepted,
// or workers accidentally enabled by default.
func TestParseStatsGroupsAndPerNodeCounters(t *testing.T) {
	t.Run("omitted groups uses 6 defaults excluding workers", func(t *testing.T) {
		s, err := ParseSettings(json.RawMessage(`{"enabled":"true"}`))
		if err != nil {
			t.Fatalf("ParseSettings: %v", err)
		}
		if s.Stats.GroupsExplicit {
			t.Error("GroupsExplicit = true, want false when omitted")
		}
		if s.Stats.ExplicitStats {
			t.Error("ExplicitStats = true, want false when stats omitted")
		}
		want := []string{
			StatGroupInterfaces, StatGroupNodes, StatGroupSystem,
			StatGroupErrors, StatGroupBufferPools, StatGroupMemory,
		}
		if got := s.Stats.EffectiveGroups(); !slices.Equal(got, want) {
			t.Errorf("EffectiveGroups() = %v, want %v", got, want)
		}
		if s.Stats.HasGroup(StatGroupWorkers) {
			t.Error("HasGroup(workers) = true by default, want false")
		}
		if !s.Stats.HasGroup(StatGroupErrors) {
			t.Error("HasGroup(errors) = false by default, want true")
		}
		if s.Stats.PerNodeCounters {
			t.Error("PerNodeCounters = true by default, want false")
		}
	})

	t.Run("single string leaf-list replaces defaults", func(t *testing.T) {
		s, err := ParseSettings(json.RawMessage(`{"enabled":"true","stats":{"groups":"errors"}}`))
		if err != nil {
			t.Fatalf("ParseSettings: %v", err)
		}
		if !s.Stats.GroupsExplicit || !s.Stats.ExplicitStats {
			t.Fatalf("GroupsExplicit=%v ExplicitStats=%v, want both true", s.Stats.GroupsExplicit, s.Stats.ExplicitStats)
		}
		if got := s.Stats.EffectiveGroups(); !slices.Equal(got, []string{StatGroupErrors}) {
			t.Errorf("EffectiveGroups() = %v, want [errors]", got)
		}
		if s.Stats.HasGroup(StatGroupInterfaces) {
			t.Error("HasGroup(interfaces) = true when only errors selected")
		}
	})

	t.Run("array deduplicated in canonical order including all 7 groups", func(t *testing.T) {
		input := `{"enabled":"true","stats":{"groups":["workers","errors","interfaces","errors","memory","buffer-pools","system","nodes"]}}`
		s, err := ParseSettings(json.RawMessage(input))
		if err != nil {
			t.Fatalf("ParseSettings: %v", err)
		}
		want := canonicalStatGroups()
		if got := s.Stats.EffectiveGroups(); !slices.Equal(got, want) {
			t.Errorf("EffectiveGroups() = %v, want %v", got, want)
		}
		if !s.Stats.HasGroup(StatGroupWorkers) {
			t.Error("HasGroup(workers) = false when explicitly enabled")
		}
	})

	t.Run("per-node-counters string and bool coercion", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input string
			want  bool
		}{
			{"string true", `{"enabled":"true","stats":{"per-node-counters":"true"}}`, true},
			{"string false", `{"enabled":"true","stats":{"per-node-counters":"false"}}`, false},
			{"bool true", `{"enabled":"true","stats":{"per-node-counters":true}}`, true},
			{"bool false", `{"enabled":"true","stats":{"per-node-counters":false}}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s, err := ParseSettings(json.RawMessage(tc.input))
				if err != nil {
					t.Fatalf("ParseSettings: %v", err)
				}
				if s.Stats.PerNodeCounters != tc.want {
					t.Errorf("PerNodeCounters = %v, want %v", s.Stats.PerNodeCounters, tc.want)
				}
				if !s.Stats.ExplicitStats {
					t.Error("ExplicitStats = false, want true when per-node-counters is set")
				}
			})
		}
	})

	t.Run("invalid groups and per-node-counters refused", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input string
		}{
			{"empty array", `{"enabled":"true","stats":{"groups":[]}}`},
			{"empty string", `{"enabled":"true","stats":{"groups":""}}`},
			{"unknown group", `{"enabled":"true","stats":{"groups":["interfaces","bogus"]}}`},
			{"non-string element", `{"enabled":"true","stats":{"groups":["interfaces",42]}}`},
			{"invalid per-node-counters string", `{"enabled":"true","stats":{"per-node-counters":"yes"}}`},
			{"invalid per-node-counters number", `{"enabled":"true","stats":{"per-node-counters":1}}`},
			{"poll-interval zero", `{"enabled":"true","stats":{"poll-interval":"0"}}`},
			{"poll-interval 3601", `{"enabled":"true","stats":{"poll-interval":"3601"}}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := ParseSettings(json.RawMessage(tc.input)); err == nil {
					t.Errorf("ParseSettings(%s) succeeded, want error", tc.input)
				}
			})
		}
	})

	t.Run("poll-interval valid boundaries 1 and 3600", func(t *testing.T) {
		for _, tc := range []struct {
			input string
			want  uint16
		}{
			{`{"enabled":"true","stats":{"poll-interval":"1"}}`, 1},
			{`{"enabled":"true","stats":{"poll-interval":"3600"}}`, 3600},
		} {
			s, err := ParseSettings(json.RawMessage(tc.input))
			if err != nil {
				t.Fatalf("ParseSettings(%s): %v", tc.input, err)
			}
			if s.Stats.PollInterval != tc.want {
				t.Errorf("PollInterval = %d, want %d", s.Stats.PollInterval, tc.want)
			}
		}
	})
}

// TestValidateRefusesStatsWhenVPPDisabled proves AC-7: explicit vpp stats
// settings are refused with an *opererr.Error naming vpp and fixing with
// `set vpp enabled true` while vpp enabled is false or omitted.
//
// VALIDATES: AC-7 -- explicit stats leaves refused when !Enabled; bare
// `vpp { enabled false; }` stays accepted.
// PREVENTS: operators writing vpp stats config that silently does nothing.
func TestValidateRefusesStatsWhenVPPDisabled(t *testing.T) {
	refusedCases := []struct {
		name  string
		input string
	}{
		{"groups with enabled false", `{"enabled":"false","stats":{"groups":["errors"]}}`},
		{"groups with enabled omitted", `{"stats":{"groups":"interfaces"}}`},
		{"per-node-counters with enabled false", `{"enabled":"false","stats":{"per-node-counters":"true"}}`},
		{"per-node-counters false explicit with enabled false", `{"enabled":"false","stats":{"per-node-counters":"false"}}`},
		{"poll-interval with enabled false", `{"enabled":"false","stats":{"poll-interval":"15"}}`},
		{"segment-size with enabled false", `{"enabled":"false","stats":{"segment-size":"1G"}}`},
		{"socket-path with enabled false", `{"enabled":"false","stats":{"socket-path":"/run/vpp/custom.sock"}}`},
	}

	for _, tc := range refusedCases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ParseSettings(json.RawMessage(tc.input))
			if err != nil {
				t.Fatalf("ParseSettings: %v", err)
			}
			err = s.Validate()
			if err == nil {
				t.Fatalf("Validate() accepted %s, want AC-7 refusal", tc.input)
			}
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("Validate() error = %T (%v), want *opererr.Error", err, err)
			}
			if !strings.Contains(strings.ToLower(opErr.Problem()), componentVPP) {
				t.Errorf("Problem() = %q, want it to name vpp", opErr.Problem())
			}
			if opErr.Fix() != "set vpp enabled true" {
				t.Errorf("Fix() = %q, want %q", opErr.Fix(), "set vpp enabled true")
			}
			lines := strings.Split(strings.TrimSpace(err.Error()), "\n")
			if last := lines[len(lines)-1]; last != "fix: set vpp enabled true" {
				t.Errorf("last line = %q, want %q", last, "fix: set vpp enabled true")
			}
		})
	}

	for _, tc := range []struct {
		name  string
		input string
	}{
		{"bare enabled false", `{"enabled":"false"}`},
		{"empty vpp container", `{}`},
		{"enabled false with empty stats container", `{"enabled":"false","stats":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ParseSettings(json.RawMessage(tc.input))
			if err != nil {
				t.Fatalf("ParseSettings: %v", err)
			}
			if err := s.Validate(); err != nil {
				t.Errorf("Validate(%s) = %v, want nil", tc.input, err)
			}
		})
	}
}

func TestParsePollSleepMicroseconds(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		wantUsec uint32
		wantErr  bool
	}{
		{name: "0us", input: `{"cpu":{"poll-sleep":"0us"}}`, wantUsec: 0},
		{name: "500us", input: `{"cpu":{"poll-sleep":"500us"}}`, wantUsec: 500},
		{name: "100000us (last valid)", input: `{"cpu":{"poll-sleep":"100000us"}}`, wantUsec: 100000},
		{name: "100001us (over max)", input: `{"cpu":{"poll-sleep":"100001us"}}`, wantErr: true},
		{name: "negative us", input: `{"cpu":{"poll-sleep":"-1us"}}`, wantErr: true},
		{name: "5s invalid unit", input: `{"cpu":{"poll-sleep":"5s"}}`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ParseSettings(json.RawMessage(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s, got %+v", tc.input, s.CPU.PollSleepMicroseconds)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSettings(%s): %v", tc.input, err)
			}
			if s.CPU.PollSleepMicroseconds == nil || *s.CPU.PollSleepMicroseconds != tc.wantUsec {
				t.Fatalf("PollSleepMicroseconds = %v, want %d", s.CPU.PollSleepMicroseconds, tc.wantUsec)
			}
		})
	}

	s, err := ParseSettings(json.RawMessage(`{"enabled":"true","cpu":{"poll-sleep":"500us"}}`))
	if err != nil {
		t.Fatal(err)
	}
	out := generateToString(t, s)
	if !strings.Contains(out, "poll-sleep-usec 500\n") {
		t.Fatalf("expected poll-sleep-usec 500 in startup.conf:\n%s", out)
	}
}

// TestExternalLeafIsRefused verifies AC-2: both hierarchical and set parsers
// refuse `vpp external` (true or false) telling the operator Ze starts VPP
// itself and to delete the line rather than naming a replacement leaf.
//
// VALIDATES: AC-2 -- deleted external leaf refusal text and fix command.
// PREVENTS: external falling back to a closest-key guess or migration hint.
func TestExternalLeafIsRefused(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}
	const wantReason = "external is no longer a leaf of vpp: Ze starts VPP itself."
	const wantFix = "fix: Delete the external line from the vpp block, then run ze config validate <file>."

	for _, val := range []string{"true", "false"} {
		t.Run("hierarchical_"+val, func(t *testing.T) {
			cfg := "vpp {\n\tenabled true;\n\texternal " + val + ";\n}\n"
			_, err := config.NewParser(schema).Parse(cfg)
			if err == nil {
				t.Fatalf("NewParser accepted external %s", val)
			}
			msg := err.Error()
			if !strings.Contains(msg, wantReason) {
				t.Errorf("error %q missing %q", msg, wantReason)
			}
			if !strings.Contains(msg, wantFix) {
				t.Errorf("error %q missing %q", msg, wantFix)
			}
			if strings.Contains(msg, "did you mean") || strings.Contains(msg, "ze config migrate") {
				t.Errorf("error %q must not offer closest-key guess or migrate replacement", msg)
			}
		})
		t.Run("set_"+val, func(t *testing.T) {
			cfg := "set vpp enabled true\nset vpp external " + val + "\n"
			_, err := config.NewSetParser(schema).Parse(cfg)
			if err == nil {
				t.Fatalf("NewSetParser accepted external %s", val)
			}
			msg := err.Error()
			if !strings.Contains(msg, wantReason) {
				t.Errorf("error %q missing %q", msg, wantReason)
			}
			if !strings.Contains(msg, wantFix) {
				t.Errorf("error %q missing %q", msg, wantFix)
			}
			if strings.Contains(msg, "did you mean") || strings.Contains(msg, "ze config migrate") {
				t.Errorf("error %q must not offer closest-key guess or migrate replacement", msg)
			}
		})
	}
}

// TestRecoveryLimitsValidate verifies AC-3 and all boundary conditions on
// vpp.recovery leaves: individual range limits, long-read-time >= alive-time,
// and alive-time + verify-time < deadline.
//
// VALIDATES: AC-3 -- recovery timer ranges and cross-leaf constraints.
// PREVENTS: invalid recovery timers passing Validate or valid boundary values
// being rejected.
func TestRecoveryLimitsValidate(t *testing.T) {
	if err := DefaultRecoverySettings().Validate(); err != nil {
		t.Fatalf("DefaultRecoverySettings().Validate() = %v, want nil", err)
	}

	cases := []struct {
		name      string
		mutate    func(*RecoverySettings)
		wantErr   bool
		wantTerms []string
	}{
		{
			name:    "alive-time 1 refused",
			mutate:  func(r *RecoverySettings) { r.AliveTime = 1 },
			wantErr: true,
		},
		{
			name:   "alive-time 2 accepted",
			mutate: func(r *RecoverySettings) { r.AliveTime = 2 },
		},
		{
			name:   "alive-time 300 accepted with raised deadline",
			mutate: func(r *RecoverySettings) { r.AliveTime = 300; r.LongReadTime = 300; r.Deadline = 500 },
		},
		{
			name:    "alive-time 301 refused",
			mutate:  func(r *RecoverySettings) { r.AliveTime = 301; r.LongReadTime = 301; r.Deadline = 500 },
			wantErr: true,
		},
		{
			name:    "verify-time 0 refused",
			mutate:  func(r *RecoverySettings) { r.VerifyTime = 0 },
			wantErr: true,
		},
		{
			name:   "verify-time 1 accepted",
			mutate: func(r *RecoverySettings) { r.VerifyTime = 1 },
		},
		{
			name:   "verify-time 300 accepted with raised deadline",
			mutate: func(r *RecoverySettings) { r.VerifyTime = 300; r.Deadline = 500 },
		},
		{
			name:    "verify-time 301 refused",
			mutate:  func(r *RecoverySettings) { r.VerifyTime = 301; r.Deadline = 500 },
			wantErr: true,
		},
		{
			name:    "deadline 29 refused",
			mutate:  func(r *RecoverySettings) { r.AliveTime = 2; r.VerifyTime = 1; r.Deadline = 29 },
			wantErr: true,
		},
		{
			name:   "deadline 30 accepted",
			mutate: func(r *RecoverySettings) { r.AliveTime = 2; r.VerifyTime = 1; r.Deadline = 30 },
		},
		{
			name:   "deadline 3600 accepted",
			mutate: func(r *RecoverySettings) { r.Deadline = 3600 },
		},
		{
			name:    "deadline 3601 refused",
			mutate:  func(r *RecoverySettings) { r.Deadline = 3601 },
			wantErr: true,
		},
		{
			name:    "crash-loop count 1 refused",
			mutate:  func(r *RecoverySettings) { r.CrashLoop.Count = 1 },
			wantErr: true,
		},
		{
			name:   "crash-loop count 2 accepted",
			mutate: func(r *RecoverySettings) { r.CrashLoop.Count = 2 },
		},
		{
			name:   "crash-loop count 20 accepted",
			mutate: func(r *RecoverySettings) { r.CrashLoop.Count = 20 },
		},
		{
			name:    "crash-loop count 21 refused",
			mutate:  func(r *RecoverySettings) { r.CrashLoop.Count = 21 },
			wantErr: true,
		},
		{
			name:    "crash-loop window 59 refused",
			mutate:  func(r *RecoverySettings) { r.CrashLoop.Window = 59 },
			wantErr: true,
		},
		{
			name:   "crash-loop window 60 accepted",
			mutate: func(r *RecoverySettings) { r.CrashLoop.Window = 60 },
		},
		{
			name:   "crash-loop window 86400 accepted",
			mutate: func(r *RecoverySettings) { r.CrashLoop.Window = 86400 },
		},
		{
			name:    "crash-loop window 86401 refused",
			mutate:  func(r *RecoverySettings) { r.CrashLoop.Window = 86401 },
			wantErr: true,
		},
		{
			name:    "long-read-time 9 refused",
			mutate:  func(r *RecoverySettings) { r.AliveTime = 2; r.LongReadTime = 9 },
			wantErr: true,
		},
		{
			name:   "long-read-time 10 accepted",
			mutate: func(r *RecoverySettings) { r.AliveTime = 2; r.LongReadTime = 10 },
		},
		{
			name:   "long-read-time 3600 accepted",
			mutate: func(r *RecoverySettings) { r.LongReadTime = 3600 },
		},
		{
			name:    "long-read-time 3601 refused",
			mutate:  func(r *RecoverySettings) { r.LongReadTime = 3601 },
			wantErr: true,
		},
		{
			name:      "long-read-time below alive-time refused",
			mutate:    func(r *RecoverySettings) { r.AliveTime = 20; r.LongReadTime = 19 },
			wantErr:   true,
			wantTerms: []string{"long-read-time", "alive-time"},
		},
		{
			name:   "long-read-time equal to alive-time accepted",
			mutate: func(r *RecoverySettings) { r.AliveTime = 20; r.LongReadTime = 20 },
		},
		{
			name:      "alive-time + verify-time equal to deadline refused (AC-3)",
			mutate:    func(r *RecoverySettings) { r.AliveTime = 10; r.VerifyTime = 20; r.Deadline = 30 },
			wantErr:   true,
			wantTerms: []string{"alive-time", "verify-time", "deadline"},
		},
		{
			name:      "alive-time + verify-time above deadline refused (AC-3)",
			mutate:    func(r *RecoverySettings) { r.AliveTime = 11; r.VerifyTime = 20; r.Deadline = 30 },
			wantErr:   true,
			wantTerms: []string{"alive-time", "verify-time", "deadline"},
		},
		{
			name:   "alive-time + verify-time strictly below deadline accepted (AC-3)",
			mutate: func(r *RecoverySettings) { r.AliveTime = 10; r.VerifyTime = 19; r.Deadline = 30 },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := DefaultRecoverySettings()
			tc.mutate(&r)
			err := r.Validate()
			s := VPPSettings{
				Enabled:   true,
				APISocket: DefaultAPISocket,
				Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
				Stats:     StatsSettings{SegmentSize: "512M", SocketPath: DefaultStatsSocket, PollInterval: 30},
				Recovery:  r,
			}
			vErr := s.Validate()
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("RecoverySettings.Validate() = %v, want nil", err)
				}
				if vErr != nil {
					t.Fatalf("VPPSettings.Validate() = %v, want nil", vErr)
				}
				return
			}
			if err == nil || vErr == nil {
				t.Fatalf("expected errors from RecoverySettings.Validate (%v) and VPPSettings.Validate (%v)", err, vErr)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("error type = %T, want *opererr.Error", err)
			}
			for _, term := range tc.wantTerms {
				if !strings.Contains(err.Error(), term) {
					t.Errorf("error %q missing %q", err.Error(), term)
				}
			}
		})
	}

	for _, badJSON := range []string{
		`{"enabled":"true","recovery":{"alive-time":"1"}}`,
		`{"enabled":"true","recovery":{"verify-time":"0"}}`,
		`{"enabled":"true","recovery":{"deadline":"3601"}}`,
		`{"enabled":"true","recovery":{"long-read-time":"9"}}`,
		`{"enabled":"true","recovery":{"crash-loop":{"count":"1"}}}`,
		`{"enabled":"true","recovery":{"crash-loop":{"window":"59"}}}`,
	} {
		if _, err := ParseSettings(json.RawMessage(badJSON)); err == nil {
			t.Errorf("ParseSettings(%s) succeeded, want range refusal", badJSON)
		}
	}
}
