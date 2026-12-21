//go:build linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the receive requirement on the OSPFv3 socket
// Related: socket_require_linux.go -- socketRequirement, the producer under test

package dataplane

import (
	"bytes"
	"encoding/binary"
	"testing"

	"golang.org/x/sys/unix"
)

// TestSocketRequirementBytes compares the IPV6_XFRM_POLICY option value with the layout of
// include/uapi/linux/xfrm.h, written here by offset.
//
// VALIDATES: an inbound allow policy that matches every IPv6 packet, never expires, and
// holds one template of the wanted protocol and reqid in transport mode. Every other octet
// is zero.
// PREVENTS: a template marked optional, which the kernel lets a clear packet pass; a
// selector or a lifetime that takes some packets out of the policy; and a reqid or a
// protocol other than the SA's, which refuses the neighbor's packets.
func TestSocketRequirementBytes(t *testing.T) {
	const (
		policyOctets   = 168 // struct xfrm_userpolicy_info
		templateOctets = 64  // struct xfrm_user_tmpl

		selFamily    = 40
		softBytes    = 56
		hardBytes    = 64
		softPackets  = 72
		hardPackets  = 80
		priority     = 152
		direction    = 160
		action       = 161
		tmplProto    = policyOctets + 20
		tmplFamily   = policyOctets + 24
		tmplReqID    = policyOctets + 44
		tmplMode     = policyOctets + 48
		tmplOptional = policyOctets + 50
		tmplAalgos   = policyOctets + 52
		tmplEalgos   = policyOctets + 56
		tmplCalgos   = policyOctets + 60

		reqid = 0x054F0007
	)
	for _, proto := range []uint8{ProtoAH, ProtoESP} {
		want := make([]byte, policyOctets+templateOctets)
		binary.NativeEndian.PutUint16(want[selFamily:], unix.AF_INET6)
		for _, limit := range []int{softBytes, hardBytes, softPackets, hardPackets} {
			binary.NativeEndian.PutUint64(want[limit:], ^uint64(0)) // XFRM_INF
		}
		binary.NativeEndian.PutUint32(want[priority:], PriorityOSPFSocket)
		want[direction] = 0 // XFRM_POLICY_IN
		want[action] = 0    // XFRM_POLICY_ALLOW

		want[tmplProto] = proto
		binary.NativeEndian.PutUint16(want[tmplFamily:], unix.AF_INET6)
		binary.NativeEndian.PutUint32(want[tmplReqID:], reqid)
		want[tmplMode] = 0     // XFRM_MODE_TRANSPORT
		want[tmplOptional] = 0 // a packet without the transform does not pass
		for _, algorithms := range []int{tmplAalgos, tmplEalgos, tmplCalgos} {
			binary.NativeEndian.PutUint32(want[algorithms:], ^uint32(0))
		}

		got := socketRequirement(SocketIPsec{Proto: proto, ReqID: reqid})
		if len(got) != len(want) {
			t.Fatalf("protocol %d: the option value has %d octets, want %d", proto, len(got), len(want))
		}
		if bytes.Equal(got, want) {
			continue
		}
		for at := range want {
			if got[at] != want[at] {
				t.Errorf("protocol %d: octet %d = %#x, want %#x", proto, at, got[at], want[at])
			}
		}
	}
}
