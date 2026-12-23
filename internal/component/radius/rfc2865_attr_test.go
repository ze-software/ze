package radius

import (
	"bytes"
	"crypto/md5" //nolint:gosec // Testing RFC 2865 MD5-based encoding
	"testing"
)

func TestEncodeUserPassword(t *testing.T) {
	secret := []byte("testing123")
	var auth [AuthenticatorLen]byte
	copy(auth[:], "0123456789abcdef")

	password := []byte("mypassword")
	encoded, err := EncodeUserPassword(password, secret, auth)
	if err != nil {
		t.Fatal(err)
	}

	// RFC requirement: RFC2865-5.2-2 positive -- the encoded User-Password is padded to a
	// multiple of 16 octets.
	// RFC 2865 Section 5.2: result must be multiple of 16 bytes.
	if len(encoded)%16 != 0 {
		t.Errorf("encoded length %d not multiple of 16", len(encoded))
	}

	// Verify we can decode it back by reversing the XOR.
	h := md5.New() //nolint:gosec // Testing RFC 2865
	h.Write(secret)
	h.Write(auth[:])
	block := h.Sum(nil)

	decoded := make([]byte, len(encoded))
	for i := range 16 {
		decoded[i] = encoded[i] ^ block[i]
	}

	// RFC requirement: RFC2865-5.2-1 positive -- reversing the first block with MD5(S+RA)
	// recovers the plaintext, confirming the c[0] = p[0] XOR MD5(S+RA) chain.
	// First 10 bytes should be "mypassword", rest should be zero padding.
	if string(decoded[:10]) != "mypassword" {
		t.Errorf("decoded first block: got %q, want %q", decoded[:10], "mypassword")
	}
	for i := 10; i < 16; i++ {
		if decoded[i] != 0 {
			t.Errorf("decoded[%d] = %d, want 0 (padding)", i, decoded[i])
		}
	}
}

func TestEncodeUserPasswordEmpty(t *testing.T) {
	secret := []byte("secret")
	var auth [AuthenticatorLen]byte

	encoded, err := EncodeUserPassword(nil, secret, auth)
	if err != nil {
		t.Fatal(err)
	}
	// RFC requirement: RFC2865-5.2-2 positive -- an empty password still pads up to the
	// 16-octet minimum block.
	if len(encoded) != 16 {
		t.Errorf("empty password should pad to 16 bytes, got %d", len(encoded))
	}
}

// TestEncodeUserPasswordMultiBlock pins the RFC 2865 Section 5.2 chain across a block
// boundary: b1 = MD5(S+RA), c(1) = p1 XOR b1, b2 = MD5(S+c(1)), c(2) = p2 XOR b2.
//
// The expected ciphertext is built here from the RFC's own recipe, not by calling
// EncodeUserPassword. A length check alone cannot see the chain: keying the second
// block on MD5(S+RA) instead of MD5(S+c(1)) still produces 32 octets.
func TestEncodeUserPasswordMultiBlock(t *testing.T) {
	secret := []byte("secret")
	var auth [AuthenticatorLen]byte
	copy(auth[:], "authenticator123")

	// 20-char password needs 2 blocks (32 bytes).
	password := []byte("12345678901234567890")
	encoded, err := EncodeUserPassword(password, secret, auth)
	if err != nil {
		t.Fatal(err)
	}

	// RFC requirement: RFC2865-5.2-2 positive -- a 20-octet password pads up to the next
	// multiple of 16 (32 octets).
	if len(encoded) != 32 {
		t.Fatalf("20-byte password should produce 32 bytes, got %d", len(encoded))
	}

	padded := make([]byte, 32)
	copy(padded, password)

	b1 := md5.Sum(append(append([]byte(nil), secret...), auth[:]...)) //nolint:gosec // Testing RFC 2865
	want := make([]byte, 32)
	for i := range 16 {
		want[i] = padded[i] ^ b1[i]
	}

	// b2 keys on c(1), the ciphertext of the first block, never on the Request
	// Authenticator again. This is the whole difference the test exists to see.
	b2 := md5.Sum(append(append([]byte(nil), secret...), want[:16]...)) //nolint:gosec // Testing RFC 2865
	for i := range 16 {
		want[16+i] = padded[16+i] ^ b2[i]
	}

	// RFC requirement: RFC2865-5.2-1 positive -- a password spanning two blocks is XOR-chained
	// into a full 2-block ciphertext (c[i] = p[i] XOR MD5(S+c[i-1])), byte for byte against a
	// chain the test computes itself.
	if !bytes.Equal(encoded, want) {
		t.Errorf("2-block ciphertext = % x, want % x", encoded, want)
	}

	// A second block keyed on MD5(S+RA) would repeat b1, so state plainly that the two
	// block keys differ for this fixture: without that, the assertion above could be
	// satisfied by an encoder that never chains.
	if bytes.Equal(b1[:], b2[:]) {
		t.Fatal("fixture is vacuous: MD5(S+RA) and MD5(S+c(1)) collided")
	}
}

