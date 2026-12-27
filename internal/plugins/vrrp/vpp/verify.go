// RFC: standards/rfc/short/rfc9568.md -- VRRPv3 IPv4/IPv6 requirements
// RFC: standards/rfc/short/rfc3768.md -- VRRPv2 refusal on VPP
//
// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP exact-or-reject verification
// Related: register.go -- registers Verify with vrrp.RegisterBackend

package vrrpvpp

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
)

const fixBackendKernelSuffix = " (or set interface backend kernel)"

// Verify enforces exact-or-reject rules for VRRP groups configured under
// `interface backend vpp`. It is pure and safe for concurrent use.
func Verify(specs []vrrp.GroupSpec) error {
	for i := range specs {
		if err := verifyGroup(specs[i]); err != nil {
			return err
		}
	}
	return nil
}

func verifyGroup(spec vrrp.GroupSpec) error {
	path := groupConfigPath(spec)

	// RFC 3768: VPP vrrp_plugin.so implements VRRPv3 (RFC 9568) only and has
	// no VRRPv2 mode.
	if spec.Version != vrrp.VersionV3 {
		return opererr.New(
			spec.Describe()+": VRRP version 2 is not supported on interface backend vpp",
			"VPP vrrp_plugin.so implements VRRPv3 (RFC 9568) only and cannot run a VRRPv2 virtual router",
			"set "+path+" version 3"+fixBackendKernelSuffix,
		)
	}

	// RFC 5798 Section 5.2.8 / RFC 9568 Section 5.2.8: VPP's vrrp_adv_csum
	// always computes the IPv4 pseudo-header checksum rather than RFC 9568's
	// message-only IPv4 checksum.
	if spec.Family == vrrp.FamilyIPv4 {
		if spec.Checksum != packet.ChecksumRFC5798Compatible {
			return opererr.New(
				spec.Describe()+": IPv4 VRRPv3 on interface backend vpp requires checksum rfc5798-compatible",
				"VPP vrrp_plugin.so computes the RFC 5798 IPv4 pseudo-header checksum rather than the RFC 9568 message-only checksum; running without checksum rfc5798-compatible would silently emit a different wire checksum",
				"set "+path+" checksum rfc5798-compatible"+fixBackendKernelSuffix,
			)
		}
	}

	// VPP vrrp.api exposes no preemption hold-down timer, so non-zero
	// preempt-delay-seconds cannot be honored faithfully.
	if spec.PreemptDelaySeconds > 0 {
		return opererr.New(
			spec.Describe()+": preempt-delay-seconds is not supported on interface backend vpp",
			"VPP vrrp_plugin.so has no preemption hold-down timer and cannot delay preemption",
			"delete "+path+" preempt-delay-seconds"+fixBackendKernelSuffix,
		)
	}

	return nil
}

func groupConfigPath(spec vrrp.GroupSpec) string {
	var tb textbuf.Buffer
	tb.Str("interface ")
	if spec.IfType != "" {
		tb.Str(spec.IfType).Byte(' ')
	}
	tb.Str(spec.Interface).
		Str(" unit ").Str(spec.Unit).
		Byte(' ').Str(spec.Family).
		Str(" vrrp group ").Str(spec.Name)
	return tb.String()
}
