// Design: docs/architecture/aaa-tacacs.md -- a server that does not answer is marked down and skipped
// Related: plugin_shell_extra_1.go -- the daemon and the SSH login these fixtures drive
// Related: register_aaa_server_down.go -- registers the two drivers

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/component/tacacs"
)

const (
	serverDownKey   = "ze-server-down-key"
	serverDownState = "down"
	sourceTacacs    = "tacacs" // The authentication source recorded after a TACACS+ login.
)

const serverDownConfig = `bgp {
	router-id 203.0.113.253;
	peer peer1 {
		connection { remote { ip 127.0.0.1; } local { ip 127.0.0.1; accept false; } }
		session { asn { local 65533; remote 65533; } }
	}
}
system {
	authentication {
		user admin { password "@HASH@"; profile [ admin ]; }
		@PROTOCOL@ {
			server @HOST@ { port @PORT@; key "@KEY@"; source-address auto; }
			@OPTIONS@
		}
	}
	authorization {
		profile admin { run { default-action allow; } edit { default-action allow; } }
	}
}
environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }
`

// silentAAAServer reads requests and answers none. It counts the ones a login
// sent. The checks Ze makes, at once when the server goes down and then every 30
// seconds, are not counted, so they do not change the count.
type silentAAAServer struct {
	address string
	logins  atomic.Int32
	stop    func() // closes the socket and joins the readers
}

func (s *silentAAAServer) note(body []byte) {
	if bytes.Contains(body, []byte(aaa.ServerCheckUser)) {
		return
	}
	s.logins.Add(1)
}

func startSilentRadius(ctx context.Context) (*silentAAAServer, error) {
	var config net.ListenConfig
	conn, err := config.ListenPacket(ctx, "udp4", net.JoinHostPort(addrLoopback, "0"))
	if err != nil {
		return nil, fmt.Errorf("listen for RADIUS: %w", err)
	}
	server := &silentAAAServer{address: conn.LocalAddr().String()}
	var reader sync.WaitGroup
	reader.Go(func() {
		buf := make([]byte, radius.MaxPacketLen)
		for {
			n, _, readErr := conn.ReadFrom(buf)
			if readErr != nil {
				return // the socket is closed
			}
			server.note(buf[:n])
		}
	})
	server.stop = func() {
		_ = conn.Close()
		reader.Wait()
	}
	return server, nil
}

func startSilentTacacs(ctx context.Context) (*silentAAAServer, error) {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp4", net.JoinHostPort(addrLoopback, "0"))
	if err != nil {
		return nil, fmt.Errorf("listen for TACACS+: %w", err)
	}
	server := &silentAAAServer{address: listener.Addr().String()}
	var readers sync.WaitGroup
	readers.Go(func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return // the listener is closed
			}
			readers.Go(func() { server.holdTacacs(conn) })
		}
	})
	server.stop = func() {
		_ = listener.Close()
		readers.Wait()
	}
	return server, nil
}

// holdTacacs reads one request and keeps the connection open, with no answer,
// until the client gives up or a bound passes.
func (s *silentAAAServer) holdTacacs(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return
	}
	const headerLen = 12 // RFC 8907 Section 4.1
	header := make([]byte, headerLen)
	if _, err := io.ReadFull(conn, header); err != nil {
		return
	}
	parsed, err := tacacs.UnmarshalPacketHeader(header)
	if err != nil {
		return
	}
	const bodyMax = 65535
	if parsed.Length > bodyMax {
		return
	}
	body := make([]byte, parsed.Length)
	if _, err := io.ReadFull(conn, body); err != nil {
		return
	}
	tacacs.Encrypt(body, parsed.SessionID, []byte(serverDownKey), parsed.Version, parsed.SeqNo)
	s.note(body)
	_, _ = io.Copy(io.Discard, conn)
}

// radiusServerDown sets one transmission for each request, so one login sends
// one datagram and the server's count is a count of logins.
func radiusServerDown(ctx context.Context, args []string) error {
	return runServerDown(ctx, args, sourceRadius, startSilentRadius, "timeout 1; retries 1;")
}

func tacacsServerDown(ctx context.Context, args []string) error {
	return runServerDown(ctx, args, sourceTacacs, startSilentTacacs, "timeout 1;")
}

