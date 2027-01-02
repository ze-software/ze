// Design: docs/architecture/config/environment.md — centralized env var lookup
// Detail: registry.go — env var registration and entry listing
// Detail: cli_layer.go -- CLI override layer, derived flag names, and startup env scan
//
// Package env provides centralized environment variable lookup for Ze.
//
// Lookup is case-insensitive and separator-agnostic: a dot, an underscore and a
// hyphen are one separator. Any of these set the same var, and a dotted
// spelling wins when several are set:
//   - ze.plugin.hub.host
//   - ze_plugin_hub_host
//   - ZE_PLUGIN_HUB_HOST
//   - ZE_plUGin_HUB_host
//
// All keys are normalized to lowercase underscores for matching, so every
// registered key has an underscore spelling a shell carries (ShellSafe).
// A cache is built from os.Environ() on first access and updated via Set().
// Callers always pass the dot-notation key.
//
// Example:
//
//	env.Get("ze.plugin.hub.host")  // finds any case/separator variant
package env

import (
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// startupEnviron captures os.Environ() at package init before any Get call
// can clear Secret keys from the OS environment via clearSecretFromEnv.
// ResetCache refreshes it for tests that mutate the environment with t.Setenv.
var (
	startupMu      sync.RWMutex
	startupEnviron = os.Environ()
)

// StartupEnviron returns a copy of the OS environment captured before the first
// Get call cleared any Secret variables. It leaves package state unchanged.
// Safe for concurrent use.
func StartupEnviron() []string {
	startupMu.RLock()
	defer startupMu.RUnlock()
	return slices.Clone(startupEnviron)
}

// cache maps normalized keys (lowercase underscores) to values.
// Built lazily from os.Environ() on first access, updated by Set().
// Protected by cacheMu for concurrent Get/Set safety.
var (
	cache     map[string]string
	cacheOnce sync.Once
	cacheMu   sync.RWMutex
)

// fromConfig holds the normalized keys whose cached value SetFromConfig wrote.
// Bounded by the keys a configuration can set. Protected by cacheMu.
var fromConfig = make(map[string]bool)

// separators rewrites each character this package reads as a key separator to
// the underscore. The hyphen is one because a shell identifier holds neither a
// dot nor a hyphen: dash drops every inherited variable whose name is not an
// identifier, so while the hyphen was kept a hyphenated key had no spelling
// that reached a process started through /bin/sh -c.
var separators = strings.NewReplacer(".", "_", "-", "_")

// normalize converts any key form to lowercase underscores for cache lookup.
func normalize(key string) string {
	return strings.ToLower(separators.Replace(key))
}

// Normalize answers the name this package reads a variable under: lower case,
// with a dot, an underscore and a hyphen read as one separator. Two names that
// Normalize to one string are one key to Get. A caller outside this package
// that compares or keys variable names (a child environment it builds, a gate
// over test sources) uses it, so its reading cannot drift from Get's.
// Safe for concurrent use: it touches no package state.
func Normalize(name string) string {
	return normalize(name)
}

// zeNamespace is the normalized prefix of every ze key, the namespace whose
// shell spelling is upper case (ShellSafe).
const zeNamespace = "ze_"

// ShellSafe returns a child environment in which every ze key carries a name a
// shell passes on, so a process started through /bin/sh -c reads it.
//
// A plugin's run string is started by a shell, and dash drops every inherited
// variable whose name is not a shell identifier. The daemon's environment
// holds ze keys in the dotted spelling (Set writes it) and an operator may set
// one with a hyphen, so without this rewrite the plugin reads the key's
// default and says nothing.
//
// Each variable in the ze namespace becomes one entry under its upper-case
// underscore name, the ZE_ form ze documents. A spelling of a registered key
// in any other namespace that is not a shell identifier (exabgp.api.ack)
// becomes its lower-case underscore name, because ExaBGP reads a setting only
// under its dotted name or that name with each dot replaced by an underscore,
// in the case written (src/exabgp/environment/config.py, Environment.setup:
// rep_name = env_name.replace('.', '_')). A spelling of such a key that is
// already an identifier keeps its name and case: a registered upper-case alias
// (TIME, REV) reaches the child as the operator wrote it, never as time or rev.
// Entries with one normalized key become one entry, holding the value Get
// reads: a dotted spelling wins, then the last entry. That winning entry also
// supplies the shell spelling, so a dotted non-ze key cannot lose precedence
// to an identifier whose case the shell preserves. Every variable that is
// no key of this package passes unchanged, in its place. environ is left
// unchanged.
//
// A command-line override replaces the entry of its key, unless its value is a
// secret: that value is left out, and an entry of environ for the key stays.
func ShellSafe(environ []string) []string {
	childEnv := make([]string, 0, len(environ))
	slots := make(map[string]int)
	dotted := make(map[string]bool)
	for _, entry := range environ {
		name, value, named := strings.Cut(entry, "=")
		if !named {
			childEnv = append(childEnv, entry)
			continue
		}
		spelling, ours := shellName(name)
		if !ours {
			childEnv = append(childEnv, entry)
			continue
		}
		hasDot := strings.Contains(name, ".")
		renamed := spelling + "=" + value
		norm := normalize(name)
		slot, seen := slots[norm]
		if !seen {
			slots[norm] = len(childEnv)
			dotted[norm] = hasDot
			childEnv = append(childEnv, renamed)
			continue
		}
		if dotted[norm] && !hasDot {
			continue
		}
		childEnv[slot] = renamed
		dotted[norm] = dotted[norm] || hasDot
	}

	// Overlay non-secret CLI overrides so forked plugins observe the same
	// CLI > env precedence as the parent daemon without leaking daemon secrets.
	// A secret is a registered Secret key or one that SetCLISecret recorded.
	cliMu.RLock()
	if len(cliOverrides) > 0 {
		norms := make([]string, 0, len(cliOverrides))
		for norm := range cliOverrides {
			norms = append(norms, norm)
		}
		slices.Sort(norms)
		for _, norm := range norms {
			canonical := cliCanonicalKeys[norm]
			if IsSecret(canonical) {
				continue
			}
			if cliSecrets[norm] {
				continue
			}
			spelling := ShellName(canonical)
			renamed := spelling + "=" + cliOverrides[norm]
			if slot, seen := slots[norm]; seen {
				childEnv[slot] = renamed
				continue
			}
			slots[norm] = len(childEnv)
			childEnv = append(childEnv, renamed)
		}
	}
	cliMu.RUnlock()

	return childEnv
}

// shellName answers the name ShellSafe gives the variable name, and whether
// the variable is a key this package reads at all.
//
// A ze key answers its upper-case underscore form whatever its spelling. A
// registered key outside ze is renamed only when a shell would drop it, so an
// identifier spelling keeps its case: ExaBGP reads case-sensitively, and an
// upper-case alias lower-cased is a variable nobody reads.
func shellName(name string) (string, bool) {
	norm := normalize(name)
	if strings.HasPrefix(norm, zeNamespace) {
		return strings.ToUpper(norm), true
	}
	if !isRegisteredSpelling(norm) {
		return "", false
	}
	if isShellIdentifier(name) {
		return name, true
	}
	return norm, true
}

// isShellIdentifier answers whether name is a POSIX shell variable name, the
// only kind of name dash keeps in the environment it hands a child.
func isShellIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if letter {
			continue
		}
		if i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

// InNamespace answers whether an environment variable name sits inside a
// dotted key namespace, under any spelling of either.
//
// It exists because a caller that decides something about a variable MUST
// decide it by the same reading this package does. Get matches case-insensitively
// and treats a dot, an underscore and a hyphen as one separator, and Set writes the
// canonical DOT spelling into the OS environment, so a caller comparing raw
// names against "ZE_PLUGIN_" answers no for "ze.plugin.hub.token" while Get
// still reads that variable. The guarantee then covers one spelling and the
// value arrives under the other (ai/rules/principles.md).
//
// namespace is a dotted key prefix, "ze.plugin." for every plugin variable.
func InNamespace(name, namespace string) bool {
	return strings.HasPrefix(normalize(name), normalize(namespace))
}

// Without returns a child environment with every case/separator spelling of
// keys removed. It leaves environ unchanged. Keys are exact names, not prefixes;
// callers MUST name distinct registered aliases too when excluding those.
func Without(environ []string, keys ...string) []string {
	norms := make(map[string]bool, len(keys))
	for _, key := range keys {
		norms[normalize(key)] = true
	}
	kept := make([]string, 0, len(environ))
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if !norms[normalize(name)] {
			kept = append(kept, entry)
		}
	}
	return kept
}

