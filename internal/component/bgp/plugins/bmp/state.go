// Design: docs/architecture/plugin/plugin-relationships.md -- BMP monitored peer state
//
// Related: bmp.go -- plugin lifecycle, message dispatch

package bmp

import (
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	statusDone  = "done"
	statusError = "error"
)

// monitoredRouter tracks a remote BMP router that has connected to the receiver.
type monitoredRouter struct {
	Remote            string    `json:"remote"`
	SysName           string    `json:"sys-name"`
	SysDescr          string    `json:"sys-descr"`
	InitiationStrings []string  `json:"initiation-strings"`
	Since             time.Time `json:"since"`
}

// monitoredPeer tracks a BGP peer reported by a BMP router.
//
// Families are the address families the peer's Peer Up OPEN advertised, which
// RFC 9069 Section 6.1.1 requires a receiver to read: "A BMP receiver MUST
// process these capabilities to know which peer belongs to which address
// family." Empty when the OPEN advertised none, never defaulted.
//
// RIBPeer is the key the peer's pre-policy Adj-RIB-In routes are stored under
// in the RIB, the one `show rib bmp | limit peer <key>`
// matches. It is bmpPeerKey's answer, recorded at Peer Up, so a client names
// the peer by the RIB's own key rather than rebuilding it from Router and an
// address this struct omits.
//
// RIBFeeds lists every stream the router has sent routes on for this peer
// since its Peer Up, each with the RIB key its routes are stored under
// (bmpFeedKey): a post-policy or Adj-RIB-Out stream is kept apart from the
// pre-policy Adj-RIB-In one, so a client lists each by its own key.
type monitoredPeer struct {
	Router        string       `json:"router"`
	RIBPeer       string       `json:"rib-peer"`
	RIBFeeds      []ribFeedKey `json:"rib-feeds"`
	PeerAS        uint32       `json:"peer-as"`
	PeerBGPID     string       `json:"peer-bgp-id"`
	IsIPv6        bool         `json:"ipv6"`
	IsUp          bool         `json:"up"`
	Families      []string     `json:"families,omitempty"`
	PeerUpStrings []string     `json:"peer-up-strings"`
	Reason        uint8        `json:"down-reason,omitempty"`
}

// ribFeedKey names one stream of a monitored peer and its RIB key.
type ribFeedKey struct {
	Feed    ribFeed `json:"feed"`
	RIBPeer string  `json:"rib-peer"`
}

// hasFeed reports whether the peer's routes have arrived on feed.
func (p *monitoredPeer) hasFeed(feed ribFeed) bool {
	return slices.ContainsFunc(p.RIBFeeds, func(k ribFeedKey) bool { return k.Feed == feed })
}

// peerKey identifies a peer within a router's BMP session. Loc-RIB instances
// have no address and are identified by distinguisher and BGP ID (RFC 9069
// Section 6.1.1); other peer types use their address family and address.
type peerKey struct {
	router        string
	distinguisher uint64
	address       [16]byte
	peerType      uint8
	ipv6          bool
	bgpID         uint32
}

func peerStateKey(remote string, ph PeerHeader) peerKey {
	key := peerKey{
		router: remote, distinguisher: ph.Distinguisher, peerType: ph.PeerType,
	}
	if ph.PeerType == PeerTypeLocRIB {
		key.bgpID = ph.PeerBGPID
		return key
	}
	key.address = ph.Address
	key.ipv6 = ph.IsIPv6()
	if !key.ipv6 {
		// RFC 7854 Section 4.2: "It is 4 bytes long if an IPv4 address is
		// carried in this field (with the 12 most significant bytes
		// zero-filled)". The IPv4 peer is its final four octets, which is
		// all bmpPeerKey reads, so the two keys name the same peer.
		clear(key.address[:12])
	}
	return key
}

// collectorStatus tracks a sender collector connection.
type collectorStatus struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	Port      uint16 `json:"port"`
	Connected bool   `json:"connected"`
}

// bmpState holds all queryable state for the BMP plugin.
type bmpState struct {
	mu         sync.RWMutex
	routers    map[string]*monitoredRouter // remote addr -> router
	peers      map[peerKey]*monitoredPeer
	routePeers map[peerKey]struct{} // peers admitted via RouteMonitoring without a prior PeerUp
}

func newBMPState() *bmpState {
	return &bmpState{
		routers:    make(map[string]*monitoredRouter),
		peers:      make(map[peerKey]*monitoredPeer),
		routePeers: make(map[peerKey]struct{}),
	}
}

// addRouter registers a new BMP router session.
func (s *bmpState) addRouter(remote string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routers[remote] = &monitoredRouter{
		Remote: remote,
		Since:  time.Now(),
	}
}

// setRouterInfo takes ownership of the strings reported by an Initiation.
// The caller MUST NOT modify messages after this call.
func (s *bmpState) setRouterInfo(remote, sysName, sysDescr string, messages []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.routers[remote]
	if !ok {
		return
	}
	r.SysName = sysName
	r.SysDescr = sysDescr
	r.InitiationStrings = messages
}

// routerCount reports how many monitored router sessions are registered.
func (s *bmpState) routerCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.routers)
}

// removeRouter removes a router and all its peers.
func (s *bmpState) removeRouter(remote string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.routers, remote)
	for k := range s.peers {
		if k.router == remote {
			delete(s.peers, k)
		}
	}
	for k := range s.routePeers {
		if k.router == remote {
			delete(s.routePeers, k)
		}
	}
}

