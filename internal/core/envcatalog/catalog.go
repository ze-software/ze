// Design: docs/architecture/config/environment.md -- shared env catalog
// Overview: catalog_test.go -- unit tests
// Related: ../env/registry.go -- authoritative env entry source
// Related: ../slogutil/slogutil.go -- concrete log subsystem source

package envcatalog

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type CatalogEntry struct {
	Key         string
	CLIFlag     string
	Type        string
	Description string
}

// VisibleEntries returns all public env keys sorted by key, including
// concrete ze.log.<subsystem> rows expanded from slogutil.RegisteredSubsystems()
// merged with runtime slogutil.Subsystems().
// Private entries and angle-bracket template keys are excluded.
func VisibleEntries() []CatalogEntry {
	raw := env.Entries()
	subs := slogutil.Subsystems()
	entries := make([]CatalogEntry, 0, len(raw)+len(subs))
	seen := make(map[string]bool, len(raw)+len(subs))
	private := make(map[string]bool)
	for _, e := range env.AllEntries() {
		if e.Private {
			private[e.Key] = true
		}
	}

	var tb textbuf.Buffer

	for _, e := range raw {
		if strings.ContainsRune(e.Key, '<') {
			continue
		}
		flagName := ""
		if !e.NoCLIFlag {
			flagName = env.CLIFlagName(e.Key)
		}
		entries = append(entries, CatalogEntry{
			Key:         e.Key,
			CLIFlag:     flagName,
			Type:        e.Type,
			Description: e.Description,
		})
		seen[e.Key] = true
	}

	for _, sub := range subs {
		key := tb.Reset().Str("ze.log.").Str(sub.Name).String()
		if seen[key] {
			continue
		}
		if private[key] {
			continue
		}
		desc := sub.Description
		if desc == "" {
			desc = tb.Reset().Str("Log level for ").Str(sub.Name).String()
		}
		entries = append(entries, CatalogEntry{
			Key:         key,
			CLIFlag:     env.CLIFlagName(key),
			Type:        "string",
			Description: desc,
		})
		seen[key] = true
	}

	slices.SortFunc(entries, func(a, b CatalogEntry) int {
		return strings.Compare(a.Key, b.Key)
	})
	return entries
}

// LookupLogSubsystem resolves a concrete ze.log.<subsystem> key to
// its SubsystemInfo from slogutil's startup and runtime subsystem catalog.
// Returns false if the key does not start with "ze.log." or does not match
// a registered subsystem.
func LookupLogSubsystem(key string) (slogutil.SubsystemInfo, bool) {
	name, ok := strings.CutPrefix(key, "ze.log.")
	if !ok || name == "" {
		return slogutil.SubsystemInfo{}, false
	}
	canonical := slogutil.CanonicalSubsystemName(name)
	for _, sub := range slogutil.Subsystems() {
		if sub.Name == canonical {
			return sub, true
		}
	}
	return slogutil.SubsystemInfo{}, false
}
