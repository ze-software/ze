// Design: docs/functional-tests.md -- VPP stub interface state readback.
// Related: cmd_vpp_stub.go -- acknowledged mutations and framed dump dispatch.
// Related: cmd_vpp_stub_acl.go -- clears interface ACL bindings on delete.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/vnet/interface.api
// and src/vnet/ip/ip.api; generated GoVPP messages carry Ze's requests/replies.
// Native loopback names: src/vnet/ethernet/interface.c,
// format_simulated_ethernet_name and loopback_instance_alloc.

package cli

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The stub bounds retained test state independently of a client's lifetime.
const (
	vppStubInterfacesMax = 4096
	vppStubAddressesMax  = 1024
)

// vppStubInterfaceTable is safe for concurrent use. Its zero value is an empty
// table. It retains the interfaces this stub created and their addresses.
type vppStubInterfaceTable struct {
	mu    sync.Mutex
	links map[interface_types.InterfaceIndex]*vppStubInterface
}

type vppStubInterface struct {
	details   interfaces.SwInterfaceDetails
	addresses []ip_types.AddressWithPrefix
	isSubif   bool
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

// mutate applies the interface operations used by the functional suite.
// Generated decoders need a complete body: validate each size before decoding.
// deleted is non-zero when an interface was removed so the caller can clear
// dependent bindings outside table.mu.
func (table *vppStubInterfaceTable) mutate(name string, body []byte) (map[string]any, []byte, interface_types.InterfaceIndex, error) {
	table.mu.Lock()
	defer table.mu.Unlock()
	fields := make(map[string]any)
	var deleted interface_types.InterfaceIndex
	switch name {
	case "create_loopback":
		var request interfaces.CreateLoopback
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short create_loopback body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
		}
		reply := interfaces.CreateLoopbackReply{Retval: int32(api.LIMIT_EXCEEDED), SwIfIndex: ^interface_types.InterfaceIndex(0)}
		if index, ok := table.allocateIndexLocked(); ok {
			details := interfaces.SwInterfaceDetails{
				SwIfIndex: index, SupSwIfIndex: uint32(index),
				L2Address:        request.MacAddress,
				InterfaceName:    "loop" + strconv.FormatUint(uint64(index-1), 10),
				InterfaceDevType: "Loopback",
			}
			if details.L2Address == [6]uint8{} {
				details.L2Address[0], details.L2Address[1] = 0xde, 0xad
				details.L2Address[5] = byte(index - 1) //nolint:gosec // VPP uses the low instance octet in its default MAC.
			}
			table.links[index] = &vppStubInterface{details: details}
			reply.Retval, reply.SwIfIndex = 0, index
		}
		fields["mac_address"] = net.HardwareAddr(request.MacAddress[:]).String()
		fields["sw_if_index"] = reply.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	case "delete_loopback":
		var request interfaces.DeleteLoopback
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short delete_loopback body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
		}
		reply := interfaces.DeleteLoopbackReply{}
		if _, exists := table.links[request.SwIfIndex]; exists {
			delete(table.links, request.SwIfIndex)
			deleted = request.SwIfIndex
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields["sw_if_index"] = request.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, err
	case "create_vlan_subif":
		var request interfaces.CreateVlanSubif
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short create_vlan_subif body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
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
					InterfaceName:    subName,
					InterfaceDevType: parent.details.InterfaceDevType,
					LinkMtu:          parent.details.LinkMtu,
				}
				table.links[index] = &vppStubInterface{details: details, isSubif: true}
				reply.SwIfIndex = index
			} else {
				reply.Retval = int32(api.LIMIT_EXCEEDED)
			}
		}
		fields["parent_sw_if_index"] = request.SwIfIndex
		fields["vlan_id"] = request.VlanID
		fields["sw_if_index"] = reply.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	case "delete_subif":
		var request interfaces.DeleteSubif
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short delete_subif body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
		}
		reply := interfaces.DeleteSubifReply{Retval: int32(api.INVALID_SW_IF_INDEX)}
		if link, exists := table.links[request.SwIfIndex]; exists {
			if link.isSubif {
				delete(table.links, request.SwIfIndex)
				deleted = request.SwIfIndex
				reply.Retval = 0
			} else {
				reply.Retval = int32(api.INVALID_SUB_SW_IF_INDEX)
			}
		}
		fields["sw_if_index"] = request.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, err
	case "ipip_add_tunnel":
		var request ipip.IpipAddTunnel
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short ipip_add_tunnel body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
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
				InterfaceDevType: "ipip",
			}
			table.links[index] = &vppStubInterface{details: details, ipip: &tun}
			reply.Retval, reply.SwIfIndex = 0, index
		}
		fields["sw_if_index"] = reply.SwIfIndex
		fields["instance"] = instance
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	case "ipip_del_tunnel":
		var request ipip.IpipDelTunnel
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short ipip_del_tunnel body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
		}
		reply := ipip.IpipDelTunnelReply{Retval: int32(api.INVALID_SW_IF_INDEX)}
		if link, exists := table.links[request.SwIfIndex]; exists {
			if link.ipip != nil {
				delete(table.links, request.SwIfIndex)
				deleted = request.SwIfIndex
				reply.Retval = 0
			}
		}
		fields["sw_if_index"] = request.SwIfIndex
		encoded, err := reply.Marshal(nil)
		return fields, encoded, deleted, err
	case "sw_interface_set_flags":
		var request interfaces.SwInterfaceSetFlags
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short sw_interface_set_flags body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
		}
		reply := interfaces.SwInterfaceSetFlagsReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			wantUp := request.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0
			if link.isSubif && wantUp && !table.parentAdminUpLocked(link.details.SupSwIfIndex) {
				reply.Retval = int32(api.INVALID_SUB_SW_IF_INDEX)
			} else {
				link.details.Flags = request.Flags & interface_types.IF_STATUS_API_FLAG_ADMIN_UP
				if link.details.Flags != 0 {
					link.details.Flags |= interface_types.IF_STATUS_API_FLAG_LINK_UP
				}
			}
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields["sw_if_index"], fields["flags"] = request.SwIfIndex, request.Flags
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	case "sw_interface_set_mac_address":
		var request interfaces.SwInterfaceSetMacAddress
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short sw_interface_set_mac_address body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
		}
		reply := interfaces.SwInterfaceSetMacAddressReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			link.details.L2Address = request.MacAddress
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields["sw_if_index"] = request.SwIfIndex
		fields["mac_address"] = net.HardwareAddr(request.MacAddress[:]).String()
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	case "sw_interface_tag_add_del":
		var request interfaces.SwInterfaceTagAddDel
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short sw_interface_tag_add_del body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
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
		fields["sw_if_index"], fields["tag"] = request.SwIfIndex, request.Tag
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	case "sw_interface_add_del_address":
		var request interfaces.SwInterfaceAddDelAddress
		if len(body) < request.Size() {
			return nil, nil, 0, fmt.Errorf("short sw_interface_add_del_address body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, 0, err
		}
		reply := interfaces.SwInterfaceAddDelAddressReply{}
		if link, exists := table.links[request.SwIfIndex]; exists {
			reply.Retval = int32(link.address(request))
		} else {
			reply.Retval = int32(api.INVALID_SW_IF_INDEX)
		}
		fields["sw_if_index"], fields["is_add"] = request.SwIfIndex, request.IsAdd
		fields["del_all"] = request.DelAll
		encoded, err := reply.Marshal(nil)
		return fields, encoded, 0, err
	default:
		return nil, nil, 0, fmt.Errorf("unsupported stub interface mutation %q", name)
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

// serveInterfaceDump sends only detail frames. The ordinary control_ping reply
// terminates GoVPP's multipart request, as it does for the MPLS dump.
func (state *vppStubState) serveInterfaceDump(writer io.Writer, name string, contextID uint32, body []byte) error {
	table := &state.interfaces
	table.mu.Lock()
	defer table.mu.Unlock()
	if err := state.writeLog(name, contextID, map[string]any{}); err != nil {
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
		// This stub creates only lowercase ASCII loop names.
		filter := strings.ToLower(request.NameFilter)
		// Iterate bounded slots in software-index order; name filtering takes
		// precedence over the index, as interface.api specifies.
		for index := interface_types.InterfaceIndex(1); index <= vppStubInterfacesMax; index++ {
			link, exists := table.links[index]
			if !exists {
				continue
			}
			if request.NameFilterValid {
				if !strings.Contains(link.details.InterfaceName, filter) {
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
	default:
		return fmt.Errorf("unsupported stub interface dump %q", name)
	}
	return nil
}
