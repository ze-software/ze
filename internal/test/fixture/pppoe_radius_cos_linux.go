//go:build linux

// Design: docs/architecture/traffic/cos-dynamic.md -- acknowledged CoA map changes
// Related: pppoe_radius_lifecycle_scenarios_linux.go -- the rate CoA scenario this one mirrors
// Related: pppoe_radius_lifecycle_linux.go -- the session, RADIUS server and driver it runs on
// Related: register_pppoe_radius_lifecycle_linux.go -- registers it as pppoe/coa-cos-change

package fixture

import (
	"context"
	"fmt"
	"maps"
	"os"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The access VLAN, the profiles and the budget of the CoS CoA scenario, as
// test/pppoe/coa-cos-change.ci configures them. pppoeCoSAccess is the
// interface the PPPoE server binds, so it is the session's access interface
// the class-of-service plugin writes the maps of. pppoeCoSUndefined names a
// profile the config does not define.
const (
	pppoeCoSAccess      = "veth-bng.100"
	pppoeCoSFilterID    = "cos:gold"
	pppoeCoSUndefined   = "cos:bronze"
	pppoeCoSShownBudget = 15 * time.Second
)

// pppoeCoSGoldIngress and pppoeCoSGoldEgress are the gold profile's maps:
// received PCP to priority, and priority to transmitted PCP. Every value is
// non-zero because the kernel reports only the non-zero entries of a VLAN's
// maps (IFLA_VLAN_INGRESS_QOS, IFLA_VLAN_EGRESS_QOS), so a zero entry could
// not be told from an absent one.
func pppoeCoSGoldIngress() map[uint32]uint32 { return map[uint32]uint32{5: 5} }
func pppoeCoSGoldEgress() map[uint32]uint32  { return map[uint32]uint32{3: 6, 5: 5} }

// pppoeCoACoSChange asks: does a CoA-Request naming a live PPPoE session by
// the Acct-Session-Id of its Accounting-Start, carrying Filter-Id cos:gold,
// reach the class-of-service plugin through request class-of-service session,
// install the gold profile's 802.1p maps on the session's access VLAN before
// ze answers CoA-ACK, and does a CoA-Request naming a profile the config does
// not define answer CoA-NAK 506 and leave the gold maps in place?
func pppoeCoACoSChange(ctx context.Context, plugin *sdk.Plugin, session *pppoeLifecycleSession, args pppoeRadiusArgs) error {
	acctSessionID, err := pppoeStartedAcctSessionID(ctx, session)
	if err != nil {
		return err
	}
	// The runner creates the VLAN with no maps and the Access-Accept names no
	// profile, so maps found after the CoA-ACK are the CoA's.
	if err := checkPPPoEAccessKernelQoS(nil, nil); err != nil {
		return fmt.Errorf("before any CoA-Request: %w", err)
	}
	request := pppoeDynamicRequest(pppoeCodeCoARequest, 1, acctSessionID, tunnelRadiusAttr(pppoeRadiusFilterID, []byte(pppoeCoSFilterID)), args.secret)
	if err := pppoeExpectAnswer(ctx, args, request, pppoeCodeCoAACK, "CoA-ACK", 0); err != nil {
		return fmt.Errorf("CoA-Request %q: %w", pppoeCoSFilterID, err)
	}
	// RFC 5176 Section 2.3: the ACK follows the change, so the kernel holds
	// the gold maps when it arrives, with no wait.
	if err := checkPPPoEAccessKernelQoS(pppoeCoSGoldIngress(), pppoeCoSGoldEgress()); err != nil {
		return fmt.Errorf("when the CoA-ACK for %q arrived: %w", pppoeCoSFilterID, err)
	}
	if err := session.serveUntil(ctx, pppoeCoSShownBudget, func() error {
		return checkPPPoEAccessShownQoS(ctx, plugin, pppoeCoSGoldIngress(), pppoeCoSGoldEgress())
	}); err != nil {
		return fmt.Errorf("after the CoA-ACK for %q: %w", pppoeCoSFilterID, err)
	}
	request = pppoeDynamicRequest(pppoeCodeCoARequest, 2, acctSessionID, tunnelRadiusAttr(pppoeRadiusFilterID, []byte(pppoeCoSUndefined)), args.secret)
	if err := pppoeExpectAnswer(ctx, args, request, pppoeCodeCoANAK, "CoA-NAK", pppoeErrorResourcesUnavailable); err != nil {
		return fmt.Errorf("CoA-Request %q: %w", pppoeCoSUndefined, err)
	}
	if err := checkPPPoEAccessKernelQoS(pppoeCoSGoldIngress(), pppoeCoSGoldEgress()); err != nil {
		return fmt.Errorf("after the refused CoA-Request %q: %w", pppoeCoSUndefined, err)
	}
	if err := checkPPPoEAccessShownQoS(ctx, plugin, pppoeCoSGoldIngress(), pppoeCoSGoldEgress()); err != nil {
		return fmt.Errorf("after the refused CoA-Request %q: %w", pppoeCoSUndefined, err)
	}
	_, err = fmt.Fprintln(os.Stderr, "OK: a CoA-Request naming the PPPoE session's Acct-Session-Id with cos:gold installed the gold 802.1p maps on its access VLAN before the CoA-ACK, and one naming an undefined profile drew CoA-NAK 506 and left them in place")
	return err
}

// checkPPPoEAccessShownQoS fails unless `show interface | limit name
// veth-bng.100 | extensive` lists the access VLAN with exactly ingress and
// egress as its QoS maps. A nil map wants the VLAN to hold none.
func checkPPPoEAccessShownQoS(ctx context.Context, plugin *sdk.Plugin, ingress, egress map[uint32]uint32) error {
	command := "show interface | limit name " + pppoeCoSAccess + " | extensive"
	var envelope struct {
		Interfaces []struct {
			Name    string            `json:"name"`
			Ingress map[uint32]uint32 `json:"ingress-qos-map"`
			Egress  map[uint32]uint32 `json:"egress-qos-map"`
		} `json:"interfaces"`
	}
	status, err := Dispatch(ctx, plugin, command, &envelope)
	if err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	if status != statusDone {
		return fmt.Errorf("%s returned %s", command, status)
	}
	for _, row := range envelope.Interfaces {
		if row.Name != pppoeCoSAccess {
			continue
		}
		return comparePPPoEAccessQoS(command, row.Ingress, row.Egress, ingress, egress)
	}
	return fmt.Errorf("%s lists no %s among %d interface(s)", command, pppoeCoSAccess, len(envelope.Interfaces))
}

// checkPPPoEAccessKernelQoS fails unless the kernel holds exactly ingress and
// egress as the access VLAN's QoS maps, read over netlink.
func checkPPPoEAccessKernelQoS(ingress, egress map[uint32]uint32) error {
	link, err := netlink.LinkByName(pppoeCoSAccess)
	if err != nil {
		return fmt.Errorf("look up %s: %w", pppoeCoSAccess, err)
	}
	vlan, ok := link.(*netlink.Vlan)
	if !ok {
		return fmt.Errorf("%s is a %s link, want vlan", pppoeCoSAccess, link.Type())
	}
	return comparePPPoEAccessQoS("the kernel", vlan.IngressQosMap, vlan.EgressQosMap, ingress, egress)
}

// comparePPPoEAccessQoS fails unless the maps source reported are the maps
// wanted; an absent map and an empty one are the same answer.
func comparePPPoEAccessQoS(source string, gotIngress, gotEgress, ingress, egress map[uint32]uint32) error {
	if !maps.Equal(gotIngress, ingress) {
		return fmt.Errorf("%s reports ingress-qos-map %v on %s, want %v", source, gotIngress, pppoeCoSAccess, ingress)
	}
	if !maps.Equal(gotEgress, egress) {
		return fmt.Errorf("%s reports egress-qos-map %v on %s, want %v", source, gotEgress, pppoeCoSAccess, egress)
	}
	return nil
}
