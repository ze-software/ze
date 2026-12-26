// Design: docs/research/vpp-deployment-reference.md -- VPP link hold across process and manager lifetimes
// Related: startup_feature.go -- StartupLinkHold declarations on startup features
// Related: process_peer.go -- ProcessLease identity that bounds held marks and links

package vpp

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// RaiseOutcome classifies the result of one owner attempt to bring a waiting
// VPP link admin up. Zero is invalid so an uninitialized RaiseResult cannot
// pass for a verdict.
type RaiseOutcome uint8

const (
	RaiseUnspecified RaiseOutcome = iota
	RaiseUp
	RaiseRefused
	RaiseNoAnswer
	RaiseNotConnected
)

// String returns a human-readable name for logs and diagnostics.
func (o RaiseOutcome) String() string {
	switch o {
	case RaiseUnspecified:
		return "unspecified"
	case RaiseUp:
		return "up"
	case RaiseRefused:
		return "refused"
	case RaiseNoAnswer:
		return "no-answer"
	case RaiseNotConnected:
		return "not-connected"
	default:
		// Open display fallback for out-of-range uint8 casts in diagnostics.
		var b textbuf.Buffer
		return b.Str("unknown(").Uint(uint64(o)).Byte(')').String()
	}
}

// RaiseResult is the single answer form every VPP link owner returns from its
// registered RaiseFunc. Err is nil for RaiseUp and carries the diagnostic cause
// for RaiseRefused, RaiseNoAnswer, and RaiseNotConnected.
type RaiseResult struct {
	Outcome RaiseOutcome
	Err     error
}

// LinkOwner identifies a registered VPP link owner (such as the interface
// backend or the PPPoE data plane). Zero is invalid.
type LinkOwner uint16

// LinkOwnerUnspecified is the invalid zero LinkOwner.
const LinkOwnerUnspecified LinkOwner = 0

// WaitingLink names one VPP link held admin down until its filter applies or
// the hold turns off.
type WaitingLink struct {
	SwIfIndex       uint32
	Name            string
	Owner           LinkOwner
	ParentSwIfIndex uint32
	HasParent       bool
	NeedsDenyACL    bool
}

// RaiseFunc brings one waiting link admin up over conn (the VPP connection of
// the moment, never the connection on which the link was created). Callers
// invoke RaiseFunc outside the LinkHold mutex.
type RaiseFunc func(conn *Connector, link WaitingLink) RaiseResult

// LinkTicket captures the hold's per-process generation and index-mutation
// sequence before a filter apply lists interfaces, so MarkFiltered skips any
// index created or deleted after the snapshot began. Zero is invalid.
type LinkTicket struct {
	processSeq uint64
	indexSeq   uint64
}

// LinkReleaseFailure records one waiting link that could not be raised.
type LinkReleaseFailure struct {
	Link   WaitingLink
	Result RaiseResult
}

// ReleaseReport summarizes one pass of ReleaseWaiting.
type ReleaseReport struct {
	Raised   []WaitingLink
	Failures []LinkReleaseFailure
}

// LinkHold coordinates whether VPP links stay admin down until the enabling
// startup feature has applied its rules. It outlives any single VPPManager
// because an external VPP process can outlive a manager replacement.
//
// Phase 1 wiring pass-through: ShouldWait and RequestUp let every link through
// until Phase 2 enforces the hold. Safe for concurrent use.
type LinkHold struct {
	mu           sync.Mutex
	desired      bool
	processSeq   uint64
	indexSeq     uint64
	nextOwner    LinkOwner
	ownerByName  map[string]LinkOwner
	raisers      map[LinkOwner]RaiseFunc
	wakeNextID   uint64
	wakeSubs     map[uint64]chan struct{}
	startupHooks func() []StartupLinkHold
}

var activeLinkHold = NewLinkHold()

// ActiveLinkHold returns the process-wide LinkHold shared across VPPManager
// lifetimes. Safe for concurrent use.
func ActiveLinkHold() *LinkHold {
	return activeLinkHold
}

