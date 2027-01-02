// Design: docs/architecture/config/environment.md -- system log block configuration and output dispatch
// Related: slogutil.go -- logger creation, level registry, and subsystem catalog
// Related: ring.go -- bounded LogRing and pending syslog cursors
// Related: syslog.go -- multi-host syslog dispatcher
// Related: color.go -- per-stream ANSI color mode

package slogutil

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	layerCLI    = "cli"
	layerEnv    = "env"
	layerConfig = "config"

	// DefaultSyslogPort is the standard UDP syslog collector port.
	DefaultSyslogPort uint16 = 514

	defaultNetworkInstanceName = "default"
)

// StreamOutputConfig configures one console log output stream (`stderr` or `stdout`).
type StreamOutputConfig struct {
	Enabled bool
	Color   ColorMode
}

// KmsgOutputConfig configures Linux `/dev/kmsg` log output.
type KmsgOutputConfig struct {
	Enabled bool
}

// BufferConfig configures the shared LogRing capacity and byte budget.
type BufferConfig struct {
	MaxEntries int
	MaxMemory  uint64
}

// SyslogHostConfig configures one remote UDP syslog collector under
// `system { log { syslog { host <address> { ... } } } }`.
type SyslogHostConfig struct {
	Address         string
	Port            uint16
	SourceAddress   string
	Facility        string
	NetworkInstance string
}

// NormalizeSyslogNetworkInstance maps empty or "default" network-instance
// values to "" so all syslog target equality, pending status, and VRF dialing
// paths share one canonical default-instance representation.
func NormalizeSyslogNetworkInstance(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if trimmed == defaultNetworkInstanceName {
		return ""
	}
	return trimmed
}

// SyslogOutputConfig configures local, Unix-socket, and multi-host remote
// syslog forwarding under `system { log { syslog { ... } } }`.
type SyslogOutputConfig struct {
	Enabled    bool
	Facility   string
	Subsystems map[string]string
	Local      bool
	Sockets    []string
	Hosts      []SyslogHostConfig
}

// SystemLogConfig is the extracted representation of `system { log { ... } }`.
// Higher config layers populate this struct from the YANG tree and pass it into
// ApplySystemLogConfig so slogutil never imports internal/component/*.
type SystemLogConfig struct {
	Configured bool
	Level      string
	Relay      string
	Subsystems map[string]string
	Buffer     BufferConfig
	Stderr     StreamOutputConfig
	Stdout     StreamOutputConfig
	Kmsg       KmsgOutputConfig
	Syslog     SyslogOutputConfig
}

// DefaultSystemLogConfig returns the baseline `system { log { ... } }` defaults:
// warn level and relay, 4096 entries / 8 MiB ring buffer, stderr enabled with
// auto color, stdout/kmsg/syslog disabled, and daemon syslog facility.
func DefaultSystemLogConfig() SystemLogConfig {
	return SystemLogConfig{
		Level: levelWarn,
		Relay: levelWarn,
		Buffer: BufferConfig{
			MaxEntries: DefaultBufferMaxEntries,
			MaxMemory:  DefaultBufferMaxMemory,
		},
		Stderr: StreamOutputConfig{
			Enabled: true,
			Color:   ColorModeAuto,
		},
		Stdout: StreamOutputConfig{
			Enabled: false,
			Color:   ColorModeAuto,
		},
		Kmsg: KmsgOutputConfig{
			Enabled: false,
		},
		Syslog: SyslogOutputConfig{
			Enabled:  false,
			Facility: syslogFacilityDefault,
		},
	}
}

var (
	activeLogConfig atomic.Pointer[SystemLogConfig]
	kmsgWarnedOnce  atomic.Bool
)

// ActiveSystemLogConfig returns a snapshot of the currently applied
// SystemLogConfig. Safe for concurrent use.
func ActiveSystemLogConfig() SystemLogConfig {
	cfg := activeLogConfig.Load()
	if cfg == nil {
		return DefaultSystemLogConfig()
	}
	return cloneSystemLogConfig(cfg)
}

func cloneSystemLogConfig(src *SystemLogConfig) SystemLogConfig {
	out := *src
	if len(src.Subsystems) > 0 {
		out.Subsystems = maps.Clone(src.Subsystems)
	}
	if len(src.Syslog.Subsystems) > 0 {
		out.Syslog.Subsystems = maps.Clone(src.Syslog.Subsystems)
	}
	if len(src.Syslog.Sockets) > 0 {
		out.Syslog.Sockets = slices.Clone(src.Syslog.Sockets)
	}
	if len(src.Syslog.Hosts) > 0 {
		out.Syslog.Hosts = slices.Clone(src.Syslog.Hosts)
	}
	return out
}

