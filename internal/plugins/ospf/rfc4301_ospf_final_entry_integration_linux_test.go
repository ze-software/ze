//go:build linux && integration

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- per-interface proto-89 PolicyRoleOSPFCatchAll DISCARD beneath PROTECT
// Related: ipsec_install.go -- buildIPsecCatchAll, buildIPsecPolicies, installLocked, uninstallLocked
// Related: ipsec_wire_integration_linux_test.go -- newIPsecWire, wireIPv6, wireESPConfig
//
// VALIDATES: on a live Linux XFRM kernel, OSPFv3 RFC 4552 manual keying installs
// PROTECT policies with Displaced.Role == PolicyRoleOSPFCatchAll on the interface's
// proto-89 selector, keeps those entries intact across IKE node-wide catch-all install
// and release, drops unauthenticated proto-89 packets while passing non-OSPF cleartext on
// the same interface, and leaves zero leaked policies after OSPFv3 teardown.
// PREVENTS: IKE releaseSPD removing OSPFv3 policies or catch-alls, OSPFv3 catch-alls
// blocking non-OSPF traffic on the same link, and leaked XFRM policies after teardown.
// RFC naming: untagged -- live Linux XFRM integration proof for OSPFv3 manual-key final DISCARD lifecycle and IKE release survival; RFC4301-4.4.1-3 tags live in rfc4301_ospf_final_entry_test.go
package ospf

import (
	"bytes"
	"encoding/binary"
	"net"
	"slices"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	"github.com/ze-software/ze/internal/test/userns"
)

func ikeNodeCatchAllPolicies() []dataplane.SPParams {
	any6 := &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)}
	any4 := &net.IPNet{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)}
	dirs := []dataplane.SADir{dataplane.SADirIn, dataplane.SADirOut, dataplane.SADirFwd}
	out := make([]dataplane.SPParams, 0, len(dirs)*2)
	for _, familyNet := range []*net.IPNet{any4, any6} {
		for _, dir := range dirs {
			out = append(out, dataplane.SPParams{
				Src:      familyNet,
				Dst:      familyNet,
				Dir:      dir,
				Action:   dataplane.SPActionDiscard,
				Role:     dataplane.PolicyRoleCatchAll,
				Priority: dataplane.PriorityUnmatched,
				SrcPort:  dataplane.AnyPortMatch(),
				DstPort:  dataplane.AnyPortMatch(),
			})
		}
	}
	return out
}

func buildUDPv6Packet(srcPort, dstPort uint16, payload []byte) []byte {
	udpLen := 8 + len(payload)
	seg := make([]byte, udpLen)
	binary.BigEndian.PutUint16(seg[0:2], srcPort)
	binary.BigEndian.PutUint16(seg[2:4], dstPort)
	binary.BigEndian.PutUint16(seg[4:6], uint16(udpLen))
	copy(seg[8:], payload)

	var sum uint32
	for _, addr := range [][]byte{wirePeer.AsSlice(), wireZe.AsSlice()} {
		for i := 0; i < len(addr); i += 2 {
			sum += uint32(binary.BigEndian.Uint16(addr[i : i+2]))
		}
	}
	sum += uint32(udpLen) + uint32(unix.IPPROTO_UDP)
	for i := 0; i+1 < len(seg); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(seg[i : i+2]))
	}
	if len(seg)%2 == 1 {
		sum += uint32(seg[len(seg)-1]) << 8
	}
	for sum > 0xffff {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	csum := ^uint16(sum)
	if csum == 0 {
		csum = 0xffff
	}
	binary.BigEndian.PutUint16(seg[6:8], csum)
	return wireIPv6(wireTo(wireZe), unix.IPPROTO_UDP, seg)
}

