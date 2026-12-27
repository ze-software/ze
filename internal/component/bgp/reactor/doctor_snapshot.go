// Design: docs/architecture/doctor-and-health-checks.md -- the snapshot the BGP engine's runtime doctor check judges
// Related: register_doctor_runtime.go -- the bgp-runtime check that turns a snapshot into findings
// Related: reactor.go -- StartWithContext publishes the reactor, abortStartup and cleanup withdraw it

package reactor

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// doctorSnapshot is what one running reactor holds that the bgp-runtime doctor
// check judges. It is a value: every string and slice in it is a copy, so a
// check reads it with no reactor lock held and no pointer into reactor data.
// A problem class adds its state here (reactor-wide) or to peerDoctorSnapshot
// (per peer), and its finding to bgpRuntimeFindings.
type doctorSnapshot struct {
	saved           map[doctorFindingKey]bool
	groups          []diagnostic.Diagnostic
	runtimeFindings []diagnostic.Diagnostic
	peerStart       peerStartSnapshot
	peers           []peerDoctorSnapshot // sorted by address
	neighborWatch   watchSnapshot
	listeners       []listenerSnapshot // sorted by endpoint
	cache           cacheSnapshot
}

// peerStartSnapshot holds the currently blocked peers and their remedy. The
// peer and family identify a configured family that still lacks a decoder.
type peerStartSnapshot struct {
	refused   bool
	peer      string   // the peer whose configured family nothing decodes
	family    string   // that family
	fix       string   // delete the undecoded family, or commit the correction
	heldPeers []string // every peer the closed barrier holds, by address
}

const peerStartCommitFix = "commit"

// peerDoctorSnapshot is one peer's state for the doctor check.
type peerDoctorSnapshot struct {
	address         string
	owner           string // the peer as its configuration names it (peerListenOwner)
	state           PeerState
	openValidation  openValidationSnapshot
	configFindings  []ConfigFinding
	runtimeFindings []diagnostic.Diagnostic
}

// openValidationSnapshot is the peer's last OPEN refused because a plugin that
// holds its OPEN policy could not be asked. plugins is empty while the last
// validation was answered, and at is set only when plugins is not empty.
type openValidationSnapshot struct {
	plugins      []string
	at           time.Time
	connectionID uint64
	provisional  bool
}

// watchSnapshot is the published state of one kernel table watch. cause is set
// only when status is neighborWatchStopped.
type watchSnapshot struct {
	status neighborWatchStatus
	cause  string
}

// listenerSnapshot is one BGP listener the reactor holds: the local endpoint it
// was created for and whether it accepts connections now.
type listenerSnapshot struct {
	endpoint string
	running  bool
}

// cacheSnapshot is the recent-UPDATE cache's occupancy. softLimit is the entry
// count the cache warns at, and 0 means it has none.
type cacheSnapshot struct {
	entries   int
	softLimit int
}

// undecodedFamilyRefusal is why StartPeers refused to start the peers: a
// configured peer names a family that neither the engine nor a plugin decodes.
type undecodedFamilyRefusal struct {
	address   netip.Addr
	owner     string // the peer as its configuration names it (peerListenOwner)
	family    string
	available []string // the families the running plugins decode
}

// Error names the peer, the family and the families plugins decode.
func (e *undecodedFamilyRefusal) Error() string {
	var b textbuf.Buffer
	return b.Str("peer ").Str(e.address.String()).Str(": family ").Str(e.family).
		Str(" has no decoder plugin\n  available: [").Str(strings.Join(e.available, " ")).Byte(']').String()
}

// fix is the config statement that deletes the family from the peer that
// names it.
func (e *undecodedFamilyRefusal) fix() string {
	var b textbuf.Buffer
	return b.Str("delete ").Str(e.owner).Str(" session family ").Str(e.family).String()
}

// recordOpenValidation keeps the verdict of the peer's last OPEN validation for
// the doctor check. An unanswered policy is recorded; an answer, whether it
// accepts the OPEN (nil) or rejects it, clears the record, because the plugin
// can be asked again. Any other error says the OPEN could not be put to the
// plugins at all, which tells nothing about them, so the record stands.
// Safe for concurrent use.
func (p *Peer) recordOpenValidation(verdict error, connectionID uint64, provisional bool) {
	if verdict == nil {
		p.openValidation.Store(nil)
		return
	}
	if unavailable, ok := errors.AsType[*bgpserver.OpenValidationUnavailableError](verdict); ok {
		p.openValidation.Store(&openValidationSnapshot{
			plugins: slices.Clone(unavailable.Plugins),
			at:      p.clock.Now(), connectionID: connectionID, provisional: provisional,
		})
		return
	}
	if _, ok := errors.AsType[*bgpserver.OpenValidationError](verdict); ok {
		p.openValidation.Store(nil)
	}
}

