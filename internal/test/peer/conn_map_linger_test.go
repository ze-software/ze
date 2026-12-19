// Design: docs/architecture/testing/ci-format.md -- observer completion barriers on a conn_map batch
// Related: reject.go -- completed and holdSession, the code under test
// Related: peer_connmap.go -- processConnBatch and closeConnBatch, which end a batch

package peer

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// markerRaceTests are the route-server tests CI saw red because the mapped peer
// closed its sessions on the forwarded route, ahead of the receiver's own
// End-of-RIB. Every expectation in their peer blocks is a whole frame in hex.
var markerRaceTests = []string{
	"asn4-transcode-pooled-buffer",
	"bgp-rs-asn4-transcode",
	"bgp-rs-opaque-transparency",
	"modify-increment-med-from-route-value",
	"prefixsid-ebgp-discard-single-walk",
	"rs-control-community-scrub-local-as",
}

// TestMappedPeerStaysUpForTheMarkerAForwardOvertook forces the order those tests
// met under load: the last receiver is sent the forwarded route before its own
// End-of-RIB. Each case drives the peer block the .ci file carries, writes the
// frames that block expects, and only then writes the marker.
//
// The peer answers every frame it reads with a KEEPALIVE, so the answer to the
// marker proves the session outlived the last expectation. No wait is involved:
// a peer that closed instead ends the read with an error.
//
// VALIDATES: the peer blocks hold every session until the daemon ends them, so a
// marker written after the last expectation is delivered.
// PREVENTS: the peer ending the session at the forwarded route. Ze then has no
// session to write the marker on, reports "invalid FSM state", and the observer
// waits out its budget for an End-of-RIB that can no longer be sent.
func TestMappedPeerStaysUpForTheMarkerAForwardOvertook(t *testing.T) {
	for _, name := range markerRaceTests {
		t.Run(name, func(t *testing.T) {
			expect, config := ciPeerBlock(t, name)
			frames := expectedFrames(t, expect)
			connections := config.TCPConnections
			if connections < 2 {
				t.Fatalf("the block serves %d connections, want a batch", connections)
			}
			last := connections
			if len(frames[last]) == 0 {
				t.Fatalf("conn=%d expects no frame, so nothing completes the block on it", last)
			}

			mapped := newBatchTestPeer(t, io.Discard, expect...)
			mapped.config = config
			batch := make([]connWithID, 0, connections)
			daemon := make([]net.Conn, 0, connections)
			for range connections {
				local, remote := tcpPair(t)
				if err := remote.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
					t.Fatalf("set deadline: %v", err)
				}
				batch = append(batch, connWithID{conn: local})
				daemon = append(daemon, remote)
			}

			ended := make(chan Result, 1)
			go func() {
				// runConnMap closes the batch as soon as it is served.
				result := mapped.processConnBatch(t.Context(), batch)
				closeConnBatch(batch)
				ended <- result
			}()

			for conn := 1; conn <= connections; conn++ {
				for _, frame := range frames[conn] {
					writeFrame(t, daemon[conn-1], frame)
				}
			}
			receiver := newMessageReader(daemon[last-1])
			for range frames[last] {
				awaitKeepaliveAnswer(t, receiver, "a frame the block expects")
			}

			marker, err := hex.DecodeString(orderEORHex)
			if err != nil {
				t.Fatalf("decode the marker: %v", err)
			}
			writeFrame(t, daemon[last-1], marker)
			awaitKeepaliveAnswer(t, receiver, "the End-of-RIB behind the last expectation")

			// The daemon ends the sessions, and the peer reports what it met.
			for _, conn := range daemon {
				if err := conn.Close(); err != nil {
					t.Fatalf("close the daemon side: %v", err)
				}
			}
			if result := <-ended; !result.Success {
				t.Fatalf("the peer met every expectation and reported %v", result.Error)
			}
		})
	}
}

// withdrawalAfterAnnounceTests expect a route and then its withdrawal on the
// receiver, so ze has to hold that receiver as a live target before the source
// sends the first UPDATE.
var withdrawalAfterAnnounceTests = []string{
	"linklocal-capability-malformed-nexthop-withdraw",
	"mup-dsd-without-prefix-sid-withdraw",
	"mup-t1st-malformed-treat-as-withdraw",
}

