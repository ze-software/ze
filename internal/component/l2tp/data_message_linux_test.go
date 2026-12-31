//go:build linux

package l2tp

import (
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
)

// dataDatagram wraps a PPP frame in the shortest L2TP data header.
func dataDatagram(tid, sid uint16, frame []byte) []byte {
	pkt := make([]byte, 6, 6+len(frame))
	binary.BigEndian.PutUint16(pkt, verL2TP)
	binary.BigEndian.PutUint16(pkt[2:], tid)
	binary.BigEndian.PutUint16(pkt[4:], sid)
	return append(pkt, frame...)
}

// VALIDATES: the first LCP Configure-Request of a LAC that starts PPP right
// after its ICCN reaches the PPP session, whether it arrives before or after
// the kernel setup finished. PREVENTS: a wait for the LAC's LCP restart timer
// on every connect.
func TestEarlyDataMessageReachesThePPPSession(t *testing.T) {
	_, r, stop := newUnstartedReactor(t)
	defer stop()
	driver := newFakePPPDriver()
	r.setPPPDriver(driver)
	peer := netip.MustParseAddrPort("10.0.0.7:1701")
	tunnel := mkTunnel(r, 100, 200, peer)
	session := addEstablishedSession(t, tunnel, 1001, 2001, true)
	fds := &pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7, session: session, ppp: &kernelPPPOwners{}}
	r.kernelWorker = &kernelWorker{
		sessions: map[sessionKey]*pppSessionFDs{{100, 1001}: fds},
		ops:      kernelOps{pppConfig: logicalPPPConfigForTest(fds)},
		eventCh:  make(chan any, 4), stop: make(chan struct{}),
	}
	r.newPPPSession = func(cfg pppkernel.SessionConfig) (ppp.FrameChannel, ppp.SessionHandle, error) {
		return dispatchProtocolSessionFixture(cfg, protocolFixtureIdentity("ppp7", 0x80000007))
	}
	receive := func(from netip.AddrPort, sid uint16, frame []byte) {
		r.handle(rxPacket{from: from, bytes: dataDatagram(100, sid, frame), release: func() {}})
	}
	request := []byte{0xFF, 0x03, 0xC0, 0x21, 1, 1, 0, 4}

	receive(peer, 1001, request)
	r.handleKernelSuccess(kernelSetupSucceeded{localTID: 100, localSID: 1001, session: session, owner: fds, fds: *fds})
	receive(peer, 1001, request)
	// Neither another host nor another session's frame may reach it.
	receive(netip.MustParseAddrPort("10.0.0.8:1701"), 1001, request)
	receive(peer, 1002, request)

	select {
	case start := <-driver.sessionsIn:
		require.NotNil(t, start.HandedFrames, "the PPP session must own the queue the reactor fills")
		require.Same(t, session.handedFrames, start.HandedFrames)
		require.Equal(t, 2, start.HandedFrames.Len())
	case <-time.After(2 * time.Second):
		t.Fatal("the reactor started no PPP session")
	}
}

// VALIDATES: a data message for a relayed or unconnected session is dropped.
func TestDataMessageWithoutLocalPPPIsDropped(t *testing.T) {
	_, r, stop := newUnstartedReactor(t)
	defer stop()
	peer := netip.MustParseAddrPort("10.0.0.7:1701")
	tunnel := mkTunnel(r, 100, 200, peer)
	relayed := addEstablishedSession(t, tunnel, 1001, 2001, false)
	relayed.relay = &relayCall{}
	waiting := addEstablishedSession(t, tunnel, 1002, 2002, true)
	waiting.state = L2TPSessionWaitConnect
	for _, sid := range []uint16{1001, 1002} {
		r.handle(rxPacket{from: peer, bytes: dataDatagram(100, sid, []byte{0xC0, 0x21, 1, 1, 0, 4}), release: func() {}})
	}
	require.Nil(t, relayed.handedFrames)
	require.Nil(t, waiting.handedFrames)
	relayed.relay = nil
}
