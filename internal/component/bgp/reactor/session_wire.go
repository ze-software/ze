// Design: docs/architecture/mrt.md — observation independent of semantic delivery.
package reactor

import (
	"encoding/binary"
	"io"
	"net/netip"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// observeReceivedWire borrows a complete original message synchronously. Observers MUST
// copy bytes they retain and MUST NOT reenter Session writes. Semantic rejection
// and synthetic withdrawals cannot affect this boundary.
func (s *Session) observeReceivedWire(wire []byte) {
	if s.onWireMessage == nil {
		return
	}
	s.mu.RLock()
	ctxID := s.recvCtxID
	endpoints := s.transport.Load()
	s.mu.RUnlock()
	s.onWireMessage(wire, ctxID, false, endpoints)
}

// observedBGPWriter belongs to one connection epoch and is called only under
// Session.writeMu. The usual whole-frame path borrows Write's bytes; a frame
// crossing writes uses at most the BGP maximum (65535 octets) of lazy storage.
// No staged-but-unflushed UPDATE is reported as sent.
//
// It is also the session's socket boundary: writeOpen is true from the start
// of Write until it returns, so a writeOpen the write path's holder finds still
// set when it releases the path is a socket write a panic unwound through
// (Session.discardInterruptedWrite).
type observedBGPWriter struct {
	writer    io.Writer
	session   *Session
	partial   []byte
	context   atomic.Uint32
	transport *sessionTransport
	invalid   bool
	writeOpen bool
	// callerFramed marks the final, opaque full-packet diagnostic write.
	// Earlier encoder-owned bytes have already passed through this observer.
	callerFramed bool
	// Only completed EOR frames of this connection epoch are recorded here.
	// Protected by Session.writeMu; replacement writers start with an empty set.
	sentEOR map[family.Family]bool
	// postponedRefresh holds the families whose refresh the reactor answers once
	// their End-of-RIB is written. Protected by Session.writeMu; it ends with this
	// connection and MUST NOT be copied into a replacement writer.
	postponedRefresh map[family.Family]bool
	// lastUpdate is the message ID of the last UPDATE of this connection that was
	// published to the subscribers of sent messages. The answer to a bound BoRR names
	// it (SendBoundRefresh). Protected by Session.writeMu.
	lastUpdate uint64
	// lastUnselected is lastUpdate without the output of SelectRoutes, its withdrawals
	// included. The answer to the selecting owner names it (SelectRefresh): that owner
	// has the receipt of each of those writes, so it waits for no sent event of them.
	// Protected by Session.writeMu.
	lastUnselected uint64
}

// noteUpdatePublishedHeld records that the UPDATE with message ID id was published to
// the subscribers of sent messages. An opaque packet publishes no event, so it MUST NOT
// be noted. Caller MUST hold s.writeMu, with s.sentForward still that of the write.
func (s *Session) noteUpdatePublishedHeld(id uint64) {
	if s.wireWriter == nil {
		return
	}
	s.wireWriter.lastUpdate = id
	if item := s.sentForward; item == nil || item.authority != adjOutSelected {
		s.wireWriter.lastUnselected = id
	}
}

// lastUpdateHeld answers the message ID of the last UPDATE of this connection that
// has a sent event, and zero when none has. Caller MUST hold s.writeMu.
func (s *Session) lastUpdateHeld() uint64 {
	if s.wireWriter == nil {
		return 0
	}
	return s.wireWriter.lastUpdate
}

// lastUnselectedHeld is lastUpdateHeld without the selected output (lastUnselected).
// Caller MUST hold s.writeMu.
func (s *Session) lastUnselectedHeld() uint64 {
	if s.wireWriter == nil {
		return 0
	}
	return s.wireWriter.lastUnselected
}

// Write offers data to the socket, then to the observers. Called only under
// Session.writeMu, which also guards writeOpen.
func (w *observedBGPWriter) Write(data []byte) (int, error) {
	w.writeOpen = true
	n, err := w.writer.Write(data)
	if n > 0 {
		if !w.invalid {
			w.observe(data[:n])
		}
	}
	w.writeOpen = false
	return n, err
}

// observe frames accepted transport bytes, including n > 0 with an error.
// RFC 6396 Section 4.4.2: "Only one BGP message SHALL be encoded in the
// BGP4MP_MESSAGE Subtype."
// The observer therefore preserves each accepted frame boundary.
func (w *observedBGPWriter) observe(data []byte) {
	for len(data) > 0 {
		if len(w.partial) != 0 {
			if len(w.partial) < 19 {
				take := min(19-len(w.partial), len(data))
				w.partial = append(w.partial, data[:take]...)
				data = data[take:]
				if len(w.partial) < 19 {
					return
				}
			}
			length := int(binary.BigEndian.Uint16(w.partial[16:18]))
			if length < 19 {
				w.invalidFrame(length)
				return
			}
			take := min(length-len(w.partial), len(data))
			w.partial = append(w.partial, data[:take]...)
			data = data[take:]
			if len(w.partial) == length {
				w.complete(w.partial)
				w.partial = w.partial[:0]
			}
			continue
		}
		if len(data) >= 19 {
			length := int(binary.BigEndian.Uint16(data[16:18]))
			if length < 19 {
				w.invalidFrame(length)
				return
			}
			if length <= len(data) {
				w.complete(data[:length])
				data = data[length:]
				continue
			}
		}
		if w.partial == nil {
			w.partial = make([]byte, 0, 65535)
		}
		w.partial = append(w.partial, data...)
		return
	}
}

// invalidFrame ends observation on this connection. An opaque diagnostic
// packet already retires the connection through finishRawWrite.
func (w *observedBGPWriter) invalidFrame(length int) {
	w.invalid = true
	if w.callerFramed {
		return
	}
	reportEngineDefect("outbound message observer",
		"The outbound observer could not record a BGP message because the encoded frame length was invalid.")
	sessionLogger().Error("cannot observe outbound BGP: invalid frame length",
		"code", diagnostic.CodeDoctorInternalDefect, "length", length, "fix", exampleShowErrors)
}

// dispatchObservedWire borrows the immutable epoch identity for this synchronous
// call. Callers MUST keep that identity unchanged for the connection's lifetime.
// It must not acquire Peer or Session locks: teardown can flush a transport while
// holding Session.mu. Active observers receive a call-local snapshot so send
// and receive observation never mutate the shared epoch identity.
func (r *Reactor) dispatchObservedWire(epoch *plugin.PeerInfo, wire []byte, ctxID bgpctx.ContextID, sent bool, endpoints *sessionTransport) {
	local := epoch.LocalAddress
	if endpoints != nil {
		local = endpoints.local
	}
	r.observeWire(epoch.Address, local, wire, sent, func() *plugin.PeerInfo {
		return wireObserverPeer(epoch, ctxID, endpoints)
	})
}

func wireObserverPeer(epoch *plugin.PeerInfo, ctxID bgpctx.ContextID, endpoints *sessionTransport) *plugin.PeerInfo {
	peer := plugin.PeerInfo{
		NetworkInstance: epoch.NetworkInstance,
		PeerOwner:       epoch.PeerOwner,
		ConnectionID:    epoch.ConnectionID,
		Address:         epoch.Address, AddressStr: epoch.AddressStr,
		LocalAddress: epoch.LocalAddress, LocalAddressStr: epoch.LocalAddressStr,
		LocalAS: epoch.LocalAS, PeerAS: epoch.PeerAS, RouterID: epoch.RouterID,
		IsIBGP:               epoch.IsIBGP,
		RSClient:             epoch.RSClient,
		RouteReflectorClient: epoch.RouteReflectorClient,
		MessageContextID:     ctxID,
	}
	if ctx := bgpctx.Registry.Get(ctxID); ctx != nil {
		peer.PeerAS = rpc.RemoteASOf(ctx.PeerASN())
	}
	if endpoints != nil {
		peer.LocalAS = endpoints.localAS.Load()
		peer.LocalAddress = endpoints.local
		peer.LocalAddressStr = endpoints.localString
		peer.LocalPort, peer.RemotePort = endpoints.localPort, endpoints.remotePort
	}
	return &peer
}

// observeWire is the only observer dispatch, independent of route delivery.
// Callers MUST provide one original complete message; observers MUST NOT retain
// its bytes or reenter session writes during this synchronous callback.
func (r *Reactor) observeWire(address, local netip.Addr, wire []byte, sent bool, peerSnapshot func() *plugin.PeerInfo) {
	if len(wire) < 19 {
		return
	}
	msgType := msgtype.MessageType(wire[18])
	body := wire[19:]
	if r.capture != nil {
		var code, subcode uint8
		if msgType == msgtype.TypeNOTIFICATION && len(body) >= 2 {
			code, subcode = body[0], body[1]
		}
		r.capture.Append(sent, address, msgType, len(body), code, subcode)
	}
	if capture := r.rawCapture.Load(); capture != nil {
		var direction uint8
		if sent {
			direction = 1
		}
		capture.Append(direction, address, local, msgType, body)
	}
	r.observersMu.RLock()
	observers := r.msgObservers
	r.observersMu.RUnlock()
	var peer *plugin.PeerInfo
	for _, observer := range observers {
		if interest, ok := observer.(registry.MessageCallbackInterest); ok {
			if !interest.WantsBGPMessage() {
				continue
			}
		}
		if peer == nil {
			peer = peerSnapshot()
		}
		observer.OnBGPMessage(peer, msgType, sent, wire)
	}
}
