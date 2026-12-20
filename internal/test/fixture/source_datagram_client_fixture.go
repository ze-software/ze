// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: register_source_datagram_client.go -- the registration of these clients
// Related: source_access_client_fixture.go -- the same question over TCP and TLS

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// A source datagram client sends one request to a UDP service from one source
// address and judges what comes back. A .ci runs it after the daemon said that it
// serves, so a request without an answer is a failure of the daemon and never a
// reason to ask again.
//
// A UDP service that refuses a source says nothing, and so does a port that
// nobody holds. So a .ci runs the client that wants an answer first: the answer
// proves that the service listens, and the silence of a later step is then a
// refusal.
const (
	// sourceDatagramSilence is how long a refused source listens. An absence has
	// no event to wait for. The .ci reads the refusal counter afterwards, which
	// proves that the request arrived and was refused.
	sourceDatagramSilence = time.Second

	// sourceDatagramOctetsMax holds any answer these services send.
	sourceDatagramOctetsMax = 4096

	// sourceModeSilent is the mode of a source that expects no answer.
	sourceModeSilent = "silent"

	sourceL2TPUsage = "client/source-l2tp <admitted|silent> <source> <addr:port>"
	sourceCoAUsage  = "client/source-coa <nak|silent> <source> <addr:port> <secret>"
	sourceTFTPUsage = "client/source-tftp <source> <addr:port> <file> <data <text>|error <code>>"

	// sourceTFTPAnswerData is the .ci word that expects a DATA block holding a text.
	sourceTFTPAnswerData = "data"
)

// sourceL2TPModes and sourceCoAModes answer, for each mode word, whether the
// source expects an answer.
var (
	sourceL2TPModes = map[string]bool{"admitted": true, sourceModeSilent: false}
	sourceCoAModes  = map[string]bool{"nak": true, sourceModeSilent: false}
)

// The start of an L2TP control message, RFC 2661 Sections 3.1, 4.1 and 4.4.1:
//
//	0                       12              14          16               18
//	| control header (12)    | flags, length | vendor ID | attribute type | message type |
const (
	sourceL2TPAttributeIndex   = 16
	sourceL2TPMessageTypeIndex = 18
	sourceL2TPOctetsMin        = 20
	sourceL2TPMessageSCCRP     = 2
	sourceL2TPTunnelID         = 100
)

// RADIUS codes of RFC 5176 Section 2.3, the header length of RFC 2865 Section
// 3, and the two attributes that a Disconnect-Request of these clients carries.
const (
	sourceCoACodeDisconnectRequest = 40
	sourceCoACodeDisconnectNAK     = 42
	sourceCoAHeaderOctets          = 20
	sourceCoAAttrAcctSessionID     = 44
	sourceCoAAttrEventTimestamp    = 55
	sourceCoAIdentifier            = 1
)

// sourceDatagramCall is who asks which service, and how long it waits.
type sourceDatagramCall struct {
	source netip.Addr
	server netip.AddrPort
	// timeout is how long a source that expects an answer waits for it.
	timeout time.Duration
	// silence is how long a source that expects no answer listens for one.
	silence time.Duration
}

// parseSourceDatagramCall answers the call from source to server, which are
// addresses and never names.
func parseSourceDatagramCall(source, server string) (sourceDatagramCall, error) {
	from, err := netip.ParseAddr(source)
	if err != nil {
		return sourceDatagramCall{}, fmt.Errorf("source: %w", err)
	}
	to, err := netip.ParseAddrPort(server)
	if err != nil {
		return sourceDatagramCall{}, fmt.Errorf("server: %w", err)
	}
	return sourceDatagramCall{
		source:  from,
		server:  to,
		timeout: sourceClientExchangeTimeout,
		silence: sourceDatagramSilence,
	}, nil
}

