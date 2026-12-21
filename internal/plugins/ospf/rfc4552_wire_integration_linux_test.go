//go:build linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the IPsec state and policies Ze installs for OSPFv3
// Related: ipsec_wire_integration_linux_test.go -- the bench, and the test's own AH and ESP code
//
// VALIDATES: what Linux does with OSPFv3 packets on an interface whose IPsec
// states and require-policies buildIPsecSA and buildIPsecPolicies wrote: which
// it delivers, which it discards, and where it puts the ESP header.
// PREVENTS: an OSPFv3 interface that reports IPsec and accepts a packet no
// neighbor protected.
package ospf

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestOSPFv3IPsecDiscardsWhatFailsItsChecks injects protected, unprotected and
// forged OSPFv3 packets, to the group and to the router's own address, and reads
// what reaches the OSPF socket and what Ze's end answers.
func TestOSPFv3IPsecDiscardsWhatFailsItsChecks(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC5340-4.2.2-3 positive -- on an interface with AH, with ESP, and with encrypted ESP, the OSPF packet a neighbor protected with the interface's key reaches OSPF with the IPsec header removed
	// RFC requirement: RFC5340-4.2.2-3 negative -- the same packet with a wrong ICV does not reach OSPF
	// RFC requirement: RFC4552-3-4 positive -- on an interface with AH, with ESP, and with encrypted ESP, an OSPFv3 packet that carries no AH or ESP header is discarded, to ff02::5 and to the router's own address, and no ICMPv6 error answers it
	// RFC requirement: RFC4552-3-4 negative -- on the same interface, a protected OSPFv3 packet is delivered before and after the discarded one
	// RFC requirement: RFC4552-3-5 positive -- an OSPFv3 packet whose AH or ESP ICV is wrong is discarded, and no ICMPv6 error answers it
	for _, tc := range []struct {
		name string
		spec ipsecInterfaceConfig
	}{
		// RFC requirement: RFC4302-3.4.3-4 positive -- an AH packet whose ICV does not verify is discarded and counted as a protocol error
		{"ah", wireAHConfig(0)},
		{"esp-null", wireESPConfig("")},
		// RFC requirement: RFC4552-4-3 positive -- on an interface with ESP encryption, a clear OSPFv3 packet and one protected with AH alone are discarded, to ff02::5 and to the router's own address, and no ICMPv6 error answers them
		// RFC requirement: RFC4552-4-4 positive -- on an interface with ESP encryption, a packet whose ciphertext was altered, and one encrypted under another key with a valid ICV, never reach OSPF and draw no ICMPv6 error
		{"esp-aes128", wireESPConfig(ipsecEncAES128)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newIPsecWire(t, tc.spec)
			sa := wireSAFrom(tc.spec)
			for _, header := range []wireHeader{wireTo(wireGroup), wireTo(wireZe)} {
				to := " to " + header.dst.String()
				before := wirePayload("before" + to)
				w.requireDelivered("a protected packet"+to, sa.protect(t, header, 1, before), before)

				clear := wirePayload("clear" + to)
				w.requireDiscarded("an unprotected packet"+to,
					wireIPv6(header, ospfv3transport.Protocol, clear), clear, wireStatUnprotected)

				badICV := wirePayload("bad icv" + to)
				forged := sa.protect(t, header, 2, badICV)
				if sa.ah {
					forged[wireIPv6Octets+wireAHFixed] ^= 1
				} else {
					forged[len(forged)-1] ^= 1
				}
				w.requireDiscarded("a packet with a wrong ICV"+to, forged, badICV, wireStatForged)

				if sa.encKey != nil {
					requireConfidentialityChecks(t, w, &sa, header)
				}
				after := wirePayload("after" + to)
				w.requireDelivered("a protected packet"+to, sa.protect(t, header, 5, after), after)
			}
			w.requireSilence()
		})
	}
}

// requireConfidentialityChecks injects a packet with AH and no ESP, one whose ciphertext
// was altered, and one encrypted under a key the interface does not hold.
func requireConfidentialityChecks(t *testing.T, w *ipsecWire, sa *wireSA, header wireHeader) {
	t.Helper()
	// The same SPI and authentication key, so only the protocol is wrong.
	authOnly := *sa
	authOnly.ah, authOnly.encKey = true, nil
	readable := wirePayload("ah alone to " + header.dst.String())
	w.requireDiscarded("a packet protected with AH alone", authOnly.protect(t, header, 1, readable), readable, wireStatNoSA)

	altered := wirePayload("altered to " + header.dst.String())
	packet := sa.protect(t, header, 3, altered)
	packet[wireIPv6Octets+8+16] ^= 1 // the first ciphertext octet, after SPI, sequence number and IV
	w.requireDiscarded("a packet with altered ciphertext", packet, altered, wireStatForged)

	// The ICV is valid, so only decryption stands between this packet and OSPF.
	// What the wrong key decrypts to is noise, and the kernel counts it by what
	// the noise looks like, so the assertion is that nothing at all arrives.
	wrongKey := *sa
	wrongKey.encKey = bytes.Repeat([]byte{0xee}, len(sa.encKey))
	arrived := w.accepted
	w.inject(wrongKey.protect(t, header, 4, wirePayload("wrong key")))
	valid := wirePayload("valid to " + header.dst.String())
	w.requireDelivered("a protected packet", sa.protect(t, header, 5, valid), valid)
	if got := w.accepted - arrived; got != 1 {
		t.Fatalf("%d packets reached OSPF, want only the validly encrypted one", got)
	}
}

