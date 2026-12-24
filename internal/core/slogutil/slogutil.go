// Design: docs/architecture/config/environment.md — structured logging utilities
// Detail: color.go — ANSI color formatting for terminal output
//
// Package slogutil provides per-subsystem logging configuration for Ze BGP.
//
// Environment variables use hierarchical ze.log.<path> convention:
//   - ze.log=<level> - base level for all subsystems
//   - ze.log.bgp=<level> - level for all bgp.* subsystems
//   - ze.log.bgp.fsm=<level> - level for specific subsystem
//   - ze.log.backend=<backend> - log output (stderr/stdout/syslog/kmsg)
//   - ze.log.destination=<addr> - syslog address (when backend=syslog)
//   - ze.log.source-address=<addr|auto> - outbound source address for host syslog destination
//   - ze.log.syslog.facility=<facility> - syslog facility (default daemon)
//   - ze.log.syslog.<subsystem>=<facility> - syslog facility for one subsystem
//   - ze.log.relay=<level> - plugin stderr relay level
//   - ze.log.color=<bool> - force color on/off (overrides TTY detection)
//
// Priority (highest to lowest):
//  1. CLI flag --log-level (plugin processes only)
//  2. Most specific env var (dot): ze.log.bgp.fsm
//  3. Most specific env var (underscore): ze_log_bgp_fsm
//  4. Parent env var (dot): ze.log.bgp
//  5. Parent env var (underscore): ze_log_bgp
//  6. ... up to ze.log / ze_log
//  7. Default: WARN (shows warnings and errors)
//
// To silence all logging: ze.log=disabled
//
// Shell-compatible: ze_log_bgp_fsm also works (dot replaced with underscore).
package slogutil

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/stringsx"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const envTypeString = "string"

const subsystemAttrKey = "subsystem"

// envKeyBaseLevel is the environment variable that sets the base log level for
// every subsystem. A per-subsystem key extends it with a dotted suffix.
const envKeyBaseLevel = "ze.log"

// Env var registrations for logging.
var (
	_ = env.MustRegister(env.EnvEntry{Key: envKeyBaseLevel, Type: envTypeString, Default: levelWarn, Description: "Base log level for all subsystems"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.<subsystem>", Type: envTypeString, Description: "Log level for specific subsystem (e.g. ze.log.bgp.fsm)", Private: true})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.backend", Type: envTypeString, Default: "stderr", Description: "Log output, one of " + strings.Join(BackendNames(), ", ") + ", or a comma-separated list of them (syslog requires ze.log.destination)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.destination", Type: envTypeString, Description: "Syslog address when backend=syslog (e.g. localhost:514, /dev/log)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.source-address", Type: envTypeString, Description: "Outbound source address for a host syslog destination (IP address or auto)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.relay", Type: envTypeString, Description: "Plugin stderr relay level (disabled/debug/info/warn/err)"})
)

// SubsystemInfo describes a log subsystem for ze env listing.
type SubsystemInfo struct {
	Name        string
	Description string
}

// subsystemNames tracks all registered subsystem names for ze env listing.
var subsystemNames sync.Map

// subsystemDescriptions maps subsystem names to human-readable descriptions.
//
//nolint:gochecknoglobals // Central registry, intentionally global.
var subsystemDescriptions = map[string]string{
	// bgp.* -- BGP protocol subsystem.
	"bgp.config":           "Configuration parsing and loading",
	"bgp.filter":           "Route filtering (AS loop, originator-ID)",
	"bgp.filter.community": "Community-based route filtering plugin",
	"bgp.gr":               "Graceful restart marker handling",
	"bgp.reactor":          "Reactor event loop and peer management",
	"bgp.reactor.cache":    "UPDATE cache gap-based eviction",
	"bgp.reactor.forward":  "Per-peer forward worker pool",
	"bgp.reactor.peer":     "Peer lifecycle and FSM transitions",
	"bgp.reactor.session":  "Session wire protocol handling",
	"bgp.routes":           "Route processing and announcements",
	"bgp.server":           "TCP server and connection handling",
	"bgp.watchdog":         "Watchdog timer plugin",
	// chaos.* -- Chaos fault injection.
	"chaos":      "Chaos fault injection orchestration",
	"chaos.peer": "Chaos testing simulated peers",
	// cli.* -- CLI and editor.
	"cli.editor.draft": "Config editor draft persistence",
	// hub.* -- Hub process management.
	"hub.managed": "Managed mode client connection",
	"hub.reload":  "Configuration reload handling",
	// plugin.* -- Plugin infrastructure.
	"plugin":             "Plugin process lifecycle and event delivery",
	"plugin.coordinator": "Plugin startup stage coordination",
	"plugin.manager":     "Multi-plugin coordination and respawn",
	"plugin.relay":       "Plugin stderr relay to engine log",
	"plugin.server":      "Plugin RPC server and stage protocol",
	// test.* -- Test infrastructure.
	"test.record": "Test recording infrastructure",
	"test.runner": "Test runner infrastructure",
	// web.* -- Web UI.
	"web.auth":   "Web UI authentication",
	"web.server": "Web UI HTTP server",
}

