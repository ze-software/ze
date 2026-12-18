// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing MPLS label install.
// srFIB is the OSPF-SR producer on the mpls-fib bus (the same seam LDP and
// RSVP-TE use). It applies the shared NP/E/M truth table (internal/plugins/ospf/sr)
// to apply transit swap and PHP/Adj-SID pop entries, and the pop of this router's own
// Prefix-SIDs, through the writer of the selected data plane (fib-kernel on the Linux kernel, fib-vpp on VPP); OSPF
// names no writer. Primary ingress Prefix-SID pushes ride OSPF's locrib.Path.Labels
// rather than mpls-fib. Two distinct Source tags keep the two address families
// separable in diagnostics.
// RFC: standards/rfc/short/rfc8665.md (§5 outgoing-label rules); standards/rfc/short/rfc8666.md (§6)

package ospf

import (
	"log/slog"
	"net/netip"
	"slices"
	"sync"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/pkg/ze"
)

// mpls-fib Source tags owned by OSPF SR. Values 1 (RSVP-TE) and 2 (LDP) are
// taken; OSPF SR takes the next two. The tag is diagnostic/ownership only:
// a writer switches on Action and Op, never on Source.
const (
	mplsSourceOSPFSR   uint16 = 3
	mplsSourceOSPFv3SR uint16 = 4
)

// srFIB translates SR label forwarding decisions into (mpls-fib, entry) batches
// it applies through the writer of the selected data plane. Its two sets record
// what SR WANTS installed, not what a writer accepted: an entry a writer
// refused, or one applied before any writer was running (fib-vpp opens when
// VPP connects), stays wanted, and replay re-applies it when a writer asks.
// The sets also make removal idempotent. Safe for concurrent use.
type srFIB struct {
	bus    ze.EventBus
	log    *slog.Logger
	source uint16

	// mu guards the sets and is held across each Apply, so the set update and
	// the bus batch stay ordered; no label writer calls back into srFIB.
	mu sync.Mutex
	// pops and swaps are keyed by in-label, and an in-label is in at most one
	// of them: a writer holds one entry per in-label, so a SID label that moves
	// between swap and pop replaces the old entry, and replay must not re-apply
	// both in an undefined order.
	pops  map[uint32]mplsfibevents.Entry
	swaps map[uint32]mplsfibevents.Entry
	// adj marks the pops that belong to an Adj-SID; every other entry belongs to a
	// Prefix-SID. A reload can move the SRLB onto labels of the old SRGB, or the SRGB onto
	// labels of the old SRLB, so a label can pass to its new user before the old one
	// withdraws it. The mark tells them apart, so each withdraws only its own entry.
	adj map[uint32]struct{}
	// released is set, for good, when the engine stops. An operator command can still be
	// running SPF on its own goroutine then, and what it computes must not be installed
	// behind the withdrawal.
	released bool
	// refusals holds the last entry for each slot that no writer carried
	// out, with the cause, until a later apply of the same slot succeeds.
	// mu guards it. The ospf-sr-label-entries doctor check reports it
	// (sr_doctor_label.go).
	refusals mplsfibevents.Refusals
}

// newSRFIB builds an SR mpls-fib producer stamped with the given Source tag.
func newSRFIB(bus ze.EventBus, source uint16) *srFIB {
	return &srFIB{
		bus:    bus,
		log:    slog.Default(),
		source: source,
		pops:   make(map[uint32]mplsfibevents.Entry),
		swaps:  make(map[uint32]mplsfibevents.Entry),
		adj:    make(map[uint32]struct{}),
	}
}

