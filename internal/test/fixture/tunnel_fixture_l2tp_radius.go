// RFC: standards/rfc/short/rfc5176.md -- Section 2.3 Request Authenticator, Section 3.4 Message-Authenticator
// RFC: standards/rfc/short/rfc2866.md -- Section 3 Accounting-Request Authenticator

package fixture

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5" //nolint:gosec // L2TP CHAP and RADIUS require MD5 on the wire
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

func tunnelRadiusAttr(attribute byte, value []byte) []byte {
	return append([]byte{attribute, byte(len(value) + 2)}, value...)
}

func tunnelRadiusUint32Attr(attribute byte, value uint32) []byte {
	return tunnelRadiusAttr(attribute, tunnelL2TPU32(value))
}

func tunnelRadiusDriver(defaultPort int, accessCode byte, accessAttrs []byte) Driver {
	return func(ctx context.Context, args []string) error {
		port := defaultPort
		if configured := os.Getenv("RADIUS_PORT"); configured != "" {
			parsed, err := strconv.Atoi(configured)
			if err != nil || parsed < 1 || parsed > 65535 {
				return fmt.Errorf("invalid RADIUS_PORT %q", configured)
			}
			port = parsed
		}
		if len(args) > 0 {
			parsed, err := tunnelArgPort(args, 0)
			if err != nil {
				return err
			}
			port = parsed
		}
		secret := []byte(os.Getenv("RADIUS_KEY"))
		if len(secret) == 0 {
			secret = []byte("testing123")
		}
		if len(args) > 1 {
			secret = []byte(args[1])
		}
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		if err != nil {
			return err
		}
		defer conn.Close() //nolint:errcheck // fixture teardown
		fmt.Printf("RADIUS mock listening on 127.0.0.1:%d\n", port)
		buffer := make([]byte, 4096)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			n, address, err := conn.ReadFromUDP(buffer)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
					continue
				}
				return err
			}
			if n < 20 {
				continue
			}
			code := buffer[0]
			var responseCode byte
			var attrs []byte
			switch code {
			case 1:
				responseCode, attrs = accessCode, accessAttrs
			case 4:
				responseCode = 5
			default:
				continue
			}
			response := tunnelRadiusAnswer(responseCode, buffer[:n], attrs, secret)
			if _, err := conn.WriteToUDP(response, address); err != nil {
				return err
			}
		}
	}
}

func tunnelRadiusCoA(ctx context.Context, args []string) error {
	port, err := tunnelArgPort(args, 0)
	if err != nil {
		return err
	}
	if len(args) < 2 {
		return errors.New("missing shared secret")
	}
	attrs := append(tunnelRadiusAttr(44, []byte("no-such-session")), tunnelRadiusUint32Attr(55, uint32(time.Now().Unix()))...)
	code, answer, err := tunnelRadiusDynamicExchange(ctx, port, tunnelRadiusDynamicRequest(40, 7, attrs, []byte(args[1])), []byte(args[1]))
	if err != nil {
		return err
	}
	if code != 42 {
		return fmt.Errorf("the coa-port listener answered code %d, want Disconnect-NAK (42)", code)
	}
	cause, ok := tunnelRadiusFirstUint32(answer, 101)
	if !ok {
		return errors.New("Disconnect-NAK missing Error-Cause 503")
	}
	if cause != 503 {
		return fmt.Errorf("Disconnect-NAK carries Error-Cause %d, want 503", cause)
	}
	fmt.Println("OK: Disconnect-NAK with Error-Cause 503 from the coa-port listener")
	return nil
}

// tunnelRadiusAttribute is one attribute of a received RADIUS packet: its
// Type and its Value octets, copied out of the datagram.
type tunnelRadiusAttribute struct {
	kind  byte
	value []byte
}

