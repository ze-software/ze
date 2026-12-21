//go:build linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the AH state Ze installs for OSPFv3
// Related: ipsec_wire_integration_linux_test.go -- the bench, and the test's own AH code
//
// VALIDATES: what Linux does with the AH states buildIPsecSA writes: the AH
// header it sends, the ICV it computes, and the AH packets it accepts and
// discards.
// PREVENTS: an RFC 4302 claim that rests on reading back what Ze installed.
package ospf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestAHHeaderOnTheWire sends three OSPF datagrams through the AH state of each
// integrity algorithm Ze installs and reads the AH headers off the wire. The
// anti-replay window is off, so no receiver service explains a field.
func TestAHHeaderOnTheWire(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4302-2.3-1 positive -- the Reserved field of every AH header sent under sha1, sha256, sha384 and sha512 is zero on the wire
	// RFC requirement: RFC4302-2.5-1 positive -- three datagrams sent on one new SA carry Sequence Numbers 1, 2 and 3
	// RFC requirement: RFC4302-2.5-2 positive -- with the anti-replay window off, every AH packet carries the Sequence Number field, holding the SA's count and covered by the ICV
	// RFC requirement: RFC4302-2.6-1 positive -- the AH header is 24, 32, 40 and 48 octets for ICVs of 12, 16, 24 and 32 octets, the smallest multiple of 8 octets (IPv6) that holds each one
	// RFC requirement: RFC4302-3.3.3.2.2-3 positive -- under the four HMAC algorithms Ze installs, whose documents (RFC 2404, RFC 4868) require no implicit packet padding, the ICV is the HMAC of the packet as sent and not of the packet zero-padded to the hash's block size
	for _, tc := range []struct {
		algorithm string
		octets    int // the AH header length, ICV and padding included
	}{
		{ipsecAuthSHA1, 24},
		{ipsecAuthSHA256, 32},
		{ipsecAuthSHA384, 40},
		{ipsecAuthSHA512, 48},
	} {
		t.Run(tc.algorithm, func(t *testing.T) {
			spec := wireAHConfig(0)
			spec.AuthAlgo, spec.AuthKey = tc.algorithm, hexKey(ipsecAuthKeyLen[tc.algorithm])
			w := newIPsecWire(t, spec)
			sa := wireSAFrom(spec)
			for seq := range uint32(3) {
				payload := wirePayload("sent " + strconv.Itoa(int(seq)))
				w.send(payload)
				ah := w.awaitAH()
				if ah.spi != wireSPI {
					t.Fatalf("SPI = %#x, want %#x", ah.spi, wireSPI)
				}
				if ah.next != ospfv3transport.Protocol {
					t.Fatalf("Next Header = %d, want OSPF", ah.next)
				}
				if ah.reserved != 0 {
					t.Errorf("Reserved = %#x, want zero", ah.reserved)
				}
				if ah.seq != seq+1 {
					t.Errorf("Sequence Number = %d, want %d", ah.seq, seq+1)
				}
				if ah.octets != tc.octets {
					t.Errorf("the AH header is %d octets, want %d", ah.octets, tc.octets)
				}
				// The payload starts where Payload Len says the header ends, so the
				// stated length is the length on the wire.
				if !bytes.Equal(ah.payload(), payload) {
					t.Fatalf("the packet after the AH header is %x, want %x", ah.payload(), payload)
				}
				requireUnpaddedICV(t, &sa, &ah)
			}
		})
	}
}

// requireUnpaddedICV recomputes the ICV over the packet as sent, and shows that
// zero padding to the hash's block size would have given another one.
func requireUnpaddedICV(t *testing.T, sa *wireSA, ah *wireAH) {
	t.Helper()
	got := ah.icv(sa.auth.icv)
	if want := sa.ahICV(ah.packet, ah.at); !bytes.Equal(got, want) {
		t.Fatalf("ICV = %x, want %x", got, want)
	}
	block := sa.auth.hash().BlockSize()
	short := len(ah.packet) % block
	if short == 0 {
		t.Fatalf("the packet is %d octets, a multiple of the %d-octet block, so padding could not show", len(ah.packet), block)
	}
	padded := append(bytes.Clone(ah.packet), make([]byte, block-short)...)
	if bytes.Equal(got, sa.ahICV(padded, ah.at)) {
		t.Fatal("the ICV is the one of the zero-padded packet")
	}
}

