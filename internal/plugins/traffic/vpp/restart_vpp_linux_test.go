// Design: docs/architecture/traffic/fw-7b-backend-hardening.md -- the VPP answers restartChannel gives.
// Related: restart_linux_test.go -- restartChannel, which dispatches to these.
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/plugins/policer/xlate.c
// (x86_pol_compute_hw_params), src/plugins/policer/policer_op.c (policer_input),
// src/vnet/classify/classify_api.c, src/vnet/classify/policer_classify.c
// (vnet_set_policer_classify_intfc) and src/vnet/feature/feature.c.

//go:build linux

package trafficvpp

import (
	"bytes"
	"fmt"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
)

// outputArc is one feature arc of one interface.
type outputArc struct {
	name      string
	swIfIndex interface_types.InterfaceIndex
}

// classifyModel is what VPP holds for the classify tables beside their
// sessions, and the output arcs of the interfaces.
type classifyModel struct {
	interfaces []*interfaces.SwInterfaceDetails
	masks      map[uint32][]byte
	nexts      map[uint32]uint32
	tags       map[uint32]uint32

	// arcs counts how often the output policer node is on an arc. A packet
	// meets the policer that many times. An absent key is an interface the arc
	// never held anything for.
	arcs map[outputArc]int

	// steered says for IPv4 and IPv6 whether the policer-classify feature is on
	// for an interface. No packet reads the table in a slot while it is off.
	steered map[interface_types.InterfaceIndex][2]bool

	// outputSlots holds the interface indexes an output bind made a slot for.
	outputSlots map[interface_types.InterfaceIndex]bool

	// freed records each table or policer deleted while a packet could still
	// reach it, and each write to a slot VPP does not have. VPP answers success
	// and then uses memory that is not its own.
	freed []string

	// refuse, when set, can fail a request before VPP carries it out.
	refuse func(api.Message) error
}

func ethernetInterface(name string, swIfIndex interface_types.InterfaceIndex) *interfaces.SwInterfaceDetails {
	return &interfaces.SwInterfaceDetails{
		InterfaceName: name, SwIfIndex: swIfIndex, SupSwIfIndex: uint32(swIfIndex),
		L2Address: ethernet_types.MacAddress{2, 0, 0, 0, 0, byte(swIfIndex)},
	}
}

func newClassifyModel() classifyModel {
	return classifyModel{
		interfaces: []*interfaces.SwInterfaceDetails{ethernetInterface("eth0", 5), ethernetInterface("eth1", 8)},
		masks:      make(map[uint32][]byte),
		nexts:      make(map[uint32]uint32),
		tags:       make(map[uint32]uint32),
		arcs: map[outputArc]int{
			{"ip4-output", 5}: 1, {"ip6-output", 5}: 1,
			{"ip4-output", 8}: 1, {"ip6-output", 8}: 1,
		},
		steered:     make(map[interface_types.InterfaceIndex][2]bool),
		outputSlots: map[interface_types.InterfaceIndex]bool{5: true, 8: true},
	}
}

// policerRetval answers INVALID_VALUE for a configuration VPP cannot compute.
func policerRetval(config policer_types.PolicerConfig) int32 {
	var refused bool
	//exhaustive:ignore
	switch config.Type {
	case policer_types.SSE2_QOS_POLICER_TYPE_API_1R2C:
		refused = config.Eir != 0 || config.Eb != 0 || config.Cir == 0 || config.Cb == 0
	case policer_types.SSE2_QOS_POLICER_TYPE_API_2R3C_RFC_2698:
		refused = config.Eir < config.Cir || slices.Contains([]uint64{uint64(config.Cir), config.Cb, config.Eb}, 0)
	default:
		refused = true
	}
	if refused {
		return int32(api.INVALID_VALUE)
	}
	return 0
}

// onOutputArcs puts the policer node on both arcs once more, or takes it off once.
func (c *restartChannel) onOutputArcs(swIfIndex interface_types.InterfaceIndex, enable bool) {
	for _, name := range policerOutputArcs {
		c.onArc(outputArc{name, swIfIndex}, enable)
	}
}

func (c *restartChannel) onArc(arc outputArc, enable bool) {
	if enable {
		c.arcs[arc]++
		return
	}
	c.arcs[arc] = max(c.arcs[arc]-1, 0)
}

