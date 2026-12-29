// Design: docs/research/vpp-deployment-reference.md -- VPP startup.conf values and NIC driver matrix
// Detail: startupconf.go -- startup.conf generation from VPPSettings
// Detail: dpdk.go -- DPDK NIC driver binding using DPDKInterface
//
// Package vpp manages VPP's full process lifecycle as a self-contained system.
// The Manager type owns startup, health monitoring, crash recovery, and clean
// shutdown. See vpp.go for the lifecycle loop.

package vpp

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/cpulist"
	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errVppConfigSectionMissingVppRoot = errors.New("vpp: config section missing 'vpp' root")
	errVppMemoryBuffersMustBe0        = errors.New("vpp: memory buffers must be > 0")
)

// VPPSettings holds parsed VPP configuration from the YANG config tree.
type VPPSettings struct {
	Enabled        bool
	APISocket      string
	StartupCLIFile string // optional original file executed before managed readiness
	CPU            CPUSettings
	Memory         MemorySettings
	DPDK           DPDKSettings
	Stats          StatsSettings
	LCP            LCPSettings
	Plugins        PluginSettings
	Recovery       RecoverySettings
	PluginDir      string           // runtime bundle plugin directory set by managed startup (not parsed from YANG)
	startup        []startupFeature // validated declarations selected from the delivered candidate
}

// PluginSettings holds optional VPP plugin enablement toggles. startup.conf
// disables plugins by default (plugin default { disable }); each toggle here
// emits an explicit `plugin <name>.so { enable }`.
type PluginSettings struct {
	Wireguard bool
	LACP      bool
	DPDK      *bool // nil consumes the YANG enabled default
	AFPacket  *bool // nil consumes the YANG disabled default
}

// CPUSettings holds VPP CPU pinning settings.
type CPUSettings struct {
	MainCore *uint8 // nil = auto
	Workers  *uint8 // nil = auto
	// WorkerCores is the explicit CPU list the operator pinned the workers to,
	// ascending. Empty means the operator gave a Workers count instead, and
	// resolveWorkerCores draws that count from the host's isolated CPUs. The
	// two are mutually exclusive: validateCPU refuses a config that sets both,
	// because they are two answers to one question.
	WorkerCores []uint8
	// PollSleepMicroseconds is VPP's fixed sleep between main-loop polls
	// (emitted as unix { poll-sleep-usec N }). nil = unset (VPP default: no
	// sleep, busy-poll at 100% CPU). An explicit 0 is emitted (VPP treats 0 as
	// "do not sleep", matching the default, but the operator asked for it).
	PollSleepMicroseconds *uint32
}

// MemorySettings holds VPP memory and buffer settings.
type MemorySettings struct {
	MainHeap     string // e.g. "1G", "1536M"
	HugepageSize string // "2M", "1G", or explicit base-page "default"
	Buffers      uint32
}

// DPDKSettings holds DPDK NIC configuration.
type DPDKSettings struct {
	Interfaces []DPDKInterface
}

// DPDKInterface represents a single DPDK-managed NIC.
type DPDKInterface struct {
	PCIAddress string
	Name       string
	RxQueues   *uint8 // nil = VPP default
	TxQueues   *uint8 // nil = VPP default
}

// Canonical VPP stats-segment telemetry group names. This list is the single
// source of truth for config validation, default selection, poller iteration,
// and show vpp row ordering.
const (
	StatGroupInterfaces  = "interfaces"
	StatGroupNodes       = "nodes"
	StatGroupSystem      = "system"
	StatGroupErrors      = "errors"
	StatGroupBufferPools = "buffer-pools"
	StatGroupMemory      = "memory"
	StatGroupWorkers     = "workers"
)

var allStatGroups = []string{
	StatGroupInterfaces,
	StatGroupNodes,
	StatGroupSystem,
	StatGroupErrors,
	StatGroupBufferPools,
	StatGroupMemory,
	StatGroupWorkers,
}

var defaultStatGroups = []string{
	StatGroupInterfaces,
	StatGroupNodes,
	StatGroupSystem,
	StatGroupErrors,
	StatGroupBufferPools,
	StatGroupMemory,
}

// canonicalStatGroups returns all registered VPP stats-segment group names in
// canonical order.
func canonicalStatGroups() []string {
	return slices.Clone(allStatGroups)
}