// ensureCache populates the cache from os.Environ() on first call.
//
// When several spellings of one key are set, a dotted spelling wins over one
// without a dot, whatever their order in the environment. That is ExaBGP's
// reading of its own settings (src/exabgp/environment/config.py,
// Environment.setup: "Priority: env var (dot) > env var (underscore) > INI
// file > default"), and the dotted form is the one Set writes.
func ensureCache() {
	cacheOnce.Do(func() {
		cache = effectiveValues(os.Environ())
	})
}

// effectiveValues maps each normalized key in environ to the value Get reads
// for it: a dotted spelling wins over one without a dot, whatever their order,
// and among spellings of one kind the last entry wins. The cache and LookupIn
// both read through it, so the two cannot answer one environment differently.
func effectiveValues(environ []string) map[string]string {
	values := make(map[string]string)
	dotted := make(map[string]bool)
	for _, entry := range environ {
		envKey, envVal, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		norm := normalize(envKey)
		hasDot := strings.Contains(envKey, ".")
		if dotted[norm] && !hasDot {
			continue
		}
		values[norm] = envVal
		dotted[norm] = dotted[norm] || hasDot
	}
	return values
}

// LookupIn answers the value a process started with environ reads for key
// through Get: any case and separator spelling, a dotted one winning. It reads
// a CHILD's environment, so key need not be registered in this process; the
// child's own registry owns it. A key environ does not carry answers empty.
// Safe for concurrent use: it touches no package state.
func LookupIn(environ []string, key string) string {
	return effectiveValues(environ)[normalize(key)]
}

