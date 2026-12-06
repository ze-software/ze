// Design: docs/architecture/update-building.md -- selected output in Adj-RIB-Out.
// Related: selected_write.go -- authenticated selected transaction.
package reactor

import (
	"slices"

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
	dropPathIndex(table.selectedPaths, key, original)
}

func dropPathIndex(index map[fwdPathKey]selectedSlots, key adjOutKey, original fwdPathKey) {
	slots, found := index[original]
	if !found {
		return
	}
	if slots.first == key {
		if len(slots.rest) == 0 {
			delete(index, original)
			return
		}
		slots.first = slots.rest[len(slots.rest)-1]
		slots.rest[len(slots.rest)-1] = adjOutKey{}
		slots.rest = slots.rest[:len(slots.rest)-1]
		index[original] = slots
		return
	}
	for i, candidate := range slots.rest {
		if candidate != key {
			continue
		}
		slots.rest[i] = slots.rest[len(slots.rest)-1]
		slots.rest[len(slots.rest)-1] = adjOutKey{}
		slots.rest = slots.rest[:len(slots.rest)-1]
		index[original] = slots
		return
	}
}

// hasSelectedPath reports whether the Adj-RIB-Out currently advertises any
// selected route for original. Safe for concurrent use.
func (table *adjRIBOut) hasSelectedPath(original fwdPathKey) bool {
	table.mu.Lock()
	defer table.mu.Unlock()
	return table.hasSelectedPathLocked(original)
}

func (table *adjRIBOut) hasSelectedPathLocked(original fwdPathKey) bool {
	_, found := table.selectedPaths[original]
	return found
}

// checkSelectedRevision fences an older request before it can write any
// output. Policy can move a route to a different final slot, so the check
// covers every surviving slot for this owner's original native selection,
// including any direct-held slot that records this owner as displaced.
// A new session or selecting incarnation can start its own revision sequence.
func (table *adjRIBOut) checkSelectedRevision(session *Session, work *selectedWrite) error {
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.session != session {
		return nil
	}
	if slots, found := table.selectedPaths[work.output.key]; found {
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
	}
	if slots, found := table.displacedPaths[work.output.key]; found {
		for i := -1; i < len(slots.rest); i++ {
			key := slots.first
			if i >= 0 {
				key = slots.rest[i]
			}
			d, ok := table.displacedEntry(key)
			if !ok {
				continue
			}
			if work.output.owner.SameIncarnation(d.owner) {
				if d.revision > work.output.revision {
					return errSelectedRevision
				}
			}
		}
	}
	return nil
}

// setDisplacedRIB records that a direct-held slot displaced or held back sel.
// Caller MUST hold table.mu.
func (table *adjRIBOut) setDisplacedRIB(key adjOutKey, entry *adjRIBOutRoute, sel selectedOutput) {
	if entry == nil {
		return
	}
	if prev, ok := table.displaced[key]; ok {
		table.dropDisplaced(key, prev.key)
		delete(table.displaced, key)
	}
	if sel.owner.Done() == nil {
		return
	}
	if table.displaced == nil {
		table.displaced = make(map[adjOutKey]displacedRIBEntry)
	}
	table.displaced[key] = displacedRIBEntry{
		owner:    sel.owner,
		key:      sel.key,
		revision: sel.revision,
		attempt:  sel.attempt,
	}
	if table.displacedPaths == nil {
		table.displacedPaths = make(map[fwdPathKey]selectedSlots)
	}
	slots, found := table.displacedPaths[sel.key]
	if !found {
		table.displacedPaths[sel.key] = selectedSlots{first: key}
		return
	}
	if slots.first == key {
		return
	}
	if slices.Contains(slots.rest, key) {
		return
	}
	slots.rest = append(slots.rest, key)
	table.displacedPaths[sel.key] = slots
}

// clearDisplacedRIBLocked removes key's displaced-RIB record and index link.
// Caller MUST hold table.mu.
func (table *adjRIBOut) clearDisplacedRIBLocked(key adjOutKey) {
	if len(table.displaced) == 0 {
		return
	}
	d, ok := table.displaced[key]
	if !ok {
		return
	}
	table.dropDisplaced(key, d.key)
	delete(table.displaced, key)
}

func (table *adjRIBOut) dropDisplaced(key adjOutKey, original fwdPathKey) {
	dropPathIndex(table.displacedPaths, key, original)
}

// clearDisplacedForSelected clears displaced-RIB metadata on direct-held slots
// for work.output.key when the RIB withdraws the route (work.absent) or export
// policy denies it (no heldBack recorded for work.output.attempt). Writes
// nothing to the wire. Caller MUST hold writeMu and NOT table.mu.
func (table *adjRIBOut) clearDisplacedForSelected(session *Session, work *selectedWrite) error {
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.session != session {
		return nil
	}
	if slots, found := table.displacedPaths[work.output.key]; found {
		var toClear []adjOutKey
		for i := -1; i < len(slots.rest); i++ {
			key := slots.first
			if i >= 0 {
				key = slots.rest[i]
			}
			d, ok := table.displacedEntry(key)
			if !ok {
				continue
			}
			if !work.output.owner.SameIncarnation(d.owner) {
				continue
			}
			if d.revision > work.output.revision {
				return errSelectedRevision
			}
			if d.attempt == work.output.attempt {
				continue
			}
			toClear = append(toClear, key)
		}
		for _, key := range toClear {
			table.clearDisplacedRIBLocked(key)
			table.outputCut++
		}
	}
	return nil
}

// clearDisplacedOwnerLocked removes displaced-RIB metadata from every
// direct-held slot whose displaced owner matches the exiting owner.
// Caller MUST hold table.mu.
func (table *adjRIBOut) clearDisplacedOwnerLocked(owner plugin.SelectedOwner) {
	if len(table.displaced) == 0 {
		return
	}
	var toClear []adjOutKey
	for key, d := range table.displaced {
		if d.owner.Done() != nil && owner.SameIncarnation(d.owner) {
			toClear = append(toClear, key)
		}
	}
	for _, key := range toClear {
		table.clearDisplacedRIBLocked(key)
		table.outputCut++
	}
}
