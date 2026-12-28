// Design: docs/architecture/doctor-and-health-checks.md -- named plugin readiness at End-of-RIB.
package reactor

import (
	"maps"
	"slices"
	"strings"
	"sync"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// sessionPluginReadiness belongs to one physical session. Its maps are bounded
// by the plugins selected for startup or delivery of this single peer-up.
type sessionPluginReadiness struct {
	mu            sync.Mutex
	pending       map[string]bool
	barrierFailed bool
	markerWithout map[string]bool
	inDelivery    map[string]int
	acked         map[string]bool
	waiters       map[string]chan struct{}
}

func (s *sessionPluginReadiness) ExpectPeerUp(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		s.pending = make(map[string]bool)
	}
	s.pending[name] = true
}

func (s *sessionPluginReadiness) AcknowledgePeerUp(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, name)
}

func (s *sessionPluginReadiness) PeerUpRefused() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.barrierFailed = true
}

func (r *Reactor) missingBootPlugins() []string {
	if r == nil {
		return nil
	}
	if !r.bootTimeout.Load() {
		return nil
	}
	if r.api != nil {
		return r.api.OutstandingBootPlugins(r.bootPluginNames)
	}
	if r.readyCount.Load() >= r.processCount.Load() {
		return nil
	}
	return r.bootPluginNames
}

// noteMarkerReadiness is called only after a marker actually reached the
// socket. A startup process can supply routes to this peer only when the
// published graph permits it. Until the graph exists startup has no grants to inspect.
func (p *Peer) noteMarkerReadiness(session *Session) {
	if session == nil {
		return
	}
	p.mu.RLock()
	r := p.reactor
	instance := p.settings.NetworkInstance
	p.mu.RUnlock()
	names := r.missingBootPlugins()
	graph := r.DeliveryGraph()
	receipt := &session.pluginReadiness
	receipt.mu.Lock()
	defer receipt.mu.Unlock()
	record := func(name string) {
		if receipt.markerWithout == nil {
			receipt.markerWithout = make(map[string]bool)
		}
		receipt.markerWithout[name] = true
	}
	for _, name := range names {
		if graph == nil || slices.Contains(graph.SendersForPeerInInstance(instance, p.addrString, bgpevents.SendUpdate), name) ||
			slices.Contains(graph.SendersForPeerInInstance(instance, p.addrString, bgpevents.SendRaw), name) {
			record(name)
		}
	}
	for name := range receipt.pending {
		record(name)
	}
}

// pluginReadinessFindings groups the still-missing names across current
// sessions, omitting any peer whose marker did not reach its socket.
func (r *Reactor) pluginReadinessFindings() []diagnostic.Diagnostic {
	boot := r.missingBootPlugins()
	affected := make(map[string][]string, len(boot))
	for _, name := range boot {
		affected[name] = nil
	}
	for _, peer := range r.peers {
		session := peer.currentSession()
		if session == nil {
			continue
		}
		receipt := &session.pluginReadiness
		receipt.mu.Lock()
		if receipt.barrierFailed {
			for name := range receipt.pending {
				if _, ok := affected[name]; !ok {
					affected[name] = nil
				}
			}
		}
		for name := range receipt.markerWithout {
			if slices.Contains(boot, name) || (receipt.barrierFailed && receipt.pending[name]) {
				affected[name] = append(affected[name], peer.addrString)
			}
		}
		receipt.mu.Unlock()
	}
	rows := make([]diagnostic.Diagnostic, 0, len(affected))
	for _, name := range slices.Sorted(maps.Keys(affected)) {
		message := "Plugin " + name + " did not finish BGP startup or acknowledge a peer-up delivery."
		peers := affected[name]
		if len(peers) != 0 {
			slices.Sort(peers)
			message += " Peers that sent End-of-RIB while it was unavailable: " + strings.Join(peers, ", ") + "."
		}
		rows = append(rows, liveDiagnostic(bgpserver.CodeDoctorBGPPluginsNotReady, diagnostic.SeverityError, message, bgpserver.PluginEventsUndeliveredFix))
	}
	return rows
}
