// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- RSVP-TE dataplane via Loc-RIB and mpls-fib
// Related: engine.go -- fibProgrammer interface the engine drives
// Related: ../../core/mplsfib/events.go -- the (mpls-fib, entry) payload
// Related: ../../core/rib/routeinstall/sink.go -- forked Loc-RIB route-install sink
//
// busFIB is the production fibProgrammer:
//   - Table-0 ingress LSP pushes (tableID == 0) insert and remove locrib.Path
//     values via locrib.Default() in-process or routeinstall.Sink when forked,
//     so sysrib arbitrates table-0 IP routes using rib { distance { rsvp-te } }
//     and propagates PathMTU (asynchronous Loc-RIB/sysrib model).
//   - Transit swaps/pops and private-table facility-backup bypass pushes
//     (tableID != 0) translate into synchronous (mpls-fib, entry) events that
//     the writer of the selected data plane programs: fib-kernel on Linux,
//     fib-vpp on VPP. RSVP-TE never touches netlink sockets or VPP directly,
//     and names no writer: its registration declares NeedsDataPlane.
package rsvpte

import (
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/family"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/ze"
)

// rsvpteProtocolID is RSVP-TE's Loc-RIB source identity for table-0 ingress
// LSP routes. Registered at package init so the engine's route-install RPC
// resolves "rsvp-te" whether RSVP-TE runs in-process or forked.
var rsvpteProtocolID = redistevents.RegisterProtocol(
	Namespace,
	redistevents.NoDrain("RSVP-TE tears down LSPs on plugin shutdown, not via stop drain"),
)

// mplsSourceRSVPTE tags MPLS forwarding entries emitted by RSVP-TE for
// diagnostics and ownership on the writer's side.
const mplsSourceRSVPTE uint16 = 1

// routeSink receives Loc-RIB install and remove operations when RSVP-TE runs in
// a forked subprocess where locrib.Default() returns nil. *routeinstall.Sink
// satisfies it.
type routeSink interface {
	InsertForward(fam family.Family, prefix netip.Prefix, p locrib.Path)
	Remove(fam family.Family, prefix netip.Prefix, source redistevents.ProtocolID, instance uint32)
	Flush()
}

// installedKey identifies one installed mpls-fib entry the way a writer keys
// it: a swap or pop by its incoming label, a private-table bypass push by its
// FEC and table.
type installedKey struct {
	push    bool
	inLabel uint32
	fec     netip.Prefix
	tableID uint32
}

func keyOf(e *mplsfibevents.Entry) installedKey {
	if e.Op == mplsfibevents.OpPush {
		return installedKey{push: true, fec: e.FEC, tableID: e.TableID}
	}
	return installedKey{inLabel: e.InLabel}
}

// busFIB is safe for concurrent use: the engine's signaling goroutine, the
// link-down worker, config reconciliation and a replay request each reach it.
type busFIB struct {
	bus    ze.EventBus
	loc    *locrib.RIB
	remote routeSink

	// routeMu serializes forked remote InsertForward/Remove + Flush pairs
	// without holding mu across RPC calls.
	routeMu sync.Mutex

	// mu guards installed and refusals (mpls-fib swap/pop and TableID != 0
	// bypass entries only; table-0 ingress LSPs go through loc/remote).
	mu sync.Mutex
	// installed holds every accepted mpls-fib add RSVP-TE has not withdrawn:
	// transit swaps/pops and private-table bypasses (TableID != 0). A removal
	// leaves installed whatever the writer answers, so a withdrawn entry is
	// never replayed. An entry a writer refused on apply is not here: the
	// engine rejected its reservation and applies it again on the
	// reservation's next refresh.
	installed map[installedKey]mplsfibevents.Entry
	// refusals holds every mpls-fib entry a writer refused on apply or a
	// replay did not restore, with the cause, until a later apply of the same
	// slot succeeds or a successful replay re-sends that exact entry. mu
	// guards it. The rsvp-te-label-entries doctor check reports it
	// (doctor_label.go).
	refusals mplsfibevents.Refusals
}