// ApplySystemLogConfig applies extracted `system { log { ... } }` settings to
// the process under strict `CLI > env > config > default` precedence, updates
// the shared LogRing bounds, reconfigures console/kmsg outputs, and starts or
// reconciles the multi-host syslog dispatcher.
// Safe for concurrent use.
func ApplySystemLogConfig(cfg *SystemLogConfig) {
	applySystemLogConfigTo(cfg, os.Stderr)
}

// applyLogConfigMu serializes the writers of activeLogConfig that derive the
// next value from the current one. Readers load the pointer without it.
var applyLogConfigMu sync.Mutex

// ApplySystemLogLevels puts the levels of cfg in force in the running process:
// the base level, the relay level and the level of each subsystem. A level that
// cfg no longer holds returns to the default. A level given on the command line
// or in the environment wins, and so does one set by SetLevel.
//
// It leaves the outputs (streams, buffer, syslog targets and facilities) as
// ApplySystemLogConfig opened them at start: those change at a restart.
// Safe for concurrent use.
func ApplySystemLogLevels(cfg *SystemLogConfig) {
	normalized := normalizeSystemLogConfig(cfg)

	applyLogConfigMu.Lock()
	defer applyLogConfigMu.Unlock()

	applyLogLevels(&normalized, os.Stderr)

	active := ActiveSystemLogConfig()
	active.Level = normalized.Level
	active.Relay = normalized.Relay
	active.Subsystems = normalized.Subsystems
	activeLogConfig.Store(&active)

	refreshRegisteredLevels()
}

// applyLogLevels writes the levels of cfg to the environment, where getLogEnv
// reads them, and removes the level of each subsystem that the active
// configuration set and cfg does not. The caller MUST hold applyLogConfigMu,
// and MUST store the levels of cfg in activeLogConfig afterwards.
func applyLogLevels(cfg *SystemLogConfig, warnWriter io.Writer) {
	active := ActiveSystemLogConfig()
	for _, sub := range slices.Sorted(maps.Keys(active.Subsystems)) {
		if _, kept := cfg.Subsystems[sub]; kept {
			continue
		}
		key := subsystemLevelKey(sub)
		if !env.IsFromConfig(key) {
			env.RemoveCrossLayerOverride(key, layerConfig)
			continue
		}
		if err := env.Unset(key); err != nil {
			writeWarn(warnWriter, "warning: cannot remove log level %s: %v\n", key, err)
		}
	}

	applyLogSetting(envKeyBaseLevel, cfg.Level, true, false, warnWriter)
	applyLogSetting("ze.log.relay", cfg.Relay, true, false, warnWriter)
	for _, sub := range slices.Sorted(maps.Keys(cfg.Subsystems)) {
		applyLogSetting(subsystemLevelKey(sub), cfg.Subsystems[sub], true, false, warnWriter)
	}
}

// subsystemLevelKey returns the environment key that holds the level of sub.
func subsystemLevelKey(sub string) string {
	var tb textbuf.Buffer
	return tb.Str("ze.log.").Str(sub).String()
}

func applySystemLogConfigTo(cfg *SystemLogConfig, warnWriter io.Writer) {
	normalized := normalizeSystemLogConfig(cfg)

	applyLogConfigMu.Lock()
	defer applyLogConfigMu.Unlock()

	applyLogLevels(&normalized, warnWriter)

	applyLogSetting(envKeySyslogFacility, normalized.Syslog.Facility, false, true, warnWriter)
	for _, sub := range slices.Sorted(maps.Keys(normalized.Syslog.Subsystems)) {
		var tb textbuf.Buffer
		key := tb.Str(envPrefixSyslog).Str(sub).String()
		applyLogSetting(key, normalized.Syslog.Subsystems[sub], false, true, warnWriter)
	}

	globalLogRing.Configure(normalized.Buffer.MaxEntries, normalized.Buffer.MaxMemory)

	stored := cloneSystemLogConfig(&normalized)
	activeLogConfig.Store(&stored)
	kmsgWarnedOnce.Store(false)

	reconcileSyslogDispatcher(&stored, warnWriter)
	refreshRegisteredLevels()
}

