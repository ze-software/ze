package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// sourceTestHold is how long a client waits on a listener that never answers,
// in the cases whose subject is that wait.
const sourceTestHold = 100 * time.Millisecond

// sourceTestOnce is far above what a refused connect on the loopback takes, so a
// client that spends it is waiting for a listener.
const sourceTestOnce = 2 * time.Second

// serveSource accepts connections on a loopback port and hands each to handle,
// which owns the connection until it returns. It answers the address.
func serveSource(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveSourceOn(t, listener, handle)
	return listener.Addr().String()
}

// serveSourceOn serves listener until the test ends.
func serveSourceOn(t *testing.T, listener net.Listener, handle func(net.Conn)) {
	t.Helper()
	var served sync.WaitGroup
	served.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			handle(conn)
			conn.Close() //nolint:errcheck // the client judged the connection already
		}
	})
	t.Cleanup(func() {
		listener.Close() //nolint:errcheck // test teardown
		served.Wait()
	})
}

// answerSource writes text at once, then waits for the client to leave, so the
// text is never lost to a reset.
func answerSource(text string) func(net.Conn) {
	return func(conn net.Conn) {
		io.WriteString(conn, text) //nolint:errcheck // the client's read is the assertion
		holdSource(conn)
	}
}

// closeSource returns, so the connection is closed at accept.
func closeSource(net.Conn) {}

// holdSource keeps the connection, silent, until the client leaves.
func holdSource(conn net.Conn) {
	io.Copy(io.Discard, conn) //nolint:errcheck // it ends when the client closes
}

// sourceCall parses one command line and answers its call.
func sourceCall(t *testing.T, args ...string) sourceClientCall {
	t.Helper()
	call, rest, err := parseSourceClientCall(args)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 0 {
		t.Fatalf("%q left %q unread", args, rest)
	}
	return call
}

// wantSourceError fails unless err holds text.
func wantSourceError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one that holds %q", text)
	}
	if !strings.Contains(err.Error(), text) {
		t.Fatalf("error %q does not hold %q", err, text)
	}
}

