// Design: docs/functional-tests.md -- VPP stub interface state readback.
// Related: cmd_vpp_stub.go -- acknowledged mutations and framed dump dispatch.
// Related: cmd_vpp_stub_acl.go -- clears interface ACL bindings on delete.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/vnet/interface.api
// and src/vnet/ip/ip.api; generated GoVPP messages carry Ze's requests/replies.
// Native loopback names: src/vnet/ethernet/interface.c,
// format_simulated_ethernet_name and loopback_instance_alloc.

package vppstub

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/pipe"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"
)

// The stub bounds retained test state independently of a client's lifetime.
const (
	vppStubInterfacesMax  = 4096
	vppStubAddressesMax   = 1024
	vppStubEventSubsMax   = 256
	vppStubEventWriteWait = 200 * time.Millisecond
)

type vppStubIfTableKey struct {
	swIfIndex interface_types.InterfaceIndex
	isIPv6    bool
}

type vppStubEventSub struct {
	conn net.Conn
	pid  uint32
}

// vppStubEventHub retains armed client connections for asynchronous VPP event
// messages. Safe for concurrent use; callers snapshot subscribers and release
// the mutex before any socket I/O.
type vppStubEventHub struct {
	mu   sync.Mutex
	subs map[net.Conn]uint32
}

func (hub *vppStubEventHub) configure(conn net.Conn, enable bool, pid uint32) api.VPPApiError {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if !enable {
		delete(hub.subs, conn)
		return 0
	}
	if hub.subs == nil {
		hub.subs = make(map[net.Conn]uint32)
	}
	if _, exists := hub.subs[conn]; !exists {
		if len(hub.subs) >= vppStubEventSubsMax {
			return api.LIMIT_EXCEEDED
		}
	}
	hub.subs[conn] = pid
	return 0
}

func (hub *vppStubEventHub) remove(conn net.Conn) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	delete(hub.subs, conn)
}

func (hub *vppStubEventHub) snapshot() []vppStubEventSub {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	out := make([]vppStubEventSub, 0, len(hub.subs))
	for conn, pid := range hub.subs {
		out = append(out, vppStubEventSub{conn: conn, pid: pid})
	}
	return out
}

type vppStubLateIface struct {
	Name string
	When string
}

func parseVPPStubLateIface(value string) (vppStubLateIface, error) {
	name, when, found := strings.Cut(value, ":when=")
	if !found {
		return vppStubLateIface{}, fmt.Errorf("vpp stub: --late-iface %q must have form <name>:when=<path>", value)
	}
	if strings.TrimSpace(name) == "" {
		return vppStubLateIface{}, fmt.Errorf("vpp stub: --late-iface %q has empty interface name", value)
	}
	if strings.TrimSpace(when) == "" {
		return vppStubLateIface{}, fmt.Errorf("vpp stub: --late-iface %q has empty trigger path", value)
	}
	return vppStubLateIface{Name: name, When: when}, nil
}

type vppStubNoCarrier struct {
	Name  string
	While string
}

func parseVPPStubNoCarrier(value string) (vppStubNoCarrier, error) {
	name, whilePath, found := strings.Cut(value, ":while=")
	if !found {
		return vppStubNoCarrier{}, fmt.Errorf("vpp stub: --no-carrier %q must have form <port>:while=<path>", value)
	}
	if strings.TrimSpace(name) == "" {
		return vppStubNoCarrier{}, fmt.Errorf("vpp stub: --no-carrier %q has empty port name", value)
	}
	if strings.TrimSpace(whilePath) == "" {
		return vppStubNoCarrier{}, fmt.Errorf("vpp stub: --no-carrier %q has empty trigger path", value)
	}
	return vppStubNoCarrier{Name: name, While: whilePath}, nil
}

// vppStubInterfaceTable is safe for concurrent use. Its zero value is an empty
// table. It retains the interfaces this stub created and their addresses.
type vppStubInterfaceTable struct {
	mu             sync.Mutex
	links          map[interface_types.InterfaceIndex]*vppStubInterface
	pipes          map[interface_types.InterfaceIndex]*vppStubPipe
	vrfs           map[vppStubIfTableKey]uint32
	hasIPTable     func(isIP6 bool, tableID uint32) bool
	dadEnabled     bool
	dadTx          uint8
	dadDelay       float64
	lateIfaces     []vppStubLateIface
	lateRegistered map[string]bool
	noCarriers     []vppStubNoCarrier
	noCarrierDown  map[string]bool
}

type vppStubPipe struct {
	parentIdx interface_types.InterfaceIndex
	ends      [2]interface_types.InterfaceIndex
	instance  uint32
}

type vppStubInterface struct {
	details   interfaces.SwInterfaceDetails
	addresses []ip_types.AddressWithPrefix
	isSubif   bool
	isPipeEnd bool
	ipip      *ipip.IpipTunnel
}

// exists reports whether swIfIndex names a live interface in the stub.
func (table *vppStubInterfaceTable) exists(swIfIndex interface_types.InterfaceIndex) bool {
	table.mu.Lock()
	defer table.mu.Unlock()
	_, ok := table.links[swIfIndex]
	return ok
}