func normalizeSystemLogConfig(cfg *SystemLogConfig) SystemLogConfig {
	def := DefaultSystemLogConfig()
	if cfg == nil {
		return def
	}
	out := cloneSystemLogConfig(cfg)
	if !out.Configured {
		return def
	}
	if out.Level == "" {
		out.Level = def.Level
	}
	if out.Relay == "" {
		out.Relay = def.Relay
	}
	if out.Buffer.MaxEntries <= 0 {
		out.Buffer.MaxEntries = def.Buffer.MaxEntries
	}
	if out.Buffer.MaxMemory == 0 {
		out.Buffer.MaxMemory = def.Buffer.MaxMemory
	}
	if out.Stderr.Color == "" {
		out.Stderr.Color = ColorModeAuto
	}
	if out.Stdout.Color == "" {
		out.Stdout.Color = ColorModeAuto
	}
	if out.Syslog.Facility == "" {
		out.Syslog.Facility = syslogFacilityDefault
	}
	return out
}

func applyLogSetting(envKey, value string, isLevel, isFacility bool, warnWriter io.Writer) {
	if value == "" {
		return
	}
	if isLevel {
		if _, valid := parseLevel(value); !valid {
			writeWarn(warnWriter, "warning: invalid log level %q for %s (must be disabled/debug/info/warn/err)\n", value, envKey)
			return
		}
	}
	if isFacility {
		if err := validateFacility(value); err != nil {
			writeWarn(warnWriter, "warning: %v for %s\n", err, envKey)
			return
		}
	}
	// Only a level is replaced by a later configuration. A facility belongs to
	// the syslog outputs: its first value stays until a restart.
	existing := env.Get(envKey)
	if keepExistingLogSetting(existing, isLevel, envKey) {
		if strings.EqualFold(existing, value) {
			if isLevel {
				env.RemoveCrossLayerOverride(envKey, layerConfig)
			}
			return
		}
		winning := layerEnv
		if env.HasCLI(envKey) {
			winning = layerCLI
		}
		env.RecordCrossLayerOverride(env.CrossLayerOverride{
			Key:             envKey,
			WinningLayer:    winning,
			OverriddenLayer: layerConfig,
			Value:           existing,
		})
		return
	}
	if err := env.SetFromConfig(envKey, value); err != nil {
		writeWarn(warnWriter, "warning: cannot apply %s=%s: %v\n", envKey, value, err)
	}
}

func keepExistingLogSetting(existing string, isLevel bool, envKey string) bool {
	if existing == "" {
		return false
	}
	if !isLevel {
		return true
	}
	return !env.IsFromConfig(envKey)
}

// SystemLogEnvEntries returns the deterministic `"key=value"` env entries
// implied by `system { log { ... } }` for forked plugins started before full
// config publication. Refused values are omitted.
func SystemLogEnvEntries(cfg *SystemLogConfig) []string {
	if cfg == nil {
		return nil
	}
	if !cfg.Configured {
		return nil
	}
	entries := make([]string, 0, 3+len(cfg.Subsystems)+len(cfg.Syslog.Subsystems))
	appendValid := func(key, value string, isLevel, isFacility bool) {
		if value == "" {
			return
		}
		if isLevel {
			if _, ok := parseLevel(value); !ok {
				return
			}
		}
		if isFacility {
			if validateFacility(value) != nil {
				return
			}
		}
		entries = append(entries, key+"="+value)
	}
	appendValid(envKeyBaseLevel, cfg.Level, true, false)
	appendValid("ze.log.relay", cfg.Relay, true, false)
	for _, sub := range slices.Sorted(maps.Keys(cfg.Subsystems)) {
		var tb textbuf.Buffer
		appendValid(tb.Str("ze.log.").Str(sub).String(), cfg.Subsystems[sub], true, false)
	}
	appendValid(envKeySyslogFacility, cfg.Syslog.Facility, false, true)
	for _, sub := range slices.Sorted(maps.Keys(cfg.Syslog.Subsystems)) {
		var tb textbuf.Buffer
		appendValid(tb.Str(envPrefixSyslog).Str(sub).String(), cfg.Syslog.Subsystems[sub], false, true)
	}
	return entries
}

// ResetSystemLogConfig restores default output settings and stops the active
// syslog dispatcher. Only for use in tests.
func ResetSystemLogConfig() {
	StopSyslogDispatcher()
	def := DefaultSystemLogConfig()
	activeLogConfig.Store(&def)
	kmsgWarnedOnce.Store(false)
	globalLogRing.Configure(DefaultBufferMaxEntries, DefaultBufferMaxMemory)
}

