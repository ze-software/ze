// Design: docs/research/vpp-deployment-reference.md -- VPP link hold across process and manager lifetimes
// Related: link_hold_release.go -- parent-ordered release, terminal-down callbacks, and deny-ACL hooks
// Related: startup_feature.go -- StartupLinkHold declarations on startup features
// Related: process_peer.go -- ProcessLease identity that bounds held marks and links

package vpp

import (
	"errors"
	"fmt"
	"maps"
	"slices"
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
// the hold turns off. OutsideCommit marks a runtime-created link (such as a
// subscriber PPPoE session) that does not belong to an open configuration
// commit, so it may be marked and raised while a commit is open and wakes
// filter subscribers immediately when held.
type WaitingLink struct {
	SwIfIndex       uint32
	Name            string
	Owner           LinkOwner
	ParentSwIfIndex uint32
	HasParent       bool
	NeedsDenyACL    bool
	OutsideCommit   bool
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
// Safe for concurrent use. Callers MUST NOT hold external subsystem locks
// across OnConnected or ReleaseWaiting, and registered RaiseFunc or
// terminal-down callbacks run outside LinkHold.mu.
type LinkHold struct {
	mu                   sync.Mutex
	desired              bool
	hasConnected         bool
	lease                *ProcessLease
	lastRestarted        bool
	processSeq           uint64
	indexSeq             uint64
	mutSeq               map[uint32]uint64
	filtered             map[uint32]bool
	waiting              map[uint32]WaitingLink
	raised               map[uint32]bool
	openCommit           int
	openCommitLinks      map[uint32]bool
	upAtCommitStart      map[uint32]bool
	waitingAtCommitStart map[uint32]bool
	terminalDown         map[uint32]bool
	nextOwner            LinkOwner
	ownerByName          map[string]LinkOwner
	raisers              map[LinkOwner]RaiseFunc
	wakeNextID           uint64
	wakeSubs             map[uint64]chan struct{}
	downNextID           uint64
	downSubs             map[uint64]func(WaitingLink)
	startupHooks         func() []StartupLinkHold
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
		lastRestarted:        true,
		processSeq:           1,
		mutSeq:               make(map[uint32]uint64),
		filtered:             make(map[uint32]bool),
		waiting:              make(map[uint32]WaitingLink),
		raised:               make(map[uint32]bool),
		openCommitLinks:      make(map[uint32]bool),
		upAtCommitStart:      make(map[uint32]bool),
		waitingAtCommitStart: make(map[uint32]bool),
		terminalDown:         make(map[uint32]bool),
		ownerByName:          make(map[string]LinkOwner),
		raisers:              make(map[LinkOwner]RaiseFunc),
		wakeSubs:             make(map[uint64]chan struct{}),
		downSubs:             make(map[uint64]func(WaitingLink)),
		startupHooks:         startupFeatures.linkHolders,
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
// to wait before going admin up. Changing the hold state drops filtered marks
// while preserving waiting links so a commit that turns the hold off can
// release them after the commit ends (or an undone commit can turn the hold
// back on without losing them). Safe for concurrent use.
func (h *LinkHold) SetDesiredHold(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.desired == enabled {
		return
	}
	h.desired = enabled
	clear(h.filtered)
}

// DesiredHold reports whether the active configuration currently asks the hold
// to keep unfiltered links admin down. Safe for concurrent use.
func (h *LinkHold) DesiredHold() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.desired
}

// OnConnected records the connected VPP process lease and reports whether this
// connection belongs to a different (or unidentifiable) VPP process than the
// one previously tracked. Ownership of lease transfers to LinkHold, which
// closes replaced leases outside its mutex.
//
// On the first connection with a live lease, marks and waiting links stay empty
// and restarted is false. On subsequent connections, SameProcess equality keeps
// all per-process marks, waiting links, raised links, and open-commit links;
// any different, nil, or unobservable lease advances processSeq, clears all
// per-process state, and returns restarted=true. Safe for concurrent use.
func (h *LinkHold) OnConnected(lease *ProcessLease) (restarted bool) {
	h.mu.Lock()
	oldLease := h.lease
	if !h.hasConnected {
		h.hasConnected = true
		if leaseUsable(lease) {
			h.lease = lease
			h.lastRestarted = false
			h.mu.Unlock()
			return false
		}
		h.resetProcessStateLocked()
		h.lease = nil
		h.lastRestarted = true
		h.mu.Unlock()
		closeLeaseLogged(lease)
		return true
	}
	if oldLease != nil {
		if lease != nil {
			same, err := oldLease.SameProcess(lease)
			if err == nil && same {
				h.lease = lease
				h.lastRestarted = false
				h.mu.Unlock()
				if oldLease != lease {
					closeLeaseLogged(oldLease)
				}
				return false
			}
		}
	}
	h.resetProcessStateLocked()
	keepLease := leaseUsable(lease)
	if keepLease {
		h.lease = lease
	} else {
		h.lease = nil
	}
	h.lastRestarted = true
	h.mu.Unlock()
	if oldLease != nil && oldLease != lease {
		closeLeaseLogged(oldLease)
	}
	if !keepLease && lease != nil && lease != oldLease {
		closeLeaseLogged(lease)
	}
	return true
}

// DataplaneRestarted reports the same-process verdict of the most recent
// OnConnected call, returning true before the first identified connection or
// whenever the process could not be proven the same. The interface backend
// reads this instead of comparing leases separately so both always agree.
// Safe for concurrent use.
func (h *LinkHold) DataplaneRestarted() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastRestarted
}

// LastConnectRestarted is an alias for DataplaneRestarted for callers reading
// the latest connection transition. Safe for concurrent use.
func (h *LinkHold) LastConnectRestarted() bool {
	return h.DataplaneRestarted()
}

// Close releases any retained ProcessLease held by h. Idempotent and safe for
// concurrent use.
func (h *LinkHold) Close() error {
	h.mu.Lock()
	lease := h.lease
	h.lease = nil
	h.mu.Unlock()
	if lease != nil {
		return lease.Close()
	}
	return nil
}

func (h *LinkHold) resetProcessStateLocked() {
	h.processSeq++
	clear(h.mutSeq)
	clear(h.filtered)
	clear(h.waiting)
	clear(h.raised)
	clear(h.openCommitLinks)
	clear(h.upAtCommitStart)
	clear(h.waitingAtCommitStart)
	clear(h.terminalDown)
}

func leaseUsable(lease *ProcessLease) bool {
	if lease == nil {
		return false
	}
	same, err := lease.SameProcess(lease)
	return err == nil && same
}

func closeLeaseLogged(lease *ProcessLease) {
	if lease == nil {
		return
	}
	if err := lease.Close(); err != nil {
		logger().Warn("vpp: close replaced link-hold process lease",
			"code", codeDoctorVPPProcess, "fix", processReportFix, "error", err)
	}
}

// ShouldWait reports whether swIfIndex must wait before going admin up or
// opening its receive gates. Safe for concurrent use.
func (h *LinkHold) ShouldWait(swIfIndex uint32) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.desired {
		return false
	}
	if h.openCommitLinks[swIfIndex] {
		return true
	}
	return !h.filtered[swIfIndex]
}

