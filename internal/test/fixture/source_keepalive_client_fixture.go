// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: register_source_keepalive_client.go -- the registration of this client
// Related: source_access_client_fixture.go -- the connect from one source address
// Related: after_files_fixture.go -- awaitFiles, the wait for the go file

package fixture

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	sourceKeepaliveUsage = "client/source-keepalive <source> <addr:port> <go-file> <result-file>"

	// sourceKeepaliveHolding is the line that says the connection is open and
	// has served once. The .ci names it in ready=.
	sourceKeepaliveHolding = "HOLDING_CONN\n"

	// sourceKeepaliveRequest leaves the connection open after its answer, which
	// is the default of HTTP/1.1.
	sourceKeepaliveRequest = "GET /metrics HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"

	// sourceKeepaliveExchangeTimeout bounds the connect, and each request with
	// its answer.
	sourceKeepaliveExchangeTimeout = 10 * time.Second

	// sourceKeepalivePercent leaves the rest of the test's budget for the
	// failure to be read.
	sourceKeepalivePercent = 80
)

// heldConnection is one TCP connection and the reader of its answers. It never
// dials again, which http.Client may do, so an answer to its second request
// proves that the connection lived. NOT safe for concurrent use.
type heldConnection struct {
	conn    net.Conn
	answers *bufio.Reader
	timeout time.Duration
}

// sourceKeepalive runs `client/source-keepalive <source> <addr:port> <go-file>
// <result-file>`. It gets /metrics, prints HOLDING_CONN, waits until go-file
// exists, then gets /metrics again on the same connection. The result file
// appears complete, by a rename, and holds `OK: <source> kept its connection`
// or `FAIL: <reason>`. The test runs this client in the background, where no
// step reads its exit status.
func sourceKeepalive(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("%d arguments where four are due; usage: %s", len(args), sourceKeepaliveUsage)
	}
	source, err := netip.ParseAddr(args[0])
	if err != nil {
		return fmt.Errorf("source: %w; usage: %s", err, sourceKeepaliveUsage)
	}
	server, err := netip.ParseAddrPort(args[1])
	if err != nil {
		return fmt.Errorf("server: %w; usage: %s", err, sourceKeepaliveUsage)
	}
	goFile, resultFile := args[2], args[3]
	if goFile == "" {
		return fmt.Errorf("the go file has no name; usage: %s", sourceKeepaliveUsage)
	}
	if resultFile == "" {
		return fmt.Errorf("the result file has no name; usage: %s", sourceKeepaliveUsage)
	}
	call := sourceClientCall{source: source, server: server, timeout: sourceKeepaliveExchangeTimeout}
	conn, err := call.dial(ctx)
	if err != nil {
		return fmt.Errorf("%s connects to %s: %w", source, server, err)
	}
	defer conn.Close() //nolint:errcheck // the result is written; a close failure changes nothing
	held := heldConnection{conn: conn, answers: bufio.NewReader(conn), timeout: call.timeout}
	if err := held.getMetrics(); err != nil {
		return fmt.Errorf("the first request of %s to %s: %w", source, server, err)
	}
	var holding textbuf.Buffer
	if err := holding.Str(sourceKeepaliveHolding).StdOut(); err != nil {
		return err
	}
	outcome := held.getMetricsAfter(ctx, goFile)
	var result textbuf.Buffer
	if outcome == nil {
		result.Str("OK: ").Addr(source).Str(" kept its connection\n")
	} else {
		result.Str("FAIL: ").Str(outcome.Error()).Byte('\n')
	}
	return errors.Join(outcome, busWriteAtomicFile(resultFile, result.String()))
}

// getMetricsAfter waits until goFile exists, then asks again on the connection.
func (held heldConnection) getMetricsAfter(ctx context.Context, goFile string) error {
	waiting, cancel := context.WithTimeout(ctx, WaitBudget(sourceKeepalivePercent, busPollAttempts*busPollDelay))
	defer cancel()
	if err := awaitFiles(waiting, []string{goFile}, WaitAttempts(sourceKeepalivePercent, busPollDelay, busPollAttempts)); err != nil {
		return err
	}
	if err := held.getMetrics(); err != nil {
		return fmt.Errorf("the second request on the held connection: %w", err)
	}
	return nil
}

// getMetrics sends one GET /metrics and answers nil when a 200 with a body
// comes back and the daemon keeps the connection.
func (held heldConnection) getMetrics() error {
	if err := held.conn.SetDeadline(time.Now().Add(held.timeout)); err != nil {
		return fmt.Errorf("set the deadline: %w", err)
	}
	if _, err := io.WriteString(held.conn, sourceKeepaliveRequest); err != nil {
		return fmt.Errorf("send it: %w", err)
	}
	answer, err := http.ReadResponse(held.answers, nil)
	if err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}
	defer answer.Body.Close() //nolint:errcheck // the body is read to its end below
	// The next answer starts where this body ends, so the body is read whole.
	octets, err := io.Copy(io.Discard, answer.Body)
	if err != nil {
		return fmt.Errorf("read the body: %w", err)
	}
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("the status is %d, want 200", answer.StatusCode)
	}
	if octets == 0 {
		return errors.New("the body is empty")
	}
	if answer.Close {
		return errors.New("the daemon closes the connection after its answer")
	}
	return nil
}