// registerSubsystem records a subsystem name for discovery by ze env.
func registerSubsystem(name string) {
	subsystemNames.Store(name, true)
}

// Subsystems returns all known subsystem info, sorted alphabetically.
// These are subsystems that have created a logger via Logger() or LazyLogger().
func Subsystems() []SubsystemInfo {
	var infos []SubsystemInfo
	subsystemNames.Range(func(key, _ any) bool {
		if name, ok := key.(string); ok {
			infos = append(infos, SubsystemInfo{
				Name:        name,
				Description: subsystemDescriptions[name],
			})
		}
		return true
	})
	slices.SortFunc(infos, func(a, b SubsystemInfo) int {
		return strings.Compare(a.Name, b.Name)
	})
	return infos
}

const (
	levelDisabled = "disabled"
	levelDebug    = "debug"
	levelInfo     = "info"
	levelWarn     = "warn"
	levelError    = "error"
)

// enumeration: yang ze-hub-conf/environment/log/backend
const (
	backendStdout = "stdout"
	backendSyslog = "syslog"
	backendStderr = "stderr"
	backendKmsg   = "kmsg"
)

// validLevelNames lists the words parseLevel accepts.
var validLevelNames = []string{levelDisabled, levelDebug, levelInfo, levelWarn, "warning", "err", levelError}

// LevelNames answers the words ValidateLevel accepts, lower-case, as a copy
// the caller may keep. It is the one list a command's value kind enumerates
// for a log level.
func LevelNames() []string {
	return slices.Clone(validLevelNames)
}

// disabledLevel sits above every slog level, so a LevelVar holding it enables
// no record. It is the one mechanism that silences a subsystem:
// `ze.log.<subsystem>=disabled` at startup and `request log level <subsystem>
// disabled` at runtime both store it, and levelString reports it as "disabled".
const disabledLevel = slog.Level(math.MaxInt32)

// levelRegistry tracks subsystem names to their *slog.LevelVar for runtime level changes.
// Every logger Logger() or LazyLogger() creates from a level word is registered,
// a disabled one included, so a later SetLevel can enable it. A logger created
// from a word that names no level is not registered.
var levelRegistry sync.Map // map[string]*slog.LevelVar

// filterRegistry tracks subsystem names to their *filterHandler for runtime filter changes.
var filterRegistry sync.Map // map[string]*filterHandler

// getLogEnv returns the log level for a subsystem using hierarchical lookup.
// Walks from most specific to least specific: ze.log.bgp.fsm → ze.log.bgp → ze.log
// At each level, checks dot, lowercase underscore, and uppercase underscore notation.
func getLogEnv(subsystem string) string {
	// Build path segments: ["bgp", "fsm"] for "bgp.fsm"
	parts := strings.Split(subsystem, ".")

	// Try from most specific to least specific
	for i := len(parts); i >= 0; i-- {
		var key string
		if i == 0 {
			key = envKeyBaseLevel
		} else {
			var tb textbuf.Buffer
			key = tb.Str("ze.log.").Join(parts[:i], ".").String()
		}

		if v := env.Get(key); v != "" {
			return v
		}
	}

	return ""
}

// getSpecialEnv returns a special (non-hierarchical) env var value.
// Used for backend, destination, relay which don't use hierarchical lookup.
func getSpecialEnv(key string) string {
	var tb textbuf.Buffer
	return env.Get(tb.Str("ze.log.").Str(key).String())
}

// DefaultLevel is the level a subsystem logger gets when no ze.log setting
// names one: warnings and errors reach the operator, Info and Debug do not.
// A test that asks what an operator sees by default captures at this level.
const DefaultLevel = slog.LevelWarn

