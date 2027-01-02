// Related: responder.go -- resendResponderSAInit rate limit

package engine

import (
	"bytes"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: resendResponderSAInit stops resending the cached IKE_SA_INIT response
// after cachedReplayBurst repeats are spent and counts the suppressed repeats.
// PREVENTS: an unauthenticated IKE_SA_INIT replay storm bypassing the per-SA
// cached replay rate limiter.
func TestResendResponderSAInitRateLimited(t *testing.T) {
	log := slogutil.DiscardLogger()
	peerTr, myTr := rtxPeerLink(t)
	iniPeer, respPeer := responderTestPeers(ipsec.AuthPreSharedSecret, "shared-secret")

	iniSA, err := newInitiatorSA("ze", iniPeer, testIKEGroup(), testESPGroup())
	if err != nil {
		t.Fatalf("newInitiatorSA: %v", err)
	}
	saInitReq := buildSAInitRequest(iniSA, testIKEGroup())

	respSA, err := newResponderSA("ze", respPeer, testIKEGroup(), testESPGroup(), iniSA.InitiatorSPI)
	if err != nil {
		t.Fatalf("newResponderSA: %v", err)
	}
	handleSAInitRequest(respSA, parseMsg(t, saInitReq), saInitReq, nil, nil, log)
	if respSA.State != StateSAInitReceived || len(respSA.ResponderSAInitMsg) == 0 {
		t.Fatalf("responder state = %v, response len = %d; want StateSAInitReceived with cached response",
			respSA.State, len(respSA.ResponderSAInitMsg))
	}

	remote := nttPeerAddr(t, peerTr)
	beforeSuppressed := errorNotifySuppressedCount("replay-rate-limited")
	attempts := cachedReplayBurst + 10
	for range attempts {
		resendResponderSAInit(respSA, saInitReq, myTr, remote, log)
	}

	if err := myTr.Send(rtxSentinel, remote); err != nil {
		t.Fatalf("send sentinel: %v", err)
	}
	sent := 0
	for {
		got := rtxRecv(t, peerTr)
		if got == nil {
			t.Fatal("the sentinel never arrived")
		}
		if bytes.Equal(got, rtxSentinel) {
			break
		}
		if !bytes.Equal(got, respSA.ResponderSAInitMsg) {
			t.Fatalf("unexpected datagram %x, want cached IKE_SA_INIT response", got)
		}
		sent++
	}
	if sent > cachedReplayBurst+1 {
		t.Errorf("resendResponderSAInit replayed %d times for a burst of %d", sent, cachedReplayBurst)
	}
	if sent == 0 {
		t.Error("resendResponderSAInit sent 0 replays, want up to cachedReplayBurst")
	}
	if got := errorNotifySuppressedCount("replay-rate-limited"); got <= beforeSuppressed {
		t.Errorf("replay-rate-limited counter stayed at %d after %d attempts", got, attempts)
	}
}
