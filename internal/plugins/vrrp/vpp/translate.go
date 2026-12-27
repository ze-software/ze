// RFC: standards/rfc/short/rfc9568.md -- owner priority 255, accept-mode, centisecond interval, IPv6 VIP order
//
// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- pure GroupSpec to VPP binapi/vrrp translation
// Related: register_startup.go -- declares the binapi/vrrp messages used here

package vrrpvpp

import (
	"cmp"
	"fmt"
	"slices"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"

	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
)

const (
	invalidSwIfIndex = ^interface_types.InterfaceIndex(0)
	v3IntervalMinMs  = 10
	v3IntervalMaxMs  = 40950
	v3IntervalStepMs = 10
	vrrpMaxAddresses = 255
	vrrpMaxTrackIfs  = 255
)

// VRKey uniquely identifies a VPP virtual router across dumps, events, and
// add/del operations because VrrpVrDetails does not expose vrrp_index.
type VRKey struct {
	SwIfIndex interface_types.InterfaceIndex
	VrID      uint8
	IsIPv6    bool
}

// VRKeyFromAddDel extracts the VRKey from a VrrpVrAddDel request.
func VRKeyFromAddDel(req *vrrpbinapi.VrrpVrAddDel) VRKey {
	return VRKey{
		SwIfIndex: req.SwIfIndex,
		VrID:      req.VrID,
		IsIPv6:    req.Flags&vrrpbinapi.VRRP_API_VR_IPV6 != 0,
	}
}

// VRKeyFromDetails extracts the VRKey from a VrrpVrDetails dump record.
func VRKeyFromDetails(details *vrrpbinapi.VrrpVrDetails) VRKey {
	return VRKey{
		SwIfIndex: details.Config.SwIfIndex,
		VrID:      details.Config.VrID,
		IsIPv6:    details.Config.Flags&vrrpbinapi.VRRP_API_VR_IPV6 != 0,
	}
}

// VRKeyFromEvent extracts the VRKey from a VrrpVrEvent notification.
func VRKeyFromEvent(ev *vrrpbinapi.VrrpVrEvent) VRKey {
	return VRKey{
		SwIfIndex: ev.Vr.SwIfIndex,
		VrID:      ev.Vr.VrID,
		IsIPv6:    ev.Vr.IsIPv6 != 0,
	}
}

// VPPStateToFSM translates a VPP VrrpVrState into Ze's VRRP FSM state.
func VPPStateToFSM(state vrrpbinapi.VrrpVrState) fsm.State {
	// Open set: state arrives from VPP over the binary API.
	switch state {
	case vrrpbinapi.VRRP_API_VR_STATE_MASTER:
		return fsm.StateMaster
	case vrrpbinapi.VRRP_API_VR_STATE_BACKUP:
		return fsm.StateBackup
	case vrrpbinapi.VRRP_API_VR_STATE_INIT, vrrpbinapi.VRRP_API_VR_STATE_INTF_DOWN:
		return fsm.StateInitialize
	default:
		return fsm.StateInitialize
	}
}

// TranslatedVR holds the pure VPP binary API payloads derived from one
// GroupSpec and its resolved VPP interface indices.
type TranslatedVR struct {
	Key      VRKey
	AddDel   vrrpbinapi.VrrpVrAddDel
	TrackIfs []vrrpbinapi.VrrpVrTrackIf
}

// TranslateGroup converts a validated GroupSpec, its hosting VPP sw_if_index,
// and its resolved tracked interface indices into VPP binary API payloads.
// Pure: performs no VPP calls and does not mutate spec or tracked.
func TranslateGroup(
	spec vrrp.GroupSpec,
	swIfIndex interface_types.InterfaceIndex,
	tracked map[string]interface_types.InterfaceIndex,
) (TranslatedVR, error) {
	if !isValidSwIfIndex(swIfIndex) {
		return TranslatedVR{}, fmt.Errorf("%s: invalid VPP sw_if_index %d", spec.Describe(), swIfIndex)
	}
	if spec.VRID == 0 {
		return TranslatedVR{}, fmt.Errorf("%s: vrid must be 1..255", spec.Describe())
	}
	if len(spec.VIPs) == 0 {
		return TranslatedVR{}, fmt.Errorf("%s: at least one virtual-address is required", spec.Describe())
	}
	if len(spec.VIPs) > vrrpMaxAddresses {
		return TranslatedVR{}, fmt.Errorf("%s: %d virtual-addresses exceed VPP limit %d", spec.Describe(), len(spec.VIPs), vrrpMaxAddresses)
	}

	isIPv6, err := parseVRRPFamily(spec)
	if err != nil {
		return TranslatedVR{}, err
	}

	interval, err := encodeCentisecondInterval(spec)
	if err != nil {
		return TranslatedVR{}, err
	}

	// RFC 9568 Section 5.2.4: "The priority value for the VRRP Router that owns
	// the IPvX address associated with the Virtual Router MUST be 255 (decimal)."
	priority := spec.Priority
	if spec.IsOwner {
		priority = vrrp.OwnerPriority
	}
	if priority == 0 {
		return TranslatedVR{}, fmt.Errorf("%s: priority must be 1..255", spec.Describe())
	}

	var flags vrrpbinapi.VrrpVrFlags
	if spec.Preempt {
		flags |= vrrpbinapi.VRRP_API_VR_PREEMPT
	}
	// RFC 9568 Section 6.1: the address owner always accepts packets addressed
	// to its virtual addresses regardless of Accept_Mode.
	if spec.EffectiveAcceptMode() {
		flags |= vrrpbinapi.VRRP_API_VR_ACCEPT
	}
	if isIPv6 {
		flags |= vrrpbinapi.VRRP_API_VR_IPV6
	}

	addrs, err := translateVIPs(spec, isIPv6)
	if err != nil {
		return TranslatedVR{}, err
	}

	trackIfs, err := translateTrackedInterfaces(spec, tracked)
	if err != nil {
		return TranslatedVR{}, err
	}

	addDel := vrrpbinapi.VrrpVrAddDel{
		IsAdd:     1,
		SwIfIndex: swIfIndex,
		VrID:      spec.VRID,
		Priority:  priority,
		Interval:  interval,
		Flags:     flags,
		NAddrs:    uint8(len(addrs)),
		Addrs:     addrs,
	}
	return TranslatedVR{
		Key:      VRKeyFromAddDel(&addDel),
		AddDel:   addDel,
		TrackIfs: trackIfs,
	}, nil
}

