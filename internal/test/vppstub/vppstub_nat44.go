// Design: docs/functional-tests.md -- VPP stub NAT44-ED tables.
// Related: cmd_vpp_stub.go -- dispatches NAT44-ED mutations and dumps.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/plugins/nat/nat44-ed/nat44_ed.api.

package vppstub

import (
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/nat_types"
)

const vppStubNAT44Max = 4096

type vppStubNAT44StaticKey struct {
	localIP   ip_types.IP4Address
	extIP     ip_types.IP4Address
	extSwIf   interface_types.InterfaceIndex
	proto     uint8
	localPort uint16
	extPort   uint16
	vrfID     uint32
}

type vppStubNAT44IfaceKey struct {
	swIfIndex interface_types.InterfaceIndex
	flags     nat_types.NatConfigFlags
}

// vppStubNAT44Table holds NAT44-ED plugin, address pool, interface, output
// interface, and static mapping state for the VPP stub. Safe for concurrent use.
type vppStubNAT44Table struct {
	mu           sync.Mutex
	enabled      bool
	forwarding   bool
	insideVrf    uint32
	outsideVrf   uint32
	flags        nat44_ed.Nat44ConfigFlags
	addrs        []nat44_ed.Nat44AddressDetails
	ifAddrs      []nat44_ed.Nat44InterfaceAddrDetails
	ifaces       map[vppStubNAT44IfaceKey]nat44_ed.Nat44InterfaceDetails
	outputIfaces []interface_types.InterfaceIndex
	mappings     map[vppStubNAT44StaticKey]nat44_ed.Nat44StaticMappingDetails
}

func (table *vppStubNAT44Table) clearInterface(swIfIndex interface_types.InterfaceIndex) {
	table.mu.Lock()
	defer table.mu.Unlock()
	table.ifAddrs = slices.DeleteFunc(table.ifAddrs, func(d nat44_ed.Nat44InterfaceAddrDetails) bool {
		return d.SwIfIndex == swIfIndex
	})
	for key := range table.ifaces {
		if key.swIfIndex == swIfIndex {
			delete(table.ifaces, key)
		}
	}
	table.outputIfaces = slices.DeleteFunc(table.outputIfaces, func(idx interface_types.InterfaceIndex) bool {
		return idx == swIfIndex
	})
}

