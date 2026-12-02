// Design: docs/architecture/wire/messages.md — BGP message types
// RFC: standards/rfc/short/rfc4271.md — KEEPALIVE message format (Section 4.4)
// Overview: message.go — Message interface and writeHeader
// Related: open.go — OPEN message parsing and encoding
// Related: notification.go — NOTIFICATION message parsing and encoding
// Related: routerefresh.go — ROUTE-REFRESH message encoding
// Related: update.go — UPDATE message wire representation

package message

import "github.com/ze-software/ze/internal/core/bgp/msgtype"

// RFC 4271 Section 4.4 - KEEPALIVE Message Format
//
// "A KEEPALIVE message consists of only the message header and has a
// length of 19 octets."
//
// "KEEPALIVE messages are exchanged between peers often enough not to
// cause the Hold Timer to expire."

// Keepalive represents a BGP KEEPALIVE message (RFC 4271 Section 4.4).
// RFC 4271 Section 4.4 - KEEPALIVE messages have no body, only the 19-octet header.
type Keepalive struct{}

// Singleton instance - KEEPALIVE is stateless.
// RFC 4271 Section 4.4 - All KEEPALIVE messages are identical (header only).
var keepaliveSingleton = &Keepalive{}

// NewKeepalive returns the singleton KEEPALIVE instance.
func NewKeepalive() *Keepalive {
	return keepaliveSingleton
}

// Type returns the message type (KEEPALIVE).
func (k *Keepalive) Type() msgtype.MessageType {
	return msgtype.TypeKEEPALIVE
}

// Len returns the total message length in bytes.
// RFC 4271 Section 4.4 - KEEPALIVE is header-only, always 19 bytes.
// Context is ignored (context-independent).
func (k *Keepalive) Len(_ *EncodingContext) int {
	return HeaderLen
}

// WriteTo writes the complete KEEPALIVE message to buf at offset.
// Returns number of bytes written (always HeaderLen).
// RFC 4271 Section 4.4 - KEEPALIVE has no body.
func (k *Keepalive) WriteTo(buf []byte, off int, _ *EncodingContext) int {
	writeHeader(buf, off, msgtype.TypeKEEPALIVE, HeaderLen)
	return HeaderLen
}

// unpackKeepalive parses a KEEPALIVE message body.
// RFC 4271 Section 4.4 - KEEPALIVE has no body; the message is header-only.
// RFC 4271 Section 4.4: "A KEEPALIVE message consists of only the message
// header and has a length of 19 octets."
// RFC 4271 Section 6.1: If length is not 19, send Bad Message Length error.
func unpackKeepalive(data []byte) (*Keepalive, error) {
	// RFC 4271 Section 4.4 - KEEPALIVE MUST have no body
	if len(data) > 0 {
		// RFC 4271 Section 6.1 - Return Message Header Error / Bad Message Length
		return nil, &Notification{
			ErrorCode:    NotifyMessageHeader,
			ErrorSubcode: NotifyHeaderBadLength,
			// RFC 4271 Section 6.1: "Data field MUST contain the erroneous Length field"
			// The actual length is HeaderLen + len(data)
			Data: []byte{byte((HeaderLen + len(data)) >> 8), byte(HeaderLen + len(data))},
		}
	}
	return keepaliveSingleton, nil
}
