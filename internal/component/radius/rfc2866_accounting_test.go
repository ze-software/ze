// RFC 2866 (RADIUS Accounting) client-side wire requirements.
//
// VALIDATES: RFC 2866 Section 3 accounting authenticator formula
// (MD5 over Code+ID+Length+16 zero octets+Attributes+Secret) and the Section 4.1
// rule that a retransmission whose Acct-Delay-Time changed takes a new Identifier.
// PREVENTS: an accounting authenticator that ignores a covered field, and a
// retransmission that keeps the Identifier although its attributes changed.
//
// ze is a RADIUS accounting client (NAS): it sends Accounting-Request packets
// and never receives them as a server. The producers exercised here are:
//   - AccountingRequestAuth (packet.go) -- the computed accounting authenticator (RFC 2866 Section 3)
//   - Client.Exchange retry loop (client.go) -- the Identifier of a retransmission (RFC 2866 Section 4.1)

package radius

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // RFC 2866 Section 3 mandates MD5 for the accounting authenticator
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"
)

// startRecordingAcctServer starts a mock RADIUS accounting server that records
// the Identifier of every datagram it receives. When dropFirst is set it silently
// drops the first datagram to force the client to retransmit; every subsequent
// datagram is answered with a valid Accounting-Response.
func startRecordingAcctServer(t *testing.T, secret []byte, dropFirst bool) (addr string, ids func() []uint8) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var seen []uint8
	done := make(chan struct{})

	go func() {
		defer close(done)
		buf := make([]byte, MaxPacketLen)
		for {
			_, from, readErr := conn.ReadFromUDP(buf)
			if readErr != nil {
				return
			}
			mu.Lock()
			seen = append(seen, buf[1])
			count := len(seen)
			mu.Unlock()

			if dropFirst && count == 1 {
				continue // drop the first datagram to force a retransmit
			}

			var reqAuth [AuthenticatorLen]byte
			copy(reqAuth[:], buf[4:4+AuthenticatorLen])
			resp := make([]byte, HeaderLen)
			resp[0] = CodeAccountingResp
			resp[1] = buf[1]
			binary.BigEndian.PutUint16(resp[2:4], HeaderLen)
			auth := ResponseAuthenticator(CodeAccountingResp, buf[1], HeaderLen, reqAuth, nil, secret)
			copy(resp[4:4+AuthenticatorLen], auth[:])
			conn.WriteToUDP(resp, from) //nolint:errcheck // test mock best-effort
		}
	}()

	t.Cleanup(func() {
		conn.Close() //nolint:errcheck // test cleanup
		<-done
	})

	return conn.LocalAddr().String(), func() []uint8 {
		mu.Lock()
		defer mu.Unlock()
		out := make([]uint8, len(seen))
		copy(out, seen)
		return out
	}
}

// RFC requirement: RFC2866-3-2 positive -- the Accounting-Request authenticator equals
// MD5(Code + Identifier + Length + 16 zero octets + Attributes + Secret), and the 16 octets
// that carry the authenticator on the wire are treated as zero during the computation.
func TestRFC2866AccountingRequestAuthFormula(t *testing.T) {
	secret := []byte("acct-secret")
	pkt := &Packet{
		Code:       CodeAccountingReq,
		Identifier: 77,
		Attrs: []Attr{
			{Type: AttrUserName, Value: AttrString("alice")},
			{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStart)},
			{Type: AttrAcctSessionID, Value: AttrString("1-2-3")},
		},
	}

	buf := make([]byte, MaxPacketLen)
	n, err := pkt.EncodeTo(buf, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Put non-zero garbage where the authenticator lives on the wire to prove the
	// formula substitutes 16 zero octets rather than hashing the wire bytes.
	for i := 4; i < 4+AuthenticatorLen; i++ {
		buf[i] = 0xAB
	}

	got := AccountingRequestAuth(buf, n, secret)

	// Independent reference implementation of the RFC 2866 Section 3 formula.
	h := md5.New()                          //nolint:gosec // RFC 2866 Section 3 mandates MD5
	h.Write(buf[:4])                        // Code + Identifier + Length
	h.Write(make([]byte, AuthenticatorLen)) // 16 zero octets
	h.Write(buf[HeaderLen:n])               // Attributes
	h.Write(secret)                         // Shared secret
	var want [AuthenticatorLen]byte
	copy(want[:], h.Sum(nil))

	if got != want {
		t.Fatalf("accounting authenticator: got %x, want %x", got, want)
	}
}

