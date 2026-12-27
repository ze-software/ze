// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP verifier tests
// Related: verify.go -- Verify

package vrrpvpp

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
)

func validVPPv4Group() vrrp.GroupSpec {
	return vrrp.GroupSpec{
		IfType:           "ethernet",
		Interface:        "eth0",
		Unit:             "0",
		Family:           vrrp.FamilyIPv4,
		Name:             "uplink",
		VRID:             10,
		VIPs:             []netip.Addr{netip.MustParseAddr("192.0.2.1")},
		Priority:         200,
		Preempt:          true,
		AdvertIntervalMs: 1000,
		Version:          vrrp.VersionV3,
		Checksum:         packet.ChecksumRFC5798Compatible,
	}
}

func validVPPv6Group() vrrp.GroupSpec {
	return vrrp.GroupSpec{
		IfType:           "ethernet",
		Interface:        "eth0",
		Unit:             "0",
		Family:           vrrp.FamilyIPv6,
		Name:             "uplink-v6",
		VRID:             10,
		VIPs:             []netip.Addr{netip.MustParseAddr("fe80::1"), netip.MustParseAddr("2001:db8::1")},
		Priority:         200,
		Preempt:          true,
		AdvertIntervalMs: 1000,
		Version:          vrrp.VersionV3,
		Checksum:         packet.ChecksumRFC9568,
	}
}

// TestVPPVRRPVerify verifies exact-or-reject validation for VPP VRRP groups.
//
// VALIDATES: spec-vrrp-7 AC-1, AC-2 -- accepts IPv4 VRRPv3 with checksum
// rfc5798-compatible and IPv6 VRRPv3, and refuses version 2, IPv4 checksum
// rfc9568, and preempt-delay-seconds > 0 with actionable *opererr.Error
// messages naming interface backend vpp and the fix.
// PREVENTS: silent acceptance of VRRPv2, RFC 9568 IPv4 message-only checksums,
// or preemption hold-down timers that VPP vrrp_plugin.so cannot honor.
func TestVPPVRRPVerify(t *testing.T) {
	t.Run("accepts empty slice", func(t *testing.T) {
		if err := Verify(nil); err != nil {
			t.Fatalf("Verify(nil) = %v, want nil", err)
		}
	})

	t.Run("accepts valid IPv4 and IPv6 VRRPv3 groups", func(t *testing.T) {
		v4 := validVPPv4Group()
		v4.AcceptMode = true
		v4.TrackedInterfaces = []vrrp.TrackedInterface{{Name: "eth1", PriorityDecrement: 50}}
		v6 := validVPPv6Group()
		if err := Verify([]vrrp.GroupSpec{v4, v6}); err != nil {
			t.Fatalf("Verify valid VPP groups = %v, want nil", err)
		}
	})

	t.Run("refuses version 2", func(t *testing.T) {
		spec := validVPPv4Group()
		spec.Version = vrrp.VersionV2
		err := Verify([]vrrp.GroupSpec{spec})
		if err == nil {
			t.Fatal("Verify accepted version 2 on VPP")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error type = %T, want *opererr.Error: %v", err, err)
		}
		msg := opErr.Error()
		for _, want := range []string{"uplink", "interface backend vpp", "version 3", "interface backend kernel"} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q must contain %q", msg, want)
			}
		}
	})

	t.Run("refuses IPv4 checksum rfc9568", func(t *testing.T) {
		spec := validVPPv4Group()
		spec.Checksum = packet.ChecksumRFC9568
		err := Verify([]vrrp.GroupSpec{spec})
		if err == nil {
			t.Fatal("Verify accepted IPv4 checksum rfc9568 on VPP")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error type = %T, want *opererr.Error: %v", err, err)
		}
		msg := opErr.Error()
		for _, want := range []string{"uplink", "backend", "interface backend vpp", "checksum rfc5798-compatible", "interface backend kernel"} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q must contain %q", msg, want)
			}
		}
	})

	t.Run("refuses IPv4 unspecified checksum", func(t *testing.T) {
		spec := validVPPv4Group()
		spec.Checksum = packet.ChecksumUnspecified
		if err := Verify([]vrrp.GroupSpec{spec}); err == nil {
			t.Fatal("Verify accepted IPv4 ChecksumUnspecified on VPP")
		}
	})

	t.Run("refuses non-zero preempt-delay-seconds", func(t *testing.T) {
		for _, delay := range []uint16{1, 10} {
			spec := validVPPv4Group()
			spec.PreemptDelaySeconds = delay
			err := Verify([]vrrp.GroupSpec{spec})
			if err == nil {
				t.Fatalf("Verify accepted preempt-delay-seconds %d on VPP", delay)
			}
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("error type = %T, want *opererr.Error: %v", err, err)
			}
			msg := opErr.Error()
			for _, want := range []string{"uplink", "interface backend vpp", "preempt-delay-seconds", "interface backend kernel"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q must contain %q", msg, want)
				}
			}
		}
	})
}
