// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the VPP calls behind a rate limit
// Related: ops.go -- vppOps, the interface these methods implement
// Related: classify_linux.go -- the order these calls are made in
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/vnet/classify/classify_api.c,
// src/vnet/classify/policer_classify.c, src/plugins/policer/policer_api.c,
// src/plugins/nat/nat44-ed/nat44_ed_api.c and src/vnet/l2/l2_api.c.

//go:build linux

package firewallvpp

import (
	"context"
	"errors"
	"fmt"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/l2"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"
	"go.fd.io/govpp/core"
)

const (
	// noTable is VPP's "no classify table": the end of a table chain, and the
	// family slot a bind leaves alone.
	noTable = ^uint32(0)

	// limitSessionTag is the opaque index of every classify session Ze writes
	// for a rate limit ("ZeFW"). Classify tables have no name, so this is what
	// tells Ze's own from another owner's after Ze restarted. VPP hands the
	// value to the policer as the packet color, which a color-blind policer
	// does not read (vnet_police_packet).
	limitSessionTag uint32 = 0x5a654657

	// missPasses makes the policer-classify node send a packet that missed in a
	// table with no table behind it on to the next feature: it is no next node of
	// that node (policer_classify_inline). 0 would be error-drop. VPP sets this
	// when it creates a table, and an update of the table leaves it as it was.
	missPasses = ^uint32(0)

	ethernetHeaderOctets = 14
	vlanTagOctets        = 4
)

// ipOffsets answers where the IP header starts in the packet buffers of each
// interface that ipHeaderOffset knows.
func (g *govppOps) ipOffsets() (map[interface_types.InterfaceIndex]uint8, error) {
	rctx := g.ch.SendMultiRequest(&interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)})
	offsets := make(map[interface_types.InterfaceIndex]uint8)
	for {
		d := &interfaces.SwInterfaceDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("SwInterfaceDump: %w", err)
		}
		if last {
			return offsets, nil
		}
		if offset, known := ipHeaderOffset(d); known {
			offsets[d.SwIfIndex] = offset
		}
	}
}

// natInterfaces answers the interfaces with NAT44. VPP keeps those of snat apart
// from those of masquerade (interfaces and output_feature_interfaces of
// snat_main), and each has a call of its own.
func (g *govppOps) natInterfaces() (map[interface_types.InterfaceIndex]bool, error) {
	translated := make(map[interface_types.InterfaceIndex]bool)
	rctx := g.ch.SendMultiRequest(&nat44_ed.Nat44InterfaceDump{})
	for {
		d := &nat44_ed.Nat44InterfaceDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			if _, absent := errors.AsType[*adapter.UnknownMsgError](err); absent {
				return translated, nil // A VPP without the NAT plugin translates nothing.
			}
			return nil, fmt.Errorf("Nat44InterfaceDump: %w", err)
		}
		if last {
			break
		}
		translated[d.SwIfIndex] = true
	}
	return translated, g.natOutputInterfaces(translated)
}

// natOutputInterfaces adds the interfaces of masquerade to translated. VPP sends
// a part of a long list and a cursor for the rest.
func (g *govppOps) natOutputInterfaces(translated map[interface_types.InterfaceIndex]bool) (err error) {
	stream, err := g.openStream(context.Background(), core.WithReplyTimeout(vppReplyTimeout()))
	if err != nil {
		return fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
	}
	defer func() { err = errors.Join(err, stream.Close()) }()

	request := &nat44_ed.Nat44EdOutputInterfaceGet{}
	if err := stream.SendMsg(request); err != nil {
		return fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
	}
	for {
		message, err := stream.RecvMsg()
		if err != nil {
			return fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
		}
		switch reply := message.(type) {
		case *nat44_ed.Nat44EdOutputInterfaceDetails:
			translated[reply.SwIfIndex] = true
		case *nat44_ed.Nat44EdOutputInterfaceGetReply:
			apiErr := api.RetvalToVPPApiError(reply.Retval)
			if apiErr == nil {
				return nil
			}
			if !errors.Is(apiErr, api.EAGAIN) {
				return fmt.Errorf("Nat44EdOutputInterfaceGet: %w", apiErr)
			}
			request.Cursor = reply.Cursor
			if err := stream.SendMsg(request); err != nil {
				return fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
			}
		default: // The messages of VPP are an open set, and no other one answers this.
			return fmt.Errorf("Nat44EdOutputInterfaceGet: unexpected reply %T", message)
		}
	}
}

