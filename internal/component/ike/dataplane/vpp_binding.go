// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Facts: a binding that VPP lists and does not judge
// Related: vpp_policy.go -- bindPolicyInterfaceLocked and PolicyInterfaceBound, which ask before they rely on a binding
// Related: vpp_restored.go -- the replay, which asks too

//go:build ze_vpp

package dataplane

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ipsec"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	"github.com/ze-software/ze/internal/core/opererr"
)

// vppBinding is what VPP answers about the SPD of one interface.
type vppBinding uint8

const (
	// vppBindingUnknown is the zero value: VPP gave no answer.
	vppBindingUnknown vppBinding = iota
	// vppBindingNone is an interface where VPP lists no SPD of Ze.
	vppBindingNone
	// vppBindingDead is one where VPP lists the SPD and judges no packet. VPP keeps the
	// binding of an interface number when that interface is deleted, and a new interface can
	// get the same number.
	vppBindingDead
	// vppBindingJudging is one where VPP lists the SPD and judges the packets.
	vppBindingJudging
)

// vppIPsecFeature is one feature that VPP turns on for an interface with an SPD.
type vppIPsecFeature struct{ arc, name string }

// vppIPsecFeatures are the four of them. VPP answers yes for the two outbound ones on an
// interface that never had an SPD, so they prove nothing without the list of bindings.
var vppIPsecFeatures = [...]vppIPsecFeature{
	{"ip4-unicast", "ipsec4-input-feature"},
	{"ip6-unicast", "ipsec6-input-feature"},
	{"ip4-output", "ipsec4-output-feature"},
	{"ip6-output", "ipsec6-output-feature"},
}

// bindingLocked asks VPP whether it judges the packets of swIfIndex by Ze's SPD.
//
// The list of bindings names an SPD by its place in the memory of VPP and not by its number.
// So a binding that this backend did not make counts as Ze's only while Ze's SPD is the only
// one. b.mu is held.
func (b *vppBackend) bindingLocked(swIfIndex uint32) (vppBinding, error) {
	if !b.spdBound[swIfIndex] {
		held, err := b.spdIDs()
		if err != nil {
			return vppBindingUnknown, err
		}
		if len(held) > 1 {
			return vppBindingNone, nil
		}
	}
	bound, err := b.boundInterfacesLocked()
	if err != nil {
		return vppBindingUnknown, err
	}
	if !slices.Contains(bound, swIfIndex) {
		return vppBindingNone, nil
	}
	for _, want := range vppIPsecFeatures {
		on, err := b.featureOnLocked(swIfIndex, want)
		if err != nil {
			return vppBindingUnknown, err
		}
		if !on {
			return vppBindingDead, nil
		}
	}
	return vppBindingJudging, nil
}

// boundInterfacesLocked lists the interfaces that VPP lists with an SPD, whatever SPD it is.
// b.mu is held.
func (b *vppBackend) boundInterfacesLocked() ([]uint32, error) {
	if b.ch == nil {
		return nil, fmt.Errorf("vpp: ipsec spd interface dump: %w: %s", ErrVPPRead, vppChannelClosedMsg)
	}
	var bound []uint32
	req := b.ch.SendMultiRequest(&ipsec.IpsecSpdInterfaceDump{})
	for {
		details := &ipsec.IpsecSpdInterfaceDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("vpp: ipsec spd interface dump: %w", err)
		}
		if stop {
			return bound, nil
		}
		bound = append(bound, uint32(details.SwIfIndex))
	}
}

// featureOnLocked asks VPP whether one feature is on for swIfIndex. b.mu is held.
func (b *vppBackend) featureOnLocked(swIfIndex uint32, want vppIPsecFeature) (bool, error) {
	if b.ch == nil {
		return false, fmt.Errorf("vpp: feature %s: %w: %s", want.name, ErrVPPRead, vppChannelClosedMsg)
	}
	reply := &feature.FeatureIsEnabledReply{}
	err := b.ch.SendRequest(&feature.FeatureIsEnabled{
		ArcName: want.arc, FeatureName: want.name, SwIfIndex: interface_types.InterfaceIndex(swIfIndex),
	}).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	if err != nil {
		return false, fmt.Errorf("vpp: feature %s of interface %d: %w", want.name, swIfIndex, err)
	}
	return reply.IsEnabled, nil
}

// releaseOtherBindingsLocked takes Ze's SPD off each interface but keep. b.mu is held.
func (b *vppBackend) releaseOtherBindingsLocked(keep uint32) error {
	var errs []error
	for swIfIndex := range b.spdBound {
		if swIfIndex == keep {
			continue
		}
		if err := b.unbindSPD(swIfIndex); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func vppBindingUnknownError(name string, err error) error {
	return opererr.Wrap(err,
		"vpp: Ze cannot tell whether VPP judges the packets of IPsec WAN interface "+strconv.Quote(name),
		"VPP did not say whether its IPsec features are on there, so Ze changes nothing there and asks again",
		"vppctl show ipsec spd bindings")
}
