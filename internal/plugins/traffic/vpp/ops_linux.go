// Design: docs/architecture/traffic/fw-7b-backend-hardening.md -- govppOps production adapter
// Related: ops.go (vppOps interface), backend_linux.go (Apply/reconcile consumers)
// Upstream: https://github.com/FDio/vpp/tree/v26.06/src/plugins/policer,
// policer_api.c and policer_op.c; consumed through GoVPP v0.13.0 binapi/policer.

//go:build linux

package trafficvpp

import (
	"errors"
	"fmt"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
)

// govppOps is the production adapter that implements vppOps on top of a
// live GoVPP api.Channel. Stateless by design -- the channel is the only
// field, and each method is a direct wrap around a single VPP RPC with
// retval decoding. Tests substitute a fakeOps that records calls.
//
// See `ops.go` for the interface definition.
type govppOps struct {
	ch api.Channel
}

// dumpInterfaces walks SwInterfaceDump and returns a name->sw_if_index
// map for every interface VPP currently knows about. Called once per
// Apply; sw_if_index values change on interface recreate so the lookup
// must not be cached across Applys.
func (g *govppOps) dumpInterfaces() (map[string]interface_types.InterfaceIndex, error) {
	req := &interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	rctx := g.ch.SendMultiRequest(req)
	out := make(map[string]interface_types.InterfaceIndex)
	for {
		d := &interfaces.SwInterfaceDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("SwInterfaceDump: %w", err)
		}
		if last {
			break
		}
		out[d.InterfaceName] = d.SwIfIndex
	}
	return out, nil
}

// dumpPolicers returns every policer name currently present in VPP. Used only
// by startup orphan cleanup; normal reconciliation uses the in-memory tracker
// because VPP does not expose enough binding state to reconstruct Ze's full
// desired model.
func (g *govppOps) dumpPolicers() ([]string, error) {
	req := &policer.PolicerDump{}
	rctx := g.ch.SendMultiRequest(req)
	var names []string
	for {
		d := &policer.PolicerDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("PolicerDump: %w", err)
		}
		if last {
			break
		}
		names = append(names, d.Name)
	}
	return names, nil
}

// policerRead checks index ownership and captures the live configuration in the
// same indexed dump. Callers MUST retain it before updating for failure recovery.
func (g *govppOps) policerRead(name string, index uint32) (policer.PolicerAddDel, bool, error) {
	rctx := g.ch.SendMultiRequest(&policer.PolicerDumpV2{PolicerIndex: index})
	var prior policer.PolicerAddDel
	found := false
	for {
		d := &policer.PolicerDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return prior, false, fmt.Errorf("PolicerDumpV2: %w", err)
		}
		if last {
			return prior, found, nil
		}
		if d.Name == name {
			found = true
			prior = policer.PolicerAddDel{
				IsAdd: true, Name: name, Cir: d.Cir, Eir: d.Eir, Cb: d.Cb, Eb: d.Eb,
				RateType: d.RateType, RoundType: d.RoundType, Type: d.Type,
				ColorAware: d.ColorAware, ConformAction: d.ConformAction,
				ExceedAction: d.ExceedAction, ViolateAction: d.ViolateAction,
			}
		}
	}
}

// policerUpdate changes a previously confirmed policer without deleting its
// live binding. The create API rejects duplicate names and is not an upsert.
func (g *govppOps) policerUpdate(index uint32, p *policer.PolicerAddDel) error {
	req := &policer.PolicerUpdate{
		PolicerIndex: index,
		Infos: policer_types.PolicerConfig{
			Cir: p.Cir, Eir: p.Eir, Cb: p.Cb, Eb: p.Eb,
			RateType: p.RateType, RoundType: p.RoundType, Type: p.Type,
			ColorAware: p.ColorAware, ConformAction: p.ConformAction,
			ExceedAction: p.ExceedAction, ViolateAction: p.ViolateAction,
		},
	}
	reply := &policer.PolicerUpdateReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerUpdate: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerUpdate: %w", apiErr)
	}
	return nil
}

