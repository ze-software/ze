// Design: docs/functional-tests.md -- VPP stub ACL state and readback.
// Related: cmd_vpp_stub.go -- acknowledged ACL mutations and framed dump dispatch.
// Related: cmd_vpp_stub_interfaces.go -- interface existence checks and cleanup on delete.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/plugins/acl/acl.api
// and src/plugins/acl/acl_types.api; generated GoVPP messages carry Ze's ACL requests/replies.

package vppstub

import (
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/interface_types"
)

// Bounds for ACL state retained by the stub.
const (
	vppStubACLsMax                 = 4096
	vppStubACLRulesMax             = 65536
	vppStubACLAddReplaceHeaderSize = 72 // acl_index (4) + tag (64) + count (4)
	vppStubACLRuleWireSize         = 48 // one acl_types.ACLRule on the wire
	vppStubACLSetListHeaderSize    = 6  // sw_if_index (4) + count (1) + n_input (1)
	vppStubFieldACLIndex           = "acl_index"
)

// vppStubACLTable holds ACLs and per-interface ACL bindings for the VPP stub.
// Its zero value is an empty table. Safe for concurrent use.
type vppStubACLTable struct {
	mu                   sync.Mutex
	acls                 map[uint32]*vppStubACL
	bindings             map[interface_types.InterfaceIndex]vppStubACLBinding
	statsCountersEnabled bool
}

type vppStubACL struct {
	tag   string
	rules []acl_types.ACLRule
}

type vppStubACLBinding struct {
	nInput uint8
	acls   []uint32
}

// clearInterface drops any ACL binding stored for swIfIndex after VPP deletes
// the interface. Safe for concurrent use.
func (table *vppStubACLTable) clearInterface(swIfIndex interface_types.InterfaceIndex) {
	table.mu.Lock()
	defer table.mu.Unlock()
	delete(table.bindings, swIfIndex)
}

// mutate applies one ACL mutation message (acl_add_replace, acl_del, or
// acl_interface_set_acl_list) and returns its log fields and wire reply body.
func (table *vppStubACLTable) mutate(
	name string,
	body []byte,
	ifaceExists func(interface_types.InterfaceIndex) bool,
) (map[string]any, []byte, error) {
	switch name {
	case "acl_add_replace":
		return table.addReplace(body)
	case "acl_del":
		return table.deleteACL(body)
	case "acl_interface_set_acl_list":
		return table.setInterfaceList(body, ifaceExists)
	case "acl_stats_intf_counters_enable":
		return table.setStatsCountersEnabled(body)
	default:
		return nil, nil, fmt.Errorf("unsupported stub ACL mutation %q", name)
	}
}