// WithDefaults returns environ followed by each entry of defaults whose key
// environ gives no value, read as Get reads it: any case and separator
// spelling, and a key set to the empty string counts as not set. It is the
// precedence a config's `environment` block has under the operator's own
// environment (the process environment wins), applied to an environment that
// is built and never to this process: Set followed by os.Environ answers the
// same values for the process itself.
//
// defaults holds "key=value" entries under the canonical dotted key, in the
// order they would be set; a key named twice keeps its first value. A default
// is appended after every entry of environ and in its dotted spelling, so it
// is the value ShellSafe and LookupIn then read for that key. environ and
// defaults are left unchanged. Safe for concurrent use: it touches no package
// state.
func WithDefaults(environ, defaults []string) []string {
	if len(defaults) == 0 {
		return environ
	}
	values := effectiveValues(environ)
	filled := make([]string, len(environ), len(environ)+len(defaults))
	copy(filled, environ)
	for _, entry := range defaults {
		key, value, named := strings.Cut(entry, "=")
		if !named {
			panic("BUG: env.WithDefaults was given a default that is not key=value: " + entry)
		}
		norm := normalize(key)
		if values[norm] != "" {
			continue
		}
		if value == "" {
			continue
		}
		values[norm] = value
		filled = append(filled, entry)
	}
	return filled
}

// secretCleared tracks which Secret keys have already been cleared from OS env.
// Prevents repeated os.Unsetenv calls on subsequent Get() invocations.
// Protected by cacheMu.
var secretCleared = make(map[string]bool)

// Get returns the effective value of a Ze environment variable under
// CLI > env precedence.
// key is the canonical dot-notation form (e.g. "ze.plugin.hub.host").
// Aliases registered via EnvEntry.Aliases resolve to the canonical key.
// Matching is case-insensitive and treats dots, underscores and hyphens as equivalent.
// Aborts if the key was not registered via MustRegister (programming error).
// For vars registered with Secret: true, the first Get() clears the var from the
// OS environment (removes it from /proc/<pid>/environ). The value stays in cache.
func Get(key string) string {
	v, _ := Lookup(key)
	return v
}

// Lookup returns the effective value of a Ze environment variable under
// CLI > env precedence, and whether either layer explicitly set it.
// Aborts if key was not registered via MustRegister (programming error).
// For vars registered with Secret: true, the first Lookup clears the var from
// the OS environment while retaining the value in cache.
func Lookup(key string) (string, bool) {
	canonical := resolveAlias(key)
	mustBeRegistered(canonical)
	ensureCache()

	if cliVal, ok := lookupCLI(canonical); ok {
		if IsSecret(canonical) {
			cacheMu.Lock()
			if !secretCleared[canonical] {
				clearSecretFromEnv(canonical)
				secretCleared[canonical] = true
			}
			cacheMu.Unlock()
		}
		if cliVal != "" {
			warnDeprecated(canonical)
		}
		return cliVal, true
	}

	var v string
	var ok bool

	// For secret vars, use write lock to protect both cache read and secretCleared.
	if IsSecret(canonical) {
		cacheMu.Lock()
		v, ok = lookupCacheLocked(canonical, key)
		if !secretCleared[canonical] {
			clearSecretFromEnv(canonical)
			secretCleared[canonical] = true
		}
		cacheMu.Unlock()
	} else {
		cacheMu.RLock()
		v, ok = lookupCacheLocked(canonical, key)
		cacheMu.RUnlock()
	}

	if v != "" {
		warnDeprecated(canonical)
	}
	return v, ok
}

