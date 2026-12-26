// Design: docs/architecture/iface/vlan-qos-map.md -- VLAN 802.1p QoS maps
// Overview: ifacevpp.go -- vppBackendImpl, CreateVLAN
// Related: mplsinput.go -- the same read-back before a reference-counted enable

package ifacevpp

import (
	"errors"
	"fmt"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/qos"
)

// UpdateVLANQoSMap installs exactly the given maps on the sub-interface
// (iface.Backend contract). Safe for concurrent use: the requests of one call
// run under qosMu, so the installed maps are those of the call that returned
// last.
func (b *vppBackendImpl) UpdateVLANQoSMap(ifaceName string, ingress, egress map[uint32]uint32) error {
	for pcp, prio := range ingress {
		if pcp != prio {
			return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q: ingress pcp %d -> priority %d: VPP only supports identity mapping", ifaceName, pcp, prio)
		}
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	subIdx, _, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return fmt.Errorf("vlan qos map on %q: %w", ifaceName, err)
	}
	if err := b.installVLANQoS(subIdx, ingress, egress); err != nil {
		return fmt.Errorf("ifacevpp: UpdateVLANQoSMap %q: %w", ifaceName, err)
	}
	return nil
}

// installVLANQoS makes a sub-interface hold exactly the given maps, on a
// VLAN being created and on one that exists. VPP splits them into three
// objects: the record copies the arriving PCP into the packet's QoS bits
// (verbatim, so the caller MUST refuse a non-identity ingress map), the egress
// map translates those bits, and the mark writes the result into the tag of a
// frame that leaves. The mark acts only on a packet that arrived on an
// interface whose record is on, so either map turns this one's record on. With
// no map, VPP is left holding none of the three.
//
// A failed call puts the record back as it was read. The caller journals no
// undo for a step that failed, and VPP reports no maps to compare, so nothing
// later would repair a record left at the new state.
//
// MUST be called after resolveVerifiedLocked, which can take chMu, so chMu is
// never nested inside qosMu.
func (b *vppBackendImpl) installVLANQoS(subIdx interface_types.InterfaceIndex, ingress, egress map[uint32]uint32) error {
	b.qosMu.Lock()
	defer b.qosMu.Unlock()
	before, err := b.vlanQoSRecordEnabled(subIdx)
	if err != nil {
		return err
	}
	want := len(ingress)+len(egress) > 0
	if before != want {
		if err := b.switchVLANQoSRecord(subIdx, want); err != nil {
			return err
		}
	}
	if len(egress) == 0 {
		err = b.removeVLANQoSMark(subIdx)
	} else {
		err = b.installVLANQoSMark(subIdx, egress)
	}
	if err != nil && before != want {
		return errors.Join(err, b.switchVLANQoSRecord(subIdx, before))
	}
	return err
}

// clearNewVLANQoS removes the mark and egress map a deleted interface left on
// the index VPP gave a new sub-interface. VPP clears a deleted interface's
// features and record but not its mark (qos_mark.c has no delete callback),
// and qos_mark_enable turns the output features on only for an index with no
// mark: over a leftover one it answers success and marks no frame.
func (b *vppBackendImpl) clearNewVLANQoS(subIdx interface_types.InterfaceIndex) error {
	b.qosMu.Lock()
	defer b.qosMu.Unlock()
	return b.removeVLANQoSMark(subIdx)
}