func refreshRegisteredLevels() {
	levelRegistry.Range(func(key, value any) bool {
		name, ok := key.(string)
		if !ok {
			return true
		}
		lv, ok := value.(*slog.LevelVar)
		if !ok {
			return true
		}
		if ov, hasOverride := runtimeLevelOverrides.Load(name); hasOverride {
			if override, ok := ov.(slog.Level); ok {
				setSubsystemLevel(name, lv, override)
				return true
			}
		}
		lvl := DefaultLevel
		if v := getLogEnv(name); v != "" {
			if parsed, valid := parseLevel(v); valid {
				lvl = parsed
			}
		}
		setSubsystemLevel(name, lv, lvl)
		return true
	})
}

// buildSyslogTargets assembles all active syslog target specifications from
// `system { log { syslog { ... } } }` and any CLI/env `ze.log.destination`
// bootstrap override.
func buildSyslogTargets(cfg *SystemLogConfig, warnWriter io.Writer) []syslogTargetSpec {
	var specs []syslogTargetSpec
	seen := make(map[string]bool)
	addSpec := func(spec syslogTargetSpec) {
		if spec.id == "" {
			return
		}
		if seen[spec.id] {
			return
		}
		seen[spec.id] = true
		specs = append(specs, spec)
	}

	if cfg != nil && cfg.Syslog.Enabled {
		if cfg.Syslog.Local {
			addSpec(syslogTargetSpec{
				id:   syslogLocalTargetID,
				kind: syslogTargetLocal,
			})
		}
		for _, sockPath := range cfg.Syslog.Sockets {
			trimmed := strings.TrimSpace(sockPath)
			if trimmed == "" {
				continue
			}
			addSpec(syslogTargetSpec{
				id:   trimmed,
				kind: syslogTargetSocket,
				path: trimmed,
			})
		}
		for _, hostCfg := range cfg.Syslog.Hosts {
			spec, ok := buildHostTargetSpec(hostCfg, warnWriter)
			if ok {
				addSpec(spec)
			}
		}
	}

	// CLI/env bootstrap override via ze.log.destination (+ ze.log.source-address).
	if dest := strings.TrimSpace(getSpecialEnv("destination")); dest != "" {
		if spec, ok := buildBootstrapDestTargetSpec(dest, getSpecialEnv("source-address"), warnWriter); ok {
			addSpec(spec)
		}
	}

	return specs
}

func buildHostTargetSpec(hostCfg SyslogHostConfig, warnWriter io.Writer) (syslogTargetSpec, bool) {
	addr := strings.TrimSpace(hostCfg.Address)
	if addr == "" {
		return syslogTargetSpec{}, false
	}
	port := hostCfg.Port
	if port == 0 {
		port = DefaultSyslogPort
	}
	src, err := ParseSyslogSource(hostCfg.SourceAddress)
	if err != nil {
		writeWarn(warnWriter, "warning: syslog host %q requires a usable source-address (%v); skipping collector\n", addr, err)
		return syslogTargetSpec{}, false
	}
	spec := syslogTargetSpec{
		id:              net.JoinHostPort(addr, strconv.Itoa(int(port))),
		kind:            syslogTargetHost,
		host:            addr,
		port:            port,
		src:             src,
		hostKey:         addr,
		networkInstance: NormalizeSyslogNetworkInstance(hostCfg.NetworkInstance),
	}
	if hostCfg.Facility != "" {
		if fac, ok := parseFacility(hostCfg.Facility); ok {
			spec.facilityOverride = fac
			spec.hasFacilityOverride = true
		} else {
			writeWarn(warnWriter, "warning: syslog host %q has invalid facility %q; inheriting default facility\n", addr, hostCfg.Facility)
		}
	}
	return spec, true
}