// doctorSnapshot copies the peer's state for the doctor check. Safe for
// concurrent use.
func (p *Peer) doctorSnapshot() peerDoctorSnapshot {
	p.mu.RLock()
	settings := new(PeerSettings)
	*settings = *p.settings
	importTemplate, exportTemplate := p.dynImportPolicy, p.dynExportPolicy
	p.mu.RUnlock()
	snapshot := peerDoctorSnapshot{
		address: settings.Address.String(),
		owner:   peerListenOwner(settings),
		state:   p.State(),
	}
	snapshot.runtimeFindings = p.livePeerFindings(settings, snapshot.state)
	snapshot.runtimeFindings = p.policyCompilationFindings(settings, importTemplate, exportTemplate, snapshot.runtimeFindings)
	snapshot.runtimeFindings = p.refusalFindings(settings, snapshot.runtimeFindings)
	if p.importHoldExpired.Load() {
		snapshot.runtimeFindings = append(snapshot.runtimeFindings, liveDiagnostic(codeDoctorBGPConfigNotInEffect, diagnostic.SeverityError,
			"BGP peer "+p.addrString+" resumed input after its import policy transaction hold expired before a receipt arrived.", configEffectFix))
	}
	snapshot.configFindings = PrefixStaleFindings(settings, p.clock.Now())
	if snapshot.state == PeerStateEstablished && settings.IsDynamic && settings.PeerAS != 0 {
		for _, absence := range RFC8212Absences(settings) {
			snapshot.configFindings = append(snapshot.configFindings, ConfigFinding{
				Code: CodeDoctorBGPRFC8212NoPolicy, Subject: snapshot.owner,
				Direction: absence.Direction,
				Message:   "member " + snapshot.address + ": " + absence.Message, Fix: absence.Fix,
			})
		}
	}
	if session := p.currentSession(); session != nil {
		session.defaultOriginateMu.Lock()
		for fam, finding := range session.defaultOriginateRefusals {
			if settings.DefaultOriginate[fam] {
				snapshot.configFindings = append(snapshot.configFindings, finding)
			}
		}
		session.defaultOriginateMu.Unlock()
	}
	if unavailable := p.openValidation.Load(); unavailable != nil {
		snapshot.openValidation = *unavailable
		snapshot.openValidation.plugins = slices.Clone(unavailable.plugins)
	}
	return snapshot
}

// recordDefaultOriginate updates the result of an actual origination or
// renewal. A flushed announcement or an intentional condition rejection
// clears only its own address family.
func (s *Session) recordDefaultOriginate(fam string, finding ConfigFinding) {
	s.defaultOriginateMu.Lock()
	defer s.defaultOriginateMu.Unlock()
	if finding.Code == "" {
		delete(s.defaultOriginateRefusals, fam)
		return
	}
	if s.defaultOriginateRefusals == nil {
		s.defaultOriginateRefusals = make(map[string]ConfigFinding)
	}
	s.defaultOriginateRefusals[fam] = finding
}