// TestMappedPeerHoldsItsScriptsForEveryMarker plays the daemon to the peer blocks
// above: one session receives its End-of-RIB, and the other ends with none. The
// peer must refuse that batch, because ze never said it held both peers.
//
// VALIDATES: the scripts of these files start only after ze sent its End-of-RIB
// on every connection.
// PREVENTS: the source sending while the receiver is still coming up. Its first
// route then reaches the receiver by the peer-up replay, which carries only what
// is still announced, so a route withdrawn meanwhile is never announced at all
// and the receiver's first UPDATE is the one the file expects last.
func TestMappedPeerHoldsItsScriptsForEveryMarker(t *testing.T) {
	const openHex = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002B0104FDE8005A010203040E020C01040001000141040000FDE8"
	opening, err := hex.DecodeString(openHex)
	if err != nil {
		t.Fatalf("decode the OPEN: %v", err)
	}
	opening = append(opening, KeepaliveMsg()...)
	marker, err := hex.DecodeString(orderEORHex)
	if err != nil {
		t.Fatalf("decode the marker: %v", err)
	}

	for _, name := range withdrawalAfterAnnounceTests {
		t.Run(name, func(t *testing.T) {
			expect, config := ciPeerBlock(t, name)
			mapped := newBatchTestPeer(t, io.Discard, expect...)
			mapped.config = config

			var lc net.ListenConfig
			listener, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("listen: %v", err)
			}
			defer listener.Close() //nolint:errcheck // test cleanup

			served := dialDaemonSide(t, listener.Addr().String())
			writeFrame(t, served, opening)
			writeFrame(t, served, marker)
			unserved := dialDaemonSide(t, listener.Addr().String())
			writeFrame(t, unserved, opening)
			// A half-close: the peer reads the handshake, and then the end.
			if err := unserved.CloseWrite(); err != nil {
				t.Fatalf("end the second session: %v", err)
			}

			batch, result, done := mapped.acceptConnMapBatch(t.Context(), listener, 2)
			if !done {
				closeConnBatch(batch)
				t.Fatal("the peer started its scripts with no End-of-RIB on one session")
			}
			if result.Error == nil {
				t.Fatal("the peer refused the batch and named no reason")
			}
			if !strings.Contains(result.Error.Error(), "awaiting end-of-rib") {
				t.Fatalf("the refusal does not name the missing marker: %v", result.Error)
			}
		})
	}
}

// dialDaemonSide opens one connection to the peer, as ze does.
func dialDaemonSide(t *testing.T, address string) *net.TCPConn {
	t.Helper()
	var dialer net.Dialer
	conn, err := dialer.DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		t.Fatalf("dialed a %T, want a TCP connection", conn)
	}
	return tcpConn
}

// ciPeerBlock reads the stdin=peer block of test/plugin/<name>.ci with the
// parser the peer itself uses.
func ciPeerBlock(t *testing.T, name string) ([]string, *Config) {
	t.Helper()
	path := filepath.Join("..", "..", "..", "test", "plugin", name+".ci")
	content, err := os.ReadFile(path) //nolint:gosec // a fixed list of repository files
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	_, rest, found := strings.Cut(string(content), "\nstdin=peer:terminator=EOF_PEER\n")
	if !found {
		t.Fatalf("%s holds no stdin=peer block", path)
	}
	block, _, found := strings.Cut(rest, "\nEOF_PEER\n")
	if !found {
		t.Fatalf("%s: the stdin=peer block is not terminated", path)
	}
	expect, config, err := ParseExpect(strings.NewReader(block))
	if err != nil {
		t.Fatalf("parse the peer block of %s: %v", path, err)
	}
	return expect, config
}

// expectedFrames answers the frames a block expects on each connection, in the
// order the file declares them. It refuses an expectation that is not a whole
// frame, because the test could not write it.
func expectedFrames(t *testing.T, expect []string) map[int][][]byte {
	t.Helper()
	frames := make(map[int][][]byte)
	for _, line := range expect {
		if !strings.HasPrefix(line, "expect=bgp:") {
			continue
		}
		var conn, seq int
		var frameHex string
		if _, err := fmt.Sscanf(line, "expect=bgp:conn=%d:seq=%d:hex=%s", &conn, &seq, &frameHex); err != nil {
			t.Fatalf("expectation %q is not a whole frame: %v", line, err)
		}
		frame, err := hex.DecodeString(frameHex)
		if err != nil {
			t.Fatalf("expectation %q: %v", line, err)
		}
		frames[conn] = append(frames[conn], frame)
	}
	return frames
}

func writeFrame(t *testing.T, conn net.Conn, frame []byte) {
	t.Helper()
	if _, err := conn.Write(frame); err != nil {
		t.Fatalf("the peer closed the session before this frame was written: %v", err)
	}
}

func awaitKeepaliveAnswer(t *testing.T, reader *messageReader, frame string) {
	t.Helper()
	header, _, err := reader.readMessage()
	if err != nil {
		t.Fatalf("no answer to %s, the peer ended the session: %v", frame, err)
	}
	if header[18] != MsgKEEPALIVE {
		t.Fatalf("the answer to %s has type %d, want a KEEPALIVE", frame, header[18])
	}
}