// TestESPIsCarriedDirectlyInIP reads the ESP packet Ze's end sends, and sends
// one of the same shape back.
func TestESPIsCarriedDirectlyInIP(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4552-6-9 positive -- the OSPFv3 datagram Ze's end sends is an ESP packet whose header follows the IPv6 header directly (Next Header 50, the installed SPI, an ICV that verifies), and an ESP packet carried the same way is accepted
	for _, encryption := range []string{ipsecEncNull, ipsecEncAES128} {
		t.Run(encryption, func(t *testing.T) {
			spec := wireESPConfig(encryption)
			w := newIPsecWire(t, spec)
			sa := wireSAFrom(spec)
			w.send(wirePayload("outbound"))
			packet := w.awaitSent("packet to AllSPFRouters", func(packet []byte) bool {
				return bytes.Equal(packet[24:40], wireGroup.AsSlice())
			})
			if packet[6] != unix.IPPROTO_ESP {
				t.Fatalf("the IPv6 header is followed by protocol %d, want ESP", packet[6])
			}
			if spi := binary.BigEndian.Uint32(packet[wireIPv6Octets:]); spi != wireSPI {
				t.Fatalf("SPI = %#x, want %#x", spi, wireSPI)
			}
			end := len(packet) - sa.auth.icv
			if want := sa.mac(packet[wireIPv6Octets:end]); !bytes.Equal(packet[end:], want) {
				t.Fatalf("ICV = %x, want %x", packet[end:], want)
			}
			inbound := wirePayload("inbound")
			w.requireDelivered("an ESP packet in IPv6", sa.protect(t, wireTo(wireGroup), 1, inbound), inbound)
		})
	}
}

// TestESPHeaderPrecedesTheNextLayer sends a datagram that carries a Hop-by-Hop
// header and a Destination Options header, and walks the header chain the kernel
// put on the wire. The encryption is NULL, so what ESP carries is readable.
func TestESPHeaderPrecedesTheNextLayer(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4301-4.1-11 positive -- in a transport mode ESP packet sent over IPv6 with a Hop-by-Hop and a Destination Options header, the ESP header follows the base header and the Hop-by-Hop header, and the OSPF payload, the next layer protocol, appears only after it
	spec := wireESPConfig("")
	w := newIPsecWire(t, spec)
	sa := wireSAFrom(spec)
	padding := string([]byte{0, 0, 1, 4, 0, 0, 0, 0}) // one PadN option (RFC 8200 Section 4.2)
	for _, option := range []int{unix.IPV6_HOPOPTS, unix.IPV6_DSTOPTS} {
		if err := unix.SetsockoptString(w.ospfFD, unix.IPPROTO_IPV6, option, padding); err != nil {
			t.Fatalf("add extension header %d to what the socket sends: %v", option, err)
		}
	}
	payload := wirePayload("next layer")
	w.send(payload)
	packet := w.awaitSent("packet to AllSPFRouters", func(packet []byte) bool {
		return bytes.Equal(packet[24:40], wireGroup.AsSlice())
	})

	next, at, before := wireSkipOptions(packet, packet[6], wireIPv6Octets)
	if next != unix.IPPROTO_ESP {
		t.Fatalf("the header chain reaches protocol %d at offset %d before any ESP header", next, at)
	}
	if packet[6] != 0 || before == 0 {
		t.Fatalf("the packet starts with protocol %d and %d extension headers, want the Hop-by-Hop header first", packet[6], before)
	}
	if spi := binary.BigEndian.Uint32(packet[at:]); spi != wireSPI {
		t.Fatalf("SPI = %#x, want %#x", spi, wireSPI)
	}

	// ESP: SPI, sequence number, payload, padding, Pad Length, Next Header, ICV.
	body := packet[at+8 : len(packet)-sa.auth.icv]
	inner := body[:len(body)-2-int(body[len(body)-2])]
	next, at, after := wireSkipOptions(inner, body[len(body)-1], 0)
	if next != ospfv3transport.Protocol {
		t.Fatalf("ESP carries protocol %d, want OSPF", next)
	}
	if !bytes.Equal(inner[at:], payload) {
		t.Fatalf("ESP carries %x, want %x", inner[at:], payload)
	}
	if before+after != 2 {
		t.Fatalf("%d option headers on the wire, want the Hop-by-Hop and the Destination Options header", before+after)
	}
}

