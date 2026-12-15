// Design: docs/architecture/wire/buffer-writer.md — buffer-first encoding
// RFC: standards/rfc/short/rfc7296.md — IKEv2 message structure (Section 3)
package wire

import (
	"errors"
	"fmt"
)

// Message is a complete IKEv2 message: header + payload chain.
type Message struct {
	Header   Header
	Payloads []PayloadEntry
}

// PayloadEntry pairs a payload with its generic header metadata.
type PayloadEntry struct {
	Payload  Payload
	Critical bool
}

// ValidatePayloadChain preflights every payload in payloads before any byte is
// written: Traffic Selector counts (1..255), per-payload 16-bit generic-header
// lengths, and total chain byte length.
//
// RFC 7296 Section 3.2: "Payload Length (2 octets, unsigned integer) - Length
// in octets of the current payload, including the generic payload header."
// RFC 7296 Section 3.13: each Traffic Selector payload carries 1 to 255
// individual selectors in its one-octet Number of TSs field.
func ValidatePayloadChain(payloads []PayloadEntry) (int, error) {
	total := 0
	for i := range payloads {
		p := payloads[i].Payload
		if p == nil {
			return 0, fmt.Errorf("ike: payload %d is nil", i)
		}
		if ts, ok := p.(*PayloadTS); ok {
			if err := ts.Validate(); err != nil {
				return 0, err
			}
		}
		bodyLen := p.Len()
		if bodyLen < 0 {
			return 0, fmt.Errorf("%w: payload type %d has negative length %d", ErrPayloadTooShort, p.Type(), bodyLen)
		}
		if GenericHeaderLen+bodyLen > MaxPayloadLen {
			return 0, fmt.Errorf("%w: payload type %d needs %d bytes", ErrPayloadTooLarge, p.Type(), GenericHeaderLen+bodyLen)
		}
		total += GenericHeaderLen + bodyLen
	}
	return total, nil
}

// checkedWritePayloadChain preflights payloads against ValidatePayloadChain and
// the remaining buffer capacity from off before writing any bytes into buf.
// On error, zero bytes are written and buf is untouched.
func checkedWritePayloadChain(buf []byte, off int, payloads []PayloadEntry) (int, error) {
	// RFC 7296 Sections 3.2 and 3.13
	need, err := ValidatePayloadChain(payloads)
	if err != nil {
		return 0, err
	}
	if off < 0 {
		return 0, fmt.Errorf("ike: payload chain offset %d is negative", off)
	}
	avail := len(buf) - off
	if avail < need {
		return 0, fmt.Errorf("ike: payload chain needs %d bytes but buffer has %d", need, avail)
	}
	return writePayloadChain(buf, off, payloads), nil
}

func writePayloadChain(buf []byte, off int, payloads []PayloadEntry) int {
	start := off
	for i := range payloads {
		var gh GenericHeader
		gh.Critical = payloads[i].Critical
		if sk, ok := payloads[i].Payload.(*PayloadSK); ok && sk.InnerNextPayload != 0 {
			gh.NextPayload = sk.InnerNextPayload
		} else if i+1 < len(payloads) {
			gh.NextPayload = payloads[i+1].Payload.Type()
		}
		// Skip generic header, backfill length.
		ghOff := off
		off += GenericHeaderLen
		bodyLen := payloads[i].Payload.WriteTo(buf, off)
		off += bodyLen
		// RFC 7296 Section 3.2: payload length includes the 4-byte generic header.
		gh.Length = uint16(GenericHeaderLen + bodyLen)
		gh.WriteTo(buf, ghOff)
	}
	return off - start
}

// WriteTo writes the full message into buf at off. Returns bytes written.
// The header's NextPayload and Length fields are set automatically.
// If any payload fails preflight (such as a TS payload outside 1..255 selectors
// or a payload exceeding the 16-bit generic header length) or buf lacks space,
// WriteTo returns 0 without mutating buf or m.Header.
func (m *Message) WriteTo(buf []byte, off int) int {
	// RFC 7296 Sections 3.2 and 3.13
	bodyTotal, err := ValidatePayloadChain(m.Payloads)
	// refuse-by-default: guards Message.CheckedWriteTo -- unchecked WriteTo cannot return an error, so it returns 0 without mutating buf; checked callers call CheckedWriteTo
	if err != nil {
		return 0
	}
	if off < 0 {
		return 0
	}
	need := HeaderLen + bodyTotal
	if len(buf)-off < need {
		return 0
	}
	return m.writeValidated(buf, off)
}