// sourceL2TP runs `client/source-l2tp <admitted|silent> <source> <addr:port>`.
// It sends one SCCRQ. An admitted source requires that an SCCRP comes back, and a
// silent one that nothing does.
func sourceL2TP(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("%d arguments where three are due; usage: %s", len(args), sourceL2TPUsage)
	}
	answered, known := sourceL2TPModes[args[0]]
	if !known {
		return fmt.Errorf("%q is not a mode; usage: %s", args[0], sourceL2TPUsage)
	}
	call, err := parseSourceDatagramCall(args[1], args[2])
	if err != nil {
		return fmt.Errorf("%w; usage: %s", err, sourceL2TPUsage)
	}
	request := plugin16L2TPSCCRQ(sourceL2TPTunnelID, "lac-probe", nil)
	if !answered {
		return call.silent(request)
	}
	answer, err := call.ask(ctx, request)
	if err != nil {
		return err
	}
	if err := judgeSourceL2TPAnswer(answer); err != nil {
		return fmt.Errorf("%s answered %s: %w", call.server, call.source, err)
	}
	return printSourceVerdict(call.source.String(), "got an SCCRP")
}

// judgeSourceL2TPAnswer accepts one answer: an SCCRP.
func judgeSourceL2TPAnswer(answer []byte) error {
	if len(answer) < sourceL2TPOctetsMin {
		return fmt.Errorf("%d octets are too short for an L2TP message: %x", len(answer), answer)
	}
	// RFC 2661 Section 4.4.1: "The Message Type AVP MUST be the first AVP in a
	// message, immediately following the control message header".
	if attribute := binary.BigEndian.Uint16(answer[sourceL2TPAttributeIndex:]); attribute != 0 {
		return fmt.Errorf("the first AVP has attribute type %d, not Message Type", attribute)
	}
	kind := binary.BigEndian.Uint16(answer[sourceL2TPMessageTypeIndex:])
	if kind != sourceL2TPMessageSCCRP {
		return fmt.Errorf("the message type is %d, want SCCRP (2)", kind)
	}
	return nil
}

// sourceCoA runs `client/source-coa <nak|silent> <source> <addr:port>
// <secret>`. It sends one signed Disconnect-Request for a session that does not
// exist. A nak source requires that a Disconnect-NAK comes back, and a silent one
// that nothing does.
func sourceCoA(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("%d arguments where four are due; usage: %s", len(args), sourceCoAUsage)
	}
	answered, known := sourceCoAModes[args[0]]
	if !known {
		return fmt.Errorf("%q is not a mode; usage: %s", args[0], sourceCoAUsage)
	}
	call, err := parseSourceDatagramCall(args[1], args[2])
	if err != nil {
		return fmt.Errorf("%w; usage: %s", err, sourceCoAUsage)
	}
	// A server discards a request signed with a secret it does not share, so the
	// silence after one would say nothing about the source.
	if args[3] == "" {
		return fmt.Errorf("the secret is empty; usage: %s", sourceCoAUsage)
	}
	attrs := append(
		tunnelRadiusAttr(sourceCoAAttrAcctSessionID, []byte("no-such-session")),
		tunnelRadiusUint32Attr(sourceCoAAttrEventTimestamp, uint32(time.Now().Unix()))...,
	)
	request := tunnelRadiusDynamicRequest(sourceCoACodeDisconnectRequest, sourceCoAIdentifier, attrs, []byte(args[3]))
	if !answered {
		return call.silent(request)
	}
	answer, err := call.ask(ctx, request)
	if err != nil {
		return err
	}
	if err := judgeSourceCoAAnswer(answer); err != nil {
		return fmt.Errorf("%s answered %s: %w", call.server, call.source, err)
	}
	return printSourceVerdict(call.source.String(), "got a Disconnect-NAK")
}

// judgeSourceCoAAnswer accepts one answer: a Disconnect-NAK to the request.
func judgeSourceCoAAnswer(answer []byte) error {
	if len(answer) < sourceCoAHeaderOctets {
		return fmt.Errorf("%d octets are too short for a RADIUS packet: %x", len(answer), answer)
	}
	if answer[0] != sourceCoACodeDisconnectNAK {
		return fmt.Errorf("the code is %d, want Disconnect-NAK (42)", answer[0])
	}
	if answer[1] != sourceCoAIdentifier {
		return fmt.Errorf("the Identifier is %d, want %d, the one of the request", answer[1], sourceCoAIdentifier)
	}
	return nil
}

