// Design: docs/functional-tests.md -- VPP stub SRv6 policy, steering, and IP table state.
// Related: cmd_vpp_stub.go -- acknowledged SRv6/IP-table mutations and framed dump dispatch.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/vnet/srv6/sr.api
// and src/vnet/ip/ip.api; generated GoVPP messages carry Ze's requests/replies.

package vppstub

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/sr"
	"go.fd.io/govpp/binapi/sr_types"
)

// Bounds and VPP SRv6 error codes retained by the stub.
const (
	vppStubSRv6RetvalMissing int32 = -2  // VPP SRv6 policy or steering entry absent.
	vppStubSRv6RetvalExists  int32 = -12 // VPP SRv6 duplicate BSID or policy still steered.
	vppStubSRv6RetvalNoTable int32 = -13 // VPP v26.06 missing FIB table.

	vppStubSRv6PoliciesMax  = 4096
	vppStubSRv6SteeringsMax = 4096
	vppStubIPTablesMax      = 4096

	vppStubFieldBSID    = "bsid"
	vppStubFieldRetval  = "retval"
	vppStubFieldTableID = "table_id"
	vppStubFieldPrefix  = "prefix"
)

// vppStubSRv6Table holds SRv6 policies, steering entries, and IP tables for the
// VPP stub. Its zero value seeds default IPv4 table 0 and IPv6 table 0 on first
// use. Safe for concurrent use.
type vppStubSRv6Table struct {
	mu        sync.Mutex
	seeded    bool
	policies  map[ip_types.IP6Address]*vppStubSRv6Policy
	steerings map[vppStubSRv6SteerKey]*vppStubSRv6Steer
	ipTables  map[vppStubIPTableKey]ip.IPTable
}

type vppStubSRv6Policy struct {
	bsid     ip_types.IP6Address
	isEncap  bool
	isSpray  bool
	fibTable uint32
	weight   uint32
	sids     sr.Srv6SidList
}

type vppStubSRv6SteerKey struct {
	trafficType sr_types.SrSteer
	tableID     uint32
	prefix      netip.Prefix
	swIfIndex   interface_types.InterfaceIndex
}

type vppStubSRv6Steer struct {
	key        vppStubSRv6SteerKey
	wirePrefix ip_types.Prefix
	bsid       ip_types.IP6Address
}

type vppStubSRv6SteerTarget struct {
	key        vppStubSRv6SteerKey
	wirePrefix ip_types.Prefix
	prefixText string
	isIP6      bool
	checkTable bool
}

type vppStubIPTableKey struct {
	isIP6   bool
	tableID uint32
}

// ensureSeededLocked initializes maps and seeds VPP's default IPv4 and IPv6
// table 0 entries. Caller MUST hold table.mu.
func (table *vppStubSRv6Table) ensureSeededLocked() {
	if table.seeded {
		return
	}
	table.policies = make(map[ip_types.IP6Address]*vppStubSRv6Policy)
	table.steerings = make(map[vppStubSRv6SteerKey]*vppStubSRv6Steer)
	table.ipTables = map[vppStubIPTableKey]ip.IPTable{
		{isIP6: false, tableID: 0}: {TableID: 0, IsIP6: false, Name: "ipv4-VRF:0"},
		{isIP6: true, tableID: 0}:  {TableID: 0, IsIP6: true, Name: "ipv6-VRF:0"},
	}
	table.seeded = true
}

func (table *vppStubSRv6Table) hasIPTableLocked(isIP6 bool, tableID uint32) bool {
	_, exists := table.ipTables[vppStubIPTableKey{isIP6: isIP6, tableID: tableID}]
	return exists
}

func (table *vppStubSRv6Table) hasIPTable(isIP6 bool, tableID uint32) bool {
	table.mu.Lock()
	defer table.mu.Unlock()
	table.ensureSeededLocked()
	return table.hasIPTableLocked(isIP6, tableID)
}

func (table *vppStubSRv6Table) policyHasSteeringLocked(bsid ip_types.IP6Address) bool {
	for _, entry := range table.steerings {
		if entry.bsid == bsid {
			return true
		}
	}
	return false
}

// mutate applies one SRv6 or IP table mutation message and returns its JSONL
// log fields and wire reply body. Safe for concurrent use.
func (table *vppStubSRv6Table) mutate(name string, body []byte) (map[string]any, []byte, error) {
	switch name {
	case "sr_policy_add":
		return table.addPolicy(body)
	case "sr_policy_del":
		return table.deletePolicy(body)
	case "sr_steering_add_del":
		return table.steeringAddDel(body)
	case "ip_table_add_del":
		return table.mutateIPTable(body)
	default:
		return nil, nil, fmt.Errorf("unsupported stub SRv6 mutation %q", name)
	}
}

