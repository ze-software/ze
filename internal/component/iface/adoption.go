// Design: docs/architecture/config/apply-ordering.md -- a config that comes back releases what was adopted
// Related: adopted.go -- what the kernel had before one commit, and how a device gets it again
// Related: commit_hold.go -- commitHold, which stores the record and ends it
// Related: settled.go -- what somebody removed after the commits, which does not come back
// Related: window_end.go -- the end of a window, which ends the record

package iface

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync/atomic"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// originUnknown is the cause of a section apply. The core asks for one when no root plans an
// operation, and does not say why the reload runs.
const originUnknown tx.ReloadCause = "unknown"

// adoption is what one or more commits found in the kernel, and what they named there.
type adoption struct {
	held heldInterfaces
	// added are the addresses the commits gave each device, and applied the devices whose link
	// settings they decided. named has these devices, and the ones the commits made too.
	added   map[string][]string
	applied map[string]bool
	named   map[string]bool
	// moved are the devices that the commits took from the instance where they were held.
	moved map[string]bool
	// strays are the devices of somebody else that were in a VRF device of Ze. Only giveBack
	// knows them (withStrays).
	strays map[string]bool
}

// adoptionOf answers what the commit of cfg takes over from held. infos is the listing that
// binds the network cards of cfg.
func adoptionOf(cfg *ifaceConfig, held heldInterfaces, infos []InterfaceInfo) *adoption {
	devices := cfg.bindDevices(infos)
	added, managed, _ := cfg.desiredState(devices)
	a := &adoption{held: held, added: added, applied: cfg.appliedDevices(devices), named: map[string]bool{}, moved: map[string]bool{}}
	for device := range added {
		a.named[device] = true
	}
	for device := range managed {
		a.named[device] = true
	}
	for device := range a.applied {
		a.named[device] = true
	}
	for _, instance := range cfg.Instances.Named() {
		if held.isForeignInstance(instance.Name) { // The commit marks it, sets it up and empties it.
			a.applied[instance.Name], a.named[instance.Name] = true, true
		}
	}
	layout := cfg.instanceLayout(devices)
	for device := range a.named {
		if held.has(device) && layout.places[device].Instance != held.instanceOf(device) {
			a.moved[device] = true
		}
	}
	return a
}

// withStrays answers a with its strays. The placement of a commit takes each one out of its
// instance and sets it down, though no config names it. kept are the devices of the config that
// runs, which decides those.
func (a *adoption) withStrays(kept map[string]bool) *adoption {
	after := *a
	after.strays = map[string]bool{}
	for device := range a.held {
		if kept[device] {
			continue
		}
		if a.held[device].owner != "" {
			continue // Its component decides it.
		}
		instance := a.held.instanceOf(device)
		if instance == "" {
			continue
		}
		if a.held.isForeignInstance(instance) {
			continue
		}
		after.strays[device] = true
	}
	return &after
}

// withoutMade answers a without the devices of made, which Ze made.
func (a *adoption) withoutMade(made map[string]string) *adoption {
	after := *a
	after.held = maps.Clone(a.held)
	maps.DeleteFunc(after.held, func(device string, _ heldInterface) bool { return made[device] != "" })
	return &after
}

// changes reports whether the commits can have changed device. A bond that changes its mode
// frees each port, also one that no config names.
func (a *adoption) changes(device string) bool {
	return a.named[device] || a.applied[a.held[device].master]
}