// RequestUp asks the hold whether link may go admin up now. It returns
// held=true when the hold keeps the link down and will raise it later, and
// held=false when the caller may bring the link up immediately. Safe for
// concurrent use.
func (h *LinkHold) RequestUp(link WaitingLink) (held bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	idx := link.SwIfIndex
	if !h.desired {
		delete(h.waiting, idx)
		delete(h.terminalDown, idx)
		delete(h.openCommitLinks, idx)
		h.raised[idx] = true
		return false
	}
	if h.openCommit > 0 && !link.OutsideCommit {
		if !h.upAtCommitStart[idx] && !h.waitingAtCommitStart[idx] {
			h.openCommitLinks[idx] = true
		}
	}
	if h.filtered[idx] && !h.openCommitLinks[idx] {
		delete(h.waiting, idx)
		delete(h.terminalDown, idx)
		h.raised[idx] = true
		return false
	}
	h.waiting[idx] = link
	delete(h.terminalDown, idx)
	if link.OutsideCommit {
		h.notifyWakeLocked()
	}
	return true
}

// SetDown removes swIfIndex from the waiting, raised, and terminal-down sets
// when its owner sets the link admin down or closes it. Safe for concurrent
// use.
func (h *LinkHold) SetDown(swIfIndex uint32) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.waiting, swIfIndex)
	delete(h.raised, swIfIndex)
	delete(h.terminalDown, swIfIndex)
}

