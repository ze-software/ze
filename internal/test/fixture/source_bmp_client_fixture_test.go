package fixture

import (
	"io"
	"net"
	"strings"
	"testing"
)

// sourceTestOverlongOctets is more than a kernel buffers for one connection
// whose peer acknowledges nothing.
const sourceTestOverlongOctets = 16 << 20

// VALIDATES: the session is the Initiation and the Termination the Python
// client sent, octet for octet.
// PREVENTS: an Initiation without sysDescr or sysName, which the collector
// refuses for a reason that is not the source.
func TestSourceBMPSession(t *testing.T) {
	const want = "\x03\x00\x00\x00\x33\x04" +
		"\x00\x01\x00\x16ze-source-access-probe" +
		"\x00\x02\x00\x0fadmitted-router" +
		"\x03\x00\x00\x00\x0c\x05" +
		"\x00\x01\x00\x02\x00\x00"
	if got := string(sourceBMPSession("admitted-router")); got != want {
		t.Errorf("the session is %q, want %q", got, want)
	}
}

// VALIDATES: client/source-bmp passes when the collector reads the session and
// closes.
// PREVENTS: a collector that closes while messages are still to be sent, that
// answers, or that keeps the session, read as one that admitted the source.
func TestSourceBMPJudgesTheClose(t *testing.T) {
	session := sourceBMPSession("admitted-router")
	readSession := func(conn net.Conn) {
		io.ReadFull(conn, make([]byte, len(session))) //nolint:errcheck // the client's read is the assertion
	}
	cases := []struct {
		name    string
		handle  func(net.Conn)
		prints  string
		refusal string
	}{
		{"read, then closed", readSession, "OK: 127.0.0.1 ended a BMP session\n", ""},
		{"answered", func(conn net.Conn) {
			readSession(conn)
			answerSource("BMP")(conn)
		}, "", "the collector sent 3 octets"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			printed, err := sourceDriverStdout(t, sourceBMP, []string{"127.0.0.1", serveSource(t, c.handle), "admitted-router"})
			if printed != c.prints {
				t.Errorf("printed %q, want %q", printed, c.prints)
			}
			wantSourceJudgment(t, err, c.refusal)
		})
	}

	// A collector that refuses the source closes at accept. The kernel can take
	// one whole session before the reset arrives, and the client then reads a
	// clean end. These messages are longer than the socket buffers, so the send
	// itself must fail. For the one session that a .ci sends, the line that the
	// daemon logs for the Initiation tells the two apart.
	refused := sourceCall(t, "tcp", "127.0.0.1", serveSource(t, closeSource), "none")
	refused.request = strings.Repeat(string(session), sourceTestOverlongOctets/len(session))
	wantSourceError(t, refused.endBMPSession(t.Context()), "send the messages")

	// The collector that keeps the session open never ends the read.
	release := make(chan struct{})
	held := sourceClientCall{request: string(session), timeout: sourceTestHold}
	address := serveSource(t, func(net.Conn) { <-release })
	target := sourceCall(t, "tcp", "127.0.0.1", address, "none")
	held.source, held.server = target.source, target.server
	err := held.endBMPSession(t.Context())
	close(release)
	wantSourceError(t, err, "did not close it cleanly")
}

// VALIDATES: a connection that the collector resets fails.
// PREVENTS: a reset read as a clean end.
func TestSourceBMPFailsOnAReset(t *testing.T) {
	address := serveSource(t, func(conn net.Conn) {
		tcp, ok := conn.(*net.TCPConn)
		if !ok {
			t.Errorf("the connection is a %T, not TCP", conn)
			return
		}
		// A linger time of 0 makes the close below a reset on every kernel.
		if err := tcp.SetLinger(0); err != nil {
			t.Errorf("set the linger time: %v", err)
		}
	})
	if err := sourceBMP(t.Context(), []string{"127.0.0.1", address, "admitted-router"}); err == nil {
		t.Fatal("a reset passed as a clean end")
	}
}

// VALIDATES: the client refuses a command line it cannot run and prints its
// usage.
// PREVENTS: a session without the router name that the .ci looks for.
func TestSourceBMPRefusesItsArguments(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"two words", []string{"127.0.0.1", "127.0.0.1:1"}, "2 arguments"},
		{"source by name", []string{"localhost", "127.0.0.1:1", "r"}, "source: "},
		{"server without a port", []string{"127.0.0.1", "127.0.0.1", "r"}, "server: "},
		{"no router", []string{"127.0.0.1", "127.0.0.1:1", ""}, "the router name is empty"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := sourceBMP(t.Context(), c.args)
			wantSourceError(t, err, c.want)
			wantSourceError(t, err, "usage: client/")
		})
	}
}