// VALIDATES: client/source-refused passes on zero octets and a close alone.
// PREVENTS: a listener that hangs, or that answers before it closes, read as
// one that refused the source.
func TestJudgeSourceRefused(t *testing.T) {
	cases := []struct {
		name    string
		octets  int
		readErr error
		want    string
	}{
		{"closed before an octet", 0, io.EOF, ""},
		{"reset before an octet", 0, fmt.Errorf("read: %w", syscall.ECONNRESET), ""},
		{"one octet, then closed", 1, io.EOF, "it was sent 1 octets"},
		{"one octet, then reset", 1, syscall.ECONNRESET, "it was sent 1 octets"},
		{"held open", 0, os.ErrDeadlineExceeded, "it was sent nothing and was not closed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := judgeSourceRefused(c.octets, c.readErr)
			if c.want != "" {
				wantSourceError(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// VALIDATES: the request word decides what the client sends, and the words
// after it are left for the driver.
// PREVENTS: an expected answer read as the path, or a path as the answer.
func TestParseSourceClientCall(t *testing.T) {
	const get = "GET /mcp HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n"
	cases := []struct {
		name    string
		args    []string
		request string
		overTLS bool
		rest    []string
	}{
		{"none", []string{"tcp", "127.0.0.1", "127.0.0.1:22", "none", "SSH-2.0-"}, "", false, []string{"SSH-2.0-"}},
		{"preface", []string{"tcp", "127.0.0.1", "127.0.0.1:22", "h2-preface"}, http2ClientPreface, false, nil},
		{"get over TLS", []string{"tls", "127.0.0.2", "127.0.0.1:22", "http-get", "/mcp", "HTTP/1."}, get, true, []string{"HTTP/1."}},
		{"IPv6", []string{"tcp", "::1", "[::1]:22", "none"}, "", false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			call, rest, err := parseSourceClientCall(c.args)
			if err != nil {
				t.Fatal(err)
			}
			if call.source.String() != c.args[1] {
				t.Errorf("source %s, want %s", call.source, c.args[1])
			}
			if call.server.String() != c.args[2] {
				t.Errorf("server %s, want %s", call.server, c.args[2])
			}
			if call.overTLS != c.overTLS {
				t.Errorf("overTLS %t, want %t", call.overTLS, c.overTLS)
			}
			if call.request != c.request {
				t.Errorf("request %q, want %q", call.request, c.request)
			}
			if call.timeout != sourceClientExchangeTimeout {
				t.Errorf("timeout %s, want %s", call.timeout, sourceClientExchangeTimeout)
			}
			if strings.Join(rest, " ") != strings.Join(c.rest, " ") {
				t.Errorf("rest %q, want %q", rest, c.rest)
			}
		})
	}
}

// VALIDATES: each client refuses a command line it cannot run, before it
// connects, and prints its usage.
// PREVENTS: a mistyped .ci line passing because the check it names never ran.
func TestSourceClientsRefuseTheirArguments(t *testing.T) {
	const server = "127.0.0.1:1"
	cases := []struct {
		name   string
		driver Driver
		args   []string
		want   string
	}{
		{"too few words", sourceAdmitted, []string{"tcp", "127.0.0.1", server}, "3 arguments"},
		{"unknown transport", sourceAdmitted, []string{"sctp", "127.0.0.1", server, "none", "x"}, `"sctp" is not a transport`},
		{"bad source", sourceAdmitted, []string{"tcp", "localhost", server, "none", "x"}, "source: "},
		{"server without a port", sourceAdmitted, []string{"tcp", "127.0.0.1", "127.0.0.1", "none", "x"}, "server: "},
		{"unknown request", sourceAdmitted, []string{"tcp", "127.0.0.1", server, "http-post", "x"}, `"http-post" is not a request`},
		{"get without a path", sourceAdmitted, []string{"tcp", "127.0.0.1", server, "http-get"}, "http-get needs a path"},
		{"get with the answer as the path", sourceAdmitted, []string{"tcp", "127.0.0.1", server, "http-get", "HTTP/1.", "x"}, "does not start with /"},
		{"no expected answer", sourceAdmitted, []string{"tcp", "127.0.0.1", server, "http-get", "/"}, "0 words after the request"},
		{"two expected answers", sourceAdmitted, []string{"tcp", "127.0.0.1", server, "none", "HTTP/1.1", "200"}, "2 words after the request"},
		{"empty expected answer", sourceAdmitted, []string{"tcp", "127.0.0.1", server, "none", ""}, "the expected answer is empty"},
		{"refused with too few words", sourceRefused, []string{"tcp"}, "1 arguments"},
		{"refused with an expected answer", sourceRefused, []string{"tcp", "127.0.0.1", server, "none", "x"}, `unexpected argument "x"`},
		{"port without a number", portClosed, []string{"tcp"}, "1 arguments"},
		{"port over an unknown transport", portClosed, []string{"tls", "1"}, `"tls" is not a transport`},
		{"port that is no number", portClosed, []string{"tcp", "ssh"}, "port: "},
		{"port above the last one", portClosed, []string{"udp", "65536"}, "port: "},
		{"port 0", portClosed, []string{"udp", "0"}, "port 0 names no port"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.driver(t.Context(), c.args)
			wantSourceError(t, err, c.want)
			wantSourceError(t, err, "usage: client/")
		})
	}
}

// VALIDATES: client/source-admitted passes on the expected answer alone.
// PREVENTS: a refused source, a silent listener, or another protocol's answer
// read as an admission.
func TestSourceAdmittedJudgesTheAnswer(t *testing.T) {
	const settings = "\x00\x00\x00\x04\x00\x00\x00\x00\x00"
	cases := []struct {
		name   string
		handle func(net.Conn)
		expect string
		want   string
	}{
		{"the text", answerSource("SSH-2.0-Go\r\n"), "SSH-2.0-", ""},
		{"another text", answerSource("HTTP/1.1 400 Bad Request\r\n"), "HTTP/1.1 200", `the answer starts with "HTTP/1.1 400"`},
		{"a text cut short", func(conn net.Conn) {
			io.WriteString(conn, "SSH") //nolint:errcheck // the client's read is the assertion
		}, "SSH-2.0-", `read "SSH"`},
		{"a SETTINGS frame", answerSource(settings), sourceAnswerSettings, ""},
		{"a GOAWAY frame", answerSource("\x00\x00\x08\x07\x00\x00\x00\x00\x00"), sourceAnswerSettings, "want h2-settings"},
		{"closed at accept", closeSource, "SSH-2.0-", `read ""`},
		{"held open", holdSource, "SSH-2.0-", "timeout"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			call := sourceCall(t, "tcp", "127.0.0.1", serveSource(t, c.handle), "none")
			if c.want == "timeout" {
				call.timeout = sourceTestHold
			}
			err := call.admitted(t.Context(), c.expect)
			if c.want != "" {
				wantSourceError(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// VALIDATES: client/source-refused passes when the listener closes at accept,
// with and without a request, and over TLS.
// PREVENTS: an answer, a held connection, or a port nothing listens on read as
// a refusal.
func TestSourceRefusedJudgesTheClose(t *testing.T) {
	cases := []struct {
		name    string
		handle  func(net.Conn)
		words   []string
		timeout time.Duration
		want    string
	}{
		{"closed, client silent", closeSource, []string{"tcp", "none"}, 0, ""},
		{"closed, client sends", closeSource, []string{"tcp", "http-get", "/"}, 0, ""},
		{"closed, client sends a ClientHello", closeSource, []string{"tls", "none"}, 0, ""},
		{"answered", answerSource("SSH-2.0-Go\r\n"), []string{"tcp", "none"}, 0, "it was sent 1 octets"},
		{"answered a ClientHello", answerSource("\x15\x03\x01\x00\x02\x02\x28"), []string{"tls", "none"}, 0, "it was sent"},
		{"held, client silent", holdSource, []string{"tcp", "none"}, sourceTestHold, "was not closed"},
		{"held, client sends", holdSource, []string{"tcp", "h2-preface"}, sourceTestHold, "was not closed"},
		{"held, client sends a ClientHello", holdSource, []string{"tls", "none"}, sourceTestHold, "was not closed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args := append([]string{c.words[0], "127.0.0.1", serveSource(t, c.handle)}, c.words[1:]...)
			call := sourceCall(t, args...)
			if c.timeout != 0 {
				call.timeout = c.timeout
			}
			err := call.refused(t.Context())
			if c.want != "" {
				wantSourceError(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// VALIDATES: over TLS the admitted client reads the answer inside the session,
// and the refused client fails on a listener that completes the handshake.
// PREVENTS: a served source read as refused because the client never spoke TLS.
func TestSourceClientsOverTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	defer server.Close()
	call := sourceCall(t, "tls", "127.0.0.1", server.Listener.Addr().String(), "http-get", "/")
	if err := call.admitted(t.Context(), "HTTP/1.1 418"); err != nil {
		t.Fatal(err)
	}
	wantSourceError(t, call.refused(t.Context()), "it completed a TLS handshake")
}

// freeTCPPort answers the address of a port that was free a moment ago.
func freeTCPPort(t *testing.T) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return address
}

// VALIDATES: both clients connect once, and answer the connect error at once on a
// port nothing listens on.
// PREVENTS: a listener that the daemon bound after it said it serves passing as
// one bound in time, and an absent listener read as one that refused.
func TestSourceClientsOnAPortNotYetServed(t *testing.T) {
	call := sourceCall(t, "tcp", "127.0.0.1", freeTCPPort(t), "none")
	ctx, cancel := context.WithTimeout(t.Context(), sourceTestOnce)
	defer cancel()
	if err := call.refused(ctx); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("refused on a port nothing serves: %v, want the connect error", err)
	}
	if err := call.admitted(ctx, "SSH-2.0-"); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("admitted on a port nothing serves: %v, want the connect error", err)
	}
	if err := ctx.Err(); err != nil {
		t.Fatalf("a client waited for a listener: %v", err)
	}
}

// VALIDATES: client/port-closed passes on a port no socket holds, and fails on
// one a TCP listener or a UDP socket holds.
// PREVENTS: a listener that should be down passing as down while it serves.
func TestPortClosedProbes(t *testing.T) {
	listening := serveSource(t, closeSource)
	if err := tcpPortClosed(t.Context(), sourceTestPort(t, freeTCPPort(t))); err != nil {
		t.Errorf("free TCP port: %v", err)
	}
	wantSourceError(t, tcpPortClosed(t.Context(), sourceTestPort(t, listening)), "accepted a connection")

	// The daemon binds one address; the probe binds them all.
	socket, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := sourceTestPort(t, socket.LocalAddr().String())
	if err := udpPortClosed(t.Context(), port); !errors.Is(err, syscall.EADDRINUSE) {
		t.Errorf("held UDP port: %v, want the address in use", err)
	}
	if err := socket.Close(); err != nil {
		t.Fatal(err)
	}
	if err := udpPortClosed(t.Context(), port); err != nil {
		t.Errorf("released UDP port: %v", err)
	}
}

// sourceTestPort answers the port of address.
func sourceTestPort(t *testing.T, address string) uint16 {
	t.Helper()
	server, err := netip.ParseAddrPort(address)
	if err != nil {
		t.Fatal(err)
	}
	return server.Port()
}

// VALIDATES: each driver prints on stdout the one line a .ci asserts, and
// prints nothing when it fails.
// PREVENTS: an OK line beside a failed check.
func TestSourceClientsPrintTheirVerdict(t *testing.T) {
	serving := serveSource(t, answerSource("SSH-2.0-Go\r\n"))
	closing := serveSource(t, closeSource)
	free := strconv.Itoa(int(sourceTestPort(t, freeTCPPort(t))))
	held := strconv.Itoa(int(sourceTestPort(t, closing)))
	cases := []struct {
		name   string
		driver Driver
		args   []string
		want   string
	}{
		{"admitted", sourceAdmitted, []string{"tcp", "127.0.0.1", serving, "none", "SSH-2.0-"}, "OK: 127.0.0.1 admitted\n"},
		{"not admitted", sourceAdmitted, []string{"tcp", "127.0.0.1", closing, "none", "SSH-2.0-"}, ""},
		{"refused", sourceRefused, []string{"tcp", "127.0.0.1", closing, "none"}, "OK: 127.0.0.1 refused\n"},
		{"not refused", sourceRefused, []string{"tcp", "127.0.0.1", serving, "none"}, ""},
		{"closed", portClosed, []string{"tcp", free}, "OK: " + free + " closed\n"},
		{"not closed", portClosed, []string{"tcp", held}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			printed, err := sourceDriverStdout(t, c.driver, c.args)
			if printed != c.want {
				t.Errorf("printed %q, want %q (error: %v)", printed, c.want, err)
			}
			if passed := err == nil; passed != (c.want != "") {
				t.Errorf("error %v beside %q", err, c.want)
			}
		})
	}
}

// sourceDriverStdout runs driver with os.Stdout on a file and answers what it
// wrote there, beside its error.
func sourceDriverStdout(t *testing.T, driver Driver, args []string) (string, error) {
	t.Helper()
	capture, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = capture
	driverErr := driver(t.Context(), args)
	os.Stdout = stdout
	if err := capture.Close(); err != nil {
		t.Fatal(err)
	}
	printed, err := os.ReadFile(capture.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(printed), driverErr
}

// VALIDATES: client/port-closed accepts an explicit ip:port address as well as
// a bare port, and fails when a listener serves that explicit address.
// PREVENTS: non-loopback port-closed checks probing 127.0.0.1 instead of the
// configured endpoint.
func TestPortClosedExplicitAddress(t *testing.T) {
	freeAddr := freeTCPPort(t)
	printed, err := sourceDriverStdout(t, portClosed, []string{"tcp", freeAddr})
	if err != nil {
		t.Fatalf("free explicit address %s: %v", freeAddr, err)
	}
	if printed != "OK: "+freeAddr+" closed\n" {
		t.Fatalf("printed %q, want %q", printed, "OK: "+freeAddr+" closed\n")
	}

	serving := serveSource(t, closeSource)
	printed, err = sourceDriverStdout(t, portClosed, []string{"tcp", serving})
	wantSourceError(t, err, "accepted a connection")
	if printed != "" {
		t.Fatalf("open explicit address printed %q, want empty", printed)
	}

	_, err = parsePortClosedTarget("tcp", "192.0.2.10:0")
	wantSourceError(t, err, "port 0 names no port")
}