func (b *busFIB) emit(e mplsfibevents.Entry) error {
	e.Source = mplsSourceRSVPTE
	b.mu.Lock()
	defer b.mu.Unlock()
	if e.Action == mplsfibevents.ActionRemove {
		// RSVP-TE withdrew this entry: drop it from installed whatever the
		// writer answers so a later replay never re-installs forwarding for
		// a torn-down LSP.
		delete(b.installed, keyOf(&e))
	}
	err := mplsfibevents.Apply(b.bus, []mplsfibevents.Entry{e})
	if err != nil {
		b.refusals.Record(&e, err)
		return err
	}
	b.recordLocked(&e)
	return nil
}

// recordLocked updates the installed set and clears any refusal on the slot
// after a writer accepted e. Caller holds b.mu.
func (b *busFIB) recordLocked(e *mplsfibevents.Entry) {
	b.refusals.Clear(e)
	switch e.Action {
	case mplsfibevents.ActionAdd:
		if b.installed == nil {
			b.installed = make(map[installedKey]mplsfibevents.Entry)
		}
		stored := *e
		stored.OutLabels = slices.Clone(e.OutLabels)
		b.installed[keyOf(e)] = stored
	case mplsfibevents.ActionRemove:
		delete(b.installed, keyOf(e))
	case mplsfibevents.ActionRemoveLabelSource:
		for key := range b.installed {
			if !key.push {
				delete(b.installed, key)
			}
		}
		b.refusals.ClearIf(func(held *mplsfibevents.Entry) bool { return held.Op != mplsfibevents.OpPush })
	case mplsfibevents.ActionUnspecified:
		// busFIB builds every entry with a named action; nothing to record.
	}
}

// entriesEqual reports whether a and b describe the exact same forwarding
// entry. A successful replay clears a refusal slot only when the recorded
// entry equals one it re-sent, so a refused replacement sharing a slot with an
// installed entry (such as a failed backup swap) stays reported.
func entriesEqual(a, b *mplsfibevents.Entry) bool {
	return a.Action == b.Action &&
		a.Op == b.Op &&
		a.InLabel == b.InLabel &&
		a.FEC == b.FEC &&
		a.TableID == b.TableID &&
		slices.Equal(a.OutLabels, b.OutLabels) &&
		a.NextHop == b.NextHop &&
		a.PathMTU == b.PathMTU &&
		a.Source == b.Source
}

// replay answers a label writer's (mpls-fib, replay-request): it re-applies
// every accepted add RSVP-TE has not withdrawn, tagged with the request's
// token, so only the writer that asked consumes it. On success it clears only
// the refusal slots whose recorded entry equals one it replayed, preserving
// live refusals, refused replacements on installed slots, and refused
// removals.
//
// It runs on the requesting writer's goroutine, synchronously, and takes
// b.mu: the writer MUST NOT hold the lock its own (mpls-fib, entry) handler
// takes while it emits the request. A refusal is returned: the caller logs it.
func (b *busFIB) replay(req *replay.Request) error {
	if req == nil {
		return nil
	}
	if !replay.IsReplay(req.ReplayID) {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.installed) == 0 {
		return nil
	}
	entries := make([]mplsfibevents.Entry, 0, len(b.installed))
	for _, e := range b.installed {
		entries = append(entries, e)
	}
	err := mplsfibevents.ApplyReplay(b.bus, req.ReplayID, entries)
	if err != nil {
		for i := range entries {
			b.refusals.Record(&entries[i], err)
		}
		return err
	}
	b.refusals.ClearIf(func(held *mplsfibevents.Entry) bool {
		for i := range entries {
			if entriesEqual(held, &entries[i]) {
				return true
			}
		}
		return false
	})
	return nil
}

func fecFamily(fec netip.Prefix) family.Family {
	if fec.Addr().Is6() {
		return family.IPv6Unicast
	}
	return family.IPv4Unicast
}

