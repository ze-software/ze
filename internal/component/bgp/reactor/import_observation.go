// Design: docs/architecture/plugin/rib-storage-design.md -- original received UPDATEs.
// Related: reactor_notify.go -- receive before the first import policy pass.
package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func (r *Reactor) observeBeforeImport(peer *Peer, session *Session, kind msgtype.MessageType, direction rpc.MessageDirection, payload []byte, update *wireu.WireUpdate) {
	if direction != rpc.DirectionReceived {
		return
	}
	if kind != msgtype.TypeUPDATE && kind != msgtype.TypeROUTEREFRESH {
		return
	}
	receive := importobserve.Receiver(r.eventBus)
	if receive == nil {
		return
	}
	if peer == nil {
		return
	}
	if session == nil {
		return
	}
	if session != peer.establishedSession.Load() {
		return
	}
	if peer.sourceOwner == 0 {
		return
	}
	connection := connectionIDOf(session)
	if connection == 0 {
		return
	}
	source := importSessionOf(peer, session, connection)
	if kind == msgtype.TypeUPDATE {
		if update != nil {
			receive(importobserve.Message{Session: source, Kind: importobserve.Update, Update: update})
		}
		return
	}
	refresh, err := message.UnpackRouteRefresh(payload)
	if err != nil {
		return
	}
	fam := family.Family{AFI: refresh.AFI, SAFI: refresh.SAFI}
	switch refresh.Subtype {
	case message.RouteRefreshBoRR:
		receive(importobserve.Message{Session: source, Kind: importobserve.RefreshBegin, Family: fam})
	case message.RouteRefreshEoRR:
		receive(importobserve.Message{Session: source, Kind: importobserve.RefreshEnd, Family: fam})
	case message.RouteRefreshNormal:
	}
}

func (r *Reactor) closeImportObservation(peer *Peer, connection uint64) {
	receive := importobserve.Receiver(r.eventBus)
	if receive != nil && connection != 0 {
		receive(importobserve.Message{
			Kind:    importobserve.Closed,
			Session: importobserve.Session{Owner: peer.sourceOwner, Connection: connection},
		})
	}
}

func (r *Reactor) openImportObservation(peer *Peer) {
	receive := importobserve.Receiver(r.eventBus)
	if receive == nil {
		return
	}
	session := peer.establishedSession.Load()
	connection := connectionIDOf(session)
	if connection == 0 {
		return
	}
	receive(importobserve.Message{
		Kind:    importobserve.Opened,
		Session: importSessionOf(peer, session, connection),
	})
}

// importSessionOf names the source an Opened or Update observation carries:
// the peer's configured address and name, its incarnation, the connection,
// and the remote AS the session negotiated (unknown while none is published),
// which `show rib bgp | limit asn <N> | pre-policy` selects by. session MUST be the
// established session connection belongs to.
func importSessionOf(peer *Peer, session *Session, connection uint64) importobserve.Session {
	settings := peer.Settings()
	return importobserve.Session{
		NetworkInstance: canonicalInstance(settings.NetworkInstance),
		Address:         settings.Address,
		Name:            settings.Name,
		Owner:           peer.sourceOwner,
		Connection:      connection,
		AS:              rpc.RemoteASOf(session.negotiatedPeerASNoWait()),
	}
}
