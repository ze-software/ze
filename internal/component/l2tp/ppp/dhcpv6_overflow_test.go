// Design: docs/research/l2tpv2-ze-integration.md -- DHCPv6-PD codec for BNG PPP sessions
// RFC: standards/rfc/short/rfc3633.md -- DHCPv6 Prefix Delegation (IA_PD / IA_Prefix)
//
// VALIDATES: the DHCPv6 reply writer is capacity-checked -- a reply that would
// overflow the fixed reply buffer is dropped (error, not truncated, no panic),
// a reply that fits the buffer exactly is written whole, and the DUID length
// the writer checks is the length it writes.
// PREVENTS: an oversized DHCPv6 reply panicking with a slice-bounds error
// inside the reply encoder (spec-fixit-fixed-buffer-overflow, AC-2/AC-3).
package ppp

import (
	"bytes"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

// TestDHCPv6ReplyOversizedRejected drives the real service entry point
// (handleDHCPv6 -> handleSolicit) with a server DUID larger than the fixed
// reply buffer. Without the bound this panics inside the encoder; with it,
// the service returns an error and no bytes, and the DHCPv6 server loop logs
// the error and skips the send.
func TestDHCPv6ReplyOversizedRejected(t *testing.T) {
	svc := newIPv6Service(iPv6ServiceConfig{})

	// A server DUID whose ID alone exceeds the reply buffer.
	hugeServerID := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: make([]byte, dhcpv6ReplyOctetsMax+100)}
	client := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{1, 2, 3, 4, 5, 6}}
	msg, err := parseDHCPv6(buildSolicit([3]byte{1, 2, 3}, client, 0x11223344))
	if err != nil {
		t.Fatal(err)
	}
	alloc := func() (netip.Prefix, bool) { return netip.MustParsePrefix("2001:db8:abcd::/56"), true }

	var (
		resp     []byte
		didPanic bool
	)
	func() {
		defer func() {
			if recover() != nil {
				didPanic = true
			}
		}()
		resp, err = svc.handleDHCPv6(msg, hugeServerID, alloc)
	}()

	if didPanic {
		t.Fatal("handleDHCPv6 panicked on an oversized reply; the bound is missing")
	}
	if !errors.Is(err, errDHCPv6BufferTooSmall) {
		t.Fatalf("oversized reply must return errDHCPv6BufferTooSmall, got %v", err)
	}
	if resp != nil {
		t.Fatalf("oversized reply must not be returned, got %d bytes", len(resp))
	}
	if !strings.Contains(err.Error(), "needs") {
		t.Errorf("error must name the required length, got %v", err)
	}
}

// writeFixedReply writes one Reply with a lease IA_PD and a NoPrefixAvail
// IA_PD into buf and returns what the writer answers.
func writeFixedReply(buf []byte) ([]byte, error) {
	server := DHCPv6DUID{Type: DUIDTypeLL, HWType: 1, ID: []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}}
	client := DHCPv6DUID{Type: DUIDTypeLLT, HWType: 1, Time: 0x12345678, ID: []byte{1, 2, 3, 4, 5, 6}}
	w := dhcpv6Reply{buf: buf}
	w.header(DHCPv6Reply, [3]byte{0x01, 0x02, 0x03}, &server, &client)
	start := w.openIAPD(0x11223344, 1800, 2880)
	w.iaPrefix(netip.MustParsePrefix("2001:db8:1234::/56"), 3600, 7200)
	w.closeIAPD(start)
	w.statusIAPD(7, D6StatusNoPrefixAvail, poolExhaustedStatusMessage)
	return w.bytes()
}

// TestDHCPv6ReplyBytesUnchanged proves the capacity check changes no byte of
// a reply that fits: a reply that fills its buffer to the last octet is
// written whole and equal to the same reply written with room to spare, and
// the same reply is refused, with no bytes, when the buffer is one octet
// short of it (AC-3 + drift guard).
func TestDHCPv6ReplyBytesUnchanged(t *testing.T) {
	roomy, err := writeFixedReply(make([]byte, dhcpv6ReplyOctetsMax))
	if err != nil {
		t.Fatalf("a reply that fits errored: %v", err)
	}
	exact, err := writeFixedReply(make([]byte, len(roomy)))
	if err != nil {
		t.Fatalf("a reply filling its buffer exactly errored: %v", err)
	}
	if !bytes.Equal(exact, roomy) {
		t.Fatalf("the exactly-fitting reply %x differs from the roomy one %x", exact, roomy)
	}
	short, err := writeFixedReply(make([]byte, len(roomy)-1))
	if !errors.Is(err, errDHCPv6BufferTooSmall) {
		t.Fatalf("a reply one octet too long for its buffer = %v, want errDHCPv6BufferTooSmall", err)
	}
	if short != nil {
		t.Fatalf("a refused reply returned %d bytes", len(short))
	}
}

// TestDHCPv6LenMatchesBuildAllDUIDTypes pins duidOptionLen, the length the
// writer checks before it writes a DUID option, to the octets writeDUIDOption
// writes, across every DUID type, since duidLen mirrors writeDUID's type
// switch and a mismatch would let the writer mis-size the buffer.
func TestDHCPv6LenMatchesBuildAllDUIDTypes(t *testing.T) {
	duids := map[string]DHCPv6DUID{
		"LLT":     {Type: DUIDTypeLLT, HWType: 1, Time: 42, ID: []byte{1, 2, 3, 4}},
		"EN":      {Type: DUIDTypeEN, EnterpriseNum: 99, ID: []byte{5, 6}},
		"LL":      {Type: DUIDTypeLL, HWType: 1, ID: []byte{7, 8, 9, 10, 11, 12}},
		"unknown": {Type: 99, ID: []byte{13, 14, 15}},
	}
	for name, duid := range duids {
		t.Run(name, func(t *testing.T) {
			buf := make([]byte, 1024)
			if got, want := duidOptionLen(&duid), writeDUIDOption(buf, D6OptServerID, &duid); got != want {
				t.Fatalf("duidOptionLen=%d but writeDUIDOption wrote %d", got, want)
			}
		})
	}
}
