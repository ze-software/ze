// Design: docs/architecture/update-building.md -- selected output in Adj-RIB-Out.
// Related: selected_write.go -- authenticated selected transaction.
package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin"
)

// selectedOutput belongs to one current Adj-RIB-Out entry, never a tombstone.
// Its zero value denotes an entry written by another output rail. key is the
// original selection's native identity, before a destination policy edits it.
type selectedOutput struct {
	owner    plugin.SelectedOwner
	key      fwdPathKey
	revision uint64
	attempt  uint64
	kind     filterapi.ExportKind
}

// selectedSlots keeps the usual one output slot inline. Only a policy that
// emits several paths for one selected key needs a slice. This derived index
// has exactly the lifetime and population of its current Adj-RIB-Out entries.
type selectedSlots struct {
	first adjOutKey
	rest  []adjOutKey
}

// setSelected MUST run under table.mu beside setOwner, before an old entry can
// be returned to the table's slot pool. A nonselected replacement drops its
// predecessor's index membership in the same final writer transaction.
func (table *adjRIBOut) setSelected(key adjOutKey, entry *adjRIBOutRoute, next selectedOutput) {
	if entry.hasSelection() {
		table.dropSelected(key, entry.selection.key)
	}
	entry.setSelection(next)
	if next.owner.Done() == nil {
		return
	}
	if table.selectedPaths == nil {
		table.selectedPaths = make(map[fwdPathKey]selectedSlots)
	}
	slots, found := table.selectedPaths[next.key]
	if !found {
		table.selectedPaths[next.key] = selectedSlots{first: key}
		return
	}
	slots.rest = append(slots.rest, key)
	table.selectedPaths[next.key] = slots
}

func (table *adjRIBOut) dropSelected(key adjOutKey, original fwdPathKey) {
	slots, found := table.selectedPaths[original]
	if !found {
		return
	}
	if slots.first == key {
		if len(slots.rest) == 0 {
			delete(table.selectedPaths, original)
			return
		}
		slots.first = slots.rest[len(slots.rest)-1]
		slots.rest[len(slots.rest)-1] = adjOutKey{}
		slots.rest = slots.rest[:len(slots.rest)-1]
		table.selectedPaths[original] = slots
		return
	}
	for i, candidate := range slots.rest {
		if candidate != key {
			continue
		}
		slots.rest[i] = slots.rest[len(slots.rest)-1]
		slots.rest[len(slots.rest)-1] = adjOutKey{}
		slots.rest = slots.rest[:len(slots.rest)-1]
		table.selectedPaths[original] = slots
		return
	}
}

// hasSelectedPath reports whether the Adj-RIB-Out currently advertises any
// selected route for original. Safe for concurrent use.
func (table *adjRIBOut) hasSelectedPath(original fwdPathKey) bool {
	table.mu.Lock()
	defer table.mu.Unlock()
	_, found := table.selectedPaths[original]
	return found
}

// checkSelectedRevision fences an older request before it can write any
// output. Policy can move a route to a different final slot, so the check
// covers every surviving slot for this owner's original native selection.
// A new session or selecting incarnation can start its own revision sequence.
func (table *adjRIBOut) checkSelectedRevision(session *Session, work *selectedWrite) error {
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.session != session {
		return nil
	}
	slots, found := table.selectedPaths[work.output.key]
	// refuse-by-default: guards writeSelected -- the first selection has no installed revision to supersede
	if !found {
		return nil
	}
	for i := -1; i < len(slots.rest); i++ {
		key := slots.first
		if i >= 0 {
			key = slots.rest[i]
		}
		entry := table.routes[key]
		if entry == nil {
			return errAdjOutProvenance
		}
		if !entry.hasSelection() {
			continue
		}
		if work.owns(*entry.selection) {
			if entry.selection.revision > work.output.revision {
				return errSelectedRevision
			}
		}
	}
	return nil
}
