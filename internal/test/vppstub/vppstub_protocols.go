// Design: docs/functional-tests.md -- VPP stub Bond/LACP, L2, QoS, uRPF, IPsec, PPPoE, and VRRP state.
// Related: cmd_vpp_stub.go -- dispatches protocol mutations, dumps, and event subscriptions.
// Related: cmd_vpp_stub_interfaces.go -- registers synthetic sw_if_index entries.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/vnet/bonding/bond.api,
// src/plugins/lacp/lacp.api, src/vnet/l2/l2.api, src/vnet/qos/qos.api,
// src/plugins/urpf/urpf.api, src/vnet/ipsec/ipsec.api, src/plugins/pppoe/pppoe.api,
// and src/plugins/vrrp/vrrp.api.

package vppstub

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/bond"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/l2"
	"go.fd.io/govpp/binapi/lacp"
	"go.fd.io/govpp/binapi/qos"
	"go.fd.io/govpp/binapi/urpf"
	"go.fd.io/govpp/binapi/vrrp"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppStubProtocolsMax        = 4096
	vppStubVRRPAddDelHeader    = 14
	vppStubVRRPAddrWireSize    = 17
	vppStubVRRPTrackHeader     = 8
	vppStubVRRPTrackIfWireSize = 5
)

type vppStubBondRecord struct {
	details bond.SwBondInterfaceDetails
	members []interface_types.InterfaceIndex
}

type vppStubBondMember struct {
	bondSwIf interface_types.InterfaceIndex
	details  bond.SwMemberInterfaceDetails
}

type vppStubBridgeDomain struct {
	id      uint32
	flood   bool
	uuFlood bool
	forward bool
	learn   bool
	arpTerm bool
	arpUfwd bool
	macAge  uint8
	tag     string
	bvi     interface_types.InterfaceIndex
	ifaces  map[interface_types.InterfaceIndex]uint8
}

type vppStubQoSRecordKey struct {
	swIfIndex   interface_types.InterfaceIndex
	inputSource qos.QosSource
}

type vppStubQoSMarkKey struct {
	swIfIndex    uint32
	outputSource qos.QosSource
}

type vppStubURPFKey struct {
	swIfIndex interface_types.InterfaceIndex
	isInput   bool
	af        ip_types.AddressFamily
}

type vppStubVRRPKey struct {
	swIfIndex interface_types.InterfaceIndex
	vrID      uint8
	isIPv6    uint8
}

// vppStubProtocolTable holds Bond, L2, QoS, uRPF, IPsec, PPPoE, and VRRP state
// for the VPP stub. Its zero value is ready for use. Safe for concurrent use.
type vppStubProtocolTable struct {
	mu          sync.Mutex
	bonds       map[interface_types.InterfaceIndex]*vppStubBondRecord
	bondMembers map[interface_types.InterfaceIndex]vppStubBondMember
	bridges     map[uint32]*vppStubBridgeDomain
	ifaceBridge map[interface_types.InterfaceIndex]uint32
	qosMaps     map[uint32]qos.QosEgressMap
	qosMarks    map[vppStubQoSMarkKey]qos.QosMark
	qosRecords  map[vppStubQoSRecordKey]qos.QosRecord
	urpfs       map[vppStubURPFKey]urpf.UrpfInterfaceDetails
	sadEntries  map[uint32]*vppStubIPsecSA
	spds        map[uint32]*vppStubIPsecSPD
	spdIfaces   map[interface_types.InterfaceIndex]uint32 // The number of the SPD on each interface.
	pppoeSess   map[interface_types.InterfaceIndex]pppoe.PppoeSessionDetails
	pppoeCP     map[interface_types.InterfaceIndex]interface_types.InterfaceIndex
	vrrps       map[vppStubVRRPKey]vrrp.VrrpVrDetails
	vrrpTracked map[vppStubVRRPKey][]vrrp.VrrpVrTrackIf
}

