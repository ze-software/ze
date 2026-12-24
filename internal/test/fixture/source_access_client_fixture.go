// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: register_source_access_client.go -- the registration of these clients
// Related: service_client_fixture.go -- the clients that poll a service for a text

package fixture

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// A source access client connects to one listener from one source address and
// judges what that source gets: an answer, or a close before the first octet.
// Each prints `OK: <source> admitted` or `OK: <source> refused` on stdout, and
// its exit status carries the verdict.
const (
	// sourceClientExchangeTimeout bounds one exchange: the connect, the TLS
	// handshake, or a request and its answer.
	sourceClientExchangeTimeout = 5 * time.Second

	// sourceAnswerSettings asks for an HTTP/2 SETTINGS frame instead of text.
	sourceAnswerSettings = "h2-settings"

	sourceAdmittedUsage = "client/source-admitted <tcp|tls> <source> <addr:port> <none|h2-preface|http-get <path>> <want>"
	sourceRefusedUsage  = "client/source-refused <tcp|tls> <source> <addr:port> <none|h2-preface|http-get <path>>"
	portClosedUsage     = "client/port-closed <tcp|udp> <port|ip:port>"
)

// HTTP/2 frame header, RFC 9113 Section 4.1:
//
//	0        3      4       5                   9
//	| length | type | flags | stream identifier |
const (
	http2FrameHeaderOctets = 9
	http2FrameTypeIndex    = 3
	http2FrameTypeSettings = 4

	// http2ClientPreface is what RFC 9113 Section 3.4 has a client send first:
	// the fixed string, then a SETTINGS frame, empty here.
	http2ClientPreface = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n" + "\x00\x00\x00\x04\x00\x00\x00\x00\x00"
)

// sourceTransports answers, for each transport word, whether the client speaks
// TLS over its TCP connection.
var sourceTransports = map[string]bool{protocolTCP: false, "tls": true}

// portProbes answers, for each transport word, the check that its endpoint is free.
var portProbes = map[string]func(context.Context, netip.AddrPort) error{protocolTCP: tcpAddrClosed, protocolUDP: udpAddrClosed}

// sourceClientCall is one parsed command line: who dials what, and what it
// says once connected. An empty request says nothing.
type sourceClientCall struct {
	source  netip.Addr
	server  netip.AddrPort
	overTLS bool
	request string
	// timeout bounds each exchange.
	timeout time.Duration
}

// parseSourceClientCall answers the call, and the words after its request.
func parseSourceClientCall(args []string) (sourceClientCall, []string, error) {
	if len(args) < 4 {
		return sourceClientCall{}, nil, fmt.Errorf("%d arguments where at least four are due", len(args))
	}
	overTLS, known := sourceTransports[args[0]]
	if !known {
		return sourceClientCall{}, nil, fmt.Errorf("%q is not a transport; use tcp or tls", args[0])
	}
	source, err := netip.ParseAddr(args[1])
	if err != nil {
		return sourceClientCall{}, nil, fmt.Errorf("source: %w", err)
	}
	server, err := netip.ParseAddrPort(args[2])
	if err != nil {
		return sourceClientCall{}, nil, fmt.Errorf("server: %w", err)
	}
	request, rest, err := parseSourceRequest(args[3], args[4:])
	if err != nil {
		return sourceClientCall{}, nil, err
	}
	call := sourceClientCall{
		source:  source,
		server:  server,
		overTLS: overTLS,
		request: request,
		timeout: sourceClientExchangeTimeout,
	}
	return call, rest, nil
}

// parseSourceRequest answers the octets the request word stands for, and the
// words it did not take.
func parseSourceRequest(word string, rest []string) (string, []string, error) {
	switch word {
	case valueNone:
		return "", rest, nil
	case "h2-preface":
		return http2ClientPreface, rest, nil
	case "http-get":
		if len(rest) == 0 {
			return "", nil, errors.New("http-get needs a path")
		}
		path := rest[0]
		if !strings.HasPrefix(path, "/") {
			return "", nil, fmt.Errorf("http-get path %q does not start with /", path)
		}
		var tb textbuf.Buffer
		request := tb.Str("GET ").Str(path).Str(" HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n").String()
		return request, rest[1:], nil
	default:
		return "", nil, fmt.Errorf("%q is not a request; use none, h2-preface or http-get", word)
	}
}