// Logger returns a logger for an engine subsystem.
// Each subsystem gets its own logger instance to allow independent enable/disable.
// Uses hierarchical env var lookup: ze.log.<subsystem> → ze.log.<parent> → ze.log
// Default: WARN level (shows warnings and errors). Use ze.log=disabled to silence.
// A logger created from a level word, disabled included, is registered in the
// level registry, so SetLevel can change it and ListLevels reports it. A word
// that names no level gets a discard logger and no registration.
func Logger(subsystem string) *slog.Logger {
	registerSubsystem(subsystem)
	lvl := DefaultLevel
	if v := getLogEnv(subsystem); v != "" {
		parsed, ok := parseLevel(v)
		if !ok {
			return slog.New(discardHandler{})
		}
		lvl = parsed
	}
	lv := &slog.LevelVar{}
	lv.Set(lvl)
	levelRegistry.Store(subsystem, lv)
	handler := createHandler(lv, subsystem)
	fh := newFilterHandler(handler)
	filterRegistry.Store(subsystem, fh)
	return slog.New(fh).With(subsystemAttrKey, subsystem)
}

// PluginLogger returns a logger for plugin processes.
// Priority: CLI flag → env var hierarchy → WARN (default).
// If cliLevel is levelDisabled or empty, falls back to env var lookup.
// Plugins ALWAYS write to stderr (stdout = protocol messages).
func PluginLogger(subsystem, cliLevel string) *slog.Logger {
	// CLI flag takes precedence if it's a valid, enabled level
	if cliLevel != "" && cliLevel != levelDisabled {
		lvl, ok := parseLevel(cliLevel)
		if ok {
			handler := newBackoffHandler(newConsoleHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
			return slog.New(handler).With(subsystemAttrKey, subsystem)
		}
	}

	// Fall back to hierarchical env var lookup
	v := getLogEnv(subsystem)
	if v == "" {
		handler := newBackoffHandler(newConsoleHandler(os.Stderr, &slog.HandlerOptions{Level: DefaultLevel}))
		return slog.New(handler).With(subsystemAttrKey, subsystem)
	}
	lvl, ok := parseLevel(v)
	if !ok {
		return slog.New(discardHandler{})
	}
	handler := newBackoffHandler(newConsoleHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
	return slog.New(handler).With(subsystemAttrKey, subsystem)
}

// LoggerWithOutput returns a logger that writes to a specific output.
// Used for testing and custom output destinations.
func LoggerWithOutput(subsystem, level string, w io.Writer) *slog.Logger {
	lvl, ok := parseLevel(level)
	if !ok {
		return slog.New(discardHandler{})
	}
	handler := slog.NewTextHandler(w, &slog.HandlerOptions{Level: lvl})
	return slog.New(handler).With(subsystemAttrKey, subsystem)
}

// RelayLevel returns the plugin stderr relay level and whether it's enabled.
// Reads ze.log.relay for level. Default: WARN (shows warnings and errors).
// Use ze.log.relay=disabled to silence plugin stderr.
func RelayLevel() (slog.Level, bool) {
	v := getSpecialEnv("relay")
	if v == "" {
		// Default to WARN level - show warnings and errors from plugins
		return slog.LevelWarn, true
	}
	lvl, ok := parseLevel(v)
	return lvl, ok && lvl != disabledLevel
}

// createHandler creates a slog.Handler based on ze.log.backend setting.
// Accepts slog.Leveler so both slog.Level (fixed) and *slog.LevelVar (mutable) work.
// Uses colorHandler for terminal output (auto-detected), plain TextHandler otherwise.
// subsystem selects the syslog facility (facilityFor) when the backend is syslog.
func createHandler(level slog.Leveler, subsystem string) slog.Handler {
	opts := &slog.HandlerOptions{Level: level}
	backend := getSpecialEnv("backend")

	// Split on comma: "kmsg,stderr" -> ["kmsg", "stderr"]
	parts, count := stringsx.SplitCount(strings.ToLower(backend), ",")

	// Single syslog backend (not composable with io.Writer).
	if len(parts) == 1 && strings.TrimSpace(parts[0]) == backendSyslog {
		return newBackoffHandler(newRingHandler(newSyslogHandler(opts, subsystem), globalLogRing))
	}

	writers := make([]io.Writer, 0, count)
	for _, p := range parts {
		name := strings.TrimSpace(p)
		if w := writerForBackend(name); w != nil {
			writers = append(writers, w)
		}
	}
	if len(writers) == 0 {
		writers = append(writers, os.Stderr)
	}

	handlers := make([]slog.Handler, 0, len(writers))
	for _, w := range writers {
		if w == os.Stdout || w == os.Stderr {
			handlers = append(handlers, newConsoleHandler(w, opts))
		} else {
			handlers = append(handlers, slog.NewTextHandler(w, opts))
		}
	}
	if len(handlers) == 1 {
		return newBackoffHandler(newRingHandler(handlers[0], globalLogRing))
	}
	return newBackoffHandler(newRingHandler(slog.NewMultiHandler(handlers...), globalLogRing))
}

// writerForBackend returns an io.Writer for a backend name, or nil if unknown/empty.
func writerForBackend(name string) io.Writer {
	switch name {
	case "":
		return nil
	case backendStdout:
		return os.Stdout
	case backendStderr:
		return os.Stderr
	case backendKmsg:
		return openKmsg(&kernelLog)
	}
	writeWarn(os.Stderr, "warning: unknown log backend %q, ignoring\n", name)
	return nil
}

type kmsgDevice struct {
	file *os.File
	path string
	mu   sync.Mutex
}

var kernelLog = kmsgDevice{path: "/dev/kmsg"}

// openKmsg shares the first successfully opened file across concurrent logger
// initializers for the life of the process. A failed open uses stderr for
// this caller and leaves the device available for a later retry.
func openKmsg(device *kmsgDevice) *os.File {
	device.mu.Lock()
	defer device.mu.Unlock()
	if device.file != nil {
		return device.file
	}
	f, err := os.OpenFile(device.path, os.O_WRONLY, 0)
	if err != nil {
		return os.Stderr
	}
	device.file = f
	return f
}

// validBackends supplies the accepted names for both config and environment
// overrides. It also supplies the names shown in help and validation errors.
// enumeration: yang ze-hub-conf/environment/log/backend
var validBackends = map[string]bool{
	backendStderr: true,
	backendStdout: true,
	backendSyslog: true,
	backendKmsg:   true,
}

// BackendNames answers every log backend name, sorted: the words a refusal
// names, and the words a description of ze.log.backend lists.
func BackendNames() []string {
	return slices.Sorted(maps.Keys(validBackends))
}

// validateBackends checks that every comma-separated backend name is known.
func validateBackends(value string) error {
	for part := range strings.SplitSeq(strings.ToLower(value), ",") {
		name := strings.TrimSpace(part)
		if name != "" && !validBackends[name] {
			return fmt.Errorf("invalid log backend %q (must be one of %s)", name, strings.Join(BackendNames(), "/"))
		}
	}
	return nil
}

// writeWarn writes a warning to w, discarding write errors (logger not yet initialized).
func writeWarn(w io.Writer, format string, args ...any) {
	fmt.Fprintf(w, format, args...) //nolint:errcheck // pre-logger warning output
}

// parseLevel parses a log level word.
// Returns (level, ok). ok is false for a word that names no level, and the
// level it answers then is disabledLevel, so a caller that ignores ok logs
// nothing. "disabled" is a level: it parses to disabledLevel with ok true.
// Words are case-insensitive: disabled, debug, info, warn/warning, err/error.
func parseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(s) {
	case levelDisabled:
		return disabledLevel, true
	case levelDebug:
		return slog.LevelDebug, true
	case levelInfo:
		return slog.LevelInfo, true
	case levelWarn, "warning":
		return slog.LevelWarn, true
	case "err", levelError:
		return slog.LevelError, true
	default:
		return disabledLevel, false
	}
}

// DiscardLogger returns a logger that discards all output.
// Use this as a default logger for plugins before SetLogger() is called.
func DiscardLogger() *slog.Logger {
	return slog.New(discardHandler{})
}

// LazyLogger returns a logger that defers creation until first use.
// This allows package-level loggers to pick up config file settings
// that are applied after init() but before first log call.
// The logger is registered in the level registry on first call (inside the Once).
//
// Usage:
//
//	var configLogger = slogutil.LazyLogger("bgp.config")
//
//	func foo() {
//	    configLogger().Debug("message")  // Note the () to get the logger
//	}
func LazyLogger(subsystem string) func() *slog.Logger {
	registerSubsystem(subsystem)
	var logger *slog.Logger
	var once sync.Once
	return func() *slog.Logger {
		once.Do(func() {
			logger = Logger(subsystem) // Logger() handles registration
		})
		return logger
	}
}

// ApplyLogConfig applies log configuration from config file to environment variables.
// This allows log levels to be set via config file instead of only OS env vars.
//
// Config keys map to env vars:
//   - "level" → ze.log (base level for all subsystems)
//   - "bgp.routes" → ze.log.bgp.routes (specific subsystem)
//   - "backend" → ze.log.backend (output destination)
//   - "destination" → ze.log.destination (syslog address)
//   - "source-address" → ze.log.source-address (outbound source for host syslog destination)
//   - "relay" → ze.log.relay (plugin stderr relay level)
//   - section "log.syslog": "facility" → ze.log.syslog.facility, and any
//     other key, a subsystem, → ze.log.syslog.<subsystem> (its facility)
//
// Priority: OS env var > config file > default (WARN).
// If an OS env var is already set, it is NOT overwritten.
// Invalid log levels generate a warning to stderr.
//
// Call this early in main() before loggers are created.
func ApplyLogConfig(configValues map[string]map[string]string) {
	applyLogConfigTo(configValues, os.Stderr)
}

// applyLogConfigTo applies log configuration, writing warnings to the given writer.
// Used by ApplyLogConfig (with os.Stderr) and tests (with a buffer).
func applyLogConfigTo(configValues map[string]map[string]string, warnWriter io.Writer) {
	for _, entry := range logConfigEntries(configValues, warnWriter) {
		envKey, value, _ := strings.Cut(entry, "=")
		// Priority: OS env var > config file
		// Only set if not already set by OS (any notation)
		if env.Get(envKey) == "" {
			_ = env.Set(envKey, value)
		}
	}
}

// LogConfigEntries answers the env settings the `log` section of configValues
// asks for, as "key=value" entries under the dotted ze.log key, sorted by
// config key, then those of its syslog container. They are the settings
// ApplyLogConfig gives this process, for a caller that builds the environment
// of another one (env.WithDefaults holds the same priority: an OS env var
// wins). A value ApplyLogConfig refuses is absent, and the warning for it is
// ApplyLogConfig's to write: this answers none.
func LogConfigEntries(configValues map[string]map[string]string) []string {
	return logConfigEntries(configValues, io.Discard)
}

// logConfigEntries is LogConfigEntries with the warning for each refused value
// written to warnWriter.
func logConfigEntries(configValues map[string]map[string]string, warnWriter io.Writer) []string {
	logConfig := configValues["log"]
	entries := make([]string, 0, len(logConfig))

	for _, key := range slices.Sorted(maps.Keys(logConfig)) {
		value := logConfig[key]
		var envKey string
		isLevel := false
		var tb textbuf.Buffer

		switch key {
		case "level":
			// Base level for all subsystems
			envKey = envKeyBaseLevel
			isLevel = true
		case "backend":
			if err := validateBackends(value); err != nil {
				writeWarn(warnWriter, "warning: %v\n", err)
				continue
			}
			envKey = tb.Reset().Str("ze.log.").Str(key).String()
		case "destination":
			envKey = tb.Reset().Str("ze.log.").Str(key).String()
		case "source-address":
			envKey = tb.Reset().Str("ze.log.").Str(key).String()
		case "relay":
			envKey = tb.Reset().Str("ze.log.").Str(key).String()
			isLevel = true
		case "color":
			envKey = "ze.log.color"
		default:
			envKey = tb.Reset().Str("ze.log.").Str(key).String()
			isLevel = true
		}

		// Validate log level values
		if isLevel {
			_, valid := parseLevel(value)
			if !valid {
				_, _ = fmt.Fprintf(warnWriter, "warning: invalid log level %q for %s (must be disabled/debug/info/warn/err)\n", value, key) //nolint:errcheck // output
				continue
			}
		}

		entries = append(entries, envKey+"="+value)
	}
	return append(entries, syslogConfigEntries(configValues["log.syslog"], warnWriter)...)
}

// syslogConfigEntries answers the entries of the environment/log/syslog
// container, sorted by config key: the facility leaf, and one facility per
// subsystem name. A word that names no facility is warned about and absent.
func syslogConfigEntries(syslogConfig map[string]string, warnWriter io.Writer) []string {
	entries := make([]string, 0, len(syslogConfig))
	for _, key := range slices.Sorted(maps.Keys(syslogConfig)) {
		value := syslogConfig[key]
		if err := validateFacility(value); err != nil {
			writeWarn(warnWriter, "warning: %v for syslog %s\n", err, key)
			continue
		}
		var tb textbuf.Buffer
		entries = append(entries, tb.Str(envPrefixSyslog).Str(key).Str("=").Str(value).String())
	}
	return entries
}

// ListLevels returns a map of subsystem names to their current level strings.
// Only includes loggers registered via Logger() or LazyLogger() (not disabled ones).
func ListLevels() map[string]string {
	result := make(map[string]string)
	levelRegistry.Range(func(key, value any) bool {
		name, ok := key.(string)
		if !ok {
			return true
		}
		lv, ok := value.(*slog.LevelVar)
		if !ok {
			return true
		}
		result[name] = levelString(lv.Level())
		return true
	})
	return result
}

// ValidateLevel returns true if the level word names a level, "disabled" included.
func ValidateLevel(level string) bool {
	_, ok := parseLevel(level)
	return ok
}

// SetLevel changes the log level for a subsystem at runtime. "disabled"
// silences the subsystem until a later call sets a level again.
// Returns an error if the subsystem is unknown or the level word names no level.
func SetLevel(subsystem, level string) error {
	lvl, ok := parseLevel(level)
	if !ok {
		return fmt.Errorf("invalid level %q (valid: %s)", level, textbuf.Join(validLevelNames, ", "))
	}

	val, ok := levelRegistry.Load(subsystem)
	if !ok {
		return fmt.Errorf("unknown subsystem: %s", subsystem)
	}

	lv, ok := val.(*slog.LevelVar)
	if !ok {
		return fmt.Errorf("unknown subsystem: %s", subsystem)
	}
	setSubsystemLevel(subsystem, lv, lvl)
	return nil
}

// levelString converts a slog.Level to a human-readable string.
func levelString(level slog.Level) string {
	switch level {
	case disabledLevel:
		return levelDisabled
	case slog.LevelDebug:
		return levelDebug
	case slog.LevelInfo:
		return levelInfo
	case slog.LevelWarn:
		return levelWarn
	case slog.LevelError:
		return levelError
	default:
		// slog levels are open numeric values; retain stdlib formatting.
		return level.String()
	}
}

// ConfigureFilter sets flag and scope filters on a subsystem's filterHandler.
// Direction filtering uses the scope mechanism: pass "direction" as a scope key.
func ConfigureFilter(subsystem string, flags []string, scopes map[string]string) {
	val, ok := filterRegistry.Load(subsystem)
	if !ok {
		return
	}
	fh, ok := val.(*filterHandler)
	if !ok {
		return
	}
	fh.setFlags(flags)
	fh.setScopes(scopes)
}

// ClearFilter removes all filters from a subsystem's FilterHandler.
func ClearFilter(subsystem string) {
	val, ok := filterRegistry.Load(subsystem)
	if !ok {
		return
	}
	fh, ok := val.(*filterHandler)
	if !ok {
		return
	}
	fh.clearFilters()
}

// FilterState holds the active filter configuration for a subsystem.
type FilterState struct {
	Flags  []string
	Scopes map[string]string
}

// ActiveFilter returns the current filter state for a subsystem.
// Returns nil if no filters are configured.
func ActiveFilter(subsystem string) *FilterState {
	val, ok := filterRegistry.Load(subsystem)
	if !ok {
		return nil
	}
	fh, ok := val.(*filterHandler)
	if !ok {
		return nil
	}
	flags := fh.activeFlags()
	scopes := fh.activeScopes()
	if len(flags) == 0 && len(scopes) == 0 {
		return nil
	}
	return &FilterState{Flags: flags, Scopes: scopes}
}

// ResetLevelRegistry clears all entries from the level and filter registries. Only for use in tests.
func ResetLevelRegistry() {
	levelRegistry.Range(func(key, _ any) bool {
		levelRegistry.Delete(key)
		return true
	})
	filterRegistry.Range(func(key, _ any) bool {
		filterRegistry.Delete(key)
		return true
	})
}

// discardHandler discards all log records.
type discardHandler struct{}

func (discardHandler) Enabled(context.Context, slog.Level) bool  { return false }
func (discardHandler) Handle(context.Context, slog.Record) error { return nil }
func (d discardHandler) WithAttrs([]slog.Attr) slog.Handler      { return d }
func (d discardHandler) WithGroup(string) slog.Handler           { return d }