// doctorSnapshot copies what the reactor holds for the doctor check. It is
// built only when a check asks, never on a hot path. Safe for concurrent use;
// MUST NOT be called with r.mu held.
func (r *Reactor) doctorSnapshot() doctorSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshot := doctorSnapshot{peers: make([]peerDoctorSnapshot, 0, r.totalPeerCountLocked())}
	for _, inst := range r.activeInstancesLocked() {
		instPrefix := operatorInstancePrefix(inst)
		for _, group := range r.dynamicGroupsLocked(inst) {
			if last := group.Refusals.last.Load(); last != nil {
				var message textbuf.Buffer
				snapshot.groups = append(snapshot.groups, diagnostic.Diagnostic{
					Code: CodeDoctorBGPDynamicPeerRefused, Severity: diagnostic.SeverityError,
					Message: message.Str(instPrefix).Str("BGP group ").Str(group.GroupName).Str(" refused ").
						Uint(group.Refusals.Count()).Str(" incoming connections. Last refusal at ").
						Str(last.at.UTC().Format(time.RFC3339)).Str(": ").Str(last.cause).String(),
					Fix: last.fix,
				})
			}
		}
	}
	r.forEachPeerLocked(func(k peerKey, peer *Peer) {
		status := peer.doctorSnapshot()
		if row, ok := r.fwdPool.forwardCongestionFinding(k.addr, peer); ok {
			status.runtimeFindings = append(status.runtimeFindings, row)
		}
		snapshot.peers = append(snapshot.peers, status)
	})
	slices.SortFunc(snapshot.peers, func(a, b peerDoctorSnapshot) int {
		if cmp := strings.Compare(a.address, b.address); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.owner, b.owner)
	})

	if r.peerStartRefusal != nil {
		addressCount := make(map[netip.Addr]int, r.totalPeerCountLocked())
		r.forEachPeerLocked(func(k peerKey, _ *Peer) {
			addressCount[k.addr.Addr()]++
		})
		held := make(map[peerKey]*Peer)
		r.forEachPeerLocked(func(k peerKey, peer *Peer) {
			if !peer.releasedAfterRefusal {
				held[k] = peer
				label := peer.addrString
				if addressCount[k.addr.Addr()] > 1 {
					label = k.addr.String()
				}
				if k.instance != "" {
					label = k.instance + "/" + label
				}
				snapshot.peerStart.heldPeers = append(snapshot.peerStart.heldPeers, label)
			}
		})
		slices.Sort(snapshot.peerStart.heldPeers)
		snapshot.peerStart.refused = len(held) != 0
		snapshot.peerStart.fix = peerStartCommitFix
		if current := r.validatePeerFamiliesByKey(held); current != nil {
			snapshot.peerStart.peer = current.address.String()
			snapshot.peerStart.family = current.family
			snapshot.peerStart.fix = current.fix()
		}
	}

	watch := r.neighborWatchState()
	snapshot.neighborWatch.status = watch.status
	if watch.err != nil {
		snapshot.neighborWatch.cause = watch.err.Error()
	}

	if r.listener != nil {
		snapshot.listeners = append(snapshot.listeners,
			listenerSnapshot{endpoint: r.config.ListenAddr, running: r.listener.Running()})
	}
	r.forEachListenerLocked(func(k listenerKey, listener *Listener) {
		endpoint := k.addr
		if k.instance != "" {
			endpoint += " (" + k.instance + ")"
		}
		snapshot.listeners = append(snapshot.listeners,
			listenerSnapshot{endpoint: endpoint, running: listener.Running()})
	})
	slices.SortFunc(snapshot.listeners, func(a, b listenerSnapshot) int {
		return strings.Compare(a.endpoint, b.endpoint)
	})

	if r.recentUpdates != nil {
		snapshot.cache.entries, snapshot.cache.softLimit = r.recentUpdates.occupancy()
	}
	snapshot.runtimeFindings = r.configIssues.findings(r.liveReactorFindings())
	return snapshot
}

// doctorReactorSet is the reactors whose run is live, which the bgp-runtime
// check judges. A daemon runs one reactor; the set holds as many as were
// started and not yet stopped, so it is bounded by the reactors that run.
// StartWithContext publishes a reactor, and abortStartup and cleanup withdraw
// it. Safe for concurrent use.
type doctorReactorSet struct {
	mu      sync.Mutex
	running []*Reactor
}

// doctorReactors is the set the registered bgp-runtime check reads.
var doctorReactors doctorReactorSet

// publish adds r to the set. The caller MUST withdraw r when its run ends.
func (s *doctorReactorSet) publish(r *Reactor) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if slices.Contains(s.running, r) {
		return
	}
	s.running = append(s.running, r)
}

// withdraw removes r from the set, and does nothing when r is not in it. MUST
// be called when the run publish announced ends.
func (s *doctorReactorSet) withdraw(r *Reactor) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.running = slices.DeleteFunc(s.running, func(running *Reactor) bool { return running == r })
}

// diagnostics answers the findings of every reactor in the set. The set's lock
// is released before a reactor is read: publish runs under the reactor's own
// lock, so holding both here would order them the other way round.
func (s *doctorReactorSet) diagnostics(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	s.mu.Lock()
	running := slices.Clone(s.running)
	s.mu.Unlock()

	var findings []diagnostic.Diagnostic
	for _, r := range running {
		snapshot := r.doctorSnapshot()
		if ctx.Tree != nil && r.doctorConfigFindings != nil && slices.ContainsFunc(snapshot.peers, hasConfigFinding) {
			findings := r.doctorConfigFindings(ctx)
			snapshot.saved = make(map[doctorFindingKey]bool, len(findings))
			for _, finding := range findings {
				snapshot.saved[finding.key()] = true
			}
		}
		findings = append(findings, bgpRuntimeFindings(&snapshot)...)
	}
	return findings
}

// A healthy reactor has no row the saved tree can explain. Rebuilding that
// tree's BGP populations is needed only when there is an overlap to decide.
func hasConfigFinding(peer peerDoctorSnapshot) bool {
	return len(peer.configFindings) != 0
}