// switchVLANQoSRecord turns the record on or off. VPP counts the enables
// (qos_record_enable, src/vnet/qos/qos_record.c), so the caller MUST have read
// the opposite state back: one disable then turns off a record ze turned on.
// The caller MUST hold qosMu.
func (b *vppBackendImpl) switchVLANQoSRecord(subIdx interface_types.InterfaceIndex, enable bool) error {
	reply := &qos.QosRecordEnableDisableReply{}
	if err := b.ch.SendRequest(&qos.QosRecordEnableDisable{
		Record: qos.QosRecord{SwIfIndex: subIdx, InputSource: qos.QOS_API_SOURCE_VLAN},
		Enable: enable,
	}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("qos record (enable %t): %w", enable, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("qos record (enable %t) retval=%d", enable, reply.Retval)
	}
	return nil
}

// vlanQoSRecordEnabled reads back whether VPP records the arriving PCP on a
// sub-interface. The dump takes no filter, so every row is read to the end.
func (b *vppBackendImpl) vlanQoSRecordEnabled(subIdx interface_types.InterfaceIndex) (bool, error) {
	ctx := b.ch.SendMultiRequest(&qos.QosRecordDump{})
	enabled := false
	for {
		row := qos.QosRecordDetails{}
		last, err := ctx.ReceiveReply(&row)
		if err != nil {
			return false, fmt.Errorf("qos_record_dump: %w", err)
		}
		if last {
			return enabled, nil
		}
		if row.Record.SwIfIndex != subIdx {
			continue
		}
		if row.Record.InputSource == qos.QOS_API_SOURCE_VLAN {
			enabled = true
		}
	}
}

// installVLANQoSMark writes the whole 256-entry egress row, encoding each
// 3-bit priority and PCP into VPP's 4-bit (PCP << 1) | DEI representation
// across both DEI slots so incoming DEI is preserved (omitted priorities stay
// at 0), and enables the mark that uses it. The map's id is the sub-interface's
// index. The caller MUST hold qosMu.
func (b *vppBackendImpl) installVLANQoSMark(subIdx interface_types.InterfaceIndex, egress map[uint32]uint32) error {
	mapID := uint32(subIdx)
	row := qos.QosEgressMapRow{Outputs: make([]byte, 256)}
	for prio, pcp := range egress {
		if prio >= 8 {
			continue
		}
		if pcp >= 8 {
			continue
		}
		row.Outputs[prio<<1] = byte(pcp << 1)
		row.Outputs[prio<<1|1] = byte(pcp<<1 | 1)
	}
	var emap qos.QosEgressMap
	emap.ID = mapID
	emap.Rows[qos.QOS_API_SOURCE_VLAN] = row

	emReply := &qos.QosEgressMapUpdateReply{}
	if err := b.ch.SendRequest(&qos.QosEgressMapUpdate{Map: emap}).ReceiveReply(emReply); err != nil {
		return fmt.Errorf("qos egress-map update: %w", err)
	}
	if emReply.Retval != 0 {
		return fmt.Errorf("qos egress-map update retval=%d", emReply.Retval)
	}

	markReply := &qos.QosMarkEnableDisableReply{}
	if err := b.ch.SendRequest(&qos.QosMarkEnableDisable{
		Mark: qos.QosMark{
			SwIfIndex:    uint32(subIdx),
			MapID:        mapID,
			OutputSource: qos.QOS_API_SOURCE_VLAN,
		},
		Enable: true,
	}).ReceiveReply(markReply); err != nil {
		return fmt.Errorf("qos mark enable: %w", err)
	}
	if markReply.Retval != 0 {
		return fmt.Errorf("qos mark enable retval=%d", markReply.Retval)
	}
	return nil
}

// removeVLANQoSMark disables the mark, then deletes the egress map it used:
// VPP's mark holds the map's pool slot, so the map MUST outlive the mark. VPP
// answers the delete of an absent map with success.
//
// A sub-interface with no mark enabled is already in the wanted state. VPP's
// qos_mark_disable (src/vnet/qos/qos_mark.c) answers it with one of two codes:
// NO_MATCHING_INTERFACE when the index is past the per-source config vector,
// VALUE_EXIST when the index has no map. Both are accepted; any other nonzero
// retval fails the call. GoVPP's channel ReceiveReply returns a nonzero Retval
// as an api.VPPApiError (core/channel.go), so the code is read from that
// error. The caller MUST hold qosMu.
func (b *vppBackendImpl) removeVLANQoSMark(subIdx interface_types.InterfaceIndex) error {
	markReply := &qos.QosMarkEnableDisableReply{}
	err := b.ch.SendRequest(&qos.QosMarkEnableDisable{
		Mark: qos.QosMark{
			SwIfIndex:    uint32(subIdx),
			OutputSource: qos.QOS_API_SOURCE_VLAN,
		},
		Enable: false,
	}).ReceiveReply(markReply)
	if err == nil && markReply.Retval != 0 {
		err = api.VPPApiError(markReply.Retval)
	}
	var refused api.VPPApiError
	if errors.As(err, &refused) && qosMarkAlreadyDisabled(refused) {
		err = nil
	}
	if err != nil {
		return fmt.Errorf("qos mark disable: %w", err)
	}

	mapReply := &qos.QosEgressMapDeleteReply{}
	if err := b.ch.SendRequest(&qos.QosEgressMapDelete{ID: uint32(subIdx)}).ReceiveReply(mapReply); err != nil {
		return fmt.Errorf("qos egress-map delete: %w", err)
	}
	if mapReply.Retval != 0 {
		return fmt.Errorf("qos egress-map delete retval=%d", mapReply.Retval)
	}
	return nil
}

// qosMarkAlreadyDisabled reports whether VPP refused a mark disable because
// no mark was enabled on the index.
func qosMarkAlreadyDisabled(code api.VPPApiError) bool {
	// A predicate over VPP's open retval set: only these two refusals mean no
	// mark is enabled, and every other code stays a real failure (false).
	//exhaustive:ignore
	switch code {
	case api.NO_MATCHING_INTERFACE: // index past the config vector: no mark was ever enabled
		return true
	case api.VALUE_EXIST: // no map on this index: the mark is already disabled
		return true
	}
	return false
}