// arcEnabled answers as vl_api_feature_is_enabled_t_handler does: an interface
// the arc never held anything for reads as enabled.
func (c *restartChannel) arcEnabled(req *feature.FeatureIsEnabled) bool {
	count, known := c.arcs[outputArc{req.ArcName, req.SwIfIndex}]
	if !known {
		return true
	}
	return count > 0
}

// setTable answers the classify table request. VPP checks the mask length before
// it looks at whether the request adds or deletes.
func (c *restartChannel) setTable(req *classify.ClassifyAddDelTable) (uint32, int32) {
	if uint32(len(req.Mask)) != req.MatchNVectors*classifyVectorLen {
		return 0, int32(api.INVALID_VALUE)
	}
	if !req.IsAdd {
		if _, exists := c.tables[req.TableIndex]; !exists {
			return 0, int32(api.NO_SUCH_TABLE)
		}
		if c.reachable()[req.TableIndex] {
			c.freed = append(c.freed, fmt.Sprintf("table %d", req.TableIndex))
		}
		delete(c.tables, req.TableIndex)
		return req.TableIndex, 0
	}
	if req.MatchNVectors == 0 || req.MatchNVectors > 5 {
		return 0, int32(api.INVALID_VALUE)
	}
	index := c.nextIndex
	c.nextIndex++
	c.tables[index] = make(map[string]uint32)
	c.masks[index] = slices.Clone(req.Mask)
	c.nexts[index] = req.NextTableIndex
	return index, 0
}

// setClassifySlots walks the families as VPP does: a family with no table is
// skipped, an add over a slot in use ends the walk with success, and a delete
// needs the table the slot holds. A slot that is filled turns the feature of its
// family on, and one that is emptied turns it off.
func (c *restartChannel) setClassifySlots(req *classify.PolicerClassifySetInterface) int32 {
	if rv := c.refusesInterface(req.SwIfIndex); rv != 0 {
		return rv
	}
	slots, bound := c.classify[req.SwIfIndex]
	if !bound {
		slots = [2]uint32{noTable, noTable}
	}
	defer func() {
		if slots == [2]uint32{noTable, noTable} {
			delete(c.classify, req.SwIfIndex)
			return
		}
		c.classify[req.SwIfIndex] = slots
	}()
	for family, table := range []uint32{req.IP4TableIndex, req.IP6TableIndex} {
		if table == noTable {
			continue
		}
		if _, exists := c.tables[table]; !exists {
			return int32(api.NO_SUCH_TABLE)
		}
		if req.IsAdd {
			if slots[family] != noTable {
				return 0
			}
			slots[family] = table
			c.steer(req.SwIfIndex, family, true)
			continue
		}
		if slots[family] != table {
			return int32(api.NO_SUCH_TABLE)
		}
		slots[family] = noTable
		c.steer(req.SwIfIndex, family, false)
	}
	return 0
}

// steer turns the policer-classify feature of one family on or off.
func (c *restartChannel) steer(swIfIndex interface_types.InterfaceIndex, family int, enable bool) {
	features := c.steered[swIfIndex]
	features[family] = enable
	c.steered[swIfIndex] = features
}

// refuseSecondClassifyBind fails, once, the first table bind of the second
// interface that binds tables, whichever interface that is.
func refuseSecondClassifyBind(failure error) func(api.Message) error {
	var first interface_types.InterfaceIndex
	seen, failed := false, false
	return func(request api.Message) error {
		req, attaches := request.(*classify.PolicerClassifySetInterface)
		if failed || !attaches || !req.IsAdd {
			return nil
		}
		if !seen {
			first, seen = req.SwIfIndex, true
		}
		if req.SwIfIndex == first {
			return nil
		}
		failed = true
		return failure
	}
}

// reachable answers the tables a packet can be looked up in: the chains bound to
// the interfaces that exist, for each family whose feature is on.
func (c *restartChannel) reachable() map[uint32]bool {
	seen := make(map[uint32]bool)
	for _, held := range c.interfaces {
		slots, bound := c.classify[held.SwIfIndex]
		if !bound {
			continue
		}
		for family, table := range slots {
			if !c.steered[held.SwIfIndex][family] {
				continue
			}
			for table != noTable && !seen[table] {
				seen[table] = true
				table = c.nexts[table]
			}
		}
	}
	return seen
}

