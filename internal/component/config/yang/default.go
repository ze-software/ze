// Design: docs/architecture/config/yang-config-design.md -- the linked process schema.

package yang

import (
	"slices"
	"sync"
)

// DefaultLoader returns the checked built-in schema, joined to external
// contributions after publication. Readers share immutable values.
func DefaultLoader() (*Resolved, error) {
	defaultSchema.mu.Lock()
	defer defaultSchema.mu.Unlock()
	return moduleSetLocked()
}

// LinkRegisteredModules composes a fresh instance of the built-in schema.
// It is the uncached composition used to measure the first startup link.
func LinkRegisteredModules() (*Resolved, error) {
	return LinkWithBusParticipants(compiledModules, BusParticipantTargets())
}

type moduleSetEntry struct {
	busTargets []string
	schema     *Resolved
}

var defaultSchema struct {
	mu       sync.Mutex
	entry    moduleSetEntry
	fixture  *defaultSchemaFixture
	external *publishedModules
}

// moduleSetLocked answers the current linked schema. Participant discovery
// can add paths before a fixed set is published. The caller holds mu.
func moduleSetLocked() (*Resolved, error) {
	entry := &defaultSchema.entry
	if publishedModuleCountLocked() != 0 && entry.schema != nil {
		return entry.schema, nil
	}
	if fixture := defaultSchema.fixture; fixture != nil {
		return fixture.schema, fixture.err
	}
	targets := BusParticipantTargets()
	if entry.schema != nil && slices.Equal(entry.busTargets, targets) {
		return entry.schema, nil
	}
	schema, err := LinkWithBusParticipants(compiledModules, targets)
	if err != nil {
		panic("BUG: generated built-in YANG failed to link: " + err.Error())
	}
	*entry = moduleSetEntry{busTargets: targets, schema: schema}
	return schema, nil
}
