// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP translation tests
// Related: translate.go -- TranslateGroup, VRKey, VPPStateToFSM

package vrrpvpp

import (
	"net/netip"
	"slices"
	"testing"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"

	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
)

// TestVPPVRRPTranslate verifies pure GroupSpec-to-binapi/vrrp translation,
// VRKey extraction helpers, and VPPStateToFSM state mapping.
//
// VALIDATES: spec-vrrp-7 AC-1, AC-3 -- IPv4 and IPv6 flags, centisecond
// intervals (10 ms and 40950 ms bounds), RFC 9568 owner priority 255 and
// accept-mode forcing, exact VIP ordering, deterministic sorted TrackIfs, and
// invalid-input refusals.
// PREVENTS: interval-unit mistakes, reversed IPv6 VIP order, missing owner
// overrides, or non-deterministic tracked-interface ordering.
func TestVPPVRRPTranslate(t *testing.T) {
	t.Run("IPv4 non-owner with tracked interfaces", func(t *testing.T) {
		spec := vrrp.GroupSpec{
			IfType:           "ethernet",
			Interface:        "eth0",
			Unit:             "0",
			Family:           vrrp.FamilyIPv4,
			Name:             "lan",
			VRID:             42,
			VIPs:             []netip.Addr{netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.2")},
			Priority:         150,
			Preempt:          true,
			AcceptMode:       false,
			AdvertIntervalMs: 10, // minimum 1 centisecond
			Version:          vrrp.VersionV3,
			Checksum:         packet.ChecksumRFC5798Compatible,
			TrackedInterfaces: []vrrp.TrackedInterface{
				{Name: "eth2", PriorityDecrement: 30},
				{Name: "eth1", PriorityDecrement: 50},
			},
		}
		tracked := map[string]interface_types.InterfaceIndex{
			"eth2": 9,
			"eth1": 4,
		}

		got, err := TranslateGroup(spec, 3, tracked)
		if err != nil {
			t.Fatalf("TranslateGroup: %v", err)
		}
		wantKey := VRKey{SwIfIndex: 3, VrID: 42, IsIPv6: false}
		if got.Key != wantKey {
			t.Fatalf("Key = %+v, want %+v", got.Key, wantKey)
		}
		if got.AddDel.IsAdd != 1 {
			t.Errorf("IsAdd = %d, want 1", got.AddDel.IsAdd)
		}
		if got.AddDel.SwIfIndex != 3 || got.AddDel.VrID != 42 {
			t.Errorf("SwIfIndex/VrID = %d/%d, want 3/42", got.AddDel.SwIfIndex, got.AddDel.VrID)
		}
		if got.AddDel.Priority != 150 {
			t.Errorf("Priority = %d, want 150", got.AddDel.Priority)
		}
		if got.AddDel.Interval != 1 {
			t.Errorf("Interval = %d, want 1 cs", got.AddDel.Interval)
		}
		if got.AddDel.Flags != vrrpbinapi.VRRP_API_VR_PREEMPT {
			t.Errorf("Flags = %v, want VRRP_API_VR_PREEMPT", got.AddDel.Flags)
		}
		if got.AddDel.NAddrs != 2 || len(got.AddDel.Addrs) != 2 {
			t.Fatalf("Addrs = %+v (NAddrs=%d), want 2", got.AddDel.Addrs, got.AddDel.NAddrs)
		}
		if got.AddDel.Addrs[0].Af != ip_types.ADDRESS_IP4 || got.AddDel.Addrs[0].Un.GetIP4() != (ip_types.IP4Address{192, 0, 2, 10}) {
			t.Errorf("Addrs[0] = %+v, want 192.0.2.10 first", got.AddDel.Addrs[0])
		}
		if got.AddDel.Addrs[1].Af != ip_types.ADDRESS_IP4 || got.AddDel.Addrs[1].Un.GetIP4() != (ip_types.IP4Address{192, 0, 2, 2}) {
			t.Errorf("Addrs[1] = %+v, want 192.0.2.2 second", got.AddDel.Addrs[1])
		}

		wantTrack := []vrrpbinapi.VrrpVrTrackIf{
			{SwIfIndex: 4, Priority: 50},
			{SwIfIndex: 9, Priority: 30},
		}
		if !slices.Equal(got.TrackIfs, wantTrack) {
			t.Fatalf("TrackIfs = %+v, want %+v", got.TrackIfs, wantTrack)
		}
	})

	t.Run("owner forces priority 255 and accept flag", func(t *testing.T) {
		spec := validVPPv4Group()
		spec.Priority = 100
		spec.Preempt = false
		spec.AcceptMode = false
		spec.IsOwner = true
		spec.AdvertIntervalMs = 40950 // maximum 4095 centiseconds

		got, err := TranslateGroup(spec, 5, nil)
		if err != nil {
			t.Fatalf("TranslateGroup owner: %v", err)
		}
		if got.AddDel.Priority != vrrp.OwnerPriority {
			t.Errorf("owner Priority = %d, want %d", got.AddDel.Priority, vrrp.OwnerPriority)
		}
		if got.AddDel.Interval != 4095 {
			t.Errorf("Interval = %d, want 4095 cs", got.AddDel.Interval)
		}
		if got.AddDel.Flags != vrrpbinapi.VRRP_API_VR_ACCEPT {
			t.Errorf("owner Flags = %v, want VRRP_API_VR_ACCEPT", got.AddDel.Flags)
		}
	})

	t.Run("IPv6 preserves link-local first and sets IPV6 flag", func(t *testing.T) {
		spec := validVPPv6Group()
		spec.AcceptMode = true
		got, err := TranslateGroup(spec, 7, nil)
		if err != nil {
			t.Fatalf("TranslateGroup IPv6: %v", err)
		}
		wantKey := VRKey{SwIfIndex: 7, VrID: 10, IsIPv6: true}
		if got.Key != wantKey {
			t.Fatalf("Key = %+v, want %+v", got.Key, wantKey)
		}
		wantFlags := vrrpbinapi.VRRP_API_VR_PREEMPT | vrrpbinapi.VRRP_API_VR_ACCEPT | vrrpbinapi.VRRP_API_VR_IPV6
		if got.AddDel.Flags != wantFlags {
			t.Errorf("Flags = %v, want %v", got.AddDel.Flags, wantFlags)
		}
		if len(got.AddDel.Addrs) != 2 {
			t.Fatalf("len(Addrs) = %d, want 2", len(got.AddDel.Addrs))
		}
		ll := netip.MustParseAddr("fe80::1").As16()
		glob := netip.MustParseAddr("2001:db8::1").As16()
		if got.AddDel.Addrs[0].Af != ip_types.ADDRESS_IP6 || got.AddDel.Addrs[0].Un.GetIP6() != ip_types.IP6Address(ll) {
			t.Errorf("Addrs[0] = %+v, want fe80::1 first", got.AddDel.Addrs[0])
		}
		if got.AddDel.Addrs[1].Af != ip_types.ADDRESS_IP6 || got.AddDel.Addrs[1].Un.GetIP6() != ip_types.IP6Address(glob) {
			t.Errorf("Addrs[1] = %+v, want 2001:db8::1 second", got.AddDel.Addrs[1])
		}
	})

	t.Run("key extraction helpers agree across AddDel Details and Event", func(t *testing.T) {
		addDel := &vrrpbinapi.VrrpVrAddDel{SwIfIndex: 6, VrID: 99, Flags: vrrpbinapi.VRRP_API_VR_IPV6}
		details := &vrrpbinapi.VrrpVrDetails{Config: vrrpbinapi.VrrpVrConf{SwIfIndex: 6, VrID: 99, Flags: vrrpbinapi.VRRP_API_VR_IPV6}}
		ev := &vrrpbinapi.VrrpVrEvent{Vr: vrrpbinapi.VrrpVrKey{SwIfIndex: 6, VrID: 99, IsIPv6: 1}}

		want := VRKey{SwIfIndex: 6, VrID: 99, IsIPv6: true}
		if got := VRKeyFromAddDel(addDel); got != want {
			t.Errorf("VRKeyFromAddDel = %+v, want %+v", got, want)
		}
		if got := VRKeyFromDetails(details); got != want {
			t.Errorf("VRKeyFromDetails = %+v, want %+v", got, want)
		}
		if got := VRKeyFromEvent(ev); got != want {
			t.Errorf("VRKeyFromEvent = %+v, want %+v", got, want)
		}
	})

	t.Run("VPPStateToFSM maps every VPP state", func(t *testing.T) {
		cases := []struct {
			in   vrrpbinapi.VrrpVrState
			want fsm.State
		}{
			{vrrpbinapi.VRRP_API_VR_STATE_MASTER, fsm.StateMaster},
			{vrrpbinapi.VRRP_API_VR_STATE_BACKUP, fsm.StateBackup},
			{vrrpbinapi.VRRP_API_VR_STATE_INIT, fsm.StateInitialize},
			{vrrpbinapi.VRRP_API_VR_STATE_INTF_DOWN, fsm.StateInitialize},
			{vrrpbinapi.VrrpVrState(99), fsm.StateInitialize},
		}
		for _, tc := range cases {
			if got := VPPStateToFSM(tc.in); got != tc.want {
				t.Errorf("VPPStateToFSM(%v) = %v, want %v", tc.in, got, tc.want)
			}
		}
	})

	t.Run("refuses invalid inputs", func(t *testing.T) {
		badSwIf := validVPPv4Group()
		if _, err := TranslateGroup(badSwIf, 0, nil); err == nil {
			t.Error("expected error for sw_if_index 0")
		}
		if _, err := TranslateGroup(badSwIf, invalidSwIfIndex, nil); err == nil {
			t.Error("expected error for invalid sw_if_index ~0")
		}

		badInterval := validVPPv4Group()
		badInterval.AdvertIntervalMs = 15
		if _, err := TranslateGroup(badInterval, 2, nil); err == nil {
			t.Error("expected error for non-multiple-of-10 interval")
		}

		badVIPFamily := validVPPv4Group()
		badVIPFamily.VIPs = []netip.Addr{netip.MustParseAddr("fe80::1")}
		if _, err := TranslateGroup(badVIPFamily, 2, nil); err == nil {
			t.Error("expected error for IPv6 VIP in IPv4 group")
		}

		missingTrack := validVPPv4Group()
		missingTrack.TrackedInterfaces = []vrrp.TrackedInterface{{Name: "eth9", PriorityDecrement: 20}}
		if _, err := TranslateGroup(missingTrack, 2, nil); err == nil {
			t.Error("expected error for unresolved tracked interface")
		}
	})
}