// allocateIndexLocked returns the lowest free software interface index in
// [1, vppStubInterfacesMax] or (0, false) when full. Caller MUST hold table.mu.
func (table *vppStubInterfaceTable) allocateIndexLocked() (interface_types.InterfaceIndex, bool) {
	for index := interface_types.InterfaceIndex(1); index <= vppStubInterfacesMax; index++ {
		if _, exists := table.links[index]; exists {
			continue
		}
		if table.links == nil {
			table.links = make(map[interface_types.InterfaceIndex]*vppStubInterface)
		}
		return index, true
	}
	return 0, false
}

// allocateIPIPInstanceLocked returns the lowest free IPIP tunnel instance.
// Caller MUST hold table.mu.
func (table *vppStubInterfaceTable) allocateIPIPInstanceLocked(requested uint32) uint32 {
	if requested != ^uint32(0) {
		return requested
	}
	for instance := range uint32(vppStubInterfacesMax) {
		used := false
		for _, link := range table.links {
			if link.ipip == nil {
				continue
			}
			if link.ipip.Instance == instance {
				used = true
				break
			}
		}
		if !used {
			return instance
		}
	}
	return 0
}

func (table *vppStubInterfaceTable) allocatePipeInstanceLocked(isSpecified bool, requested uint32) (uint32, bool) {
	if isSpecified {
		for _, p := range table.pipes {
			if p.instance == requested {
				return 0, false
			}
		}
		return requested, true
	}
	for instance := range uint32(vppStubInterfacesMax) {
		used := false
		for _, p := range table.pipes {
			if p.instance == instance {
				used = true
				break
			}
		}
		if !used {
			return instance, true
		}
	}
	return 0, false
}

// registerSynthetic allocates an interface slot for a domain tunnel, bond, or
// PPPoE session so sw_interface_dump and interface mutations operate on it.
func (table *vppStubInterfaceTable) registerSynthetic(
	ifName string,
	devType string,
) (interface_types.InterfaceIndex, bool) {
	table.mu.Lock()
	defer table.mu.Unlock()
	index, ok := table.allocateIndexLocked()
	if !ok {
		return 0, false
	}
	details := interfaces.SwInterfaceDetails{
		SwIfIndex:        index,
		SupSwIfIndex:     uint32(index),
		InterfaceName:    ifName,
		InterfaceDevType: devType,
	}
	table.links[index] = &vppStubInterface{details: details}
	return index, true
}

func (table *vppStubInterfaceTable) unregisterSynthetic(swIfIndex interface_types.InterfaceIndex) {
	table.mu.Lock()
	defer table.mu.Unlock()
	if _, exists := table.links[swIfIndex]; !exists {
		return
	}
	table.deleteLinkLocked(swIfIndex)
}

func (table *vppStubInterfaceTable) deleteLinkLocked(swIfIndex interface_types.InterfaceIndex) {
	delete(table.links, swIfIndex)
	delete(table.vrfs, vppStubIfTableKey{swIfIndex: swIfIndex, isIPv6: false})
	delete(table.vrfs, vppStubIfTableKey{swIfIndex: swIfIndex, isIPv6: true})
}