// OnCreated records that VPP created a link at swIfIndex, invalidating any
// prior filtered mark on that reused index. When an interface commit is open,
// the created link joins the open-commit set so passes of other owners do not
// mark or raise it before the commit's firewall apply or end. Safe for
// concurrent use.
func (h *LinkHold) OnCreated(swIfIndex uint32) {
	h.onCreated(swIfIndex, true)
}

// OnCreatedOutsideCommit records that VPP created a runtime link (such as a
// PPPoE subscriber session) outside any configuration commit. It invalidates
// any reused index mark without adding the link to openCommitLinks. Safe for
// concurrent use.
func (h *LinkHold) OnCreatedOutsideCommit(swIfIndex uint32) {
	h.onCreated(swIfIndex, false)
}

func (h *LinkHold) onCreated(swIfIndex uint32, fromCommit bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.indexSeq++
	h.mutSeq[swIfIndex] = h.indexSeq
	delete(h.filtered, swIfIndex)
	delete(h.waiting, swIfIndex)
	delete(h.raised, swIfIndex)
	delete(h.terminalDown, swIfIndex)
	delete(h.upAtCommitStart, swIfIndex)
	delete(h.waitingAtCommitStart, swIfIndex)
	if fromCommit && h.openCommit > 0 {
		h.openCommitLinks[swIfIndex] = true
		return
	}
	delete(h.openCommitLinks, swIfIndex)
}

// OnDeleted records that VPP deleted the link at swIfIndex, dropping any mark,
// waiting entry, raised state, open-commit state, or terminal-down flag for
// it. Safe for concurrent use.
func (h *LinkHold) OnDeleted(swIfIndex uint32) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.indexSeq++
	h.mutSeq[swIfIndex] = h.indexSeq
	delete(h.filtered, swIfIndex)
	delete(h.waiting, swIfIndex)
	delete(h.raised, swIfIndex)
	delete(h.openCommitLinks, swIfIndex)
	delete(h.terminalDown, swIfIndex)
	delete(h.upAtCommitStart, swIfIndex)
	delete(h.waitingAtCommitStart, swIfIndex)
}

// BeginOpenCommit marks the start of an interface commit transaction so links
// created or raised during it wait for that commit's filter apply or end.
// Nested calls are balanced by EndOpenCommit. Safe for concurrent use.
func (h *LinkHold) BeginOpenCommit() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.openCommit == 0 {
		h.upAtCommitStart = maps.Clone(h.raised)
		clear(h.waitingAtCommitStart)
		for idx := range h.waiting {
			h.waitingAtCommitStart[idx] = true
		}
	}
	h.openCommit++
}

// EndOpenCommit marks the end of an open interface commit transaction. When
// the last open commit ends, all open-commit link holds clear so the following
// pass may mark and raise them. Safe for concurrent use.
func (h *LinkHold) EndOpenCommit() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.openCommit == 0 {
		return
	}
	h.openCommit--
	if h.openCommit == 0 {
		clear(h.openCommitLinks)
		clear(h.upAtCommitStart)
		clear(h.waitingAtCommitStart)
	}
}