// defaultEnabledStatGroups returns the six groups enabled when vpp stats groups
// is omitted (all groups except opt-in workers).
func defaultEnabledStatGroups() []string {
	return slices.Clone(defaultStatGroups)
}

// isKnownStatGroup reports whether name is a registered VPP stats-segment group.
func isKnownStatGroup(name string) bool {
	return slices.Contains(allStatGroups, name)
}

// normalizeStatGroups validates every requested group name and returns the
// deduplicated selection in canonical group order.
func normalizeStatGroups(members []string) ([]string, error) {
	if len(members) == 0 {
		return nil, fmt.Errorf("vpp stats groups: must specify at least one group (valid groups: %s)",
			strings.Join(allStatGroups, ", "))
	}
	selected := make(map[string]bool, len(members))
	for _, raw := range members {
		name := strings.TrimSpace(raw)
		if !isKnownStatGroup(name) {
			if correction := suggest.Correction(name, allStatGroups); correction != "" {
				return nil, fmt.Errorf("vpp stats groups: unknown group %q; did you mean %q?", name, correction)
			}
			return nil, fmt.Errorf("vpp stats groups: unknown group %q (valid groups: %s)",
				name, strings.Join(allStatGroups, ", "))
		}
		selected[name] = true
	}
	ordered := make([]string, 0, len(selected))
	for _, name := range allStatGroups {
		if selected[name] {
			ordered = append(ordered, name)
		}
	}
	return ordered, nil
}

// StatsSettings holds VPP stats segment settings.
type StatsSettings struct {
	SegmentSize     string
	SocketPath      string
	PollInterval    uint16   // seconds, 1-3600, default 30
	Groups          []string // explicit stat groups when GroupsExplicit is true
	GroupsExplicit  bool     // true when operator configured vpp stats groups
	PerNodeCounters bool     // true emits "per-node-counters on" in startup.conf statseg
	ExplicitStats   bool     // true when any explicit leaf under vpp stats was present
}

// EffectiveGroups returns the active stat-segment group names in canonical order:
// the explicit Groups slice when GroupsExplicit is true, or the six default
// groups when omitted.
func (s StatsSettings) EffectiveGroups() []string {
	if s.GroupsExplicit {
		return slices.Clone(s.Groups)
	}
	return defaultEnabledStatGroups()
}

// HasGroup reports whether name is enabled in the effective group selection.
func (s StatsSettings) HasGroup(name string) bool {
	if s.GroupsExplicit {
		return slices.Contains(s.Groups, name)
	}
	return slices.Contains(defaultStatGroups, name)
}

// LCPSettings holds Linux Control Plane plugin settings.
type LCPSettings struct {
	Enabled    bool
	Sync       bool
	AutoSubint bool
	Netns      string
}

// RecoverySettings holds VPP failure detection, recovery, and crash-loop thresholds.
type RecoverySettings struct {
	AliveTime    uint16            // seconds, 2..300, default 10
	VerifyTime   uint16            // seconds, 1..300, default 20
	Deadline     uint16            // seconds, 30..3600, default 120
	LongReadTime uint16            // seconds, 10..3600, default 60
	CrashLoop    CrashLoopSettings // crash-loop window and threshold
}

// CrashLoopSettings holds VPP restart budget limits within one sliding window.
type CrashLoopSettings struct {
	Count  uint8  // restarts, 2..20, default 3
	Window uint32 // seconds, 60..86400, default 600
}

// DefaultRecoverySettings returns the YANG-modeled defaults for vpp recovery.
func DefaultRecoverySettings() RecoverySettings {
	return RecoverySettings{
		AliveTime:    10,
		VerifyTime:   20,
		Deadline:     120,
		LongReadTime: 60,
		CrashLoop: CrashLoopSettings{
			Count:  3,
			Window: 600,
		},
	}
}

