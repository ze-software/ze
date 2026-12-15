// Design: docs/architecture/wire/buffer-writer.md — buffer-first encoding
// RFC: standards/rfc/short/rfc7296.md — Traffic Selector payloads (Section 3.13)
package wire

import (
	"encoding/binary"
	"fmt"
)

// Traffic selector types (RFC 7296 Section 3.13.1).
const (
	TSTypeIPv4AddrRange uint8 = 7
	TSTypeIPv6AddrRange uint8 = 8
)

// TrafficSelector is a single traffic selector sub-structure.
//
// Traffic Selector wire format (RFC 7296 Section 3.13.1, byte offsets):
//
//	0       1               2               4               6               8
//	+-------+---------------+---------------+---------------+---------------+
//	| Type  | IP Protocol   | Selector Len  | Start Port    | End Port      |
//	+-------+---------------+---------------+---------------+---------------+
//	| Starting Address (4 or 16 bytes)      | Ending Address (4 or 16 B)    |
//	+---------------------------------------+-------------------------------+
type TrafficSelector struct {
	TSType       uint8
	IPProtocol   uint8
	StartPort    uint16
	EndPort      uint16
	StartAddress []byte
	EndAddress   []byte
}

const tsSubHeaderLen = 4

func (ts *TrafficSelector) length() int {
	return tsSubHeaderLen + 4 + len(ts.StartAddress) + len(ts.EndAddress)
}

func (ts *TrafficSelector) WriteTo(buf []byte, off int) int {
	buf[off] = ts.TSType
	buf[off+1] = ts.IPProtocol
	slen := uint16(ts.length())
	binary.BigEndian.PutUint16(buf[off+2:], slen)
	binary.BigEndian.PutUint16(buf[off+4:], ts.StartPort)
	binary.BigEndian.PutUint16(buf[off+6:], ts.EndPort)
	n := 8
	copy(buf[off+n:], ts.StartAddress)
	n += len(ts.StartAddress)
	copy(buf[off+n:], ts.EndAddress)
	n += len(ts.EndAddress)
	return n
}

func (ts *TrafficSelector) ReadFrom(data []byte) error {
	if len(data) < 8 {
		return ErrTruncated
	}
	ts.TSType = data[0]
	ts.IPProtocol = data[1]
	slen := int(binary.BigEndian.Uint16(data[2:4]))
	if slen > len(data) || slen < 8 {
		return ErrTruncated
	}
	ts.StartPort = binary.BigEndian.Uint16(data[4:6])
	ts.EndPort = binary.BigEndian.Uint16(data[6:8])
	addrData := data[8:slen]
	if len(addrData) == 0 || len(addrData)%2 != 0 {
		return ErrTruncated
	}
	addrLen := len(addrData) / 2
	// RFC 7296 Section 3.13.1: IPv4 addresses are 4 bytes, IPv6 are 16 bytes.
	switch ts.TSType {
	case TSTypeIPv4AddrRange:
		if addrLen != 4 {
			return ErrTruncated
		}
	case TSTypeIPv6AddrRange:
		if addrLen != 16 {
			return ErrTruncated
		}
	}
	ts.StartAddress = make([]byte, addrLen)
	ts.EndAddress = make([]byte, addrLen)
	copy(ts.StartAddress, addrData[:addrLen])
	copy(ts.EndAddress, addrData[addrLen:])
	return nil
}

// PayloadTS is the Traffic Selector payload (types 44 TSi, 45 TSr).
//
// Traffic Selector payload body wire format (RFC 7296 Section 3.13, byte offsets
// after the 4-byte generic payload header):
//
//	0               1               2               3               4
//	+---------------+---------------+---------------+---------------+
//	| Number of TSs |                   RESERVED                    |
//	+---------------+---------------+---------------+---------------+
//	|                 Traffic Selectors (variable)                  |
//	+---------------------------------------------------------------+
type PayloadTS struct {
	TSPayloadType    uint8
	TrafficSelectors []TrafficSelector
}

func (p *PayloadTS) Type() uint8 { return p.TSPayloadType }

// Validate checks that the Traffic Selector payload can be encoded conformantly.
//
// RFC 7296 Section 3.13: "Number of TSs (1 octet) - Number of Traffic Selectors
// being provided." and "Traffic Selectors (variable length) - One or more
// individual Traffic Selectors."
func (p *PayloadTS) Validate() error {
	if len(p.TrafficSelectors) == 0 {
		return ErrNoTrafficSelector
	}
	if len(p.TrafficSelectors) > MaxTrafficSelectors {
		return fmt.Errorf("%w: got %d", ErrTooManyTrafficSelectors, len(p.TrafficSelectors))
	}
	total := GenericHeaderLen + 4
	for i := range p.TrafficSelectors {
		slen := p.TrafficSelectors[i].length()
		if slen > MaxPayloadLen {
			return fmt.Errorf("%w: selector %d length %d", ErrPayloadTooLarge, i, slen)
		}
		total += slen
		if total > MaxPayloadLen {
			return fmt.Errorf("%w: TS payload needs %d bytes", ErrPayloadTooLarge, total)
		}
	}
	return nil
}

// CheckedWriteTo validates the selector count, payload lengths, and remaining
// buffer capacity before writing any bytes into buf. On error, zero bytes are
// written and buf is untouched.
func (p *PayloadTS) CheckedWriteTo(buf []byte, off int) (int, error) {
	// RFC 7296 Section 3.13
	if err := p.Validate(); err != nil {
		return 0, err
	}
	need := p.Len()
	if off < 0 {
		return 0, fmt.Errorf("ike: TS payload offset %d is negative", off)
	}
	avail := len(buf) - off
	if avail < need {
		return 0, fmt.Errorf("ike: TS payload needs %d bytes but buffer has %d", need, avail)
	}
	return p.WriteTo(buf, off), nil
}

// WriteTo writes the Traffic Selector payload body into buf at off. For an
// invalid selector count (0 or >255) or insufficient buffer capacity it returns
// 0 without mutating buf.
func (p *PayloadTS) WriteTo(buf []byte, off int) int {
	// RFC 7296 Section 3.13: Number of TSs is a one-octet count holding 1..255 selectors.
	if p.Validate() != nil {
		return 0
	}
	if off < 0 {
		return 0
	}
	if len(buf)-off < p.Len() {
		return 0
	}
	buf[off] = byte(len(p.TrafficSelectors))
	// RFC 7296 Section 3.13: "RESERVED - This field MUST be sent as zero and MUST be ignored on receipt."
	buf[off+1] = 0
	buf[off+2] = 0
	buf[off+3] = 0
	n := 4
	for i := range p.TrafficSelectors {
		n += p.TrafficSelectors[i].WriteTo(buf, off+n)
	}
	return n
}

func (p *PayloadTS) Len() int {
	n := 4
	for i := range p.TrafficSelectors {
		n += p.TrafficSelectors[i].length()
	}
	return n
}

func (p *PayloadTS) ReadFrom(data []byte) error {
	if len(data) < 4 {
		return ErrTruncated
	}
	numTS := int(data[0])
	if numTS == 0 {
		return ErrNoTrafficSelector
	}
	p.TrafficSelectors = make([]TrafficSelector, 0, numTS)
	off := 4
	for range numTS {
		if off+8 > len(data) {
			return ErrTruncated
		}
		var ts TrafficSelector
		if err := ts.ReadFrom(data[off:]); err != nil {
			return err
		}
		slen := int(binary.BigEndian.Uint16(data[off+2 : off+4]))
		p.TrafficSelectors = append(p.TrafficSelectors, ts)
		off += slen
	}
	return nil
}