// TakeTicket captures the hold's process and mutation sequence before a filter
// pass lists interfaces. Safe for concurrent use.
func (h *LinkHold) TakeTicket() LinkTicket {
	h.mu.Lock()
	defer h.mu.Unlock()
	return LinkTicket{processSeq: h.processSeq, indexSeq: h.indexSeq}
}

// MarkFiltered marks each index in swIfIndexes as filtered when it belongs to
// the same VPP process and has not been created or deleted since ticket. Links
// belonging to an open commit are skipped unless isCommitApply is true, in
// which case they leave the open-commit set and are marked. Safe for
// concurrent use.
func (h *LinkHold) MarkFiltered(ticket LinkTicket, swIfIndexes []uint32, isCommitApply bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ticket.processSeq == 0 {
		return
	}
	if ticket.processSeq != h.processSeq {
		return
	}
	for _, idx := range swIfIndexes {
		if h.mutSeq[idx] > ticket.indexSeq {
			continue
		}
		if h.openCommitLinks[idx] {
			if !isCommitApply {
				continue
			}
			delete(h.openCommitLinks, idx)
		}
		h.filtered[idx] = true
	}
}

// FlushMarks drops every filtered mark when the filter engine flushes its
// rules, leaving waiting links and already-up links untouched. Safe for
// concurrent use.
func (h *LinkHold) FlushMarks() {
	h.mu.Lock()
	defer h.mu.Unlock()
	clear(h.filtered)
}

// HasWaitingLinks reports whether any link is currently waiting in the hold.
// When excludeOpenCommit is true, links belonging to an open commit are
// ignored. Safe for concurrent use.
func (h *LinkHold) HasWaitingLinks(excludeOpenCommit bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for idx := range h.waiting {
		if excludeOpenCommit && h.openCommitLinks[idx] {
			continue
		}
		return true
	}
	return false
}

// HasPendingWaitingLinks reports whether any waiting link still awaits rules
// or raising (excluding open-commit links when requested, and excluding links
// marked terminalDown after a VPP refusal). Safe for concurrent use.
func (h *LinkHold) HasPendingWaitingLinks(excludeOpenCommit bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for idx := range h.waiting {
		if excludeOpenCommit && h.openCommitLinks[idx] {
			continue
		}
		if h.terminalDown[idx] {
			continue
		}
		return true
	}
	return false
}

// WaitingLinks returns a snapshot of the links currently waiting in the hold,
// ordered by SwIfIndex. When excludeOpenCommit is true, links belonging to an
// open commit are omitted. Safe for concurrent use.
func (h *LinkHold) WaitingLinks(excludeOpenCommit bool) []WaitingLink {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.waiting) == 0 {
		return nil
	}
	out := make([]WaitingLink, 0, len(h.waiting))
	for idx, link := range h.waiting {
		if excludeOpenCommit && h.openCommitLinks[idx] {
			continue
		}
		out = append(out, link)
	}
	slices.SortFunc(out, func(a, b WaitingLink) int {
		if a.SwIfIndex < b.SwIfIndex {
			return -1
		}
		if a.SwIfIndex > b.SwIfIndex {
			return 1
		}
		return 0
	})
	return out
}

// ShouldSuppressDown reports whether the interface monitor must suppress
// interface/down for swIfIndex because Ze still has a try to come that can
// raise it. Safe for concurrent use.
func (h *LinkHold) ShouldSuppressDown(swIfIndex uint32) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.desired {
		return false
	}
	if _, waiting := h.waiting[swIfIndex]; !waiting {
		return false
	}
	return !h.terminalDown[swIfIndex]
}

// SubscribeWake registers a 1-buffered wake channel signaled when a non-commit
// link begins waiting (such as a new PPPoE session) or NotifyWake is called.
// Callers MUST invoke the returned unsubscribe function when stopping. Safe
// for concurrent use.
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

// NotifyWake signals every registered wake subscriber without blocking. Safe
// for concurrent use.
func (h *LinkHold) NotifyWake() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.notifyWakeLocked()
}

func (h *LinkHold) notifyWakeLocked() {
	for _, wake := range h.wakeSubs {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}