// checkPolicerUnused records a policer that is deleted while a session or an
// output slot still sends packets to it.
func (c *restartChannel) checkPolicerUnused(name string) {
	index := c.policers[name].index
	for table := range c.reachable() {
		for _, target := range c.tables[table] {
			if target == index {
				c.freed = append(c.freed, "policer "+name+" of a session")
			}
		}
	}
	for swIfIndex, bound := range c.outputs {
		if bound != name {
			continue
		}
		for _, arc := range policerOutputArcs {
			if c.arcs[outputArc{arc, swIfIndex}] > 0 {
				c.freed = append(c.freed, "policer "+name+" of "+arc)
			}
		}
	}
}

// refusesInterface answers INVALID_SW_IF_INDEX for an interface VPP does not
// hold (VALIDATE_SW_IF_INDEX).
func (c *restartChannel) refusesInterface(swIfIndex interface_types.InterfaceIndex) int32 {
	for _, held := range c.interfaces {
		if held.SwIfIndex == swIfIndex {
			return 0
		}
	}
	return int32(api.INVALID_SW_IF_INDEX)
}

// setOutput answers an output bind or unbind as policer_input does. An unbind
// writes the slot of the index without checking that a bind ever made it.
func (c *restartChannel) setOutput(req *policer.PolicerOutput) int32 {
	if rv := c.refusesInterface(req.SwIfIndex); rv != 0 {
		return rv
	}
	if _, found := c.policers[req.Name]; !found {
		return int32(api.NO_SUCH_ENTRY)
	}
	c.onOutputArcs(req.SwIfIndex, req.Apply)
	if req.Apply {
		c.outputs[req.SwIfIndex] = req.Name
		c.outputSlots[req.SwIfIndex] = true
		return 0
	}
	c.unbinds++
	if !c.outputSlots[req.SwIfIndex] {
		c.freed = append(c.freed, fmt.Sprintf("output slot %d, which VPP never made", req.SwIfIndex))
	}
	delete(c.outputs, req.SwIfIndex)
	return 0
}

// attachReply answers the requests that only the classify tables and the
// feature arcs need.
func (c *restartChannel) attachReply(request, reply api.Message) error {
	switch req := request.(type) {
	case *classify.ClassifyTableIds:
		ids := make([]uint32, 0, len(c.tables))
		for table := range c.tables {
			ids = append(ids, table)
		}
		slices.Sort(ids)
		return restartReply(&classify.ClassifyTableIdsReply{Count: uint32(len(ids)), Ids: ids}, reply)
	case *feature.FeatureEnableDisable:
		rv := c.refusesInterface(req.SwIfIndex)
		if rv == 0 {
			c.onArc(outputArc{req.ArcName, req.SwIfIndex}, req.Enable)
		}
		return restartReply(&feature.FeatureEnableDisableReply{Retval: rv}, reply)
	case *feature.FeatureIsEnabled:
		rv := c.refusesInterface(req.SwIfIndex)
		return restartReply(&feature.FeatureIsEnabledReply{Retval: rv, IsEnabled: rv == 0 && c.arcEnabled(req)}, reply)
	default:
		return fmt.Errorf("unexpected request %T", req)
	}
}

// policerFor answers which policer the policer-classify node sends a frame to,
// and "" when no session matches it or the feature is off. family is 0 for IPv4
// and 1 for IPv6.
func (c *restartChannel) policerFor(swIfIndex interface_types.InterfaceIndex, family int, frame []byte) string {
	slots, bound := c.classify[swIfIndex]
	if !bound {
		return ""
	}
	if !c.steered[swIfIndex][family] {
		return ""
	}
	for table := slots[family]; table != noTable; table = c.nexts[table] {
		key := slices.Clone(c.masks[table])
		for i := range key {
			key[i] &= frame[i]
		}
		for match, index := range c.tables[table] {
			if !bytes.Equal(key, []byte(match)) {
				continue
			}
			name, _ := c.nameAt(index)
			return name
		}
	}
	return ""
}

// deleteInterface takes an interface away as VPP does: its features go, those of
// the output and of policer-classify both, and its policer slots stay
// (vnet_feature_add_del_sw_interface).
func (c *restartChannel) deleteInterface() {
	const swIfIndex interface_types.InterfaceIndex = 5
	c.interfaces = slices.DeleteFunc(c.interfaces, func(held *interfaces.SwInterfaceDetails) bool {
		return held.SwIfIndex == swIfIndex
	})
	for _, name := range policerOutputArcs {
		delete(c.arcs, outputArc{name, swIfIndex})
	}
	delete(c.steered, swIfIndex)
}