// with answers what a and the commit after it took over. A device that a did not change is as
// next found it. One that it did keeps what a found, and gets the addresses that somebody else
// gave it in between. What a made itself is not taken over.
func (a *adoption) with(next *adoption) *adoption {
	if a == nil {
		return next
	}
	if next == nil {
		return a
	}
	a = a.withoutRemoved(next.held)
	both := &adoption{
		held: maps.Clone(a.held), added: maps.Clone(a.added),
		applied: maps.Clone(a.applied), named: maps.Clone(a.named), moved: map[string]bool{},
	}
	maps.Copy(both.moved, a.moved)
	maps.Copy(both.moved, next.moved)
	maps.Copy(both.applied, next.applied)
	maps.Copy(both.named, next.named)
	for device, addrs := range next.added {
		both.added[device] = slices.Concat(a.added[device], addrs)
	}
	for device := range next.held {
		found := next.held[device]
		if !a.changes(device) {
			both.held[device] = found
			continue
		}
		before, known := a.held[device]
		if !known {
			continue
		}
		before.addrs, before.learned = slices.Clone(before.addrs), maps.Clone(before.learned)
		for _, cidr := range found.addrs {
			if slices.Contains(before.addrs, cidr) {
				continue
			}
			if slices.Contains(a.added[device], cidr) {
				continue
			}
			before.addrs = append(before.addrs, cidr)
			before.learned[cidr] = found.learned[cidr]
			if settings, special := found.settings[cidr]; special {
				before.settings = maps.Clone(before.settings)
				before.settings[cidr] = settings
			}
		}
		before.routes = slices.Clone(before.routes)
		for i := range found.routes {
			if !before.hasRoute(&found.routes[i]) {
				before.routes = append(before.routes, found.routes[i])
			}
		}
		both.held[device] = before
	}
	return both
}

// keepsInstance reports whether device is in a VRF device that somebody else made, and was in it
// before the commits. A config that comes back leaves both as they are.
func (a *adoption) keepsInstance(now heldInterfaces, device string) bool {
	if a == nil {
		return false
	}
	instance := a.held.instanceOf(device)
	return instance != "" && a.held.isForeignInstance(instance) && now.instanceOf(device) == instance
}

func (a *adoption) sparesDevice(device string) bool {
	return a != nil && a.held.has(device) && a.held[device].owner == ""
}

func (a *adoption) sparesAddress(device, cidr string) bool {
	return a != nil && slices.Contains(a.held[device].addrs, cidr)
}

// adoptionRecord is what a config that comes back releases. since is what every commit of the
// confirmed-commit window trial took over, and last what the last commit did. before is the
// record that this one replaced, for when the reload that made it is rejected.
type adoptionRecord struct {
	trial       uint64
	since, last *adoption
	before      *adoptionRecord
	// earlier is the fingerprint of the config from before the window, for a start.
	earlier string
}

// adoptions is the record of this process. It is above one run of the plugin, because a commit
// can replace the plugin and be rejected after that. nil means that no commit was applied.
var adoptions atomic.Pointer[adoptionRecord]

// released answers what a reload from running to next leaves as it was found, or nil for a
// reload that applies a config the operator chose: that one removes what its config does not
// name. The devices of one backend say nothing of those of another. next.held is what the verify
// of next found: an address or a route that somebody removed in the window does not come back.
//
// A window whose commits changed the backend and changed it back read nothing. Its end releases
// nothing, but it is a config that comes back all the same, and takes its names back.
func (r *adoptionRecord) released(origin tx.ReloadOrigin, running, next *ifaceConfig) *adoption {
	if r == nil {
		return nil
	}
	if running == nil {
		return nil
	}
	if running.Backend != next.Backend {
		return nil
	}
	switch origin.Cause {
	case tx.ReloadRejected:
		return r.last
	case tx.ReloadReverts:
		// A window whose commits changed no interface has no record, and r is of an earlier one.
		if origin.Trial != 0 && origin.Trial == r.trial {
			return r.found().withoutRemoved(next.held)
		}
	case tx.ReloadApplies, originUnknown:
		return nil // A commit and a section apply release nothing.
	}
	return nil
}

// found is since, or an empty adoption when no commit of the window read the kernel.
func (r *adoptionRecord) found() *adoption {
	if r.since == nil {
		return &adoption{held: heldInterfaces{}}
	}
	return r.since
}