// clearInterface drops what VPP drops with an interface. VPP keeps the SPD of the
// interface number, so spdIfaces stays: a new interface with that number is listed as
// bound, although its IPsec features are off (vppStubTrafficTable.clearInterface).
func (table *vppStubProtocolTable) clearInterface(swIfIndex interface_types.InterfaceIndex) {
	table.mu.Lock()
	defer table.mu.Unlock()
	delete(table.bonds, swIfIndex)
	delete(table.bondMembers, swIfIndex)
	if bdID, ok := table.ifaceBridge[swIfIndex]; ok {
		if bd, exists := table.bridges[bdID]; exists {
			delete(bd.ifaces, swIfIndex)
		}
		delete(table.ifaceBridge, swIfIndex)
	}
	for k := range table.qosMarks {
		if k.swIfIndex == uint32(swIfIndex) {
			delete(table.qosMarks, k)
		}
	}
	for k := range table.qosRecords {
		if k.swIfIndex == swIfIndex {
			delete(table.qosRecords, k)
		}
	}
	for k := range table.urpfs {
		if k.swIfIndex == swIfIndex {
			delete(table.urpfs, k)
		}
	}
	delete(table.pppoeSess, swIfIndex)
	delete(table.pppoeCP, swIfIndex)
	for k := range table.vrrps {
		if k.swIfIndex == swIfIndex {
			delete(table.vrrps, k)
			delete(table.vrrpTracked, k)
		}
	}
}

func (table *vppStubProtocolTable) mutate(
	name string,
	body []byte,
	ifaces *vppStubInterfaceTable,
	traffic *vppStubTrafficTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	switch name {
	case "bond_create2":
		return table.bondCreate(body, ifaces)
	case "bond_delete":
		return table.bondDelete(body, ifaces)
	case "bond_add_member":
		return table.bondAddMember(body)
	case "bond_detach_member":
		return table.bondDetachMember(body)
	case "bridge_domain_add_del_v2":
		return table.bridgeDomainAddDel(body)
	case "sw_interface_set_l2_bridge":
		return table.setInterfaceL2Bridge(body)
	case "qos_egress_map_update":
		return table.qosMapUpdate(body)
	case "qos_egress_map_delete":
		return table.qosMapDelete(body)
	case "qos_mark_enable_disable":
		return table.qosMarkEnableDisable(body)
	case "qos_record_enable_disable":
		return table.qosRecordEnableDisable(body)
	case "urpf_update":
		return table.urpfUpdate(body)
	case "ipsec_sad_entry_add_del_v3":
		return table.ipsecSADAddDel(body)
	case "ipsec_spd_add_del":
		return table.ipsecSPDAddDel(body, traffic)
	case "ipsec_spd_entry_add_del_v2":
		return table.ipsecSPDEntryAddDel(body)
	case "ipsec_interface_add_del_spd":
		return table.ipsecInterfaceAddDelSPD(body, ifaces, traffic)
	case "pppoe_add_del_session":
		return table.pppoeAddDelSession(body, ifaces)
	case "pppoe_add_del_cp":
		return table.pppoeAddDelCP(body)
	case "vrrp_vr_add_del":
		return table.vrrpVRAddDel(body)
	case "vrrp_vr_start_stop":
		return table.vrrpVRStartStop(body)
	case "vrrp_vr_track_if_add_del":
		return table.vrrpVRTrackIfAddDel(body)
	default:
		return nil, nil, 0, fmt.Errorf("unsupported stub protocol mutation %q", name)
	}
}