func openNonOSPFUDPv6Socket(t *testing.T, device string, ifindex int) (int, uint16) {
	t.Helper()
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.IPPROTO_UDP)
	if err != nil {
		t.Fatalf("UDP IPv6 socket: %v", err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.BindToDevice(fd, device); err != nil {
		t.Fatalf("bind UDP socket to %s: %v", device, err)
	}
	if err := unix.Bind(fd, &unix.SockaddrInet6{Addr: wireZe.As16(), ZoneId: uint32(ifindex)}); err != nil {
		t.Fatalf("bind UDP socket address: %v", err)
	}
	sa, err := unix.Getsockname(fd)
	if err != nil {
		t.Fatalf("getsockname UDP socket: %v", err)
	}
	inet6, ok := sa.(*unix.SockaddrInet6)
	if !ok {
		t.Fatalf("unexpected sockaddr type %T", sa)
	}
	return fd, uint16(inet6.Port)
}

// TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease proves end-to-end Linux XFRM
// behavior for OSPFv3 manual-key final DISCARD entries alongside IKE SPD release.
func TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	requireXFRM(t)

	spec := wireESPConfig("")
	w := newIPsecWire(t, spec)
	dp, err := defaultDataplaneSource()
	if err != nil {
		t.Fatalf("defaultDataplaneSource: %v", err)
	}

	ikeCatchAll := ikeNodeCatchAllPolicies()
	for i := range ikeCatchAll {
		if err := dp.InstallPolicy(ikeCatchAll[i]); err != nil {
			t.Fatalf("install IKE catch-all[%d]: %v", i, err)
		}
	}

	verifyOSPFPolicies := func(stage string, wantIKE int) {
		t.Helper()
		listed, err := dp.ListPolicies()
		if err != nil {
			t.Fatalf("%s: ListPolicies: %v", stage, err)
		}
		var ospfDirs []dataplane.SADir
		ikeCount := 0
		for i := range listed {
			p := &listed[i]
			if p.PerSocket {
				continue
			}
			if p.IfIndex == 0 && p.UpperProto == 0 && p.Priority == dataplane.PriorityUnmatched {
				ikeCount++
				continue
			}
			if p.IfIndex == w.zeIndex && p.UpperProto == ospfv3transport.Protocol {
				if p.Action != dataplane.SPActionProtect {
					t.Errorf("%s: OSPF policy dir=%v action=%v, want protect", stage, p.Dir, p.Action)
				}
				if p.Role != dataplane.PolicyRoleOSPF {
					t.Errorf("%s: OSPF policy dir=%v role=%v, want %v", stage, p.Dir, p.Role, dataplane.PolicyRoleOSPF)
				}
				wantDisplaced := dataplane.DisplacedFinalEntry{
					Role:   dataplane.PolicyRoleOSPFCatchAll,
					Action: dataplane.SPActionDiscard,
				}
				if p.Displaced != wantDisplaced {
					t.Errorf("%s: OSPF policy dir=%v displaced=%+v, want %+v", stage, p.Dir, p.Displaced, wantDisplaced)
				}
				ospfDirs = append(ospfDirs, p.Dir)
			}
		}
		if ikeCount != wantIKE {
			t.Errorf("%s: IKE catch-all count = %d, want %d", stage, ikeCount, wantIKE)
		}
		for _, dir := range []dataplane.SADir{dataplane.SADirOut, dataplane.SADirIn, dataplane.SADirFwd} {
			if !slices.Contains(ospfDirs, dir) {
				t.Errorf("%s: missing OSPF policy in dir=%v (seen %v)", stage, dir, ospfDirs)
			}
		}
	}

	verifyOSPFPolicies("with IKE active", len(ikeCatchAll))

	for i := range ikeCatchAll {
		if err := dp.RemovePolicyParams(ikeCatchAll[i]); err != nil {
			t.Fatalf("release IKE catch-all[%d]: %v", i, err)
		}
	}
	verifyOSPFPolicies("after IKE releaseSPD", 0)

	// Non-OSPF cleartext on the same interface stays unaffected after IKE release,
	// while unauthenticated proto-89 traffic is dropped and protected ESP passes.
	udpFD, udpPort := openNonOSPFUDPv6Socket(t, "zepmtu0", w.zeIndex)
	udpPayload := []byte("non-ospf-cleartext")
	w.inject(buildUDPv6Packet(40000, udpPort, udpPayload))
	gotUDP, _ := w.wireRead(udpFD, wireWait)
	if !bytes.Equal(gotUDP, udpPayload) {
		t.Fatalf("non-OSPF UDPv6 payload = %q, want %q", gotUDP, udpPayload)
	}

	clearOSPF := wirePayload("clear-ospf")
	w.requireDiscarded("clear OSPF packet after IKE release",
		wireIPv6(wireTo(wireGroup), ospfv3transport.Protocol, clearOSPF), clearOSPF, wireStatUnprotected)
	validOSPF := wirePayload("valid-ospf")
	w.requireDelivered("protected OSPF packet after IKE release",
		wireSAFrom(spec).protect(t, wireTo(wireGroup), 1, validOSPF), validOSPF)

	w.inst.onInterfaceDown(w.zeIndex, wireName)
	afterDown, err := dp.ListPolicies()
	if err != nil {
		t.Fatalf("ListPolicies after teardown: %v", err)
	}
	for i := range afterDown {
		p := &afterDown[i]
		if !p.PerSocket && p.IfIndex == w.zeIndex && p.UpperProto == ospfv3transport.Protocol {
			t.Errorf("leaked OSPF policy after teardown: %+v", *p)
		}
	}
}