// switchedInterfaces answers the interfaces whose frames VPP forwards at layer 2:
// the members of the bridge domains, and the receiving side of each cross-connect.
func (g *govppOps) switchedInterfaces() (map[interface_types.InterfaceIndex]bool, error) {
	switched := make(map[interface_types.InterfaceIndex]bool)
	domains := g.ch.SendMultiRequest(&l2.BridgeDomainDump{BdID: ^uint32(0), SwIfIndex: ^interface_types.InterfaceIndex(0)})
	for {
		d := &l2.BridgeDomainDetails{}
		last, err := domains.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("BridgeDomainDump: %w", err)
		}
		if last {
			break
		}
		for _, member := range d.SwIfDetails {
			switched[member.SwIfIndex] = true
		}
	}
	connects := g.ch.SendMultiRequest(&l2.L2XconnectDump{})
	for {
		d := &l2.L2XconnectDetails{}
		last, err := connects.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("L2XconnectDump: %w", err)
		}
		if last {
			return switched, nil
		}
		switched[d.RxSwIfIndex] = true
	}
}

func (g *govppOps) dumpPolicers() ([]string, error) {
	rctx := g.ch.SendMultiRequest(&policer.PolicerDump{})
	var names []string
	for {
		d := &policer.PolicerDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("PolicerDump: %w", err)
		}
		if last {
			return names, nil
		}
		names = append(names, d.Name)
	}
}

func (g *govppOps) policerCreate(want *policer.PolicerAddDel) (uint32, error) {
	reply := &policer.PolicerAddDelReply{}
	if err := g.ch.SendRequest(want).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("PolicerAddDel: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return 0, fmt.Errorf("PolicerAddDel: %w", apiErr)
	}
	return reply.PolicerIndex, nil
}

func (g *govppOps) policerUpdate(index uint32, want *policer.PolicerAddDel) error {
	reply := &policer.PolicerUpdateReply{}
	req := &policer.PolicerUpdate{
		PolicerIndex: index,
		Infos: policer_types.PolicerConfig{
			Cir: want.Cir, Eir: want.Eir, Cb: want.Cb, Eb: want.Eb,
			RateType: want.RateType, RoundType: want.RoundType, Type: want.Type,
			ColorAware: want.ColorAware, ConformAction: want.ConformAction,
			ExceedAction: want.ExceedAction, ViolateAction: want.ViolateAction,
		},
	}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerUpdate: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerUpdate: %w", apiErr)
	}
	return nil
}

func (g *govppOps) policerDel(index uint32) error {
	reply := &policer.PolicerDelReply{}
	if err := g.ch.SendRequest(&policer.PolicerDel{PolicerIndex: index}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerDel: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerDel: %w", apiErr)
	}
	return nil
}

func (g *govppOps) policerDeleteByName(name string) error {
	reply := &policer.PolicerAddDelReply{}
	if err := g.ch.SendRequest(&policer.PolicerAddDel{Name: name}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerAddDel(delete): %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerAddDel(delete): %w", apiErr)
	}
	return nil
}

