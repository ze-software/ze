// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions and their commit refusals
// Related: register.go -- runEngine, which registers verifyIPsecCommit as the plugin's OnConfigVerify callback
// Related: config.go -- validateIPsecSections and parseVPNSections, the first two steps
// Related: spd_forward_bypass.go -- verifyForwardBypass, the RFC 4301 Section 7.4 refusal

package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// verifyIPsecCommit is the plugin's OnConfigVerify callback (runEngine registers it):
// it refuses a candidate the target dataplane or the running state cannot carry, and
// stages the one it accepts for the apply that follows. state is the engine's running
// state, read for the loaded backend name and the discard catch-all now in force.
func verifyIPsecCommit(state *ikeEngineState, staging *ikeConfigStaging, sections []sdk.ConfigSection) error {
	if err := validateIPsecSections(sections); err != nil {
		if _, ok := errors.AsType[*opererr.Error](err); ok {
			return err
		}
		return fmt.Errorf("ike config: %w", err)
	}
	cfg, err := parseVPNSections(sections)
	if err != nil {
		return fmt.Errorf("ike config: %w", err)
	}
	loaded := state.loadedBackendName()
	wantName := reloadTargetBackend(cfg, loaded)
	switchingBackend := loaded != "" && wantName != loaded
	if switchingBackend {
		// On a cross-backend reload switch the live dataplane still belongs to
		// the previous backend, so judge the candidate against the target
		// backend's static capabilities instead of the old backend's live probes.
		if err := verifyStaticBackendCapabilities(wantName, cfg); err != nil {
			return err
		}
	} else {
		dp, dpName := dataplane.GetNamed()
		// A dataplane that binds its SPD to a single WAN interface (instead of holding a
		// node-wide SPD) requires `vpn ipsec interface` to be set before commit; a leaf
		// naming a late WAN that does not exist on the host yet is accepted here.
		if err := verifyPolicyInterface(dp, dpName, cfg); err != nil {
			return err
		}
		// A discard catch-all the loaded dataplane cannot hold is refused here, at
		// commit, rather than failing the apply (verifyUnmatchedEnforceable, unmatched.go).
		if err := verifyUnmatchedEnforceable(dp, cfg.Unmatched); err != nil {
			return fmt.Errorf("ike config: %w", err)
		}
		// A df-bit, dscp-map or icmp-error-check the loaded dataplane cannot apply is
		// refused here too, at commit, rather than at install once IKE has negotiated
		// the Child SA (verifyPeerSAOptions, sa_options.go). Its refusal is already an
		// operator error naming the peer and the fix, so it passes through unwrapped.
		if err := verifyPeerSAOptions(dp, dpName, cfg); err != nil {
			return err
		}
		// RFC 4301 Section 4.4.2.1: volume lifetimes (life-bytes, life-packets) depend on
		// per-SA counter readback from the loaded dataplane. A backend that cannot report
		// SA counters (such as VPP) is refused here at commit rather than silently leaving
		// volume limits unenforced. Its refusal is already an operator error naming the
		// esp-group, backend, and fix, so it passes through unwrapped.
		if err := verifyVolumeLifetimes(dp, dpName, cfg); err != nil {
			return err
		}
		// RFC 4301 Section 7.4: a bypass with a port that forwarded traffic can match is
		// refused at commit on a dataplane with a forward lookup that runs before
		// reassembly, because no such bypass reaches that lookup there; on Ze's kernel,
		// which gathers fragments first, it is projected and accepted
		// (verifyForwardBypass, spd_forward_bypass.go). Its refusal is
		// an operator error naming the entry and the fix, so it passes through unwrapped.
		if err := verifyForwardBypass(dp, cfg); err != nil {
			return err
		}
	}
	// RFC 4301 Section 4.4.1: a commit that turns the default discard catch-all on
	// without the operator writing it is refused (refuseImplicitDiscard, unmatched.go).
	if err := refuseImplicitDiscard(cfg, state.discardInForce.Load()); err != nil {
		return fmt.Errorf("ike config: %w", err)
	}
	// AC-12 of spec-ipsec-spd-selection: an IKE local address that is a tunnel
	// address would be steered into its own tunnel by the source guard
	// (refuseTunnelAddressAsIKEEndpoint, source_guard.go).
	if err := refuseTunnelAddressAsIKEEndpoint(cfg); err != nil {
		return fmt.Errorf("ike config: %w", err)
	}
	staging.stage(cfg)
	return nil
}