func validateRecoveryRange(leaf string, value, minVal, maxVal uint32) error {
	if value >= minVal && value <= maxVal {
		return nil
	}
	var problem textbuf.Buffer
	problem.Reset()
	problem.Str("vpp recovery ").Str(leaf).Str(" ").Uint32(value).
		Str(" is out of range (").Uint32(minVal).Str("..").Uint32(maxVal).Byte(')')
	var fix textbuf.Buffer
	fix.Reset()
	fix.Str("Set vpp recovery ").Str(leaf).Str(" between ").Uint32(minVal).
		Str(" and ").Uint32(maxVal).Str(" seconds.")
	if leaf == "crash-loop count" {
		fix.Reset()
		fix.Str("Set vpp recovery crash-loop count between ").Uint32(minVal).
			Str(" and ").Uint32(maxVal).Byte('.')
	}
	return opererr.New(
		problem.String(),
		"Recovery timers must stay within their modeled bounds.",
		fix.String(),
	)
}

// Validate checks the six range bounds and cross-field rules on RecoverySettings.
func (s RecoverySettings) Validate() error {
	if err := validateRecoveryRange("alive-time", uint32(s.AliveTime), 2, 300); err != nil {
		return err
	}
	if err := validateRecoveryRange("verify-time", uint32(s.VerifyTime), 1, 300); err != nil {
		return err
	}
	if err := validateRecoveryRange("deadline", uint32(s.Deadline), 30, 3600); err != nil {
		return err
	}
	if err := validateRecoveryRange("long-read-time", uint32(s.LongReadTime), 10, 3600); err != nil {
		return err
	}
	if err := validateRecoveryRange("crash-loop count", uint32(s.CrashLoop.Count), 2, 20); err != nil {
		return err
	}
	if err := validateRecoveryRange("crash-loop window", s.CrashLoop.Window, 60, 86400); err != nil {
		return err
	}
	if uint32(s.AliveTime)+uint32(s.VerifyTime) >= uint32(s.Deadline) {
		var problem textbuf.Buffer
		problem.Reset()
		problem.Str("vpp recovery alive-time (").Uint16(s.AliveTime).
			Str("s) + verify-time (").Uint16(s.VerifyTime).
			Str("s) must be strictly less than deadline (").Uint16(s.Deadline).Str("s)")
		return opererr.New(
			problem.String(),
			"Recovery cannot finish a liveness check and reconnect verification inside a deadline shorter than alive-time + verify-time.",
			"Raise vpp recovery deadline above alive-time + verify-time, or lower alive-time / verify-time.",
		)
	}
	if s.LongReadTime < s.AliveTime {
		var problem textbuf.Buffer
		problem.Reset()
		problem.Str("vpp recovery long-read-time (").Uint16(s.LongReadTime).
			Str("s) must be >= alive-time (").Uint16(s.AliveTime).Str("s)")
		return opererr.New(
			problem.String(),
			"long-read-time sets when a hung API call yields to the liveness window, so it cannot be shorter than alive-time.",
			"Raise vpp recovery long-read-time to at least alive-time, or lower alive-time.",
		)
	}
	return nil
}

// yangTrue is the string representation of boolean true in YANG config JSON.
const yangTrue = "true"

// memoryPageModeBase is the explicit YANG/native token selecting base pages.
const memoryPageModeBase = "default"

// pciAddressRE validates PCI bus addresses in DDDD:DD:DD.D format.
var pciAddressRE = regexp.MustCompile(`^[0-9a-fA-F]{4}:[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-7]$`)

// sizeRE validates VPP size values like "512M", "1G", "1536M".
var sizeRE = regexp.MustCompile(`^\d+[MmGg]$`)

// validateSize checks that a VPP size string matches the expected format.
func validateSize(field, value string) error {
	if !sizeRE.MatchString(value) {
		return fmt.Errorf("vpp %s: invalid size %q (expected e.g. 512M, 1G, 1536M)", field, value)
	}
	return nil
}

// validateSocketPath checks that a path looks like a Unix socket path.
func validateSocketPath(field, path string) error {
	if path == "" {
		return fmt.Errorf("vpp %s: must not be empty", field)
	}
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("vpp %s: must be absolute path, got %q", field, path)
	}
	if strings.Contains(path, "..") {
		return fmt.Errorf("vpp %s: must not contain '..', got %q", field, path)
	}
	if len(path) > 108 {
		return fmt.Errorf("vpp %s: path too long (%d > 108 chars, Unix socket limit)", field, len(path))
	}
	return nil
}

// LCPNetnsDefault is what an omitted vpp.lcp.netns means: Ze names no namespace
// to VPP. It MUST equal the default of the YANG leaf, which
// TestLCPNetnsDefaultsAgree (internal/plugins/iface/vpp) compares.
const LCPNetnsDefault = ""

