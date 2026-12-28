// Design: docs/architecture/ldp/mpls-ldp.md -- LDP Downstream Unsolicited IPv4 PE binding emission for VPNv6 tunneling
// RFC: standards/rfc/short/rfc4659.md -- RFC4659-4-7 LDP protocol LSP binding proof tests
// Related: register.go -- runSession ReadLoop label mapping and withdrawal callbacks
// Related: fib.go -- applyRemoteBinding, withdrawRemoteBinding

package ldp

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: real runSession establishes a Downstream Unsolicited LDP session, receives a peer LabelMapping for an IPv4 PE loopback, and publishes mplsfib.LabelBindingAdd.
// PREVENTS: LDP failing to emit IPv4 PE LSP bindings needed to tunnel IPv6 VPN traffic over an IPv4 LDP core.
//
// RFC requirement: RFC4659-4-7 positive — real LDP runSession establishes a Downstream Unsolicited session, receives a peer LabelMapping for an IPv4 PE loopback, and publishes mplsfib.LabelBindingAdd.
func TestRFC4659LDPProtocolEstablishesIPv4PEBindingForVPNv6(t *testing.T) {
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = remote.Close() }()

	batches := make(chan *mplsfibevents.LabelBindingBatch, 4)
	fib := newLDPFIBWithBindingEmitter(nil, slogutil.DiscardLogger(), func(batch *mplsfibevents.LabelBindingBatch) error {
		batches <- batch
		return nil
	})
	sess := rfcTestSession(local)
	initBody, stop := runSessionWithFIBToOperational(t, sess, remote, fib, encodeInitPDU(ldpVersion, 30))
	defer stop()

	tlv, _, err := DecodeTLV(initBody)
	require.NoError(t, err)
	assert.Zero(t, tlv.Value[4]&initFlagOnDemand, "session must propose Downstream Unsolicited (A=0)")

	fec := netip.MustParsePrefix("192.0.2.66/32")
	const label uint32 = 24066
	_, err = remote.Write(encodePeerLabelMappingPDU(fec, label))
	require.NoError(t, err)

	batch := awaitBindingBatch(t, batches)
	require.Len(t, batch.Bindings, 1)
	b := batch.Bindings[0]
	assert.Equal(t, mplsfibevents.LabelBindingAdd, b.Action)
	assert.Equal(t, fec, b.FEC)
	assert.Equal(t, label, b.Label)
	assert.Equal(t, testPeerKey, b.PeerID)
}

// VALIDATES: real runSession receiving a peer LabelWithdraw for an IPv4 PE loopback publishes mplsfib.LabelBindingWithdraw.
// PREVENTS: stale IPv4 PE LDP tunnel bindings persisting for VPNv6 routes after peer withdrawal.
//
// RFC requirement: RFC4659-4-7 negative — real LDP runSession receiving a peer LabelWithdraw for an IPv4 PE loopback publishes mplsfib.LabelBindingWithdraw.
func TestRFC4659LDPProtocolWithdrawsIPv4PEBindingForVPNv6(t *testing.T) {
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = remote.Close() }()

	batches := make(chan *mplsfibevents.LabelBindingBatch, 4)
	fib := newLDPFIBWithBindingEmitter(nil, slogutil.DiscardLogger(), func(batch *mplsfibevents.LabelBindingBatch) error {
		batches <- batch
		return nil
	})
	sess := rfcTestSession(local)
	_, stop := runSessionWithFIBToOperational(t, sess, remote, fib, encodeInitPDU(ldpVersion, 30))
	defer stop()

	fec := netip.MustParsePrefix("192.0.2.66/32")
	const label uint32 = 24066
	_, err := remote.Write(encodePeerLabelMappingPDU(fec, label))
	require.NoError(t, err)
	addBatch := awaitBindingBatch(t, batches)
	require.Len(t, addBatch.Bindings, 1)
	require.Equal(t, mplsfibevents.LabelBindingAdd, addBatch.Bindings[0].Action)

	_, err = remote.Write(encodePeerLabelWithdrawPDU(fec, label))
	require.NoError(t, err)
	wdBatch := awaitBindingBatch(t, batches)
	require.Len(t, wdBatch.Bindings, 1)
	b := wdBatch.Bindings[0]
	assert.Equal(t, mplsfibevents.LabelBindingWithdraw, b.Action)
	assert.Equal(t, fec, b.FEC)
	assert.Equal(t, testPeerKey, b.PeerID)
}
