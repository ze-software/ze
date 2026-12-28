// Design: docs/architecture/ldp/mpls-ldp.md -- LDP remote FEC-to-label binding publication via runSession
// RFC: standards/rfc/short/rfc4364.md -- RFC4364-4.3.2-1 LDP protocol binding emission proof tests
// Related: register.go -- runSession ReadLoop label mapping and withdrawal callbacks
// Related: fib.go -- applyRemoteBinding, withdrawRemoteBinding

package ldp

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const testPeerKey = "10.0.0.2:0"

func runSessionWithFIBToOperational(t *testing.T, sess *Session, remote net.Conn, fib *ldpFIB, peerInitPDU []byte) (initBody []byte, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go runSession(ctx, slogutil.DiscardLogger(), sess, sess.lib, testPeerKey,
		fib, sessionUpEvent(testAdjacency(), testPeerKey),
		func(bool) { close(done) })

	stopFn := func() {
		cancel()
		sess.Stop()
		select {
		case <-done:
		case <-time.After(ldpReadTimeout):
			t.Error("runSession did not exit")
		}
	}

	_, initHdr, body := readLDPPDU(t, remote)
	if initHdr.Type != MsgTypeInitialize {
		stopFn()
		t.Fatalf("first message = %#x, want Initialization (%#x)", initHdr.Type, MsgTypeInitialize)
	}
	if _, err := remote.Write(peerInitPDU); err != nil {
		stopFn()
		t.Fatalf("write peer Initialization: %v", err)
	}
	_, kaHdr, _ := readLDPPDU(t, remote)
	if kaHdr.Type != MsgTypeKeepAlive {
		stopFn()
		t.Fatalf("reply to peer Initialization = %#x, want KeepAlive (%#x)", kaHdr.Type, MsgTypeKeepAlive)
	}
	if _, err := remote.Write(encodeKeepAlivePDU()); err != nil {
		stopFn()
		t.Fatalf("write peer KeepAlive: %v", err)
	}
	awaitOperational(t, sess)
	return body, stopFn
}

func encodePeerLabelMappingPDU(fec netip.Prefix, label uint32) []byte {
	var buf [256]byte
	bodyLen := encodeLabelMapping(buf[ldpHeaderLen:], labelMappingMessage{
		MessageID: 11,
		FEC:       FECElement{Type: FECPrefix, Prefix: fec},
		Label:     label,
	})
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  uint16(bodyLen + 6),
		LSRID:      [4]byte{10, 0, 0, 2},
		LabelSpace: 0,
	})
	return buf[:ldpHeaderLen+bodyLen]
}

func encodePeerLabelWithdrawPDU(fec netip.Prefix, label uint32) []byte {
	var buf [256]byte
	bodyLen := EncodeLabelWithdraw(buf[ldpHeaderLen:], labelWithdrawMessage{
		MessageID: 12,
		FEC:       FECElement{Type: FECPrefix, Prefix: fec},
		Label:     label,
		HasLabel:  true,
	})
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  uint16(bodyLen + 6),
		LSRID:      [4]byte{10, 0, 0, 2},
		LabelSpace: 0,
	})
	return buf[:ldpHeaderLen+bodyLen]
}

func awaitBindingBatch(t *testing.T, ch <-chan *mplsfibevents.LabelBindingBatch) *mplsfibevents.LabelBindingBatch {
	t.Helper()
	select {
	case batch := <-ch:
		return batch
	case <-time.After(ldpReadTimeout):
		t.Fatal("timed out waiting for (mpls-fib, label-binding) emission")
		return nil
	}
}

// VALIDATES: real runSession receiving a peer LabelMapping publishes mplsfib.LabelBindingAdd on (mpls-fib, label-binding).
// PREVENTS: LDP protocol sessions failing to forward learned FEC-to-label bindings to sysrib for L3VPN transport stacking.
//
// RFC requirement: RFC4364-4.3.2-1 positive — real LDP runSession receiving a peer LabelMapping publishes mplsfib.LabelBindingAdd on (mpls-fib, label-binding).
func TestRFC4364LDPProtocolPublishesFECBinding(t *testing.T) {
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

	fec := netip.MustParsePrefix("192.0.2.2/32")
	const label uint32 = 24002
	_, err := remote.Write(encodePeerLabelMappingPDU(fec, label))
	require.NoError(t, err)

	batch := awaitBindingBatch(t, batches)
	require.Len(t, batch.Bindings, 1)
	b := batch.Bindings[0]
	assert.Equal(t, mplsfibevents.LabelBindingAdd, b.Action)
	assert.Equal(t, fec, b.FEC)
	assert.Equal(t, label, b.Label)
	assert.Equal(t, testPeerKey, b.PeerID)
}

// VALIDATES: real runSession receiving a peer LabelWithdraw publishes mplsfib.LabelBindingWithdraw on (mpls-fib, label-binding).
// PREVENTS: stale LDP FEC bindings remaining published after the peer withdraws its label mapping.
//
// RFC requirement: RFC4364-4.3.2-1 negative — real LDP runSession receiving a peer LabelWithdraw publishes mplsfib.LabelBindingWithdraw on (mpls-fib, label-binding).
func TestRFC4364LDPProtocolWithdrawsFECBinding(t *testing.T) {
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

	fec := netip.MustParsePrefix("192.0.2.2/32")
	const label uint32 = 24002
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