// ValidateLCPNetns checks a network namespace name, one the operator configured
// or one VPP reports. A reported name MUST pass it before a path is built from it.
//
// An EMPTY name is VALID and is the default: Ze then names no namespace, and VPP
// creates the LCP TAPs in its own, unless something else gave VPP a default.
// Every other value is a namespace NAME under /var/run/netns/, and ze's BGP
// listener binds there only when ze itself runs in that namespace.
//
// The accepted set is what VPP can carry through, decided once rather than as a
// special case per character. lcp_cli.c parses the leaf with
// unformat(line_input, "netns %s", &ns), and VPP's unformat_string ends a %s at
// a space, tab, newline or carriage return unless the input is brace-delimited,
// which this call site does not use. A name with a space is therefore TRUNCATED
// at the space rather than refused: `netns my ns` reaches VPP as `my`, and
// lcp.c then builds /var/run/netns/my, which does not exist, so LCP pair
// creation fails at apply on a config ze accepted. Every other non-printable
// character reaches the same path as an unusable filename.
func ValidateLCPNetns(name string) error {
	if strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("vpp lcp: netns must not contain path separators, got %q", name)
	}
	// Both are directories in every directory, never a namespace.
	switch name {
	case ".", "..":
		return fmt.Errorf("vpp lcp: netns must be the name of a namespace under /var/run/netns/, got %q", name)
	}
	for _, r := range name {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return fmt.Errorf("vpp lcp: netns must be printable with no spaces, got %q", name)
		}
	}
	if len(name) > 255 {
		return fmt.Errorf("vpp lcp: netns too long (%d > 255 chars)", len(name))
	}
	return nil
}

func validateIfaceName(name string) error {
	return naming.ValidateNodeName("vpp interface", name, 15)
}

// unknownKeys returns an error if raw contains any key not in known.
func unknownKeys(context string, raw map[string]json.RawMessage, known []string) error {
	set := make(map[string]bool, len(known))
	for _, k := range known {
		set[k] = true
	}
	for k := range raw {
		if !set[k] {
			if correction := suggest.Correction(k, known); correction != "" {
				return fmt.Errorf("vpp %s: unknown key %q; did you mean %q?", context, k, correction)
			}
			return fmt.Errorf("vpp %s: unknown key %q (valid keys: %s)", context, k, strings.Join(known, ", "))
		}
	}
	return nil
}

// validatePCIAddress checks that addr matches the PCI bus address format.
func validatePCIAddress(addr string) error {
	if !pciAddressRE.MatchString(addr) {
		return fmt.Errorf("invalid PCI address %q: expected DDDD:DD:DD.D format (e.g. 0000:03:00.0)", addr)
	}
	return nil
}

// ParseConfigSection parses a wrapped VPP config section delivered by the
// plugin-server `ExtractConfigSubtree` helper. That helper wraps every
// subtree in its path structure, so a section for the "vpp" root arrives
// as `{"vpp": {...}}` rather than the bare `{...}` that ParseSettings
// operates on. This function unwraps the "vpp" root and delegates to
// ParseSettings.
//
// Use this from plugin OnConfigure callbacks. Use ParseSettings directly
// from tests or callers that already hold the inner subtree.
func ParseConfigSection(data string) (*VPPSettings, error) {
	var wrapped map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &wrapped); err != nil {
		return nil, fmt.Errorf("vpp: parse wrapped config: %w", err)
	}
	inner, ok := wrapped[componentVPP]
	if !ok {
		return nil, errVppConfigSectionMissingVppRoot
	}
	parsed, err := ParseSettings(inner)
	if err != nil {
		return nil, fmt.Errorf("vpp: parse config: %w", err)
	}
	return parsed, nil
}

