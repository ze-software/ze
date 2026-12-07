// Design: docs/architecture/behavior/peer-lifecycle.md -- configuration restore admission.
// Related: session_flow.go -- captured-session admission receipts.
// Related: source_policy_reload.go -- the receive frontier and destination writer barrier.

package reactor

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/events"
)

var errRestoreImportUnavailable = errors.New("BGP import unavailable while configuration restore needs recovery")

// HoldRestoreImports drains the affected running import rail and keeps old and
// candidate peer identities held until the restore coordinator knows the selected
// policy. ctx MUST supply an absolute deadline. The caller MUST Release on a
// known outcome or FailClosed if the completion deadline runs out after it
// may have submitted a firewall change.
func (a *reactorAPIAdapter) HoldRestoreImports(ctx context.Context, candidate map[string]any, owners []string) (pluginserver.RestoreImportHold, error) {
	completion, bounded := ctx.Deadline()
	if !bounded {
		return nil, errors.New("BGP restore import admission requires an absolute deadline")
	}
	deadline := completion.Add(-sourcePolicyReserve)
	clk := a.r.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	if !clk.Now().Before(deadline) {
		return nil, fmt.Errorf("BGP restore import admission cannot spare the %s completion reserve: %w", sourcePolicyReserve, context.DeadlineExceeded)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	loaded, err := a.loadPeersFromConfig(candidate)
	if err != nil {
		return nil, fmt.Errorf("resolve candidate BGP restore imports: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hold := &restoreImportHold{
		reactor: a.r, deadline: deadline, completion: completion, changed: make(chan struct{}),
		peers: make(map[restoreImportPeer]bool), groups: make(map[string]bool),
	}
	sources, err := hold.publish(loaded, owners)
	if err != nil {
		return nil, err
	}
	if err := hold.drain(ctx, sources); err != nil {
		hold.Release()
		return nil, err
	}
	return hold, nil
}

// restoreImportHold is published with an immutable selection. Future sessions
// use that selection while holding their own admission lock. Only the
// coordinator changes the outcome, so it cannot reopen evaluation merely by
// timing out or canceling the request. Safe for concurrent use after acquisition.
type restoreImportHold struct {
	reactor    *Reactor
	peers      map[restoreImportPeer]bool
	groups     map[string]bool
	deadline   time.Time
	completion time.Time
	changed    chan struct{}
	failed     atomic.Bool
	mu         sync.Mutex // serializes stopping affected sessions with known release
	receipts   []*AdmissionReceipt
}

// restoreImportPeer follows a configured peer across endpoint replacement.
// Unnamed peers have no editor identity and use their connection endpoint.
type restoreImportPeer struct {
	name     string
	group    string
	endpoint netip.AddrPort
}

type restoreImportSource struct {
	peer    *Peer
	session *Session
}

func restoreImportIdentity(settings *PeerSettings) restoreImportPeer {
	if settings.Name == "" {
		return restoreImportPeer{endpoint: settings.PeerKey()}
	}
	return restoreImportPeer{name: settings.Name, group: settings.GroupName}
}

func (h *restoreImportHold) matches(settings *PeerSettings) bool {
	if settings.IsDynamic {
		return h.groups[settings.GroupName]
	}
	return h.peers[restoreImportIdentity(settings)]
}

func namesRestoreImportOwner(policy filterapi.Policy, owners map[string]bool) bool {
	for _, ref := range policy.Filters() {
		if ref.Inactive {
			continue
		}
		owner, _, qualified := strings.Cut(ref.Name, ":")
		if qualified && owners[owner] {
			return true
		}
	}
	return false
}

func (h *restoreImportHold) selectPeer(settings *PeerSettings, owners map[string]bool) {
	if !namesRestoreImportOwner(settings.ImportPolicy, owners) {
		return
	}
	if settings.IsDynamic {
		h.groups[settings.GroupName] = true
		return
	}
	h.peers[restoreImportIdentity(settings)] = true
}

func (h *restoreImportHold) selectGroups(groups []*DynamicGroupConfig, owners map[string]bool) {
	for _, group := range groups {
		if namesRestoreImportOwner(group.Settings.ImportPolicy, owners) {
			h.groups[group.GroupName] = true
		}
	}
}

func (h *restoreImportHold) publish(candidate loadedConfig, owners []string) ([]restoreImportSource, error) {
	owned := make(map[string]bool, len(owners))
	for _, owner := range owners {
		owned[owner] = true
	}
	for _, peer := range candidate.peers {
		h.selectPeer(peer, owned)
	}
	h.selectGroups(candidate.groups.groups, owned)
	r := h.reactor
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, peer := range r.peers {
		h.selectPeer(peer.reloadSettingsSnapshot(), owned)
	}
	h.selectGroups(r.dynamicGroups, owned)
	if !r.restoreImports.CompareAndSwap(nil, h) {
		return nil, errors.New("a previous BGP restore import hold still owns admission")
	}
	// Establishment publishes its session pointer before the read loop can
	// enter UPDATE admission. A session that crossed admission before the
	// hold was published is therefore captured here. A later session reads
	// the same immutable selection before it can admit an UPDATE.
	return h.sourcesLocked(), nil
}

// sourcesLocked MUST hold the reactor lock to keep replacements from changing
// the peer set during capture. The captured sessions may still end. A peer
// whose session already ended can still have work in plugin subscriber queues.
func (h *restoreImportHold) sourcesLocked() []restoreImportSource {
	var sources []restoreImportSource
	for _, peer := range h.reactor.peers {
		if !h.matches(peer.settings) {
			continue
		}
		session := peer.establishedSession.Load()
		if session == nil && peer.receivePublication.Load() == nil {
			continue
		}
		sources = append(sources, restoreImportSource{peer: peer, session: session})
	}
	return sources
}

func (h *restoreImportHold) drain(ctx context.Context, sources []restoreImportSource) error {
	for _, entry := range sources {
		if entry.session == nil {
			continue
		}
		// An early receipt can shorten every remaining acquisition. Add back its
		// reserve because PauseAdmission reserves that same interval itself.
		pause, cancel := context.WithDeadline(ctx, h.completion)
		receipt, err := entry.session.PauseAdmission(pause, sourcePolicyReserve)
		cancel()
		if err != nil {
			return fmt.Errorf("peer %s: pause BGP restore import admission: %w", entry.peer.addrString, err)
		}
		h.receipts = append(h.receipts, receipt)
		if receipt.Deadline().Before(h.deadline) {
			h.deadline = receipt.Deadline()
			h.completion = receipt.CompletionDeadline()
		}
	}
	work, cancel := context.WithDeadline(ctx, h.deadline)
	defer cancel()
	if len(sources) > 0 {
		if err := h.settle(work, sources); err != nil {
			return err
		}
	}
	return work.Err()
}

func (h *restoreImportHold) settle(ctx context.Context, sources []restoreImportSource) error {
	for _, entry := range sources {
		if entry.session == nil {
			// The peer already joined its old publication worker before
			// clearing Established. Subscriber and writer barriers still apply.
			continue
		}
		if err := entry.peer.receiveCut().wait(ctx); err != nil {
			return fmt.Errorf("peer %s: drain admitted BGP updates for restore: %w", entry.peer.addrString, err)
		}
		if entry.peer.establishedSession.Load() != entry.session {
			return fmt.Errorf("peer %s: session replaced while settling its restore input", entry.peer.addrString)
		}
	}
	if api := h.reactor.api; api != nil {
		if err := drainRestoreImportSubscribers(ctx, api, sources); err != nil {
			return err
		}
		if err := h.reactor.drainRouteSubscribers(ctx); err != nil {
			return err
		}
	}
	if err := h.reactor.joinSourceWriters(ctx, nil); err != nil {
		return fmt.Errorf("drain BGP restore destination writers: %w", err)
	}
	for _, receipt := range h.receipts {
		if err := receipt.Check(); err != nil {
			return fmt.Errorf("BGP restore import admission expired while draining: %w", err)
		}
	}
	return nil
}

func drainRestoreImportSubscribers(ctx context.Context, api *pluginserver.Server, sources []restoreImportSource) error {
	namespace := events.LookupNamespaceID(bgpevents.Namespace)
	update := events.LookupEventTypeID(bgpevents.EventUpdate)
	seen := make(map[*process.Process]bool)
	for _, entry := range sources {
		for _, proc := range api.PeerScopedProcs(namespace, update, events.DirReceived, entry.peer.addrString, entry.peer.settings.Name) {
			if seen[proc] {
				continue
			}
			seen[proc] = true
			if err := proc.DrainEventsApplied(ctx); err != nil {
				return fmt.Errorf("drain received BGP update subscribers for restore: %w", err)
			}
		}
	}
	return nil
}

func (h *restoreImportHold) Deadline() time.Time { return h.deadline }

func (h *restoreImportHold) CompletionDeadline() time.Time { return h.completion }

// Release reopens evaluation only when the coordinator knows the selected
// policy. It can complete recovery after FailClosed, and MAY be repeated.
func (h *restoreImportHold) Release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.reactor.restoreImports.CompareAndSwap(h, nil) {
		return
	}
	if !h.failed.Load() {
		close(h.changed)
	}
	for _, receipt := range h.receipts {
		receipt.Release()
	}
}

// FailClosed starts stopping every affected established session, wakes pending
// UPDATE reads to refuse, and keeps the gate installed for future sessions.
// The coordinator MUST retain its ownership until recovery can Release.
func (h *restoreImportHold) FailClosed() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reactor.restoreImports.Load() != h {
		return
	}
	if h.failed.Swap(true) {
		return
	}
	h.reactor.mu.RLock()
	sources := h.sourcesLocked()
	h.reactor.mu.RUnlock()
	for _, entry := range sources {
		if entry.session != nil {
			entry.session.stopRestoreImport()
		}
	}
	close(h.changed)
}