// runServerDown logs in several times while the one server of protocol is
// silent and a local user exists. It requires that the server was asked once,
// and that show aaa servers lists it as down.
func runServerDown(ctx context.Context, args []string, protocol string, start func(context.Context) (*silentAAAServer, error), options string) error {
	if len(args) != 0 {
		return fmt.Errorf("%s server down takes no arguments: %q", protocol, args)
	}
	if err := extra1TouchReady(); err != nil {
		return err
	}
	server, err := start(ctx)
	if err != nil {
		return err
	}
	defer server.stop()
	host, port, err := net.SplitHostPort(server.address)
	if err != nil {
		return err
	}
	config := strings.NewReplacer(
		"@HASH@", extra1AdminHash,
		"@PROTOCOL@", protocol,
		"@HOST@", host,
		"@PORT@", port,
		"@KEY@", serverDownKey,
		"@OPTIONS@", options,
	).Replace(serverDownConfig)
	daemon, sshPort, err := extra1RunDaemon(ctx, protocol+"-server-down.conf", config, nil)
	if err != nil {
		return err
	}
	defer daemon.stop()

	output, err := firstServerDownAnswer(ctx, sshPort)
	if err != nil {
		return fmt.Errorf("show aaa servers through the local password: %w\n%s", err, daemon.contents())
	}
	if err := extra1RequireCommand(sshPort, "admin", "testpass", "show version"); err != nil {
		return fmt.Errorf("a login while the server is down: %w\n%s", err, daemon.contents())
	}
	if asked := server.logins.Load(); asked != 1 {
		return fmt.Errorf("the silent server got %d login requests, want 1: the first login marks it down\n%s", asked, daemon.contents())
	}
	fmt.Fprintln(os.Stderr, "OK: the silent server was asked by the first login only")

	if err := requireServerDown(output, protocol, server.address); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	fmt.Fprintln(os.Stderr, "OK: show aaa servers lists the server as down")
	if strings.Contains(daemon.contents(), "source="+protocol) {
		return fmt.Errorf("a login was recorded as %s with no answer from it:\n%s", protocol, daemon.contents())
	}
	fmt.Fprint(os.Stderr, daemon.contents())
	return nil
}

// firstServerDownAnswer repeats show aaa servers until the daemon answers it. A
// refused attempt is a login all the same, so a repeat only makes the count of
// login requests stricter.
func firstServerDownAnswer(ctx context.Context, port string) (string, error) {
	var refused error
	for range 50 {
		output, err := extra1Command(port, "admin", "testpass", "show aaa servers | json")
		if err == nil {
			return output, nil
		}
		refused = err
		if err := extra1Wait(ctx, 100*time.Millisecond); err != nil {
			return "", errors.Join(refused, err)
		}
	}
	return "", refused
}

// serverDownRow is one row of a show aaa servers answer.
type serverDownRow struct {
	Protocol  string `json:"protocol"`
	Purpose   string `json:"purpose"`
	Server    string `json:"server"`
	State     string `json:"state"`
	Since     string `json:"since"`
	NextCheck string `json:"next-check"`
}

// requireServerDown requires that output lists one login server, the one at
// address, as down with a check after the change.
func requireServerDown(output, protocol, address string) error {
	// | json prints an answer that holds one list as that list.
	var servers []serverDownRow
	if err := json.Unmarshal([]byte(output), &servers); err != nil {
		return fmt.Errorf("show aaa servers is not the JSON expected: %w: %s", err, output)
	}
	if len(servers) != 1 {
		return fmt.Errorf("show aaa servers lists %d servers, want 1: %s", len(servers), output)
	}
	row := servers[0]
	want := serverDownRow{
		Protocol: protocol, Purpose: aaa.PurposeLogin, Server: address, State: serverDownState,
		Since: row.Since, NextCheck: row.NextCheck,
	}
	if row != want {
		return fmt.Errorf("show aaa servers does not list %s %s as a login server that is down: %s", protocol, address, output)
	}
	since, err := time.Parse(time.RFC3339, row.Since)
	if err != nil {
		return fmt.Errorf("since is not a time: %w: %s", err, output)
	}
	next, err := time.Parse(time.RFC3339, row.NextCheck)
	if err != nil {
		return fmt.Errorf("next-check is not a time: %w: %s", err, output)
	}
	if !next.After(since) {
		return fmt.Errorf("the next check is not after the change: %s", output)
	}
	return nil
}
