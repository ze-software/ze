// Design: docs/architecture/config/environment.md — env var registry for CLI help
// Overview: env.go — centralized env var lookup

package env

import (
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The types an EnvEntry declares. InvalidValues judges a set value against
// every type but TypeString, which any text satisfies.
const (
	TypeBool     = "bool"
	TypeDuration = "duration"
	TypeInt      = "int"
	TypeInt64    = "int64"
	TypeString   = "string"
)

// EnvEntry describes a Ze environment variable for documentation/help output.
type EnvEntry struct {
	Key         string   // Canonical dot-notation key (e.g. "ze.plugin.hub.host")
	Type        string   // TypeString, TypeInt, TypeInt64, TypeBool or TypeDuration
	Default     string   // Default value ("" if required or no default)
	Description string   // One-line description
	Private     bool     // If true, hidden from "ze env list" and autocomplete
	Secret      bool     // If true, cleared from OS env after first Get() (value stays in cache)
	NoCLIFlag   bool     // If true, do not derive a CLI flag (for launcher-only keys like ze.version)
	Aliases     []string // Alternative keys that resolve to the same entry (e.g. YANG-aligned names)
	CLIAliases  []string // Additional GNU long flag spellings (e.g. "--server") besides derived --<kebab>
	Deprecated  string   // If non-empty, warn on first use and suggest this replacement key
}

// registered holds all known env var keys.
var registered = make(map[string]EnvEntry)

// aliases maps alternative keys to the canonical key they resolve to.
var aliases = make(map[string]string)

// prefixes holds prefix patterns from entries like "ze.log.<subsystem>".
// "ze.log.<subsystem>" -> prefix "ze.log." matches any key starting with "ze.log.".
var prefixes []string

var (
	deprecatedWarned   = make(map[string]bool)
	deprecatedWarnedMu sync.Mutex
)

// warnDeprecated prints a one-time warning to stderr if key is marked Deprecated.
func warnDeprecated(key string) {
	e, ok := registered[key]
	if !ok || e.Deprecated == "" {
		return
	}
	deprecatedWarnedMu.Lock()
	defer deprecatedWarnedMu.Unlock()
	if deprecatedWarned[key] {
		return
	}
	deprecatedWarned[key] = true
	var tb textbuf.Buffer
	tb.Str("WARNING: env var ").Str(key).Str(" is deprecated, use ").Str(e.Deprecated).Str(" instead\n").StdErr() //nolint:errcheck // diagnostic
}

// spellings maps the normalized spelling of every registered key and alias to
// the canonical key it reads. Get cannot tell two keys with one normalized
// spelling apart, so MustRegister refuses the second (validateSpellings).
var spellings = make(map[string]string)

// cliFlags maps every derived GNU long option and declared CLI alias to the
// canonical key that owns it. MustRegister refuses a second key claiming an
// already-owned flag or a reserved universal/dispatch flag.
var cliFlags = make(map[string]string)

// reservedCLIFlags lists the universal and dispatch options that no registered
// EnvEntry may shadow via derived name or CLIAliases.
var reservedCLIFlags = map[string]bool{
	"--help":             true,
	"--version":          true,
	"--extended-version": true,
	"--plugin":           true,
	"--web-only":         true,
	"--debug":            true,
	"--file":             true,
}

// MustRegister adds an env var entry to the registry.
// Called via package-level var initialization in each component.
// Panics when the key or an alias reads as the same variable as another key
// (such as "ze.a.b-c" beside "ze.a.b.c") or when its derived CLI flag or
// CLIAliases collide with another entry or a reserved universal flag.
func MustRegister(e EnvEntry) EnvEntry {
	// Validate every spelling, alias, and CLI flag before recording any state,
	// so a refused entry leaves no trace in the registry.
	validateSpellings(e)
	validateAliases(e)
	flags := entryCLIFlags(e)
	validateCLIFlags(e, flags)

	recordSpellings(e)
	recordCLIFlags(e, flags)
	registered[e.Key] = e

	for _, alias := range e.Aliases {
		aliases[alias] = e.Key
	}

	// If key contains angle brackets, extract the prefix for pattern matching.
	if idx := strings.Index(e.Key, "<"); idx > 0 {
		prefixes = append(prefixes, e.Key[:idx])
	}

	return e
}

func validateSpellings(e EnvEntry) {
	names := append([]string{e.Key}, e.Aliases...)
	for _, spelling := range names {
		owner, claimed := spellings[normalize(spelling)]
		if !claimed {
			continue
		}
		if owner != e.Key {
			panic("BUG: env key " + spelling + " reads as the same variable as " + owner +
				": lookup treats dots, underscores and hyphens as one separator, rename one")
		}
	}
}

func recordSpellings(e EnvEntry) {
	names := append([]string{e.Key}, e.Aliases...)
	for _, spelling := range names {
		spellings[normalize(spelling)] = e.Key
	}
}

func validateAliases(e EnvEntry) {
	for _, alias := range e.Aliases {
		if _, exists := registered[alias]; exists {
			panic("BUG: env alias collides with registered key")
		}
		prev, exists := aliases[alias]
		if exists && prev != e.Key {
			panic("BUG: env alias already registered for another key")
		}
	}
}

const cliFlagNegatePrefix = "--no-"

// entryCLIFlags returns all GNU long flag spellings claimed by e: its derived
// --<kebab> flag (unless NoCLIFlag or a "<...>" template key), any declared
// CLIAliases, and the "--no-<name>" negations for TypeBool entries.
func entryCLIFlags(e EnvEntry) []string {
	flags := make([]string, 0, 2+len(e.CLIAliases)*2)
	if !e.NoCLIFlag {
		if derived := CLIFlagName(e.Key); derived != "" {
			flags = append(flags, derived)
			if e.Type == TypeBool {
				flags = append(flags, cliFlagNegatePrefix+strings.TrimPrefix(derived, "--"))
			}
		}
	}
	for _, alias := range e.CLIAliases {
		if alias == "" {
			continue
		}
		flags = append(flags, alias)
		if e.Type == TypeBool && !strings.HasPrefix(alias, cliFlagNegatePrefix) {
			flags = append(flags, cliFlagNegatePrefix+strings.TrimPrefix(alias, "--"))
		}
	}
	return flags
}

func validateCLIFlags(e EnvEntry, flags []string) {
	for _, flag := range flags {
		if reservedCLIFlags[flag] {
			panic("BUG: env key " + e.Key + " CLI flag " + flag + " collides with reserved universal flag")
		}
		owner, claimed := cliFlags[flag]
		if !claimed {
			continue
		}
		if owner != e.Key {
			panic("BUG: env key " + e.Key + " CLI flag " + flag + " collides with " + owner)
		}
	}
}

func recordCLIFlags(e EnvEntry, flags []string) {
	for _, flag := range flags {
		cliFlags[flag] = e.Key
	}
}

// isRegisteredSpelling answers whether a normalized variable name is a
// registered key, an alias or a name under a registered prefix pattern.
func isRegisteredSpelling(norm string) bool {
	if _, ok := spellings[norm]; ok {
		return true
	}
	for _, p := range prefixes {
		if strings.HasPrefix(norm, normalize(p)) {
			return true
		}
	}
	return false
}

// resolveAlias returns the canonical key if key is an alias, otherwise returns key unchanged.
func resolveAlias(key string) string {
	if canonical, ok := aliases[key]; ok {
		return canonical
	}
	return key
}

// IsRegistered returns true if the key matches a registered entry, alias, or prefix pattern.
func IsRegistered(key string) bool {
	if _, ok := registered[key]; ok {
		return true
	}
	if _, ok := aliases[key]; ok {
		return true
	}
	for _, p := range prefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// Entries returns public registered env var entries (unordered).
// Private entries are excluded from listing and autocomplete.
func Entries() []EnvEntry {
	result := make([]EnvEntry, 0, len(registered))
	for _, e := range registered {
		if !e.Private {
			result = append(result, e)
		}
	}
	return result
}

// IsSecret returns true if the key is registered with Secret: true.
func IsSecret(key string) bool {
	e, ok := registered[key]
	return ok && e.Secret
}

// AllEntries returns all registered env var entries including private ones (unordered).
func AllEntries() []EnvEntry {
	result := make([]EnvEntry, 0, len(registered))
	for _, e := range registered {
		result = append(result, e)
	}
	return result
}
