// Design: docs/functional-tests.md -- VPP stub policer, classify, feature, and NAT44-ED tables.
// Related: cmd_vpp_stub.go -- dispatches traffic QoS, classify, feature, and NAT44-ED RPCs.
// Upstream: https://github.com/FDio/vpp/blob/v26.06/src/vnet/policer/policer.api,
// src/vnet/classify/classify.api, src/vnet/feature/feature.api,
// and src/plugins/nat/nat44-ed/nat44_ed.api.

package vppstub

import (
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
)

const (
	vppStubTrafficMax            = 4096
	vppStubClassifyTableHeader   = 37
	vppStubClassifySessionHeader = 26
	vppStubClassifyMaskMax       = 65536
	vppStubClassifyNoTable       = ^uint32(0)
)

type vppStubPolicerRecord struct {
	index   uint32
	details policer.PolicerDetails
}

type vppStubClassifyTable struct {
	id        uint32
	nBuckets  uint32
	skipVec   uint32
	matchVec  uint32
	nextTable uint32
	missNext  uint32
	mask      []byte
	sessions  []classify.ClassifySessionDetails
}

type vppStubFeatureKey struct {
	swIfIndex interface_types.InterfaceIndex
	arc       string
	name      string
}

// vppStubTrafficTable retains policer, classify, and feature arc state for the
// VPP stub. Its zero value is ready for use. Safe for concurrent use.
type vppStubTrafficTable struct {
	mu           sync.Mutex
	policers     map[uint32]*vppStubPolicerRecord
	policerNames map[string]uint32
	nextPolicer  uint32
	tables       map[uint32]*vppStubClassifyTable
	tableOrder   []uint32
	nextTable    uint32
	ifaceClass   map[interface_types.InterfaceIndex][3]uint32
	features     map[vppStubFeatureKey]int
}

func (table *vppStubTrafficTable) clearInterface(swIfIndex interface_types.InterfaceIndex) {
	table.mu.Lock()
	defer table.mu.Unlock()
	delete(table.ifaceClass, swIfIndex)
	for key := range table.features {
		if key.swIfIndex == swIfIndex {
			delete(table.features, key)
		}
	}
}

func (table *vppStubTrafficTable) mutate(
	name string,
	body []byte,
) (map[string]any, []byte, error) {
	switch name {
	case "policer_add":
		return table.policerAdd(body)
	case "policer_add_del":
		return table.policerAddDel(body)
	case "policer_update":
		return table.policerUpdate(body)
	case "policer_del":
		return table.policerDel(body)
	case "policer_input_v2":
		return table.policerBindIndex(body, true)
	case "policer_output_v2":
		return table.policerBindIndex(body, false)
	case "policer_output":
		return table.policerBindName(body)
	case "classify_table_ids":
		return table.classifyTableIDs(body)
	case "classify_add_del_table":
		return table.classifyAddDelTable(body)
	case "classify_add_del_session":
		return table.classifyAddDelSession(body)
	case "classify_table_info":
		return table.classifyTableInfo(body)
	case "policer_classify_set_interface":
		return table.policerClassifySetInterface(body)
	case "feature_enable_disable":
		return table.featureEnableDisable(body)
	case "feature_is_enabled":
		return table.featureIsEnabled(body)
	default:
		return nil, nil, fmt.Errorf("unsupported stub traffic mutation %q", name)
	}
}

