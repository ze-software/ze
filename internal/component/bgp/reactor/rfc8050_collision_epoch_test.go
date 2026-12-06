// Design: docs/architecture/mrt.md — winning connection OPEN fidelity and epoch isolation.
package reactor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/mrt"
	mrtplugin "github.com/ze-software/ze/internal/plugins/mrt"
)

// TestMRTWinningCollisionPreservesOPEN follows a live Peer's collision handoff,
// not acceptWithOpen in isolation. Two TCP connections send different actual
// capabilities. The winner must establish, retain its noncanonical OPEN bytes,
// and supply its actual OPEN context for mixed-family and isolated-family UPDATEs.
// BGP4MP has no TCP ports: the complete overlapping stream must report its
// ambiguous context. The live test knows the selected TCP connection and uses
// only its captured OPENs for a separate, explicit known-connection decode.
// MUTATION: observeReceivedWire using sendCtxID instead of recvCtxID flips every
// isolated inbound subtype; observedBGPWriter.observe using the receive context
// flips every isolated outbound subtype. Mixed-family OR alone cannot detect this.
// RFC requirement: RFC8050-x-1 positive -- a live collision-winning session records unchanged mixed withdrawals and isolated classic/MP announcements and withdrawals; ADD-PATH families use received subtype 9 or LOCAL subtype 11.
// RFC requirement: RFC8050-x-1 negative -- isolated ordinary-family announcements and withdrawals use received subtype 4 or LOCAL subtype 7 despite ADD-PATH negotiation for the other family and opposite direction.
// RFC requirement: RFC8050-x-4 positive -- the live collision winner retains its original directional OPENs and the same TCP connection; its mixed withdrawals decode to the exact classic and MP prefixes and Path Identifiers in both directions.
func TestMRTWinningCollisionPreservesOPEN(t *testing.T) {
	testMRTWinningCollision(t, "", true)
}

// TestMRTHeldConnectionCollisionPreservesOPEN uses an OPEN-less DelayOpen
// incumbent. Its silent retirement cannot invalidate the winning socket's two
// actual OPENs, so ReadFile must recover the mixed UPDATE context automatically.
// The same live socket, exact wire frames, subtypes, prefixes and IDs are checked.
func TestMRTHeldConnectionCollisionPreservesOPEN(t *testing.T) {
	testMRTWinningCollision(t, "", false)
}

// TestMRTCollisionWinnerReservation forces third arrivals both while the fresh
// session is published and after it has taken the winner but cannot process
// the retained remote OPEN on the socket the candidate already owns.
// Existing Peer callbacks and the actual Session mutex provide the barriers;
// every subtest then completes the same socket and exact MRT assertions.
// RFC requirement: RFC8050-x-4 positive -- competing arrivals at both collision-handoff barriers leave the selected socket's original OPEN evidence intact, and its recorded mixed withdrawals retain the exact directional prefixes and Path Identifiers.
func TestMRTCollisionWinnerReservation(t *testing.T) {
	for _, phase := range []string{"published", "taken"} {
		t.Run(phase, func(t *testing.T) {
			testMRTWinningCollision(t, phase, true)
		})
	}
}