// policerAddDel wraps PolicerAddDel with retval checking. Retval != 0 is
// decoded via api.RetvalToVPPApiError so the caller sees VPP's named error
// (e.g. ENOMEM, INVALID_VALUE) instead of a raw integer. Returns the index
// VPP assigned to the policer (required by policerDelete).
func (g *govppOps) policerAddDel(req *policer.PolicerAddDel) (uint32, error) {
	reply := &policer.PolicerAddDelReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("PolicerAddDel: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return 0, fmt.Errorf("PolicerAddDel: %w", apiErr)
	}
	return reply.PolicerIndex, nil
}

// policerDelete removes the policer name at the index VPP gave it. It answers
// NO_SUCH_ENTRY when that index does not hold that name: VPP gives the index of a
// deleted policer to the next one it creates, and PolicerDel compares no name, so
// a delete by index alone can take another owner's policer.
func (g *govppOps) policerDelete(name string, index uint32) error {
	_, held, err := g.policerRead(name, index)
	if err != nil {
		return err
	}
	if !held {
		return fmt.Errorf("policer %q at index %d: %w", name, index, api.NO_SUCH_ENTRY)
	}
	reply := &policer.PolicerDelReply{}
	if err := g.ch.SendRequest(&policer.PolicerDel{PolicerIndex: index}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerDel: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerDel: %w", apiErr)
	}
	return nil
}

// policerDeleteByName removes a policer by name via the older add/del API.
// Startup orphan cleanup only has names from PolicerDump, not VPP indexes.
func (g *govppOps) policerDeleteByName(name string) error {
	req := &policer.PolicerAddDel{IsAdd: false, Name: name}
	reply := &policer.PolicerAddDelReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerAddDel(delete): %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerAddDel(delete): %w", apiErr)
	}
	return nil
}

// policerOutputFeature is the VPP node a bound output policer runs in, and
// policerOutputArcs are the feature arcs PolicerOutput puts it on.
const policerOutputFeature = "policer-output"

var policerOutputArcs = [...]string{"ip4-output", "ip6-output"}

// maxStackedFeatures bounds how many times one node is taken off an arc before
// Ze reports that it does not go.
const maxStackedFeatures = 1024

// errOutputHalfBound reports a bind that filled the policer slot and then failed
// on the arcs, so the interface may send unpoliced. The next Apply starts by
// removing what VPP holds.
var errOutputHalfBound = errors.New("the output policer is not on every output arc")

// errOutputSlotStale reports that an output slot can still hold the index of a
// policer VPP deleted. The removal MUST NOT pass over it (alreadyGone).
var errOutputSlotStale = errors.New("the output slot still names a deleted policer")

// policerOutput binds (apply=true) or unbinds (apply=false) a policer by
// name to an interface's output. This is the mechanism by which a
// configured class rate actually limits egress traffic.
//
// Every bind request adds the policer node to the output arcs again, although
// the interface has one policer slot (vnet_config_add_feature compares nothing).
// A packet then meets the policer once per bind and gets a fraction of the rate.
// So a bind leaves the node on each arc exactly once, whatever was there before.
//
// A caller MUST unbind only an interface this VPP process had a bind for: VPP
// writes the slot without checking that it exists. policerOutputRelease is for
// an interface whose past is unknown.
//
// An unbind that answers NO_SUCH_ENTRY changed nothing: VPP looks the policer up
// by name first, and a policer that someone deleted leaves its index in the slot.
// The slot is then cleared (clearStaleOutput), so no packet reads that index, and
// the answer still reaches the caller.
func (g *govppOps) policerOutput(name string, swIfIndex interface_types.InterfaceIndex, apply bool) error {
	err := g.setPolicerOutput(name, swIfIndex, apply)
	if !apply && errors.Is(err, api.NO_SUCH_ENTRY) {
		if clearErr := g.clearStaleOutput(name, swIfIndex); clearErr != nil {
			return fmt.Errorf("%w: %w", errOutputSlotStale, clearErr)
		}
	}
	if err != nil {
		return err
	}
	if !apply {
		return nil
	}
	for _, arc := range policerOutputArcs {
		if err := g.clearOutputFeature(arc, swIfIndex); err != nil {
			return fmt.Errorf("%w: %w", errOutputHalfBound, err)
		}
		if err := g.setOutputFeature(arc, swIfIndex, true); err != nil {
			return fmt.Errorf("%w: %w", errOutputHalfBound, err)
		}
	}
	return nil
}

