// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the outbound forward entry and its optional template
// Related: xfrm_linux.go -- xfrmPolicyFromParams writes the template, policyInfoFromKernel reads it back
// Related: kernel_rules_linux.go -- findKernelRules, which sorts what passes from what protects
// RFC: standards/rfc/short/rfc4301.md -- Section 5.2, the selectors of the SA that brought a packet

//go:build linux

package dataplane

import (
	"slices"

	"github.com/vishvananda/netlink"
)

// forwardEntryTemplates answers the templates of a policy that asks for no SA: one optional
// template for the outbound forward entry of a Child SA, and none for every other one.
//
// The forward entry passes what is to go into a tunnel. Linux refuses at a policy with no
// template each packet that came out of a tunnel (XfrmInTmplMismatch), and looks at no later
// policy. So without the template the entry of one tunnel drops what another tunnel brought
// for it. An optional template for ESP in tunnel mode, with no address and no reqid, accepts
// a packet out of any tunnel, and one in the clear.
//
// RFC 4301 Section 5.2: "Then match the packet against the inbound selectors identified by
// the SAD entry to verify that the received packet is appropriate for the SA via which it was
// received." Ze's kernel does that with the scope of the SA before it looks at any policy, and
// Ze installs no Child SA on a kernel that does not (checkXFRMStateScopeCapabilities).
//
// A gate, a delivery entry, a hold and a final entry keep no template. Linux takes an optional
// tunnel template in IN and FWD alone.
func forwardEntryTemplates(p *SPParams) []netlink.XfrmPolicyTmpl {
	if p.Action != SPActionBypass {
		return nil
	}
	if p.Role != PolicyRoleChildSA {
		return nil
	}
	if p.Dir != SADirFwd {
		return nil
	}
	return []netlink.XfrmPolicyTmpl{{Proto: netlink.XFRM_PROTO_ESP, Mode: netlink.XFRM_MODE_TUNNEL, Optional: 1}}
}

// asksForSA reports whether a policy of the kernel has a template that a packet must meet.
// One with optional templates alone lets packets pass and protects none.
func asksForSA(p *netlink.XfrmPolicy) bool {
	return slices.ContainsFunc(p.Tmpls, func(t netlink.XfrmPolicyTmpl) bool { return t.Optional == 0 })
}