// TestAHICVZeroesMutableFields checks both sides of the ICV computation. The
// datagram Ze's end sends carries a nonzero traffic class and hop limit and a
// Hop-by-Hop header with one option that may change in transit and one that may
// not (RFC 8200 Section 4.2, the third-highest-order bit of the option type).
func TestAHICVZeroesMutableFields(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4302-3.3.3.1-1 positive -- the ICV Linux sends is the HMAC of the packet with the traffic class, flow label, hop limit, mutable Hop-by-Hop option data and ICV field set to zero and every other octet as sent, and it accepts a packet whose traffic class, flow label and hop limit changed after the ICV was computed; an OSPFv3 datagram carries no Routing header, so no mutable but predictable field arises
	// RFC requirement: RFC4302-3.3.3.1-1 negative -- a packet whose source address, an immutable field, changed after the ICV was computed is discarded
	spec := wireAHConfig(0)
	w := newIPsecWire(t, spec)
	sa := wireSAFrom(spec)

	const (
		optionMutable   = 0x3e // RFC 4727 Section 5.2 experimental, may change en route
		optionImmutable = 0x1e // the same option with the change bit clear
	)
	hopByHop := []byte{0, 0, optionMutable, 1, 0xaa, optionImmutable, 1, 0xbb}
	if err := unix.SetsockoptString(w.ospfFD, unix.IPPROTO_IPV6, unix.IPV6_HOPOPTS, string(hopByHop)); err != nil {
		t.Fatalf("add a Hop-by-Hop header to what the socket sends: %v", err)
	}
	w.send(wirePayload("mutable"))
	const at = wireIPv6Octets + 8
	packet := w.awaitSent("AH packet after a Hop-by-Hop header", func(packet []byte) bool {
		return packet[6] == 0 && packet[wireIPv6Octets] == unix.IPPROTO_AH
	})
	if class := uint8(binary.BigEndian.Uint16(packet[0:2]) >> 4); class != wireSentClass {
		t.Fatalf("traffic class on the wire = %#x, want %#x", class, wireSentClass)
	}
	if packet[7] != wireSentHops {
		t.Fatalf("hop limit on the wire = %d, want %d", packet[7], wireSentHops)
	}
	if !bytes.Equal(packet[wireIPv6Octets+1:at], hopByHop[1:]) {
		t.Fatalf("Hop-by-Hop header on the wire = %x, want %x after the Next Header", packet[wireIPv6Octets:at], hopByHop)
	}
	ah := w.parseAH(packet, at)
	input := bytes.Clone(packet)
	input[wireIPv6Octets+4] = 0 // the mutable option's data
	if want := sa.ahICV(input, at); !bytes.Equal(ah.icv(sa.auth.icv), want) {
		t.Fatalf("ICV = %x, want %x", ah.icv(sa.auth.icv), want)
	}

	sent := wireHeader{src: wirePeer, dst: wireGroup, class: 0xc0, hops: 64, flow: 0x12345}
	changed := wirePayload("changed in transit")
	transit := sa.protect(t, sent, 1, changed)
	binary.BigEndian.PutUint32(transit[0:4], 6<<28|0x28<<20|0x54321)
	transit[7] = 3
	w.requireDelivered("an AH packet whose mutable fields changed in transit", transit, changed)

	moved := wirePayload("source changed")
	forged := sa.protect(t, sent, 2, moved)
	forged[23] ^= 1
	w.requireDiscarded("an AH packet whose source address changed in transit", forged, moved, wireStatForged)
	last := wirePayload("after")
	w.requireDelivered("a valid AH packet", sa.protect(t, sent, 3, last), last)
}