// emit applies e through the writer of the selected data plane and waits for
// its acknowledgement. A refusal, or no writer at all, is recorded and logged
// with the entry and its cause rather than lost: an added entry stays wanted,
// and a writer that opens later asks for it again (replay). Caller holds f.mu.
func (f *srFIB) emit(e mplsfibevents.Entry) {
	if f.bus == nil {
		// With no bus nothing was ever installed, so a removal leaves the
		// data plane as SR wants it: only an add is unprogrammable.
		if e.Action == mplsfibevents.ActionRemove {
			f.refusals.Clear(&e)
			return
		}
		f.refusals.Record(&e, errSRNoEventBus)
		f.log.Warn("ospf-sr: no event bus, so this Segment Routing transit/Adj-SID label entry cannot reach a forwarding writer; transit swap/pop and Adj-SID labels are programmed only when OSPF runs inside the daemon; run `ze show doctor` to list the entries",
			"op", e.Op, "in-label", e.InLabel, "source", e.Source,
			"code", mplsfibevents.CodeDoctorNoWriter)
		return
	}
	if err := mplsfibevents.Apply(f.bus, []mplsfibevents.Entry{e}); err != nil {
		f.refusals.Record(&e, err)
		f.log.Warn("ospf-sr: the forwarding writer refused a Segment Routing label entry, so the data plane does not hold what SR wants for this SID; an added entry stays wanted and is applied again when a writer opens; run `ze show doctor` to see why the data plane's writer refused it",
			"action", e.Action, "op", e.Op, "in-label", e.InLabel,
			"out-labels", e.OutLabels, "next-hop", e.NextHop, "source", e.Source, "error", err,
			"code", mplsfibevents.CodeDoctorNoWriter)
		return
	}
	f.refusals.Clear(&e)
}

// programSwap installs a Prefix-SID's transit swap (InLabel -> OutLabel toward NextHop). It
// replaces a pop wanted for the same in-label, and takes the label from an Adj-SID. It does
// nothing once f is released.
func (f *srFIB) programSwap(inLabel, outLabel uint32, nh netip.Addr) {
	e := mplsfibevents.Entry{
		Action:    mplsfibevents.ActionAdd,
		Op:        mplsfibevents.OpSwap,
		InLabel:   inLabel,
		OutLabels: []uint32{outLabel},
		NextHop:   nh,
		Source:    f.source,
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.released {
		return
	}
	delete(f.pops, inLabel)
	delete(f.adj, inLabel)
	f.swaps[inLabel] = e
	f.emit(e)
}

// programPop installs a Prefix-SID's pop/forward entry keyed by InLabel (PHP transit). It
// replaces a swap wanted for the same in-label.
func (f *srFIB) programPop(inLabel uint32, nh netip.Addr) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wantPopLocked(f.popToward(inLabel, nh))
}

// popToward is the entry that pops inLabel and forwards what remains to nh.
func (f *srFIB) popToward(inLabel uint32, nh netip.Addr) mplsfibevents.Entry {
	return mplsfibevents.Entry{
		Action:  mplsfibevents.ActionAdd,
		Op:      mplsfibevents.OpPop,
		InLabel: inLabel,
		NextHop: nh,
		Source:  f.source,
	}
}

// programOwnPop installs the pop for a Prefix-SID of this router itself. The entry has no
// next hop, so the writer gives the packet back to this router's own forwarding after the
// pop. fec is the SID's prefix: it names the payload's network layer protocol, which a
// writer that looks the payload up itself (fib-vpp) needs (RFC 3032 Section 2.2).
//
// RFC 8660 Section 2.10.2: "Pop the topmost label" and "Apply the instruction associated
// with the incoming label that has been popped". For a prefix this router owns, that is to
// deliver or forward here what remains.
//
// RFC 3031 Section 3.10: "If the packet's "next hop" is the current LSR, then the label
// stack operation MUST be to "pop the stack"."
func (f *srFIB) programOwnPop(fec netip.Prefix, inLabel uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wantPopLocked(mplsfibevents.Entry{
		Action:  mplsfibevents.ActionAdd,
		Op:      mplsfibevents.OpPop,
		InLabel: inLabel,
		FEC:     fec,
		Source:  f.source,
	})
}

// wantPopLocked records the pop e as a Prefix-SID's and applies it, replacing a swap wanted
// for the same in-label and taking the label from an Adj-SID. It does nothing once f is
// released. Caller holds f.mu.
func (f *srFIB) wantPopLocked(e mplsfibevents.Entry) {
	if f.released {
		return
	}
	delete(f.swaps, e.InLabel)
	delete(f.adj, e.InLabel)
	f.pops[e.InLabel] = e
	f.emit(e)
}

