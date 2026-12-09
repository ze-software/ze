package ppp

import (
	"encoding/binary"
	"net/netip"
	"testing"
)

func testServerID() DHCPv6DUID {
	return DHCPv6DUID{Type: DUIDTypeEN, EnterpriseNum: 12345, ID: []byte{0x01, 0x02}}
}

// parsedIAPD is one IA_PD of a parsed message, decoded for assertions: its
// IAID and its IA Prefix, nil when it carries none.
type parsedIAPD struct {
	IAID   uint32
	Prefix *DHCPv6IAPrefix
}

// soleIAPD decodes the one IA_PD msg carries, nil when it carries none. A
// message carrying several IA_PDs, or an IA_PD carrying several IA Prefixes,
// fails the test: the assertions that call it expect one of each at most.
func soleIAPD(t *testing.T, msg *dHCPv6Message) *parsedIAPD {
	t.Helper()
	var found *parsedIAPD
	for pd := range msg.iaPDs() {
		if found != nil {
			t.Fatalf("message carries more than one IA_PD")
		}
		found = &parsedIAPD{IAID: pd.IAID()}
		for prefix := range pd.Prefixes() {
			if found.Prefix != nil {
				t.Fatalf("IA_PD %d carries more than one IA Prefix", found.IAID)
			}
			found.Prefix = &prefix
		}
	}
	return found
}