// clearStaleOutput empties the output slot of an interface whose policer name is
// gone from VPP.
//
// Taking the node off the two IP arcs is not enough. A bind also turns the
// policer on for bridged (L2) output, and only an unbind turns that off and
// writes the slot (policer_input). VPP unbinds by the name of a policer it holds,
// so one is made under the same name for the release and deleted after it. It
// drops nothing, and a Ze that stops half way finds it by its name at the next
// start (cleanupStartupOrphans).
func (g *govppOps) clearStaleOutput(name string, swIfIndex interface_types.InterfaceIndex) error {
	// First, so that routed packets are safe when a later step fails.
	for _, arc := range policerOutputArcs {
		if err := g.clearOutputFeature(arc, swIfIndex); err != nil {
			return err
		}
	}
	index, err := g.policerAddDel(passAllPolicer(name))
	if err != nil {
		return fmt.Errorf("temporary policer %q: %w", name, err)
	}
	if err := g.policerOutputRelease(name, swIfIndex); err != nil {
		return fmt.Errorf("release with the temporary policer %q: %w", name, err)
	}
	if err := g.policerDelete(name, index); err != nil {
		return fmt.Errorf("delete the temporary policer %q: %w", name, err)
	}
	return nil
}

// passAllPolicer answers a policer that transmits every packet, at any rate.
func passAllPolicer(name string) *policer.PolicerAddDel {
	const kbps = 1_000_000
	transmit := policer_types.Sse2QosAction{Type: policer_types.SSE2_QOS_ACTION_API_TRANSMIT}
	return &policer.PolicerAddDel{
		IsAdd:         true,
		Name:          name,
		Cir:           kbps,
		Cb:            burstBytes(kbps),
		RateType:      policer_types.SSE2_QOS_RATE_API_KBPS,
		RoundType:     policer_types.SSE2_QOS_ROUND_API_TO_UP,
		Type:          policer_types.SSE2_QOS_POLICER_TYPE_API_1R2C,
		ConformAction: transmit,
		ExceedAction:  transmit,
		ViolateAction: transmit,
	}
}

// policerOutputRelease leaves an interface with no output policer, whatever an
// earlier Ze bound there and however often. The bind makes VPP create the slot
// the unbind writes, and the node leaves the arcs before the slot is emptied,
// because it reads the slot without checking it.
func (g *govppOps) policerOutputRelease(name string, swIfIndex interface_types.InterfaceIndex) error {
	if err := g.setPolicerOutput(name, swIfIndex, true); err != nil {
		return err
	}
	for _, arc := range policerOutputArcs {
		if err := g.clearOutputFeature(arc, swIfIndex); err != nil {
			return err
		}
	}
	return g.setPolicerOutput(name, swIfIndex, false)
}

// clearOutputFeature takes the policer node off an arc until VPP says it is
// gone. The question comes after a removal because VPP answers "enabled" for an
// interface its arc never held anything for (vnet_feature_is_enabled answers a
// negative number there), and a removal makes the arc know the interface.
func (g *govppOps) clearOutputFeature(arc string, swIfIndex interface_types.InterfaceIndex) error {
	for range maxStackedFeatures {
		if err := g.setOutputFeature(arc, swIfIndex, false); err != nil {
			return err
		}
		reply := &feature.FeatureIsEnabledReply{}
		req := &feature.FeatureIsEnabled{ArcName: arc, FeatureName: policerOutputFeature, SwIfIndex: swIfIndex}
		if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
			return fmt.Errorf("FeatureIsEnabled %s: %w", arc, err)
		}
		if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
			return fmt.Errorf("FeatureIsEnabled %s: %w", arc, apiErr)
		}
		if !reply.IsEnabled {
			return nil
		}
	}
	return fmt.Errorf("%s is still on %s after %d removals", policerOutputFeature, arc, maxStackedFeatures)
}

