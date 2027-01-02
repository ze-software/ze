// Design: docs/architecture/config/environment.md — structured logging utilities
// Detail: color.go — ANSI color formatting for terminal output
// Detail: system_config.go — system log block configuration and output dispatch
//
// Package slogutil provides per-subsystem logging configuration for Ze.
//
// Environment variables use hierarchical ze.log.<path> convention:
//   - ze.log=<level> - base level for all subsystems
//   - ze.log.bgp=<level> - level for all bgp.* subsystems
//   - ze.log.bgp.peer=<level> - level for specific subsystem
//   - ze.log.destination=<addr> - bootstrap syslog address (e.g. 192.0.2.100:514, /dev/log)
//   - ze.log.source-address=<addr|auto> - outbound source address for host syslog destination
//   - ze.log.syslog.facility=<facility> - syslog facility (default daemon)
//   - ze.log.syslog.<subsystem>=<facility> - syslog facility for one subsystem
//   - ze.log.relay=<level> - plugin stderr relay level
//   - ze.log.color=<bool> - force color on/off (overrides TTY detection and config)
//
// Priority (highest to lowest):
//  1. CLI option (--log, --log-<subsystem>, --log-color, --log-destination, --log-source-address)
//  2. Environment variable (most specific dotted -> underscore -> parent -> ze.log)
//  3. Configuration file (`system { log { ... } }`)
//  4. Default: WARN (shows warnings and errors)
//
// To silence all logging: ze.log=disabled
//
// Shell-compatible: ze_log_bgp_peer also works (dot replaced with underscore).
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
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.<subsystem>", Type: envTypeString, Description: "Log level for specific subsystem (e.g. ze.log.bgp.peer)", Private: true})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.destination", Type: envTypeString, Description: "Bootstrap syslog destination (e.g. 192.0.2.100:514, /dev/log); remote hosts require ze.log.source-address"})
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

// registeredCatalog holds subsystem names and operator descriptions registered
// at init() via RegisterSubsystem. Guarded by catalogMu.
var (
	catalogMu         sync.RWMutex
	registeredCatalog = make(map[string]string)
)

// CanonicalSubsystemName converts a plugin or subsystem name (e.g. "bgp-gr",
// "bgp-filter-community", "rsvp-te") into Ze's canonical dot-separated logging
// subsystem name ("bgp.gr", "bgp.filter.community", "rsvp.te").
// Idempotent for names that already use dots and no hyphens.
func CanonicalSubsystemName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), "-", ".")
}

// RegisterSubsystem records a canonical logging subsystem name and its
// one-line operator description in the startup subsystem catalog.
// Normalizes hyphens to dots and lowercases via CanonicalSubsystemName.
// Safe for concurrent use.
func RegisterSubsystem(name, description string) {
	canonical := CanonicalSubsystemName(name)
	if canonical == "" {
		return
	}
	catalogMu.Lock()
	if _, exists := registeredCatalog[canonical]; !exists || description != "" {
		registeredCatalog[canonical] = description
	}
	catalogMu.Unlock()
}

// SubsystemDescription returns the registered operator description for name,
// or "" if none is registered.
// Safe for concurrent use.
func SubsystemDescription(name string) string {
	canonical := CanonicalSubsystemName(name)
	if canonical == "" {
		return ""
	}
	catalogMu.RLock()
	desc := registeredCatalog[canonical]
	catalogMu.RUnlock()
	return desc
}

// isKnownSubsystem reports whether name is registered in the startup catalog,
// has created a logger, or has an active runtime level entry.
// Safe for concurrent use.
func isKnownSubsystem(name string) bool {
	canonical := CanonicalSubsystemName(name)
	if canonical == "" {
		return false
	}
	catalogMu.RLock()
	_, inCatalog := registeredCatalog[canonical]
	catalogMu.RUnlock()
	if inCatalog {
		return true
	}
	if _, ok := subsystemNames.Load(canonical); ok {
		return true
	}
	_, ok := levelRegistry.Load(canonical)
	return ok
}