// peerUp records a peer as up, with the address families its Peer Up OPEN
// advertised (RFC 9069 Section 6.1.1), and takes ownership of its String TLVs.
// The caller MUST NOT modify messages after this call.
//
// It answers false, and records nothing, when the routers together have
// monitoredPeersMax peers and this one is new.
func (s *bmpState) peerUp(remote string, ph PeerHeader, families []family.Family, messages []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := peerStateKey(remote, ph)
	if _, known := s.peers[key]; !known {
		if _, routeOnly := s.routePeers[key]; !routeOnly {
			if len(s.peers)+len(s.routePeers) >= monitoredPeersMax {
				return false
			}
		}
	}
	delete(s.routePeers, key)
	var b textbuf.Buffer
	names := make([]string, 0, len(families))
	for _, fam := range families {
		names = append(names, fam.String())
	}
	s.peers[key] = &monitoredPeer{
		Router:        remote,
		RIBPeer:       bmpPeerKey(remote, ph),
		PeerAS:        ph.PeerAS,
		PeerBGPID:     b.Reset().Uint(uint64(ph.PeerBGPID >> 24)).Byte('.').Uint(uint64((ph.PeerBGPID >> 16) & 0xFF)).Byte('.').Uint(uint64((ph.PeerBGPID >> 8) & 0xFF)).Byte('.').Uint(uint64(ph.PeerBGPID & 0xFF)).String(),
		IsIPv6:        ph.IsIPv6(),
		IsUp:          true,
		Families:      names,
		PeerUpStrings: messages,
	}
	return true
}

// monitoredPeersMax bounds the peers of all monitored routers together. BMP has no
// login, and a Peer Up with a new Peer Distinguisher is a new peer.
const monitoredPeersMax = 50_000

// recordFeed notes that a Route Monitoring message of the stream ph names
// reached the RIB for its peer, so `show bmp | peers` lists that stream's key,
// and reports whether the peer fits within monitoredPeersMax. A peer without a
// prior Peer Up still counts against monitoredPeersMax so Route Monitoring
// cannot create unbounded per-peer RIB pools. The read lock answers the common
// case, a stream or peer already admitted.
func (s *bmpState) recordFeed(remote string, ph PeerHeader) bool {
	feed := ph.ribFeed()
	key := peerStateKey(remote, ph)
	s.mu.RLock()
	p, ok := s.peers[key]
	if ok {
		noted := p.hasFeed(feed)
		s.mu.RUnlock()
		if noted {
			return true
		}
	} else {
		_, admitted := s.routePeers[key]
		s.mu.RUnlock()
		if admitted {
			return true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.peers[key]; ok {
		if !p.hasFeed(feed) {
			// Kept in feed order, so the list reads the same whatever order the
			// streams first arrived in.
			at := len(p.RIBFeeds)
			for i, k := range p.RIBFeeds {
				if k.Feed > feed {
					at = i
					break
				}
			}
			p.RIBFeeds = slices.Insert(p.RIBFeeds, at, ribFeedKey{Feed: feed, RIBPeer: bmpFeedKey(p.RIBPeer, feed)})
		}
		return true
	}
	if _, admitted := s.routePeers[key]; admitted {
		return true
	}
	if len(s.peers)+len(s.routePeers) >= monitoredPeersMax {
		return false
	}
	if s.routePeers == nil {
		s.routePeers = make(map[peerKey]struct{})
	}
	s.routePeers[key] = struct{}{}
	return true
}

// peerDown marks a peer as down.
func (s *bmpState) peerDown(remote string, ph PeerHeader, reason uint8) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := peerStateKey(remote, ph)
	delete(s.routePeers, key)
	if p, ok := s.peers[key]; ok {
		p.IsUp = false
		p.Reason = reason
	}
}

// --- Command handlers ---
//
// Each *Command answers one branch of `show bmp` (cmd_show_view.go) in its
// named envelope; each *Rows answers the rows the bare tree and its totals
// read.

func (s *bmpState) sessionsCommand() (string, any, error) {
	return statusDone, map[string]any{branchSessions: s.sessionRows()}, nil
}

func (s *bmpState) sessionRows() []monitoredRouter {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sessions := make([]monitoredRouter, 0, len(s.routers))
	for _, r := range s.routers {
		sessions = append(sessions, *r)
		sessions[len(sessions)-1].InitiationStrings = slices.Clone(r.InitiationStrings)
	}
	return sessions
}

func (s *bmpState) peersCommand() (string, any, error) {
	return statusDone, map[string]any{branchPeers: s.peerRows()}, nil
}

func (s *bmpState) peerRows() []monitoredPeer {
	s.mu.RLock()
	defer s.mu.RUnlock()

	peers := make([]monitoredPeer, 0, len(s.peers))
	for _, p := range s.peers {
		peers = append(peers, *p)
		peers[len(peers)-1].PeerUpStrings = slices.Clone(p.PeerUpStrings)
		peers[len(peers)-1].Families = slices.Clone(p.Families)
		peers[len(peers)-1].RIBFeeds = slices.Clone(p.RIBFeeds)
	}
	return peers
}

func (s *bmpState) collectorsCommand(senders []*senderSession) (string, any, error) { //nolint:unparam // matches handler pattern
	return statusDone, map[string]any{branchCollectors: collectorRows(senders)}, nil
}

func collectorRows(senders []*senderSession) []collectorStatus {
	collectors := make([]collectorStatus, 0, len(senders))
	for _, ss := range senders {
		ss.connMu.Lock()
		connected := ss.conn != nil
		ss.connMu.Unlock()
		collectors = append(collectors, collectorStatus{
			Name:      ss.name,
			Address:   ss.address,
			Port:      ss.port,
			Connected: connected,
		})
	}
	return collectors
}