func buildBootstrapDestTargetSpec(dest, rawSrc string, warnWriter io.Writer) (syslogTargetSpec, bool) {
	switch ClassifySyslogDestination(dest) {
	case SyslogDestLocal:
		return syslogTargetSpec{
			id:   syslogLocalTargetID,
			kind: syslogTargetLocal,
		}, true
	case SyslogDestUnix:
		return syslogTargetSpec{
			id:   dest,
			kind: syslogTargetSocket,
			path: dest,
		}, true
	case SyslogDestIgnore:
		return syslogTargetSpec{}, false
	case SyslogDestHost:
		src, err := ParseSyslogSource(rawSrc)
		if err != nil {
			writeWarn(warnWriter, "warning: syslog destination %q requires a usable ze.log.source-address (%v); opening no socket\n", dest, err)
			return syslogTargetSpec{}, false
		}
		host, portNum, err := splitHostAndDefaultPort(dest)
		if err != nil {
			writeWarn(warnWriter, "warning: invalid syslog destination %q (%v); opening no socket\n", dest, err)
			return syslogTargetSpec{}, false
		}
		return syslogTargetSpec{
			id:      net.JoinHostPort(host, strconv.Itoa(int(portNum))),
			kind:    syslogTargetHost,
			host:    host,
			port:    portNum,
			src:     src,
			hostKey: host,
		}, true
	}
	return syslogTargetSpec{}, false
}

func splitHostAndDefaultPort(addr string) (string, uint16, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, fmt.Errorf("split host and port: %w", err)
	}
	portVal, err := strconv.Atoi(portText)
	if err != nil {
		return "", 0, fmt.Errorf("invalid port %q: %w", portText, err)
	}
	if portVal < 1 {
		return "", 0, fmt.Errorf("port %d out of range", portVal)
	}
	if portVal > 65535 {
		return "", 0, fmt.Errorf("port %d out of range", portVal)
	}
	return host, uint16(portVal), nil //nolint:gosec // Bounded by 1..65535 check above.
}

// dynamicOutputHandler dispatches each log record to the currently enabled
// console/kmsg outputs (`stderr`, `stdout`, `kmsg`) from ActiveSystemLogConfig.
// Syslog delivery runs independently from LogRing via syslogDispatcher.
// Safe for concurrent use.
type dynamicOutputHandler struct {
	level  slog.Leveler
	attrs  []slog.Attr
	groups []string
	mu     sync.Mutex
}

func newDynamicOutputHandler(level slog.Leveler) *dynamicOutputHandler {
	return &dynamicOutputHandler{level: level}
}

func (h *dynamicOutputHandler) Enabled(_ context.Context, level slog.Level) bool {
	if h.level == nil {
		return level >= DefaultLevel
	}
	return level >= h.level.Level()
}

func (h *dynamicOutputHandler) Handle(ctx context.Context, r slog.Record) error { //nolint:gocritic // slog.Handler interface requires Record by value.
	cfg := activeLogConfig.Load()
	if cfg == nil {
		def := DefaultSystemLogConfig()
		cfg = &def
	}

	opts := &slog.HandlerOptions{Level: h.level}
	stderrActive := cfg.Stderr.Enabled
	var kmsgFile *os.File
	if cfg.Kmsg.Enabled {
		f := openKmsg(&kernelLog)
		if f == os.Stderr {
			if kmsgWarnedOnce.CompareAndSwap(false, true) {
				writeWarn(os.Stderr, "warning: cannot open /dev/kmsg for writing; falling back to stderr\n")
			}
			stderrActive = true
		} else {
			kmsgFile = f
		}
	}

	var firstErr error
	dispatch := func(target slog.Handler) {
		target = applyBoundAttrsAndGroups(target, h.attrs, h.groups)
		if err := target.Handle(ctx, r); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if stderrActive {
		dispatch(newConsoleHandlerWithMode(os.Stderr, opts, cfg.Stderr.Color))
	}
	if cfg.Stdout.Enabled {
		dispatch(newConsoleHandlerWithMode(os.Stdout, opts, cfg.Stdout.Color))
	}
	if kmsgFile != nil {
		dispatch(slog.NewTextHandler(kmsgFile, opts))
	}
	return firstErr
}

func (h *dynamicOutputHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &dynamicOutputHandler{
		level:  h.level,
		attrs:  slices.Concat(h.attrs, attrs),
		groups: slices.Clone(h.groups),
	}
}

func (h *dynamicOutputHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &dynamicOutputHandler{
		level:  h.level,
		attrs:  slices.Clone(h.attrs),
		groups: append(slices.Clone(h.groups), name),
	}
}

func applyBoundAttrsAndGroups(h slog.Handler, attrs []slog.Attr, groups []string) slog.Handler {
	if len(attrs) > 0 {
		h = h.WithAttrs(attrs)
	}
	for _, g := range groups {
		h = h.WithGroup(g)
	}
	return h
}