func (table *vppStubTrafficTable) policerAdd(body []byte) (map[string]any, []byte, error) {
	var request policer.PolicerAdd
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short policer_add body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	name := strings.TrimRight(request.Name, "\x00")
	reply := policer.PolicerAddReply{}

	table.mu.Lock()
	if table.policers == nil {
		table.policers = make(map[uint32]*vppStubPolicerRecord)
		table.policerNames = make(map[string]uint32)
	}
	if _, exists := table.policerNames[name]; exists {
		reply.Retval = int32(api.VALUE_EXIST)
	} else if len(table.policers) >= vppStubTrafficMax {
		reply.Retval = int32(api.LIMIT_EXCEEDED)
	} else {
		idx := table.nextPolicer
		table.nextPolicer++
		table.policerNames[name] = idx
		table.policers[idx] = &vppStubPolicerRecord{
			index: idx,
			details: policer.PolicerDetails{
				Name:          name,
				Cir:           request.Infos.Cir,
				Eir:           request.Infos.Eir,
				Cb:            request.Infos.Cb,
				Eb:            request.Infos.Eb,
				RateType:      request.Infos.RateType,
				RoundType:     request.Infos.RoundType,
				Type:          request.Infos.Type,
				ColorAware:    request.Infos.ColorAware,
				ConformAction: request.Infos.ConformAction,
				ExceedAction:  request.Infos.ExceedAction,
				ViolateAction: request.Infos.ViolateAction,
			},
		}
		reply.PolicerIndex = idx
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldName: name, vppStubFieldPolicerIndex: reply.PolicerIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) policerAddDel(body []byte) (map[string]any, []byte, error) {
	var request policer.PolicerAddDel
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short policer_add_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	name := strings.TrimRight(request.Name, "\x00")
	reply := policer.PolicerAddDelReply{}

	table.mu.Lock()
	if table.policers == nil {
		table.policers = make(map[uint32]*vppStubPolicerRecord)
		table.policerNames = make(map[string]uint32)
	}
	if request.IsAdd {
		if _, exists := table.policerNames[name]; exists {
			reply.Retval = int32(api.VALUE_EXIST)
		} else if len(table.policers) >= vppStubTrafficMax {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			idx := table.nextPolicer
			table.nextPolicer++
			table.policerNames[name] = idx
			table.policers[idx] = &vppStubPolicerRecord{
				index: idx,
				details: policer.PolicerDetails{
					Name:          name,
					Cir:           request.Cir,
					Eir:           request.Eir,
					Cb:            request.Cb,
					Eb:            request.Eb,
					RateType:      request.RateType,
					RoundType:     request.RoundType,
					Type:          request.Type,
					ColorAware:    request.ColorAware,
					ConformAction: request.ConformAction,
					ExceedAction:  request.ExceedAction,
					ViolateAction: request.ViolateAction,
				},
			}
			reply.PolicerIndex = idx
		}
	} else {
		if idx, exists := table.policerNames[name]; exists {
			delete(table.policerNames, name)
			delete(table.policers, idx)
			reply.PolicerIndex = idx
		} else {
			reply.Retval = int32(api.NO_SUCH_ENTRY)
		}
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldIsAdd: request.IsAdd, vppStubFieldName: name, vppStubFieldPolicerIndex: reply.PolicerIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) policerUpdate(body []byte) (map[string]any, []byte, error) {
	var request policer.PolicerUpdate
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short policer_update body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := policer.PolicerUpdateReply{}

	table.mu.Lock()
	if rec, exists := table.policers[request.PolicerIndex]; exists {
		rec.details.Cir = request.Infos.Cir
		rec.details.Eir = request.Infos.Eir
		rec.details.Cb = request.Infos.Cb
		rec.details.Eb = request.Infos.Eb
		rec.details.RateType = request.Infos.RateType
		rec.details.RoundType = request.Infos.RoundType
		rec.details.Type = request.Infos.Type
		rec.details.ColorAware = request.Infos.ColorAware
		rec.details.ConformAction = request.Infos.ConformAction
		rec.details.ExceedAction = request.Infos.ExceedAction
		rec.details.ViolateAction = request.Infos.ViolateAction
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldPolicerIndex: request.PolicerIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) policerDel(body []byte) (map[string]any, []byte, error) {
	var request policer.PolicerDel
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short policer_del body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := policer.PolicerDelReply{}

	table.mu.Lock()
	if rec, exists := table.policers[request.PolicerIndex]; exists {
		delete(table.policerNames, rec.details.Name)
		delete(table.policers, request.PolicerIndex)
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldPolicerIndex: request.PolicerIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) policerBindIndex(body []byte, isInput bool) (map[string]any, []byte, error) {
	var idx uint32
	var swIf interface_types.InterfaceIndex
	var apply bool
	if isInput {
		var request policer.PolicerInputV2
		if len(body) < request.Size() {
			return nil, nil, fmt.Errorf("short policer_input_v2 body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, err
		}
		idx, swIf, apply = request.PolicerIndex, request.SwIfIndex, request.Apply
	} else {
		var request policer.PolicerOutputV2
		if len(body) < request.Size() {
			return nil, nil, fmt.Errorf("short policer_output_v2 body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return nil, nil, err
		}
		idx, swIf, apply = request.PolicerIndex, request.SwIfIndex, request.Apply
	}

	var retval int32
	table.mu.Lock()
	if _, exists := table.policers[idx]; !exists {
		retval = int32(api.NO_SUCH_ENTRY)
	} else if !isInput {
		table.setOutputArcLocked(swIf, apply)
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldPolicerIndex: idx, vppStubFieldSwIfIndex: swIf, "apply": apply}
	if isInput {
		reply := policer.PolicerInputV2Reply{Retval: retval}
		encoded, err := reply.Marshal(nil)
		return fields, encoded, err
	}
	reply := policer.PolicerOutputV2Reply{Retval: retval}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) policerBindName(body []byte) (map[string]any, []byte, error) {
	var request policer.PolicerOutput
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short policer_output body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	name := strings.TrimRight(request.Name, "\x00")
	reply := policer.PolicerOutputReply{}

	table.mu.Lock()
	if _, exists := table.policerNames[name]; exists {
		table.setOutputArcLocked(request.SwIfIndex, request.Apply)
	} else {
		reply.Retval = int32(api.NO_SUCH_ENTRY)
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldName: name, vppStubFieldSwIfIndex: request.SwIfIndex, "apply": request.Apply}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

const (
	vppStubArcIP4Output = "ip4-output"
	vppStubArcIP6Output = "ip6-output"
)

func (table *vppStubTrafficTable) setOutputArcLocked(swIfIndex interface_types.InterfaceIndex, apply bool) {
	for _, arc := range [2]string{vppStubArcIP4Output, vppStubArcIP6Output} {
		table.countFeatureLocked(vppStubFeatureKey{swIfIndex: swIfIndex, arc: arc, name: "policer-output"}, apply)
	}
}

// setIPsecFeatures turns the four features on or off that make VPP judge the packets of
// an interface by its SPD: outbound where a packet leaves, inbound where it arrives.
// feature_is_enabled reads them, and an interface delete clears them.
func (table *vppStubTrafficTable) setIPsecFeatures(swIfIndex interface_types.InterfaceIndex, enable bool) {
	table.mu.Lock()
	defer table.mu.Unlock()
	for _, key := range [4]vppStubFeatureKey{
		{swIfIndex: swIfIndex, arc: vppStubArcIP4Output, name: "ipsec4-output-feature"},
		{swIfIndex: swIfIndex, arc: vppStubArcIP6Output, name: "ipsec6-output-feature"},
		{swIfIndex: swIfIndex, arc: "ip4-unicast", name: "ipsec4-input-feature"},
		{swIfIndex: swIfIndex, arc: "ip6-unicast", name: "ipsec6-input-feature"},
	} {
		table.countFeatureLocked(key, enable)
	}
}

// countFeatureLocked adds or drops one enable of a feature. A drop of a feature that is
// off changes nothing. Caller MUST hold table.mu.
func (table *vppStubTrafficTable) countFeatureLocked(key vppStubFeatureKey, enable bool) {
	if enable {
		if table.features == nil {
			table.features = make(map[vppStubFeatureKey]int)
		}
		table.features[key]++
		return
	}
	if table.features[key] > 1 {
		table.features[key]--
		return
	}
	delete(table.features, key)
}

func (table *vppStubTrafficTable) classifyTableIDs(body []byte) (map[string]any, []byte, error) {
	var request classify.ClassifyTableIds
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short classify_table_ids body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	table.mu.Lock()
	ids := slices.Clone(table.tableOrder)
	table.mu.Unlock()
	reply := classify.ClassifyTableIdsReply{
		Count: uint32(len(ids)), //nolint:gosec // bounded by vppStubTrafficMax
		Ids:   ids,
	}
	encoded, err := reply.Marshal(nil)
	return map[string]any{vppStubFieldCount: len(ids)}, encoded, err
}

func (table *vppStubTrafficTable) classifyAddDelTable(body []byte) (map[string]any, []byte, error) {
	if len(body) < vppStubClassifyTableHeader {
		return nil, nil, fmt.Errorf("short classify_add_del_table body: %d", len(body))
	}
	maskLen := binary.BigEndian.Uint32(body[33:37])
	if maskLen > vppStubClassifyMaskMax {
		return nil, nil, fmt.Errorf("classify_add_del_table mask_len %d exceeds stub limit %d", maskLen, vppStubClassifyMaskMax)
	}
	if uint64(len(body)-vppStubClassifyTableHeader) < uint64(maskLen) {
		return nil, nil, fmt.Errorf("short classify_add_del_table mask: %d bytes for %d", len(body)-vppStubClassifyTableHeader, maskLen)
	}
	var request classify.ClassifyAddDelTable
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := classify.ClassifyAddDelTableReply{
		NewTableIndex: vppStubClassifyNoTable,
		SkipNVectors:  request.SkipNVectors,
		MatchNVectors: request.MatchNVectors,
	}

	table.mu.Lock()
	if table.tables == nil {
		table.tables = make(map[uint32]*vppStubClassifyTable)
	}
	if request.IsAdd {
		if len(table.tables) >= vppStubTrafficMax {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			idx := request.TableIndex
			if idx == vppStubClassifyNoTable {
				idx = table.nextTable
				table.nextTable++
			}
			table.tables[idx] = &vppStubClassifyTable{
				id:        idx,
				nBuckets:  request.Nbuckets,
				skipVec:   request.SkipNVectors,
				matchVec:  request.MatchNVectors,
				nextTable: request.NextTableIndex,
				missNext:  request.MissNextIndex,
				mask:      slices.Clone(request.Mask),
			}
			if !slices.Contains(table.tableOrder, idx) {
				table.tableOrder = append(table.tableOrder, idx)
			}
			reply.NewTableIndex = idx
		}
	} else {
		if _, exists := table.tables[request.TableIndex]; exists {
			delete(table.tables, request.TableIndex)
			table.tableOrder = slices.DeleteFunc(table.tableOrder, func(id uint32) bool { return id == request.TableIndex })
			reply.NewTableIndex = request.TableIndex
		} else {
			reply.Retval = int32(api.NO_SUCH_TABLE)
		}
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldIsAdd: request.IsAdd, "new_table_index": reply.NewTableIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) classifyAddDelSession(body []byte) (map[string]any, []byte, error) {
	if len(body) < vppStubClassifySessionHeader {
		return nil, nil, fmt.Errorf("short classify_add_del_session body: %d", len(body))
	}
	matchLen := binary.BigEndian.Uint32(body[22:26])
	if matchLen > vppStubClassifyMaskMax {
		return nil, nil, fmt.Errorf("classify_add_del_session match_len %d exceeds stub limit %d", matchLen, vppStubClassifyMaskMax)
	}
	if uint64(len(body)-vppStubClassifySessionHeader) < uint64(matchLen) {
		return nil, nil, fmt.Errorf("short classify_add_del_session match: %d bytes for %d", len(body)-vppStubClassifySessionHeader, matchLen)
	}
	var request classify.ClassifyAddDelSession
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := classify.ClassifyAddDelSessionReply{}

	table.mu.Lock()
	tbl, exists := table.tables[request.TableIndex]
	switch {
	case !exists:
		reply.Retval = int32(api.NO_SUCH_TABLE)
	case request.IsAdd:
		reply.Retval = int32(addClassifySessionLocked(tbl, &request))
	default:
		reply.Retval = int32(delClassifySessionLocked(tbl, request.Match))
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldIsAdd: request.IsAdd, "table_index": request.TableIndex}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func addClassifySessionLocked(tbl *vppStubClassifyTable, request *classify.ClassifyAddDelSession) api.VPPApiError {
	for i := range tbl.sessions {
		if !slices.Equal(tbl.sessions[i].Match, request.Match) {
			continue
		}
		tbl.sessions[i].HitNextIndex = request.HitNextIndex
		tbl.sessions[i].OpaqueIndex = request.OpaqueIndex
		tbl.sessions[i].Advance = request.Advance
		return 0
	}
	if len(tbl.sessions) >= vppStubTrafficMax {
		return api.LIMIT_EXCEEDED
	}
	tbl.sessions = append(tbl.sessions, classify.ClassifySessionDetails{
		TableID:      request.TableIndex,
		HitNextIndex: request.HitNextIndex,
		Advance:      request.Advance,
		OpaqueIndex:  request.OpaqueIndex,
		MatchLength:  uint32(len(request.Match)), //nolint:gosec // bounded by vppStubClassifyMaskMax
		Match:        slices.Clone(request.Match),
	})
	return 0
}

func delClassifySessionLocked(tbl *vppStubClassifyTable, match []byte) api.VPPApiError {
	prevLen := len(tbl.sessions)
	tbl.sessions = slices.DeleteFunc(tbl.sessions, func(s classify.ClassifySessionDetails) bool {
		return slices.Equal(s.Match, match)
	})
	if len(tbl.sessions) == prevLen {
		return api.NO_SUCH_ENTRY
	}
	return 0
}

func (table *vppStubTrafficTable) classifyTableInfo(body []byte) (map[string]any, []byte, error) {
	var request classify.ClassifyTableInfo
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short classify_table_info body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := classify.ClassifyTableInfoReply{TableID: request.TableID}

	table.mu.Lock()
	if tbl, exists := table.tables[request.TableID]; exists {
		reply.Nbuckets = tbl.nBuckets
		reply.SkipNVectors = tbl.skipVec
		reply.MatchNVectors = tbl.matchVec
		reply.ActiveSessions = uint32(len(tbl.sessions)) //nolint:gosec // bounded by vppStubTrafficMax
		reply.NextTableIndex = tbl.nextTable
		reply.MissNextIndex = tbl.missNext
		reply.MaskLength = uint32(len(tbl.mask)) //nolint:gosec // bounded by vppStubClassifyMaskMax
		reply.Mask = slices.Clone(tbl.mask)
	} else {
		reply.Retval = int32(api.NO_SUCH_TABLE)
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldTableID: request.TableID}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) policerClassifySetInterface(body []byte) (map[string]any, []byte, error) {
	var request classify.PolicerClassifySetInterface
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short policer_classify_set_interface body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	reply := classify.PolicerClassifySetInterfaceReply{}
	requested := [3]uint32{request.IP4TableIndex, request.IP6TableIndex, request.L2TableIndex}

	table.mu.Lock()
	if table.ifaceClass == nil {
		table.ifaceClass = make(map[interface_types.InterfaceIndex][3]uint32)
	}
	slots, bound := table.ifaceClass[request.SwIfIndex]
	if !bound {
		slots = [3]uint32{vppStubClassifyNoTable, vppStubClassifyNoTable, vppStubClassifyNoTable}
	}
	if request.IsAdd {
		if !bound && len(table.ifaceClass) >= vppStubTrafficMax {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			for i := range slots {
				if requested[i] == vppStubClassifyNoTable {
					continue
				}
				if slots[i] == vppStubClassifyNoTable {
					slots[i] = requested[i]
				}
			}
			table.ifaceClass[request.SwIfIndex] = slots
		}
	} else {
		for i := range slots {
			if requested[i] == vppStubClassifyNoTable {
				continue
			}
			if slots[i] != requested[i] {
				reply.Retval = int32(api.NO_SUCH_TABLE)
				break
			}
			slots[i] = vppStubClassifyNoTable
		}
		if reply.Retval == 0 {
			table.ifaceClass[request.SwIfIndex] = slots
		}
	}
	table.mu.Unlock()

	fields := map[string]any{
		vppStubFieldSwIfIndex: request.SwIfIndex,
		vppStubFieldIsAdd:     request.IsAdd,
		"ip4_table_index":     request.IP4TableIndex,
		"ip6_table_index":     request.IP6TableIndex,
	}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) featureEnableDisable(body []byte) (map[string]any, []byte, error) {
	var request feature.FeatureEnableDisable
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short feature_enable_disable body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	arcName := strings.TrimRight(request.ArcName, "\x00")
	featName := strings.TrimRight(request.FeatureName, "\x00")
	key := vppStubFeatureKey{swIfIndex: request.SwIfIndex, arc: arcName, name: featName}
	reply := feature.FeatureEnableDisableReply{}

	table.mu.Lock()
	if table.features == nil {
		table.features = make(map[vppStubFeatureKey]int)
	}
	if request.Enable {
		if _, exists := table.features[key]; !exists && len(table.features) >= vppStubTrafficMax {
			reply.Retval = int32(api.LIMIT_EXCEEDED)
		} else {
			table.features[key]++
		}
	} else {
		if table.features[key] > 0 {
			table.features[key]--
			if table.features[key] == 0 {
				delete(table.features, key)
			}
		}
	}
	table.mu.Unlock()

	fields := map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, "arc": arcName, "feature": featName, vppStubFieldEnable: request.Enable}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (table *vppStubTrafficTable) featureIsEnabled(body []byte) (map[string]any, []byte, error) {
	var request feature.FeatureIsEnabled
	if len(body) < request.Size() {
		return nil, nil, fmt.Errorf("short feature_is_enabled body: %d", len(body))
	}
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, err
	}
	arcName := strings.TrimRight(request.ArcName, "\x00")
	featName := strings.TrimRight(request.FeatureName, "\x00")
	key := vppStubFeatureKey{swIfIndex: request.SwIfIndex, arc: arcName, name: featName}

	table.mu.Lock()
	enabled := table.features[key] > 0
	table.mu.Unlock()

	reply := feature.FeatureIsEnabledReply{IsEnabled: enabled}
	fields := map[string]any{vppStubFieldSwIfIndex: request.SwIfIndex, "arc": arcName, "feature": featName, "is_enabled": enabled}
	encoded, err := reply.Marshal(nil)
	return fields, encoded, err
}

func (state *vppStubState) serveTrafficDump(
	writer io.Writer,
	name string,
	contextID uint32,
	body []byte,
) error {
	switch name {
	case "policer_dump":
		var request policer.PolicerDump
		if len(body) < request.Size() {
			return fmt.Errorf("short policer_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		matchName := strings.TrimRight(request.MatchName, "\x00")
		state.traffic.mu.Lock()
		var rows []policer.PolicerDetails
		for _, rec := range state.traffic.policers {
			if request.MatchNameValid && rec.details.Name != matchName {
				continue
			}
			rows = append(rows, rec.details)
		}
		state.traffic.mu.Unlock()
		slices.SortFunc(rows, func(a, b policer.PolicerDetails) int { return strings.Compare(a.Name, b.Name) })
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "policer_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "policer_dump_v2":
		var request policer.PolicerDumpV2
		if len(body) < request.Size() {
			return fmt.Errorf("short policer_dump_v2 body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.traffic.mu.Lock()
		var rows []policer.PolicerDetails
		for idx, rec := range state.traffic.policers {
			if request.PolicerIndex != ^uint32(0) && request.PolicerIndex != idx {
				continue
			}
			rows = append(rows, rec.details)
		}
		state.traffic.mu.Unlock()
		slices.SortFunc(rows, func(a, b policer.PolicerDetails) int { return strings.Compare(a.Name, b.Name) })
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldPolicerIndex: request.PolicerIndex, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "policer_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	case "classify_session_dump":
		var request classify.ClassifySessionDump
		if len(body) < request.Size() {
			return fmt.Errorf("short classify_session_dump body: %d", len(body))
		}
		if err := request.Unmarshal(body); err != nil {
			return err
		}
		state.traffic.mu.Lock()
		var rows []classify.ClassifySessionDetails
		if tbl, exists := state.traffic.tables[request.TableID]; exists {
			for i := range tbl.sessions {
				cp := tbl.sessions[i]
				cp.Match = slices.Clone(tbl.sessions[i].Match)
				rows = append(rows, cp)
			}
		}
		state.traffic.mu.Unlock()
		if err := state.writeLog(name, contextID, map[string]any{vppStubFieldTableID: request.TableID, vppStubFieldCount: len(rows)}); err != nil {
			return err
		}
		for i := range rows {
			if err := state.writeDumpReply(writer, "classify_session_details", contextID, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported stub traffic dump %q", name)
	}
}
