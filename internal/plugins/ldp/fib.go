// Design: docs/architecture/ldp/mpls-ldp.md -- LDP dataplane via (mpls-fib, label-binding) and (mpls-fib, entry)
// Related: register.go -- runSession wires label events to ldpFIB and answers binding replay
// Related: ../../core/mplsfib/events.go -- the (mpls-fib, label-binding) and (mpls-fib, entry) payloads
//
// ldpFIB splits LDP forwarding into two paths:
//   - Remote FEC-to-label bindings flow to sysrib as (mpls-fib, label-binding)
//     batches so sysrib decorates eligible unlabeled winning routes whose
//     resolved next hop matches the advertising peer (RFC 5036 Section 3.5.7).
//     Late or restarted sysrib instances request a full snapshot via
//     (mpls-fib, binding-replay-request), handled in both internal and forked
//     placements through the SDK event envelope.
//   - Local egress OpPop entries (and any transit OpSwap entries) flow to the
//     selected data plane's writer (fib-kernel or fib-vpp) via synchronous
//     mplsfib.Apply / ApplyReplay on (mpls-fib, entry), with refused entries
//     reported by ldp-label-entries (doctor_label.go).
//
// LDP never touches netlink sockets or VPP directly and names no writer: its
// registration declares NeedsDataPlane.
package ldp

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"sync"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// applyRemoteBinding publishes a remote peer's label mapping to sysrib on
// (mpls-fib, label-binding).
//
// RFC 5036 Section 3.5.7: "An LSR receiving a Label Mapping message from a
// downstream LSR for a Prefix SHOULD NOT use the label for forwarding unless
// its routing table contains an entry that exactly matches the FEC Element."
// RFC 3032 Section 2.1: "A value of 3 represents the \"Implicit NULL Label\".
// This is a label that an LSR may assign and distribute, but which never
// actually appears in the encapsulation."
//
// Implicit NULL (3) requests penultimate-hop popping (plain IP forwarding), so
// LDP emits LabelBindingWithdraw for (FEC, PeerID) to clear any prior real
// label and never publishes label 3. Explicit NULL (0) is a real on-wire label
// and is published like any other label.
func applyRemoteBinding(fib *ldpFIB, fec netip.Prefix, label uint32, peerKey string, nextHops []netip.Addr, log *slog.Logger) {
	if !fec.IsValid() {
		return
	}
	if peerKey == "" {
		return
	}
	masked := fec.Masked()
	if label == ImplicitNull {
		// RFC 5036 Section 3.5.7 / RFC 3032 Section 2.1: Implicit NULL never
		// appears on the wire; withdraw any prior binding from this peer for
		// the FEC so sysrib forwards it as plain IP.
		log.Debug("ldp: implicit-null binding, withdrawing label binding for plain IP forwarding",
			"fec", masked, "peer", peerKey)
		fib.publishLabelBindings([]mplsfibevents.LabelBinding{{
			Action: mplsfibevents.LabelBindingWithdraw,
			FEC:    masked,
			PeerID: peerKey,
		}})
		return
	}
	if len(nextHops) == 0 {
		log.Debug("ldp: remote label binding has no next hop, skipping publication",
			"fec", masked, "peer", peerKey, "label", label)
		return
	}
	fib.publishLabelBindings([]mplsfibevents.LabelBinding{{
		Action:   mplsfibevents.LabelBindingAdd,
		FEC:      masked,
		PeerID:   peerKey,
		NextHops: slices.Clone(nextHops),
		Label:    label,
	}})
}

