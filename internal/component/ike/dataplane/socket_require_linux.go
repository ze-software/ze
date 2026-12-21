//go:build linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the receive requirement on the OSPFv3 socket
// Related: socket_require.go -- SocketIPsec, the requirement
// Related: ike_socket_bypass_linux.go -- the other per-socket policy, which exempts instead of requiring
// Related: override_guard.go -- PriorityOSPFSocket, the mark the policy carries
// RFC: standards/rfc/short/rfc4552.md -- Sections 3 and 4, unprotected OSPFv3 packets are discarded

package dataplane

import (
	"fmt"
	"syscall"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"
)

// RequireSocketIPsec makes one IPv6 socket receive only packets that arrived under the
// transport-mode SA want names. The kernel discards every other packet before the socket
// sees it, and counts it as XfrmInTmplMismatch. The requirement lives and dies with the
// socket, so nothing removes it, and a second call replaces it. It does not reach a packet
// the socket already holds: the caller MUST drop those before it reads the socket.
//
// RFC 4552 Section 3: "OSPFv3 packets that are not protected with AH or ESP MUST be
// silently discarded."
//
// The policy sits on the socket because an SPD entry cannot name the interface a unicast
// packet arrived on. __xfrm_policy_check compares a selector's ifindex with the packet's
// route (net/xfrm/xfrm_policy.c, __xfrm_decode_session: "oif = skb_dst(skb)->dev->ifindex"),
// and the route to a local unicast address is on the loopback device (net/ipv6/route.c,
// ip6_rt_get_dev_rcu). The kernel reads a socket's own policy before the SPD, and the
// socket is bound to the interface.
//
// The selector is empty on purpose: it matches every packet the socket receives.
func RequireSocketIPsec(socket syscall.RawConn, want SocketIPsec) error {
	value := string(socketRequirement(want))
	var setErr error
	if err := socket.Control(func(fd uintptr) {
		setErr = unix.SetsockoptString(int(fd), unix.IPPROTO_IPV6, unix.IPV6_XFRM_POLICY, value)
	}); err != nil {
		return fmt.Errorf("dataplane: reach the socket to set its IPsec policy: %w", err)
	}
	if setErr != nil {
		return fmt.Errorf("dataplane: setsockopt IPV6_XFRM_POLICY: %w", setErr)
	}
	return nil
}

// socketRequirement is the IPV6_XFRM_POLICY option value: one struct
// xfrm_userpolicy_info, then the one struct xfrm_user_tmpl a packet has to satisfy
// (include/uapi/linux/xfrm.h).
func socketRequirement(want SocketIPsec) []byte {
	policy := socketRequirePolicy()
	template := socketRequireTemplate(want)
	return append(policy.Serialize(), template.Serialize()...)
}

func socketRequirePolicy() nl.XfrmUserpolicyInfo {
	return nl.XfrmUserpolicyInfo{
		Sel: nl.XfrmSelector{Family: unix.AF_INET6},
		Lft: nl.XfrmLifetimeCfg{
			SoftByteLimit:   xfrmInfinity,
			HardByteLimit:   xfrmInfinity,
			SoftPacketLimit: xfrmInfinity,
			HardPacketLimit: xfrmInfinity,
		},
		Priority: PriorityOSPFSocket,
		Dir:      xfrmPolicyDirIn,
		Action:   xfrmPolicyActionAllow,
	}
}

// socketRequireTemplate is the protection a packet needs. All bits set in the three
// algorithm masks accept any algorithm, as copy_templates (net/xfrm/xfrm_user.c) reads
// them: the SA decides the algorithm.
func socketRequireTemplate(want SocketIPsec) nl.XfrmUserTmpl {
	return nl.XfrmUserTmpl{
		XfrmId: nl.XfrmId{Proto: want.Proto},
		Family: unix.AF_INET6,
		Reqid:  want.ReqID,
		Mode:   uint8(netlink.XFRM_MODE_TRANSPORT),
		Aalgos: ^uint32(0),
		Ealgos: ^uint32(0),
		Calgos: ^uint32(0),
	}
}
