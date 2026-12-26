// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP PPPoE link-hold raiser registration
// Related: link_hold.go -- raisePPPoESession and active session registry

package vpp

import vppcomp "github.com/ze-software/ze/internal/component/vpp"

func init() {
	owner, err := vppcomp.RegisterLinkRaiser(pppoeLinkOwnerName, raisePPPoESession)
	if err != nil {
		panic("BUG: pppoe-vpp: register link raiser: " + err.Error())
	}
	pppoeLinkOwner = owner
}