// withdrawRemoteBinding removes peerKey's LIB entry for fec and emits a
// (mpls-fib, label-binding) withdrawal so sysrib clears that peer's binding
// for the FEC. Returns the removed binding (nil if none). The caller MUST hold
// the reconcile lock (withReconcileLock).
//
// RFC 5036 Section 3.5.7: a withdrawn label binding must no longer be used for
// forwarding; sysrib drops (FEC, PeerID) and reverts matching routes to plain
// IP (or another peer's binding on another next hop).
// RFC 3032 Section 2.1: Implicit NULL bindings are withdrawn identically.
func withdrawRemoteBinding(fib *ldpFIB, lib *LIB, fec netip.Prefix, peerKey string, log *slog.Logger) *LabelBinding {
	removed, _ := lib.removeRemote(fec, peerKey)
	if !fec.IsValid() {
		return removed
	}
	if peerKey == "" {
		return removed
	}
	masked := fec.Masked()
	log.Debug("ldp: withdrawing remote label binding", "fec", masked, "peer", peerKey)
	fib.publishLabelBindings([]mplsfibevents.LabelBinding{{
		Action: mplsfibevents.LabelBindingWithdraw,
		FEC:    masked,
		PeerID: peerKey,
	}})
	return removed
}

// reconcilePeerDown removes all of peerKey's bindings from the LIB and emits a
// single (mpls-fib, label-binding) withdraw-peer record so sysrib drops every
// binding advertised by peerKey in one step. Returns the removed bindings (for
// event emission by the caller).
func reconcilePeerDown(fib *ldpFIB, lib *LIB, peerKey string, log *slog.Logger) []*LabelBinding {
	var removed []*LabelBinding
	fib.withReconcileLock(func() {
		removed = lib.removeAllForPeer(peerKey)
		if peerKey == "" {
			return
		}
		if len(removed) == 0 {
			return
		}
		log.Debug("ldp: peer down, withdrawing all label bindings for peer",
			"peer", peerKey, "count", len(removed))
		fib.publishLabelBindings([]mplsfibevents.LabelBinding{{
			Action: mplsfibevents.LabelBindingWithdrawPeer,
			PeerID: peerKey,
		}})
	})
	return removed
}

// withdrawAllPeerBindings removes every peer's remote bindings from lib and
// emits one (mpls-fib, label-binding) batch with a withdraw-peer entry per
// peer so sysrib drops LDP decoration on plugin shutdown. Idempotent: safe to
// call from both OnBye and deferred shutdown.
func withdrawAllPeerBindings(fib *ldpFIB, lib *LIB) {
	if fib == nil {
		return
	}
	if lib == nil {
		return
	}
	fib.withReconcileLock(func() {
		peers := lib.activePeerIDs()
		if len(peers) == 0 {
			return
		}
		batch := make([]mplsfibevents.LabelBinding, 0, len(peers))
		for _, peerKey := range peers {
			lib.removeAllForPeer(peerKey)
			if peerKey == "" {
				continue
			}
			batch = append(batch, mplsfibevents.LabelBinding{
				Action: mplsfibevents.LabelBindingWithdrawPeer,
				PeerID: peerKey,
			})
		}
		fib.publishLabelBindings(batch)
	})
}