// tunnelRadiusAttributes splits the attribute stream of packet, which MUST be
// at least the 20-octet RADIUS header, up to the packet's Length field. A
// Length beyond the datagram or an attribute that overruns it is an error, so
// a truncated answer is never read as one that lacks the attribute.
func tunnelRadiusAttributes(packet []byte) ([]tunnelRadiusAttribute, error) {
	length := int(binary.BigEndian.Uint16(packet[2:4]))
	if length < 20 {
		return nil, fmt.Errorf("RADIUS Length %d is shorter than the 20-octet header", length)
	}
	if length > len(packet) {
		return nil, fmt.Errorf("RADIUS Length %d exceeds the %d-octet datagram", length, len(packet))
	}
	var attributes []tunnelRadiusAttribute
	for offset := 20; offset < length; {
		if offset+2 > length {
			return nil, fmt.Errorf("RADIUS attribute header at offset %d overruns Length %d", offset, length)
		}
		attributeLength := int(packet[offset+1])
		if attributeLength < 2 {
			return nil, fmt.Errorf("RADIUS attribute %d at offset %d has Length %d", packet[offset], offset, attributeLength)
		}
		if offset+attributeLength > length {
			return nil, fmt.Errorf("RADIUS attribute %d at offset %d overruns Length %d", packet[offset], offset, length)
		}
		attributes = append(attributes, tunnelRadiusAttribute{
			kind:  packet[offset],
			value: append([]byte(nil), packet[offset+2:offset+attributeLength]...),
		})
		offset += attributeLength
	}
	return attributes, nil
}

// tunnelRadiusFirstUint32 answers the first attribute of kind as a 32-bit
// integer, and false when none of that kind carries four octets.
func tunnelRadiusFirstUint32(attributes []tunnelRadiusAttribute, kind byte) (uint32, bool) {
	for _, attribute := range attributes {
		if attribute.kind == kind && len(attribute.value) == 4 {
			return binary.BigEndian.Uint32(attribute.value), true
		}
	}
	return 0, false
}

// tunnelRadiusDynamicRequest builds a signed RFC 5176 Dynamic Authorization
// request (CoA-Request 43 or Disconnect-Request 40) carrying attrs and, last,
// a Message-Authenticator.
func tunnelRadiusDynamicRequest(code, identifier byte, attrs, secret []byte) []byte {
	request := make([]byte, 20, 20+len(attrs)+18)
	request[0], request[1] = code, identifier
	request = append(request, attrs...)
	request = append(request, tunnelRadiusAttr(80, make([]byte, 16))...)
	binary.BigEndian.PutUint16(request[2:4], uint16(len(request)))
	messageAuthenticator := len(request) - 16

	// RFC 5176 Section 3.4: "When the HMAC-MD5 message integrity check is
	// calculated the Request Authenticator field and Message-Authenticator
	// Attribute MUST each be considered to be sixteen octets of zero.  The
	// Message-Authenticator Attribute is calculated and inserted in the packet
	// before the Request Authenticator is calculated." Both fields still hold
	// their sixteen zeros here, so the HMAC runs over the packet as it stands.
	mac := hmac.New(md5.New, secret)
	mac.Write(request)
	copy(request[messageAuthenticator:], mac.Sum(nil))

	// RFC 5176 Section 2.3: "The Request Authenticator is calculated the same
	// way as for an Accounting-Request, specified in [RFC2866]", over the
	// attribute stream the Message-Authenticator is now part of.
	hash := md5.New() //nolint:gosec // RFC 5176 Section 2.3 mandates the RFC 2866 MD5 formula
	hash.Write(request[:4])
	hash.Write(make([]byte, 16))
	hash.Write(request[20:])
	hash.Write(secret)
	copy(request[4:20], hash.Sum(nil))
	return request
}