func testMRTWinningCollision(t *testing.T, handoffPhase string, overlap bool) {
	settings := NewPeerSettings(netip.MustParseAddr("127.0.0.1"), 65000, 65001, 0x0a000002)
	// The peer is EBGP and the scenario records UPDATEs it sends and receives,
	// so it states the accepting policies RFC 8212 Section 3 requires.
	acceptingPolicies(t, settings)
	settings.LocalAddress = netip.MustParseAddr("127.0.0.1")
	settings.Connection = ConnectionPassive
	if !overlap {
		settings.DelayOpen = time.Minute
	}
	settings.Capabilities = []capability.Capability{
		&capability.Multiprotocol{AFI: 1, SAFI: 1},
		&capability.Multiprotocol{AFI: 2, SAFI: 1},
		&capability.AddPath{Families: []capability.AddPathFamily{
			{AFI: 1, SAFI: 1, Mode: capability.AddPathSend},
			{AFI: 2, SAFI: 1, Mode: capability.AddPathReceive},
		}},
	}
	path := filepath.Join(t.TempDir(), "winning-collision.mrt")
	recorder := mrtplugin.New(mrtplugin.Config{AllPath: path}, nil)
	recorder.Start(nil)
	stopRecorder := sync.OnceFunc(recorder.Stop)
	t.Cleanup(stopRecorder)
	r := New(&Config{})
	r.addMessageObserver(recorder)
	// Register through the real reactor path: it owns the semantic callback
	// and peer lookup used by the UPDATE-receipt counter below.
	if err := r.AddPeer(settings); err != nil {
		t.Fatal(err)
	}
	r.mu.RLock()
	peer := r.peers[settings.PeerKey()]
	r.mu.RUnlock()
	var staged chan *Session
	var resume chan struct{}
	if handoffPhase != "" {
		staged = make(chan *Session, 1)
		resume = make(chan struct{})
		var active atomic.Int32
		peer.SetCallback(func(_, to PeerState) {
			if to != PeerStatePassive {
				return
			}
			if active.Add(1) != 2 {
				return
			}
			fresh := peer.currentSession()
			if handoffPhase == "taken" {
				// The candidate already owns its FSM and socket. runOnce can
				// take the slot, but processing its retained OPEN must wait.
				fresh.mu.Lock()
				go func() {
					<-resume
					fresh.mu.Unlock()
				}()
				staged <- fresh
				return
			}
			staged <- fresh
			<-resume
		})
	}
	peer.StartWithContext(t.Context())
	stopPeer := sync.OnceFunc(func() {
		peer.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := peer.Wait(ctx); err != nil {
			t.Errorf("stop live peer: %v", err)
		}
	})
	t.Cleanup(stopPeer)
	releaseHandoff := sync.OnceFunc(func() {
		if resume != nil {
			close(resume)
		}
	})
	t.Cleanup(releaseHandoff)
	mrtCollisionWait(t, func() bool { return peer.SessionState() == fsm.StateActive }, "passive session ready")

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Errorf("close listener: %v", err)
		}
	})
	dial := func() (net.Conn, net.Conn) {
		t.Helper()
		client, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := client.Close(); err != nil {
				t.Errorf("close client: %v", err)
			}
		})
		server, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// Collision resolution or peer shutdown may close this socket first.
			if err := server.Close(); err != nil {
				if !errors.Is(err, net.ErrClosed) {
					t.Errorf("close server: %v", err)
				}
			}
		})
		if err := client.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		return client, server
	}
	connect := func() net.Conn {
		t.Helper()
		client, server := dial()
		r.acceptOrReject(server, peer, nil)
		return client
	}
	write := func(conn net.Conn, wire []byte) {
		t.Helper()
		n, err := conn.Write(wire)
		if err != nil {
			t.Fatal(err)
		}
		if n != len(wire) {
			t.Fatalf("short TCP write: %d/%d", n, len(wire))
		}
	}
	existing := connect()
	var oldLocal, oldRemote []byte
	if overlap {
		oldLocal = readMRTTestPacket(t, existing)
		if oldLocal[18] != 1 {
			t.Fatalf("initial reply is not OPEN: %x", oldLocal)
		}
		oldRemote = mrtCollisionOPEN(2, 1)
		write(existing, oldRemote)
		if packet := readMRTTestPacket(t, existing); packet[18] != 4 {
			t.Fatalf("initial OPEN was not accepted: %x", packet)
		}
		mrtCollisionWait(t, func() bool { return peer.SessionState() == fsm.StateOpenConfirm }, "original OpenConfirm")
	} else {
		mrtCollisionWait(t, func() bool { return peer.currentSession().holdsOpen() }, "OPEN-less original DelayOpen")
		delayOpenNoBytes(t, existing)
		if err := existing.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	winner := connect()
	winningRemote := mrtCollisionOPEN(1, 2)
	var winningLocal, oldCease []byte
	if overlap {
		winningLocal = readMRTTestPacket(t, winner)
		write(winner, winningRemote)
		oldCease = readMRTTestPacket(t, existing)
		if oldCease[18] != 3 || !bytes.Equal(oldCease[19:], []byte{6, 7}) {
			t.Fatalf("losing connection did not receive collision Cease: %x", oldCease)
		}
	} else {
		write(winner, winningRemote)
		winningLocal = readMRTTestPacket(t, winner)
		var octet [1]byte
		if n, err := existing.Read(octet[:]); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("OPEN-less loser was not closed silently: bytes=%d error=%v", n, err)
		}
	}
	if winningLocal[18] != 1 {
		t.Fatalf("winning connection did not receive OPEN: %x", winningLocal)
	}
	if handoffPhase != "" {
		select {
		case fresh := <-staged:
			if peer.currentSession() != fresh {
				t.Fatal("handoff barrier did not retain the actual published session")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("replacement session did not reach the handoff barrier")
		}
		if handoffPhase == "taken" {
			mrtCollisionWait(t, func() bool {
				peer.mu.RLock()
				empty := inboundConn(peer.inbound) == nil
				peer.mu.RUnlock()
				return empty && peer.SessionState() == fsm.StateOpenSent
			}, "winner taken before retained OPEN processing")
		}
		third, server := dial()
		accepted := make(chan struct{})
		go func() {
			r.acceptOrReject(server, peer, nil)
			close(accepted)
		}()
		select {
		case <-accepted:
		case <-time.After(5 * time.Second):
			t.Fatal("third arrival entered the reserved Session accept path")
		}
		var octet [1]byte
		n, err := third.Read(octet[:])
		if n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("third arrival was not refused before OPEN: read=%d error=%v byte=%x", n, err, octet)
		}
		releaseHandoff()
	}
	// This must be the same surviving TCP connection, not a retry. A lost
	// handoff fails here (EOF/timeout) instead of being hidden by a new dial.
	if packet := readMRTTestPacket(t, winner); packet[18] != 4 {
		t.Fatalf("winning OPEN was not accepted: %x", packet)
	}
	keepalive := buildUpdateMsg(nil)
	keepalive[18] = 4
	write(winner, keepalive)
	mrtCollisionWait(t, func() bool { return peer.State() == PeerStateEstablished }, "winning Established")
	// Wait for the session's initial-sync End-of-RIB markers (IPv4 and IPv6) to
	// leave the wire before SendRawMessage writes directly to the socket; raw
	// writes bypass the initial-sync gate and can otherwise precede an EOR.
	mrtCollisionWait(t, func() bool {
		return peer.Stats().EORSent >= 2 && !peer.initialSyncMarkerOwed()
	}, "winning initial EORs")

	incoming := buildUpdateMsg([]byte{0, 4, 24, 10, 1, 0, 0, 15, 0x80, 15, 12, 0, 2, 1, 1, 2, 3, 4, 32, 0x20, 1, 0x0d, 0xb9})
	write(winner, incoming)
	mrtCollisionWait(t, func() bool { return peer.Stats().UpdatesReceived == 1 }, "winning UPDATE receipt")
	outgoing := buildUpdateMsg([]byte{0, 8, 5, 6, 7, 8, 24, 10, 2, 0, 0, 11, 0x80, 15, 8, 0, 2, 1, 32, 0x20, 1, 0x0d, 0xba})
	if err := peer.SendRawMessage(0, outgoing); err != nil {
		t.Fatal(err)
	}
	// Initial EORs may precede this UPDATE. Bound the walk and require the
	// exact outgoing bytes rather than treating an arbitrary UPDATE as ours.
	found := false
	for range 8 {
		if bytes.Equal(readMRTTestPacket(t, winner), outgoing) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("winning socket never received the exact outbound UPDATE")
	}
	// Each packet names exactly one family. Unlike the mixed withdrawals,
	// opposite directional context therefore selects the opposite AP/base mode.
	isolated := mrtCollisionIsolatedUpdates()
	receivedTotal := uint32(1)
	for _, update := range isolated {
		if update.sent {
			if err := peer.SendRawMessage(0, update.wire); err != nil {
				t.Fatal(err)
			}
			if wire := readMRTTestPacket(t, winner); !bytes.Equal(wire, update.wire) {
				t.Fatalf("%s: outbound bytes=%x, want %x", update.name, wire, update.wire)
			}
			continue
		}
		write(winner, update.wire)
		receivedTotal++
		mrtCollisionWait(t, func() bool {
			return peer.Stats().UpdatesReceived == receivedTotal
		}, update.name)
	}
	stopPeer()
	stopRecorder()

	var opens [][]byte
	var directions []uint16
	received, sent := 0, 0
	ambiguous := 0
	oldCeaseRecords := 0
	var knownWinner mrt.SessionContexts
	err = mrt.ReadFile(path, &mrt.Handler{OnMessage: func(h mrt.Header, _ uint32, record *mrt.MessageRecord) error {
		wire := record.BGPMessage.Bytes
		if wire[18] == 1 {
			opens = append(opens, bytes.Clone(wire))
			directions = append(directions, h.Subtype)
			if overlap {
				// Select the third and fourth actual OPEN occurrences. Both
				// local OPENs can be byte-identical; content cannot identify TCP.
				if len(opens) > 2 {
					return knownWinner.ObserveMessage(h.Subtype, record)
				}
			}
			return nil
		}
		if overlap {
			if len(opens) > 2 {
				// The fixture read this exact frame from the old TCP socket.
				// Retain it in the full stream, but exclude it from the known
				// winner's context. Feed all other frames before filtering:
				// KEEPALIVEs, initial EOR, isolated UPDATEs and final teardown.
				if bytes.Equal(wire, oldCease) {
					oldCeaseRecords++
				} else {
					if bytes.Equal(wire, incoming) || bytes.Equal(wire, outgoing) {
						if _, err := mrt.ParseBGPMessage(record.BGPMessage); !errors.Is(err, mrt.ErrContextUnavailable) {
							t.Fatalf("overlapping TCP epochs must report ambiguous MRT context: %v", err)
						}
						ambiguous++
					}
					if err := knownWinner.ObserveMessage(h.Subtype, record); err != nil {
						return err
					}
				}
			}
		}
		if wire[18] != 2 {
			return nil
		}
		for i := range isolated {
			update := &isolated[i]
			if !bytes.Equal(wire, update.wire) {
				continue
			}
			update.records++
			if h.Type != mrt.TypeBGP4MP {
				t.Fatalf("%s: MRT type=%d, want BGP4MP", update.name, h.Type)
			}
			if h.Subtype != update.subtype {
				t.Fatalf("%s: subtype=%d, want %d", update.name, h.Subtype, update.subtype)
			}
			return nil
		}
		parsed, err := mrt.ParseBGPMessage(record.BGPMessage)
		if err != nil {
			return err
		}
		u := parsed.Update
		if !bytes.Equal(wire, incoming) && !bytes.Equal(wire, outgoing) {
			// Only harmless initial EOR messages are allowed in addition to
			// mixed and isolated UPDATEs supplied above.
			if len(u.WithdrawnPrefixes)+len(u.AnnouncedPrefixes) != 0 {
				t.Fatalf("unexpected recorded routes: %x", wire)
			}
			return nil
		}
		mp, err := mrt.ParseMPUnreach(mrt.FindAttribute(u.Attributes, 15).Value, u.AddPathFor(2, 1))
		if err != nil {
			return err
		}
		wantClassic, wantMP := "10.1.0.0/24", "2001:db9::/32"
		if bytes.Equal(wire, incoming) {
			received++
			if h.Subtype != mrt.BGP4MPMessageAS4AP || len(u.WithdrawnPathIDs) != 0 || !slices.Equal(mp.PathIDs, []uint32{0x01020304}) {
				t.Fatalf("incoming winner context: subtype=%d classic IDs=%x MP IDs=%x", h.Subtype, u.WithdrawnPathIDs, mp.PathIDs)
			}
		} else {
			sent++
			wantClassic, wantMP = "10.2.0.0/24", "2001:dba::/32"
			if h.Subtype != mrt.BGP4MPMessageAS4LocalAP || !slices.Equal(u.WithdrawnPathIDs, []uint32{0x05060708}) || len(mp.PathIDs) != 0 {
				t.Fatalf("outgoing winner context: subtype=%d classic IDs=%x MP IDs=%x", h.Subtype, u.WithdrawnPathIDs, mp.PathIDs)
			}
		}
		if !slices.Equal(u.WithdrawnPrefixes, []netip.Prefix{netip.MustParsePrefix(wantClassic)}) || !slices.Equal(mp.Prefixes, []netip.Prefix{netip.MustParsePrefix(wantMP)}) {
			t.Fatalf("winner prefixes=%v/%v", u.WithdrawnPrefixes, mp.Prefixes)
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	wantOpens := [][]byte{oldLocal, oldRemote, winningLocal, winningRemote}
	wantDirections := []uint16{7, 4, 7, 4}
	if !overlap {
		wantOpens = [][]byte{winningRemote, winningLocal}
		wantDirections = []uint16{4, 7}
	}
	if !slices.EqualFunc(opens, wantOpens, bytes.Equal) || !slices.Equal(directions, wantDirections) {
		t.Fatalf("original directional OPENs changed or disappeared: directions=%v OPENs=%x", directions, opens)
	}
	if received != 1 || sent != 1 {
		t.Fatalf("winning UPDATE records received/sent=%d/%d, want 1/1", received, sent)
	}
	wantAmbiguous := 0
	if overlap {
		wantAmbiguous = 2
		if oldCeaseRecords != 1 {
			t.Fatalf("recorded old-socket collision Cease count=%d, want 1", oldCeaseRecords)
		}
	}
	if ambiguous != wantAmbiguous {
		t.Fatalf("winning UPDATE contexts reported unavailable=%d, want %d", ambiguous, wantAmbiguous)
	}
	for _, update := range isolated {
		if update.records != 1 {
			t.Fatalf("%s: unchanged complete UPDATE records=%d, want 1", update.name, update.records)
		}
	}
}

type mrtCollisionUpdate struct {
	name    string
	wire    []byte
	subtype uint16
	sent    bool
	records int
}

// mrtCollisionIsolatedUpdates keeps each location independent of the other
// family's ADD-PATH negotiation. Literal IDs include zero, not an absent ID.
// RFC 7911 Section 3: "In order to carry the Path Identifier in an UPDATE
// message, the NLRI encoding MUST be extended by prepending the Path Identifier
// field, which is of four octets.".
func mrtCollisionIsolatedUpdates() []mrtCollisionUpdate {
	cases := []struct {
		name     string
		sent     bool
		mp       bool
		announce bool
		subtype  uint16
		nlri     []byte
	}{
		{"received-classic-announcement", false, false, true, 4, []byte{24, 10, 3, 0}},
		{"received-classic-withdrawal", false, false, false, 4, []byte{24, 10, 4, 0}},
		{"received-MP_REACH", false, true, true, 9, []byte{0, 0, 0, 0, 32, 0x20, 1, 0x0d, 0xbb}},
		{"received-MP_UNREACH", false, true, false, 9, []byte{1, 2, 3, 4, 32, 0x20, 1, 0x0d, 0xbc}},
		{"sent-classic-announcement", true, false, true, 11, []byte{0, 0, 0, 0, 24, 10, 5, 0}},
		{"sent-classic-withdrawal", true, false, false, 11, []byte{1, 2, 3, 4, 24, 10, 6, 0}},
		{"sent-MP_REACH", true, true, true, 7, []byte{32, 0x20, 1, 0x0d, 0xbd}},
		{"sent-MP_UNREACH", true, true, false, 7, []byte{32, 0x20, 1, 0x0d, 0xbe}},
	}
	updates := make([]mrtCollisionUpdate, 0, len(cases))
	for _, tc := range cases {
		var withdrawn, attrs, announced []byte
		if tc.announce {
			asn := byte(0xe9)
			if tc.sent {
				asn = 0xe8
			}
			attrs = []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1, 0, 0, 0xfd, asn}
		}
		switch {
		case tc.mp:
			code := byte(15)
			value := []byte{0, 2, 1}
			if tc.announce {
				code = 14
				value = append(value, 16, 0x20, 1, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0)
			}
			value = append(value, tc.nlri...)
			attrs = append(attrs, 0x80, code, byte(len(value)))
			attrs = append(attrs, value...)
		case tc.announce:
			attrs = append(attrs, 0x40, 3, 4, 192, 0, 2, 1)
			announced = tc.nlri
		default:
			withdrawn = tc.nlri
		}
		body := append([]byte{0, byte(len(withdrawn))}, withdrawn...)
		body = append(body, 0, byte(len(attrs)))
		body = append(body, attrs...)
		body = append(body, announced...)
		updates = append(updates, mrtCollisionUpdate{
			name: tc.name, wire: buildUpdateMsg(body), subtype: tc.subtype, sent: tc.sent,
		})
	}
	return updates
}

// mrtCollisionOPEN uses multiple capability parameters and an unknown capability
// so rebuilding an OPEN from negotiated settings cannot satisfy byte equality.
func mrtCollisionOPEN(mode4, mode6 byte) []byte {
	params := []byte{
		2, 6, 65, 4, 0, 0, 0xfd, 0xe9,
		2, 6, 1, 4, 0, 2, 0, 1,
		2, 5, 222, 3, 0x91, 0x82, 0x73,
		2, 6, 1, 4, 0, 1, 0, 1,
		2, 10, 69, 8, 0, 1, 1, mode4, 0, 2, 1, mode6,
	}
	body := []byte{4, 0xfd, 0xe9, 0, 90, 10, 0, 0, 3, byte(len(params))}
	wire := buildUpdateMsg(append(body, params...))
	wire[18] = 1
	return wire
}

func mrtCollisionWait(t *testing.T, ready func() bool, boundary string) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for !ready() {
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", boundary)
		case <-tick.C:
		}
	}
}