// stopReplacement serializes loss of a new session with known recovery. A
// session from a gate that has since been released can stay Established.
func (h *restoreImportHold) stopReplacement(session *Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reactor.restoreImports.Load() == h {
		session.stopRestoreImport()
	}
}

// restoreImportHold reports the applicable gate while a Session owns the
// admission decision. Peer identity fields and its reactor link are fixed for
// the Session lifetime. The normal case reads one reactor atomic and returns.
func (s *Session) restoreImportHold() *restoreImportHold {
	peer := s.doctorPeer
	// refuse-by-default: guards beginFrameAdmission -- a standalone session has no peer policy to restore
	if peer == nil {
		return nil
	}
	// refuse-by-default: guards beginFrameAdmission -- an unattached peer has no reactor cutover
	if peer.reactor == nil {
		return nil
	}
	hold := peer.reactor.restoreImports.Load()
	// refuse-by-default: guards beginFrameAdmission -- a reactor without an active restore has no restore claim
	if hold == nil {
		return nil
	}
	// refuse-by-default: guards beginFrameAdmission -- only peers selected from affected owner policies enter the hold
	if !hold.matches(peer.settings) {
		return nil
	}
	return hold
}

// stopRestoreImport records the terminal cause before waking the session's
// existing cancel worker. The worker owns socket close, so one peer's writer
// cannot delay denying evaluation or stopping all the other peers.
func (s *Session) stopRestoreImport() {
	s.setCloseReason(errRestoreImportUnavailable)
	select {
	case s.errChan <- errRestoreImportUnavailable:
	default: // The cancel worker already has a terminal signal.
	}
}