// ParseSettings extracts VPP configuration from a YANG config JSON section.
// The section is the "vpp" subtree from the config tree.
func ParseSettings(section json.RawMessage) (*VPPSettings, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(section, &raw); err != nil {
		return nil, fmt.Errorf("vpp config: %w", err)
	}

	if err := unknownKeys("config", raw, []string{
		"enabled", "api-socket", "startup-cli-file", "cpu", "memory", "dpdk", "stats", "lcp", "plugins", "recovery",
	}); err != nil {
		return nil, err
	}

	cfg := &VPPSettings{
		APISocket: DefaultAPISocket,
		Memory: MemorySettings{
			MainHeap:     "1G",
			HugepageSize: "2M",
			Buffers:      128000,
		},
		Stats: StatsSettings{
			SegmentSize:  "512M",
			SocketPath:   DefaultStatsSocket,
			PollInterval: 30,
		},
		LCP: LCPSettings{
			Enabled:    true,
			Sync:       true,
			AutoSubint: true,
			Netns:      LCPNetnsDefault,
		},
		Recovery: DefaultRecoverySettings(),
	}

	if v, ok := raw["enabled"]; ok {
		cfg.Enabled = strings.Trim(string(v), `"`) == yangTrue
	}
	if v, ok := raw["api-socket"]; ok {
		cfg.APISocket = strings.Trim(string(v), `"`)
	}
	if v, ok := raw["startup-cli-file"]; ok {
		path, err := parseStartupCLIFile(v)
		if err != nil {
			return nil, err
		}
		cfg.StartupCLIFile = path
	}
	if v, ok := raw["cpu"]; ok {
		if err := parseCPU(v, &cfg.CPU); err != nil {
			return nil, err
		}
	}
	if v, ok := raw["memory"]; ok {
		if err := parseMemory(v, &cfg.Memory); err != nil {
			return nil, err
		}
	}
	if v, ok := raw["dpdk"]; ok {
		if err := parseDPDK(v, &cfg.DPDK); err != nil {
			return nil, err
		}
	}
	if v, ok := raw["stats"]; ok {
		if err := parseStats(v, &cfg.Stats); err != nil {
			return nil, err
		}
	}
	if v, ok := raw["lcp"]; ok {
		if err := parseLCP(v, &cfg.LCP); err != nil {
			return nil, err
		}
	}
	if v, ok := raw["plugins"]; ok {
		if err := parsePlugins(v, &cfg.Plugins); err != nil {
			return nil, err
		}
	}
	if v, ok := raw["recovery"]; ok {
		if err := parseRecovery(v, &cfg.Recovery); err != nil {
			return nil, err
		}
	}

	return cfg, nil
}

func parsePlugins(data json.RawMessage, plugins *PluginSettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp plugins: %w", err)
	}
	if err := unknownKeys("plugins", raw, []string{"wireguard", "lacp", "dpdk", "af-packet"}); err != nil {
		return err
	}
	if v, ok := raw["wireguard"]; ok {
		plugins.Wireguard = strings.Trim(string(v), `"`) == yangTrue
	}
	if v, ok := raw["lacp"]; ok {
		plugins.LACP = strings.Trim(string(v), `"`) == yangTrue
	}
	if v, ok := raw["dpdk"]; ok {
		selected, err := parseStartupPluginChoice("dpdk", v)
		if err != nil {
			return err
		}
		plugins.DPDK = selected
	}
	if v, ok := raw["af-packet"]; ok {
		selected, err := parseStartupPluginChoice("af-packet", v)
		if err != nil {
			return err
		}
		plugins.AFPacket = selected
	}
	return nil
}

// Validate checks the settings for semantic errors beyond YANG schema validation.
func (s *VPPSettings) Validate() error {
	if !s.Enabled {
		if s.Stats.ExplicitStats {
			return opererr.New(
				"vpp stats telemetry settings require VPP to be enabled",
				"Explicit vpp stats settings cannot take effect while vpp enabled is false.",
				"set vpp enabled true",
			)
		}
		return nil
	}

	if _, _, err := s.managedStartupPlugins(); err != nil {
		return err
	}
	if err := validateStartupPageMode(s.Memory.HugepageSize); err != nil {
		return err
	}
	if err := validateStartupCLIPath(s.StartupCLIFile); err != nil {
		return err
	}
	if err := validateSocketPath("api-socket", s.APISocket); err != nil {
		return err
	}

	if err := validateSize("memory main-heap", s.Memory.MainHeap); err != nil {
		return err
	}
	if s.Memory.Buffers == 0 {
		return errVppMemoryBuffersMustBe0
	}

	if err := validateSize("stats segment-size", s.Stats.SegmentSize); err != nil {
		return err
	}
	if err := validateSocketPath("stats socket-path", s.Stats.SocketPath); err != nil {
		return err
	}
	if s.Stats.GroupsExplicit {
		if _, err := normalizeStatGroups(s.Stats.Groups); err != nil {
			return err
		}
	}

	if err := s.CPU.validate(); err != nil {
		return err
	}
	if s.Recovery != (RecoverySettings{}) {
		if err := s.Recovery.Validate(); err != nil {
			return err
		}
	}

	if s.LCP.Enabled {
		if err := ValidateLCPNetns(s.LCP.Netns); err != nil {
			return err
		}
	}

	for i, iface := range s.DPDK.Interfaces {
		if err := validatePCIAddress(iface.PCIAddress); err != nil {
			return fmt.Errorf("vpp: dpdk interface %d: %w", i, err)
		}
		if err := validateIfaceName(iface.Name); err != nil {
			return fmt.Errorf("vpp: dpdk interface %d (%s): %w", i, iface.PCIAddress, err)
		}
	}

	return nil
}