// sourceAdmitted runs `client/source-admitted <tcp|tls> <source> <addr:port>
// <request> <want>`. It passes when the answer starts with want, or is an
// HTTP/2 SETTINGS frame when want is h2-settings.
func sourceAdmitted(ctx context.Context, args []string) error {
	call, rest, err := parseSourceClientCall(args)
	if err != nil {
		return fmt.Errorf("%w; usage: %s", err, sourceAdmittedUsage)
	}
	if len(rest) != 1 {
		return fmt.Errorf("%d words after the request where one expected answer is due; usage: %s", len(rest), sourceAdmittedUsage)
	}
	want := rest[0]
	// Every answer starts with an empty text, so it would prove nothing.
	if want == "" {
		return fmt.Errorf("the expected answer is empty; usage: %s", sourceAdmittedUsage)
	}
	if err := call.admitted(ctx, want); err != nil {
		return fmt.Errorf("%s was not admitted by %s: %w", call.source, call.server, err)
	}
	return printSourceVerdict(call.source.String(), "admitted")
}

// sourceRefused runs `client/source-refused <tcp|tls> <source> <addr:port>
// <request>`. It passes when the connect succeeds and the daemon then closes
// before it sends one octet. Over TLS the ClientHello is what the client says,
// and a refused source never gets to the request.
func sourceRefused(ctx context.Context, args []string) error {
	call, rest, err := parseSourceClientCall(args)
	if err != nil {
		return fmt.Errorf("%w; usage: %s", err, sourceRefusedUsage)
	}
	if len(rest) != 0 {
		return fmt.Errorf("unexpected argument %q; usage: %s", rest[0], sourceRefusedUsage)
	}
	if err := call.refused(ctx); err != nil {
		return fmt.Errorf("%s was not refused by %s: %w", call.source, call.server, err)
	}
	return printSourceVerdict(call.source.String(), "refused")
}

// printSourceVerdict prints the line the .ci asserts.
func printSourceVerdict(subject, verdict string) error {
	var tb textbuf.Buffer
	return tb.Str("OK: ").Str(subject).Byte(' ').Str(verdict).Byte('\n').StdOut()
}

// admitted answers nil when the source gets the answer want names. It connects
// once: the .ci runs it after the daemon said that it serves, so a listener that
// is not bound yet is a failure of the daemon and never a reason to wait.
func (call sourceClientCall) admitted(ctx context.Context, want string) error {
	conn, err := call.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // the answer was judged; a close failure changes no verdict
	if call.overTLS {
		secured := tls.Client(conn, sourceClientTLSConfig())
		if err := secured.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("TLS handshake: %w", err)
		}
		if err := secured.SetDeadline(time.Now().Add(call.timeout)); err != nil {
			return fmt.Errorf("set the answer deadline: %w", err)
		}
		conn = secured
	}
	if call.request != "" {
		if _, err := io.WriteString(conn, call.request); err != nil {
			return fmt.Errorf("send the request: %w", err)
		}
	}
	octets := len(want)
	if want == sourceAnswerSettings {
		octets = http2FrameHeaderOctets
	}
	answer := make([]byte, octets)
	read, err := io.ReadFull(conn, answer)
	if err != nil {
		return fmt.Errorf("read %q, want %s: %w", answer[:read], want, err)
	}
	if !sourceAnswerMatches(answer, want) {
		return fmt.Errorf("the answer starts with %q, want %s", answer, want)
	}
	return nil
}

// sourceAnswerMatches judges the first octets of an answer, as many as want
// asks for.
func sourceAnswerMatches(answer []byte, want string) bool {
	if want == sourceAnswerSettings {
		return len(answer) == http2FrameHeaderOctets && answer[http2FrameTypeIndex] == http2FrameTypeSettings
	}
	return string(answer) == want
}

// refused answers nil when the source is closed before it gets an octet.
func (call sourceClientCall) refused(ctx context.Context) error {
	raw, err := call.dial(ctx)
	if err != nil {
		return err
	}
	conn := &countingConn{Conn: raw}
	defer conn.Close() //nolint:errcheck // the verdict is taken; a close failure changes nothing
	if call.overTLS {
		// A handshake that fails is judged below, from the octets and the read
		// error: a server that sent an alert answered, and one that hung did
		// not close.
		if tls.Client(conn, sourceClientTLSConfig()).HandshakeContext(ctx) == nil {
			return errors.New("it completed a TLS handshake")
		}
	} else if call.request != "" {
		_, _ = io.WriteString(conn, call.request) //nolint:errcheck // a closed peer may refuse the write; the read below decides
	}
	if conn.octets == 0 && conn.readErr == nil {
		_, _ = conn.Read(make([]byte, 1)) //nolint:errcheck // countingConn keeps the outcome
	}
	return judgeSourceRefused(conn.octets, conn.readErr)
}

// judgeSourceRefused accepts one outcome: no octet, then a close. A timeout is
// a listener that kept the connection, which is not a refusal.
func judgeSourceRefused(octets int, readErr error) error {
	if octets != 0 {
		return fmt.Errorf("it was sent %d octets", octets)
	}
	if errors.Is(readErr, io.EOF) {
		return nil
	}
	// The kernel resets a connection closed with the client's octets unread.
	if errors.Is(readErr, syscall.ECONNRESET) {
		return nil
	}
	return fmt.Errorf("it was sent nothing and was not closed: %w", readErr)
}

