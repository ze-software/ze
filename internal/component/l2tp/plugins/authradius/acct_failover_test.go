// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS accounting failover
// Related: acct.go -- sendAcctPacket, radiusAcct.setClient

package l2tpauthradius

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/radius"
)

func waitForAcctRecord(t *testing.T, capture *acctCapture, timeout time.Duration, desc string, match func(capturedAcct) bool) capturedAcct {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		capture.mu.Lock()
		for _, pkt := range capture.packets {
			if match(pkt) {
				capture.mu.Unlock()
				return pkt
			}
		}
		snapshot := append([]capturedAcct(nil), capture.packets...)
		capture.mu.Unlock()
		select {
		case <-capture.waitCh:
		case <-deadline.C:
			t.Fatalf("timed out after %v waiting for %s; received %+v", timeout, desc, snapshot)
		}
	}
}

// TestAccountingFailoverReachesSecondServerWithDefaultSettings confirms that
// with default RADIUS timeout/retries (3s x 3 exponential schedule) and a
// silent primary accounting server, the 10s acctRecordBound budgets enough time
// for Start, Interim-Update, and Stop to fail over to the second server, and
// remembers that the first server is down across subsequent records.
func TestAccountingFailoverReachesSecondServerWithDefaultSettings(t *testing.T) {
	silentConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	silentAddr := silentConn.LocalAddr().String()
	var silentHits atomic.Int32
	silentDone := make(chan struct{})
	go func() {
		defer close(silentDone)
		buf := make([]byte, radius.MaxPacketLen)
		for {
			if _, _, readErr := silentConn.ReadFromUDP(buf); readErr != nil {
				return
			}
			silentHits.Add(1)
		}
	}()
	t.Cleanup(func() {
		_ = silentConn.Close()
		<-silentDone
	})

	second, _ := newOrderedAccountingServer(t, 0)
	sharedKey := []byte("ordered-accounting-original")

	client, err := radius.NewClient(radius.ClientConfig{
		Servers: []radius.Server{
			{Address: silentAddr, SharedKey: sharedKey},
			{Address: second.address, SharedKey: sharedKey},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	acct := newRADIUSAcct()
	acct.setClient(client, "nas-failover", 100*time.Millisecond, silentAddr, "")
	t.Cleanup(acct.Stop)

	assigned := orderedAccountingAssignment(t, "failover-user")
	acct.onSessionIPAssigned(assigned)

	start := waitForAcctRecord(t, second.capture, acctRecordBound, "failover Start on second server", func(packet capturedAcct) bool {
		return packet.statusType == radius.AcctStatusStart
	})
	hitsAfterStart := silentHits.Load()
	interim := waitForAcctRecord(t, second.capture, 2*time.Second, "failover Interim-Update on second server", func(packet capturedAcct) bool {
		return packet.statusType == radius.AcctStatusInterimUpdate
	})
	acct.onSessionDown(orderedAccountingDown(assigned))
	stop := waitForAcctRecord(t, second.capture, 2*time.Second, "failover Stop on second server", func(packet capturedAcct) bool {
		return packet.statusType == radius.AcctStatusStop
	})
	acct.Stop()

	if hits := silentHits.Load(); hits != hitsAfterStart {
		t.Fatalf("silent primary received %d extra datagrams after Start failover (hitsAfterStart=%d)", hits-hitsAfterStart, hitsAfterStart)
	}
	if start.sessionID == "" || interim.sessionID != start.sessionID || stop.sessionID != start.sessionID {
		t.Fatalf("mismatched Acct-Session-Id across Start=%q Interim=%q Stop=%q",
			start.sessionID, interim.sessionID, stop.sessionID)
	}
}