func parseCPU(data json.RawMessage, cpu *CPUSettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp cpu: %w", err)
	}
	if err := unknownKeys("cpu", raw, []string{"main-core", "workers", "worker-cores", "poll-sleep"}); err != nil {
		return err
	}
	if v, ok := raw["main-core"]; ok {
		n, err := parseUint8(v)
		if err != nil {
			return fmt.Errorf("vpp cpu main-core: %w", err)
		}
		cpu.MainCore = &n
	}
	if v, ok := raw["workers"]; ok {
		n, err := parseUint8(v)
		if err != nil {
			return fmt.Errorf("vpp cpu workers: %w", err)
		}
		cpu.Workers = &n
	}
	if v, ok := raw["worker-cores"]; ok {
		cores, err := cpulist.Parse(strings.Trim(string(v), `"`))
		if err != nil {
			return fmt.Errorf("vpp cpu worker-cores: %w", err)
		}
		cpu.WorkerCores = cores
	}
	if v, ok := raw["poll-sleep"]; ok {
		usec, err := parsePollSleep(strings.Trim(string(v), `"`))
		if err != nil {
			return fmt.Errorf("vpp cpu poll-sleep: %w", err)
		}
		cpu.PollSleepMicroseconds = &usec
	}
	return nil
}

// parsePollSleep parses a whole-millisecond ("10ms") or whole-microsecond
// ("500us") poll-sleep value into microseconds for the VPP
// unix { poll-sleep-usec } directive. Range 0us..100000us (0ms..100ms).
func parsePollSleep(s string) (uint32, error) {
	trimmed := strings.ToLower(strings.TrimSpace(s))
	if num, ok := strings.CutSuffix(trimmed, "us"); ok {
		us, err := strconv.ParseUint(strings.TrimSpace(num), 10, 32)
		if err != nil {
			return 0, fmt.Errorf("not a microsecond number: %q", s)
		}
		if us > 100000 {
			return 0, fmt.Errorf("must be 0us..100000us, got %q", s)
		}
		return uint32(us), nil
	}
	num, ok := strings.CutSuffix(trimmed, "ms")
	if !ok {
		return 0, fmt.Errorf("must be a whole-millisecond or whole-microsecond value like 10ms or 500us, got %q", s)
	}
	ms, err := strconv.ParseUint(strings.TrimSpace(num), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("not a millisecond number: %q", s)
	}
	if ms > 100 {
		return 0, fmt.Errorf("must be 0ms..100ms, got %q", s)
	}
	return uint32(ms) * 1000, nil
}

func parseMemory(data json.RawMessage, mem *MemorySettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp memory: %w", err)
	}
	if err := unknownKeys("memory", raw, []string{"main-heap", "hugepage-size", "buffers"}); err != nil {
		return err
	}
	if v, ok := raw["main-heap"]; ok {
		mem.MainHeap = strings.Trim(string(v), `"`)
	}
	if v, ok := raw["hugepage-size"]; ok {
		s := strings.Trim(string(v), `"`)
		// Delivered configuration is open input; unknown spellings are refused.
		switch s {
		case "2M", "1G", memoryPageModeBase:
		default:
			return fmt.Errorf("vpp memory hugepage-size: must be 2M, 1G or default, got %q", s)
		}
		mem.HugepageSize = s
	}
	if v, ok := raw["buffers"]; ok {
		n, err := parseUint32(v)
		if err != nil {
			return fmt.Errorf("vpp memory buffers: %w", err)
		}
		mem.Buffers = n
	}
	return nil
}