// RegisteredSubsystems returns every subsystem registered via RegisterSubsystem,
// sorted alphabetically by Name.
// Safe for concurrent use.
func RegisteredSubsystems() []SubsystemInfo {
	catalogMu.RLock()
	infos := make([]SubsystemInfo, 0, len(registeredCatalog))
	for name, desc := range registeredCatalog {
		infos = append(infos, SubsystemInfo{
			Name:        name,
			Description: desc,
		})
	}
	catalogMu.RUnlock()
	slices.SortFunc(infos, func(a, b SubsystemInfo) int {
		return strings.Compare(a.Name, b.Name)
	})
	return infos
}

// registerSubsystem records a canonical subsystem name for runtime discovery.
func registerSubsystem(name string) {
	canonical := CanonicalSubsystemName(name)
	if canonical == "" {
		return
	}
	subsystemNames.Store(canonical, true)
}

// Subsystems returns all known subsystem info, sorted alphabetically.
// Merges the startup catalog (RegisterSubsystem) with any runtime-created
// loggers (Logger, LazyLogger, PluginLogger).
func Subsystems() []SubsystemInfo {
	merged := make(map[string]string)
	catalogMu.RLock()
	maps.Copy(merged, registeredCatalog)
	catalogMu.RUnlock()
	subsystemNames.Range(func(key, _ any) bool {
		if name, ok := key.(string); ok {
			if _, exists := merged[name]; !exists {
				merged[name] = ""
			}
		}
		return true
	})
	infos := make([]SubsystemInfo, 0, len(merged))
	for name, desc := range merged {
		infos = append(infos, SubsystemInfo{
			Name:        name,
			Description: desc,
		})
	}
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
	levelWarning  = "warning"
	levelError    = "error"
)

// validLevelNames lists the words parseLevel accepts.
var validLevelNames = []string{levelDisabled, levelDebug, levelInfo, levelWarn, levelWarning, "err", levelError}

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

// runtimeLevelOverrides records levels explicitly changed via SetLevel so a
// catalog-registered lazy logger picks up a pre-fire runtime override and
// refreshRegisteredLevels preserves runtime levels across ApplySystemLogConfig
// calls until changed again, cleared by RestoreLevel, or restart.
var runtimeLevelOverrides sync.Map // map[string]slog.Level

// filterRegistry tracks subsystem names to their *filterHandler for runtime filter changes.
var filterRegistry sync.Map // map[string]*filterHandler

// getLogEnv returns the log level for a subsystem. The command line wins over
// the environment, and the environment over the configuration. Within each of
// them the most specific key wins: ze.log.bgp.fsm, then ze.log.bgp, then ze.log.
// At each level, checks dot, lowercase underscore, and uppercase underscore notation.
func getLogEnv(subsystem string) string {
	if v := lookupLogLevel(subsystem, env.HasCLI); v != "" {
		return v
	}
	if v := lookupLogLevel(subsystem, func(key string) bool { return !env.IsFromConfig(key) }); v != "" {
		return v
	}
	return lookupLogLevel(subsystem, func(string) bool { return true })
}

// lookupLogLevel returns the level of the most specific key of subsystem that
// holds one and that accept takes.
func lookupLogLevel(subsystem string, accept func(key string) bool) string {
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

		if v := env.Get(key); v != "" && accept(key) {
			return v
		}
	}

	return ""
}