// countingConn records what the peer sent, under whatever runs over it. NOT
// safe for concurrent use: one goroutine reads it, then reads the record.
type countingConn struct {
	net.Conn
	octets  int
	readErr error
}

// Read reads from the peer and records the outcome.
func (c *countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.octets += n
	c.readErr = err
	return n, err
}

// sourceClientTLSConfig accepts any certificate: the daemon under test presents
// the self-signed one it generates, and these clients prove who is served,
// never who serves.
func sourceClientTLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true} //nolint:gosec // self-signed test server; see above
}

// dial connects once from the call's source and sets the deadline of the first
// exchange on the connection. The caller MUST close what it answers.
func (call sourceClientCall) dial(ctx context.Context) (net.Conn, error) {
	dialer := net.Dialer{
		Timeout:   call.timeout,
		LocalAddr: net.TCPAddrFromAddrPort(netip.AddrPortFrom(call.source, 0)),
	}
	conn, err := dialer.DialContext(ctx, "tcp", call.server.String())
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(call.timeout)); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return conn, nil
}

// portClosed runs `client/port-closed <tcp|udp> <port|ip:port>`. It passes when
// no socket holds the endpoint: a TCP connect is refused (127.0.0.1:<port> for
// a bare port, or the explicit <ip:port>), or a UDP bind succeeds (0.0.0.0:<port>
// for a bare port, or the explicit <ip:port>). It looks once, so a .ci runs it
// after the step that proves the daemon serves.
func portClosed(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("%d arguments where two are due; usage: %s", len(args), portClosedUsage)
	}
	probe, known := portProbes[args[0]]
	if !known {
		return fmt.Errorf("%q is not a transport; usage: %s", args[0], portClosedUsage)
	}
	target, err := parsePortClosedTarget(args[0], args[1])
	if err != nil {
		return fmt.Errorf("%w; usage: %s", err, portClosedUsage)
	}
	if err := probe(ctx, target); err != nil {
		return err
	}
	return printSourceVerdict(args[1], "closed")
}

// parsePortClosedTarget parses either a bare port (mapped to 127.0.0.1 for TCP
// or 0.0.0.0 for UDP) or an explicit ip:port address.
func parsePortClosedTarget(transport, raw string) (netip.AddrPort, error) {
	if target, err := netip.ParseAddrPort(raw); err == nil {
		if target.Port() == 0 {
			return netip.AddrPort{}, errors.New("port 0 names no port")
		}
		return target, nil
	}
	port, err := strconv.ParseUint(raw, 10, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("port: %w", err)
	}
	// Binding port 0 takes any free port, so it would always pass.
	if port == 0 {
		return netip.AddrPort{}, errors.New("port 0 names no port")
	}
	host := netip.AddrFrom4([4]byte{127, 0, 0, 1})
	if transport == protocolUDP {
		host = netip.IPv4Unspecified()
	}
	return netip.AddrPortFrom(host, uint16(port)), nil
}

// tcpPortClosed answers nil when the kernel refuses a connect to the port on
// 127.0.0.1.
func tcpPortClosed(ctx context.Context, port uint16) error {
	return tcpAddrClosed(ctx, netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), port))
}

// tcpAddrClosed answers nil when the kernel refuses a connect to server. Any
// other failure, a timeout included, says nothing about the port and fails.
func tcpAddrClosed(ctx context.Context, server netip.AddrPort) error {
	dialer := net.Dialer{Timeout: sourceClientExchangeTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", server.String())
	if err == nil {
		return errors.Join(fmt.Errorf("TCP port %s is open: accepted a connection", server), conn.Close())
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("TCP port %s was not refused: %w", server, err)
	}
	return nil
}

// udpPortClosed answers nil when this process can bind the port on every IPv4
// address, which it cannot do while another socket holds it on one of them.
func udpPortClosed(ctx context.Context, port uint16) error {
	return udpAddrClosed(ctx, netip.AddrPortFrom(netip.IPv4Unspecified(), port))
}

// udpAddrClosed answers nil when this process can bind target.
func udpAddrClosed(ctx context.Context, target netip.AddrPort) error {
	network := "udp4"
	if target.Addr().Is6() {
		network = "udp6"
	}
	var config net.ListenConfig
	conn, err := config.ListenPacket(ctx, network, target.String())
	if err != nil {
		return fmt.Errorf("UDP port %s is not free: %w", target, err)
	}
	if err := conn.Close(); err != nil {
		return fmt.Errorf("release UDP port %s: %w", target, err)
	}
	return nil
}
