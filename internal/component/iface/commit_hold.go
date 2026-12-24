// Design: docs/architecture/config/apply-ordering.md -- a commit that fails or is cut off gives back what it cost
// Related: adoption.go -- the record that is stored and ended here
// Related: adoption_store.go -- the stored form of the record, and the start that reads it
// Related: adopted.go -- giveBackHeld, what a refused commit gives back
// Related: lease_routes.go -- the routes that wait for a lease, which end when a commit begins
// Related: register.go -- the operations and the end of a reload, which call open and end

package iface

import (
	"errors"
	"strings"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

// commitHold is one commit, from before its first change to the kernel until its reload is over.
type commitHold struct {
	origin        tx.ReloadOrigin
	next, running *ifaceConfig
	// record is the one that the commit found, and following the one once next is applied.
	record, following *adoptionRecord
	// stored says that following was stored before the first change, and superseded that another
	// commit began since: the stored record is of that one.
	stored, superseded bool
	// cut says that an undo of the commit never ran.
	cut bool
}

// holdCommit stores what the commit of next takes over, for a daemon that stops in the middle of
// it. It MUST run before the first change to the kernel, and the caller MUST call end when the
// reload is over.
//
// A config that comes back stores nothing before it is back: a start needs the record of the
// window until then.
func holdCommit(origin tx.ReloadOrigin, next, running *ifaceConfig) *commitHold {
	record := adoptions.Load()
	h := &commitHold{origin: origin, next: next, running: running, record: record, following: record.after(origin, next)}
	if origin.Cause == tx.ReloadRejected {
		return h
	}
	if !h.following.inWindow() {
		return h
	}
	h.following.startsFrom(running)
	h.following.store()
	h.stored = true
	return h
}

// end settles the stored record once the reload is over. When it was not accepted, each device
// first gets back what no undo writes, whichever operation failed: a route goes with an address,
// and the undo of that operation writes the address only.
//
// A device that does not get all back is a warning and no answer. The engine keeps the error of a
// reload that ended, and refuses every later one for it, also the one that brings the config from
// before a window back.
func (h *commitHold) end(accepted bool, b Backend) {
	if accepted {
		if h.superseded {
			return
		}
		if h.stored {
			h.following = h.following.settle(b)
		}
		h.following.store()
		return
	}
	if h.cut {
		loggerPtr.Load().Warn("iface config: the commit was cut off before its undo was over, so Ze gives the interfaces back what it can",
			"code", codeDoctorIfaceNotGivenBack, "fix", "ze show interface")
	}
	if b != nil {
		warnNotGivenBack("iface config: the commit was refused, and an interface did not get all it had before it",
			h.next.giveBackHeld(h.running, b))
	}
	if h.cut {
		if h.stored {
			keepWindow() // The kernel can still have a part of the commit.
		}
		return
	}
	if h.stored {
		h.record.store()
	}
}

// oweUndo records that an operation of the commit was not undone, because of cause, a missing
// answer. The running config is then owed, and its apply removes what the operation left. h can
// be nil: such a reload has no interface config. An undo that is owed already is of this
// commit, and covers this operation: the one of an earlier commit ended first
// (settleOwedUndo).
func (h *commitHold) oweUndo(cause error) (owed bool) {
	if undoIsOwed() {
		return true
	}
	if h == nil {
		return false
	}
	if h.next.changesBackend(h.running) {
		return false
	}
	oweUndo(h.running, h.next)
	reportUndoOwed(cause, undoOwedFixFor(h.running))
	return true
}

// finishUndo is oweUndo in a rollback. It also applies the running config now, unless VPP is
// silent: the connection can be a new one to the same process, which the step of the operation
// does not use. It answers nil when that config is back.
func (h *commitHold) finishUndo(cause error) error {
	if !h.oweUndo(cause) {
		return cause
	}
	if errors.Is(cause, ErrBackendTimeout) {
		return cause
	}
	b := GetBackend()
	if b == nil {
		return cause
	}
	if errs, _ := applyOwedConfig(b); len(errs) > 0 {
		return errors.Join(cause, joinApplyErrors("interface rollback", errs))
	}
	return nil
}

// commitHolds has the hold of each reload that is not over, by its transaction. A section apply
// has no transaction ID, so its key is sectionReload.
type commitHolds map[string]*commitHold

// open answers the hold of the reload id. The first call makes it. It answers nil for a reload
// that has no interface config to apply.
func (holds commitHolds) open(id string, origin tx.ReloadOrigin, next, running *ifaceConfig) *commitHold {
	if hold := holds[id]; hold != nil {
		return hold
	}
	if next == nil {
		return nil
	}
	routesForLease.drop()
	addressesOwed.begin(next)
	hold := holdCommit(origin, next, running)
	for _, older := range holds {
		older.superseded = true
	}
	holds[id] = hold
	return hold
}

// cutOff marks the hold of a refused reload whose undo never ran, which is what a stop of Ze in
// the middle of a commit does, and an undo that ran out of time. section says that no rollback of
// a section apply came. The caller MUST call it before end.
func (holds commitHolds) cutOff(reload otherOperations, section bool) {
	if hold := holds[sectionReload]; hold != nil {
		hold.cut = section
	}
	hold := holds[reload.txID]
	if hold == nil {
		return
	}
	for key := range reload.journals {
		if strings.HasPrefix(key, operationJournalKey(reload.txID, "")) {
			hold.cut = true
			return
		}
	}
}

// end ends the hold of the reload id, and the one of a section apply: it is over with the reload
// that ends next.
func (holds commitHolds) end(id string, accepted bool, b Backend) {
	for _, key := range []string{id, sectionReload} {
		hold := holds[key]
		if hold == nil {
			continue
		}
		delete(holds, key)
		if !hold.superseded { // Otherwise the addresses are those of a later commit.
			addressesOwed.end()
		}
		hold.end(accepted, b)
	}
}