func (m *Message) writeValidated(buf []byte, off int) int {
	start := off
	// Skip header, backfill after payloads are written.
	off += HeaderLen
	off += writePayloadChain(buf, off, m.Payloads)
	// Set header fields.
	m.Header.Length = uint32(off - start)
	if len(m.Payloads) > 0 {
		m.Header.NextPayload = m.Payloads[0].Payload.Type()
	} else {
		m.Header.NextPayload = 0
	}
	m.Header.WriteTo(buf, start)
	return off - start
}

// Len reports the exact number of bytes WriteTo will write for this message:
// the fixed header, plus a generic header and body for each payload. It must
// match WriteTo's return value so CheckedWriteTo can reject an undersized
// buffer before any index write panics (RFC 7296 Section 3.1 length field).
func (m *Message) Len() int {
	total := HeaderLen
	for i := range m.Payloads {
		total += GenericHeaderLen + m.Payloads[i].Payload.Len()
	}
	return total
}

// CheckedWriteTo validates every payload (including TS selector counts and
// 16-bit payload length bounds) and that buf has room for the whole message
// before writing. WriteTo indexes buf directly (buffer-first contract), so an
// oversized or invalid message would otherwise panic or emit corrupt wire bytes;
// this guard converts that into a returned error. On error nothing is written
// and the caller must skip the send rather than transmit a malformed message.
func (m *Message) CheckedWriteTo(buf []byte, off int) (int, error) {
	// RFC 7296 Sections 3.2 and 3.13
	bodyTotal, err := ValidatePayloadChain(m.Payloads)
	if err != nil {
		return 0, err
	}
	need := HeaderLen + bodyTotal
	if off < 0 {
		return 0, fmt.Errorf("ike: message offset %d is negative", off)
	}
	avail := len(buf) - off
	if avail < need {
		return 0, fmt.Errorf("ike: message needs %d bytes but buffer has %d", need, avail)
	}
	return m.writeValidated(buf, off), nil
}

// ReadFrom parses a complete IKEv2 message from data.
func (m *Message) ReadFrom(data []byte) error {
	if err := m.Header.ReadFrom(data); err != nil {
		return err
	}
	if int(m.Header.Length) > len(data) {
		return ErrLengthMismatch
	}
	if m.Header.Length < HeaderLen {
		return ErrHeaderTooShort
	}
	m.Payloads = nil
	nextType := m.Header.NextPayload
	off := HeaderLen
	end := int(m.Header.Length)
	for nextType != 0 && off < end {
		if len(m.Payloads) >= MaxPayloads {
			return ErrTooManyPayloads
		}
		if off+GenericHeaderLen > end {
			return ErrTruncated
		}
		var gh GenericHeader
		if err := gh.ReadFrom(data[off:]); err != nil {
			return err
		}
		if gh.Length < GenericHeaderLen {
			return ErrPayloadTooShort
		}
		payloadEnd := off + int(gh.Length)
		if payloadEnd > end {
			return ErrTruncated
		}
		bodyData := data[off+GenericHeaderLen : payloadEnd]
		payload, err := decodePayload(nextType, bodyData)
		switch {
		case err == nil:
			// The payload parsed whole.
		case isItemRejected(err):
			// RFC 7296 Section 3.3.6: one refused proposal or transform is dropped, and
			// the other proposals and transforms are processed as usual. The payload
			// carries what survived, so the message stands.
		case errors.Is(err, ErrUnknownPayload):
			// RFC 7296 Section 3.2: unknown type with critical bit set must reject.
			// Section 2.5 puts the one-octet payload type in the answering Notify, so
			// the error carries it out to the caller that builds that Notify.
			if gh.Critical {
				return &unsupportedCritError{PayloadType: nextType}
			}
			payload = &payloadRaw{PayloadType: nextType, Data: bodyData}
		default:
			return err
		}
		if sk, ok := payload.(*PayloadSK); ok {
			sk.InnerNextPayload = gh.NextPayload
			// RFC 5282 Section 5.1 ends the associated data at "the last octet of
			// the Payload Header of the Encrypted Payload", which is the octet
			// before this one. The loop has already walked every payload in front
			// of this one, so this offset is the only place the span is known.
			sk.DataOffset = off + GenericHeaderLen
		}
		m.Payloads = append(m.Payloads, PayloadEntry{
			Payload:  payload,
			Critical: gh.Critical,
		})
		nextType = gh.NextPayload
		off = payloadEnd
	}
	return nil
}
