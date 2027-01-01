package engine

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// burstCopies is the number of IKE_SA_INIT copies that reached the peer together in the
// fault these tests repeat: the first request and three retransmissions, held back by a
// link that was not up yet.
const burstCopies = 4

// burstDeliver gives one answer to the SA its header SPI pair names, as the receive loop
// does. An answer that finds no SA fails the test: the session would have lost it.
func burstDeliver(t *testing.T, table *SATable, raw []byte) {
	t.Helper()
	var iSPI, rSPI [8]byte
	copy(iSPI[:], raw[0:8])
	copy(rSPI[:], raw[8:16])
	sa := table.lookupInbound(iSPI, rSPI)
	if sa == nil {
		t.Fatalf("no SA for the answer ispi %s rspi %s; the initiator dropped or re-indexed it",
			SPIHex(iSPI), SPIHex(rSPI))
	}
	handleInbound(sa, transport.Packet{
		Data:       raw,
		RemoteAddr: &net.UDPAddr{IP: net.ParseIP("10.0.0.2"), Port: 500},
	}, table, nil, slogutil.DiscardLogger())
}

// burstAnswer delivers burstCopies equal notify answers and checks that they drew one
// retry: one request built, one unit of the retry budget spent, one retry counted, and
// the retransmission of that request left where the first answer put it.
func burstAnswer(t *testing.T, sa *SA, table *SATable, cause retryCause, answer []byte) {
	t.Helper()
	first := append([]byte(nil), sa.LastSentMsg...)
	counted := saInitRetryCount("ze", cause)

	burstDeliver(t, table, answer)
	if sa.State != StateSAInitSent {
		t.Fatalf("state = %v after the first answer, want sa-init-sent", sa.State)
	}
	retry := append([]byte(nil), sa.LastSentMsg...)
	if bytes.Equal(retry, first) {
		t.Fatal("the first answer drew no retry")
	}
	// A time no handler would compute, so a restarted schedule shows.
	due := time.Now().Add(time.Hour)
	sa.RetransmitTime = due
	sa.RetransmitCount = 2

	for i := 2; i <= burstCopies; i++ {
		burstDeliver(t, table, answer)
		if sa.State != StateSAInitSent {
			t.Fatalf("state = %v after copy %d of the same answer, want sa-init-sent", sa.State, i)
		}
		if !bytes.Equal(sa.LastSentMsg, retry) {
			t.Fatalf("copy %d of the same answer built another request", i)
		}
	}
	if sa.SAInitRetries != 1 {
		t.Errorf("SAInitRetries = %d after %d equal answers, want 1", sa.SAInitRetries, burstCopies)
	}
	if got := saInitRetryCount("ze", cause) - counted; got != 1 {
		t.Errorf("%d retries counted for %d equal answers, want 1", got, burstCopies)
	}
	if !sa.RetransmitTime.Equal(due) {
		t.Error("a repeated answer moved the retransmission of the outstanding request")
	}
	if sa.RetransmitCount != 2 {
		t.Errorf("RetransmitCount = %d, want 2; a repeated answer restarted the schedule", sa.RetransmitCount)
	}
}

// burstAccept lets a real responder accept the outstanding request and checks that the
// initiator takes that acceptance and goes on to IKE_AUTH.
func burstAccept(t *testing.T, sa *SA, table *SATable, group ipsec.IKEGroup) {
	t.Helper()
	_, respPeer := responderTestPeers(ipsec.AuthPreSharedSecret, "k")
	resp, err := newResponderSA("ze", respPeer, group, testESPGroup(), sa.InitiatorSPI)
	if err != nil {
		t.Fatalf("newResponderSA: %v", err)
	}
	request := append([]byte(nil), sa.LastSentMsg...)
	handleSAInitRequest(resp, parseMsg(t, request), request, nil, nil, slogutil.DiscardLogger())
	if resp.State != StateSAInitReceived {
		t.Fatalf("the responder refused the retried request: state = %v", resp.State)
	}
	burstDeliver(t, table, resp.LastSentMsg)
	if sa.State != StateAuthSent {
		t.Fatalf("state = %v after the responder accepted the retry, want auth-sent", sa.State)
	}
}

// burstResponderSPIs are the two forms of a notify answer. RFC 7296 Section 2.6 says the
// responder SPI of such an answer is zero, and that the initiator "should not reject the
// response for only that reason" when it is not.
var burstResponderSPIs = []struct {
	name string
	spi  [8]byte
}{
	{"zero responder SPI", [8]byte{}},
	{"non-zero responder SPI", [8]byte{9, 9, 9, 9, 9, 9, 9, 9}},
}

