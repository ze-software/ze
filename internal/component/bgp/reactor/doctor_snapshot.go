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
	peerStart     peerStartSnapshot
	peers         []peerDoctorSnapshot // sorted by address
	neighborWatch watchSnapshot
	listeners     []listenerSnapshot // sorted by endpoint
	cache         cacheSnapshot
}

// peerStartSnapshot is the peer start barrier as StartPeers left it. peer,
// family, fix and heldPeers are set only when refused is true.
type peerStartSnapshot struct {
	refused   bool
	peer      string   // the peer whose configured family nothing decodes
	family    string   // that family
	fix       string   // the statement that deletes the family from the peer
	heldPeers []string // every peer the closed barrier holds, by address
}

// peerDoctorSnapshot is one peer's state for the doctor check.
type peerDoctorSnapshot struct {
	address        string
	owner          string // the peer as its configuration names it (peerListenOwner)
	state          PeerState
	openValidation openValidationSnapshot
}

// openValidationSnapshot is the peer's last OPEN refused because a plugin that
// holds its OPEN policy could not be asked. plugins is empty while the last
// validation was answered, and at is set only when plugins is not empty.
type openValidationSnapshot struct {
	plugins []string
	at      time.Time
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

// openValidationUnavailable is one OPEN refused because the named plugins hold
// the peer's OPEN policy and did not answer.
type openValidationUnavailable struct {
	plugins []string
	at      time.Time
}

// recordOpenValidation keeps the verdict of the peer's last OPEN validation for
// the doctor check. An unanswered policy is recorded; an answer, whether it
// accepts the OPEN (nil) or rejects it, clears the record, because the plugin
// can be asked again. Any other error says the OPEN could not be put to the
// plugins at all, which tells nothing about them, so the record stands.
// Safe for concurrent use.
func (p *Peer) recordOpenValidation(verdict error) {
	if verdict == nil {
		p.openValidation.Store(nil)
		return
	}
	if unavailable, ok := errors.AsType[*bgpserver.OpenValidationUnavailableError](verdict); ok {
		p.openValidation.Store(&openValidationUnavailable{
			plugins: slices.Clone(unavailable.Plugins),
			at:      p.clock.Now(),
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
	settings := p.Settings()
	snapshot := peerDoctorSnapshot{
		address: settings.Address.String(),
		owner:   peerListenOwner(settings),
		state:   p.State(),
	}
	if unavailable := p.openValidation.Load(); unavailable != nil {
		snapshot.openValidation = openValidationSnapshot{
			plugins: slices.Clone(unavailable.plugins),
			at:      unavailable.at,
		}
	}
	return snapshot
}

// doctorSnapshot copies what the reactor holds for the doctor check. It is
// built only when a check asks, never on a hot path. Safe for concurrent use;
// MUST NOT be called with r.mu held.
func (r *Reactor) doctorSnapshot() doctorSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshot := doctorSnapshot{peers: make([]peerDoctorSnapshot, 0, len(r.peers))}
	for _, peer := range r.peers {
		snapshot.peers = append(snapshot.peers, peer.doctorSnapshot())
	}
	slices.SortFunc(snapshot.peers, func(a, b peerDoctorSnapshot) int {
		return strings.Compare(a.address, b.address)
	})

	// A refused barrier stays closed for the run, so it holds every peer.
	if refusal := r.peerStartRefusal; refusal != nil {
		held := make([]string, len(snapshot.peers))
		for i := range snapshot.peers {
			held[i] = snapshot.peers[i].address
		}
		snapshot.peerStart = peerStartSnapshot{
			refused:   true,
			peer:      refusal.address.String(),
			family:    refusal.family,
			fix:       refusal.fix(),
			heldPeers: held,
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
	for endpoint, listener := range r.listeners {
		snapshot.listeners = append(snapshot.listeners,
			listenerSnapshot{endpoint: endpoint, running: listener.Running()})
	}
	slices.SortFunc(snapshot.listeners, func(a, b listenerSnapshot) int {
		return strings.Compare(a.endpoint, b.endpoint)
	})

	snapshot.cache.entries, snapshot.cache.softLimit = r.recentUpdates.occupancy()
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
func (s *doctorReactorSet) diagnostics() []diagnostic.Diagnostic {
	s.mu.Lock()
	running := slices.Clone(s.running)
	s.mu.Unlock()

	var findings []diagnostic.Diagnostic
	for _, r := range running {
		snapshot := r.doctorSnapshot()
		findings = append(findings, bgpRuntimeFindings(&snapshot)...)
	}
	return findings
}
