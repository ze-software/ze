// Design: docs/architecture/behavior/peer-lifecycle.md -- what a refused inbound connection tells the operator
// Related: plugin_fixture_06_events.go -- fixture06Errors, the `show errors` poll used here

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const inboundRefusedShowFixture = "plugin/inbound-refused-show"

// What the operator reads about the refused connection. The code, the reason
// and the fix are the ones the BGP reactor reports for a connection that
// arrived on another local address than its peer is configured with.
const (
	inboundRefusedCode   = "doctor-bgp-inbound-refused"
	inboundRefusedReason = "the connection arrived on another local address or port than the one configured for this peer"
	inboundRefusedFix    = "ze show bgp peer | limit ip " + addrLoopback
)

func init() {
	Register(inboundRefusedShowFixture, inboundRefusedShow, StopsDaemon)
}

// inboundRefusedShow plays the neighbor 127.0.0.1. It connects to args[0], a
// BGP listener of the daemon on another local address than the one that peer is
// configured with, and then reads what the daemon tells the operator.
func inboundRefusedShow(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("inbound-refused-show needs one argument: the address and port the neighbor connects to")
	}
	return Observe(ctx, inboundRefusedShowFixture, &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		remote, err := inboundRefusedConnect(ctx, args[0])
		if err != nil {
			return err
		}
		return inboundRefusedEvent(ctx, plugin, remote)
	})
}

// inboundRefusedConnect opens one connection from the neighbor's address to
// address, and waits until the daemon ends it. It answers the neighbor's own
// end of that connection, which the daemon reports as the remote address.
func inboundRefusedConnect(ctx context.Context, address string) (string, error) {
	dialer := net.Dialer{Timeout: time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(addrLoopback)}}
	var conn net.Conn
	var dialErr error
	if !Poll(ctx, WaitAttempts(30, fixture06PollDelay, 40), fixture06PollDelay, func() bool {
		conn, dialErr = dialer.DialContext(ctx, "tcp4", address)
		return conn != nil
	}) {
		return "", fmt.Errorf("no BGP listener answered on %s: %w", address, dialErr)
	}
	defer conn.Close() //nolint:errcheck // the daemon already ended the connection, or the error returned says it did not
	if err := conn.SetReadDeadline(time.Now().Add(WaitBudget(20, 10*time.Second))); err != nil {
		return "", err
	}
	// A session would hold the connection open, so only a refusal ends this read.
	if _, err := io.Copy(io.Discard, conn); err != nil {
		return "", fmt.Errorf("the daemon did not close the connection to %s: %w", address, err)
	}
	return conn.LocalAddr().String(), nil
}

// inboundRefusedEvent waits until `show errors` holds the refusal of the
// connection from remote. The one entry MUST name the peer, that connection,
// the reason and the next command.
func inboundRefusedEvent(ctx context.Context, plugin *sdk.Plugin, remote string) error {
	match := func(entry map[string]any) bool {
		return entry["code"] == inboundRefusedCode
	}
	entries, err := fixture06Errors(ctx, plugin, WaitAttempts(40, fixture06PollDelay, 50), match)
	if err != nil {
		return fmt.Errorf("show errors never held %s: %w", inboundRefusedCode, err)
	}
	matches := fixture06MatchingErrors(entries, match)
	if len(matches) != 1 {
		return fmt.Errorf("expected one %s entry, got %d: %v", inboundRefusedCode, len(matches), matches)
	}
	entry := matches[0]
	for _, want := range []struct{ field, value string }{
		{fieldSource, namespaceBGP},
		{fieldSeverity, severityError},
		{"subject", addrLoopback},
		{fieldMessage, "BGP connection from " + remote + " closed before its session started: " + inboundRefusedReason},
		{fieldFix, inboundRefusedFix},
	} {
		if entry[want.field] != want.value {
			return fmt.Errorf("show errors: %s is %v, want %q", want.field, entry[want.field], want.value)
		}
	}
	_, err = fmt.Fprintln(os.Stderr, "OK: show errors names the peer, the refused connection, the reason and the next command")
	return err
}
