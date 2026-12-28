// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions
// Related: unmatched.go -- installUnmatchedEntries, removeUnmatchedWithAction, omitsCatchAllForward
// Related: unmatched_xfrm_interface.go -- placeXFRMInterfaceEntries skipping on RequiresPolicyInterface
// Related: apply.go -- applyConfigLocked empty-config cleanup and retryPolicyInterface

package engine

import (
	"bytes"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-ipsec-spd-final-discard-vpp-ospf AC-1 and AC-2 -- on a
// policy-interface dataplane (VPP, CatchAllSupported() == nil,
// RequiresForwardPolicy() == false), verifyIPsecCommit accepts explicit
// `unmatched discard` and `unmatched bypass` while preserving
// refuseImplicitDiscard, and applyConfig installs IN and OUT catch-all entries
// for both IP families without SADirFwd.
// PREVENTS: VPP continuing to reject `unmatched discard` at commit or emitting
// unsupported SADirFwd catch-all policies.
func TestVPPUnmatchedDiscardAcceptedAtVerifyAndApplied(t *testing.T) {
	origResolve := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "192.0.2.1", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = origResolve })

	dp := &policyIfaceDP{requireIface: true}
	loadPolicyIfaceTestBackend(t, dp, "vpp-unmatched-verify")

	state := &ikeEngineState{
		table:        NewSATable(),
		peers:        map[string]*PeerSession{},
		installedSPD: map[string]ipsec.SPDPolicy{},
		log:          slogutil.DiscardLogger(),
	}
	staging := &ikeConfigStaging{apply: func(*ipsec.IPsecConfig) error { return nil }}

	sectionOf := func(unmatched string) []sdk.ConfigSection {
		leaf := ""
		if unmatched != "" {
			leaf = `,"unmatched":"` + unmatched + `"`
		}
		return []sdk.ConfigSection{{
			Root: configRootVPN,
			Data: `{"vpn":{"ipsec":{"interface":"wan0","application-override":"allow"` + leaf + `}}}`,
		}}
	}

	// Implicit discard when !discardInForce is still refused by refuseImplicitDiscard.
	if err := verifyIPsecCommit(state, staging, sectionOf("")); err == nil {
		t.Fatal("verifyIPsecCommit accepted implicit discard before discardInForce, want refusal")
	}

	// Explicit `unmatched discard` and `unmatched bypass` are both accepted.
	if err := verifyIPsecCommit(state, staging, sectionOf("discard")); err != nil {
		t.Fatalf("verifyIPsecCommit(unmatched discard) refused: %v", err)
	}
	if err := verifyIPsecCommit(state, staging, sectionOf("bypass")); err != nil {
		t.Fatalf("verifyIPsecCommit(unmatched bypass) refused: %v", err)
	}

	discardCfg := &ipsec.IPsecConfig{
		Interface:           "wan0",
		Unmatched:           dataplane.SPActionDiscard,
		ApplicationOverride: ipsec.ApplicationOverrideAllow,
		ESPGroups:           map[string]ipsec.ESPGroup{},
		IKEGroups:           map[string]ipsec.IKEGroup{},
		Peers:               map[string]ipsec.SiteToSitePeer{},
	}
	if err := state.applyConfig(discardCfg, applyReload); err != nil {
		t.Fatalf("applyConfig(unmatched discard): %v", err)
	}
	if !state.discardInForce.Load() {
		t.Error("discardInForce = false after applying unmatched discard, want true")
	}
	if state.unmatchedRefused != nil {
		t.Errorf("unmatchedRefused = %v, want nil", state.unmatchedRefused)
	}
	if len(dp.installed) != 4 {
		t.Fatalf("installed catch-all entries = %d, want 4 (IN+OUT x IPv4+IPv6, no SADirFwd)", len(dp.installed))
	}
	for i, sp := range dp.installed {
		if sp.Dir == dataplane.SADirFwd {
			t.Errorf("installed[%d] has SADirFwd, want IN/OUT only", i)
		}
		if sp.Action != dataplane.SPActionDiscard {
			t.Errorf("installed[%d] Action = %d, want SPActionDiscard", i, sp.Action)
		}
		if sp.Role != dataplane.PolicyRoleCatchAll {
			t.Errorf("installed[%d] Role = %v, want PolicyRoleCatchAll", i, sp.Role)
		}
		if sp.Priority != dataplane.PriorityUnmatched {
			t.Errorf("installed[%d] Priority = %d, want PriorityUnmatched", i, sp.Priority)
		}
	}

	// Once discard is in force, implicit discard commits cleanly too.
	if err := verifyIPsecCommit(state, staging, sectionOf("")); err != nil {
		t.Fatalf("verifyIPsecCommit(implicit discard while discardInForce) refused: %v", err)
	}

	// Switching to `unmatched bypass` installs 4 BYPASS entries without SADirFwd.
	dp.installed = nil
	bypassCfg := &ipsec.IPsecConfig{
		Interface:           "wan0",
		Unmatched:           dataplane.SPActionBypass,
		ApplicationOverride: ipsec.ApplicationOverrideAllow,
		ESPGroups:           map[string]ipsec.ESPGroup{},
		IKEGroups:           map[string]ipsec.IKEGroup{},
		Peers:               map[string]ipsec.SiteToSitePeer{},
	}
	if err := state.applyConfig(bypassCfg, applyReload); err != nil {
		t.Fatalf("applyConfig(unmatched bypass): %v", err)
	}
	if state.discardInForce.Load() {
		t.Error("discardInForce = true after switching to unmatched bypass, want false")
	}
	if len(dp.installed) != 4 {
		t.Fatalf("installed bypass catch-all entries = %d, want 4", len(dp.installed))
	}
	for i, sp := range dp.installed {
		if sp.Dir == dataplane.SADirFwd {
			t.Errorf("bypass installed[%d] has SADirFwd, want IN/OUT only", i)
		}
		if sp.Action != dataplane.SPActionBypass {
			t.Errorf("bypass installed[%d] Action = %d, want SPActionBypass", i, sp.Action)
		}
	}
}