// TestAHSequenceNumberVerification drives the receiver with the anti-replay
// window the replay-window leaf enables, and the sender beside it.
func TestAHSequenceNumberVerification(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4302-2.5-3 positive -- one installed AH state both generates Sequence Numbers from 1 upward on what it sends and verifies them on what it receives, discarding a replayed one
	// RFC requirement: RFC4302-3.4.3-3 positive -- with a 64-packet window, a validly authenticated packet that repeats a Sequence Number already received, or falls left of the window, is discarded and counted as a sequence error
	// RFC requirement: RFC4302-3.4.3-3 negative -- a Sequence Number not seen before is accepted inside the window and to its right
	spec := wireAHConfig(64)
	w := newIPsecWire(t, spec)
	sa := wireSAFrom(spec)

	for want := range uint32(2) {
		w.send(wirePayload("generated"))
		if ah := w.awaitAH(); ah.seq != want+1 {
			t.Fatalf("sent Sequence Number = %d, want %d", ah.seq, want+1)
		}
	}

	for _, step := range []struct {
		name   string
		seq    uint32
		accept bool
	}{
		{"first", 1, true},
		{"repeat of the first", 1, false},
		{"right of the window", 100, true},
		{"inside the window", 70, true},
		{"repeat inside the window", 70, false},
		{"repeat of the right edge", 100, false},
		{"left of the window", 10, false},
		{"next", 101, true},
	} {
		// Each packet has its own payload and a valid ICV, so only the Sequence
		// Number can refuse it.
		payload := wirePayload(step.name)
		packet := sa.protect(t, wireTo(wireGroup), step.seq, payload)
		if step.accept {
			w.requireDelivered(step.name, packet, payload)
			continue
		}
		w.requireDiscarded(step.name, packet, payload, wireStatReplayed)
	}
}

// TestAHReceiveCounterStartsAtZero reads the kernel's receive packet counter
// for an SA with anti-replay enabled, and shows a new SA forgets the old count.
func TestAHReceiveCounterStartsAtZero(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4302-3.4.3-2 positive -- with anti-replay enabled, the kernel's receive packet counter is zero when the SA is established and Sequence Number 1 is accepted; after the counter reached 500, establishing the SA again sets it to zero and Sequence Number 1 is accepted again
	spec := wireAHConfig(32)
	w := newIPsecWire(t, spec)
	sa := wireSAFrom(spec)
	for _, round := range []string{"established", "established again"} {
		if got := wireReceiveCounter(t); got != 0 {
			t.Fatalf("%s: receive packet counter = %d, want 0", round, got)
		}
		for _, seq := range []uint32{1, 500} {
			payload := wirePayload(round + " " + strconv.Itoa(int(seq)))
			w.requireDelivered(string(bytes.TrimRight(payload, "\x00")), sa.protect(t, wireTo(wireGroup), seq, payload), payload)
		}
		if got := wireReceiveCounter(t); got != 500 {
			t.Fatalf("%s: receive packet counter = %d after Sequence Number 500", round, got)
		}
		w.inst.onInterfaceDown(w.zeIndex, wireName)
		w.up()
	}
}

// wireReceiveCounter is the kernel's highest received Sequence Number on the
// ff02::5 state.
func wireReceiveCounter(t *testing.T) uint32 {
	t.Helper()
	states, err := netlink.XfrmStateList(netlink.FAMILY_V6)
	if err != nil {
		t.Fatalf("list the installed states: %v", err)
	}
	for i := range states {
		state := &states[i]
		if state.Spi != wireSPI || !state.Dst.Equal(wireGroup.AsSlice()) {
			continue
		}
		if state.Replay == nil {
			t.Fatal("the kernel reported no replay state for the ff02::5 SA")
		}
		return state.Replay.Seq
	}
	t.Fatal("the ff02::5 SA is not installed")
	return 0
}

