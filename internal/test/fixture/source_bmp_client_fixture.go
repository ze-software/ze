// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: register_source_bmp_client.go -- the registration of this client
// Related: source_access_client_fixture.go -- the connect from one source address
// Related: plugin_fixture_04_bmp.go -- bmpHeader04, the BMP common header

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
)

const (
	sourceBMPUsage = "client/source-bmp <source> <addr:port> <router>"

	// Message types, RFC 7854 Section 4.1.
	sourceBMPInitiation  = 4
	sourceBMPTermination = 5
	// Information TLV types of an Initiation, RFC 7854 Section 4.4.
	sourceBMPSysDescr = 1
	sourceBMPSysName  = 2
	// The reason TLV of a Termination, RFC 7854 Section 4.5: type 1 holds a
	// 2-octet reason, and 0 is "Session administratively closed".
	sourceBMPReason       = 1
	sourceBMPReasonClosed = "\x00\x00"
)

// sourceBMP runs `client/source-bmp <source> <addr:port> <router>`. It sends
// the Initiation of the named router and a Termination, closes its sending
// side, and requires that the collector then closes the session and sends
// nothing. The collector logs the router's name, which the .ci asserts.
func sourceBMP(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("%d arguments where three are due; usage: %s", len(args), sourceBMPUsage)
	}
	source, err := netip.ParseAddr(args[0])
	if err != nil {
		return fmt.Errorf("source: %w; usage: %s", err, sourceBMPUsage)
	}
	server, err := netip.ParseAddrPort(args[1])
	if err != nil {
		return fmt.Errorf("server: %w; usage: %s", err, sourceBMPUsage)
	}
	if args[2] == "" {
		return fmt.Errorf("the router name is empty; usage: %s", sourceBMPUsage)
	}
	call := sourceClientCall{
		source:  source,
		server:  server,
		request: string(sourceBMPSession(args[2])),
		timeout: sourceClientExchangeTimeout,
	}
	if err := call.endBMPSession(ctx); err != nil {
		return fmt.Errorf("the BMP session from %s to %s: %w", source, server, err)
	}
	return printSourceVerdict(source.String(), "ended a BMP session")
}

// sourceBMPSession answers the two messages of the session of router.
//
//	| version 3 | length (4) | type | TLVs: type (2), length (2), value ... |
func sourceBMPSession(router string) []byte {
	// RFC 7854 Section 4.3: "The sysDescr and sysName Information TLVs MUST be
	// sent, any others are optional."
	information := sourceBMPTLV(nil, sourceBMPSysDescr, "ze-source-access-probe")
	information = sourceBMPTLV(information, sourceBMPSysName, router)
	session := bmpHeader04(sourceBMPInitiation, information)
	reason := sourceBMPTLV(nil, sourceBMPReason, sourceBMPReasonClosed)
	return append(session, bmpHeader04(sourceBMPTermination, reason)...)
}

// sourceBMPTLV appends one TLV to out.
func sourceBMPTLV(out []byte, kind uint16, value string) []byte {
	out = binary.BigEndian.AppendUint16(out, kind)
	out = binary.BigEndian.AppendUint16(out, uint16(len(value)))
	return append(out, value...)
}

// endBMPSession sends the call's messages and answers nil when the collector
// closes the session without a reset.
func (call sourceClientCall) endBMPSession(ctx context.Context) error {
	conn, err := call.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // the verdict is taken; a close failure changes nothing
	if _, err := io.WriteString(conn, call.request); err != nil {
		return fmt.Errorf("send the messages: %w", err)
	}
	sending, ok := conn.(*net.TCPConn)
	if !ok {
		return fmt.Errorf("the connection is a %T, not TCP", conn)
	}
	if err := sending.CloseWrite(); err != nil {
		return fmt.Errorf("close the sending side: %w", err)
	}
	octets, err := conn.Read(make([]byte, 64))
	// RFC 7854 Section 3.2: "No BMP message is ever sent from the monitoring
	// station to the monitored router."
	if octets != 0 {
		return fmt.Errorf("the collector sent %d octets", octets)
	}
	// Linux resets a connection that a process closes with octets unread, so a
	// collector that did not read the messages can fail here. The .ci also
	// asserts the line that the collector logs for the Initiation.
	if !errors.Is(err, io.EOF) {
		return fmt.Errorf("the collector did not close it cleanly: %w", err)
	}
	return nil
}