// verifyStaticBackendCapabilities enforces a target backend's registered static
// dataplane capabilities (dataplane.BackendCapabilitiesFor) without requiring a
// live backend instance. It runs during offline validation (`ze config validate`,
// where no dataplane is loaded) and during cross-backend reload switches (where
// the currently loaded dataplane is not the candidate's target backend).
//
// Backends that declare no static capabilities (such as Linux kernel XFRM, whose
// offline validation keeps test/parse/ipsec-dscp-map.ci intact while online
// commits enforce live kernel capabilities) pass cleanly here.
func verifyStaticBackendCapabilities(wantName string, cfg *ipsec.IPsecConfig) error {
	caps, ok := dataplane.BackendCapabilitiesFor(wantName)
	// refuse-by-default: guards validateIPsecSections -- a backend with no registered static BackendCapabilities (such as Linux kernel XFRM) has no static refusal to raise offline; online commits still enforce live backend checks
	if !ok {
		return nil
	}
	if caps.PolicyInterfaceRequired {
		if err := verifyPolicyInterfaceNamed(wantName, cfg); err != nil {
			return err
		}
	}
	if caps.CatchAllUnavailable {
		if cfg.Unmatched == dataplane.SPActionDiscard {
			return opererr.Wrap(
				dataplane.ErrNoNodeWideSPD,
				"ipsec: `unmatched discard` (written, or the default when the leaf is unset) cannot be enforced by the "+
					strconv.Quote(wantName)+" dataplane backend",
				"the "+strconv.Quote(wantName)+" dataplane has no node-wide SPD and cannot install a catch-all discard entry bound to no interface",
				"set vpn ipsec unmatched bypass",
			)
		}
	}
	if caps.SACountersUnavailable {
		if err := verifyVolumeLifetimesStatic(wantName, cfg); err != nil {
			return err
		}
	}
	if caps.SAOptionsCheck != nil {
		if err := verifyPeerSAOptionsStatic(wantName, caps.SAOptionsCheck, cfg); err != nil {
			return err
		}
	}
	return nil
}

// verifyPolicyInterface refuses a commit that leaves `vpn ipsec interface` unset
// when the loaded dataplane requires a WAN policy interface to bind its SPD
// (dataplane.Dataplane.RequiresPolicyInterface). A leaf naming an interface the
// host does not carry yet is accepted here so a late WAN can bind when it appears.
func verifyPolicyInterface(dp dataplane.Dataplane, dpName string, cfg *ipsec.IPsecConfig) error {
	// refuse-by-default: guards applyPolicyInterface -- with no dataplane loaded
	// here there is no live backend to query; offline validation checks the
	// registered backend metadata in validateIPsecSections.
	if dp == nil {
		return nil
	}
	if !dp.RequiresPolicyInterface() {
		return nil
	}
	return verifyPolicyInterfaceNamed(dpName, cfg)
}

// verifyPolicyInterfaceNamed builds the operator refusal when the named backend
// requires `vpn ipsec interface` and cfg configures an active IPsec block without
// setting the leaf. Deleting `vpn ipsec` completely (ipsec.EmptyConfig) is allowed.
func verifyPolicyInterfaceNamed(dpName string, cfg *ipsec.IPsecConfig) error {
	if isEmptyIPsecConfig(cfg) {
		return nil
	}
	if cfg.Interface != "" {
		return nil
	}
	return opererr.New(
		"ipsec: the "+strconv.Quote(dpName)+" dataplane backend requires `vpn ipsec interface` to be set",
		"the "+strconv.Quote(dpName)+" dataplane has no node-wide SPD and binds its security policy database to the WAN interface named by `vpn ipsec interface`",
		"set vpn ipsec interface <name>",
	)
}