func isValidSwIfIndex(idx interface_types.InterfaceIndex) bool {
	if idx == 0 {
		return false
	}
	return idx != invalidSwIfIndex
}

func parseVRRPFamily(spec vrrp.GroupSpec) (bool, error) {
	switch spec.Family {
	case vrrp.FamilyIPv4:
		return false, nil
	case vrrp.FamilyIPv6:
		return true, nil
	default:
		return false, fmt.Errorf("%s: unsupported address family %q", spec.Describe(), spec.Family)
	}
}

func encodeCentisecondInterval(spec vrrp.GroupSpec) (uint16, error) {
	// RFC 9568 Section 5.2.7: Max Advertise Interval is encoded in centiseconds
	// (1..4095 cs, corresponding to 10..40950 ms in 10 ms steps).
	if spec.AdvertIntervalMs < v3IntervalMinMs {
		return 0, fmt.Errorf("%s: advertise-interval-milliseconds %d is below VRRPv3 minimum %d", spec.Describe(), spec.AdvertIntervalMs, v3IntervalMinMs)
	}
	if spec.AdvertIntervalMs > v3IntervalMaxMs {
		return 0, fmt.Errorf("%s: advertise-interval-milliseconds %d exceeds VRRPv3 maximum %d", spec.Describe(), spec.AdvertIntervalMs, v3IntervalMaxMs)
	}
	if spec.AdvertIntervalMs%v3IntervalStepMs != 0 {
		return 0, fmt.Errorf("%s: advertise-interval-milliseconds %d must be a multiple of %d", spec.Describe(), spec.AdvertIntervalMs, v3IntervalStepMs)
	}
	return uint16(spec.AdvertIntervalMs / v3IntervalStepMs), nil
}

// translateVIPs converts spec.VIPs into ip_types.Address values while
// preserving configuration order (RFC 9568 Section 5.2.9).
func translateVIPs(spec vrrp.GroupSpec, isIPv6 bool) ([]ip_types.Address, error) {
	addrs := make([]ip_types.Address, 0, len(spec.VIPs))
	for _, vip := range spec.VIPs {
		if !vip.IsValid() {
			return nil, fmt.Errorf("%s: invalid virtual-address", spec.Describe())
		}
		if isIPv6 {
			if vip.Is4() {
				return nil, fmt.Errorf("%s: virtual-address %s is not an IPv6 address", spec.Describe(), vip)
			}
			a16 := vip.As16()
			var ip6 ip_types.IP6Address
			copy(ip6[:], a16[:])
			addrs = append(addrs, ip_types.Address{
				Af: ip_types.ADDRESS_IP6,
				Un: ip_types.AddressUnionIP6(ip6),
			})
			continue
		}
		if !vip.Is4() {
			return nil, fmt.Errorf("%s: virtual-address %s is not an IPv4 address", spec.Describe(), vip)
		}
		a4 := vip.As4()
		var ip4 ip_types.IP4Address
		copy(ip4[:], a4[:])
		addrs = append(addrs, ip_types.Address{
			Af: ip_types.ADDRESS_IP4,
			Un: ip_types.AddressUnionIP4(ip4),
		})
	}
	return addrs, nil
}

func translateTrackedInterfaces(
	spec vrrp.GroupSpec,
	tracked map[string]interface_types.InterfaceIndex,
) ([]vrrpbinapi.VrrpVrTrackIf, error) {
	if len(spec.TrackedInterfaces) == 0 {
		return nil, nil
	}
	if len(spec.TrackedInterfaces) > vrrpMaxTrackIfs {
		return nil, fmt.Errorf("%s: %d tracked interfaces exceed VPP limit %d", spec.Describe(), len(spec.TrackedInterfaces), vrrpMaxTrackIfs)
	}
	out := make([]vrrpbinapi.VrrpVrTrackIf, 0, len(spec.TrackedInterfaces))
	for _, entry := range spec.TrackedInterfaces {
		idx, ok := tracked[entry.Name]
		if !ok {
			return nil, fmt.Errorf("%s: tracked interface %q has no resolved VPP sw_if_index", spec.Describe(), entry.Name)
		}
		if !isValidSwIfIndex(idx) {
			return nil, fmt.Errorf("%s: tracked interface %q has invalid VPP sw_if_index %d", spec.Describe(), entry.Name, idx)
		}
		if entry.PriorityDecrement == 0 {
			return nil, fmt.Errorf("%s: tracked interface %q has zero priority-decrement", spec.Describe(), entry.Name)
		}
		out = append(out, vrrpbinapi.VrrpVrTrackIf{
			SwIfIndex: idx,
			Priority:  entry.PriorityDecrement,
		})
	}
	slices.SortFunc(out, func(a, b vrrpbinapi.VrrpVrTrackIf) int {
		if c := cmp.Compare(a.SwIfIndex, b.SwIfIndex); c != 0 {
			return c
		}
		return cmp.Compare(a.Priority, b.Priority)
	})
	return out, nil
}