func lookupCacheLocked(canonical, rawKey string) (string, bool) {
	if v, ok := cache[normalize(canonical)]; ok {
		return v, true
	}
	if e, exists := registered[canonical]; exists {
		for _, alias := range e.Aliases {
			if v, ok := cache[normalize(alias)]; ok {
				return v, true
			}
		}
	}
	if rawKey != canonical {
		if v, ok := cache[normalize(rawKey)]; ok {
			return v, true
		}
	}
	return "", false
}

// Set updates a Ze environment variable in both the cache and os environment.
// key is the canonical dot-notation form. Other case/separator spellings are
// removed so a cache reset and a child process read the same canonical value.
// Aborts if the key was not registered via MustRegister (programming error).
func Set(key, value string) error {
	return set(key, value, false)
}

// SetFromConfig is Set for a value that came from the configuration file, and
// it records that origin. The OS environment holds the value either way, so
// without the record a later configuration cannot tell its own earlier value,
// which it replaces, from one the operator gave, which wins over it.
func SetFromConfig(key, value string) error {
	return set(key, value, true)
}

// IsFromConfig reports whether the environment value of key is the one
// SetFromConfig wrote last. A later Set, Unset or ResetCache ends that.
// Safe for concurrent use.
func IsFromConfig(key string) bool {
	norm := normalize(resolveAlias(key))
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	return fromConfig[norm]
}

// EnvironWithoutConfig returns the OS environment of this process without the
// values that SetFromConfig wrote. A process that replaces this one and reads
// the configuration itself takes this: with those values it would hold them for
// the operator's, and no later configuration could change them.
// Safe for concurrent use.
func EnvironWithoutConfig() []string {
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	return slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return fromConfig[normalize(name)]
	})
}

func set(key, value string, configured bool) error {
	canonical := resolveAlias(key)
	mustBeRegistered(canonical)
	ensureCache()
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if err := os.Setenv(canonical, value); err != nil {
		return err
	}
	norm := normalize(canonical)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if name == canonical {
			continue
		}
		if normalize(name) == norm {
			if err := os.Unsetenv(name); err != nil {
				return err
			}
		}
	}
	cache[norm] = value
	if configured {
		fromConfig[norm] = true
	} else {
		delete(fromConfig, norm)
	}
	return nil
}

