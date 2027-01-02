// Design: docs/architecture/pool-architecture.md -- the attribute tables of the process, and marked reads
// Related: attributes.go -- the tables of the attributes
// Related: labels.go -- references to label stacks
// Related: sentblock.go -- references to sent attribute blocks

package pool

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// tables holds every attribute table of this plugin process. All network
// instances share them.
var tables = attrtable.NewGroup()

// Mark begins a marked read of stored attributes, labels or sent blocks. The
// caller MUST take it before the route it reads, MUST defer End on the result,
// and MUST end it before anything that can wait (attrtable.Mark).
func Mark(kind attrtable.ReaderKind) attrtable.Mark {
	return tables.Mark(kind)
}

// AllNamedPools lists every table of the process, by name. `show metrics pool`
// and the ze_attr_pool_* gauges read it. It is the group itself, so a table
// cannot be made and be missing here. The package storage makes two of them: a
// program that shows the list links it.
func AllNamedPools() []attrtable.Table {
	all := tables.Tables()
	slices.SortFunc(all, func(a, b attrtable.Table) int { return cmp.Compare(a.Name(), b.Name()) })
	return all
}

// StartWorker starts the one worker that frees what waits in the tables. The
// caller MUST stop it after the last release (attrtable.Group.StartWorker).
func StartWorker(conf attrtable.WorkerConfig) (*attrtable.Worker, error) {
	return tables.StartWorker(conf)
}

// MakePaths makes the table of AS paths. judge answers for a path that is no
// single AS_SEQUENCE (attrtable.NewPaths). Only the package storage calls it,
// once, because the rule for such a path is there.
func MakePaths(judge func(path []byte) attrtable.PathFacts) *attrtable.Paths {
	return attrtable.NewPaths(tables, "as-path", judge)
}

// MakeLists makes the table of attribute lists, and giveBack is what
// attrtable.NewLists asks for. Only the package storage calls it, once, because
// the list is its own.
func MakeLists[L comparable](giveBack func(L)) *attrtable.Lists[L] {
	return attrtable.NewLists(tables, "attribute-list", giveBack)
}

// DrainForTest frees everything that waits, and answers how many entries are
// left because a reader can still see them.
func DrainForTest() int { return tables.DrainForTest() }

// SettleForTest brings the tables to what they hold at rest, and answers false
// when a reader prevents it.
func SettleForTest() bool { return tables.SettleForTest() }

// release gives one reference back. One that names none has nothing to give
// back. The table refuses a wrong one, changes nothing and logs it, and no
// caller can repair that, so there is no answer.
func release[K any](table *attrtable.Values[K], ref attrtable.ValueRef[K]) {
	if ref.IsNone() {
		return
	}
	table.Release(ref) //nolint:errcheck // the table logs a wrong reference itself
}