// isEmptyIPsecConfig reports whether cfg is the empty configuration produced when
// no `vpn ipsec` block exists (ipsec.EmptyConfig).
func isEmptyIPsecConfig(cfg *ipsec.IPsecConfig) bool {
	if cfg == nil {
		return true
	}
	if cfg.Backend != "" {
		return false
	}
	if cfg.Interface != "" {
		return false
	}
	if len(cfg.Peers) > 0 {
		return false
	}
	if len(cfg.Policies) > 0 {
		return false
	}
	if len(cfg.IKEGroups) > 0 {
		return false
	}
	if len(cfg.ESPGroups) > 0 {
		return false
	}
	if cfg.RemoteAccess != nil {
		return false
	}
	if cfg.CookieThreshold != 0 {
		return false
	}
	if cfg.Unmatched != dataplane.SPActionBypass {
		return false
	}
	if cfg.UnmatchedByDefault {
		return false
	}
	return cfg.ApplicationOverride == ipsec.ApplicationOverrideAllow
}

// verifyVolumeLifetimes refuses any esp-group that configures non-zero life-bytes or
// life-packets when the loaded dataplane backend does not declare SA counter support
// through dataplane.SACounterChecker (for example, VPP).
//
// RFC 4301 Section 4.4.2.1: "A compliant implementation MUST support both types of
// lifetimes, and MUST support a simultaneous use of both."
//
// A backend that does not implement dataplane.SACounterChecker has declared nothing, so
// non-zero volume lifetimes fail closed on it. dpName is the loaded backend name from
// dataplane.GetNamed.
func verifyVolumeLifetimes(dp dataplane.Dataplane, dpName string, cfg *ipsec.IPsecConfig) error {
	// refuse-by-default: guards installChildTolerant -- with no dataplane loaded every
	// Child SA is kept without ESP and reported so, and there is no backend to judge.
	if dp == nil {
		return nil
	}
	checker, declares := dp.(dataplane.SACounterChecker)
	for _, name := range slices.Sorted(maps.Keys(cfg.ESPGroups)) {
		g := cfg.ESPGroups[name]
		if !espGroupHasVolumeLimits(g) {
			continue
		}
		fix := volumeLifetimeFixCommand(name, g)
		if declares {
			if err := checker.SACountersSupported(); err != nil {
				return volumeLifetimeUnsupportedError(err, name, dpName, g)
			}
			continue
		}
		return opererr.New(
			"ipsec esp-group "+strconv.Quote(name)+": the "+strconv.Quote(dpName)+
				" dataplane backend does not declare SA counter support for volume lifetimes",
			"a backend that cannot report per-SA byte or packet counters would silently leave volume limits unenforced",
			fix)
	}
	return nil
}

// verifyVolumeLifetimesStatic refuses any esp-group that configures non-zero
// life-bytes or life-packets when the target backend declares
// SACountersUnavailable in dataplane.BackendCapabilities.
func verifyVolumeLifetimesStatic(dpName string, cfg *ipsec.IPsecConfig) error {
	for _, name := range slices.Sorted(maps.Keys(cfg.ESPGroups)) {
		g := cfg.ESPGroups[name]
		if !espGroupHasVolumeLimits(g) {
			continue
		}
		return volumeLifetimeUnsupportedError(dataplane.ErrNotSupported, name, dpName, g)
	}
	return nil
}

func volumeLifetimeUnsupportedError(err error, groupName, dpName string, g ipsec.ESPGroup) error {
	return opererr.Wrap(err,
		"ipsec esp-group "+strconv.Quote(groupName)+": the "+strconv.Quote(dpName)+
			" dataplane backend does not support volume lifetimes (life-bytes / life-packets)",
		"the backend does not expose per-SA byte or packet counters, so volume-based rekey and expiry would never fire",
		volumeLifetimeFixCommand(groupName, g))
}

// espGroupHasVolumeLimits reports whether g configures a byte or packet volume ceiling.
func espGroupHasVolumeLimits(g ipsec.ESPGroup) bool {
	if g.LifeBytes > 0 {
		return true
	}
	return g.LifePackets > 0
}

// volumeLifetimeFixCommand returns the delete command that removes the unsupported
// volume lifetime leaf (or leaves) from esp-group groupName.
func volumeLifetimeFixCommand(groupName string, g ipsec.ESPGroup) string {
	switch {
	case g.LifeBytes > 0 && g.LifePackets > 0:
		return "delete vpn ipsec esp-group " + groupName + " life-bytes; delete vpn ipsec esp-group " + groupName + " life-packets"
	case g.LifeBytes > 0:
		return "delete vpn ipsec esp-group " + groupName + " life-bytes"
	default:
		return "delete vpn ipsec esp-group " + groupName + " life-packets"
	}
}