func TestEncodeCHAPPassword(t *testing.T) {
	response := make([]byte, 16)
	for i := range response {
		response[i] = byte(i)
	}

	val := EncodeCHAPPassword(42, response)

	// RFC 2865 Section 5.3: 1-byte Ident + 16-byte response = 17 bytes.
	if len(val) != 17 {
		t.Fatalf("CHAP-Password length: got %d, want 17", len(val))
	}
	if val[0] != 42 {
		t.Errorf("CHAP identifier: got %d, want 42", val[0])
	}
	if !bytes.Equal(val[1:], response) {
		t.Error("CHAP response mismatch")
	}
}

func TestEncodeMSCHAPv2Response(t *testing.T) {
	peerChallenge := make([]byte, 16)
	ntResponse := make([]byte, 24)
	for i := range peerChallenge {
		peerChallenge[i] = byte(i)
	}
	for i := range ntResponse {
		ntResponse[i] = byte(i + 100)
	}

	vsaValue, err := EncodeMSCHAP2Response(7, peerChallenge, ntResponse)
	if err != nil {
		t.Fatal(err)
	}

	// VSA attribute value: VendorID(4=311) + VendorType(1=25) + VendorLength(1=52) + Value(50) = 56.
	if len(vsaValue) != 56 {
		t.Fatalf("VSA value length: got %d, want 56", len(vsaValue))
	}

	vendorID, vendorType, value, err := DecodeVSA(vsaValue)
	if err != nil {
		t.Fatal(err)
	}
	if vendorID != VendorMicrosoft {
		t.Errorf("vendor ID: got %d, want %d", vendorID, VendorMicrosoft)
	}
	if vendorType != MSCHAP2Response {
		t.Errorf("vendor type: got %d, want %d", vendorType, MSCHAP2Response)
	}

	// Value: Ident(1) + Flags(1) + PeerChallenge(16) + Reserved(8) + Response(24) = 50.
	if len(value) != 50 {
		t.Fatalf("MS-CHAP2-Response value length: got %d, want 50", len(value))
	}
	if value[0] != 7 {
		t.Errorf("ident: got %d, want 7", value[0])
	}
	if value[1] != 0 {
		t.Errorf("flags: got %d, want 0", value[1])
	}
	if !bytes.Equal(value[2:18], peerChallenge) {
		t.Error("peer challenge mismatch")
	}
	if !bytes.Equal(value[26:50], ntResponse) {
		t.Error("NT response mismatch")
	}
}

func TestEncodeMSCHAP2ResponseBadSizes(t *testing.T) {
	_, err := EncodeMSCHAP2Response(0, make([]byte, 15), make([]byte, 24))
	if err == nil {
		t.Error("expected error for 15-byte peer challenge")
	}

	_, err = EncodeMSCHAP2Response(0, make([]byte, 16), make([]byte, 23))
	if err == nil {
		t.Error("expected error for 23-byte NT response")
	}
}