// mutate applies the interface operations used by the functional suite.
// Generated decoders need a complete body: validate each size before decoding.
// deleted is non-zero when an interface was removed so the caller can clear
// dependent bindings outside table.mu.
func (table *vppStubInterfaceTable) mutate(
	name string,
	body []byte,
) (map[string]any, []byte, interface_types.InterfaceIndex, *interfaces.SwInterfaceEvent, error) {
	table.mu.Lock()
	defer table.mu.Unlock()
	fields := make(map[string]any)
	var deleted interface_types.InterfaceIndex
	var event *interfaces.SwInterfaceEvent
	switch name {
	case "create_loopback":
		var request interfaces.CreateLoopback
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short create_loopback body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.CreateLoopbackReply{Retval: int32(api.LIMIT_EXCEEDED), SwIfIndex: ^interface_types.InterfaceIndex(0)}
		if index, ok := table.allocateIndexLocked(); ok {
			var ifName textbuf.Buffer
			ifName.Str("loop").Uint(uint64(index - 1))
			details := interfaces.SwInterfaceDetails{
				SwIfIndex: index, SupSwIfIndex: uint32(index),
				L2Address:        request.MacAddress,
				InterfaceName:    ifName.String(),
				InterfaceDevType: "Loopback",
			}
			if details.L2Address == [6]uint8{} {
				details.L2Address[0], details.L2Address[1] = 0xde, 0xad
				details.L2Address[5] = byte(index - 1) //nolint:gosec // VPP uses the low instance octet in its default MAC.
			}
			table.links[index] = &vppStubInterface{details: details}
			reply.Retval, reply.SwIfIndex = 0, index
			event = &interfaces.SwInterfaceEvent{SwIfIndex: index, Flags: 0}
		}
		fields["mac_address"] = net.HardwareAddr(request.MacAddress[:]).String()
		fields[vppStubFieldSwIfIndex] = reply.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, event, err
	case "delete_loopback":
		var request interfaces.DeleteLoopback
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short delete_loopback body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.DeleteLoopbackReply{}
		if _, exists := table.links[request.SwIfIndex]; exists {
			table.deleteLinkLocked(request.SwIfIndex)
			deleted = request.SwIfIndex
			event = &interfaces.SwInterfaceEvent{SwIfIndex: deleted, Deleted: true}
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex] = request.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, event, err
	case "create_vlan_subif":
		var request interfaces.CreateVlanSubif
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short create_vlan_subif body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.CreateVlanSubifReply{Retval: 0, SwIfIndex: ^interface_types.InterfaceIndex(0)}
		parent, parentExists := table.links[request.SwIfIndex]
		switch {
		case !parentExists:
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		case table.hasVLANSubifLocked(request.SwIfIndex, request.VlanID):
			reply.Retval = int32(api.VLAN_ALREADY_EXISTS)
		default:
			if index, ok := table.allocateIndexLocked(); ok {
				var tb textbuf.Buffer
				subName := tb.Str(parent.details.InterfaceName).Byte('.').Uint(uint64(request.VlanID)).String()
				details := interfaces.SwInterfaceDetails{
					SwIfIndex:        index,
					SupSwIfIndex:     uint32(request.SwIfIndex),
					SubID:            request.VlanID,
					SubNumberOfTags:  1,
					SubOuterVlanID:   uint16(request.VlanID), //nolint:gosec // VLAN ID is 1..4094
					SubIfFlags:       interface_types.SUB_IF_API_FLAG_ONE_TAG | interface_types.SUB_IF_API_FLAG_EXACT_MATCH,
					Flags:            parent.details.Flags & interface_types.IF_STATUS_API_FLAG_LINK_UP,
					InterfaceName:    subName,
					InterfaceDevType: parent.details.InterfaceDevType,
					LinkMtu:          parent.details.LinkMtu,
				}
				table.links[index] = &vppStubInterface{details: details, isSubif: true}
				reply.SwIfIndex = index
				event = &interfaces.SwInterfaceEvent{SwIfIndex: index, Flags: 0}
			} else {
				reply.Retval = int32(api.LIMIT_EXCEEDED)
			}
		}
		fields["parent_sw_if_index"] = request.SwIfIndex
		fields["vlan_id"] = request.VlanID
		fields[vppStubFieldSwIfIndex] = reply.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, event, err
	case "delete_subif":
		var request interfaces.DeleteSubif
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short delete_subif body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.DeleteSubifReply{Retval: int32(api.INVALID_SW_IF_INDEX)}
		if link, exists := table.links[request.SwIfIndex]; exists {
			if link.isSubif {
				table.deleteLinkLocked(request.SwIfIndex)
				deleted = request.SwIfIndex
				event = &interfaces.SwInterfaceEvent{SwIfIndex: deleted, Deleted: true}
				reply.Retval = 0
			} else {
				reply.Retval = int32(api.INVALID_SUB_SW_IF_INDEX)
			}
		}
		fields[vppStubFieldSwIfIndex] = request.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, event, err
	case "ipip_add_tunnel":
		var request ipip.IpipAddTunnel
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short ipip_add_tunnel body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := ipip.IpipAddTunnelReply{Retval: int32(api.LIMIT_EXCEEDED), SwIfIndex: ^interface_types.InterfaceIndex(0)}
		var instance uint32
		if index, ok := table.allocateIndexLocked(); ok {
			instance = table.allocateIPIPInstanceLocked(request.Tunnel.Instance)
			var tb textbuf.Buffer
			ifName := tb.Str("ipip").Uint(uint64(instance)).String()
			tun := request.Tunnel
			tun.Instance = instance
			tun.SwIfIndex = index
			details := interfaces.SwInterfaceDetails{
				SwIfIndex:        index,
				SupSwIfIndex:     uint32(index),
				InterfaceName:    ifName,
				InterfaceDevType: "IPIP tunnel device",
			}
			table.links[index] = &vppStubInterface{details: details, ipip: &tun}
			reply.Retval, reply.SwIfIndex = 0, index
		}
		fields[vppStubFieldSwIfIndex] = reply.SwIfIndex
		fields["instance"] = instance
		fields[vppStubFieldTableID] = request.Tunnel.TableID
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "ipip_del_tunnel":
		var request ipip.IpipDelTunnel
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short ipip_del_tunnel body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := ipip.IpipDelTunnelReply{Retval: int32(api.INVALID_SW_IF_INDEX)}
		if link, exists := table.links[request.SwIfIndex]; exists {
			if link.ipip != nil {
				table.deleteLinkLocked(request.SwIfIndex)
				deleted = request.SwIfIndex
				event = &interfaces.SwInterfaceEvent{SwIfIndex: deleted, Deleted: true}
				reply.Retval = 0
			}
		}
		fields[vppStubFieldSwIfIndex] = request.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, event, err
	case "sw_interface_set_flags":
		var request interfaces.SwInterfaceSetFlags
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_set_flags body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceSetFlagsReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			wantUp := request.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0
			needsParentUp := link.isSubif || link.isPipeEnd
			switch {
			case needsParentUp && wantUp && !table.parentAdminUpLocked(link.details.SupSwIfIndex):
				reply.Retval = int32(api.INVALID_SUB_SW_IF_INDEX)
			case needsParentUp:
				oldFlags := link.details.Flags
				var newFlags interface_types.IfStatusFlags
				if wantUp {
					newFlags |= interface_types.IF_STATUS_API_FLAG_ADMIN_UP
				}
				if table.parentLinkUpLocked(link.details.SupSwIfIndex) {
					newFlags |= interface_types.IF_STATUS_API_FLAG_LINK_UP
				}
				link.details.Flags = newFlags
				if (oldFlags & interface_types.IF_STATUS_API_FLAG_ADMIN_UP) != (newFlags & interface_types.IF_STATUS_API_FLAG_ADMIN_UP) {
					event = &interfaces.SwInterfaceEvent{
						SwIfIndex: request.SwIfIndex,
						Flags:     newFlags & interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
					}
				}
			default:
				oldFlags := link.details.Flags
				var newFlags interface_types.IfStatusFlags
				if wantUp {
					newFlags = interface_types.IF_STATUS_API_FLAG_ADMIN_UP
					if !table.isNoCarrierLocked(strings.TrimRight(link.details.InterfaceName, "\x00")) {
						newFlags |= interface_types.IF_STATUS_API_FLAG_LINK_UP
					}
				}
				if newFlags != oldFlags {
					link.details.Flags = newFlags
					table.propagateLinkUpToChildrenLocked(request.SwIfIndex, newFlags&interface_types.IF_STATUS_API_FLAG_LINK_UP != 0)
					event = &interfaces.SwInterfaceEvent{
						SwIfIndex: request.SwIfIndex,
						Flags:     newFlags,
					}
				}
			}
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex], fields[vppStubFieldFlags] = request.SwIfIndex, request.Flags
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, event, err
	case "sw_interface_set_mac_address":
		var request interfaces.SwInterfaceSetMacAddress
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_set_mac_address body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceSetMacAddressReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			link.details.L2Address = request.MacAddress
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex] = request.SwIfIndex
		fields["mac_address"] = net.HardwareAddr(request.MacAddress[:]).String()
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "sw_interface_tag_add_del":
		var request interfaces.SwInterfaceTagAddDel
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_tag_add_del body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceTagAddDelReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			link.details.Tag = ""
			if request.IsAdd {
				link.details.Tag = request.Tag
			}
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex], fields[vppStubFieldIsAdd], fields[vppStubFieldTag] = request.SwIfIndex, request.IsAdd, request.Tag
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "sw_interface_add_del_address":
		var request interfaces.SwInterfaceAddDelAddress
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_add_del_address body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceAddDelAddressReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			reply.Retval = int32(link.address(request))
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex], fields[vppStubFieldIsAdd] = request.SwIfIndex, request.IsAdd
		fields["del_all"] = request.DelAll
		fields[vppStubFieldRetval] = reply.Retval
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "hw_interface_set_mtu":
		var request interfaces.HwInterfaceSetMtu
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short hw_interface_set_mtu body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.HwInterfaceSetMtuReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			link.details.LinkMtu = request.Mtu
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex], fields[vppStubFieldMTU] = request.SwIfIndex, request.Mtu
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "sw_interface_set_mtu":
		var request interfaces.SwInterfaceSetMtu
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_set_mtu body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceSetMtuReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			link.details.Mtu = slices.Clone(request.Mtu)
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex], fields[vppStubFieldMTU] = request.SwIfIndex, request.Mtu
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "sw_interface_clear_stats":
		var request interfaces.SwInterfaceClearStats
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_clear_stats body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceClearStatsReply{}
		if request.SwIfIndex != ^interface_types.InterfaceIndex(0) {
			if _, exists := table.links[request.SwIfIndex]; !exists {
				reply.Retval = int32(api.INVALID_SW_IF_INDEX)
			}
		}
		fields[vppStubFieldSwIfIndex] = request.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "sw_interface_get_table":
		var request interfaces.SwInterfaceGetTable
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_get_table body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceGetTableReply{}
		if _, exists := table.links[request.SwIfIndex]; exists {
			reply.VrfID = table.vrfs[vppStubIfTableKey{swIfIndex: request.SwIfIndex, isIPv6: request.IsIPv6}]
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields[vppStubFieldSwIfIndex], fields[vppStubFieldIsIPv6], fields[vppStubFieldVrfID] = request.SwIfIndex, request.IsIPv6, reply.VrfID
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "sw_interface_set_table":
		var request interfaces.SwInterfaceSetTable
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short sw_interface_set_table body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := interfaces.SwInterfaceSetTableReply{}
		link, exists := table.links[request.SwIfIndex]
		switch {
		case !exists:
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		case hasFamilyAddressLocked(link, request.IsIPv6):
			reply.Retval = int32(api.ADDRESS_FOUND_FOR_INTERFACE)
		case table.hasIPTable != nil && !table.hasIPTable(request.IsIPv6, request.VrfID):
			reply.Retval = int32(api.NO_SUCH_FIB)
		default:
			if table.vrfs == nil {
				table.vrfs = make(map[vppStubIfTableKey]uint32)
			}
			table.vrfs[vppStubIfTableKey{swIfIndex: request.SwIfIndex, isIPv6: request.IsIPv6}] = request.VrfID
		}
		fields[vppStubFieldSwIfIndex], fields[vppStubFieldIsIPv6], fields[vppStubFieldVrfID] = request.SwIfIndex, request.IsIPv6, request.VrfID
		fields[vppStubFieldRetval] = reply.Retval
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "pipe_create":
		var request pipe.PipeCreate
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short pipe_create body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		reply := pipe.PipeCreateReply{
			Retval:    int32(api.LIMIT_EXCEEDED),
			SwIfIndex: ^interface_types.InterfaceIndex(0),
		}
		instance, instOK := table.allocatePipeInstanceLocked(request.IsSpecified, request.UserInstance)
		if !instOK {
			reply.Retval = int32(api.INSTANCE_IN_USE)
		} else if parentIdx, okParent := table.allocateIndexLocked(); okParent {
			table.links[parentIdx] = &vppStubInterface{}
			if end0, ok0 := table.allocateIndexLocked(); ok0 {
				table.links[end0] = &vppStubInterface{}
				if end1, ok1 := table.allocateIndexLocked(); ok1 {
					var tb textbuf.Buffer
					parentName := tb.Str("pipe").Uint(uint64(instance)).String()
					const pipeDevType = "Pipe"
					table.links[parentIdx] = &vppStubInterface{
						details: interfaces.SwInterfaceDetails{
							SwIfIndex:        parentIdx,
							SupSwIfIndex:     uint32(parentIdx),
							Type:             interface_types.IF_API_TYPE_HARDWARE,
							InterfaceName:    parentName,
							InterfaceDevType: pipeDevType,
						},
					}
					table.links[end0] = &vppStubInterface{
						isPipeEnd: true,
						details: interfaces.SwInterfaceDetails{
							SwIfIndex:        end0,
							SupSwIfIndex:     uint32(parentIdx),
							SubID:            0,
							Type:             interface_types.IF_API_TYPE_SUB,
							InterfaceName:    parentName + ".0",
							InterfaceDevType: pipeDevType,
						},
					}
					table.links[end1] = &vppStubInterface{
						isPipeEnd: true,
						details: interfaces.SwInterfaceDetails{
							SwIfIndex:        end1,
							SupSwIfIndex:     uint32(parentIdx),
							SubID:            1,
							Type:             interface_types.IF_API_TYPE_SUB,
							InterfaceName:    parentName + ".1",
							InterfaceDevType: pipeDevType,
						},
					}
					if table.pipes == nil {
						table.pipes = make(map[interface_types.InterfaceIndex]*vppStubPipe)
					}
					table.pipes[parentIdx] = &vppStubPipe{
						parentIdx: parentIdx,
						ends:      [2]interface_types.InterfaceIndex{end0, end1},
						instance:  instance,
					}
					reply.Retval = 0
					reply.SwIfIndex = parentIdx
					reply.PipeSwIfIndex = [2]interface_types.InterfaceIndex{end0, end1}
				} else {
					delete(table.links, end0)
					delete(table.links, parentIdx)
				}
			} else {
				delete(table.links, parentIdx)
			}
		}
		fields["is_specified"] = request.IsSpecified
		fields["user_instance"] = request.UserInstance
		fields[vppStubFieldSwIfIndex] = reply.SwIfIndex
		fields["pipe_sw_if_index"] = reply.PipeSwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	case "ip6_dad_enable_disable":
		var request ip6_dad.IP6DadEnableDisable
		if len(body) < request.Size() {
			return nil, nil, 0, nil, fmt.Errorf("short ip6_dad_enable_disable body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, nil, err
		}
		table.dadEnabled = request.Enable
		table.dadTx = request.DadTransmits
		table.dadDelay = request.DadRetransmitDelay
		fields[vppStubFieldEnable] = request.Enable
		fields["dad_transmits"] = request.DadTransmits
		fields["dad_retransmit_delay"] = request.DadRetransmitDelay
		reply := ip6_dad.IP6DadEnableDisableReply{}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, nil, err
	default:
		return nil, nil, 0, nil, fmt.Errorf("unsupported stub interface mutation %q", name)
	}
}