// sourceTFTPExpectation judges the one packet that answers an RRQ.
type sourceTFTPExpectation struct {
	judge   func(packet []byte) error
	verdict string
	// acknowledge is true when the packet is a DATA block, which the server
	// sends again until it is acknowledged.
	acknowledge bool
}

// sourceTFTP runs `client/source-tftp <source> <addr:port> <file> <data
// <text>|error <code>>`. It sends one RRQ and judges the one answer: DATA block
// 1 that holds the text, or an ERROR with that code.
func sourceTFTP(ctx context.Context, args []string) error {
	if len(args) != 5 {
		return fmt.Errorf("%d arguments where five are due; usage: %s", len(args), sourceTFTPUsage)
	}
	call, err := parseSourceDatagramCall(args[0], args[1])
	if err != nil {
		return fmt.Errorf("%w; usage: %s", err, sourceTFTPUsage)
	}
	file := args[2]
	if file == "" {
		return fmt.Errorf("the file name is empty; usage: %s", sourceTFTPUsage)
	}
	expectation, err := parseSourceTFTPExpectation(args[3], args[4])
	if err != nil {
		return fmt.Errorf("%w; usage: %s", err, sourceTFTPUsage)
	}
	// A refused source is answered too, so the first answer is the verdict.
	if err := call.readTFTP(ctx, file, expectation); err != nil {
		return fmt.Errorf("%s asked %s for %s: %w", call.source, call.server, file, err)
	}
	return printSourceVerdict(call.source.String(), expectation.verdict)
}

// parseSourceTFTPExpectation answers the judge that the two last words name.
func parseSourceTFTPExpectation(word, value string) (sourceTFTPExpectation, error) {
	switch word {
	case sourceTFTPAnswerData:
		// Every block holds an empty text, so it would prove nothing.
		if value == "" {
			return sourceTFTPExpectation{}, errors.New("the expected text is empty")
		}
		return sourceTFTPExpectation{
			judge:       func(packet []byte) error { return judgeSourceTFTPData(packet, value) },
			verdict:     "got the file",
			acknowledge: true,
		}, nil
	case "error":
		code, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			return sourceTFTPExpectation{}, fmt.Errorf("error code: %w", err)
		}
		return sourceTFTPExpectation{
			judge:   func(packet []byte) error { return judgeSourceTFTPError(packet, uint16(code)) },
			verdict: "got ERROR " + value,
		}, nil
	default:
		return sourceTFTPExpectation{}, fmt.Errorf("%q is not an answer; use data or error", word)
	}
}

// judgeSourceTFTPData accepts DATA block 1 that holds want.
func judgeSourceTFTPData(packet []byte, want string) error {
	data, err := tftpDataBlock(packet, 1)
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), want) {
		return fmt.Errorf("block 1 holds %q, want %q", data, want)
	}
	return nil
}

// judgeSourceTFTPError accepts an ERROR packet with code want.
func judgeSourceTFTPError(packet []byte, want uint16) error {
	if len(packet) < tftpHeaderOctets {
		return fmt.Errorf("a %d-octet packet is shorter than a TFTP header", len(packet))
	}
	if opcode := binary.BigEndian.Uint16(packet); opcode != tftpOpcodeERROR {
		return fmt.Errorf("opcode %d came back, want ERROR (5): %q", opcode, packet)
	}
	if code := binary.BigEndian.Uint16(packet[2:]); code != want {
		return fmt.Errorf("ERROR %d came back, want ERROR %d: %q", code, want, packet[tftpHeaderOctets:])
	}
	return nil
}

