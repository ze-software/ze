// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
package adj_rib_in

import (
	"bytes"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

type prePolicyStore struct {
	mu               sync.RWMutex
	config           prePolicyConfig
	sessions         map[uint64]*prePolicySession
	paths            int
	wireBytes        int
	inspectionPolicy atomic.Pointer[policy.Registry]
}

type prePolicySession struct {
	source           importobserve.Session
	snapshotFromOpen bool
	families         map[family.Family]*prePolicyFamily
}

type prePolicyFamily struct {
	ready      bool
	refreshing bool
	incomplete bool
	paths      map[prePolicyPathKey]prePolicyPath
}

type prePolicyPathKey struct {
	identity  string
	pathID    uint32
	hasPathID bool
}

type prePolicyPath struct {
	nlri       []byte
	attributes []byte
	nextHop    []byte
	asn4       bool
}

func (p prePolicyPath) size(key prePolicyPathKey) int {
	return len(key.identity) + len(p.nlri) + len(p.attributes) + len(p.nextHop)
}

func (s *prePolicyStore) installConfig(config prePolicyConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config = config
	s.sessions = nil
	s.paths, s.wireBytes = 0, 0
}

func (c prePolicyConfig) matches(peer importobserve.Session, fam family.Family) bool {
	return c.peers[peer.Name][fam] || c.peers[peer.Address.String()][fam]
}

func (c prePolicyConfig) watches(peer importobserve.Session) bool {
	return len(c.peers[peer.Name]) > 0 || len(c.peers[peer.Address.String()]) > 0
}

func (s *prePolicyStore) observe(event importobserve.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	source := event.Session
	if source.Owner == 0 {
		return
	}
	if source.Connection == 0 {
		return
	}
	session := s.sessions[source.Owner]
	if event.Kind == importobserve.Closed {
		if session != nil && session.source.Connection == source.Connection {
			s.removeSession(session)
		}
		return
	}
	if len(s.config.peers) == 0 {
		return
	}
	if !s.config.watches(source) {
		return
	}
	if session != nil && session.source.Connection > source.Connection {
		return
	}
	if session == nil || session.source.Connection != source.Connection {
		if session != nil {
			s.removeSession(session)
		}
		session = &prePolicySession{source: source, snapshotFromOpen: event.Kind == importobserve.Opened, families: make(map[family.Family]*prePolicyFamily)}
		if s.sessions == nil {
			s.sessions = make(map[uint64]*prePolicySession)
		}
		s.sessions[source.Owner] = session
	}
	switch event.Kind {
	case importobserve.Opened:
		// A duplicate lifecycle notification must not turn an incomplete
		// already collecting session into a proven initial snapshot.
	case importobserve.Update:
		s.observeUpdate(session, event.Update)
	case importobserve.RefreshBegin:
		if fam := s.lookupFamily(session, event.Family); fam != nil {
			s.clearFamily(fam)
			fam.ready, fam.refreshing, fam.incomplete = false, true, false
		}
	case importobserve.RefreshEnd:
		if fam := s.lookupFamily(session, event.Family); fam != nil && fam.refreshing {
			fam.refreshing, fam.ready = false, !fam.incomplete
		}
	case importobserve.Closed:
	}
}

func (s *prePolicyStore) lookupFamily(session *prePolicySession, fam family.Family) *prePolicyFamily {
	if !s.config.matches(session.source, fam) {
		return nil
	}
	view := session.families[fam]
	if view == nil {
		view = &prePolicyFamily{paths: make(map[prePolicyPathKey]prePolicyPath)}
		session.families[fam] = view
	}
	return view
}

func (s *prePolicyStore) removeSession(session *prePolicySession) {
	for _, fam := range session.families {
		s.clearFamily(fam)
	}
	delete(s.sessions, session.source.Owner)
}

func (s *prePolicyStore) clearFamily(fam *prePolicyFamily) {
	for key := range fam.paths {
		s.removePath(fam, key)
	}
}

func (s *prePolicyStore) removePath(fam *prePolicyFamily, key prePolicyPathKey) {
	if previous, ok := fam.paths[key]; ok {
		delete(fam.paths, key)
		s.paths--
		s.wireBytes -= previous.size(key)
	}
}

func (s *prePolicyStore) observeUpdate(session *prePolicySession, update *wireu.WireUpdate) {
	if update == nil {
		return
	}
	if familyID, eor := update.IsEOR(); eor {
		if fam := s.lookupFamily(session, familyID); fam != nil && session.snapshotFromOpen && !fam.refreshing {
			fam.ready = !fam.incomplete
		}
		return
	}
	encoding := bgpctx.Registry.Get(update.SourceCtxID())
	if encoding == nil {
		s.markSessionIncomplete(session)
		return
	}
	attrs, attrsErr := update.Attrs()
	if attrsErr != nil {
		s.markSessionIncomplete(session)
		return
	}
	ipWithdraw, ipWithdrawErr := update.Withdrawn()
	if ipWithdrawErr != nil {
		s.markSessionIncomplete(session)
		return
	}
	mpWithdraw, mpWithdrawErr := update.MPUnreach()
	if mpWithdrawErr != nil {
		s.markSessionIncomplete(session)
		return
	}
	ipAnnounce, ipAnnounceErr := update.NLRI()
	if ipAnnounceErr != nil {
		s.markSessionIncomplete(session)
		return
	}
	mpAnnounce, mpAnnounceErr := update.MPReach()
	if mpAnnounceErr != nil {
		s.markSessionIncomplete(session)
		return
	}

	path := prePolicyPath{asn4: encoding.ASN4()}
	if attrs != nil {
		path.attributes = attrs.Packed()
	}
	s.applySection(session, family.IPv4Unicast, ipWithdraw, encoding, true, path)
	if mpWithdraw != nil {
		s.applySection(session, mpWithdraw.Family(), mpWithdraw.WithdrawnBytes(), encoding, true, path)
	}
	_, _, path.nextHop, _ = attribute.AttrFind(path.attributes, attribute.AttrNextHop)
	s.applySection(session, family.IPv4Unicast, ipAnnounce, encoding, false, path)
	if mpAnnounce != nil {
		path.nextHop = mpAnnounce.NextHopBytes()
		s.applySection(session, mpAnnounce.Family(), mpAnnounce.NLRIBytes(), encoding, false, path)
	}
}

func (s *prePolicyStore) markSessionIncomplete(session *prePolicySession) {
	for _, peer := range []string{session.source.Name, session.source.Address.String()} {
		for fam := range s.config.peers[peer] {
			s.lookupFamily(session, fam).incomplete = true
		}
	}
}

func (s *prePolicyStore) applySection(session *prePolicySession, familyID family.Family, body []byte, encoding *bgpctx.EncodingContext, withdraw bool, path prePolicyPath) {
	if len(body) == 0 {
		return
	}
	fam := s.lookupFamily(session, familyID)
	if fam == nil {
		return
	}
	split := nlrisplit.Get(familyID)
	if withdraw {
		split = nlrisplit.GetWithdraw(familyID)
	}
	if split == nil {
		fam.incomplete = true
		return
	}
	routeKey := nlrisplit.GetPrefixKey(familyID)
	if routeKey == nil {
		fam.incomplete = true
		return
	}
	addPath := encoding.AddPath(familyID)
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	_, err := split(body, addPath, func(framed []byte) bool {
		pathID, payload, pathErr := nlri.SplitPathID(framed, addPath)
		if pathErr != nil {
			fam.incomplete = true
			return false
		}
		identity, keyErr := routeKey(payload, scratch[:], withdraw)
		if keyErr != nil {
			fam.incomplete = true
			return true
		}
		key := prePolicyPathKey{identity: string(identity), pathID: pathID, hasPathID: addPath}
		s.removePath(fam, key)
		if !withdraw {
			path.nlri = payload
			s.addPath(fam, key, path)
		}
		return true
	})
	if err != nil {
		fam.incomplete = true
	}
}

func (s *prePolicyStore) addPath(fam *prePolicyFamily, key prePolicyPathKey, path prePolicyPath) {
	size := path.size(key)
	if s.paths >= s.config.maxPaths {
		fam.incomplete = true
		return
	}
	if size > s.config.maxBytes-s.wireBytes {
		fam.incomplete = true
		return
	}
	path.nlri = bytes.Clone(path.nlri)
	path.attributes = bytes.Clone(path.attributes)
	path.nextHop = bytes.Clone(path.nextHop)
	fam.paths[key] = path
	s.paths++
	s.wireBytes += size
}