func (table *vppStubProtocolTable) bondCreate(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request bond.BondCreate2
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short bond_create2 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := bond.BondCreate2Reply{SwIfIndex: ^interface_types.InterfaceIndex(0)}

	table.mu.Lock()
	if len(table.bonds) >= vppStubProtocolsMax {
		table.mu.Unlock()
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldSwIfIndex: reply.SwIfIndex}, encoded, 0, err
	}
	id := request.ID
	if id == ^uint32(0) {
		id = uint32(len(table.bonds))
	}
	table.mu.Unlock()

	var tb textbuf.Buffer
	ifName := tb.Str("BondEthernet").Uint(uint64(id)).String()
	swIdx, ok := ifaces.registerSynthetic(ifName, "bond")
	if !ok {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldSwIfIndex: reply.SwIfIndex}, encoded, 0, err
	}

	table.mu.Lock()
	if table.bonds == nil {
		table.bonds = make(map[interface_types.InterfaceIndex]*vppStubBondRecord)
	}
	table.bonds[swIdx] = &vppStubBondRecord{
		details: bond.SwBondInterfaceDetails{
			SwIfIndex:     swIdx,
			ID:            id,
			Mode:          request.Mode,
			Lb:            request.Lb,
			NumaOnly:      request.NumaOnly,
			InterfaceName: ifName,
		},
	}
	table.mu.Unlock()

	reply.SwIfIndex = swIdx
	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldSwIfIndex: swIdx, vppStubFieldID: id, "mode": request.Mode}, encoded, 0, err
}

func (table *vppStubProtocolTable) bondDelete(
	body []byte,
	ifaces *vppStubInterfaceTable,
) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request bond.BondDelete
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short bond_delete body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := bond.BondDeleteReply{}
	var deleted interface_types.InterfaceIndex

	table.mu.Lock()
	if rec, exists := table.bonds[request.SwIfIndex]; exists {
		for _, memberIdx := range rec.members {
			delete(table.bondMembers, memberIdx)
		}
		delete(table.bonds, request.SwIfIndex)
		deleted = request.SwIfIndex
	} else {
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
	}
	table.mu.Unlock()

	if deleted != 0 {
		ifaces.unregisterSynthetic(deleted)
	}
	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex}, encoded, deleted, err
}