// Unset removes every case/separator spelling of key (and its registered
// aliases) from both the OS environment and the cache. Aborts if key is not
// registered via MustRegister (programming error).
func Unset(key string) error {
	canonical := resolveAlias(key)
	mustBeRegistered(canonical)
	ensureCache()
	cacheMu.Lock()
	defer cacheMu.Unlock()
	norms := map[string]bool{normalize(canonical): true}
	if e, ok := registered[canonical]; ok {
		for _, alias := range e.Aliases {
			norms[normalize(alias)] = true
		}
	}
	var firstErr error
	for _, entry := range os.Environ() {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if norms[normalize(name)] {
			if err := os.Unsetenv(name); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	for norm := range norms {
		delete(cache, norm)
		delete(fromConfig, norm)
	}
	return firstErr
}

// SetInt sets an integer Ze environment variable.
func SetInt(key string, value int) error {
	return Set(key, strconv.Itoa(value))
}

// SetBool sets a boolean Ze environment variable ("true" or "false").
func SetBool(key string, value bool) error {
	return Set(key, strconv.FormatBool(value))
}

// fatalOut receives the fatal diagnostic that precedes os.Exit.
//
// It is NOT os.Stderr at the moment of the write. crashlog redirects stderr
// into a pipe that a reader goroutine drains, and that goroutine dies with the
// process: a message written to the pipe and followed by os.Exit is never read,
// so the operator sees an exit code and nothing else. crashlog calls
// SetFatalOutput with the descriptor it saved before the redirect, which stays
// the real stderr. The case that produced this: ze start aborted on an
// unregistered key and reported no reason (2026-08-05).
var (
	fatalOut   io.Writer = os.Stderr
	fatalOutMu sync.RWMutex
)

// SetFatalOutput directs the fatal diagnostic to w. crashlog calls it with the
// saved original stderr when it installs the crash-capture redirect.
func SetFatalOutput(w io.Writer) {
	if w == nil {
		return
	}
	fatalOutMu.Lock()
	fatalOut = w
	fatalOutMu.Unlock()
}

// writeFatal writes msg to the fatal output. The caller exits after it.
func writeFatal(msg string) {
	fatalOutMu.RLock()
	w := fatalOut
	fatalOutMu.RUnlock()
	io.WriteString(w, msg) //nolint:errcheck // pre-exit diagnostic
}

// mustBeRegistered aborts if key is not in the registry.
// This catches typos and ensures all env vars are documented.
func mustBeRegistered(key string) {
	if !IsRegistered(key) {
		// Unregistered env var is a programming error.
		// Use writeFatal + os.Exit since this package cannot import slogutil (circular).
		var tb textbuf.Buffer
		writeFatal(tb.Str("FATAL: env.Get called with unregistered key: ").Str(key).Byte('\n').Slice())
		os.Exit(2)
	}
}

// clearSecretFromEnv removes all OS environment forms of a dot-notation key.
// The value remains in the in-process cache for subsequent Get() calls.
func clearSecretFromEnv(dotKey string) {
	norms := map[string]bool{normalize(dotKey): true}
	if e, ok := registered[dotKey]; ok {
		for _, alias := range e.Aliases {
			norms[normalize(alias)] = true
		}
	}
	for _, entry := range os.Environ() {
		envKey, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if norms[normalize(envKey)] {
			_ = os.Unsetenv(envKey) //nolint:errcheck // best-effort cleanup
		}
	}
}

// ResetCache clears the cache, forcing a rebuild from os.Environ() on next access.
// Intended for tests that manipulate env vars via os.Setenv directly.
// Also resets the secret-cleared tracking so secrets are re-cleared on next Get().
func ResetCache() {
	cacheMu.Lock()
	cacheOnce = sync.Once{}
	cache = nil
	secretCleared = make(map[string]bool)
	fromConfig = make(map[string]bool)
	cacheMu.Unlock()

	deprecatedWarnedMu.Lock()
	deprecatedWarned = make(map[string]bool)
	deprecatedWarnedMu.Unlock()

	startupMu.Lock()
	startupEnviron = os.Environ()
	startupMu.Unlock()

	resetInvalidReads()
}

// GetInt returns an integer env var value, or defaultVal if unset or invalid.
// An invalid value is recorded with the default used (InvalidValues).
func GetInt(key string, defaultVal int) int {
	s := Get(key)
	if s == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		recordUnparsable(key, TypeInt, s, strconv.Itoa(defaultVal))
		return defaultVal
	}
	return v
}

// GetInt64 returns an int64 env var value, or defaultVal if unset or invalid.
// An invalid value is recorded with the default used (InvalidValues).
func GetInt64(key string, defaultVal int64) int64 {
	s := Get(key)
	if s == "" {
		return defaultVal
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		var tb textbuf.Buffer
		recordUnparsable(key, TypeInt64, s, tb.Int(defaultVal).String())
		return defaultVal
	}
	return v
}

// parseBool reads a boolean spelling, case-insensitive. True spellings:
// "true", "1", "yes", "on", "enable", "enabled". False spellings: "false",
// "0", "no", "off", "disable", "disabled". recognized is false for any other
// text, and value is then false and means nothing.
func parseBool(s string) (value, recognized bool) {
	switch strings.ToLower(s) {
	case "true", "1", "yes", "on", "enable", "enabled":
		return true, true
	case "false", "0", "no", "off", "disable", "disabled":
		return false, true
	}
	return false, false
}

// GetBool returns a boolean env var value, read by parseBool.
// Returns defaultVal if unset, empty, or not a recognized spelling; an
// unrecognized value is recorded with the default used (InvalidValues), where
// the doctor check doctor-env-invalid-value reports it.
func GetBool(key string, defaultVal bool) bool {
	s := Get(key)
	if s == "" {
		return defaultVal
	}
	v, recognized := parseBool(s)
	if !recognized {
		recordUnparsable(key, TypeBool, s, strconv.FormatBool(defaultVal))
		return defaultVal
	}
	return v
}

// IsEnabled returns true if the env var is set to an enabling value:
// "1", "true", "yes", "on", "enable", "enabled" (case-insensitive).
// Returns false if unset, empty, or any other value; a value that is not a
// boolean spelling is recorded with false as the value used (InvalidValues).
func IsEnabled(key string) bool {
	s := Get(key)
	if s == "" {
		return false
	}
	v, recognized := parseBool(s)
	if !recognized {
		recordUnparsable(key, TypeBool, s, strconv.FormatBool(false))
		return false
	}
	return v
}

// GetDuration returns a duration env var value, or defaultVal if unset or invalid.
// An invalid value is recorded with the default used (InvalidValues).
func GetDuration(key string, defaultVal time.Duration) time.Duration {
	s := Get(key)
	if s == "" {
		return defaultVal
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		recordUnparsable(key, TypeDuration, s, defaultVal.String())
		return defaultVal
	}
	return d
}