func parseDPDK(data json.RawMessage, dpdk *DPDKSettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp dpdk: %w", err)
	}
	ifaceData, ok := raw["interface"]
	if !ok {
		return nil
	}

	// YANG list is a JSON object keyed by the list key (pci-address).
	var ifaceMap map[string]json.RawMessage
	if err := json.Unmarshal(ifaceData, &ifaceMap); err != nil {
		return fmt.Errorf("vpp dpdk interface: %w", err)
	}
	// Sort PCI addresses for deterministic interface ordering in startup.conf.
	pciAddrs := make([]string, 0, len(ifaceMap))
	for pci := range ifaceMap {
		pciAddrs = append(pciAddrs, pci)
	}
	slices.Sort(pciAddrs)
	for _, pci := range pciAddrs {
		entry := ifaceMap[pci]
		iface := DPDKInterface{PCIAddress: pci}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(entry, &fields); err != nil {
			return fmt.Errorf("vpp dpdk interface %s: %w", pci, err)
		}
		if v, ok := fields["name"]; ok {
			iface.Name = strings.Trim(string(v), `"`)
		}
		if v, ok := fields["rx-queues"]; ok {
			n, err := parseUint8(v)
			if err != nil {
				return fmt.Errorf("vpp dpdk interface %s rx-queues: %w", pci, err)
			}
			iface.RxQueues = &n
		}
		if v, ok := fields["tx-queues"]; ok {
			n, err := parseUint8(v)
			if err != nil {
				return fmt.Errorf("vpp dpdk interface %s tx-queues: %w", pci, err)
			}
			iface.TxQueues = &n
		}
		dpdk.Interfaces = append(dpdk.Interfaces, iface)
	}
	return nil
}

func parseStats(data json.RawMessage, stats *StatsSettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp stats: %w", err)
	}
	if err := unknownKeys("stats", raw, []string{
		"segment-size", "socket-path", "poll-interval", "groups", "per-node-counters",
	}); err != nil {
		return err
	}
	if v, ok := raw["segment-size"]; ok {
		stats.SegmentSize = strings.Trim(string(v), `"`)
		stats.ExplicitStats = true
	}
	if v, ok := raw["socket-path"]; ok {
		stats.SocketPath = strings.Trim(string(v), `"`)
		stats.ExplicitStats = true
	}
	if v, ok := raw["poll-interval"]; ok {
		n, err := parseUint16(v)
		if err != nil {
			return fmt.Errorf("vpp stats poll-interval: %w", err)
		}
		if n < 1 || n > 3600 {
			return fmt.Errorf("vpp stats poll-interval: must be 1..3600, got %d", n)
		}
		stats.PollInterval = n
		stats.ExplicitStats = true
	}
	if v, ok := raw["groups"]; ok {
		groups, err := parseStatsGroups(v)
		if err != nil {
			return err
		}
		stats.Groups = groups
		stats.GroupsExplicit = true
		stats.ExplicitStats = true
	}
	if v, ok := raw["per-node-counters"]; ok {
		enabled, err := parseStatsBool("vpp stats per-node-counters", v)
		if err != nil {
			return err
		}
		stats.PerNodeCounters = enabled
		stats.ExplicitStats = true
	}
	return nil
}

func parseStatsGroups(data json.RawMessage) ([]string, error) {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, fmt.Errorf("vpp stats groups: %w", err)
	}
	if arr, ok := decoded.([]any); ok {
		for _, item := range arr {
			if _, isStr := item.(string); !isStr {
				return nil, fmt.Errorf("vpp stats groups: group name must be a string, got %T", item)
			}
		}
	}
	members := configvalue.LeafList(decoded)
	return normalizeStatGroups(members)
}

func parseStatsBool(field string, data json.RawMessage) (bool, error) {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return false, fmt.Errorf("%s: %w", field, err)
	}
	switch v := decoded.(type) {
	case bool:
		return v, nil
	case string:
		switch v {
		case yangTrue:
			return true, nil
		case "false":
			return false, nil
		default:
			return false, fmt.Errorf("%s: expected true or false, got %q", field, v)
		}
	default:
		return false, fmt.Errorf("%s: expected true or false, got %s", field, strings.TrimSpace(string(data)))
	}
}