// NewLinkHold returns an isolated LinkHold backed by the package startup
// feature registry. Safe for concurrent use.
func NewLinkHold() *LinkHold {
	return &LinkHold{
		processSeq:   1,
		ownerByName:  make(map[string]LinkOwner),
		raisers:      make(map[LinkOwner]RaiseFunc),
		wakeSubs:     make(map[uint64]chan struct{}),
		startupHooks: startupFeatures.linkHolders,
	}
}

// RegisterLinkRaiser registers one VPP link owner's raise callback on the
// active LinkHold. Call from init() before links are created. Safe for
// concurrent use.
func RegisterLinkRaiser(name string, fn RaiseFunc) (LinkOwner, error) {
	return activeLinkHold.RegisterLinkRaiser(name, fn)
}

// RegisterLinkRaiser registers one VPP link owner's raise callback on h and
// returns its non-zero LinkOwner ID. Safe for concurrent use.
func (h *LinkHold) RegisterLinkRaiser(name string, fn RaiseFunc) (LinkOwner, error) {
	if err := naming.ValidateNodeName("VPP link owner", name, 63); err != nil {
		return LinkOwnerUnspecified, err
	}
	if fn == nil {
		return LinkOwnerUnspecified, errors.New("VPP link owner has no RaiseFunc")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.ownerByName[name]; exists {
		return LinkOwnerUnspecified, fmt.Errorf("VPP link owner %q is already registered", name)
	}
	h.nextOwner++
	id := h.nextOwner
	h.ownerByName[name] = id
	h.raisers[id] = fn
	return id, nil
}

// SetDesiredHold records whether the active VPP configuration requires links
// to wait before going admin up. Safe for concurrent use.
func (h *LinkHold) SetDesiredHold(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.desired = enabled
}

// DesiredHold reports whether the active configuration currently asks the hold
// to keep unfiltered links admin down. Safe for concurrent use.
func (h *LinkHold) DesiredHold() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.desired
}

// OnConnected records the connected VPP process lease and reports whether it is
// a different process from the one previously tracked. Phase 1 pass-through
// keeps no per-process marks and reports restarted=false. Safe for concurrent
// use.
func (h *LinkHold) OnConnected(_ *ProcessLease) (restarted bool) {
	return false
}

// ShouldWait reports whether swIfIndex must wait before going admin up.
// Phase 1 pass-through always returns false so wiring tests observe links
// coming up before rules are bound. Safe for concurrent use.
func (h *LinkHold) ShouldWait(_ uint32) bool {
	return false
}

// RequestUp asks the hold whether link may go admin up now. It returns
// held=true when the hold keeps the link down and will raise it later, and
// held=false when the caller may bring the link up immediately. Phase 1
// pass-through always returns false. Safe for concurrent use.
func (h *LinkHold) RequestUp(_ WaitingLink) (held bool) {
	return false
}

// SetDown removes swIfIndex from the waiting set when its owner sets the link
// admin down or closes it. Phase 1 pass-through is a no-op. Safe for
// concurrent use.
func (h *LinkHold) SetDown(_ uint32) {}

// OnCreated records that VPP created a link at swIfIndex, invalidating any
// prior filtered mark on that reused index. Phase 1 pass-through advances the
// mutation sequence only. Safe for concurrent use.
func (h *LinkHold) OnCreated(_ uint32) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.indexSeq++
}

// OnDeleted records that VPP deleted the link at swIfIndex, dropping any mark
// or waiting entry for it. Phase 1 pass-through advances the mutation sequence
// only. Safe for concurrent use.
func (h *LinkHold) OnDeleted(_ uint32) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.indexSeq++
}

// BeginOpenCommit marks the start of an interface commit transaction so links
// created or raised during it wait for that commit's filter apply or end.
// Phase 1 pass-through is a no-op. Safe for concurrent use.
func (h *LinkHold) BeginOpenCommit() {}