func (table *vppStubACLTable) addReplace(body []byte) (map[string]any, []byte, error) {
	if len(body) < vppStubACLAddReplaceHeaderSize {
		return nil, nil, fmt.Errorf("short acl_add_replace body: %d", len(body))
	}
	count := binary.BigEndian.Uint32(body[68:72])
	if count > vppStubACLRulesMax {
		return nil, nil, fmt.Errorf("acl_add_replace rule count %d exceeds stub limit %d", count, vppStubACLRulesMax)
	}
	if uint64(len(body)-vppStubACLAddReplaceHeaderSize) < uint64(count)*vppStubACLRuleWireSize {
		return nil, nil, fmt.Errorf("short acl_add_replace rules body: %d bytes for %d rules", len(body), count)
	}
	var request govppacl.ACLAddReplace
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	tag := strings.TrimRight(request.Tag, "\x00")
	rules := slices.Clone(request.R)

	table.mu.Lock()
	defer table.mu.Unlock()
	if table.acls == nil {
		table.acls = make(map[uint32]*vppStubACL)
	}
	reply := govppacl.ACLAddReplaceReply{ACLIndex: ^uint32(0), Retval: 0}
	if request.ACLIndex == ^uint32(0) {
		allocated := false
		for index := range uint32(vppStubACLsMax) {
			if _, exists := table.acls[index]; exists {
				continue
			}
			table.acls[index] = &vppStubACL{tag: tag, rules: rules}
			reply.ACLIndex = index
			allocated = true
			break
		}
		if !allocated {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		}
	} else {
		if _, exists := table.acls[request.ACLIndex]; exists {
			table.acls[request.ACLIndex] = &vppStubACL{tag: tag, rules: rules}
			reply.ACLIndex = request.ACLIndex
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
	}

	fields := map[string]any{
		vppStubFieldACLIndex: reply.ACLIndex,
		"tag":                tag,
		"rule_count":         len(rules),
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubACLTable) deleteACL(body []byte) (map[string]any, []byte, error) {
	var request govppacl.ACLDel
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short acl_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	table.mu.Lock()
	defer table.mu.Unlock()
	reply := govppacl.ACLDelReply{}
	if _, exists := table.acls[request.ACLIndex]; exists {
		delete(table.acls, request.ACLIndex)
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	fields := map[string]any{vppStubFieldACLIndex: request.ACLIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubACLTable) setInterfaceList(
	body []byte,
	ifaceExists func(interface_types.InterfaceIndex) bool,
) (map[string]any, []byte, error) {
	if len(body) < vppStubACLSetListHeaderSize {
		return nil, nil, fmt.Errorf("short acl_interface_set_acl_list body: %d", len(body))
	}
	count := int(body[4])
	if len(body)-vppStubACLSetListHeaderSize < 4*count {
		return nil, nil, fmt.Errorf("short acl_interface_set_acl_list vector: %d bytes for %d ACLs", len(body), count)
	}
	var request govppacl.ACLInterfaceSetACLList
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := govppacl.ACLInterfaceSetACLListReply{}
	acls := make([]uint32, len(request.Acls))
	copy(acls, request.Acls)

	exists := true
	if ifaceExists != nil {
		exists = ifaceExists(request.SwIfIndex)
	}
	switch {
	case !exists:
		reply.Retval = int32(api.INVALID_SW_IF_INDEX)
	case int(request.NInput) > len(acls):
		reply.Retval = int32(api.INVALID_VALUE)
	default:
		table.mu.Lock()
		if len(acls) == 0 {
			delete(table.bindings, request.SwIfIndex)
		} else {
			if table.bindings == nil {
				table.bindings = make(map[interface_types.InterfaceIndex]vppStubACLBinding)
			}
			table.bindings[request.SwIfIndex] = vppStubACLBinding{nInput: request.NInput, acls: acls}
		}
		table.mu.Unlock()
	}

	fields := map[string]any{
		vppStubFieldSwIfIndex: request.SwIfIndex,
		"n_input":             request.NInput,
		"acls":                acls,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubACLTable) setStatsCountersEnabled(body []byte) (map[string]any, []byte, error) {
	var request govppacl.ACLStatsIntfCountersEnable
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short acl_stats_intf_counters_enable body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	table.mu.Lock()
	table.statsCountersEnabled = request.Enable
	table.mu.Unlock()

	fields := map[string]any{
		vppStubFieldEnable: request.Enable,
	}
	reply := govppacl.ACLStatsIntfCountersEnableReply{}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

// serveACLDump streams acl_details or acl_interface_list_details frames. The
// client's trailing control_ping reply terminates GoVPP's multipart dump.
func (state *vppStubState) serveACLDump(writer io.Writer, name string, contextID uint32, body []byte) error {
	switch name {
	case "acl_dump":
		return state.serveACLTableDump(writer, contextID, body)
	case "acl_interface_list_dump":
		return state.serveACLInterfaceListDump(writer, contextID, body)
	default:
		return fmt.Errorf("unsupported stub ACL dump %q", name)
	}
}

func (state *vppStubState) writeDumpReply(
	writer io.Writer,
	replyName string,
	contextID uint32,
	msg interface{ Marshal([]byte) ([]byte, error) },
) error {
	encoded, err := msg.Marshal(nil)
	if err != nil {
		return err
	}
	frame, err := state.reply(replyName, contextID, encoded)
	if err != nil {
		return err
	}
	return writeVPPFrame(writer, frame)
}

func (state *vppStubState) serveACLTableDump(writer io.Writer, contextID uint32, body []byte) error {
	var request govppacl.ACLDump
	if len(body) < request.Size() {
		return fmt.Errorf("short acl_dump body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return err
	}
	if err := state.writeLog("acl_dump", contextID, map[string]any{vppStubFieldACLIndex: request.ACLIndex}); err != nil {
		return err
	}
	details := state.acls.snapshotACLs(request.ACLIndex)
	for i := range details {
		if err := state.writeDumpReply(writer, "acl_details", contextID, &details[i]); err != nil {
			return err
		}
	}
	return nil
}

func (state *vppStubState) serveACLInterfaceListDump(writer io.Writer, contextID uint32, body []byte) error {
	var request govppacl.ACLInterfaceListDump
	if len(body) < request.Size() {
		return fmt.Errorf("short acl_interface_list_dump body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return err
	}
	if err := state.writeLog("acl_interface_list_dump", contextID, map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex}); err != nil {
		return err
	}
	details := state.acls.snapshotBindings(request.SwIfIndex)
	for i := range details {
		if err := state.writeDumpReply(writer, "acl_interface_list_details", contextID, &details[i]); err != nil {
			return err
		}
	}
	return nil
}

func (table *vppStubACLTable) snapshotACLs(filter uint32) []govppacl.ACLDetails {
	table.mu.Lock()
	defer table.mu.Unlock()
	if filter != ^uint32(0) {
		var out []govppacl.ACLDetails
		if entry, exists := table.acls[filter]; exists {
			out = append(out, govppacl.ACLDetails{
				ACLIndex: filter,
				Tag:      entry.tag,
				Count:    uint32(len(entry.rules)), //nolint:gosec // bounded by vppStubACLRulesMax
				R:        slices.Clone(entry.rules),
			})
		}
		return out
	}
	indexes := make([]uint32, 0, len(table.acls))
	for index := range table.acls {
		indexes = append(indexes, index)
	}
	slices.Sort(indexes)
	out := make([]govppacl.ACLDetails, 0, len(indexes))
	for _, index := range indexes {
		entry := table.acls[index]
		out = append(out, govppacl.ACLDetails{
			ACLIndex: index,
			Tag:      entry.tag,
			Count:    uint32(len(entry.rules)), //nolint:gosec // bounded by vppStubACLRulesMax
			R:        slices.Clone(entry.rules),
		})
	}
	return out
}

func (table *vppStubACLTable) snapshotBindings(filter interface_types.InterfaceIndex) []govppacl.ACLInterfaceListDetails {
	table.mu.Lock()
	defer table.mu.Unlock()
	if filter != ^interface_types.InterfaceIndex(0) {
		var out []govppacl.ACLInterfaceListDetails
		if binding, exists := table.bindings[filter]; exists {
			out = append(out, govppacl.ACLInterfaceListDetails{
				SwIfIndex: filter,
				Count:     uint8(len(binding.acls)), //nolint:gosec // VPP ACLInterfaceSetACLList counts in uint8
				NInput:    binding.nInput,
				Acls:      slices.Clone(binding.acls),
			})
		}
		return out
	}
	indexes := make([]interface_types.InterfaceIndex, 0, len(table.bindings))
	for index := range table.bindings {
		indexes = append(indexes, index)
	}
	slices.Sort(indexes)
	out := make([]govppacl.ACLInterfaceListDetails, 0, len(indexes))
	for _, index := range indexes {
		binding := table.bindings[index]
		out = append(out, govppacl.ACLInterfaceListDetails{
			SwIfIndex: index,
			Count:     uint8(len(binding.acls)), //nolint:gosec // VPP ACLInterfaceSetACLList counts in uint8
			NInput:    binding.nInput,
			Acls:      slices.Clone(binding.acls),
		})
	}
	return out
}
