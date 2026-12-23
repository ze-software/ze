// Design: docs/architecture/traffic/fw-7b-backend-hardening.md -- the VPP calls that attach classify tables
// Related: ops.go -- vppOps, the interface these methods implement
// Related: classify_linux.go -- the order these calls are made in
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/vnet/classify/classify_api.c,
// src/vnet/classify/policer_classify.c and src/vnet/interface_api.c.

//go:build linux

package trafficvpp

import (
	"errors"
	"fmt"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
)

const (
	// steerSessionTag is the opaque index of every classify session this
	// backend writes ("ZeTC"). Classify tables have no name, so this is what
	// tells Ze's own from another owner's after Ze restarted. VPP hands the
	// value to the policer as the packet color, which a color-blind policer
	// does not read (vnet_police_packet).
	steerSessionTag uint32 = 0x5a655443

	ethernetHeaderOctets = 14
	vlanTagOctets        = 4
)

// ipOffset answers where the IP header starts in the frames an interface
// receives, and false when it carries no Ethernet frames. VPP sends a MAC
// address for an Ethernet interface only, and the number of VLAN tags for a
// sub-interface (send_sw_interface_details).
func (g *govppOps) ipOffset(swIfIndex interface_types.InterfaceIndex) (uint8, bool, error) {
	rctx := g.ch.SendMultiRequest(&interfaces.SwInterfaceDump{SwIfIndex: swIfIndex})
	var offset uint8
	ethernet := false
	for {
		d := &interfaces.SwInterfaceDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return 0, false, fmt.Errorf("SwInterfaceDump: %w", err)
		}
		if last {
			return offset, ethernet, nil
		}
		if d.SwIfIndex != swIfIndex {
			continue
		}
		if d.SupSwIfIndex != uint32(d.SwIfIndex) {
			offset, ethernet = ethernetHeaderOctets+vlanTagOctets*d.SubNumberOfTags, true
			continue
		}
		if d.L2Address != (ethernet_types.MacAddress{}) {
			offset, ethernet = ethernetHeaderOctets, true
		}
	}
}

// steerTables answers the classify tables that hold a session this backend
// wrote.
func (g *govppOps) steerTables() ([]uint32, error) {
	reply := &classify.ClassifyTableIdsReply{}
	if err := g.ch.SendRequest(&classify.ClassifyTableIds{}).ReceiveReply(reply); err != nil {
		return nil, fmt.Errorf("ClassifyTableIds: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return nil, fmt.Errorf("ClassifyTableIds: %w", apiErr)
	}
	var owned []uint32
	for _, table := range reply.Ids {
		tagged, err := g.holdsSteerSession(table)
		if err != nil {
			return nil, err
		}
		if tagged {
			owned = append(owned, table)
		}
	}
	return owned, nil
}

func (g *govppOps) holdsSteerSession(table uint32) (bool, error) {
	rctx := g.ch.SendMultiRequest(&classify.ClassifySessionDump{TableID: table})
	tagged := false
	for {
		d := &classify.ClassifySessionDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return false, fmt.Errorf("ClassifySessionDump: %w", err)
		}
		if last {
			return tagged, nil
		}
		if d.OpaqueIndex == steerSessionTag {
			tagged = true
		}
	}
}

// classifyBind puts a table in each family slot of an interface, and answers
// false when a slot holds another table. noTable leaves a family alone. When it
// answers false or an error, one family can be bound: the caller MUST unbind.
//
// Each family has its own request. VPP walks the families of one request in
// order and answers success at the first slot in use, so it would skip the
// families after it (vnet_set_policer_classify_intfc).
func (g *govppOps) classifyBind(swIfIndex interface_types.InterfaceIndex, ip4Table, ip6Table uint32) (bool, error) {
	for _, set := range g.familySlots(swIfIndex, ip4Table, ip6Table) {
		bound, err := claimPolicerSlot(set)
		if err != nil {
			return false, err
		}
		if !bound {
			return false, nil
		}
	}
	return true, nil
}

// classifyUnbind takes a table out of each family slot of an interface, and
// answers whether one of the slots held its table.
func (g *govppOps) classifyUnbind(swIfIndex interface_types.InterfaceIndex, ip4Table, ip6Table uint32) (bool, error) {
	held := false
	for _, set := range g.familySlots(swIfIndex, ip4Table, ip6Table) {
		released, err := releasePolicerSlot(set)
		if err != nil {
			return false, err
		}
		held = held || released
	}
	return held, nil
}

// familySlots answers one setter for each family that names a table.
func (g *govppOps) familySlots(swIfIndex interface_types.InterfaceIndex, ip4Table, ip6Table uint32) []func(isAdd bool) error {
	var slots []func(isAdd bool) error
	if ip4Table != noTable {
		slots = append(slots, func(isAdd bool) error {
			return g.setPolicerSlot(swIfIndex, ip4Table, noTable, isAdd)
		})
	}
	if ip6Table != noTable {
		slots = append(slots, func(isAdd bool) error {
			return g.setPolicerSlot(swIfIndex, noTable, ip6Table, isAdd)
		})
	}
	return slots
}

// claimPolicerSlot puts a table in the policer-classify slot of an interface
// and answers false when another table holds the slot.
//
// VPP answers success to an add over a slot in use and changes nothing. A
// delete is the one call that compares the table, so it is what tells the two
// apart. The add after it puts the table back.
func claimPolicerSlot(set func(isAdd bool) error) (bool, error) {
	if err := set(true); err != nil {
		return false, err
	}
	held, err := releasePolicerSlot(set)
	if err != nil {
		return false, err
	}
	if !held {
		return false, nil
	}
	if err := set(true); err != nil {
		return false, err
	}
	return true, nil
}

// releasePolicerSlot takes a table out of a slot, and answers false when the
// slot did not hold it.
func releasePolicerSlot(set func(isAdd bool) error) (bool, error) {
	err := set(false)
	if errors.Is(err, api.NO_SUCH_TABLE) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// alreadyGone reports whether a delete failed because VPP does not hold the
// object. A packet cannot reach what is not there, so a removal carries on. It
// does not when an output slot still names the object that is gone.
func alreadyGone(err error) bool {
	if errors.Is(err, errOutputSlotStale) {
		return false
	}
	if errors.Is(err, api.NO_SUCH_TABLE) {
		return true
	}
	return errors.Is(err, api.NO_SUCH_ENTRY)
}

// setPolicerSlot sends one bind or unbind. VPP skips a family whose table is
// noTable on both, so an unbind MUST name the table it takes out.
func (g *govppOps) setPolicerSlot(swIfIndex interface_types.InterfaceIndex, ip4Table, ip6Table uint32, isAdd bool) error {
	reply := &classify.PolicerClassifySetInterfaceReply{}
	req := &classify.PolicerClassifySetInterface{
		SwIfIndex:     swIfIndex,
		IP4TableIndex: ip4Table,
		IP6TableIndex: ip6Table,
		L2TableIndex:  noTable,
		IsAdd:         isAdd,
	}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerClassifySetInterface: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerClassifySetInterface: %w", apiErr)
	}
	return nil
}