// after answers the record once next is applied. A commit in the window of r adds to it, and
// any other commit starts again. A section apply does not say which it is, so it is of the window
// while one is open. A config that came back leaves nothing to release.
func (r *adoptionRecord) after(origin tx.ReloadOrigin, next *ifaceConfig) *adoptionRecord {
	var before *adoptionRecord
	if r != nil {
		before = &adoptionRecord{trial: r.trial, since: r.since, last: r.last, earlier: r.earlier}
	}
	switch origin.Cause {
	case tx.ReloadRejected:
		if r == nil {
			return nil
		}
		return r.before
	case tx.ReloadReverts:
		return &adoptionRecord{before: before}
	case tx.ReloadApplies, originUnknown:
		// The record of a commit and of a section apply is made below.
	}
	if origin.Cause == originUnknown && r.inWindow() {
		origin.Trial = r.trial
	}
	record := &adoptionRecord{trial: origin.Trial, since: next.adopts, last: next.adopts, before: before}
	if r != nil && origin.Trial != 0 && origin.Trial == r.trial {
		record.since, record.earlier = r.since.with(next.adopts), r.earlier
	}
	return record
}

// applyFor applies the config of hold as applyOrRepublish does, and records what it took over. A
// config that comes back leaves what the record names, and each device it no longer has gets the
// settings it had before.
//
// takeBack makes the record what it was. The undo of this apply MUST call it first: running
// runs again then.
func applyFor(hold *commitHold, b Backend) (takeBack func(), errs []error) {
	next, running := hold.next, hold.running
	released := hold.record.released(hold.origin, running, next)
	takeBack = func() { adoptions.Store(hold.record) }
	if released != nil {
		held, undone := running.held, running.undone
		running.setSpared(released.held, true)
		restore := takeBack
		takeBack = func() {
			running.setSpared(held, undone)
			restore()
		}
		released.returnEarly(b) // release tries again, and logs what fails.
	}
	previous := running
	if next.changesBackend(running) {
		previous = nil // As at a start: the new backend has nothing that running made.
	}
	if errs := applyOrRepublish(next, previous, running, b); len(errs) > 0 {
		takeBack()
		return takeBack, errs
	}
	adoptions.Store(hold.following)
	if released == nil {
		return takeBack, nil
	}
	// A failure here does not fail the reload: that would keep the config the operator lost
	// the router to.
	warnNotGivenBack("iface config: the earlier config is back, and an interface did not get all it had before the commit",
		released.release(next, b))
	return takeBack, nil
}

// setSpared sets what the spares methods answer. A worker can apply cfg at the same time.
func (cfg *ifaceConfig) setSpared(held heldInterfaces, undone bool) {
	applyMu.Lock()
	defer applyMu.Unlock()
	cfg.held, cfg.undone = held, undone
}

// release gives back what a holds, after the apply of running, and answers each failure.
func (a *adoption) release(running *ifaceConfig, b Backend) []error {
	step := openCommitStep(b)
	defer step.close()
	infos, err := step.backend.ListInterfaces()
	if errors.Is(err, ErrBackendNotReady) {
		return nil // The apply is owed, and wrote nothing.
	}
	if err != nil {
		return []error{fmt.Errorf("list the interfaces: %w", err)}
	}
	return step.withMissing(a.giveBack(running, infos, step.backend))
}

// setOrigin puts origin in an operation, which carries it from the plan to the apply. Every
// operation has it, because any of them can be the first to change the kernel.
func setOrigin(op *tx.ConfigOperation, origin tx.ReloadOrigin) {
	op.Params.OldValue = string(origin.Cause)
	if origin.Trial != 0 {
		var trial textbuf.Buffer
		op.Params.Value = trial.Uint(origin.Trial).String()
	}
}

// originOf reads what setOrigin wrote.
func originOf(op *tx.ConfigOperation) (tx.ReloadOrigin, error) {
	origin := tx.ReloadOrigin{Cause: tx.ReloadCause(op.Params.OldValue)}
	if op.Params.Value == "" {
		return origin, nil
	}
	trial, err := strconv.ParseUint(op.Params.Value, 10, 64)
	if err != nil {
		return origin, fmt.Errorf("interface operation %s: read the number of the window: %w", op.ID, err)
	}
	origin.Trial = trial
	return origin, nil
}
