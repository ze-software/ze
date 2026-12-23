// Related: attr.go -- DecodeVSAs, Packet.VSAs and DecodeVSA

package radius

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// packedVSA builds one Vendor-Specific value that holds each sub-attribute.
func packedVSA(vendorID uint32, subs ...VSA) []byte {
	raw := binary.BigEndian.AppendUint32(nil, vendorID)
	for _, sub := range subs {
		raw = append(raw, sub.VendorType, byte(2+len(sub.Value)))
		raw = append(raw, sub.Value...)
	}
	return raw
}

// collectVSAs reads the whole walk: the sub-attributes and the number of errors.
func collectVSAs(p *Packet) (subs []VSA, failures int) {
	for sub, err := range p.VSAs() {
		if err != nil {
			failures++
			continue
		}
		subs = append(subs, sub)
	}
	return subs, failures
}

// VALIDATES: every sub-attribute of a packed Vendor-Specific attribute is read,
// in order, with its own type and value, an empty one included.
// PREVENTS: the decoder returning the first sub-attribute and dropping the rest.
func TestVSAsYieldsEverySubAttribute(t *testing.T) {
	want := []VSA{
		{VendorMicrosoft, MSPrimaryDNSServer, []byte{192, 0, 2, 1}},
		{VendorMicrosoft, 99, nil},
		{VendorMicrosoft, MSSecondaryDNSServer, []byte{192, 0, 2, 2}},
		{VendorMikrotik, MikrotikRateLimit, []byte("10M/5M")},
	}
	got, failures := collectVSAs(&Packet{Attrs: []Attr{
		{Type: AttrVendorSpecific, Value: packedVSA(VendorMicrosoft, want[:3]...)},
		{Type: AttrVendorSpecific, Value: packedVSA(VendorMikrotik, want[3])},
	}})
	if failures != 0 {
		t.Fatalf("a well-formed packet yielded %d errors", failures)
	}
	if len(got) != len(want) {
		t.Fatalf("read %d sub-attributes, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].VendorID != want[i].VendorID || got[i].VendorType != want[i].VendorType {
			t.Errorf("sub-attribute %d is %d/%d, want %d/%d", i,
				got[i].VendorID, got[i].VendorType, want[i].VendorID, want[i].VendorType)
		}
		if !bytes.Equal(got[i].Value, want[i].Value) {
			t.Errorf("sub-attribute %d holds % x, want % x", i, got[i].Value, want[i].Value)
		}
	}
}

// VALIDATES: a malformed sub-attribute is refused, ends its own attribute and
// leaves the next Vendor-Specific attribute readable.
// PREVENTS: a wrong Vendor length being read past, or hiding another attribute.
func TestVSAsRefusesAMalformedSubAttribute(t *testing.T) {
	first := VSA{VendorMicrosoft, MSPrimaryDNSServer, []byte{192, 0, 2, 1}}
	next := VSA{VendorMikrotik, MikrotikRateLimit, []byte("10M")}
	for _, tc := range []struct {
		name string
		tail []byte
	}{
		{"one stray octet", []byte{7}},
		{"length zero", []byte{7, 0, 1, 1}},
		{"length one", []byte{7, 1, 1, 1}},
		{"length past the end", []byte{7, 6, 0, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, failures := collectVSAs(&Packet{Attrs: []Attr{
				{Type: AttrVendorSpecific, Value: append(packedVSA(VendorMicrosoft, first), tc.tail...)},
				{Type: AttrVendorSpecific, Value: packedVSA(VendorMikrotik, next)},
			}})
			if failures != 1 {
				t.Fatalf("yielded %d errors, want 1", failures)
			}
			if len(got) != 2 {
				t.Fatalf("read %d sub-attributes, want the first and the next attribute's: %+v", len(got), got)
			}
			if got[1].VendorID != VendorMikrotik {
				t.Fatalf("the attribute after the malformed one was lost: %+v", got)
			}
		})
	}
}