func (g *govppOps) setOutputFeature(arc string, swIfIndex interface_types.InterfaceIndex, enable bool) error {
	reply := &feature.FeatureEnableDisableReply{}
	req := &feature.FeatureEnableDisable{ArcName: arc, FeatureName: policerOutputFeature, SwIfIndex: swIfIndex, Enable: enable}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("FeatureEnableDisable %s: %w", arc, err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("FeatureEnableDisable %s: %w", arc, apiErr)
	}
	return nil
}

func (g *govppOps) setPolicerOutput(name string, swIfIndex interface_types.InterfaceIndex, apply bool) error {
	req := &policer.PolicerOutput{Name: name, SwIfIndex: swIfIndex, Apply: apply}
	reply := &policer.PolicerOutputReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("PolicerOutput: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("PolicerOutput: %w", apiErr)
	}
	return nil
}

// classifyAddDelTable wraps ClassifyAddDelTable. On create (isAdd=true,
// tableIdx=^uint32(0)) VPP assigns and returns a fresh table index. Match
// vectors count is derived from the mask length; skipNVectors is passed
// through so the policer-classify arc examines the right byte window.
// nextTableIdx chains a miss to a successor table (^uint32(0) = end of chain);
// real VPP v25.10 stores it as the table's NextTbl so a miss on the head falls
// through (validated: chained head shows NextTbl = successor index).
func (g *govppOps) classifyAddDelTable(tableIdx uint32, mask []byte, skipNVectors, nextTableIdx uint32, isAdd bool) (uint32, error) {
	// VPP refuses a request whose mask length is not its vector count times 16,
	// on a delete too, so a delete sends the index and leaves both at zero.
	req := &classify.ClassifyAddDelTable{TableIndex: tableIdx}
	if isAdd {
		req = &classify.ClassifyAddDelTable{
			IsAdd:          true,
			TableIndex:     tableIdx,
			Nbuckets:       2,
			MemorySize:     1 << 20,
			SkipNVectors:   skipNVectors,
			MatchNVectors:  uint32(len(mask)) / classifyVectorLen,
			NextTableIndex: nextTableIdx,
			MissNextIndex:  ^uint32(0),
			MaskLen:        uint32(len(mask)),
			Mask:           mask,
		}
	}
	reply := &classify.ClassifyAddDelTableReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("ClassifyAddDelTable: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return 0, fmt.Errorf("ClassifyAddDelTable: %w", apiErr)
	}
	return reply.NewTableIndex, nil
}

// classifyAddDelSession wraps ClassifyAddDelSession. policerIdx is the policer
// a matching packet is steered to on the policer-classify arc, carried in
// HitNextIndex -- byte-for-byte the session VPP's own CLI `classify session ...
// policer-hit-next <name>` produces (next_index=policer index, action=0),
// verified against VPP v25.10. OpaqueIndex carries steerSessionTag. VPP refuses
// a match that does not span the skipped and the matched vectors of the table,
// so the tables skip none and mask from the first octet of the frame.
func (g *govppOps) classifyAddDelSession(tableIdx, policerIdx uint32, match []byte, isAdd bool) error {
	req := &classify.ClassifyAddDelSession{
		IsAdd:        isAdd,
		TableIndex:   tableIdx,
		HitNextIndex: policerIdx,
		OpaqueIndex:  steerSessionTag,
		MatchLen:     uint32(len(match)),
		Match:        match,
	}
	reply := &classify.ClassifyAddDelSessionReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ClassifyAddDelSession: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("ClassifyAddDelSession: %w", apiErr)
	}
	return nil
}