// getSpecialEnv returns a special (non-hierarchical) env var value.
// Used for destination, source-address, and relay which do not use hierarchical lookup.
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
	subsystem = CanonicalSubsystemName(subsystem)
	registerSubsystem(subsystem)
	lvl := DefaultLevel
	if v := getLogEnv(subsystem); v != "" {
		parsed, ok := parseLevel(v)
		if !ok {
			return slog.New(discardHandler{})
		}
		lvl = parsed
	}
	if ov, ok := runtimeLevelOverrides.Load(subsystem); ok {
		if override, ok := ov.(slog.Level); ok {
			lvl = override
		}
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
// Subsystem names are canonicalized via CanonicalSubsystemName (hyphens to dots)
// so forked and in-process plugins emit identical subsystem attributes and
// respond to identical ze.log.<subsystem> keys.
// Plugins ALWAYS write to stderr (stdout = protocol messages).
func PluginLogger(subsystem, cliLevel string) *slog.Logger {
	subsystem = CanonicalSubsystemName(subsystem)
	registerSubsystem(subsystem)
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

// createHandler creates a slog.Handler routed through backoff, the shared
// LogRing (which also feeds the multi-host syslog dispatcher), and the active
// console/kmsg output streams configured by system { log { ... } }.
func createHandler(level slog.Leveler, _ string) slog.Handler {
	reconcileBootstrapSyslog()
	return newBackoffHandler(newRingHandler(newDynamicOutputHandler(level), globalLogRing))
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
	canonical := CanonicalSubsystemName(subsystem)
	registerSubsystem(canonical)
	var logger *slog.Logger
	var once sync.Once
	return func() *slog.Logger {
		once.Do(func() {
			logger = Logger(canonical) // Logger() handles registration
		})
		return logger
	}
}

// LazyLoggerWithDesc registers subsystem and description in the startup
// subsystem catalog and returns a lazy logger for the canonical subsystem name.
func LazyLoggerWithDesc(subsystem, description string) func() *slog.Logger {
	canonical := CanonicalSubsystemName(subsystem)
	RegisterSubsystem(canonical, description)
	return LazyLogger(canonical)
}

// LoggerWithDesc registers subsystem and description in the startup subsystem
// catalog and returns a logger for the canonical subsystem name.
func LoggerWithDesc(subsystem, description string) *slog.Logger {
	canonical := CanonicalSubsystemName(subsystem)
	RegisterSubsystem(canonical, description)
	return Logger(canonical)
}

// EffectiveLevel returns the active log level word for subsystem: the live
// runtime level if registered in levelRegistry, otherwise the level resolved
// from the ze.log.<subsystem> hierarchy (defaulting to "warn").
func EffectiveLevel(subsystem string) string {
	canonical := CanonicalSubsystemName(subsystem)
	if val, ok := levelRegistry.Load(canonical); ok {
		if lv, ok := val.(*slog.LevelVar); ok {
			return levelString(lv.Level())
		}
	}
	if v := getLogEnv(canonical); v != "" {
		if parsed, ok := parseLevel(v); ok {
			return levelString(parsed)
		}
		return levelDisabled
	}
	return levelString(DefaultLevel)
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
	subsystem = CanonicalSubsystemName(subsystem)
	lvl, ok := parseLevel(level)
	if !ok {
		return fmt.Errorf("invalid level %q (valid: %s)", level, textbuf.Join(validLevelNames, ", "))
	}

	if val, ok := levelRegistry.Load(subsystem); ok {
		if lv, ok := val.(*slog.LevelVar); ok {
			runtimeLevelOverrides.Store(subsystem, lvl)
			setSubsystemLevel(subsystem, lv, lvl)
			return nil
		}
	}

	if !isKnownSubsystem(subsystem) {
		return fmt.Errorf("unknown subsystem: %s", subsystem)
	}

	lv := &slog.LevelVar{}
	lv.Set(lvl)
	levelRegistry.Store(subsystem, lv)
	runtimeLevelOverrides.Store(subsystem, lvl)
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
	val, ok := filterRegistry.Load(CanonicalSubsystemName(subsystem))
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
	val, ok := filterRegistry.Load(CanonicalSubsystemName(subsystem))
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
	val, ok := filterRegistry.Load(CanonicalSubsystemName(subsystem))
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
	runtimeLevelOverrides.Range(func(key, _ any) bool {
		runtimeLevelOverrides.Delete(key)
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