// writeTestLeaseReply writes the Advertise or Reply that answers msg's IA_PD
// with prefix and Ze's default lifetimes, through the reply writer the server
// uses.
func writeTestLeaseReply(t *testing.T, msgType uint8, msg *dHCPv6Message, server DHCPv6DUID, prefix netip.Prefix) []byte {
	t.Helper()
	var buf [dhcpv6ReplyOctetsMax]byte
	w := dhcpv6Reply{buf: buf[:]}
	w.header(msgType, msg.TransactionID, &server, msg.ClientID)
	start := w.openIAPD(soleIAPD(t, msg).IAID, 302400, 483840)
	w.iaPrefix(prefix, 604800, 2592000)
	w.closeIAPD(start)
	wire, err := w.bytes()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func buildSolicit(txnID [3]byte, clientID DHCPv6DUID, iaid uint32) []byte { //nolint:unparam // test helper keeps param for symmetry with buildRenew/buildRelease
	var buf [512]byte
	off := 0

	// Message header: type(1) + txn-id(3)
	buf[off] = DHCPv6Solicit
	copy(buf[off+1:off+4], txnID[:])
	off += 4

	// Client ID option
	duidBytes := encodeDUID(clientID)
	binary.BigEndian.PutUint16(buf[off:], D6OptClientID)
	binary.BigEndian.PutUint16(buf[off+2:], uint16(len(duidBytes)))
	off += 4
	copy(buf[off:], duidBytes)
	off += len(duidBytes)

	// IA_PD option (empty, just IAID + T1 + T2)
	binary.BigEndian.PutUint16(buf[off:], D6OptIAPD)
	binary.BigEndian.PutUint16(buf[off+2:], 12) // len: 4+4+4
	off += 4
	binary.BigEndian.PutUint32(buf[off:], iaid)
	off += 4
	binary.BigEndian.PutUint32(buf[off:], 0) // T1
	off += 4
	binary.BigEndian.PutUint32(buf[off:], 0) // T2
	off += 4

	return buf[:off]
}

func buildRenew(txnID [3]byte, clientID, serverID DHCPv6DUID, iaid uint32) []byte { //nolint:unparam // test helper keeps param for symmetry with buildSolicit/buildRelease
	var buf [512]byte
	off := 0

	buf[off] = DHCPv6Renew
	copy(buf[off+1:off+4], txnID[:])
	off += 4

	duidBytes := encodeDUID(clientID)
	binary.BigEndian.PutUint16(buf[off:], D6OptClientID)
	binary.BigEndian.PutUint16(buf[off+2:], uint16(len(duidBytes)))
	off += 4
	copy(buf[off:], duidBytes)
	off += len(duidBytes)

	srvBytes := encodeDUID(serverID)
	binary.BigEndian.PutUint16(buf[off:], D6OptServerID)
	binary.BigEndian.PutUint16(buf[off+2:], uint16(len(srvBytes)))
	off += 4
	copy(buf[off:], srvBytes)
	off += len(srvBytes)

	binary.BigEndian.PutUint16(buf[off:], D6OptIAPD)
	binary.BigEndian.PutUint16(buf[off+2:], 12)
	off += 4
	binary.BigEndian.PutUint32(buf[off:], iaid)
	off += 4
	binary.BigEndian.PutUint32(buf[off:], 0)
	off += 4
	binary.BigEndian.PutUint32(buf[off:], 0)
	off += 4

	return buf[:off]
}

// buildRelease writes a Release for the IA_PD iaid. RFC 9915 Section 18.2.7:
// "The leases to be released MUST be included in the IAs." A valid lease adds
// its IA_Prefix; an invalid one writes the IA with no lease.
func buildRelease(txnID [3]byte, clientID, serverID DHCPv6DUID, iaid uint32, lease netip.Prefix) []byte {
	var buf [512]byte
	off := 0

	buf[off] = DHCPv6Release
	copy(buf[off+1:off+4], txnID[:])
	off += 4

	duidBytes := encodeDUID(clientID)
	binary.BigEndian.PutUint16(buf[off:], D6OptClientID)
	binary.BigEndian.PutUint16(buf[off+2:], uint16(len(duidBytes)))
	off += 4
	copy(buf[off:], duidBytes)
	off += len(duidBytes)

	srvBytes := encodeDUID(serverID)
	binary.BigEndian.PutUint16(buf[off:], D6OptServerID)
	binary.BigEndian.PutUint16(buf[off+2:], uint16(len(srvBytes)))
	off += 4
	copy(buf[off:], srvBytes)
	off += len(srvBytes)

	iapdLen := 12
	if lease.IsValid() {
		iapdLen += 4 + 25 // IA_Prefix header + pref(4) valid(4) len(1) prefix(16)
	}
	binary.BigEndian.PutUint16(buf[off:], D6OptIAPD)
	binary.BigEndian.PutUint16(buf[off+2:], uint16(iapdLen))
	off += 4
	binary.BigEndian.PutUint32(buf[off:], iaid)
	off += 4
	binary.BigEndian.PutUint32(buf[off:], 0)
	off += 4
	binary.BigEndian.PutUint32(buf[off:], 0)
	off += 4
	if lease.IsValid() {
		binary.BigEndian.PutUint16(buf[off:], D6OptIAPrefix)
		binary.BigEndian.PutUint16(buf[off+2:], 25)
		off += 4
		binary.BigEndian.PutUint32(buf[off:], 0) // preferred lifetime
		binary.BigEndian.PutUint32(buf[off+4:], 0)
		buf[off+8] = uint8(lease.Bits())
		address := lease.Addr().As16()
		copy(buf[off+9:off+25], address[:])
		off += 25
	}

	return buf[:off]
}

func encodeDUID(d DHCPv6DUID) []byte {
	var buf [64]byte
	binary.BigEndian.PutUint16(buf[0:], d.Type)
	off := 2
	switch d.Type {
	case DUIDTypeEN:
		binary.BigEndian.PutUint32(buf[off:], d.EnterpriseNum)
		off += 4
		copy(buf[off:], d.ID)
		off += len(d.ID)
	case DUIDTypeLL:
		binary.BigEndian.PutUint16(buf[off:], d.HWType)
		off += 2
		copy(buf[off:], d.ID)
		off += len(d.ID)
	}
	return buf[:off]
}

func TestParseDHCPv6Solicit(t *testing.T) {
	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	txn := [3]byte{0x12, 0x34, 0x56}
	pkt := buildSolicit(txn, clientDUID, 1)

	msg, err := parseDHCPv6(pkt)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != DHCPv6Solicit {
		t.Errorf("type = %d, want %d", msg.Type, DHCPv6Solicit)
	}
	if msg.TransactionID != txn {
		t.Errorf("txn = %x, want %x", msg.TransactionID, txn)
	}
	if msg.ClientID == nil {
		t.Fatal("client ID not parsed")
	}
	if soleIAPD(t, msg) == nil {
		t.Fatal("IA_PD not parsed")
	}
	if soleIAPD(t, msg).IAID != 1 {
		t.Errorf("IAID = %d, want 1", soleIAPD(t, msg).IAID)
	}
}

func TestDHCPv6SolicitReply(t *testing.T) {
	srv := testServerID()
	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	txn := [3]byte{0x12, 0x34, 0x56}

	solicit := buildSolicit(txn, clientDUID, 1)
	msg, err := parseDHCPv6(solicit)
	if err != nil {
		t.Fatal(err)
	}

	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")
	reply, err := parseDHCPv6(writeTestLeaseReply(t, DHCPv6Advertise, msg, srv, prefix))
	if err != nil {
		t.Fatal(err)
	}
	if reply.Type != DHCPv6Advertise {
		t.Errorf("reply type = %d, want %d", reply.Type, DHCPv6Advertise)
	}
	if reply.TransactionID != txn {
		t.Errorf("reply txn = %x, want %x", reply.TransactionID, txn)
	}
	if reply.ServerID == nil {
		t.Fatal("server ID missing in reply")
	}
	if soleIAPD(t, reply) == nil {
		t.Fatal("IA_PD missing in reply")
	}
	if soleIAPD(t, reply).IAID != 1 {
		t.Errorf("reply IAID = %d, want 1", soleIAPD(t, reply).IAID)
	}
	if soleIAPD(t, reply).Prefix == nil {
		t.Fatal("IA_Prefix missing in reply")
	}
	if soleIAPD(t, reply).Prefix.Prefix != prefix {
		t.Errorf("prefix = %s, want %s", soleIAPD(t, reply).Prefix.Prefix, prefix)
	}
}

func TestDHCPv6NoPrefixAvail(t *testing.T) {
	srv := testServerID()
	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	txn := [3]byte{0xab, 0xcd, 0xef}

	var buf [dhcpv6ReplyOctetsMax]byte
	w := dhcpv6Reply{buf: buf[:]}
	w.header(DHCPv6Reply, txn, &srv, &clientDUID)
	w.statusCode(D6StatusNoPrefixAvail, "pool exhausted")
	wire, err := w.bytes()
	if err != nil {
		t.Fatal(err)
	}

	reply, err := parseDHCPv6(wire)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Type != DHCPv6Reply {
		t.Errorf("type = %d, want %d", reply.Type, DHCPv6Reply)
	}
	if reply.StatusCode == nil {
		t.Fatal("status code missing")
	}
	if *reply.StatusCode != D6StatusNoPrefixAvail {
		t.Errorf("status = %d, want %d", *reply.StatusCode, D6StatusNoPrefixAvail)
	}
}

func TestDHCPv6RenewReply(t *testing.T) {
	srv := testServerID()
	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	txn := [3]byte{0x11, 0x22, 0x33}

	renew := buildRenew(txn, clientDUID, srv, 1)
	msg, err := parseDHCPv6(renew)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != DHCPv6Renew {
		t.Errorf("type = %d, want %d", msg.Type, DHCPv6Renew)
	}

	prefix := netip.MustParsePrefix("2001:db8:abcd::/48")
	reply, err := parseDHCPv6(writeTestLeaseReply(t, DHCPv6Reply, msg, srv, prefix))
	if err != nil {
		t.Fatal(err)
	}
	if reply.Type != DHCPv6Reply {
		t.Errorf("type = %d, want %d", reply.Type, DHCPv6Reply)
	}
	if soleIAPD(t, reply) == nil || soleIAPD(t, reply).Prefix == nil {
		t.Fatal("prefix missing in renew reply")
	}
	if soleIAPD(t, reply).Prefix.Prefix != prefix {
		t.Errorf("prefix = %s, want %s", soleIAPD(t, reply).Prefix.Prefix, prefix)
	}
}

func TestDHCPv6ReleaseHandling(t *testing.T) {
	clientDUID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	srv := testServerID()
	txn := [3]byte{0x44, 0x55, 0x66}

	release := buildRelease(txn, clientDUID, srv, 1, netip.Prefix{})
	msg, err := parseDHCPv6(release)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != DHCPv6Release {
		t.Errorf("type = %d, want %d", msg.Type, DHCPv6Release)
	}
	if soleIAPD(t, msg) == nil {
		t.Fatal("IA_PD missing in release")
	}
}

func TestParseDHCPv6TooShort(t *testing.T) {
	_, err := parseDHCPv6([]byte{1, 2})
	if err == nil {
		t.Fatal("expected error for too-short packet")
	}
}

func TestParseDHCPv6BadOptionLen(t *testing.T) {
	// Valid header but option length extends beyond packet.
	pkt := []byte{
		DHCPv6Solicit, 0x00, 0x00, 0x01,
		0x00, 0x01, 0xff, 0xff, // option 1, length 65535
	}
	_, err := parseDHCPv6(pkt)
	if err == nil {
		t.Fatal("expected error for option overrun")
	}
}