func TestEncodeVSARoundTrip(t *testing.T) {
	data := []byte("test-value")
	encoded, err := EncodeVSA(12345, 99, data)
	if err != nil {
		t.Fatal(err)
	}

	vendorID, vendorType, value, err := DecodeVSA(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if vendorID != 12345 {
		t.Errorf("vendor ID: got %d, want 12345", vendorID)
	}
	if vendorType != 99 {
		t.Errorf("vendor type: got %d, want 99", vendorType)
	}
	if !bytes.Equal(value, data) {
		t.Error("value mismatch")
	}
}

// VALIDATES: AC-14 -- EncodeVSA and DecodeVSA are inverses on the same octets
// (the Vendor-Specific attribute value) and Packet.EncodeTo writes one Type and
// one Length octet for an Attr holding EncodeVSA's output.
// PREVENTS: double-writing Type(26)+Length when a caller puts EncodeVSA,
// EncodeMSCHAP2Response, or EncodeMSCHAPChallenge directly into an Attr.Value.
func TestEncodeDecodeVSAInverse(t *testing.T) {
	cases := []struct {
		name       string
		vendorID   uint32
		vendorType uint8
		payload    []byte
	}{
		{"short", VendorCisco, CiscoAVPair, []byte("subscriber:sub-qos-policy-in=gold")},
		{"empty", VendorMikrotik, MikrotikRateLimit, []byte{}},
		{"max-payload", VendorMicrosoft, MSCHAPChallenge, bytes.Repeat([]byte{0xAB}, maxVSAValueLen)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := EncodeVSA(tc.vendorID, tc.vendorType, tc.payload)
			if err != nil {
				t.Fatalf("EncodeVSA: %v", err)
			}
			wantValLen := 6 + len(tc.payload)
			if len(encoded) != wantValLen {
				t.Fatalf("encoded length: got %d, want %d", len(encoded), wantValLen)
			}

			// Direct inverse: DecodeVSA reads the exact octets EncodeVSA produced.
			gotVendor, gotType, gotVal, err := DecodeVSA(encoded)
			if err != nil {
				t.Fatalf("DecodeVSA(EncodeVSA): %v", err)
			}
			if gotVendor != tc.vendorID || gotType != tc.vendorType || !bytes.Equal(gotVal, tc.payload) {
				t.Fatalf("DecodeVSA = (%d, %d, %x), want (%d, %d, %x)",
					gotVendor, gotType, gotVal, tc.vendorID, tc.vendorType, tc.payload)
			}

			// Wire round-trip: Packet.EncodeTo writes exactly ONE outer Type and Length.
			pkt := &Packet{
				Code:       CodeAccessRequest,
				Identifier: 1,
				Attrs:      []Attr{{Type: AttrVendorSpecific, Value: encoded}},
			}
			buf := make([]byte, MaxPacketLen)
			n, err := pkt.EncodeTo(buf, 0)
			if err != nil {
				t.Fatalf("Packet.EncodeTo: %v", err)
			}
			wantPktLen := HeaderLen + 2 + len(encoded)
			if n != wantPktLen {
				t.Fatalf("wire packet length: got %d, want %d", n, wantPktLen)
			}
			if buf[HeaderLen] != AttrVendorSpecific {
				t.Errorf("outer Type: got %d, want %d", buf[HeaderLen], AttrVendorSpecific)
			}
			if int(buf[HeaderLen+1]) != 2+len(encoded) {
				t.Errorf("outer Length: got %d, want %d", buf[HeaderLen+1], 2+len(encoded))
			}
			if !bytes.Equal(buf[HeaderLen+2:n], encoded) {
				t.Error("wire attribute value does not match EncodeVSA output")
			}

			decoded, err := Decode(buf[:n])
			if err != nil {
				t.Fatalf("Packet Decode: %v", err)
			}
			raw := decoded.FindAttr(AttrVendorSpecific)
			if !bytes.Equal(raw, encoded) {
				t.Fatalf("decoded Attr.Value = %x, want %x", raw, encoded)
			}
			gotVendor, gotType, gotVal, err = DecodeVSA(raw)
			if err != nil {
				t.Fatalf("DecodeVSA after wire Decode: %v", err)
			}
			if gotVendor != tc.vendorID || gotType != tc.vendorType || !bytes.Equal(gotVal, tc.payload) {
				t.Fatalf("wire round-trip = (%d, %d, %x), want (%d, %d, %x)",
					gotVendor, gotType, gotVal, tc.vendorID, tc.vendorType, tc.payload)
			}
		})
	}

	// Reject a payload that would make the outer RADIUS attribute exceed MaxAttrLen (255).
	if _, err := EncodeVSA(VendorMicrosoft, MSCHAPChallenge, make([]byte, maxVSAValueLen+1)); err == nil {
		t.Errorf("EncodeVSA accepted payload of %d octets (> maxVSAValueLen %d)", maxVSAValueLen+1, maxVSAValueLen)
	}

	// MS-CHAP helpers return attribute values ready for AttrVendorSpecific with no slicing.
	chal := bytes.Repeat([]byte{0x11}, 16)
	vsaChal, err := EncodeMSCHAPChallenge(chal)
	if err != nil {
		t.Fatalf("EncodeMSCHAPChallenge: %v", err)
	}
	vsaResp, err := EncodeMSCHAP2Response(7, bytes.Repeat([]byte{0x22}, 16), bytes.Repeat([]byte{0x33}, 24))
	if err != nil {
		t.Fatalf("EncodeMSCHAP2Response: %v", err)
	}
	pkt := &Packet{
		Code:       CodeAccessRequest,
		Identifier: 2,
		Attrs: []Attr{
			{Type: AttrVendorSpecific, Value: vsaChal},
			{Type: AttrVendorSpecific, Value: vsaResp},
		},
	}
	buf := make([]byte, MaxPacketLen)
	n, err := pkt.EncodeTo(buf, 0)
	if err != nil {
		t.Fatalf("MS-CHAP Packet.EncodeTo: %v", err)
	}
	decoded, err := Decode(buf[:n])
	if err != nil {
		t.Fatalf("MS-CHAP Packet Decode: %v", err)
	}
	vsas := decoded.FindAllAttr(AttrVendorSpecific)
	if len(vsas) != 2 {
		t.Fatalf("decoded VSA count: got %d, want 2", len(vsas))
	}
	vid, vtype, gotChal, err := DecodeVSA(vsas[0])
	if err != nil || vid != VendorMicrosoft || vtype != MSCHAPChallenge || !bytes.Equal(gotChal, chal) {
		t.Fatalf("decoded MS-CHAP-Challenge = (%d, %d, %x, %v), want (%d, %d, %x, nil)",
			vid, vtype, gotChal, err, VendorMicrosoft, MSCHAPChallenge, chal)
	}
	vid, vtype, gotResp, err := DecodeVSA(vsas[1])
	if err != nil || vid != VendorMicrosoft || vtype != MSCHAP2Response || len(gotResp) != 50 {
		t.Fatalf("decoded MS-CHAP2-Response = (%d, %d, len=%d, %v), want (%d, %d, len=50, nil)",
			vid, vtype, len(gotResp), err, VendorMicrosoft, MSCHAP2Response)
	}
}

// VALIDATES: an integer attribute is written most significant octet first, and
// a value of 3 or of 5 octets is one the RFC does not allow.
// PREVENTS: an integer read from a value that does not hold one.
func TestIntegerAttributeIsFourOctets(t *testing.T) {
	value := AttrUint32(0x01020304)
	if want := []byte{1, 2, 3, 4}; !bytes.Equal(value, want) {
		t.Errorf("AttrUint32 wrote %x, want %x", value, want)
	}
	for _, tc := range []struct {
		value   []byte
		invalid bool
	}{
		{value, false},
		{value[:3], true},
		{append(value[:4:4], 5), true},
	} {
		answer := &Packet{Code: CodeAccessAccept, Attrs: []Attr{{Type: AttrSessionTimeout, Value: tc.value}}}
		attr, _, invalid := answer.InvalidAttributeLength()
		if invalid != tc.invalid {
			t.Errorf("a Session-Timeout of %d octets: invalid = %v, want %v", len(tc.value), invalid, tc.invalid)
		}
		if invalid && !bytes.Equal(attr.Value, tc.value) {
			t.Errorf("the attribute reported holds %x, want %x", attr.Value, tc.value)
		}
	}
}