// policerAt answers the policer VPP holds at index, its name included.
func (g *govppOps) policerAt(index uint32) (policer.PolicerAddDel, bool, error) {
	rctx := g.ch.SendMultiRequest(&policer.PolicerDumpV2{PolicerIndex: index})
	var held policer.PolicerAddDel
	found := false
	for {
		d := &policer.PolicerDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return policer.PolicerAddDel{}, false, fmt.Errorf("PolicerDumpV2: %w", err)
		}
		if last {
			return held, found, nil
		}
		found = true
		held = policer.PolicerAddDel{
			IsAdd: true, Name: d.Name, Cir: d.Cir, Eir: d.Eir, Cb: d.Cb, Eb: d.Eb,
			RateType: d.RateType, RoundType: d.RoundType, Type: d.Type,
			ColorAware: d.ColorAware, ConformAction: d.ConformAction,
			ExceedAction: d.ExceedAction, ViolateAction: d.ViolateAction,
		}
	}
}

// recognizeLimitTables answers the tables of Ze's rate limits among all that VPP
// holds: those with a session that has Ze's tag, the roots, which have a mask from
// rootMask, and the empty ones whose misses go on to one of these. The last are
// tables whose sessions Ze never got to write.
//
// Ze creates every table but a root in front of another table of its own
// (addNewChain). So a table that VPP made and whose index never reached Ze is
// found too.
func recognizeLimitTables(tables []classifyTable) []heldLimitTable {
	marked := make(map[uint32]bool)
	var owned []heldLimitTable
	var empty []*classifyTable
	for i := range tables {
		table := &tables[i]
		held := heldLimitTable{index: table.index, next: table.next, policers: table.policers}
		if len(table.policers) == 0 {
			if table.sessions != 0 {
				continue
			}
			held.ipOffset, held.root = readRootMask(table.mask)
			if !held.root {
				empty = append(empty, table)
				continue
			}
		}
		marked[table.index] = true
		owned = append(owned, held)
	}
	for _, table := range empty {
		if marked[table.next] {
			owned = append(owned, heldLimitTable{index: table.index, next: table.next})
		}
	}
	return owned
}

// heldLimits asks VPP for every classify table, and recognizes Ze's.
func (g *govppOps) heldLimits() ([]heldLimitTable, error) {
	reply := &classify.ClassifyTableIdsReply{}
	if err := g.ch.SendRequest(&classify.ClassifyTableIds{}).ReceiveReply(reply); err != nil {
		return nil, fmt.Errorf("ClassifyTableIds: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return nil, fmt.Errorf("ClassifyTableIds: %w", apiErr)
	}
	tables := make([]classifyTable, 0, len(reply.Ids))
	for _, index := range reply.Ids {
		info, err := g.classifyTableInfo(index)
		if err != nil {
			return nil, err
		}
		table := classifyTable{index: index, next: info.NextTableIndex, mask: info.Mask, sessions: int(info.ActiveSessions)}
		if table.sessions != 0 {
			if table.policers, err = g.limitSessionPolicers(index); err != nil {
				return nil, err
			}
		}
		tables = append(tables, table)
	}
	return recognizeLimitTables(tables), nil
}

func (g *govppOps) classifyTableInfo(table uint32) (*classify.ClassifyTableInfoReply, error) {
	reply := &classify.ClassifyTableInfoReply{}
	if err := g.ch.SendRequest(&classify.ClassifyTableInfo{TableID: table}).ReceiveReply(reply); err != nil {
		return nil, fmt.Errorf("ClassifyTableInfo: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return nil, fmt.Errorf("ClassifyTableInfo: %w", apiErr)
	}
	return reply, nil
}

// limitSessionPolicers answers the policer of each session of table that has
// Ze's tag.
func (g *govppOps) limitSessionPolicers(table uint32) ([]uint32, error) {
	rctx := g.ch.SendMultiRequest(&classify.ClassifySessionDump{TableID: table})
	var policers []uint32
	for {
		d := &classify.ClassifySessionDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ClassifySessionDump: %w", err)
		}
		if last {
			return policers, nil
		}
		if d.OpaqueIndex == limitSessionTag {
			policers = append(policers, d.HitNextIndex)
		}
	}
}

// classifySetNext changes where the misses of a table go. An add with the index
// of a table that exists changes this field alone, in one step for the packets
// (vnet_classify_add_del_table), so what a miss with no next table does stays as
// the table was created. VPP refuses an index that is not in use.
func (g *govppOps) classifySetNext(table, next uint32) error {
	reply := &classify.ClassifyAddDelTableReply{}
	req := &classify.ClassifyAddDelTable{IsAdd: true, TableIndex: table, NextTableIndex: next, MissNextIndex: missPasses}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ClassifyAddDelTable(update): %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("ClassifyAddDelTable(update): %w", apiErr)
	}
	return nil
}