func (table *vppStubSRv6Table) addPolicy(body []byte) (map[string]any, []byte, error) {
	var request sr.SrPolicyAdd
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short sr_policy_add body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := sr.SrPolicyAddReply{}
	if int(request.Sids.NumSids) > len(request.Sids.Sids) {
		reply.Retval = int32(api.INVALID_VALUE)
	} else {
		table.mu.Lock()
		table.ensureSeededLocked()
		switch {
		case !table.hasIPTableLocked(true, request.FibTable):
			reply.Retval = vppStubSRv6RetvalNoTable
		case table.policies[request.BsidAddr] != nil:
			reply.Retval = vppStubSRv6RetvalExists
		case len(table.policies) >= vppStubSRv6PoliciesMax:
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		default:
			table.policies[request.BsidAddr] = &vppStubSRv6Policy{
				bsid:     request.BsidAddr,
				isEncap:  request.IsEncap,
				isSpray:  request.IsSpray,
				fibTable: request.FibTable,
				weight:   request.Weight,
				sids:     request.Sids,
			}
		}
		table.mu.Unlock()
	}

	sidCount := min(int(request.Sids.NumSids), len(request.Sids.Sids))
	sids := make([]string, 0, sidCount)
	for i := range sidCount {
		sids = append(sids, netip.AddrFrom16(request.Sids.Sids[i]).String())
	}
	fields := map[string]any{
		vppStubFieldBSID:   netip.AddrFrom16(request.BsidAddr).String(),
		"is_encap":         request.IsEncap,
		"fib_table":        request.FibTable,
		"sids":             sids,
		"weight":           request.Weight,
		vppStubFieldRetval: reply.Retval,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubSRv6Table) deletePolicy(body []byte) (map[string]any, []byte, error) {
	var request sr.SrPolicyDel
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short sr_policy_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := sr.SrPolicyDelReply{}
	table.mu.Lock()
	table.ensureSeededLocked()
	switch {
	case table.policies[request.BsidAddr] == nil:
		reply.Retval = vppStubSRv6RetvalMissing
	case table.policyHasSteeringLocked(request.BsidAddr):
		reply.Retval = vppStubSRv6RetvalExists
	default:
		delete(table.policies, request.BsidAddr)
	}
	table.mu.Unlock()

	fields := map[string]any{
		vppStubFieldBSID:   netip.AddrFrom16(request.BsidAddr).String(),
		vppStubFieldRetval: reply.Retval,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubSRv6Table) steeringAddDel(body []byte) (map[string]any, []byte, error) {
	var request sr.SrSteeringAddDel
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short sr_steering_add_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := sr.SrSteeringAddDelReply{}
	target, valid := vppStubSteerTarget(&request)
	if valid {
		table.mu.Lock()
		table.ensureSeededLocked()
		if request.IsDel {
			if _, exists := table.steerings[target.key]; exists {
				delete(table.steerings, target.key)
			} else {
				reply.Retval = vppStubSRv6RetvalMissing
			}
		} else {
			reply.Retval = table.upsertSteeringLocked(&request, &target)
		}
		table.mu.Unlock()
	} else {
		reply.Retval = int32(api.INVALID_VALUE)
	}

	fields := map[string]any{
		"is_del":            request.IsDel,
		vppStubFieldBSID:    netip.AddrFrom16(request.BsidAddr).String(),
		"traffic_type":      request.TrafficType,
		vppStubFieldTableID: request.TableID,
		vppStubFieldPrefix:  target.prefixText,
		vppStubFieldRetval:  reply.Retval,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubSRv6Table) upsertSteeringLocked(
	request *sr.SrSteeringAddDel,
	target *vppStubSRv6SteerTarget,
) int32 {
	if table.policies[request.BsidAddr] == nil {
		return vppStubSRv6RetvalMissing
	}
	if target.checkTable {
		if !table.hasIPTableLocked(target.isIP6, request.TableID) {
			return vppStubSRv6RetvalNoTable
		}
	}
	if _, exists := table.steerings[target.key]; !exists {
		if len(table.steerings) >= vppStubSRv6SteeringsMax {
			return int32(api.LIMIT_EXCEEDED)
		}
	}
	table.steerings[target.key] = &vppStubSRv6Steer{
		key:        target.key,
		wirePrefix: target.wirePrefix,
		bsid:       request.BsidAddr,
	}
	return 0
}

func (table *vppStubSRv6Table) mutateIPTable(body []byte) (map[string]any, []byte, error) {
	var request ip.IPTableAddDel
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short ip_table_add_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	name := strings.TrimRight(request.Table.Name, "\x00")
	key := vppStubIPTableKey{isIP6: request.Table.IsIP6, tableID: request.Table.TableID}
	reply := ip.IPTableAddDelReply{}

	table.mu.Lock()
	table.ensureSeededLocked()
	if request.IsAdd {
		if _, exists := table.ipTables[key]; !exists {
			if len(table.ipTables) >= vppStubIPTablesMax {
				reply.Retval = int32(api.LIMIT_EXCEEDED)
			} else {
				table.ipTables[key] = ip.IPTable{
					TableID: key.tableID,
					IsIP6:   key.isIP6,
					Name:    name,
				}
			}
		}
	} else {
		switch {
		case key.tableID == 0:
			reply.Retval = int32(api.INVALID_VALUE)
		case !table.hasIPTableLocked(key.isIP6, key.tableID):
			reply.Retval = int32(api.NO_SUCH_FIB)
		default:
			delete(table.ipTables, key)
		}
	}
	table.mu.Unlock()

	fields := map[string]any{
		vppStubFieldIsAdd:   request.IsAdd,
		vppStubFieldTableID: key.tableID,
		vppStubFieldIsIP6:   key.isIP6,
		vppStubFieldName:    name,
		vppStubFieldRetval:  reply.Retval,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

// serveSRv6Dump streams sr_policies_details, sr_steering_pol_details, or
// ip_table_details frames. The client's trailing control_ping reply terminates
// GoVPP's multipart dump.
func (state *vppStubState) serveSRv6Dump(
	writer io.Writer,
	name string,
	contextID uint32,
	body []byte,
) error {
	switch name {
	case "sr_policies_dump":
		var request sr.SrPoliciesDump
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		details := state.srv6.snapshotPolicies()
		if err := state.writeLog("sr_policies_dump", contextID, map[string]any{"policies": len(details)}); err != nil {
			return err
		}
		for i := range details {
			if err := state.writeDumpReply(writer, "sr_policies_details", contextID, &details[i]); err != nil {
				return err
			}
		}
		return nil
	case "sr_steering_pol_dump":
		var request sr.SrSteeringPolDump
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		details := state.srv6.snapshotSteerings()
		if err := state.writeLog("sr_steering_pol_dump", contextID, map[string]any{"steerings": len(details)}); err != nil {
			return err
		}
		for i := range details {
			if err := state.writeDumpReply(writer, "sr_steering_pol_details", contextID, &details[i]); err != nil {
				return err
			}
		}
		return nil
	case "ip_table_dump":
		var request ip.IPTableDump
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		details := state.srv6.snapshotIPTables()
		if err := state.writeLog("ip_table_dump", contextID, map[string]any{"tables": len(details)}); err != nil {
			return err
		}
		for i := range details {
			if err := state.writeDumpReply(writer, "ip_table_details", contextID, &details[i]); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported stub SRv6 dump %q", name)
	}
}

func (table *vppStubSRv6Table) snapshotPolicies() []sr.SrPoliciesDetails {
	table.mu.Lock()
	defer table.mu.Unlock()
	table.ensureSeededLocked()
	out := make([]sr.SrPoliciesDetails, 0, len(table.policies))
	for _, policy := range table.policies {
		out = append(out, sr.SrPoliciesDetails{
			Bsid:        policy.bsid,
			IsSpray:     policy.isSpray,
			IsEncap:     policy.isEncap,
			FibTable:    policy.fibTable,
			NumSidLists: 1,
			SidLists:    []sr.Srv6SidList{policy.sids},
		})
	}
	slices.SortFunc(out, func(a, b sr.SrPoliciesDetails) int {
		return bytes.Compare(a.Bsid[:], b.Bsid[:])
	})
	return out
}

func (table *vppStubSRv6Table) snapshotSteerings() []sr.SrSteeringPolDetails {
	table.mu.Lock()
	defer table.mu.Unlock()
	table.ensureSeededLocked()
	entries := make([]*vppStubSRv6Steer, 0, len(table.steerings))
	for _, entry := range table.steerings {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, compareVPPStubSRv6Steers)
	out := make([]sr.SrSteeringPolDetails, 0, len(entries))
	for _, entry := range entries {
		out = append(out, sr.SrSteeringPolDetails{
			TrafficType: entry.key.trafficType,
			FibTable:    entry.key.tableID,
			Prefix:      entry.wirePrefix,
			SwIfIndex:   entry.key.swIfIndex,
			Bsid:        entry.bsid,
		})
	}
	return out
}

func (table *vppStubSRv6Table) snapshotIPTables() []ip.IPTableDetails {
	table.mu.Lock()
	defer table.mu.Unlock()
	table.ensureSeededLocked()
	out := make([]ip.IPTableDetails, 0, len(table.ipTables))
	for _, entry := range table.ipTables {
		out = append(out, ip.IPTableDetails{Table: entry})
	}
	slices.SortFunc(out, func(a, b ip.IPTableDetails) int {
		if a.Table.IsIP6 != b.Table.IsIP6 {
			if a.Table.IsIP6 {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Table.TableID, b.Table.TableID)
	})
	return out
}

func compareVPPStubSRv6Steers(a, b *vppStubSRv6Steer) int {
	if c := cmp.Compare(a.key.trafficType, b.key.trafficType); c != 0 {
		return c
	}
	if c := cmp.Compare(a.key.tableID, b.key.tableID); c != 0 {
		return c
	}
	if a.key.prefix.IsValid() != b.key.prefix.IsValid() {
		if a.key.prefix.IsValid() {
			return 1
		}
		return -1
	}
	if a.key.prefix.IsValid() {
		if c := a.key.prefix.Compare(b.key.prefix); c != 0 {
			return c
		}
	}
	return cmp.Compare(a.key.swIfIndex, b.key.swIfIndex)
}

func vppStubSteerTarget(request *sr.SrSteeringAddDel) (vppStubSRv6SteerTarget, bool) {
	switch request.TrafficType {
	case sr_types.SR_STEER_API_IPV4:
		prefix, ok := vppStubPrefixFromAPI(request.Prefix)
		if !ok {
			return vppStubSRv6SteerTarget{}, false
		}
		if !prefix.Addr().Is4() {
			return vppStubSRv6SteerTarget{}, false
		}
		return vppStubSRv6SteerTarget{
			key: vppStubSRv6SteerKey{
				trafficType: sr_types.SR_STEER_API_IPV4,
				tableID:     request.TableID,
				prefix:      prefix,
			},
			wirePrefix: vppStubPrefixToAPI(prefix),
			prefixText: prefix.String(),
			isIP6:      false,
			checkTable: true,
		}, true
	case sr_types.SR_STEER_API_IPV6:
		prefix, ok := vppStubPrefixFromAPI(request.Prefix)
		if !ok {
			return vppStubSRv6SteerTarget{}, false
		}
		if !prefix.Addr().Is6() {
			return vppStubSRv6SteerTarget{}, false
		}
		return vppStubSRv6SteerTarget{
			key: vppStubSRv6SteerKey{
				trafficType: sr_types.SR_STEER_API_IPV6,
				tableID:     request.TableID,
				prefix:      prefix,
			},
			wirePrefix: vppStubPrefixToAPI(prefix),
			prefixText: prefix.String(),
			isIP6:      true,
			checkTable: true,
		}, true
	case sr_types.SR_STEER_API_L2:
		return vppStubSRv6SteerTarget{
			key: vppStubSRv6SteerKey{
				trafficType: sr_types.SR_STEER_API_L2,
				tableID:     request.TableID,
				swIfIndex:   request.SwIfIndex,
			},
			checkTable: false,
		}, true
	default:
		// Traffic types come from the open VPP binary API.
		return vppStubSRv6SteerTarget{}, false
	}
}

func vppStubPrefixFromAPI(prefix ip_types.Prefix) (netip.Prefix, bool) {
	switch prefix.Address.Af {
	case ip_types.ADDRESS_IP4:
		if prefix.Len > 32 {
			return netip.Prefix{}, false
		}
		addr := netip.AddrFrom4(prefix.Address.Un.GetIP4())
		return netip.PrefixFrom(addr, int(prefix.Len)).Masked(), true
	case ip_types.ADDRESS_IP6:
		if prefix.Len > 128 {
			return netip.Prefix{}, false
		}
		addr := netip.AddrFrom16(prefix.Address.Un.GetIP6())
		return netip.PrefixFrom(addr, int(prefix.Len)).Masked(), true
	default:
		// Address families come from the open VPP binary API.
		return netip.Prefix{}, false
	}
}

func vppStubPrefixToAPI(prefix netip.Prefix) ip_types.Prefix {
	masked := prefix.Masked()
	out := ip_types.Prefix{Len: uint8(masked.Bits())} //nolint:gosec // prefix bits are 0..128
	if masked.Addr().Is6() {
		out.Address.Af = ip_types.ADDRESS_IP6
		out.Address.Un.SetIP6(ip_types.IP6Address(masked.Addr().As16()))
		return out
	}
	out.Address.Af = ip_types.ADDRESS_IP4
	out.Address.Un.SetIP4(ip_types.IP4Address(masked.Addr().As4()))
	return out
}
