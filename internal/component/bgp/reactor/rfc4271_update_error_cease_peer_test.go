// Design: docs/architecture/wire/messages.md -- the NOTIFICATION that answers an UPDATE error
// RFC: standards/rfc/short/rfc4271.md -- Sections 6.3 and 6.7, UPDATE Message Error and Cease
// Related: rfc4271_fsm_teardown_peer_test.go -- startEstablishedNeighbor, the running Peer of these tests
// Related: rfc4271_session_core4271_test.go -- the same errors on a bare Session, for Section 6.3
// Related: session_validation.go -- rfc7606NLRISyntaxAction, which builds NOTIFICATION 3/10
// Related: ../message/rfc7606.go -- ValidateUpdateRFC7606Peer, which builds NOTIFICATION 3/2

package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// requireOneUpdateError sends one UPDATE to a running Peer in Established, and reads
// what the Peer writes until it closes the connection. It requires exactly one
// NOTIFICATION there: an UPDATE Message Error with subcode, and then data. The end of
// the connection is the fence, because no Cease can follow on it.
func requireOneUpdateError(t *testing.T, body []byte, subcode uint8, data []byte) {
	t.Helper()
	n := startEstablishedNeighbor(t)
	_, err := n.conn.Write(buildUpdateMsg(body))
	require.NoError(t, err)
	wire, closed := n.readUntil(t, 5*time.Second)
	require.True(t, closed, "the Peer closes the connection")

	var sent [][]byte
	for _, one := range splitWireMessages(t, wire) {
		if one[18] == byte(msgtype.TypeNOTIFICATION) {
			sent = append(sent, one[message.HeaderLen:])
		}
	}
	require.Len(t, sent, 1, "exactly one NOTIFICATION")
	require.Equal(t, append([]byte{byte(message.NotifyUpdateMessage), subcode}, data...), sent[0],
		"Error Code UPDATE Message Error, its subcode and its Data")
}

// TestRFC4271UpdateFieldSyntaxErrorDrawsNoCease sends a running Peer an UPDATE whose
// NLRI or Withdrawn Routes field cannot be parsed. RFC 7606 Section 3(j) keeps the
// session reset for that error.
//
// RFC 4271 Section 6.7: "However, the Cease NOTIFICATION message MUST NOT be used when
// a fatal error indicated by this section does exist."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: for a prefix length of 33, for an
// NLRI field that ends inside its prefix, and for a Withdrawn Routes field that does,
// the one NOTIFICATION before the connection closes is 3/10 with no Data.
// PREVENTS: a session that ends with Cease, which tells the neighbor that Ze chose to
// stop and hides the error the neighbor made.
//
// RFC requirement: RFC4271-6.7-1 negative -- an UPDATE with an IPv4 NLRI prefix length of 33, a truncated NLRI field or a truncated Withdrawn Routes field, on a running Peer in Established, is answered by exactly one NOTIFICATION before the connection closes, 3/10 (UPDATE Message Error, Invalid Network Field) with no Data, never Cease.
func TestRFC4271UpdateFieldSyntaxErrorDrawsNoCease(t *testing.T) {
	for name, field := range map[string]struct{ withdrawn, nlri []byte }{
		"NLRI prefix length 33":      {nil, []byte{33, 203, 0, 113, 1, 1}},
		"NLRI truncated":             {nil, []byte{24, 203, 0}},
		"Withdrawn Routes truncated": {[]byte{24, 203, 0}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			requireOneUpdateError(t, makeUpdateBody(field.withdrawn, firstASAttrs(4, 65001), field.nlri),
				message.NotifyUpdateInvalidNetwork, nil)
		})
	}
}

// TestRFC4271UnrecognizedWellKnownAttributeDrawsNoCease sends a running Peer an UPDATE
// with a valid route and an attribute of type code 250 whose Optional bit is clear. The
// attribute claims to be well-known, and Ze knows no such attribute.
//
// RFC 4271 Section 6.7: "However, the Cease NOTIFICATION message MUST NOT be used when
// a fatal error indicated by this section does exist."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the one NOTIFICATION before the
// connection closes is 3/2, and its Data is the whole attribute.
// PREVENTS: a session that ends with Cease, which tells the neighbor that Ze chose to
// stop and hides the error the neighbor made.
//
// RFC requirement: RFC4271-6.7-1 negative -- an UPDATE with an unrecognized well-known attribute, type code 250, on a running Peer in Established is answered by exactly one NOTIFICATION before the connection closes, 3/2 (UPDATE Message Error, Unrecognized Well-known Attribute) with the whole attribute as Data, never Cease.
func TestRFC4271UnrecognizedWellKnownAttributeDrawsNoCease(t *testing.T) {
	unrecognized := []byte{0x40, 250, 2, 0xab, 0xcd}
	attrs := append(firstASAttrs(4, 65001), unrecognized...)
	requireOneUpdateError(t, makeUpdateBody(nil, attrs, []byte{24, 203, 0, 113}),
		message.NotifyUpdateUnrecognizedAttr, unrecognized)
}