func hasFamilyAddressLocked(link *vppStubInterface, isIP6 bool) bool {
	for i := range link.addresses {
		if (link.addresses[i].Address.Af == ip_types.ADDRESS_IP6) == isIP6 {
			return true
		}
	}
	return false
}

func (state *vppStubState) replyWantEvents(
	hub *vppStubEventHub,
	conn net.Conn,
	msgName string,
	contextID uint32,
	enable bool,
	pid uint32,
) ([]byte, error) {
	retval := hub.configure(conn, enable, pid)
	fields := map[string]any{
		vppStubFieldEnable: enable,
		vppStubFieldPID:    pid,
	}
	if err := state.writeLog(msgName, contextID, fields); err != nil {
		return nil, err
	}
	replyBody := make([]byte, 4)
	binary.BigEndian.PutUint32(replyBody, uint32(retval)) //nolint:gosec // VPP retval is signed int32 on wire.
	return state.reply(msgName+vppStubFieldReplySuffix, contextID, replyBody)
}

func (state *vppStubState) handleWantInterfaceEvents(conn net.Conn, contextID uint32, body []byte) ([]byte, error) {
	var request interfaces.WantInterfaceEvents
	if len(body) < request.Size() {
		return nil, fmt.Errorf("short want_interface_events body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, err
	}
	return state.replyWantEvents(&state.events, conn, "want_interface_events", contextID, request.EnableDisable != 0, request.PID)
}

func (state *vppStubState) handleWantIP6DadEvents(conn net.Conn, contextID uint32, body []byte) ([]byte, error) {
	var request ip6_dad.WantIP6DadEvents
	if len(body) < request.Size() {
		return nil, fmt.Errorf("short want_ip6_dad_events body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, err
	}
	return state.replyWantEvents(&state.dadEvents, conn, "want_ip6_dad_events", contextID, request.EnableDisable, request.PID)
}

func (state *vppStubState) emitSwInterfaceEvent(event *interfaces.SwInterfaceEvent) {
	if event == nil {
		return
	}
	subs := state.events.snapshot()
	for _, sub := range subs {
		msg := *event
		msg.PID = sub.pid
		encoded, err := msg.Marshal(nil)
		if err != nil {
			continue
		}
		frame, err := state.reply("sw_interface_event", 0, encoded)
		if err != nil {
			continue
		}
		if sc, ok := sub.conn.(*vppStubConn); ok {
			err = sc.writeEventFrame(frame, vppStubEventWriteWait)
		} else {
			_ = sub.conn.SetWriteDeadline(time.Now().Add(vppStubEventWriteWait)) //nolint:errcheck // best-effort per-event write timeout.
			err = writeVPPFrame(sub.conn, frame)
			_ = sub.conn.SetWriteDeadline(time.Time{}) //nolint:errcheck // restore blocking writes on subscriber connection.
		}
		if err != nil {
			state.events.remove(sub.conn)
		}
	}
}

func (table *vppStubInterfaceTable) hasVLANSubifLocked(parent interface_types.InterfaceIndex, vlanID uint32) bool {
	for _, link := range table.links {
		if !link.isSubif {
			continue
		}
		if link.details.SupSwIfIndex != uint32(parent) {
			continue
		}
		if link.details.SubID == vlanID {
			return true
		}
	}
	return false
}

func (table *vppStubInterfaceTable) parentAdminUpLocked(supSwIfIndex uint32) bool {
	parent, exists := table.links[interface_types.InterfaceIndex(supSwIfIndex)]
	if !exists {
		return false
	}
	return parent.details.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0
}

func (table *vppStubInterfaceTable) parentLinkUpLocked(supSwIfIndex uint32) bool {
	parent, exists := table.links[interface_types.InterfaceIndex(supSwIfIndex)]
	if !exists {
		return false
	}
	return parent.details.Flags&interface_types.IF_STATUS_API_FLAG_LINK_UP != 0
}

func (table *vppStubInterfaceTable) propagateLinkUpToChildrenLocked(parentIdx interface_types.InterfaceIndex, linkUp bool) {
	for idx, link := range table.links {
		if idx == parentIdx {
			continue
		}
		if link.details.SupSwIfIndex != uint32(parentIdx) {
			continue
		}
		if !link.isSubif {
			if !link.isPipeEnd {
				continue
			}
		}
		if linkUp {
			link.details.Flags |= interface_types.IF_STATUS_API_FLAG_LINK_UP
		} else {
			link.details.Flags &^= interface_types.IF_STATUS_API_FLAG_LINK_UP
		}
	}
}

func (table *vppStubInterfaceTable) initNoCarrier() {
	table.mu.Lock()
	defer table.mu.Unlock()
	if len(table.noCarriers) == 0 {
		return
	}
	if table.noCarrierDown == nil {
		table.noCarrierDown = make(map[string]bool, len(table.noCarriers))
	}
	for _, spec := range table.noCarriers {
		_, err := os.Stat(spec.While)
		table.noCarrierDown[spec.Name] = err == nil
	}
}

func (table *vppStubInterfaceTable) isNoCarrierLocked(name string) bool {
	if table.noCarrierDown == nil {
		return false
	}
	return table.noCarrierDown[name]
}

func (table *vppStubInterfaceTable) applyCarrierState(name string, down bool) *interfaces.SwInterfaceEvent {
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.noCarrierDown == nil {
		table.noCarrierDown = make(map[string]bool)
	}
	if table.noCarrierDown[name] == down {
		return nil
	}
	table.noCarrierDown[name] = down
	for _, link := range table.links {
		if link.isSubif {
			continue
		}
		if link.isPipeEnd {
			continue
		}
		if strings.TrimRight(link.details.InterfaceName, "\x00") != name {
			continue
		}
		if link.details.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP == 0 {
			return nil
		}
		if down {
			if link.details.Flags&interface_types.IF_STATUS_API_FLAG_LINK_UP == 0 {
				return nil
			}
			link.details.Flags &^= interface_types.IF_STATUS_API_FLAG_LINK_UP
			table.propagateLinkUpToChildrenLocked(link.details.SwIfIndex, false)
			return &interfaces.SwInterfaceEvent{
				SwIfIndex: link.details.SwIfIndex,
				Flags:     0,
			}
		}
		if link.details.Flags&interface_types.IF_STATUS_API_FLAG_LINK_UP != 0 {
			return nil
		}
		link.details.Flags |= interface_types.IF_STATUS_API_FLAG_LINK_UP
		table.propagateLinkUpToChildrenLocked(link.details.SwIfIndex, true)
		return &interfaces.SwInterfaceEvent{
			SwIfIndex: link.details.SwIfIndex,
			Flags:     interface_types.IF_STATUS_API_FLAG_LINK_UP,
		}
	}
	return nil
}

const vppStubCarrierPollInterval = 25 * time.Millisecond

func (s *Server) watchNoCarriers(runCtx context.Context) {
	ticker := time.NewTicker(vppStubCarrierPollInterval)
	defer ticker.Stop()
	specs := s.state.interfaces.noCarriers
	for {
		select {
		case <-runCtx.Done():
			return
		case <-ticker.C:
			for _, spec := range specs {
				_, err := os.Stat(spec.While)
				if ev := s.state.interfaces.applyCarrierState(spec.Name, err == nil); ev != nil {
					s.state.emitSwInterfaceEvent(ev)
				}
			}
		}
	}
}

// address runs under the table lock. Duplicate adds retain one address and
// deletion removes only that interface's exact host address and prefix length.
func (link *vppStubInterface) address(request interfaces.SwInterfaceAddDelAddress) api.VPPApiError {
	if request.DelAll {
		link.addresses = nil
		return 0
	}
	switch request.Prefix.Address.Af {
	case ip_types.ADDRESS_IP4:
		if request.Prefix.Len > 32 {
			return api.INVALID_VALUE
		}
	case ip_types.ADDRESS_IP6:
		if request.Prefix.Len > 128 {
			return api.INVALID_VALUE
		}
	default: // Address families come from the open VPP API.
		return api.INVALID_VALUE
	}
	index := slices.Index(link.addresses, request.Prefix)
	if request.IsAdd {
		if index >= 0 {
			return 0
		}
		if len(link.addresses) >= vppStubAddressesMax {
			return api.LIMIT_EXCEEDED
		}
		link.addresses = append(link.addresses, request.Prefix)
		return 0
	}
	if index < 0 {
		return api.NO_SUCH_ENTRY
	}
	link.addresses = slices.Delete(link.addresses, index, index+1)
	return 0
}

// materializeLateInterfacesLocked registers any configured --late-iface whose
// trigger file has appeared so sw_interface_dump begins reporting it. Ports whose
// files appeared together get their indexes in the order of the command line. It
// answers the name, index and MAC address of each port that is new, for the log,
// because the log of a dump holds no row of the answer. Caller MUST hold table.mu.
func (table *vppStubInterfaceTable) materializeLateInterfacesLocked() []map[string]any {
	var revealed []map[string]any
	for _, spec := range table.lateIfaces {
		if table.lateRegistered[spec.Name] {
			continue
		}
		if _, err := os.Stat(spec.When); err != nil {
			continue
		}
		index, ok := table.allocateIndexLocked()
		if !ok {
			continue
		}
		details := interfaces.SwInterfaceDetails{
			SwIfIndex:        index,
			SupSwIfIndex:     uint32(index),
			InterfaceName:    spec.Name,
			InterfaceDevType: "dpdk",
			L2Address:        [6]uint8{0x02, 0xfe, 0x00, 0x00, byte(index >> 8), byte(index)}, //nolint:gosec // bounded index in [1, vppStubInterfacesMax]
			LinkMtu:          1500,
			Mtu:              []uint32{1500, 0, 0, 0},
		}
		table.links[index] = &vppStubInterface{details: details}
		if table.lateRegistered == nil {
			table.lateRegistered = make(map[string]bool)
		}
		table.lateRegistered[spec.Name] = true
		revealed = append(revealed, map[string]any{
			vppStubFieldName:      spec.Name,
			vppStubFieldSwIfIndex: index,
			"mac":                 net.HardwareAddr(details.L2Address[:]).String(),
		})
	}
	return revealed
}

// serveInterfaceDump sends only detail frames. The ordinary control_ping reply
// terminates GoVPP's multipart request, as it does for the MPLS dump.
func (state *vppStubState) serveInterfaceDump(writer io.Writer, name string, contextID uint32, body []byte) error {
	table := &state.interfaces
	table.mu.Lock()
	defer table.mu.Unlock()
	fields := make(map[string]any)
	if revealed := table.materializeLateInterfacesLocked(); len(revealed) > 0 {
		fields["revealed"] = revealed
	}
	if err := state.writeLog(name, contextID, fields); err != nil {
		return err
	}
	switch name {
	case "sw_interface_dump":
		var request interfaces.SwInterfaceDump
		if len(body) < request.Size() {
			return fmt.Errorf("short sw_interface_dump body: %d", len(body))
		}
		if uint64(binary.BigEndian.Uint32(body[5:9])) > uint64(len(body)-9) {
			return fmt.Errorf("short sw_interface_dump name filter: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		// Fold case on both sides so mixed-case dpdk/hardware names match GoVPP filters.
		filter := strings.ToLower(request.NameFilter)
		// Iterate bounded slots in software-index order; name filtering takes
		// precedence over the index, as interface.api specifies.
		for index := interface_types.InterfaceIndex(1); index <= vppStubInterfacesMax; index++ {
			link, exists := table.links[index]
			if !exists {
				continue
			}
			if request.NameFilterValid {
				if !strings.Contains(strings.ToLower(link.details.InterfaceName), filter) {
					continue
				}
			} else {
				switch request.SwIfIndex {
				case 0, ^interface_types.InterfaceIndex(0):
					// Both sentinel values request the whole inventory.
				default:
					if request.SwIfIndex != index {
						continue
					}
				}
			}
			encoded, err := link.details.Marshal(nil)
			if err != nil {
				return err
			}
			frame, err := state.reply("sw_interface_details", contextID, encoded)
			if err != nil {
				return err
			}
			if err := writeVPPFrame(writer, frame); err != nil {
				return err
			}
		}
	case "ip_address_dump":
		var request ip.IPAddressDump
		if len(body) < request.Size() {
			return fmt.Errorf("short ip_address_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		link, exists := table.links[request.SwIfIndex]
		// refuse-by-default: guards serveVPPClient -- a valid ip_address_dump of an absent index returns zero detail frames
		if !exists {
			return nil
		}
		for _, prefix := range link.addresses {
			if (prefix.Address.Af == ip_types.ADDRESS_IP6) != request.IsIPv6 {
				continue
			}
			details := ip.IPAddressDetails{SwIfIndex: request.SwIfIndex, Prefix: prefix}
			encoded, err := details.Marshal(nil)
			if err != nil {
				return err
			}
			frame, err := state.reply("ip_address_details", contextID, encoded)
			if err != nil {
				return err
			}
			if err := writeVPPFrame(writer, frame); err != nil {
				return err
			}
		}
	case "ipip_tunnel_dump":
		var request ipip.IpipTunnelDump
		if len(body) < request.Size() {
			return fmt.Errorf("short ipip_tunnel_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		for index := interface_types.InterfaceIndex(1); index <= vppStubInterfacesMax; index++ {
			link, exists := table.links[index]
			if !exists {
				continue
			}
			if link.ipip == nil {
				continue
			}
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) {
				if request.SwIfIndex != index {
					continue
				}
			}
			details := ipip.IpipTunnelDetails{Tunnel: *link.ipip}
			encoded, err := details.Marshal(nil)
			if err != nil {
				return err
			}
			frame, err := state.reply("ipip_tunnel_details", contextID, encoded)
			if err != nil {
				return err
			}
			if err := writeVPPFrame(writer, frame); err != nil {
				return err
			}
		}
	case "pipe_dump":
		var request pipe.PipeDump
		if len(body) < request.Size() {
			return fmt.Errorf("short pipe_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		parentIDs := make([]interface_types.InterfaceIndex, 0, len(table.pipes))
		for id := range table.pipes {
			parentIDs = append(parentIDs, id)
		}
		slices.Sort(parentIDs)
		for _, id := range parentIDs {
			p := table.pipes[id]
			details := pipe.PipeDetails{
				SwIfIndex:     p.parentIdx,
				PipeSwIfIndex: p.ends,
				Instance:      p.instance,
			}
			encoded, err := details.Marshal(nil)
			if err != nil {
				return err
			}
			frame, err := state.reply("pipe_details", contextID, encoded)
			if err != nil {
				return err
			}
			if err := writeVPPFrame(writer, frame); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unsupported stub interface dump %q", name)
	}
	return nil
}

func (table *vppStubInterfaceTable) mutatePipeDelete(
	body []byte,
) (map[string]any, []byte, []interface_types.InterfaceIndex, *interfaces.SwInterfaceEvent, error) {
	table.mu.Lock()
	defer table.mu.Unlock()
	var request pipe.PipeDelete
	if len(body) < request.Size() {
		return nil, nil, nil, nil, fmt.Errorf("short pipe_delete body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, nil, nil, err
	}
	fields := map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex}
	reply := pipe.PipeDeleteReply{Retval: int32(api.INVALID_SW_IF_INDEX)}
	var deleted []interface_types.InterfaceIndex
	var event *interfaces.SwInterfaceEvent
	if p, exists := table.pipes[request.SwIfIndex]; exists {
		delete(table.pipes, request.SwIfIndex)
		table.deleteLinkLocked(p.ends[0])
		table.deleteLinkLocked(p.ends[1])
		table.deleteLinkLocked(p.parentIdx)
		deleted = []interface_types.InterfaceIndex{p.parentIdx, p.ends[0], p.ends[1]}
		event = &interfaces.SwInterfaceEvent{SwIfIndex: p.parentIdx, Deleted: true}
		reply.Retval = 0
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, deleted, event, err
}