// withdrawPrefixSID removes the entry a Prefix-SID wanted for inLabel, swap or pop. It does
// nothing when f wants none, or when the label belongs to an Adj-SID by now.
func (f *srFIB) withdrawPrefixSID(inLabel uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, passedOn := f.adj[inLabel]; passedOn {
		return
	}
	if _, wanted := f.swaps[inLabel]; wanted {
		delete(f.swaps, inLabel)
		f.emit(f.removal(mplsfibevents.OpSwap, inLabel))
	}
	f.removePopLocked(inLabel)
}

// removePopLocked withdraws the pop wanted for inLabel (idempotent). Caller holds f.mu.
func (f *srFIB) removePopLocked(inLabel uint32) {
	if _, wanted := f.pops[inLabel]; !wanted {
		return
	}
	delete(f.pops, inLabel)
	f.emit(f.removal(mplsfibevents.OpPop, inLabel))
}

// removal is the entry that takes op for inLabel out of the data plane.
func (f *srFIB) removal(op mplsfibevents.Op, inLabel uint32) mplsfibevents.Entry {
	return mplsfibevents.Entry{Action: mplsfibevents.ActionRemove, Op: op, InLabel: inLabel, Source: f.source}
}

// subscribeReplay makes f answer (mpls-fib, replay-request) on its bus and
// returns the unsubscribe function, which the engine MUST call on shutdown.
// With no bus it subscribes nothing and returns a no-op.
func (f *srFIB) subscribeReplay() func() {
	if f.bus == nil {
		return func() {}
	}
	return mplsfibevents.ReplayRequest.Subscribe(f.bus, f.replay)
}

// release withdraws every swap and pop f wants, in one batch, when its engine stops. A
// label another running engine of the same Source tag still wants goes to that engine
// instead: the engines of one router share its SRGB, and the data plane holds one entry
// per in-label. f MUST have left srLabelSources. f installs nothing after it. Safe to repeat.
func (f *srFIB) release() {
	removals := slices.DeleteFunc(f.forgetWanted(), func(e mplsfibevents.Entry) bool {
		return srLabelSources.takeOver(f.source, e.InLabel)
	})
	if len(removals) == 0 {
		return
	}
	if f.bus == nil {
		return // with no bus nothing was ever installed
	}
	if err := mplsfibevents.Apply(f.bus, removals); err != nil {
		f.log.Warn("ospf-sr: the forwarding writer did not remove every Segment Routing label entry of a stopped OSPF engine, so the data plane can still forward labels this router no longer advertises; run `ze show doctor` to see the state of the writer",
			"entries", len(removals), "source", f.source, "error", err,
			"code", mplsfibevents.CodeDoctorNoWriter)
	}
}

// forgetWanted marks f released, empties its sets and returns the removal of each entry
// they held.
func (f *srFIB) forgetWanted() []mplsfibevents.Entry {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.released = true
	removals := make([]mplsfibevents.Entry, 0, len(f.pops)+len(f.swaps))
	for inLabel := range f.pops {
		removals = append(removals, f.removal(mplsfibevents.OpPop, inLabel))
	}
	for inLabel := range f.swaps {
		removals = append(removals, f.removal(mplsfibevents.OpSwap, inLabel))
	}
	clear(f.pops)
	clear(f.swaps)
	clear(f.adj)
	return removals
}

// isReleased reports whether the engine of f has stopped.
func (f *srFIB) isReleased() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.released
}

// reapply applies the entry f wants for inLabel again, over the one a stopping engine
// holds there, and reports false when f wants none.
func (f *srFIB) reapply(inLabel uint32) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, wanted := f.pops[inLabel]
	if !wanted {
		e, wanted = f.swaps[inLabel]
	}
	if !wanted {
		return false
	}
	f.emit(e)
	return true
}

