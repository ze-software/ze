// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- IKE SA table
// RFC: standards/rfc/short/rfc7296.md -- IKE SA identified by SPI pair (Section 2.6)
package engine

import (
	"bytes"
	"sync"

	"github.com/ze-software/ze/internal/component/ike/wire"
)

// SATable is a concurrent-safe map of IKE SAs indexed by SPI pair.
type SATable struct {
	mu    sync.RWMutex
	bySPI map[string]*SA

	// virtualIP is the engine's virtual-IP lease registry and pool generation. It rides
	// on the table because the table is the one runtime object the engine creates once
	// and hands to every peer session; it is never replaced (virtual_ip.go).
	virtualIP *virtualIPState

	// innerSelectors is the engine's cross-peer registry of live tunnel Child SA
	// selectors (RFC 3948 Section 5.1, inner_selectors.go). It rides on the table for
	// the reason virtualIP does, and is never replaced.
	innerSelectors *innerSelectorRegistry
}

// NewSATable creates an empty SA table.
func NewSATable() *SATable {
	return &SATable{
		bySPI:          make(map[string]*SA),
		virtualIP:      newVirtualIPState(),
		innerSelectors: newInnerSelectorRegistry(),
	}
}

// Insert adds an SA to the table. Returns false if the SPI pair already exists.
func (t *SATable) Insert(sa *SA) bool {
	key := sPIPairKey(sa.InitiatorSPI, sa.ResponderSPI)
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, exists := t.bySPI[key]; exists {
		return false
	}
	t.bySPI[key] = sa
	return true
}

// Lookup returns the SA for the given SPI pair, or nil if not found.
func (t *SATable) Lookup(initiator, responder [8]byte) *SA {
	key := sPIPairKey(initiator, responder)
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.bySPI[key]
}

// opensIKESA reports whether data is a request to start an IKE SA: an IKE_SA_INIT request
// that names no responder SPI. RFC 7296 Section 3.1: the Exchange Type is header octet 18,
// and the flags are octet 19.
func opensIKESA(data []byte, responder [8]byte) bool {
	if len(data) < 20 {
		return false
	}
	if data[18] != wire.ExchangeIKESAInit {
		return false
	}
	if data[19]&wire.FlagResponse != 0 {
		return false
	}
	return responder == [8]byte{}
}

// lookupDatagram maps the datagram data, whose header names the SPI pair, to its IKE SA, or
// nil when it belongs to none. Both receive loops call it, through deliverDatagram. A
// request to start an IKE SA is found by its octets, and every other message by its SPIs.
func (t *SATable) lookupDatagram(initiator, responder [8]byte, data []byte) *SA {
	if opensIKESA(data, responder) {
		return t.lookupSAInitRequest(initiator, data)
	}
	return t.lookupInbound(initiator, responder)
}

// lookupSAInitRequest returns the SA that request opened, or nil when request is a new one.
//
// RFC 7296 Section 2.1: "It is not sufficient to use the initiator's SPI and/or IP address
// to differentiate between these three cases because two different peers behind a single NAT
// could choose the same initiator SPI. Instead, a robust responder will do the IKE SA lookup
// using the whole packet, its hash, or the Ni payload." So this compares the whole packet.
//
// An SA that Ze itself initiated keeps its SPI: a request that carries it is answered as that
// SA, which drops it. Ze's own IKE_SA_INIT, sent back to it, therefore opens no handshake.
//
// A responder SA's InitiatorSAInitMsg MUST be set before Insert publishes it, and not
// written again, because the two receive loops read it here under the table lock alone.
func (t *SATable) lookupSAInitRequest(initiator [8]byte, request []byte) *SA {
	t.mu.RLock()
	defer t.mu.RUnlock()
	var own *SA
	for _, sa := range t.bySPI {
		if sa.InitiatorSPI != initiator {
			continue
		}
		if sa.IsInitiator {
			own = sa
			continue
		}
		if bytes.Equal(sa.InitiatorSAInitMsg, request) {
			return sa
		}
	}
	return own
}

// lookupInbound maps an incoming IKE packet's header SPI pair to its IKE SA, or nil
// when the pair names no SA. lookupDatagram calls it. A zero SPI on either side of
// the pair is the only case that matches on one half: the packet's (an IKE_SA_INIT response
// that refuses, sent again after the SA learned its responder SPI) or the table's (a half-open
// SA meeting its IKE_SA_INIT response). An IKE_SA_INIT request never reaches it.
func (t *SATable) lookupInbound(initiator, responder [8]byte) *SA {
	// RFC 7296 Section 2.6: "The initial two eight-octet fields in the header, called
	// the "IKE SPIs", are used as a connection identifier at the beginning of IKE
	// packets."
	if sa := t.Lookup(initiator, responder); sa != nil {
		return sa
	}
	// RFC 7296 Section 2.6: "An SPI value of zero is special: it indicates that the
	// remote SPI value is not yet known by the sender."
	if responder == [8]byte{} {
		return t.lookupByInitiatorSPI(initiator)
	}
	return t.Lookup(initiator, [8]byte{})
}

// lookupByInitiatorSPI returns the first SA matching the initiator SPI.
// Used for IKE_SA_INIT responses where the responder SPI is not yet known.
func (t *SATable) lookupByInitiatorSPI(initiator [8]byte) *SA {
	t.mu.RLock()
	defer t.mu.RUnlock()
	for _, sa := range t.bySPI {
		if sa.InitiatorSPI == initiator {
			return sa
		}
	}
	return nil
}

// Remove deletes the SA from the table and returns it.
func (t *SATable) Remove(initiator, responder [8]byte) *SA {
	key := sPIPairKey(initiator, responder)
	t.mu.Lock()
	defer t.mu.Unlock()
	sa := t.bySPI[key]
	delete(t.bySPI, key)
	return sa
}

// removeByPeerExcept deletes every SA of one peer session but keep. A session that
// ends removes what it owns, whatever SPI pair its SA carries by then. The responder SPI arrives after the handshake starts, and an IKE
// rekey replaces the SA with a different one under a new pair.
//
// One session runs per peer name, because the engine keys its session map by that
// name. The entries of one name are the entries of one session.
//
// keep is the session's second slot, or nil. An `initiate` session (runInitiator) keeps
// a reauthentication the gateway started that is still in flight across a reconnect
// (RFC 7296 Section 2.8.3). A responder session can hold a second, parallel SA of the
// same name while it supersedes the first; a responder removes by SPI pair, and never
// calls this.
func (t *SATable) removeByPeerExcept(peerName string, keep *SA) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, sa := range t.bySPI {
		if sa == keep {
			continue
		}
		if sa.PeerName == peerName {
			delete(t.bySPI, key)
		}
	}
}

// UpdateKey re-indexes an SA after the responder SPI becomes known.
// Removes the old key (with zero responder SPI) and inserts with the full pair.
func (t *SATable) UpdateKey(oldResponder, newResponder [8]byte, sa *SA) {
	oldKey := sPIPairKey(sa.InitiatorSPI, oldResponder)
	newKey := sPIPairKey(sa.InitiatorSPI, newResponder)
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.bySPI, oldKey)
	t.bySPI[newKey] = sa
}

// All returns a snapshot of all SAs in the table.
func (t *SATable) All() []*SA {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]*SA, 0, len(t.bySPI))
	for _, sa := range t.bySPI {
		out = append(out, sa)
	}
	return out
}

// Len returns the number of SAs in the table.
func (t *SATable) Len() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.bySPI)
}