// tunnelRadiusDynamicExchange sends request, built by
// tunnelRadiusDynamicRequest, to the coa-port listener on 127.0.0.1:port and
// answers the code and attributes of its verified answer. An answer whose
// Identifier or Response Authenticator does not match the request is an error:
// RFC 5176 Section 2.3 computes the Response Authenticator as RFC 2866 does,
// over the answer with the request's Request Authenticator in its place.
func tunnelRadiusDynamicExchange(ctx context.Context, port int, request, secret []byte) (byte, []tunnelRadiusAttribute, error) {
	conn, target, err := tunnelL2TPDial(port)
	if err != nil {
		return 0, nil, err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown
	response, _, err := tunnelL2TPExchange(ctx, conn, target, request, 40, 500*time.Millisecond)
	if err != nil {
		return 0, nil, fmt.Errorf("no answer from CoA listener on port %d", port)
	}
	if len(response) < 20 {
		return 0, nil, fmt.Errorf("response is %d octets, less than a RADIUS header", len(response))
	}
	attributes, err := tunnelRadiusAttributes(response)
	if err != nil {
		return 0, nil, err
	}
	length := int(binary.BigEndian.Uint16(response[2:4]))
	verify := md5.New() //nolint:gosec // RFC 5176 response authenticator
	verify.Write(response[:4])
	verify.Write(request[4:20])
	verify.Write(response[20:length])
	verify.Write(secret)
	if !bytes.Equal(response[4:20], verify.Sum(nil)) {
		return 0, nil, fmt.Errorf("answer code %d: Response Authenticator did not verify", response[0])
	}
	if response[1] != request[1] {
		return 0, nil, fmt.Errorf("answer code %d carries Identifier %d, want %d", response[0], response[1], request[1])
	}
	return response[0], attributes, nil
}

// tunnelRadiusRXLog is the file, in the test's working directory, where
// tunnelRadiusAccounting appends one RADIUS-RX line per packet it received.
// The peers that assert on what the server decoded read it back under this
// name.
const tunnelRadiusRXLog = "radius-rx.log"

// tunnelRadiusAccounting answers every Access-Request with a signed
// Access-Accept and every Accounting-Request with an Accounting-Response, and
// appends one decoded line per received packet to tunnelRadiusRXLog.
//
// Arguments: <port> [<shared-secret> [<session-timeout-seconds>]]. The third
// puts that Session-Timeout (RFC 2865 Section 5.27, attribute 27) in every
// Access-Accept, so a peer can measure when ze ends the session; without it
// the Access-Accept carries no profile attribute.
func tunnelRadiusAccounting(ctx context.Context, args []string) error {
	port, err := tunnelArgPort(args, 0)
	if err != nil {
		return err
	}
	secret := []byte("testing123")
	if len(args) > 1 {
		secret = []byte(args[1])
	}
	var acceptAttrs []byte
	if len(args) > 2 {
		seconds, parseErr := strconv.ParseUint(args[2], 10, 32)
		if parseErr != nil {
			return fmt.Errorf("session-timeout seconds %q: %w", args[2], parseErr)
		}
		if seconds == 0 {
			return errors.New("session-timeout seconds is 0: omit the argument for an Access-Accept without Session-Timeout")
		}
		acceptAttrs = tunnelRadiusUint32Attr(27, uint32(seconds))
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown
	fmt.Printf("radius-mock listening on 127.0.0.1:%d\n", port)
	buffer := make([]byte, 4096)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, address, readErr := conn.ReadFromUDP(buffer)
		if readErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		if n < 20 || (buffer[0] != 1 && buffer[0] != 4) {
			continue
		}
		line := tunnelRadiusDescribe(buffer[:n])
		fmt.Println(line)
		file, openErr := os.OpenFile(tunnelRadiusRXLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if openErr != nil {
			return openErr
		}
		_, writeErr := fmt.Fprintln(file, line)
		closeErr := file.Close()
		if writeErr != nil || closeErr != nil {
			return errors.Join(writeErr, closeErr)
		}
		responseCode, responseAttrs := byte(2), acceptAttrs
		if buffer[0] == 4 {
			responseCode, responseAttrs = 5, nil
		}
		response := tunnelRadiusAnswer(responseCode, buffer[:n], responseAttrs, secret)
		_, _ = conn.WriteToUDP(response, address)
	}
}

// tunnelRadiusAnswer builds the answer a RADIUS server sends to request: code,
// the request's Identifier, attrs, and the RFC 2865 Section 3 Response
// Authenticator over the whole answer. An answer to an Access-Request (code 1)
// also carries a Message-Authenticator as its first attribute, because an
// updated server signs every one and Ze discards an unsigned one by default
// (BlastRADIUS, CVE-2024-3596): the RFC 2869 Section 5.14 HMAC-MD5, computed
// with the field zeroed over the answer carrying the Request Authenticator.
// The caller MUST pass a request of at least 20 octets, the RADIUS header.
func tunnelRadiusAnswer(code byte, request, attrs, secret []byte) []byte {
	signed := request[0] == 1
	if signed {
		attrs = append(append([]byte{80, 18}, make([]byte, 16)...), attrs...)
	}
	response := make([]byte, 20+len(attrs))
	response[0], response[1] = code, request[1]
	binary.BigEndian.PutUint16(response[2:4], uint16(len(response)))
	copy(response[20:], attrs)
	if signed {
		copy(response[4:20], request[4:20])
		mac := hmac.New(md5.New, secret)
		mac.Write(response)
		copy(response[22:38], mac.Sum(nil))
	}
	hash := md5.New() //nolint:gosec // RADIUS response authenticator is MD5
	hash.Write(response[:4])
	hash.Write(request[4:20])
	hash.Write(response[20:])
	hash.Write(secret)
	copy(response[4:20], hash.Sum(nil))
	return response
}

// tunnelRadiusDescribe renders one received RADIUS packet as a single
// RADIUS-RX line the peer fixture reads back out of radius-rx.log. It decodes
// the attributes the l2tp accounting tests assert on, which are the session
// identity attributes and the four the subscriber records carry
// unconditionally: Calling-Station-Id (31), Acct-Delay-Time (41),
// Acct-Terminate-Cause (49) and Event-Timestamp (55). An attribute it does not
// name is skipped, so a packet is never rejected for carrying more.
func tunnelRadiusDescribe(packet []byte) string {
	name := "Access-Request"
	if packet[0] == 4 {
		name = "Accounting-Request"
	}
	fields := make([]string, 0)
	for offset := 20; offset+2 <= len(packet); {
		length := int(packet[offset+1])
		if length < 2 || offset+length > len(packet) {
			break
		}
		value := packet[offset+2 : offset+length]
		switch packet[offset] {
		case 1:
			fields = append(fields, "User-Name="+string(value))
		case 31:
			fields = append(fields, "Calling-Station-Id="+string(value))
		case 4:
			if len(value) == 4 {
				fields = append(fields, "NAS-IP-Address="+net.IP(value).String())
			}
		case 8:
			if len(value) == 4 {
				fields = append(fields, "Framed-IP-Address="+net.IP(value).String())
			}
		case 40:
			if len(value) == 4 {
				status := map[uint32]string{1: "Start", 2: "Stop", 3: "Interim-Update"}[binary.BigEndian.Uint32(value)]
				fields = append(fields, "Acct-Status-Type="+status)
			}
		case 41:
			if len(value) == 4 {
				fields = append(fields, "Acct-Delay-Time="+strconv.FormatUint(uint64(binary.BigEndian.Uint32(value)), 10))
			}
		case 44:
			fields = append(fields, "Acct-Session-Id="+string(value))
		case 46:
			if len(value) == 4 {
				var field textbuf.Buffer
				fields = append(fields, field.Str("Acct-Session-Time=").Uint32(binary.BigEndian.Uint32(value)).String())
			}
		case 49:
			if len(value) == 4 {
				fields = append(fields, "Acct-Terminate-Cause="+strconv.FormatUint(uint64(binary.BigEndian.Uint32(value)), 10))
			}
		case 55:
			if len(value) == 4 {
				fields = append(fields, "Event-Timestamp="+strconv.FormatUint(uint64(binary.BigEndian.Uint32(value)), 10))
			}
		case 87:
			fields = append(fields, "NAS-Port-Id="+string(value))
		}
		offset += length
	}
	return "RADIUS-RX " + name + " " + strings.Join(fields, " ")
}