// VALIDATES: an attribute with no room for one sub-attribute is an error.
// PREVENTS: an empty walk that a caller reads as "nothing was asked for".
func TestDecodeVSAsRefusesAnAttributeWithNoSubAttribute(t *testing.T) {
	for _, raw := range [][]byte{nil, {0, 0, 1}, {0, 0, 1, 55}, {0, 0, 1, 55, 7}} {
		failures := 0
		for sub, err := range DecodeVSAs(raw) {
			if err == nil {
				t.Errorf("% x yielded %+v", raw, sub)
			}
			failures++
		}
		if failures != 1 {
			t.Errorf("% x yielded %d results, want one error", raw, failures)
		}
	}
}

// VALIDATES: DecodeVSA refuses an attribute holding a second sub-attribute.
// PREVENTS: a caller of the single form losing the second one in silence.
func TestDecodeVSARefusesASecondSubAttribute(t *testing.T) {
	sub := VSA{VendorMicrosoft, MSPrimaryDNSServer, []byte{192, 0, 2, 1}}
	if _, _, _, err := DecodeVSA(packedVSA(VendorMicrosoft, sub)); err != nil {
		t.Fatalf("one sub-attribute refused: %v", err)
	}
	if _, _, _, err := DecodeVSA(packedVSA(VendorMicrosoft, sub, sub)); err == nil {
		t.Fatal("two sub-attributes were accepted, and the second one was dropped")
	}
}

// FuzzDecodeRADIUSVSAs feeds arbitrary octets into the decoder every reader of
// a server's Vendor-Specific attributes runs.
//
// VALIDATES: the walk never panics, and what it yields accounts for every octet
// of the attribute, or ends with exactly one error.
// PREVENTS: a crafted Vendor length that escapes the buffer or skips octets.
func FuzzDecodeRADIUSVSAs(f *testing.F) {
	for _, seed := range radiusVSASeeds() {
		f.Add(seed)
	}
	f.Add(packedVSA(VendorMicrosoft, VSA{VendorType: 28, Value: []byte{1, 2, 3, 4}}, VSA{VendorType: 7}))
	f.Fuzz(func(t *testing.T, data []byte) {
		read, failures := vsaVendorIDLen, 0
		for sub, err := range DecodeVSAs(data) {
			if failures != 0 {
				t.Fatal("the walk went on after an error")
			}
			if err != nil {
				failures++
				continue
			}
			read += subAttributeHeaderLen + len(sub.Value)
		}
		if failures == 0 && read != len(data) {
			t.Fatalf("a walk without error read %d of %d octets", read, len(data))
		}
	})
}

// VALIDATES: an error names the vendor of the attribute when the four Vendor-Id
// octets are present, and no vendor when they are not.
// PREVENTS: a reader that must refuse one vendor's malformed attribute taking it
// for an attribute of no vendor and skipping it.
func TestDecodeVSAsErrorNamesTheVendor(t *testing.T) {
	for _, tc := range []struct {
		name   string
		raw    []byte
		vendor uint32
	}{
		{"no octet", nil, 0},
		{"three octets", []byte{0, 0, 1}, 0},
		{"Vendor-Id alone", []byte{0, 0, 1, 55}, VendorMicrosoft},
		{"no Vendor length", []byte{0, 0, 1, 55, 7}, VendorMicrosoft},
		{"value cut short", []byte{0, 0, 1, 55, 7, 6, 0, 0}, VendorMicrosoft},
		{"another vendor", []byte{0, 0, 0, 9, 7, 6, 0, 0}, VendorCisco},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failures := 0
			for sub, err := range DecodeVSAs(tc.raw) {
				if err == nil {
					t.Fatalf("yielded %+v", sub)
				}
				failures++
				if sub.VendorID != tc.vendor {
					t.Errorf("the error names vendor %d, want %d", sub.VendorID, tc.vendor)
				}
				if sub.VendorType != 0 || sub.Value != nil {
					t.Errorf("the error carries a sub-attribute: %+v", sub)
				}
			}
			if failures != 1 {
				t.Fatalf("yielded %d errors, want 1", failures)
			}
		})
	}
}