// VALIDATES: spec-ipsec-spd-final-discard-vpp-ospf AC-1 and AC-6 -- on a
// policy-interface dataplane (VPP):
//   - final catch-all entries install before operator and Child SA entries
//   - placeXFRMInterfaceEntries skips XFRM if_id entries without warnNoInterfaceCatchAll
//   - reloading to ipsec.EmptyConfig skips catch-all install and tears down the
//     previously installed catch-all last (after operator/Child entries), leaving
//     zero orphan SPD entries and no bound interface
//   - starting with ipsec.EmptyConfig installs no catch-all
//   - retryPolicyInterface re-runs assertUnmatched BEFORE retryRefusedSPDPolicies
//     when a delayed WAN interface binds
//
// PREVENTS: VPP empty-config teardown leaving orphan catch-alls or failing on
// an unbound SPD, warning on skipped XFRM if_id interfaces, or late-WAN recovery
// installing operator entries ahead of the final catch-all.
func TestVPPFinalEntryInstalledFirstRemovedLastAndEmptyConfigCleanup(t *testing.T) {
	origResolve := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "192.0.2.1", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = origResolve })

	t.Run("installs first, skips XFRM if_id cleanly, removes last on empty config", func(t *testing.T) {
		resetSPDLeft(t)
		dp := &policyIfaceDP{requireIface: true}
		loadPolicyIfaceTestBackend(t, dp, "vpp-lifecycle")
		stub := stubXFRMInterfaceReads(t)
		stub.facts["vti0"] = xfrmInterfaceFacts{
			device:    "vti0",
			ifIndex:   7,
			ifID:      vti0IfID,
			addresses: []netip.Addr{mustAddr(t, "2001:db8::1")},
		}

		var logged bytes.Buffer
		state := &ikeEngineState{
			table:        NewSATable(),
			peers:        map[string]*PeerSession{},
			installedSPD: map[string]ipsec.SPDPolicy{},
			log:          slog.New(slog.NewTextHandler(&logged, nil)),
		}
		_, localNet, _ := net.ParseCIDR("192.0.2.0/24")
		_, remoteNet, _ := net.ParseCIDR("198.51.100.0/24")
		opPolicy := ipsec.SPDPolicy{
			Name:         "allow-mgmt",
			Action:       dataplane.SPActionBypass,
			Order:        100,
			Direction:    ipsec.SPDDirOut,
			LocalPrefix:  localNet,
			RemotePrefix: remoteNet,
		}
		cfg := &ipsec.IPsecConfig{
			Interface:           "wan0",
			Unmatched:           dataplane.SPActionDiscard,
			ApplicationOverride: ipsec.ApplicationOverrideAllow,
			ESPGroups:           map[string]ipsec.ESPGroup{},
			IKEGroups:           map[string]ipsec.IKEGroup{},
			Peers: map[string]ipsec.SiteToSitePeer{
				"vti-peer": {Name: "vti-peer", VTIBind: "vti0"},
			},
			Policies: map[string]ipsec.SPDPolicy{"allow-mgmt": opPolicy},
		}

		if err := state.applyConfig(cfg, applyReload); err != nil {
			t.Fatalf("applyConfig(reload): %v", err)
		}
		if strings.Contains(logged.String(), "keeps no SPD per XFRM interface") {
			t.Errorf("warnNoInterfaceCatchAll logged on RequiresPolicyInterface backend:\n%s", logged.String())
		}
		if len(state.interfaceCatchAllRefused) != 0 || len(state.interfaceExemptionRefused) != 0 {
			t.Errorf("XFRM interface refusals recorded on VPP: catchAll=%v exemption=%v",
				state.interfaceCatchAllRefused, state.interfaceExemptionRefused)
		}
		// 4 catch-all IN+OUT entries first, then 1 operator entry.
		if len(dp.installed) != 5 {
			t.Fatalf("installed count = %d (%+v), want 4 catch-all + 1 operator", len(dp.installed), dp.installed)
		}
		for i := range 4 {
			if dp.installed[i].Role != dataplane.PolicyRoleCatchAll || dp.installed[i].Action != dataplane.SPActionDiscard {
				t.Errorf("installed[%d] = %+v, want PolicyRoleCatchAll DISCARD first", i, dp.installed[i])
			}
			if dp.installed[i].Dir == dataplane.SADirFwd {
				t.Errorf("installed[%d] has SADirFwd", i)
			}
		}
		if dp.installed[4].Role != dataplane.PolicyRoleOperator {
			t.Errorf("installed[4] = %+v, want PolicyRoleOperator after catch-all", dp.installed[4])
		}

		// Add a live Child SA PROTECT pair so empty-config reload stops it too.
		_ = lifecyclePeer(t, state, dp)
		installedBeforeEmpty := len(dp.installed)

		// Delete `vpn ipsec` (empty config).
		if err := state.applyConfig(ipsec.EmptyConfig(), applyReload); err != nil {
			t.Fatalf("applyConfig(empty): %v", err)
		}
		if len(dp.installed) != installedBeforeEmpty {
			t.Errorf("empty-config reload installed %d extra entries, want 0", len(dp.installed)-installedBeforeEmpty)
		}
		if dp.bound != "" {
			t.Errorf("bound WAN interface after empty config = %q, want empty", dp.bound)
		}
		if len(dp.live) != 0 {
			t.Errorf("live SPD entries after empty config = %d (%+v), want 0", len(dp.live), dp.live)
		}
		if state.spdApplied {
			t.Error("spdApplied = true after empty-config cleanup, want false")
		}
		if state.discardInForce.Load() {
			t.Error("discardInForce = true after empty-config cleanup, want false")
		}
		// Removal order: operator + 2 Child PROTECT entries first (3), then 4 catch-all entries last.
		if len(dp.removed) != 7 {
			t.Fatalf("removed count = %d (%+v), want 7 (1 operator + 2 child + 4 catch-all)", len(dp.removed), dp.removed)
		}
		for i := range 3 {
			if dp.removed[i].Role == dataplane.PolicyRoleCatchAll {
				t.Errorf("removed[%d] removed catch-all before operator/child entries: %+v", i, dp.removed[i])
			}
		}
		for i := 3; i < 7; i++ {
			if dp.removed[i].Role != dataplane.PolicyRoleCatchAll {
				t.Errorf("removed[%d] = %+v, want PolicyRoleCatchAll removed last", i, dp.removed[i])
			}
			if dp.removed[i].Dir == dataplane.SADirFwd {
				t.Errorf("removed[%d] has SADirFwd", i)
			}
			if dp.removed[i].Action != dataplane.SPActionDiscard {
				t.Errorf("removed[%d] Action = %d, want SPActionDiscard", i, dp.removed[i].Action)
			}
		}

		removedAfterEmpty := len(dp.removed)
		state.shutdown(state.log)
		if len(dp.removed) != removedAfterEmpty {
			t.Errorf("shutdown removed %d extra entries after empty-config cleanup, want 0", len(dp.removed)-removedAfterEmpty)
		}
	})

	t.Run("startup with empty config installs no catch-all", func(t *testing.T) {
		dp := &policyIfaceDP{requireIface: true}
		loadPolicyIfaceTestBackend(t, dp, "vpp-empty-start")
		state := &ikeEngineState{
			table:        NewSATable(),
			peers:        map[string]*PeerSession{},
			installedSPD: map[string]ipsec.SPDPolicy{},
			log:          slogutil.DiscardLogger(),
		}
		if err := state.applyConfig(ipsec.EmptyConfig(), applyStartup); err != nil {
			t.Fatalf("applyConfig(empty startup): %v", err)
		}
		if len(dp.installed) != 0 || len(dp.removed) != 0 {
			t.Errorf("empty startup touched SPD: installed=%d removed=%d", len(dp.installed), len(dp.removed))
		}
		if state.spdApplied {
			t.Error("spdApplied = true after empty startup, want false")
		}
		if state.discardInForce.Load() {
			t.Error("discardInForce = true after empty startup, want false")
		}
	})

	t.Run("late WAN retry installs catch-all before retrying deferred SPD entries", func(t *testing.T) {
		var absent atomic.Bool
		absent.Store(true)
		dp := &policyIfaceDP{
			requireIface: true,
			setErr: func(name string) error {
				if absent.Load() {
					return opererr.Wrap(
						dataplane.ErrPolicyInterfaceUnresolvable,
						"vpp: cannot resolve IPsec WAN interface "+name,
						"without a resolved VPP sw_if_index Ze cannot bind its VPP SPD",
						"show interface",
					)
				}
				return nil
			},
		}
		loadPolicyIfaceTestBackend(t, dp, "vpp-late-wan")

		_, localNet, _ := net.ParseCIDR("192.0.2.0/24")
		_, remoteNet, _ := net.ParseCIDR("198.51.100.0/24")
		opPolicy := ipsec.SPDPolicy{
			Name:         "allow-mgmt",
			Action:       dataplane.SPActionBypass,
			Order:        100,
			Direction:    ipsec.SPDDirOut,
			LocalPrefix:  localNet,
			RemotePrefix: remoteNet,
		}
		state := &ikeEngineState{
			table:        NewSATable(),
			peers:        map[string]*PeerSession{},
			installedSPD: map[string]ipsec.SPDPolicy{},
			log:          slogutil.DiscardLogger(),
		}
		cfg := &ipsec.IPsecConfig{
			Interface:           "wan0",
			Unmatched:           dataplane.SPActionDiscard,
			ApplicationOverride: ipsec.ApplicationOverrideAllow,
			ESPGroups:           map[string]ipsec.ESPGroup{},
			IKEGroups:           map[string]ipsec.IKEGroup{},
			Peers:               map[string]ipsec.SiteToSitePeer{},
			Policies:            map[string]ipsec.SPDPolicy{"allow-mgmt": opPolicy},
		}

		if err := state.applyConfig(cfg, applyStartup); err != nil {
			t.Fatalf("applyConfig(startup): %v", err)
		}
		if state.discardInForce.Load() {
			t.Error("discardInForce = true while WAN unbound, want false")
		}
		if len(dp.installed) != 0 {
			t.Fatalf("installed while WAN unbound = %d, want 0", len(dp.installed))
		}
		if len(answerSPDInstall(state)) != 3 {
			t.Fatalf("doctor findings at startup = %+v, want 3", answerSPDInstall(state))
		}

		// Delayed WAN interface appears: retryPolicyInterface binds it, installs
		// the 4 catch-all DISCARD entries FIRST, and then retries allow-mgmt.
		absent.Store(false)
		state.followAddress()

		if len(dp.installed) != 5 {
			t.Fatalf("installed after late WAN bind = %d (%+v), want 4 catch-all + 1 operator", len(dp.installed), dp.installed)
		}
		for i := range 4 {
			if dp.installed[i].Role != dataplane.PolicyRoleCatchAll || dp.installed[i].Action != dataplane.SPActionDiscard {
				t.Errorf("installed[%d] = %+v, want PolicyRoleCatchAll DISCARD before operator entry", i, dp.installed[i])
			}
			if dp.installed[i].Dir == dataplane.SADirFwd {
				t.Errorf("installed[%d] has SADirFwd", i)
			}
		}
		if dp.installed[4].Role != dataplane.PolicyRoleOperator || dp.installed[4].Action != dataplane.SPActionBypass {
			t.Errorf("installed[4] = %+v, want operator entry after catch-all", dp.installed[4])
		}
		if !state.discardInForce.Load() {
			t.Error("discardInForce = false after late WAN recovery, want true")
		}
		if findings := answerSPDInstall(state); len(findings) != 0 {
			t.Errorf("doctor findings after late WAN recovery = %+v, want 0", findings)
		}
	})
}
