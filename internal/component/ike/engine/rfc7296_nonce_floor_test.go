package engine

import (
	"encoding/binary"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// nfloorOctetsMin is RFC 7296 Section 2.10's 128-bit nonce floor, in octets.
const nfloorOctetsMin = 128 / 8

// nfloorNonceOctets returns the number of octets of nonce data in the Nonce payload of an
// unencrypted IKE message. It walks the generic payload headers itself (RFC 7296 Section
// 3.2: Next Payload, one flags octet, a two-octet Payload Length), because wire.Message
// refuses a message whose nonce is under the floor and would hide its length.
func nfloorNonceOctets(t *testing.T, where string, raw []byte) int {
	t.Helper()
	if len(raw) < wire.HeaderLen {
		t.Fatalf("%s: message of %d octets is shorter than the IKE header", where, len(raw))
	}
	next := raw[16]
	for off := wire.HeaderLen; next != 0; {
		if off+wire.GenericHeaderLen > len(raw) {
			t.Fatalf("%s: payload type %d starts past the end of the message", where, next)
		}
		octets := int(binary.BigEndian.Uint16(raw[off+2:]))
		if octets < wire.GenericHeaderLen {
			t.Fatalf("%s: payload type %d has length %d", where, next, octets)
		}
		if off+octets > len(raw) {
			t.Fatalf("%s: payload type %d of %d octets runs past the end of the message", where, next, octets)
		}
		if next == wire.PayloadTypeNonce {
			return octets - wire.GenericHeaderLen
		}
		next = raw[off]
		off += octets
	}
	t.Fatalf("%s: the message carries no Nonce payload", where)
	return 0
}

// VALIDATES: every nonce ze sends is at least 128 bits long.
// PREVENTS: a sender-side nonce shorter than the floor the wire codec refuses on receipt,
// which only a peer would notice.
//
// METHOD: the Ni and Nr of an IKE_SA_INIT exchange are measured in the octets of the two
// messages, before Ze's decoder reads them, because that decoder refuses a short nonce and
// the exchange would fail before anything measured it. The nonces ze emits in IKE_SA_INIT
// (initiator Ni and responder Nr), in a Child SA rekey and in an IKE SA rekey (the rekey
// nonces decrypted off the wire) are then each compared with 16 octets. The receive-side
// refusal of a 15-octet nonce is the wire package's TestNonceLengthBounds.
//
// RFC requirement: RFC7296-2.10-2 positive -- every nonce ze sends (IKE_SA_INIT Ni and Nr,
// Child SA rekey Ni and Nr, IKE SA rekey Ni and Nr) is at least 16 octets, 128 bits.
func TestRFC7296EmittedNoncesAreAtLeast128Bits(t *testing.T) {
	iniPeer, respPeer := responderTestPeers(ipsec.AuthPreSharedSecret, "nonce-floor-psk")
	ini, err := newInitiatorSA("ze", iniPeer, testIKEGroup(), testESPGroup())
	if err != nil {
		t.Fatalf("newInitiatorSA: %v", err)
	}
	request := buildSAInitRequest(ini, testIKEGroup())
	if got := nfloorNonceOctets(t, "IKE_SA_INIT request", request); got < nfloorOctetsMin {
		t.Fatalf("the Ni in the IKE_SA_INIT request is %d octets (%d bits), below the 128-bit floor", got, got*8)
	}
	resp, err := newResponderSA("ze", respPeer, testIKEGroup(), testESPGroup(), ini.InitiatorSPI)
	if err != nil {
		t.Fatalf("newResponderSA: %v", err)
	}
	handleSAInitRequest(resp, parseMsg(t, request), request, nil, nil, slogutil.DiscardLogger())
	if got := nfloorNonceOctets(t, "IKE_SA_INIT response", resp.LastSentMsg); got < nfloorOctetsMin {
		t.Fatalf("the Nr in the IKE_SA_INIT response is %d octets (%d bits), below the 128-bit floor", got, got*8)
	}

	nonces := nszEmittedNonces(t)
	if len(nonces) != 6 {
		t.Fatalf("collected %d emitted nonces, want 6", len(nonces))
	}
	for where, nonce := range nonces {
		if len(nonce) < nfloorOctetsMin {
			t.Errorf("%s is %d octets (%d bits), below the 128-bit floor",
				where, len(nonce), len(nonce)*8)
		}
	}
}