// TestAHInboundSALookup gives the group SA and the unicast SA one SPI and two
// keys, so the key that verifies a packet says which SA the kernel chose.
func TestAHInboundSALookup(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	dp := requireXFRM(t)
	// RFC requirement: RFC4302-2.4-2 positive -- an AH packet to a multicast group is mapped to the SA whose SPI and destination match it, from two different sources, because each SA Ze installs names a destination and no source
	// RFC requirement: RFC4302-2.4-3 positive -- a group SA and a unicast SA that share one SPI and hold different keys each verify the packets sent to their own destination
	// RFC requirement: RFC4302-2.4-3 negative -- a packet authenticated with the other SA's key is discarded, in both directions of the collision
	// RFC requirement: RFC4302-2.4-4 positive -- over the SAD Ze installs, whose entries all match on SPI and destination, the kernel's lookup answers as the ordered search would: the entry for the packet's destination when one exists, and a discard counted as no SA when only entries for other destinations hold the SPI
	spec := wireAHConfig(0)
	w := newIPsecWire(t, spec)
	unicast := spec
	unicast.AuthKey = hexKeyOf("5e", 32)
	groupSA, unicastSA := wireSAFrom(spec), wireSAFrom(unicast)

	if err := dp.RemoveSA(wireSPI, wireZe.AsSlice(), dataplane.ProtoAH); err != nil {
		t.Fatalf("remove the unicast SA the installer keyed like the group's: %v", err)
	}
	if err := dp.InstallSA(buildIPsecSA(w.zeIndex, wireZe, dataplane.SADirIn, unicast)); err != nil {
		t.Fatalf("install a unicast SA under the group's SPI and its own key: %v", err)
	}
	if err := dp.RemoveSA(wireSPI, ospfv3transport.AllDRouters.AsSlice(), dataplane.ProtoAH); err != nil {
		t.Fatalf("remove the AllDRouters SA: %v", err)
	}

	other := wireTo(wireGroup)
	other.src = netip.MustParseAddr("fe80::3")
	for _, step := range []struct {
		name    string
		sa      wireSA
		header  wireHeader
		counter string // empty when the packet MUST be delivered
	}{
		{"group key to the group", groupSA, wireTo(wireGroup), ""},
		{"group key to the group from another source", groupSA, other, ""},
		{"unicast key to the unicast address", unicastSA, wireTo(wireZe), ""},
		{"unicast key to the group", unicastSA, wireTo(wireGroup), wireStatForged},
		{"group key to the unicast address", groupSA, wireTo(wireZe), wireStatForged},
		{"the SPI to a destination no SA names", groupSA, wireTo(ospfv3transport.AllDRouters), wireStatNoSA},
		{"group key to the group again", groupSA, wireTo(wireGroup), ""},
	} {
		payload := wirePayload(step.name)
		packet := step.sa.protect(t, step.header, 1, payload)
		if step.counter == "" {
			w.requireDelivered(step.name, packet, payload)
			continue
		}
		w.requireDiscarded(step.name, packet, payload, step.counter)
	}
}

// TestAHDiscardsFragments offers AH a datagram as IP fragments. Each lone
// fragment carries a complete, validly authenticated AH datagram, so the
// fragment fields are the only reason to refuse it.
func TestAHDiscardsFragments(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4302-3.4.1-1 positive -- a valid AH datagram that arrives with MORE FRAGMENTS set, or with a nonzero OFFSET, and is not completed never reaches OSPF and its reassembly fails
	// RFC requirement: RFC4302-3.4.1-1 negative -- the same SA delivers a datagram whose fragments all arrive, because AH then sees it whole
	shortenReassembly(t)
	spec := wireAHConfig(0)
	w := newIPsecWire(t, spec)
	sa := wireSAFrom(spec)
	header := wireTo(wireGroup)
	// Every fragment but the last holds a multiple of 8 octets: 32 of AH and 56.
	datagram := func(tag string, seq uint32) (body, payload []byte) {
		payload = append(wirePayload(tag), 0, 0, 0, 0)
		return sa.protect(t, header, seq, payload)[wireIPv6Octets:], payload
	}

	whole, wholePayload := datagram("complete set", 1)
	w.inject(wireFragment(header, 1, 0, true, whole[:48]))
	w.requireDelivered("a datagram whose two fragments arrived", wireFragment(header, 1, 48, false, whole[48:]), wholePayload)

	failed := wireReassemblyFailures(t)
	first, firstPayload := datagram("more fragments", 2)
	last, lastPayload := datagram("nonzero offset", 3)
	w.refused = append(w.refused, firstPayload, lastPayload)
	w.inject(wireFragment(header, 2, 0, true, first))
	w.inject(wireFragment(header, 3, 8, false, last))
	deadline := time.Now().Add(2 * wireWait)
	for wireReassemblyFailures(t) < failed+2 {
		if got, _ := w.wireRead(w.ospfFD, 5*time.Millisecond); got != nil {
			w.received(got)
		}
		if time.Now().After(deadline) {
			t.Fatalf("reassembly failures rose by %d, want 2: the kernel still holds a lone fragment", wireReassemblyFailures(t)-failed)
		}
	}
	after := wirePayload("after")
	w.requireDelivered("a valid AH packet", sa.protect(t, header, 4, after), after)
}