// readTFTP sends the RRQ for file and judges the first packet that comes back.
func (call sourceDatagramCall) readTFTP(ctx context.Context, file string, expectation sourceTFTPExpectation) error {
	conn, err := call.open()
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // the answer was judged; a close failure changes no verdict

	// RFC 1350 Section 5: | opcode 1 (2 octets) | filename | 0 | "octet" | 0 |
	request := binary.BigEndian.AppendUint16(nil, tftpOpcodeRRQ)
	request = append(request, file...)
	request = append(request, "\x00octet\x00"...)
	packet, transfer, err := call.exchange(ctx, conn, request)
	if err != nil {
		return err
	}
	if err := expectation.judge(packet); err != nil {
		return err
	}
	if !expectation.acknowledge {
		return nil
	}
	// The server answers from a new port, its transfer identifier.
	acknowledgement := binary.BigEndian.AppendUint16(nil, tftpOpcodeACK)
	acknowledgement = binary.BigEndian.AppendUint16(acknowledgement, 1)
	if _, err := conn.WriteToUDPAddrPort(acknowledgement, transfer); err != nil {
		return fmt.Errorf("acknowledge block 1: %w", err)
	}
	return nil
}

// ask sends request once and answers the datagram that comes back.
func (call sourceDatagramCall) ask(ctx context.Context, request []byte) ([]byte, error) {
	conn, err := call.open()
	if err != nil {
		return nil, err
	}
	defer conn.Close() //nolint:errcheck // the answer was read; a close failure changes nothing
	answer, _, err := call.exchange(ctx, conn, request)
	if err != nil {
		return nil, fmt.Errorf("%s asked %s: %w", call.source, call.server, err)
	}
	return answer, nil
}

// silent sends request once, requires that no datagram comes back, and prints
// the verdict.
func (call sourceDatagramCall) silent(request []byte) error {
	conn, err := call.open()
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // the verdict is taken; a close failure changes nothing
	if _, err := conn.WriteToUDPAddrPort(request, call.server); err != nil {
		return fmt.Errorf("%s: send to %s: %w", call.source, call.server, err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(call.silence)); err != nil {
		return fmt.Errorf("set the read deadline: %w", err)
	}
	answer := make([]byte, sourceDatagramOctetsMax)
	octets, _, err := conn.ReadFromUDPAddrPort(answer)
	if err == nil {
		return fmt.Errorf("%s answered %s, which it must drop: %x", call.server, call.source, answer[:octets])
	}
	// Any other error is no silence: the client could not listen.
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("%s: listen for %s: %w", call.source, call.server, err)
	}
	return printSourceVerdict(call.source.String(), "got no answer")
}

// open binds a socket to the source, on a free port. The socket stays
// unconnected, because a connected one takes no packet from the transfer port
// that a TFTP server answers from.
func (call sourceDatagramCall) open() (*net.UDPConn, error) {
	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(call.source, 0)))
	if err != nil {
		return nil, fmt.Errorf("open a socket on %s: %w", call.source, err)
	}
	return conn, nil
}

// exchange sends request once, waits for one datagram, and answers it with its
// sender.
func (call sourceDatagramCall) exchange(ctx context.Context, conn *net.UDPConn, request []byte) ([]byte, netip.AddrPort, error) {
	if err := ctx.Err(); err != nil {
		return nil, netip.AddrPort{}, err
	}
	if _, err := conn.WriteToUDPAddrPort(request, call.server); err != nil {
		return nil, netip.AddrPort{}, fmt.Errorf("send the request: %w", err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(call.timeout)); err != nil {
		return nil, netip.AddrPort{}, fmt.Errorf("set the read deadline: %w", err)
	}
	answer := make([]byte, sourceDatagramOctetsMax)
	octets, sender, err := conn.ReadFromUDPAddrPort(answer)
	if err == nil {
		return answer[:octets], sender, nil
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return nil, netip.AddrPort{}, fmt.Errorf("no answer within %s", call.timeout)
	}
	return nil, netip.AddrPort{}, fmt.Errorf("read the answer: %w", err)
}
