// Design: docs/architecture/wire/attributes.md — path attribute encoding
// RFC: standards/rfc/short/rfc4271.md — path attribute TLV iteration (Section 4.3)
// Related: span.go — SpanIndex, the built-once index a base carries

package attribute

import (
	"encoding/binary"
)

// AttrIterator iterates over concatenated path attribute wire bytes.
// Zero-allocation: returns []byte views into the underlying buffer.
//
// Wire format (RFC 4271 Section 4.3):
//
//	+---------------------------+
//	|   Flags (1 octet)         |
//	+---------------------------+
//	|   Type Code (1 octet)     |
//	+---------------------------+
//	|   Length (1 or 2 octets)  |  <- 2 octets if Extended Length flag set
//	+---------------------------+
//	|   Value (variable)        |
//	+---------------------------+
//
// Example usage:
//
//	iter := NewAttrIterator(data)
//	for typeCode, flags, value, ok := iter.Next(); ok; typeCode, flags, value, ok = iter.Next() {
//	    // value is []byte - use directly
//	    // process attribute
//	}
type AttrIterator struct {
	data   []byte
	offset int
}

// NewAttrIterator creates an iterator over path attribute wire bytes.
//
// The iterator does not copy data - it returns []byte slices into the original buffer.
// Caller must not modify the buffer while iterating.
func NewAttrIterator(data []byte) AttrIterator {
	return AttrIterator{
		data:   data,
		offset: 0,
	}
}

// Next returns the next attribute.
//
// Returns:
//   - typeCode: attribute type code (ORIGIN=1, AS_PATH=2, etc.)
//   - flags: attribute flags byte
//   - value: []byte slice of attribute value in the buffer
//   - ok: false when iteration is complete or on malformed data
//
// The value is a view into the original buffer - do not modify.
func (it *AttrIterator) Next() (typeCode AttributeCode, flags AttributeFlags, value []byte, ok bool) {
	if it.offset >= len(it.data) {
		return 0, 0, nil, false
	}

	// Need at least 3 bytes for header (flags + code + 1-byte length)
	if it.offset+3 > len(it.data) {
		return 0, 0, nil, false
	}

	flags = AttributeFlags(it.data[it.offset])
	typeCode = AttributeCode(it.data[it.offset+1])

	// RFC 4271: Extended Length flag (bit 4) means 2-byte length
	var length int
	var hdrLen int
	if flags&FlagExtLength == 0 {
		length = int(it.data[it.offset+2])
		hdrLen = 3
	} else {
		if it.offset+4 > len(it.data) {
			return 0, 0, nil, false // malformed
		}
		length = int(binary.BigEndian.Uint16(it.data[it.offset+2:]))
		hdrLen = 4
	}

	// Validate we have enough data
	valueStart := it.offset + hdrLen
	if valueStart+length > len(it.data) {
		return 0, 0, nil, false // malformed
	}

	value = it.data[valueStart : valueStart+length]
	it.offset = valueStart + length

	return typeCode, flags, value, true
}

// Reset resets the iterator to the beginning.
func (it *AttrIterator) Reset() {
	it.offset = 0
}

// Find searches for an attribute by type code.
// Returns the value bytes and true if found, or nil and false if not found.
// Consumes the iterator up to (and including) the found attribute.
func (it *AttrIterator) Find(code AttributeCode) ([]byte, bool) {
	for typeCode, _, value, ok := it.Next(); ok; typeCode, _, value, ok = it.Next() {
		if typeCode == code {
			return value, true
		}
	}
	return nil, false
}

// Count returns the total number of attributes without consuming the iterator.
// Resets the iterator position after counting.
func (it *AttrIterator) Count() int {
	savedOffset := it.offset
	it.offset = 0

	count := 0
	for _, _, _, ok := it.Next(); ok; _, _, _, ok = it.Next() {
		count++
	}

	it.offset = savedOffset
	return count
}

// AttrFind locates the first attribute with the given type code in path attribute wire bytes.
// Returns header start offset, flags, value subslice, and whether the attribute was found.
// Zero allocation — standalone function with no pointer receiver, no escape path.
// Use this instead of NewAttrIterator + Find when only a single lookup is needed.
//
// This is for a caller holding BARE attribute bytes with no base. A caller that has an
// AttributesWire should ask its index instead (Has, GetRaw): the index is already built,
// answers absence from a presence bit, and takes no lock. AttrFind stays because forcing a
// base on a caller that has none would be coupling for its own sake.
func AttrFind(data []byte, code AttributeCode) (hdrStart int, flags AttributeFlags, value []byte, found bool) {
	offset := 0
	for offset+3 <= len(data) {
		f := AttributeFlags(data[offset])
		tc := AttributeCode(data[offset+1])

		var length, hdrLen int
		if f&FlagExtLength == 0 {
			length = int(data[offset+2])
			hdrLen = 3
		} else {
			if offset+4 > len(data) {
				return 0, 0, nil, false
			}
			length = int(binary.BigEndian.Uint16(data[offset+2:]))
			hdrLen = 4
		}

		valueStart := offset + hdrLen
		if valueStart+length > len(data) {
			return 0, 0, nil, false
		}

		if tc == code {
			return offset, f, data[valueStart : valueStart+length], true
		}

		offset = valueStart + length
	}
	return 0, 0, nil, false
}

// Remaining returns the number of bytes not yet consumed.
func (it *AttrIterator) Remaining() int {
	return len(it.data) - it.offset
}

// Offset returns the current position in the buffer.
func (it *AttrIterator) Offset() int {
	return it.offset
}