// classifyAddTable creates a table. A packet that misses in it goes on to the
// table next names, and past the policers when next is noTable.
func (g *govppOps) classifyAddTable(mask []byte, next uint32) (uint32, error) {
	reply := &classify.ClassifyAddDelTableReply{}
	req := &classify.ClassifyAddDelTable{
		IsAdd:          true,
		TableIndex:     noTable,
		Nbuckets:       2,
		MemorySize:     1 << 20,
		MatchNVectors:  uint32(len(mask) / classifyVectorOctets),
		NextTableIndex: next,
		MissNextIndex:  missPasses,
		MaskLen:        uint32(len(mask)),
		Mask:           mask,
	}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("ClassifyAddDelTable: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return 0, fmt.Errorf("ClassifyAddDelTable: %w", apiErr)
	}
	return reply.NewTableIndex, nil
}

// classifyDelTable deletes one table and not the rest of its chain. VPP refuses
// a request whose mask length is not its vector count times 16, on a delete too,
// so both stay zero.
func (g *govppOps) classifyDelTable(table uint32) error {
	reply := &classify.ClassifyAddDelTableReply{}
	if err := g.ch.SendRequest(&classify.ClassifyAddDelTable{TableIndex: table}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ClassifyAddDelTable(delete): %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("ClassifyAddDelTable(delete): %w", apiErr)
	}
	return nil
}

// classifyAddSession sends a packet that matches to one policer. The
// policer-classify node reads the policer from the hit-next index.
func (g *govppOps) classifyAddSession(table uint32, match []byte, policerIndex uint32) error {
	reply := &classify.ClassifyAddDelSessionReply{}
	req := &classify.ClassifyAddDelSession{
		IsAdd:        true,
		TableIndex:   table,
		HitNextIndex: policerIndex,
		OpaqueIndex:  limitSessionTag,
		MatchLen:     uint32(len(match)),
		Match:        match,
	}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ClassifyAddDelSession: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("ClassifyAddDelSession: %w", apiErr)
	}
	return nil
}

func (g *govppOps) policerClassifyBind(swIfIndex interface_types.InterfaceIndex, table uint32) (bool, error) {
	return claimPolicerSlot(func(isAdd bool) error {
		return g.setPolicerSlot(swIfIndex, table, isAdd)
	})
}

func (g *govppOps) policerClassifyUnbind(swIfIndex interface_types.InterfaceIndex, table uint32) (bool, error) {
	return releasePolicerSlot(func(isAdd bool) error {
		return g.setPolicerSlot(swIfIndex, table, isAdd)
	})
}

// claimPolicerSlot puts a table in the policer-classify slot of an interface
// and answers false when another table holds the slot.
//
// VPP answers success to an add over a slot in use and changes nothing
// (vnet_set_policer_classify_intfc), and its dump of the slots answers nothing
// for "every interface" (vl_api_policer_classify_dump_t_handler). A delete is
// the one call that compares the table, so it is what tells the two apart. The
// add after it puts the table back.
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

func (g *govppOps) setPolicerSlot(swIfIndex interface_types.InterfaceIndex, table uint32, isAdd bool) error {
	reply := &classify.PolicerClassifySetInterfaceReply{}
	req := &classify.PolicerClassifySetInterface{
		SwIfIndex:     swIfIndex,
		IP4TableIndex: table,
		IP6TableIndex: noTable,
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
