// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: source_access_client_fixture.go -- the dial from one source address
// Related: register_source_access_client.go -- the registration of this client
// RFC: standards/rfc/short/rfc4486.md

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
)

const bgpRejectedUsage = "client/bgp-rejected <source> <addr:port>"

// connectionRejected is the whole of what a neighbor reads when BGP accepts its
// connection and then refuses it: RFC 4486 Section 4, "the BGP speaker SHOULD
// send a NOTIFICATION message with the Error Code Cease and the Error Subcode
// "Connection Rejected"". RFC 4271 Section 4.5 gives the message:
//
//	0        16       18     19     20        21
//	| marker | length | type | code | subcode |
var connectionRejected = append(bytes.Repeat([]byte{0xFF}, 16), 0x00, 0x15, 0x03, 0x06, 0x05)

// bgpRejected runs `client/bgp-rejected <source> <addr:port>`. It connects from
// source, says nothing, and reads to the end of the connection. It passes when
// it read that one NOTIFICATION and then a close.
func bgpRejected(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("%d arguments where two are due; usage: %s", len(args), bgpRejectedUsage)
	}
	source, err := netip.ParseAddr(args[0])
	if err != nil {
		return fmt.Errorf("source: %w; usage: %s", err, bgpRejectedUsage)
	}
	server, err := netip.ParseAddrPort(args[1])
	if err != nil {
		return fmt.Errorf("server: %w; usage: %s", err, bgpRejectedUsage)
	}
	call := sourceClientCall{source: source, server: server, timeout: sourceClientExchangeTimeout}
	conn, err := call.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // the verdict is taken; a close failure changes nothing
	// One octet more than the message shows a second message without reading a whole session.
	answer, readErr := io.ReadAll(io.LimitReader(conn, int64(len(connectionRejected)+1)))
	if err := judgeBGPRejected(answer, readErr); err != nil {
		return fmt.Errorf("%s was not rejected by %s: %w", source, server, err)
	}
	return printSourceVerdict(source.String(), "rejected")
}

// judgeBGPRejected accepts one outcome: the NOTIFICATION alone, then a close.
// readErr is nil at a close, as io.ReadAll answers it.
func judgeBGPRejected(answer []byte, readErr error) error {
	if readErr != nil {
		return fmt.Errorf("it read %X and was not closed: %w", answer, readErr)
	}
	if len(answer) == 0 {
		return errors.New("it was closed with no NOTIFICATION")
	}
	if !bytes.Equal(answer, connectionRejected) {
		return fmt.Errorf("it read %X, want %X and a close", answer, connectionRejected)
	}
	return nil
}