func (table *vppStubProtocolTable) bondAddMember(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request bond.BondAddMember
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short bond_add_member body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := bond.BondAddMemberReply{}

	table.mu.Lock()
	rec, exists := table.bonds[request.BondSwIfIndex]
	switch {
	case !exists:
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
	case len(table.bondMembers) >= vppStubProtocolsMax:
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	default:
		if table.bondMembers == nil {
			table.bondMembers = make(map[interface_types.InterfaceIndex]vppStubBondMember)
		}
		if !slices.Contains(rec.members, request.SwIfIndex) {
			rec.members = append(rec.members, request.SwIfIndex)
			rec.details.Members = uint32(len(rec.members)) //nolint:gosec // bounded by vppStubProtocolsMax
			rec.details.ActiveMembers = rec.details.Members
		}
		var tb textbuf.Buffer
		memberName := tb.Str("member").Uint(uint64(request.SwIfIndex)).String()
		table.bondMembers[request.SwIfIndex] = vppStubBondMember{
			bondSwIf: request.BondSwIfIndex,
			details: bond.SwMemberInterfaceDetails{
				SwIfIndex:     request.SwIfIndex,
				InterfaceName: memberName,
				IsPassive:     request.IsPassive,
				IsLongTimeout: request.IsLongTimeout,
				Weight:        1,
			},
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, "bond_sw_if_index": request.BondSwIfIndex}, encoded, 0, err
}

func (table *vppStubProtocolTable) bondDetachMember(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request bond.BondDetachMember
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short bond_detach_member body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := bond.BondDetachMemberReply{}

	table.mu.Lock()
	if member, exists := table.bondMembers[request.SwIfIndex]; exists {
		delete(table.bondMembers, request.SwIfIndex)
		if rec, ok := table.bonds[member.bondSwIf]; ok {
			rec.members = slices.DeleteFunc(rec.members, func(idx interface_types.InterfaceIndex) bool {
				return idx == request.SwIfIndex
			})
			rec.details.Members = uint32(len(rec.members)) //nolint:gosec // bounded by vppStubProtocolsMax
			rec.details.ActiveMembers = rec.details.Members
		}
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex}, encoded, 0, err
}

func (table *vppStubProtocolTable) bridgeDomainAddDel(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request l2.BridgeDomainAddDelV2
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short bridge_domain_add_del_v2 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := l2.BridgeDomainAddDelV2Reply{BdID: request.BdID}

	table.mu.Lock()
	if table.bridges == nil {
		table.bridges = make(map[uint32]*vppStubBridgeDomain)
	}
	if !request.IsAdd {
		if bd, exists := table.bridges[request.BdID]; exists {
			for swIf := range bd.ifaces {
				delete(table.ifaceBridge, swIf)
			}
			delete(table.bridges, request.BdID)
		} else {
			reply.Retval = int32(api.BD_NOT_MODIFIABLE)
		}
	} else if _, exists := table.bridges[request.BdID]; !exists && len(table.bridges) >= vppStubProtocolsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		existing := table.bridges[request.BdID]
		var ifaces map[interface_types.InterfaceIndex]uint8
		if existing != nil {
			ifaces = existing.ifaces
		}
		table.bridges[request.BdID] = &vppStubBridgeDomain{
			id:      request.BdID,
			flood:   request.Flood,
			uuFlood: request.UuFlood,
			forward: request.Forward,
			learn:   request.Learn,
			arpTerm: request.ArpTerm,
			arpUfwd: request.ArpUfwd,
			macAge:  request.MacAge,
			tag:     strings.TrimRight(request.BdTag, "\x00"),
			bvi:     ^interface_types.InterfaceIndex(0),
			ifaces:  ifaces,
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{
		vppStubFieldBdID:  request.BdID,
		vppStubFieldIsAdd: request.IsAdd,
		"learn":           request.Learn,
		"forward":         request.Forward,
		"flood":           request.Flood,
		"uu_flood":        request.UuFlood,
		"bd_tag":          strings.TrimRight(request.BdTag, "\x00"),
	}, encoded, 0, err
}

func (table *vppStubProtocolTable) setInterfaceL2Bridge(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request l2.SwInterfaceSetL2Bridge
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short sw_interface_set_l2_bridge body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := l2.SwInterfaceSetL2BridgeReply{}

	table.mu.Lock()
	if table.ifaceBridge == nil {
		table.ifaceBridge = make(map[interface_types.InterfaceIndex]uint32)
	}
	bdID := request.BdID
	if !request.Enable && bdID == 0 {
		bdID = table.ifaceBridge[request.RxSwIfIndex]
	}
	bd, exists := table.bridges[bdID]
	switch {
	case !exists:
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	case request.Enable:
		if bd.ifaces == nil {
			bd.ifaces = make(map[interface_types.InterfaceIndex]uint8)
		}
		bd.ifaces[request.RxSwIfIndex] = request.Shg
		table.ifaceBridge[request.RxSwIfIndex] = bdID
		if request.PortType == l2.L2_API_PORT_TYPE_BVI {
			bd.bvi = request.RxSwIfIndex
		}
	default:
		delete(bd.ifaces, request.RxSwIfIndex)
		delete(table.ifaceBridge, request.RxSwIfIndex)
		if bd.bvi == request.RxSwIfIndex {
			bd.bvi = ^interface_types.InterfaceIndex(0)
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{"rx_sw_if_index": request.RxSwIfIndex, vppStubFieldBdID: bdID, "port_type": request.PortType, vppStubFieldEnable: request.Enable}, encoded, 0, err
}

func (table *vppStubProtocolTable) qosMapUpdate(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request qos.QosEgressMapUpdate
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short qos_egress_map_update body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := qos.QosEgressMapUpdateReply{}

	table.mu.Lock()
	if table.qosMaps == nil {
		table.qosMaps = make(map[uint32]qos.QosEgressMap)
	}
	if _, exists := table.qosMaps[request.Map.ID]; !exists && len(table.qosMaps) >= vppStubProtocolsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		table.qosMaps[request.Map.ID] = request.Map
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldID: request.Map.ID}, encoded, 0, err
}

func (table *vppStubProtocolTable) qosMapDelete(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request qos.QosEgressMapDelete
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short qos_egress_map_delete body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	reply := qos.QosEgressMapDeleteReply{}

	table.mu.Lock()
	delete(table.qosMaps, request.ID)
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldID: request.ID}, encoded, 0, err
}

func (table *vppStubProtocolTable) qosMarkEnableDisable(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request qos.QosMarkEnableDisable
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short qos_mark_enable_disable body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	key := vppStubQoSMarkKey{swIfIndex: request.Mark.SwIfIndex, outputSource: request.Mark.OutputSource}
	reply := qos.QosMarkEnableDisableReply{}

	table.mu.Lock()
	if table.qosMarks == nil {
		table.qosMarks = make(map[vppStubQoSMarkKey]qos.QosMark)
	}
	if request.Enable {
		if _, exists := table.qosMarks[key]; !exists && len(table.qosMarks) >= vppStubProtocolsMax {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			table.qosMarks[key] = request.Mark
		}
	} else {
		delete(table.qosMarks, key)
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldEnable: request.Enable, vppStubFieldSwIfIndex: request.Mark.SwIfIndex, "map_id": request.Mark.MapID}, encoded, 0, err
}

func (table *vppStubProtocolTable) qosRecordEnableDisable(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request qos.QosRecordEnableDisable
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short qos_record_enable_disable body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	key := vppStubQoSRecordKey{swIfIndex: request.Record.SwIfIndex, inputSource: request.Record.InputSource}
	reply := qos.QosRecordEnableDisableReply{}

	table.mu.Lock()
	if table.qosRecords == nil {
		table.qosRecords = make(map[vppStubQoSRecordKey]qos.QosRecord)
	}
	if request.Enable {
		if _, exists := table.qosRecords[key]; !exists && len(table.qosRecords) >= vppStubProtocolsMax {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			table.qosRecords[key] = request.Record
		}
	} else {
		delete(table.qosRecords, key)
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldEnable: request.Enable, vppStubFieldSwIfIndex: request.Record.SwIfIndex}, encoded, 0, err
}

func (table *vppStubProtocolTable) urpfUpdate(body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	var request urpf.UrpfUpdate
	if len(body) < request.Size() {
		return nil, nil, 0, fmt.Errorf("short urpf_update body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, 0, err
	}
	key := vppStubURPFKey{swIfIndex: request.SwIfIndex, isInput: request.IsInput, af: request.Af}
	reply := urpf.UrpfUpdateReply{}

	table.mu.Lock()
	if table.urpfs == nil {
		table.urpfs = make(map[vppStubURPFKey]urpf.UrpfInterfaceDetails)
	}
	if request.Mode == urpf.URPF_API_MODE_OFF {
		delete(table.urpfs, key)
	} else if _, exists := table.urpfs[key]; !exists && len(table.urpfs) >= vppStubProtocolsMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		table.urpfs[key] = urpf.UrpfInterfaceDetails{
			SwIfIndex: request.SwIfIndex,
			IsInput:   request.IsInput,
			Mode:      request.Mode,
			Af:        request.Af,
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, "is_input": request.IsInput, "mode": request.Mode, "af": request.Af}, encoded, 0, err
}

func (state *vppStubState) serveProtocolDump(
	writer io.Writer,
	name string,
	contextID uint32,
	body []byte,
) error {
	switch name {
	case "sw_bond_interface_dump":
		var request bond.SwBondInterfaceDump
		if len(body) < request.Size() {
			return fmt.Errorf("short sw_bond_interface_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []bond.SwBondInterfaceDetails
		for idx, rec := range state.protocols.bonds {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != idx {
				continue
			}
			rows = append(rows, rec.details)
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "sw_bond_interface_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "sw_member_interface_dump":
		var request bond.SwMemberInterfaceDump
		if len(body) < request.Size() {
			return fmt.Errorf("short sw_member_interface_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []bond.SwMemberInterfaceDetails
		for _, member := range state.protocols.bondMembers {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != member.bondSwIf {
				continue
			}
			rows = append(rows, member.details)
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "sw_member_interface_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "sw_interface_lacp_dump":
		var request lacp.SwInterfaceLacpDump
		if len(body) < request.Size() {
			return fmt.Errorf("short sw_interface_lacp_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []lacp.SwInterfaceLacpDetails
		for _, member := range state.protocols.bondMembers {
			bondName := ""
			if b, ok := state.protocols.bonds[member.bondSwIf]; ok {
				bondName = b.details.InterfaceName
			}
			rows = append(rows, lacp.SwInterfaceLacpDetails{
				SwIfIndex:         member.details.SwIfIndex,
				InterfaceName:     member.details.InterfaceName,
				BondInterfaceName: bondName,
			})
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "sw_interface_lacp_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "bridge_domain_dump":
		var request l2.BridgeDomainDump
		if len(body) < request.Size() {
			return fmt.Errorf("short bridge_domain_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []l2.BridgeDomainDetails
		for bdID, bd := range state.protocols.bridges {
			if request.BdID != ^uint32(0) && request.BdID != bdID {
				continue
			}
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) {
				if _, hasIf := bd.ifaces[request.SwIfIndex]; !hasIf {
					continue
				}
			}
			var members []l2.BridgeDomainSwIf
			for swIf, shg := range bd.ifaces {
				members = append(members, l2.BridgeDomainSwIf{
					SwIfIndex: swIf,
					Shg:       shg,
				})
			}
			rows = append(rows, l2.BridgeDomainDetails{
				BdID:           bd.id,
				Flood:          bd.flood,
				UuFlood:        bd.uuFlood,
				Forward:        bd.forward,
				Learn:          bd.learn,
				ArpTerm:        bd.arpTerm,
				ArpUfwd:        bd.arpUfwd,
				MacAge:         bd.macAge,
				BdTag:          bd.tag,
				BviSwIfIndex:   bd.bvi,
				UuFwdSwIfIndex: ^interface_types.InterfaceIndex(0),
				NSwIfs:         uint32(len(members)), //nolint:gosec // bounded by vppStubProtocolsMax
				SwIfDetails:    members,
			})
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "bridge_domain_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "l2_xconnect_dump":
		var request l2.L2XconnectDump
		if len(body) < request.Size() {
			return fmt.Errorf("short l2_xconnect_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		return state.writeLog(name, contextID, map[string]any{vppStubFieldCount: 0})
	case "qos_record_dump":
		var request qos.QosRecordDump
		if len(body) < request.Size() {
			return fmt.Errorf("short qos_record_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		rows := make([]qos.QosRecord, 0, len(state.protocols.qosRecords))
		for _, rec := range state.protocols.qosRecords {
			rows = append(rows, rec)
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			details := qos.QosRecordDetails{Record: rows[i]}
			if err := state.writeDumpReply(writer, "qos_record_details", contextID, &details); err != nil {
				return err
			}
		}
		return nil
	case "urpf_interface_dump":
		var request urpf.UrpfInterfaceDump
		if len(body) < request.Size() {
			return fmt.Errorf("short urpf_interface_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.protocols.mu.Lock()
		var rows []urpf.UrpfInterfaceDetails
		for _, rec := range state.protocols.urpfs {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != rec.SwIfIndex {
				continue
			}
			rows = append(rows, rec)
		}
		state.protocols.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "urpf_interface_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	default:
		return state.serveIPsecPPPoEVRRPDump(writer, name, contextID, body)
	}
}