// EndOpenCommit marks the end of the open interface commit transaction. Phase 1
// pass-through is a no-op. Safe for concurrent use.
func (h *LinkHold) EndOpenCommit() {}

// TakeTicket captures the hold's process and mutation sequence before a filter
// pass lists interfaces. Safe for concurrent use.
func (h *LinkHold) TakeTicket() LinkTicket {
	h.mu.Lock()
	defer h.mu.Unlock()
	return LinkTicket{processSeq: h.processSeq, indexSeq: h.indexSeq}
}

// MarkFiltered marks each index in swIfIndexes as filtered when it has not been
// created or deleted since ticket. Phase 1 pass-through is a no-op. Safe for
// concurrent use.
func (h *LinkHold) MarkFiltered(_ LinkTicket, _ []uint32, _ bool) {}

// ReleaseWaiting raises waiting links eligible to go admin up over conn.
// Phase 1 pass-through raises nothing. Safe for concurrent use.
func (h *LinkHold) ReleaseWaiting(_ *Connector) ReleaseReport {
	return ReleaseReport{}
}

// WaitingLinks returns a snapshot of the links currently waiting in the hold.
// Phase 1 pass-through returns nil. Safe for concurrent use.
func (h *LinkHold) WaitingLinks() []WaitingLink {
	return nil
}

// ShouldSuppressDown reports whether the interface monitor must suppress
// interface/down for swIfIndex because Ze still has a try to come that can
// raise it. Phase 1 pass-through returns false. Safe for concurrent use.
func (h *LinkHold) ShouldSuppressDown(_ uint32) bool {
	return false
}

// SubscribeWake registers a 1-buffered wake channel signaled when a non-commit
// link begins waiting (such as a new PPPoE session). Callers MUST invoke the
// returned unsubscribe function when stopping. Safe for concurrent use.
func (h *LinkHold) SubscribeWake() (ch <-chan struct{}, unsubscribe func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wakeNextID++
	id := h.wakeNextID
	wake := make(chan struct{}, 1)
	h.wakeSubs[id] = wake
	return wake, func() {
		h.mu.Lock()
		delete(h.wakeSubs, id)
		h.mu.Unlock()
	}
}

// FlushMarks drops every filtered mark when the filter engine flushes its
// rules, without touching links that are already up. Phase 1 pass-through is a
// no-op. Safe for concurrent use.
func (h *LinkHold) FlushMarks() {}

// BindDenyACL runs every registered StartupLinkHold.BindDenyACL callback for
// swIfIndex on conn, stopping at the first error. Safe for concurrent use.
func (h *LinkHold) BindDenyACL(conn *Connector, swIfIndex uint32) error {
	hooks, err := h.hooks()
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if err := hook.BindDenyACL(conn, swIfIndex); err != nil {
			return err
		}
	}
	return nil
}

// RemoveDenyACL runs every registered StartupLinkHold.RemoveDenyACL callback
// for swIfIndex on conn, stopping at the first error. Safe for concurrent use.
func (h *LinkHold) RemoveDenyACL(conn *Connector, swIfIndex uint32) error {
	hooks, err := h.hooks()
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if err := hook.RemoveDenyACL(conn, swIfIndex); err != nil {
			return err
		}
	}
	return nil
}

// SweepDenyACLs runs every registered StartupLinkHold.SweepDenyACLs callback on
// conn, keeping deny ACLs only for waiting interfaces in keepWaiting. Safe for
// concurrent use.
func (h *LinkHold) SweepDenyACLs(conn *Connector, keepWaiting map[uint32]bool) error {
	hooks, err := h.hooks()
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if err := hook.SweepDenyACLs(conn, keepWaiting); err != nil {
			return err
		}
	}
	return nil
}

func (h *LinkHold) hooks() ([]StartupLinkHold, error) {
	h.mu.Lock()
	fn := h.startupHooks
	h.mu.Unlock()
	if fn == nil {
		return nil, errors.New("vpp: uninitialized LinkHold has no startup-feature hooks")
	}
	return fn(), nil
}