// VALIDATES: four equal COOKIE answers to four copies of one IKE_SA_INIT draw one retry,
// and the answer to that retry is accepted.
// PREVENTS: an initiator whose link comes up late spending its whole retry budget within
// a millisecond, ending the session, and then having no SA for the responder's acceptance.
// RFC requirement: RFC7296-2.6-4 negative -- a COOKIE that the outstanding request already
// carries draws no further retry and ends nothing: the SA stays in sa-init-sent, found
// under its zero responder SPI, with one retry spent.
func TestBurstOfEqualCookiesDrawsOneRetry(t *testing.T) {
	for _, tc := range burstResponderSPIs {
		t.Run(tc.name, func(t *testing.T) {
			sa, table := kegInitiator(t, kegIKEGroup())
			cookie := []byte{0xc0, 0x0c, 0x1e}
			burstAnswer(t, sa, table, retryCookie, ckeCookieResponse(sa.InitiatorSPI, tc.spi, cookie))

			notify, ok := parseMsg(t, sa.LastSentMsg).Payloads[0].Payload.(*wire.PayloadNotify)
			if !ok || notify.NotifyMsgType != wire.NotifyCookie || !bytes.Equal(notify.NotificationData, cookie) {
				t.Fatal("the outstanding request does not carry the cookie as its first payload")
			}
			burstAccept(t, sa, table, testIKEGroup())
		})
	}
}

// VALIDATES: four equal INVALID_KE_PAYLOAD answers to four copies of one IKE_SA_INIT draw
// one retry, with one new key, and the answer to that retry is accepted.
// PREVENTS: the same burst as above, and a key exchange rebuilt per copy. Each rebuild
// replaces the private half of the key the responder is answering, so its acceptance of
// an earlier retry could no longer be used.
// RFC requirement: RFC7296-1.2-5 negative -- an INVALID_KE_PAYLOAD that names the group of
// the outstanding request draws no further retry: the key, the request and the retry count
// stay as the first answer left them.
func TestBurstOfEqualInvalidKEDrawsOneRetry(t *testing.T) {
	for _, tc := range burstResponderSPIs {
		t.Run(tc.name, func(t *testing.T) {
			sa, table := kegInitiator(t, kegIKEGroup())
			burstAnswer(t, sa, table, retryInvalidKE,
				kegNotifyResponse(sa.InitiatorSPI, tc.spi, wire.NotifyInvalidKEPayload, []byte{0x00, 19}))

			if sa.LocalDH.GroupID != 19 {
				t.Fatalf("the outstanding request uses group %d, want 19", sa.LocalDH.GroupID)
			}
			burstAccept(t, sa, table, kegResponderGroup())
		})
	}
}

// VALIDATES: a peer that answers every request with a different cookie is given
// maxSAInitRetries retries, and the next challenge ends the exchange.
// PREVENTS: the tolerance for repeated answers becoming a tolerance for every answer. RFC
// 7296 Section 2.6 says "The initiator should limit the number of cookie exchanges it
// tries before giving up", because an attacker can forge them.
func TestDifferentCookiesStillEndAtTheBudget(t *testing.T) {
	sa, table := kegInitiator(t, kegIKEGroup())
	for i := 1; i <= maxSAInitRetries; i++ {
		burstDeliver(t, table, ckeCookieResponse(sa.InitiatorSPI, [8]byte{}, []byte{0xc0, byte(i)}))
		if sa.State != StateSAInitSent {
			t.Fatalf("state = %v after challenge %d of %d, want sa-init-sent", sa.State, i, maxSAInitRetries)
		}
		if sa.SAInitRetries != i {
			t.Fatalf("SAInitRetries = %d after %d different cookies, want %d", sa.SAInitRetries, i, i)
		}
	}
	last := append([]byte(nil), sa.LastSentMsg...)
	burstDeliver(t, table, ckeCookieResponse(sa.InitiatorSPI, [8]byte{}, []byte{0xc0, 0xff}))
	if sa.State != StateDead {
		t.Errorf("state = %v after %d different cookies, want dead", sa.State, maxSAInitRetries+1)
	}
	if !bytes.Equal(sa.LastSentMsg, last) {
		t.Error("a request was built past the retry budget")
	}
}

