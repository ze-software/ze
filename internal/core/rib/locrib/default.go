// Design: docs/architecture/rib/unified-locrib.md -- the process-wide Loc-RIB
// Related: manager.go -- the RIB type returned by Default
// Related: table_set.go -- the TableSet type returned by DefaultTables

package locrib

import (
	"sync"

	"github.com/ze-software/ze/internal/core/env"
)

var (
	defaultOnce   sync.Once
	defaultTables *TableSet
)

// DefaultTables returns the process-wide set of Loc-RIBs, one per route table,
// shared by in-process plugins. Lazy-initialized on first call; all subsequent
// callers see the same *TableSet. A caller that installs or reads routes of the
// main table alone uses Default.
//
// Returns nil in forked plugin subprocesses. The detection reads the
// per-plugin auth token the engine sets only when spawning a subprocess;
// returning nil there avoids installing a private singleton that no other
// plugin could reach, which would silently starve Loc-RIB-backed code paths
// (e.g. sysrib's OnChange subscription).
func DefaultTables() *TableSet {
	defaultOnce.Do(func() {
		if env.Get("ze.plugin.hub.token") != "" {
			return
		}
		defaultTables = NewTableSet()
	})
	return defaultTables
}

// Default returns the main table's Loc-RIB of the process-wide set, shared by
// in-process plugins (BGP, sysrib, OSPF, static, ...). All callers see the same
// *RIB. Returns nil in forked plugin subprocesses, where DefaultTables does.
//
// Callers wire it unconditionally:
//
//	r.SetLocRIB(locrib.Default())   // nil selects the caller's subprocess transport
func Default() *RIB {
	tables := DefaultTables()
	if tables == nil {
		return nil
	}
	return tables.Main()
}