// shortenReassembly makes the kernel give up a fragment queue after one second.
//
// IPv6 has two reassembly queues, each with its own timeout of 60 seconds. On a kernel
// with CONFIG_XFRM_FRAGMENT_GUARD, a policy that names a protocol, as Ze's do, moves the
// fragments to the netfilter queue (deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch,
// xfrm6_fragment_gather). Any other kernel uses the IPv6 queue. Both count an expired
// queue as Ip6ReasmFails (include/net/ipv6_frag.h, ip6frag_expire_frag_queue).
func shortenReassembly(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("/proc/sys/net/ipv6/ip6frag_time", []byte("1"), 0o644); err != nil {
		t.Fatalf("shorten the IPv6 reassembly timeout: %v", err)
	}
	// A kernel without netfilter's queue has no such file, and cannot use that queue.
	err := os.WriteFile("/proc/sys/net/netfilter/nf_conntrack_frag6_timeout", []byte("1"), 0o644)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("shorten the netfilter reassembly timeout: %v", err)
	}
}

// wireFragment builds one IPv6 fragment of an AH datagram (RFC 8200 Section 4.5).
func wireFragment(h wireHeader, id uint32, offset uint16, more bool, data []byte) []byte {
	body := make([]byte, 8, 8+len(data))
	body[0] = unix.IPPROTO_AH
	if more {
		offset |= 1
	}
	binary.BigEndian.PutUint16(body[2:4], offset)
	binary.BigEndian.PutUint32(body[4:8], id)
	return wireIPv6(h, unix.IPPROTO_FRAGMENT, append(body, data...))
}

// wireReassemblyFailures reads Ip6ReasmFails, which the kernel advances for each
// IPv6 datagram it gives up reassembling.
func wireReassemblyFailures(t *testing.T) uint64 {
	t.Helper()
	raw, err := os.ReadFile("/proc/net/snmp6")
	if err != nil {
		t.Fatalf("read the IPv6 counters: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "Ip6ReasmFails" {
			continue
		}
		count, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			t.Fatalf("parse Ip6ReasmFails: %v", err)
		}
		return count
	}
	t.Fatal("/proc/net/snmp6 carries no Ip6ReasmFails")
	return 0
}

// TestAHCoversTheUnfragmentedDatagram sends an OSPF datagram larger than the
// link carries, so the host has to fragment what it sends.
func TestAHCoversTheUnfragmentedDatagram(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)
	// RFC requirement: RFC4302-A2-2 positive -- for a datagram the host sends in fragments, the AH header is inside the first fragment and its ICV is the HMAC of the whole datagram with no Fragment header and AH as the base header's Next Header
	spec := wireAHConfig(0)
	w := newIPsecWire(t, spec)
	sa := wireSAFrom(spec)
	payload := bytes.Repeat([]byte{0x5a}, 2500)
	w.send(payload)

	var datagram []byte
	fragments := 0
	for more := true; more; fragments++ {
		packet := w.awaitSent("IPv6 fragment", func(packet []byte) bool { return packet[6] == unix.IPPROTO_FRAGMENT })
		fragment := packet[wireIPv6Octets:]
		if fragment[0] != unix.IPPROTO_AH {
			t.Fatalf("fragment %d: Next Header = %d, want AH", fragments, fragment[0])
		}
		if datagram == nil {
			datagram = bytes.Clone(packet[:wireIPv6Octets])
		}
		field := binary.BigEndian.Uint16(fragment[2:4])
		if have := len(datagram) - wireIPv6Octets; int(field&^7) != have {
			t.Fatalf("fragment %d starts at offset %d, want %d", fragments, field&^7, have)
		}
		datagram = append(datagram, fragment[8:]...)
		more = field&1 != 0
	}
	if fragments < 2 {
		t.Fatalf("the datagram left in %d fragment, so the host fragmented nothing", fragments)
	}
	binary.BigEndian.PutUint16(datagram[4:6], uint16(len(datagram)-wireIPv6Octets))
	datagram[6] = unix.IPPROTO_AH
	ah := w.parseAH(datagram, wireIPv6Octets)
	if !bytes.Equal(ah.payload(), payload) {
		t.Fatalf("the fragments carry %d octets after the AH header, want the %d sent", len(ah.payload()), len(payload))
	}
	if want := sa.ahICV(datagram, wireIPv6Octets); !bytes.Equal(ah.icv(sa.auth.icv), want) {
		t.Fatalf("ICV = %x, want %x over the datagram without a Fragment header", ah.icv(sa.auth.icv), want)
	}
}
