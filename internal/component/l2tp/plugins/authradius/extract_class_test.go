// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- RADIUS attribute extraction
// Related: extract.go -- extractClass

package l2tpauthradius

import (
	"bytes"
	"testing"

	"github.com/ze-software/ze/internal/component/radius"
)

// TestExtractAuthMetadataKeepsClass checks that every Class of an Access-Accept
// reaches AuthMetadata unchanged and in order, out of the packet's buffer.
// VALIDATES: AC-34 -- two Class attributes, one not UTF-8, are kept as octets
// in the Access-Accept's order; a Class-only Access-Accept still yields
// metadata; an Access-Accept with no Class yields none.
// PREVENTS: a Class dropped, reordered, read as text, or aliasing the receive
// buffer the next packet overwrites.
func TestExtractAuthMetadataKeepsClass(t *testing.T) {
	first, second := []byte("bill:42"), []byte{0xff, 0xfe, 0x00, 0x80}
	resp := &radius.Packet{Code: radius.CodeAccessAccept, Attrs: []radius.Attr{
		{Type: radius.AttrClass, Value: first},
		{Type: radius.AttrFilterID, Value: []byte("10mbit")},
		{Type: radius.AttrClass, Value: second},
	}}
	meta := extractAuthMetadata(resp, "alice")
	if meta == nil {
		t.Fatal("an Access-Accept carrying Class yielded no metadata")
	}
	want := [][]byte{[]byte("bill:42"), {0xff, 0xfe, 0x00, 0x80}}
	if len(meta.Class) != len(want) {
		t.Fatalf("Class values: got %d, want %d", len(meta.Class), len(want))
	}
	for i := range want {
		if !bytes.Equal(meta.Class[i], want[i]) {
			t.Fatalf("Class %d: got %x, want %x", i, meta.Class[i], want[i])
		}
	}
	// The packet's buffer is reused for the next packet: the kept values
	// MUST be copies.
	first[0], second[0] = 'X', 0x00
	if !bytes.Equal(meta.Class[0], want[0]) || !bytes.Equal(meta.Class[1], want[1]) {
		t.Fatalf("Class values alias the packet buffer: %x", meta.Class)
	}

	only := extractAuthMetadata(&radius.Packet{Code: radius.CodeAccessAccept, Attrs: []radius.Attr{
		{Type: radius.AttrClass, Value: []byte{0x01}},
	}}, "bob")
	if only == nil || len(only.Class) != 1 || !bytes.Equal(only.Class[0], []byte{0x01}) {
		t.Fatalf("a Class-only Access-Accept: got %+v, want metadata holding its one Class", only)
	}

	none := extractAuthMetadata(&radius.Packet{Code: radius.CodeAccessAccept, Attrs: []radius.Attr{
		{Type: radius.AttrFilterID, Value: []byte("10mbit")},
	}}, "carol")
	if none == nil {
		t.Fatal("an Access-Accept with a Filter-Id yielded no metadata")
	}
	if none.Class != nil {
		t.Fatalf("an Access-Accept with no Class: got Class %x, want none", none.Class)
	}
}
