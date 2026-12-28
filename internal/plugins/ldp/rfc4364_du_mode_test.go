// Design: docs/architecture/ldp/mpls-ldp.md -- RFC 4364 Section 4.3.2 Downstream Unsolicited LDP mode
// RFC: standards/rfc/short/rfc4364.md -- RFC4364-4.3.2-2 proof tests
// Related: register.go -- runSession automatic Downstream Unsolicited advertisement
// Related: session.go -- SendInit, handleInit, SendLabelMapping

package ldp

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

func newLocalBoundTestSession(t *testing.T, local net.Conn, fec netip.Prefix, label uint32) *Session {
	t.Helper()
	sess := rfcTestSession(local)
	sess.lib.nextLabel = label
	lb, err := sess.lib.EnsureLocal(fec)
	require.NoError(t, err)
	require.Equal(t, label, lb.Label)
	return sess
}

// VALIDATES: real runSession on non-LC-ATM/LC-FR links proposes Downstream Unsolicited (A=0), automatically transmits unsolicited Label Mappings once operational, and stores unsolicited peer Label Mappings with zero LabelRequest.
// PREVENTS: LDP proposing Downstream On Demand on standard links or failing to automatically advertise/accept unsolicited Label Mappings.
//
// RFC requirement: RFC4364-4.3.2-2 positive — real LDP runSession proposes Downstream Unsolicited (A=0), automatically transmits an unsolicited Label Mapping for pre-populated local bindings, and stores an unsolicited peer Label Mapping with zero LabelRequest.
func TestRFC4364NonATMInitProposesDownstreamUnsolicited(t *testing.T) {
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = remote.Close() }()

	localFEC := netip.MustParsePrefix("10.1.0.0/24")
	const localLabel uint32 = 100
	sess := newLocalBoundTestSession(t, local, localFEC, localLabel)

	fib := newLDPFIB(nil, slogutil.DiscardLogger())
	initBody, stop := runSessionWithFIBToOperational(t, sess, remote, fib, encodeInitPDU(ldpVersion, 30))
	defer stop()

	tlv, _, err := DecodeTLV(initBody)
	require.NoError(t, err)
	assert.Zero(t, tlv.Value[4]&initFlagOnDemand, "A bit must be clear for Downstream Unsolicited")

	msg, err := DecodeInit(7, initBody)
	require.NoError(t, err)
	assert.False(t, msg.OnDemand)

	// runSession automatically transmits an unsolicited LabelMapping for local bindings once operational.
	_, mapHdr, mapBody := readLDPPDU(t, remote)
	require.Equal(t, MsgTypeLabelMapping, mapHdr.Type)
	lm, err := decodeLabelMapping(mapHdr.MessageID, mapBody)
	require.NoError(t, err)
	assert.Equal(t, localFEC, lm.FEC.Prefix)
	assert.Equal(t, localLabel, lm.Label)

	// Feed an unsolicited peer LabelMapping and verify LIB stores it with zero LabelRequest.
	peerFEC := netip.MustParsePrefix("192.0.2.2/32")
	const peerLabel uint32 = 24002
	_, err = remote.Write(encodePeerLabelMappingPDU(peerFEC, peerLabel))
	require.NoError(t, err)
	expectSilence(t, remote, 100*time.Millisecond, "a LabelRequest or unexpected message was sent")

	var stored *LabelBinding
	require.Eventually(t, func() bool {
		var ok bool
		stored, ok = sess.lib.LookupRemote(peerFEC, testPeerKey)
		return ok
	}, ldpReadTimeout, 5*time.Millisecond)
	assert.Equal(t, peerLabel, stored.Label)
}

// VALIDATES: real runSession receiving a peer Downstream On Demand proposal (A=1) on a non-LC-ATM/LC-FR link sends KeepAlive (no rejection) and automatically transmits unsolicited Label Mappings.
// PREVENTS: rejecting or switching into Downstream On Demand when a peer proposes A=1 on a standard link.
//
// RFC requirement: RFC4364-4.3.2-2 negative — peer Downstream On Demand proposal (A=1) in real runSession draws KeepAlive with no Notification and automatically transmits unsolicited Label Mapping.
func TestRFC4364NonATMRejectsOnDemandShiftKeepsDownstreamUnsolicited(t *testing.T) {
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = remote.Close() }()

	localFEC := netip.MustParsePrefix("10.1.0.0/24")
	const localLabel uint32 = 100
	sess := newLocalBoundTestSession(t, local, localFEC, localLabel)

	peerInit := encodeInitPDURaw(initFlagOnDemand, 30, 4096)
	msg, err := DecodeInit(7, peerInit[ldpHeaderLen+ldpMsgHdrLen:])
	require.NoError(t, err)
	require.True(t, msg.OnDemand)

	fib := newLDPFIB(nil, slogutil.DiscardLogger())
	_, stop := runSessionWithFIBToOperational(t, sess, remote, fib, peerInit)
	defer stop()

	// runSession accepted the session with KeepAlive (no error Notification) and
	// automatically sends its unsolicited LabelMapping once operational.
	_, mapHdr, mapBody := readLDPPDU(t, remote)
	require.Equal(t, MsgTypeLabelMapping, mapHdr.Type)
	lm, err := decodeLabelMapping(mapHdr.MessageID, mapBody)
	require.NoError(t, err)
	assert.Equal(t, localFEC, lm.FEC.Prefix)
	assert.Equal(t, localLabel, lm.Label)

	expectSilence(t, remote, 100*time.Millisecond, "a Notification or LabelRequest was sent for a Downstream On Demand proposal")
}