// replayRemoteBindings emits a single (mpls-fib, label-binding) batch carrying
// every active remote non-Implicit-NULL binding currently held in lib.
func replayRemoteBindings(fib *ldpFIB, lib *LIB) error {
	if fib == nil {
		return nil
	}
	if lib == nil {
		return nil
	}
	var emitErr error
	fib.withReconcileLock(func() {
		bindings := lib.activeRemoteLabelBindings()
		if len(bindings) == 0 {
			return
		}
		if err := fib.emitLabelBindings(bindings); err != nil {
			fib.log.Warn("ldp: failed to replay MPLS label bindings",
				"count", len(bindings), "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
			emitErr = err
		}
	})
	return emitErr
}

// handleBindingReplayEvent decodes one enveloped SDK event string and answers
// (mpls-fib, binding-replay-request) by re-emitting every active remote
// non-Implicit-NULL binding in lib. Works identically in internal and forked
// placements.
func handleBindingReplayEvent(fib *ldpFIB, lib *LIB, text string) error {
	envelope, err := rpc.ParseEventEnvelope(text)
	if err != nil {
		return fmt.Errorf("ldp: decode event envelope: %w", err)
	}
	if envelope.Namespace != mplsfibevents.Namespace {
		return nil
	}
	if envelope.Event != mplsfibevents.EventBindingReplayRequest {
		return nil
	}
	var req mplsfibevents.BindingReplayRequest
	if err := json.Unmarshal(envelope.Payload, &req); err != nil {
		return fmt.Errorf("ldp: decode binding replay request: %w", err)
	}
	if !replay.IsReplay(req.ReplayID) {
		return nil
	}
	return replayRemoteBindings(fib, lib)
}

// mplsSourceLDP tags MPLS forwarding entries emitted by LDP for diagnostics and
// ownership on the fib-kernel side (RSVP-TE uses source 1).
const mplsSourceLDP uint16 = 2

type ldpFIB struct {
	bus ze.EventBus
	// emitBindings publishes (mpls-fib, label-binding) batches through the SDK
	// when running under runLDPEngine (internal and forked alike). When nil
	// (unit tests without an SDK plugin), emitLabelBindings falls back to
	// mplsfibevents.LabelBindingEvent.Emit on bus.
	emitBindings func(*mplsfibevents.LabelBindingBatch) error
	log          *slog.Logger

	// mu guards pops and refusals. Shared across session and doctor goroutines.
	mu sync.Mutex
	// pops holds the egress pop LDP wants installed for each local label.
	// It records what LDP WANTS, not what a writer accepted: a pop a writer
	// refused, or one applied before any writer was running, stays wanted, and
	// replay re-applies it when a writer opens.
	pops map[uint32]mplsfibevents.Entry

	// refusals holds the last entry for each in-label that no writer carried
	// out, with the cause, until a later apply of the same slot succeeds. mu
	// guards it. The ldp-label-entries doctor check reports it
	// (doctor_label.go).
	refusals mplsfibevents.Refusals

	// reconcileMu serializes compound LIB-mutation + label-binding publication
	// across sessions and binding replay requests (see withReconcileLock).
	// Distinct from mu, which only guards pops and refusals.
	reconcileMu sync.Mutex
}

func newLDPFIB(bus ze.EventBus, log *slog.Logger) *ldpFIB {
	return newLDPFIBWithBindingEmitter(bus, log, nil)
}

func newLDPFIBWithBindingEmitter(bus ze.EventBus, log *slog.Logger, emitBindings func(*mplsfibevents.LabelBindingBatch) error) *ldpFIB {
	return &ldpFIB{
		bus:          bus,
		emitBindings: emitBindings,
		log:          log,
		pops:         make(map[uint32]mplsfibevents.Entry),
	}
}

// emit applies e through the writer of the selected data plane and waits for
// its acknowledgement. A refusal is logged with the entry and its cause rather
// than lost: the entry stays wanted, and a writer that opens later asks for it
// again (replay). Caller holds f.mu.
func (f *ldpFIB) emit(e mplsfibevents.Entry) {
	e.Source = mplsSourceLDP
	if f.bus == nil {
		f.refusals.Record(&e, errNoEventBus)
		f.log.Warn("ldp: no event bus, cannot program MPLS entry", "op", e.Op,
			"code", mplsfibevents.CodeDoctorNoWriter)
		return
	}
	if err := mplsfibevents.Apply(f.bus, []mplsfibevents.Entry{e}); err != nil {
		f.refusals.Record(&e, err)
		f.log.Warn("ldp: the forwarding writer refused a label entry, so the data plane does not hold what LDP wants for this in-label; an added entry stays wanted and is applied again when a writer opens; run `ze show doctor` to see why the data plane's writer refused it",
			"action", e.Action, "op", e.Op, "fec", e.FEC, "in-label", e.InLabel,
			"out-labels", e.OutLabels, "next-hop", e.NextHop, "error", err,
			"code", mplsfibevents.CodeDoctorNoWriter)
		return
	}
	f.refusals.Clear(&e)
}

// emitLabelBindings sends bindings as one (mpls-fib, label-binding) batch.
func (f *ldpFIB) emitLabelBindings(bindings []mplsfibevents.LabelBinding) error {
	if len(bindings) == 0 {
		return nil
	}
	batch := &mplsfibevents.LabelBindingBatch{Bindings: bindings}
	if f.emitBindings != nil {
		return f.emitBindings(batch)
	}
	if f.bus == nil {
		return errNoEventBus
	}
	_, err := mplsfibevents.LabelBindingEvent.Emit(f.bus, batch)
	return err
}

// publishLabelBindings emits bindings and logs any delivery failure at WARN.
func (f *ldpFIB) publishLabelBindings(bindings []mplsfibevents.LabelBinding) {
	if len(bindings) == 0 {
		return
	}
	if err := f.emitLabelBindings(bindings); err != nil {
		f.log.Warn("ldp: failed to publish MPLS label bindings",
			"count", len(bindings), "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
	}
}

// hasPop reports whether LDP wants an egress pop installed for inLabel.
func (f *ldpFIB) hasPop(inLabel uint32) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, wanted := f.pops[inLabel]
	return wanted
}

// replay answers a label writer's (mpls-fib, replay-request): it re-applies
// every egress pop LDP wants installed, tagged with the request's token, so
// only the writer that asked consumes it. A writer opens after LDP's OnStarted
// programmed its egress pops (VPP connects late), or after it lost its FIB
// (VPP restarted), and holds none of them until this answer.
//
// It runs on the requesting writer's goroutine, synchronously, and takes
// f.mu: the writer MUST NOT hold the lock its own (mpls-fib, entry) handler
// takes while it emits the request.
func (f *ldpFIB) replay(req *replay.Request) {
	if req == nil {
		return
	}
	if !replay.IsReplay(req.ReplayID) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	entries := make([]mplsfibevents.Entry, 0, len(f.pops))
	for _, e := range f.pops {
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return
	}
	if f.bus == nil {
		for i := range entries {
			f.refusals.Record(&entries[i], errNoEventBus)
		}
		f.log.Warn("ldp: no event bus, cannot answer a label replay request", "entries", len(entries),
			"code", mplsfibevents.CodeDoctorNoWriter)
		return
	}
	if err := mplsfibevents.ApplyReplay(f.bus, req.ReplayID, entries); err != nil {
		// The writer answers one acknowledgement for the batch, so which
		// entries it refused is unknown: each is recorded with the cause.
		for i := range entries {
			f.refusals.Record(&entries[i], err)
		}
		f.log.Warn("ldp: the forwarding writer that asked for LDP's label entries did not install them all, so labeled traffic for those in-labels is not forwarded; run `ze show doctor` to see why",
			"entries", len(entries), "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
		return
	}
	for i := range entries {
		f.refusals.Clear(&entries[i])
	}
}

// withReconcileLock runs fn under the engine reconcile lock, which serializes
// compound "mutate the LIB, then publish label bindings" operations across
// sessions and binding-replay requests so updates reach sysrib in the exact
// order they were applied to the LIB.
func (f *ldpFIB) withReconcileLock(fn func()) {
	f.reconcileMu.Lock()
	defer f.reconcileMu.Unlock()
	fn()
}

// programPop installs an egress pop: traffic arriving with the local label this
// LSR advertised for fec has the label popped and is then forwarded by normal IP
// lookup. This LSR is the egress for fec (a connected prefix or its own LSR-ID),
// so it advertises a real label (ultimate-hop popping) rather than implicit-null.
// The writer keys the entry by InLabel. FEC names the payload's network layer
// protocol, which a writer that disposes of the payload itself (fib-vpp looks
// it up in the IP table of the FEC's family) needs: RFC 3032 Section 2.2.
func (f *ldpFIB) programPop(fec netip.Prefix, inLabel uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := mplsfibevents.Entry{
		Action:  mplsfibevents.ActionAdd,
		Op:      mplsfibevents.OpPop,
		InLabel: inLabel,
		FEC:     fec,
		Source:  mplsSourceLDP,
	}
	f.pops[inLabel] = e
	f.emit(e)
}

// removePop withdraws the egress pop entry keyed by inLabel.
func (f *ldpFIB) removePop(fec netip.Prefix, inLabel uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.pops, inLabel)
	f.emit(mplsfibevents.Entry{
		Action:  mplsfibevents.ActionRemove,
		Op:      mplsfibevents.OpPop,
		InLabel: inLabel,
		FEC:     fec,
	})
}