// RFC requirement: RFC2866-3-2 negative -- the authenticator genuinely covers every field
// the formula names: changing the secret, an attribute byte, or the Code each yields a
// different authenticator, so a conformant server verifying the packet rejects a mismatch.
func TestRFC2866AccountingRequestAuthRejectsTampering(t *testing.T) {
	secret := []byte("acct-secret")
	pkt := &Packet{
		Code:       CodeAccountingReq,
		Identifier: 77,
		Attrs: []Attr{
			{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStop)},
			{Type: AttrAcctSessionID, Value: AttrString("1-2-3")},
		},
	}

	buf := make([]byte, MaxPacketLen)
	n, err := pkt.EncodeTo(buf, 0)
	if err != nil {
		t.Fatal(err)
	}
	base := AccountingRequestAuth(buf, n, secret)

	if AccountingRequestAuth(buf, n, []byte("other-secret")) == base {
		t.Error("authenticator did not depend on the shared secret")
	}

	tampered := make([]byte, n)
	copy(tampered, buf[:n])
	tampered[HeaderLen+2]++ // first byte of the first attribute value
	if AccountingRequestAuth(tampered, n, secret) == base {
		t.Error("authenticator did not depend on the attributes")
	}

	code := make([]byte, n)
	copy(code, buf[:n])
	code[0] = CodeAccessRequest
	if AccountingRequestAuth(code, n, secret) == base {
		t.Error("authenticator did not depend on the Code field")
	}
}

// RFC requirement: RFC2866-3-3 positive -- a retransmitted Accounting-Request that carries
// Acct-Delay-Time takes a NEW Identifier, because the delay value differs from the
// one in the first datagram. RFC 2866 Section 4.1: "if Acct-Delay-Time is included in the
// attributes of an Accounting-Request then the Acct-Delay-Time value will be updated when the
// packet is retransmitted, changing the content of the Attributes field and requiring a new
// Identifier and Request Authenticator." RFC 2865 Section 2.5 states the same rule for a
// retransmission: a changed attribute requires a new Identifier.
//
// The unchanged-attributes half of that rule is proven on the Access-Request path by
// TestAccessRequestRetransmitIsByteIdentical, and on the accounting path by
// TestRFC2866AccountingRetransmitWithoutDelayTimeKeepsIdentifier. Ze stamps
// Acct-Delay-Time on an Accounting-Request unless the operator held the attribute back
// with `l2tp auth radius attributes exclude acct-delay-time`. That configuration sets
// Packet.OmitAcctDelayTime, and the attributes then stay the same between attempts.
func TestRFC2866AccountingRetransmitTakesANewIdentifier(t *testing.T) {
	secret := []byte("acct-secret")
	srv := newDatagramCaptureServer(t, func(index int, req []byte) []byte {
		if index == 0 {
			return nil // drop the first datagram to force a retransmit
		}
		return acctResponse(req, secret)
	})

	// Acct-Delay-Time counts whole seconds, so a wait under one second would leave
	// it at 0 in both datagrams and the attributes would not change.
	client, err := NewClient(ClientConfig{
		Timeout: 1100 * time.Millisecond,
		Retries: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeSilent(client)

	pkt := &Packet{
		Code:       CodeAccountingReq,
		Identifier: client.NextID(),
		Attrs: []Attr{
			{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStart)},
		},
	}

	resp, err := client.Exchange(context.Background(), pkt, Server{Address: srv.addr, SharedKey: secret})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code != CodeAccountingResp {
		t.Fatalf("response code: got %d, want %d", resp.Code, CodeAccountingResp)
	}

	got, _ := srv.snapshot()
	if len(got) < 2 {
		t.Fatalf("expected at least 2 datagrams (original + retransmit), got %d", len(got))
	}
	if delay := acctDelayTime(t, got[0]); bytes.Equal(delay, acctDelayTime(t, got[1])) {
		t.Fatalf("both datagrams carry Acct-Delay-Time %x: the retransmission did not update it", delay)
	}
	seen := make(map[byte]int, len(got))
	for index, datagram := range got {
		id := datagram[1]
		if first, repeated := seen[id]; repeated {
			t.Fatalf("datagram %d reused Identifier %d from datagram %d: a retransmission that "+
				"updates Acct-Delay-Time changes the Attributes field, which RFC 2866 Section 4.1 "+
				"says requires a new Identifier", index, id, first)
		}
		seen[id] = index
	}
}

// RFC requirement: RFC2866-3-3 negative -- two distinct Accounting-Requests are assigned
// different Identifiers (NextID advances), so the retransmit invariant is a genuine property
// and not the trivial case of every packet sharing a single Identifier.
func TestRFC2866AccountingDistinctRequestsDifferIdentifier(t *testing.T) {
	secret := []byte("acct-secret")
	addr, ids := startRecordingAcctServer(t, secret, false)

	client, err := NewClient(ClientConfig{
		Servers: []Server{{Address: addr, SharedKey: secret}},
		Timeout: 500 * time.Millisecond,
		Retries: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeSilent(client)

	for i := range 2 {
		pkt := &Packet{
			Code: CodeAccountingReq,
			Attrs: []Attr{
				{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStart)},
			},
		}
		if _, err := client.SendToServers(context.Background(), pkt); err != nil {
			t.Fatalf("accounting exchange %d: %v", i, err)
		}
	}

	got := ids()
	if len(got) < 2 {
		t.Fatalf("expected 2 datagrams, got %d", len(got))
	}
	if got[0] == got[1] {
		t.Fatalf("two distinct Accounting-Requests reused Identifier %d", got[0])
	}
}