// insertIngressRoute inserts or replaces a table-0 ingress LSP route in the
// Loc-RIB (or via the forked route-install sink). Keying Instance by
// uint32(key.TunnelID) lets a make-before-break replacement update the tunnel's
// Path in place while keeping distinct tunnels to the same destination separate.
func (b *busFIB) insertIngressRoute(fec netip.Prefix, labels []uint32, nextHop netip.Addr, pathMTU, instance uint32) error {
	// RFC 3032 Section 2.1: the Implicit NULL Label (3) "is a label that an
	// LSR may assign and distribute, but which never actually appears in the
	// encapsulation." imposedLabels drops label 3 so an empty stack installs
	// a plain IP route with nil Labels.
	stack := imposedLabels(labels...)
	if len(stack) == 0 {
		stack = nil
	}
	path := locrib.Path{
		Source:   rsvpteProtocolID,
		Instance: instance,
		NextHop:  nextHop,
		Labels:   stack,
		PathMTU:  pathMTU,
	}
	fam := fecFamily(fec)
	if b.loc != nil {
		b.loc.InsertForward(fam, fec, path, nil)
		return nil
	}
	if b.remote != nil {
		b.routeMu.Lock()
		defer b.routeMu.Unlock()
		b.remote.InsertForward(fam, fec, path)
		b.remote.Flush()
		return nil
	}
	return errForwardingUnavailable
}

// removeIngressRoute withdraws a table-0 ingress LSP route keyed by
// (rsvpteProtocolID, instance) from the Loc-RIB or forked route-install sink.
func (b *busFIB) removeIngressRoute(fec netip.Prefix, instance uint32) error {
	fam := fecFamily(fec)
	if b.loc != nil {
		b.loc.Remove(fam, fec, rsvpteProtocolID, instance)
		return nil
	}
	if b.remote != nil {
		b.routeMu.Lock()
		defer b.routeMu.Unlock()
		b.remote.Remove(fam, fec, rsvpteProtocolID, instance)
		b.remote.Flush()
		return nil
	}
	return errForwardingUnavailable
}

func (b *busFIB) programPush(fec netip.Prefix, labels []uint32, nextHop netip.Addr, tableID, pathMTU, instance uint32) error {
	if tableID == 0 {
		return b.insertIngressRoute(fec, labels, nextHop, pathMTU, instance)
	}
	return b.emit(mplsfibevents.Entry{Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpPush, FEC: fec, OutLabels: labels, NextHop: nextHop, TableID: tableID, PathMTU: pathMTU})
}

func (b *busFIB) programSwap(inLabel, outLabel uint32, nextHop netip.Addr, pathMTU uint32) error {
	return b.emit(mplsfibevents.Entry{Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpSwap, InLabel: inLabel, OutLabels: []uint32{outLabel}, NextHop: nextHop, PathMTU: pathMTU})
}

// programBackup emits a swap whose OutLabels is the facility-backup stack (bypass
// label over the swapped protected label). The writer programs the whole
// stack on the in-label's route (RFC 4090 Section 3.2); the entry replaces the
// single-label swap installed for this in-label.
func (b *busFIB) programBackup(inLabel uint32, outLabels []uint32, nextHop netip.Addr, pathMTU uint32) error {
	return b.emit(mplsfibevents.Entry{Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpSwap, InLabel: inLabel, OutLabels: outLabels, NextHop: nextHop, PathMTU: pathMTU})
}

// programPop emits a pop. fec names the payload's network layer protocol on an
// egress pop with no next hop (RFC 3032 Section 2.2); it is the zero prefix
// on a transit pop, whose next hop the writer forwards to.
func (b *busFIB) programPop(inLabel uint32, fec netip.Prefix, nextHop netip.Addr, pathMTU uint32) error {
	return b.emit(mplsfibevents.Entry{Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpPop, InLabel: inLabel, FEC: fec, NextHop: nextHop, PathMTU: pathMTU})
}

func (b *busFIB) removePush(fec netip.Prefix, tableID, instance uint32) error {
	if tableID == 0 {
		return b.removeIngressRoute(fec, instance)
	}
	return b.emit(mplsfibevents.Entry{Action: mplsfibevents.ActionRemove, Op: mplsfibevents.OpPush, FEC: fec, TableID: tableID})
}

func (b *busFIB) removeSwap(inLabel uint32) error {
	return b.emit(mplsfibevents.Entry{Action: mplsfibevents.ActionRemove, Op: mplsfibevents.OpSwap, InLabel: inLabel})
}