// wireSkipOptions walks the Hop-by-Hop and Destination Options headers that
// start at offset at and returns the first other protocol, where it starts, and
// how many headers it passed.
func wireSkipOptions(data []byte, next uint8, at int) (protocol uint8, offset, passed int) {
	for next == 0 || next == unix.IPPROTO_DSTOPTS {
		next, at = data[at], at+(int(data[at+1])+1)*8
		passed++
	}
	return next, at, passed
}

// TestIPsecIgnoresTheDSCP varies the DSCP on both directions of one SA.
func TestIPsecIgnoresTheDSCP(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4301-4.1-10 positive -- on transport mode AH and ESP SAs, a packet whose DSCP changed after it was protected is accepted with every DSCP tried (CS0, AF11, EF, CS6, 63), and outbound packets with different DSCPs use the one SA
	for _, spec := range []ipsecInterfaceConfig{wireAHConfig(0), wireESPConfig("")} {
		t.Run(spec.Protocol, func(t *testing.T) {
			w := newIPsecWire(t, spec)
			sa := wireSAFrom(spec)
			sent := wireTo(wireGroup)
			sent.class = 48 << 2
			for i, dscp := range []uint8{0, 10, 46, 48, 63} {
				payload := wirePayload("dscp " + string(rune('a'+i)))
				packet := sa.protect(t, sent, uint32(i+1), payload)
				binary.BigEndian.PutUint32(packet[0:4], 6<<28|uint32(dscp)<<22)
				w.requireDelivered("a packet whose DSCP changed in transit", packet, payload)
			}
			for i, dscp := range []uint8{0, 46, 63} {
				if err := unix.SetsockoptInt(w.ospfFD, unix.IPPROTO_IPV6, unix.IPV6_TCLASS, int(dscp)<<2); err != nil {
					t.Fatalf("send with DSCP %d: %v", dscp, err)
				}
				w.send(wirePayload("outbound"))
				packet := w.awaitSent("packet to AllSPFRouters", func(packet []byte) bool {
					return bytes.Equal(packet[24:40], wireGroup.AsSlice())
				})
				if got := uint8(binary.BigEndian.Uint16(packet[0:2]) >> 6 & 0x3f); got != dscp {
					t.Fatalf("DSCP on the wire = %d, want %d", got, dscp)
				}
				at := wireIPv6Octets // ESP starts with the SPI, AH holds it at offset 4
				if sa.ah {
					at += 4
				}
				if spi := binary.BigEndian.Uint32(packet[at:]); spi != wireSPI {
					t.Fatalf("DSCP %d: SPI = %#x, want %#x", dscp, spi, wireSPI)
				}
				if seq := binary.BigEndian.Uint32(packet[at+4:]); seq != uint32(i+1) {
					t.Fatalf("DSCP %d: Sequence Number = %d, want %d on the one SA", dscp, seq, i+1)
				}
			}
		})
	}
}

// TestTwoSAsWithTheSameSelectors installs a second SA beside the interface's
// own, for the same destination and the same selectors, under another SPI and
// key, and has the neighbor use one for each of two DSCPs.
func TestTwoSAsWithTheSameSelectors(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	dp := requireXFRM(t)
	// RFC requirement: RFC4552-6-11 positive -- two ESP SAs with the same selectors and destination and different SPIs and keys are both held by the kernel, and packets from one sender that alternate between them by DSCP are all accepted
	spec := wireESPConfig("")
	w := newIPsecWire(t, spec)
	second := spec
	second.SPI, second.AuthKey = wireSPI+1, hexKeyOf("7d", 32)
	if err := dp.InstallSA(buildIPsecSA(w.zeIndex, wireZe, dataplane.SADirIn, second)); err != nil {
		t.Fatalf("install a second SA with the same selectors: %v", err)
	}
	t.Cleanup(func() { _ = dp.RemoveSA(second.SPI, wireZe.AsSlice(), dataplane.ProtoESP) })

	states, err := netlink.XfrmStateList(netlink.FAMILY_V6)
	if err != nil {
		t.Fatalf("list the installed states: %v", err)
	}
	var selectors []netlink.XfrmPolicy
	for i := range states {
		if states[i].Dst.Equal(wireZe.AsSlice()) && states[i].Selector != nil {
			selectors = append(selectors, *states[i].Selector)
		}
	}
	if len(selectors) != 2 {
		t.Fatalf("the kernel holds %d SAs to %s, want 2", len(selectors), wireZe)
	}
	if !reflect.DeepEqual(selectors[0], selectors[1]) {
		t.Fatalf("the two SAs carry different selectors: %v and %v", &selectors[0], &selectors[1])
	}

	for round := range uint32(2) {
		for i, sa := range []wireSA{wireSAFrom(spec), wireSAFrom(second)} {
			header := wireTo(wireZe)
			header.class = []uint8{0, 46 << 2}[i]
			payload := wirePayload("sa " + string(rune('a'+i)) + string(rune('0'+round)))
			w.requireDelivered("a packet on one of the two SAs", sa.protect(t, header, round+1, payload), payload)
		}
	}
}