func parseLCP(data json.RawMessage, lcp *LCPSettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp lcp: %w", err)
	}
	if err := unknownKeys("lcp", raw, []string{"enabled", "sync", "auto-subint", "netns"}); err != nil {
		return err
	}
	if v, ok := raw["enabled"]; ok {
		lcp.Enabled = strings.Trim(string(v), `"`) == yangTrue
	}
	if v, ok := raw["sync"]; ok {
		lcp.Sync = strings.Trim(string(v), `"`) == yangTrue
	}
	if v, ok := raw["auto-subint"]; ok {
		lcp.AutoSubint = strings.Trim(string(v), `"`) == yangTrue
	}
	if v, ok := raw["netns"]; ok {
		lcp.Netns = strings.Trim(string(v), `"`)
	}
	return nil
}

func parseRecovery(data json.RawMessage, recovery *RecoverySettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp recovery: %w", err)
	}
	if err := unknownKeys("recovery", raw, []string{
		"alive-time", "verify-time", "deadline", "long-read-time", "crash-loop",
	}); err != nil {
		return err
	}
	if v, ok := raw["alive-time"]; ok {
		n, err := parseUint16(v)
		if err != nil {
			return fmt.Errorf("vpp recovery alive-time: %w", err)
		}
		if err := validateRecoveryRange("alive-time", uint32(n), 2, 300); err != nil {
			return err
		}
		recovery.AliveTime = n
	}
	if v, ok := raw["verify-time"]; ok {
		n, err := parseUint16(v)
		if err != nil {
			return fmt.Errorf("vpp recovery verify-time: %w", err)
		}
		if err := validateRecoveryRange("verify-time", uint32(n), 1, 300); err != nil {
			return err
		}
		recovery.VerifyTime = n
	}
	if v, ok := raw["deadline"]; ok {
		n, err := parseUint16(v)
		if err != nil {
			return fmt.Errorf("vpp recovery deadline: %w", err)
		}
		if err := validateRecoveryRange("deadline", uint32(n), 30, 3600); err != nil {
			return err
		}
		recovery.Deadline = n
	}
	if v, ok := raw["long-read-time"]; ok {
		n, err := parseUint16(v)
		if err != nil {
			return fmt.Errorf("vpp recovery long-read-time: %w", err)
		}
		if err := validateRecoveryRange("long-read-time", uint32(n), 10, 3600); err != nil {
			return err
		}
		recovery.LongReadTime = n
	}
	if v, ok := raw["crash-loop"]; ok {
		if err := parseCrashLoop(v, &recovery.CrashLoop); err != nil {
			return err
		}
	}
	return nil
}

func parseCrashLoop(data json.RawMessage, loop *CrashLoopSettings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("vpp recovery crash-loop: %w", err)
	}
	if err := unknownKeys("recovery crash-loop", raw, []string{"count", "window"}); err != nil {
		return err
	}
	if v, ok := raw["count"]; ok {
		n, err := parseUint8(v)
		if err != nil {
			return fmt.Errorf("vpp recovery crash-loop count: %w", err)
		}
		if err := validateRecoveryRange("crash-loop count", uint32(n), 2, 20); err != nil {
			return err
		}
		loop.Count = n
	}
	if v, ok := raw["window"]; ok {
		n, err := parseUint32(v)
		if err != nil {
			return fmt.Errorf("vpp recovery crash-loop window: %w", err)
		}
		if err := validateRecoveryRange("crash-loop window", n, 60, 86400); err != nil {
			return err
		}
		loop.Window = n
	}
	return nil
}

func parseUint16(data json.RawMessage) (uint16, error) {
	s := strings.Trim(string(data), `"`)
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("expected uint16: %w", err)
	}
	return uint16(n), nil
}

func parseUint8(data json.RawMessage) (uint8, error) {
	s := strings.Trim(string(data), `"`)
	n, err := strconv.ParseUint(s, 10, 8)
	if err != nil {
		return 0, fmt.Errorf("expected uint8: %w", err)
	}
	return uint8(n), nil
}

func parseUint32(data json.RawMessage) (uint32, error) {
	s := strings.Trim(string(data), `"`)
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("expected uint32: %w", err)
	}
	return uint32(n), nil
}