// VALIDATES: after a cookie and a corrected group, more repeats of both answers than the
// retry budget holds leave the SA, the outstanding request and its retransmission as they
// are. A new cookie after them is answered, in the corrected group, and the one after that
// ends the exchange.
// PREVENTS: a flood of repeats that ends the exchange, or that keeps it alive for ever by
// moving its retransmission, and a tolerance for repeats that swallows a new challenge.
func TestRepeatsAfterACorrectedGroupChangeNothing(t *testing.T) {
	sa, table := kegInitiator(t, kegIKEGroup())
	cookie := ckeCookieResponse(sa.InitiatorSPI, [8]byte{}, []byte{0xc0, 0x0c})
	group := kegNotifyResponse(sa.InitiatorSPI, [8]byte{}, wire.NotifyInvalidKEPayload, []byte{0x00, 19})
	burstDeliver(t, table, cookie)
	burstDeliver(t, table, group)
	if sa.State != StateSAInitSent || sa.SAInitRetries != 2 {
		t.Fatalf("setup: state = %v after %d retries, want sa-init-sent after 2", sa.State, sa.SAInitRetries)
	}
	outstanding := append([]byte(nil), sa.LastSentMsg...)
	due := time.Now().Add(time.Hour)
	sa.RetransmitTime = due
	sa.RetransmitCount = 2

	for i := range 4 * maxSAInitRetries {
		burstDeliver(t, table, cookie)
		burstDeliver(t, table, group)
		if sa.State != StateSAInitSent {
			t.Fatalf("state = %v after %d repeats of both answers, want sa-init-sent", sa.State, i+1)
		}
	}
	if !bytes.Equal(sa.LastSentMsg, outstanding) {
		t.Error("a repeat built another request")
	}
	if sa.SAInitRetries != 2 || sa.RetransmitCount != 2 || !sa.RetransmitTime.Equal(due) {
		t.Errorf("repeats changed the schedule: %d retries, %d retransmissions, due moved %t",
			sa.SAInitRetries, sa.RetransmitCount, !sa.RetransmitTime.Equal(due))
	}

	fresh := []byte{0xc0, 0x03}
	burstDeliver(t, table, ckeCookieResponse(sa.InitiatorSPI, [8]byte{}, fresh))
	notify, ok := parseMsg(t, sa.LastSentMsg).Payloads[0].Payload.(*wire.PayloadNotify)
	if !ok || notify.NotifyMsgType != wire.NotifyCookie || !bytes.Equal(notify.NotificationData, fresh) {
		t.Error("the request after a new cookie does not carry it as its first payload")
	}
	if ke := kegPayload[*wire.PayloadKE](t, sa.LastSentMsg); ke == nil || ke.DHGroup != 19 {
		t.Error("the request after a new cookie lost the corrected group")
	}
	burstDeliver(t, table, ckeCookieResponse(sa.InitiatorSPI, [8]byte{}, []byte{0xc0, 0x04}))
	if sa.State != StateDead {
		t.Errorf("state = %v after the budget was spent, want dead", sa.State)
	}
}

// VALIDATES: the responder's own cookie is answered again after a forged one displaced it.
// PREVENTS: comparing a challenge with every cookie of the cycle rather than with the one
// the outstanding request carries. RFC 7296 Section 2.6 describes the exchange: a forged
// cookie costs "one packet from the initiator to the responder (which will reject those
// cookies), and one response from responder to initiator that includes the correct
// cookie". An initiator that ignored the correct cookie because it had used it before
// would keep sending the forged one, so a single forged packet would stop it.
func TestGenuineCookieIsAnsweredAfterAForgedOne(t *testing.T) {
	sa, table := kegInitiator(t, kegIKEGroup())
	genuine := ckeCookieResponse(sa.InitiatorSPI, [8]byte{}, []byte{0x01, 0x02, 0x03})
	burstDeliver(t, table, genuine)
	wanted := append([]byte(nil), sa.LastSentMsg...)

	burstDeliver(t, table, ckeCookieResponse(sa.InitiatorSPI, [8]byte{}, []byte{0xba, 0xad}))
	if bytes.Equal(sa.LastSentMsg, wanted) {
		t.Fatal("setup: the forged cookie did not displace the genuine one")
	}
	burstDeliver(t, table, genuine)

	if sa.State != StateSAInitSent {
		t.Fatalf("state = %v, want sa-init-sent", sa.State)
	}
	if !bytes.Equal(sa.LastSentMsg, wanted) {
		t.Error("the outstanding request does not carry the genuine cookie again")
	}
}