func (table *vppStubNAT44Table) mutate(name string, body []byte) (map[string]any, []byte, error) {
	switch name {
	case "nat44_ed_plugin_enable_disable":
		var request nat44_ed.Nat44EdPluginEnableDisable
		if len(body) < request.Size() {
			return nil, nil, fmt.Errorf("short nat44_ed_plugin_enable_disable body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, err
		}
		table.mu.Lock()
		table.enabled = request.Enable
		table.insideVrf = request.InsideVrf
		table.outsideVrf = request.OutsideVrf
		table.flags = request.Flags
		table.mu.Unlock()
		reply := nat44_ed.Nat44EdPluginEnableDisableReply{}
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldEnable: request.Enable}, encoded, err
	case "nat44_forwarding_enable_disable":
		var request nat44_ed.Nat44ForwardingEnableDisable
		if len(body) < request.Size() {
			return nil, nil, fmt.Errorf("short nat44_forwarding_enable_disable body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, err
		}
		table.mu.Lock()
		table.forwarding = request.Enable
		table.mu.Unlock()
		reply := nat44_ed.Nat44ForwardingEnableDisableReply{}
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldEnable: request.Enable}, encoded, err
	case "nat44_add_del_address_range":
		return table.mutateAddrRange(body)
	case "nat44_add_del_interface_addr":
		return table.mutateIfaceAddr(body)
	case "nat44_add_del_static_mapping_v2":
		return table.mutateStaticMapping(body)
	case "nat44_ed_add_del_output_interface":
		return table.mutateOutputIface(body)
	case "nat44_interface_add_del_feature":
		return table.mutateIfaceFeature(body)
	case "nat44_show_running_config":
		var request nat44_ed.Nat44ShowRunningConfig
		if len(body) < request.Size() {
			return nil, nil, fmt.Errorf("short nat44_show_running_config body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, err
		}
		table.mu.Lock()
		reply := nat44_ed.Nat44ShowRunningConfigReply{
			InsideVrf:         table.insideVrf,
			OutsideVrf:        table.outsideVrf,
			ForwardingEnabled: table.forwarding,
			Flags:             table.flags,
		}
		table.mu.Unlock()
		encoded, err := reply.Marshal(nil)
		return map[string]any{}, encoded, err
	default:
		return nil, nil, fmt.Errorf("unsupported stub NAT44 mutation %q", name)
	}
}

func (table *vppStubNAT44Table) mutateAddrRange(body []byte) (map[string]any, []byte, error) {
	var request nat44_ed.Nat44AddDelAddressRange
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short nat44_add_del_address_range body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	start := binary.BigEndian.Uint32(request.FirstIPAddress[:])
	end := binary.BigEndian.Uint32(request.LastIPAddress[:])
	reply := nat44_ed.Nat44AddDelAddressRangeReply{}
	if end < start {
		reply.Retval = int32(api.INVALID_VALUE)
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldIsAdd: request.IsAdd}, encoded, err
	}
	if end-start > vppStubNAT44Max {
		reply.Retval = int32(api.INVALID_VALUE)
		encoded, err := reply.Marshal(nil)
		return map[string]any{vppStubFieldIsAdd: request.IsAdd}, encoded, err
	}

	table.mu.Lock()
	for cur := uint64(start); cur <= uint64(end); cur++ {
		var addr ip_types.IP4Address
		binary.BigEndian.PutUint32(addr[:], uint32(cur)) //nolint:gosec // bounded by uint32 IPv4 range
		if !request.IsAdd {
			table.addrs = slices.DeleteFunc(table.addrs, func(d nat44_ed.Nat44AddressDetails) bool {
				return d.IPAddress == addr && d.VrfID == request.VrfID
			})
			continue
		}
		exists := false
		for _, d := range table.addrs {
			if d.IPAddress == addr && d.VrfID == request.VrfID {
				exists = true
				break
			}
		}
		if !exists {
			if len(table.addrs) >= vppStubNAT44Max {
				reply.Retval = int32(api.LIMIT_EXCEEDED)
				break
			}
			table.addrs = append(table.addrs, nat44_ed.Nat44AddressDetails{
				IPAddress: addr,
				Flags:     request.Flags,
				VrfID:     request.VrfID,
			})
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: request.IsAdd, vppStubFieldVrfID: request.VrfID}, encoded, err
}

func (table *vppStubNAT44Table) mutateIfaceAddr(body []byte) (map[string]any, []byte, error) {
	var request nat44_ed.Nat44AddDelInterfaceAddr
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short nat44_add_del_interface_addr body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := nat44_ed.Nat44AddDelInterfaceAddrReply{}

	table.mu.Lock()
	if request.IsAdd {
		exists := false
		for _, d := range table.ifAddrs {
			if d.SwIfIndex == request.SwIfIndex {
				exists = true
				break
			}
		}
		if !exists {
			if len(table.ifAddrs) >= vppStubNAT44Max {
				reply.Retval = int32(api.LIMIT_EXCEEDED)
			} else {
				table.ifAddrs = append(table.ifAddrs, nat44_ed.Nat44InterfaceAddrDetails{
					SwIfIndex: request.SwIfIndex,
					Flags:     request.Flags,
				})
			}
		}
	} else {
		table.ifAddrs = slices.DeleteFunc(table.ifAddrs, func(d nat44_ed.Nat44InterfaceAddrDetails) bool {
			return d.SwIfIndex == request.SwIfIndex
		})
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: request.IsAdd, vppStubFieldSwIfIndex: request.SwIfIndex}, encoded, err
}

func (table *vppStubNAT44Table) mutateStaticMapping(body []byte) (map[string]any, []byte, error) {
	var request nat44_ed.Nat44AddDelStaticMappingV2
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short nat44_add_del_static_mapping_v2 body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	key := vppStubNAT44StaticKey{
		localIP:   request.LocalIPAddress,
		extIP:     request.ExternalIPAddress,
		extSwIf:   request.ExternalSwIfIndex,
		proto:     request.Protocol,
		localPort: request.LocalPort,
		extPort:   request.ExternalPort,
		vrfID:     request.VrfID,
	}
	reply := nat44_ed.Nat44AddDelStaticMappingV2Reply{}

	table.mu.Lock()
	if table.mappings == nil {
		table.mappings = make(map[vppStubNAT44StaticKey]nat44_ed.Nat44StaticMappingDetails)
	}
	if request.IsAdd {
		if _, exists := table.mappings[key]; !exists && len(table.mappings) >= vppStubNAT44Max {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			table.mappings[key] = nat44_ed.Nat44StaticMappingDetails{
				Flags:             request.Flags,
				LocalIPAddress:    request.LocalIPAddress,
				ExternalIPAddress: request.ExternalIPAddress,
				Protocol:          request.Protocol,
				LocalPort:         request.LocalPort,
				ExternalPort:      request.ExternalPort,
				ExternalSwIfIndex: request.ExternalSwIfIndex,
				VrfID:             request.VrfID,
				Tag:               strings.TrimRight(request.Tag, "\x00"),
			}
		}
	} else {
		if _, exists := table.mappings[key]; exists {
			delete(table.mappings, key)
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: request.IsAdd, vppStubFieldVrfID: request.VrfID}, encoded, err
}

func (table *vppStubNAT44Table) mutateOutputIface(body []byte) (map[string]any, []byte, error) {
	var request nat44_ed.Nat44EdAddDelOutputInterface
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short nat44_ed_add_del_output_interface body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := nat44_ed.Nat44EdAddDelOutputInterfaceReply{}

	table.mu.Lock()
	if !request.IsAdd {
		table.outputIfaces = slices.DeleteFunc(table.outputIfaces, func(idx interface_types.InterfaceIndex) bool {
			return idx == request.SwIfIndex
		})
	} else if !slices.Contains(table.outputIfaces, request.SwIfIndex) {
		if len(table.outputIfaces) >= vppStubNAT44Max {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			table.outputIfaces = append(table.outputIfaces, request.SwIfIndex)
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: request.IsAdd, vppStubFieldSwIfIndex: request.SwIfIndex}, encoded, err
}

func (table *vppStubNAT44Table) mutateIfaceFeature(body []byte) (map[string]any, []byte, error) {
	var request nat44_ed.Nat44InterfaceAddDelFeature
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short nat44_interface_add_del_feature body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	key := vppStubNAT44IfaceKey{
		swIfIndex: request.SwIfIndex,
		flags:     request.Flags,
	}
	reply := nat44_ed.Nat44InterfaceAddDelFeatureReply{}

	table.mu.Lock()
	if table.ifaces == nil {
		table.ifaces = make(map[vppStubNAT44IfaceKey]nat44_ed.Nat44InterfaceDetails)
	}
	if !request.IsAdd {
		delete(table.ifaces, key)
	} else if _, exists := table.ifaces[key]; !exists && len(table.ifaces) >= vppStubNAT44Max {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		table.ifaces[key] = nat44_ed.Nat44InterfaceDetails{
			Flags:     request.Flags,
			SwIfIndex: request.SwIfIndex,
		}
	}
	table.mu.Unlock()

	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldIsAdd: request.IsAdd, vppStubFieldSwIfIndex: request.SwIfIndex, vppStubFieldFlags: request.Flags}, encoded, err
}

func (state *vppStubState) serveNAT44Dump(
	writer io.Writer,
	name string,
	contextID uint32,
	body []byte,
) error {
	switch name {
	case "nat44_address_dump":
		var request nat44_ed.Nat44AddressDump
		if len(body) < request.Size() {
			return fmt.Errorf("short nat44_address_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.nat44.mu.Lock()
		rows := slices.Clone(state.nat44.addrs)
		state.nat44.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "nat44_address_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "nat44_interface_addr_dump":
		var request nat44_ed.Nat44InterfaceAddrDump
		if len(body) < request.Size() {
			return fmt.Errorf("short nat44_interface_addr_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.nat44.mu.Lock()
		rows := slices.Clone(state.nat44.ifAddrs)
		state.nat44.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "nat44_interface_addr_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "nat44_interface_dump":
		var request nat44_ed.Nat44InterfaceDump
		if len(body) < request.Size() {
			return fmt.Errorf("short nat44_interface_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.nat44.mu.Lock()
		rows := make([]nat44_ed.Nat44InterfaceDetails, 0, len(state.nat44.ifaces))
		for _, details := range state.nat44.ifaces {
			rows = append(rows, details)
		}
		state.nat44.mu.Unlock()
		slices.SortFunc(rows, func(a, b nat44_ed.Nat44InterfaceDetails) int {
			return int(a.SwIfIndex) - int(b.SwIfIndex)
		})
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "nat44_interface_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "nat44_static_mapping_dump":
		var request nat44_ed.Nat44StaticMappingDump
		if len(body) < request.Size() {
			return fmt.Errorf("short nat44_static_mapping_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.nat44.mu.Lock()
		rows := make([]nat44_ed.Nat44StaticMappingDetails, 0, len(state.nat44.mappings))
		for _, details := range state.nat44.mappings {
			rows = append(rows, details)
		}
		state.nat44.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "nat44_static_mapping_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "nat44_ed_output_interface_get":
		var request nat44_ed.Nat44EdOutputInterfaceGet
		if len(body) < request.Size() {
			return fmt.Errorf("short nat44_ed_output_interface_get body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.nat44.mu.Lock()
		ifaces := slices.Clone(state.nat44.outputIfaces)
		state.nat44.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{"cursor": request.Cursor, vppStubFieldCount: len(ifaces)}); err != nil {
			return err
		}
		for _, idx := range ifaces {
			details := nat44_ed.Nat44EdOutputInterfaceDetails{SwIfIndex: idx}
			if err := state.writeDumpReply(writer, "nat44_ed_output_interface_details", contextID, &details); err != nil {
				return err
			}
		}
		reply := nat44_ed.Nat44EdOutputInterfaceGetReply{Cursor: ^uint32(0)}
		return state.writeDumpReply(writer, "nat44_ed_output_interface_get_reply", contextID, &reply)
	default:
		return fmt.Errorf("unsupported stub NAT44 dump %q", name)
	}
}