// replay answers a label writer's (mpls-fib, replay-request): it re-applies
// every swap and pop entry SR wants installed, tagged with the request's
// token, so only the writer that asked consumes it. A writer opens after SPF
// installed the SR labels (VPP connects late), or after it lost its FIB (VPP
// restarted), and holds none of them until this answer.
//
// It runs on the requesting writer's goroutine, synchronously, and takes
// f.mu: the writer MUST NOT hold the lock its own (mpls-fib, entry) handler
// takes while it emits the request.
func (f *srFIB) replay(req *replay.Request) {
	if req == nil {
		return
	}
	if !replay.IsReplay(req.ReplayID) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	entries := make([]mplsfibevents.Entry, 0, len(f.pops)+len(f.swaps))
	for _, e := range f.pops {
		entries = append(entries, e)
	}
	for _, e := range f.swaps {
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return
	}
	if err := mplsfibevents.ApplyReplay(f.bus, req.ReplayID, entries); err != nil {
		// The writer answers one acknowledgement for the batch, so which
		// entries it refused is unknown: each is recorded with the cause.
		for i := range entries {
			f.refusals.Record(&entries[i], err)
		}
		f.log.Warn("ospf-sr: the forwarding writer that asked for the Segment Routing label entries did not install them all, so labeled traffic for those SIDs is not forwarded; run `ze show doctor` to see why",
			"entries", len(entries), "source", f.source, "error", err,
			"code", mplsfibevents.CodeDoctorNoWriter)
		return
	}
	for i := range entries {
		f.refusals.Clear(&entries[i])
	}
}

// installTransitPrefixSID programs the AF_MPLS transit swap or pop entry for one
// reachable Prefix-SID toward one next-hop. Primary ingress pushes ride OSPF's
// locrib.Path.Labels rather than mpls-fib. action is the already-resolved
// forwarding action (RFC 8665 §5 / RFC 8666 §6); myLabel is this node's own
// incoming label for the SID (its SRGB[index]); outLabel is the label computed
// from the NEXT-HOP router's SRGB; explicitNull is the address family's Explicit
// NULL label.
func (f *srFIB) installTransitPrefixSID(action sr.OutgoingAction, myLabel, outLabel, explicitNull uint32, nh netip.Addr) {
	if action == sr.ActionPHP {
		f.programPop(myLabel, nh)
		return
	}
	label, _ := sr.OutgoingLabel(outLabel, action, explicitNull)
	f.programSwap(myLabel, label, nh)
}

// srScopedNextHop returns nh with the outgoing interface as its zone when nh is an IPv6
// link-local address, and nh unchanged otherwise. An OSPFv3 neighbor is reached at its
// link-local, the same address can repeat on every link, and an mpls-fib entry has no
// interface field, so the zone is the only place the link can ride: a label writer refuses
// a link-local next hop without one. iface is the Ze interface name, which the writer
// resolves, as it does for the interface of an IP route.
func srScopedNextHop(nh netip.Addr, iface string) netip.Addr {
	if !nh.Is6() {
		return nh
	}
	if !nh.IsLinkLocalUnicast() {
		return nh
	}
	return nh.WithZone(iface)
}

// installAdjSID installs a pop/forward entry for one of this node's Adj-SIDs: the
// local SRLB label is popped and the packet forwarded to the specific adjacency,
// bypassing SPF (RFC 8665 §6.1 / RFC 8666 §7.1).
func (f *srFIB) installAdjSID(label uint32, nh netip.Addr) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.released {
		return
	}
	f.wantPopLocked(f.popToward(label, nh))
	f.adj[label] = struct{}{}
}

// withdrawAdjSID removes the pop of an Adj-SID, when its adjacency drops below 2-Way (RFC
// 8665 §7.4.1 / RFC 8666 §8.4.1) or a reload moves the SRLB. It does nothing when label
// holds no Adj-SID, or belongs to a Prefix-SID by now.
func (f *srFIB) withdrawAdjSID(label uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, held := f.adj[label]; !held {
		return
	}
	delete(f.adj, label)
	f.removePopLocked(label)
}
