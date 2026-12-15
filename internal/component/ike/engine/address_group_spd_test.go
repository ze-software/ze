// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- flat XFRM pair projection for local SPD policies
// Related: spd_policy.go -- spdPolicyParams, spdEntryPolicies, reconcileSPDPolicies, installSPDPoliciesAtStart
// Related: spd_order.go -- spdOrderRefusals
// Related: icmp_overlap.go -- refuseICMPErrorBypass
// Related: spd_forward_bypass.go -- spdForwardBypassRefusals

package engine

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configorder"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// forwardRefusingSPDDP adds Linux-style forward-policy requirements onto refusingSPDDP
// so tests can exercise both non-forward and forward-policy SPD projections and
// spdForwardBypassRefusals.
type forwardRefusingSPDDP struct {
	refusingSPDDP
}

func (*forwardRefusingSPDDP) RequiresForwardPolicy() bool { return true }

// parseTestSPDConfig parses one vpn + policy section pair and fails the test on error.
func parseTestSPDConfig(t *testing.T, vpnBody, policyBody map[string]any) *ipsec.IPsecConfig {
	t.Helper()
	sections := []sdk.ConfigSection{
		marshalTestSection(t, configRootVPN, vpnBody),
		marshalTestSection(t, policy.RootName, policyBody),
	}
	cfg, err := parseVPNSections(sections)
	if err != nil {
		t.Fatalf("parseVPNSections: %v", err)
	}
	return cfg
}

// testSPDSection builds a vpn/ipsec JSON object containing one or more local SPD entries.
func testSPDSection(policies map[string]any) map[string]any {
	ipsecMap := map[string]any{
		"policy": policies,
	}
	if len(policies) > 1 {
		ipsecMap[configorder.OrderKey("policy")] = slices.Sorted(maps.Keys(policies))
	}
	return map[string]any{
		"vpn": map[string]any{
			"ipsec": ipsecMap,
		},
	}
}

// TestSPDReconcilePairSet verifies flat XFRM pair projection, the 256-pair SPD cap
// including invert-yes complements, full-selector+disposition deduplication, multi-pair
// conflict checks, and inert group transitions (none and empty complements).
//
// VALIDATES:
//  1. An 8x9 = 72 pair SPD policy installs all projected XFRM policies and keeps one
//     logical policy entry name.
//  2. A 16x16 = 256 pair SPD policy built from invert-yes /16 complements installs all
//     256 pairs, while 257 pairs are refused with ipsec.ErrSPDPolicy before materializing.
//  3. Physical deduplication collapses equal selector+disposition projections without
//     collapsing distinct dispositions or directions on the same prefix.
//  4. spdOrderRefusals, refuseICMPErrorBypass, and spdForwardBypassRefusals inspect
//     pairs beyond index 0 and skip inert policies.
//  5. Transitioning a group to none or an empty complement withdraws every old XFRM
//     projection cleanly; refilling the group reinstates them; deleting removes them.
//
// PREVENTS: projecting only pair 0 of a multi-pair SPD policy, leaving stale XFRM
// entries behind when a group becomes empty, missing conflicts on pair > 0, or
// overflowing the 256-pair SPD ceiling.
func TestSPDReconcilePairSet(t *testing.T) {
	t.Run("72 pairs and inert none plus empty complement lifecycle", func(t *testing.T) {
		resetSPDLeft(t)
		dp := &refusingSPDDP{}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)

		local8 := testPrefixRange(1, 8)
		remote9 := testPrefixRange(2, 9)
		vpnBody := testSPDSection(map[string]any{
			"drop-bulk": map[string]any{
				"action":    "discard",
				"direction": "both",
				"order":     100,
				"local":     map[string]any{"prefix": "@spd-local"},
				"remote":    map[string]any{"prefix": "@spd-remote"},
			},
		})
		policy72 := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"spd-local":  map[string]any{"cidr": local8},
					"spd-remote": map[string]any{"cidr": remote9},
				},
			},
		}

		cfg72 := parseTestSPDConfig(t, vpnBody, policy72)
		entry72 := cfg72.Policies["drop-bulk"]
		if got := len(entry72.EffectivePairs()); got != 72 {
			t.Fatalf("8x9 SPD policy has %d effective pairs, want 72", got)
		}
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), cfg72.Policies), applyStartup); err != nil {
			t.Fatalf("startup apply 72-pair SPD: %v", err)
		}
		// Non-forward dataplane projects 2 halves (OUT + IN) per pair = 144 policies.
		want72 := spdEntryPolicies(dp, entry72)
		if len(want72) != 144 {
			t.Fatalf("spdEntryPolicies(72 pairs, both) = %d, want 144", len(want72))
		}
		wantEntryHeld(t, dp, entry72)
		if got := len(state.installedSPD); got != 1 {
			t.Fatalf("installedSPD holds %d logical entries, want 1", got)
		}

		// Transition @spd-local to none: inert policy must withdraw all 144 old projections.
		policyNone := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"spd-local":  map[string]any{"cidr": []string{"none"}},
					"spd-remote": map[string]any{"cidr": remote9},
				},
			},
		}
		cfgNone := parseTestSPDConfig(t, vpnBody, policyNone)
		if !cfgNone.Policies["drop-bulk"].Inert {
			t.Fatal("SPD policy referencing none group is not marked Inert")
		}
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), cfgNone.Policies), applyReload); err != nil {
			t.Fatalf("reload to none group: %v", err)
		}
		for i := range want72 {
			if _, still := dp.live[keyOf(want72[i])]; still {
				t.Fatalf("projection %d (%s -> %s) stayed installed after group changed to none",
					i, want72[i].Src, want72[i].Dst)
			}
		}

		// Refilling @spd-local reinstates all 144 projections cleanly.
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), cfg72.Policies), applyReload); err != nil {
			t.Fatalf("reload refilling group: %v", err)
		}
		wantEntryHeld(t, dp, entry72)

		// Empty complement (invert yes over 0.0.0.0/0) also withdraws all projections.
		policyEmptyComp := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"spd-local": map[string]any{
						"cidr":   []string{"0.0.0.0/0"},
						"invert": "yes",
					},
					"spd-remote": map[string]any{"cidr": remote9},
				},
			},
		}
		cfgEmptyComp := parseTestSPDConfig(t, vpnBody, policyEmptyComp)
		if !cfgEmptyComp.Policies["drop-bulk"].Inert {
			t.Fatal("SPD policy with compatible empty complement is not marked Inert")
		}
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), cfgEmptyComp.Policies), applyReload); err != nil {
			t.Fatalf("reload to empty complement: %v", err)
		}
		for i := range want72 {
			if _, still := dp.live[keyOf(want72[i])]; still {
				t.Fatalf("projection %d stayed installed after empty complement", i)
			}
		}

		// Reinstall then delete the SPD policy completely.
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), cfg72.Policies), applyReload); err != nil {
			t.Fatalf("reload before delete: %v", err)
		}
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), map[string]ipsec.SPDPolicy{}), applyReload); err != nil {
			t.Fatalf("reload deleting SPD policy: %v", err)
		}
		for i := range want72 {
			if _, still := dp.live[keyOf(want72[i])]; still {
				t.Fatalf("projection %d stayed installed after policy deletion", i)
			}
		}
	})

	t.Run("256 pairs via invert yes accepted and 257 pairs refused", func(t *testing.T) {
		resetSPDLeft(t)
		dp := &refusingSPDDP{}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)

		// The IPv4 complement of a single /16 prefix produces exactly 16 disjoint prefixes,
		// so @inv-local x @inv-remote produces exactly 16 x 16 = 256 effective pairs.
		vpn256 := testSPDSection(map[string]any{
			"inv-256": map[string]any{
				"action":    "discard",
				"direction": "out",
				"order":     120,
				"local":     map[string]any{"prefix": "@inv-local"},
				"remote":    map[string]any{"prefix": "@inv-remote"},
			},
		})
		policy256 := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"inv-local": map[string]any{
						"cidr":   []string{"128.0.0.0/16"},
						"invert": "yes",
					},
					"inv-remote": map[string]any{
						"cidr":   []string{"192.168.0.0/16"},
						"invert": "yes",
					},
				},
			},
		}
		cfg256 := parseTestSPDConfig(t, vpn256, policy256)
		entry256 := cfg256.Policies["inv-256"]
		if got := len(entry256.EffectivePairs()); got != ipsec.MaxSPDPolicyPairs {
			t.Fatalf("16x16 invert-yes SPD policy has %d pairs, want %d", got, ipsec.MaxSPDPolicyPairs)
		}
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), cfg256.Policies), applyStartup); err != nil {
			t.Fatalf("startup apply 256-pair invert-yes SPD: %v", err)
		}
		wantEntryHeld(t, dp, entry256)

		// 257 pairs (1 x 257) must be refused before materializing.
		vpn257 := testSPDSection(map[string]any{
			"too-many": map[string]any{
				"action":    "discard",
				"direction": "out",
				"order":     120,
				"local":     map[string]any{"prefix": "10.1.0.0/24"},
				"remote":    map[string]any{"prefix": "@g257"},
			},
		})
		policy257 := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"g257": map[string]any{"cidr": testPrefixRange(10, ipsec.MaxSPDPolicyPairs+1)},
				},
			},
		}
		err := validateIPsecSections([]sdk.ConfigSection{
			marshalTestSection(t, configRootVPN, vpn257),
			marshalTestSection(t, policy.RootName, policy257),
		})
		if !errors.Is(err, ipsec.ErrSPDPolicy) {
			t.Fatalf("257-pair SPD policy: err = %v, want ipsec.ErrSPDPolicy", err)
		}
	})

	t.Run("full selector and disposition deduplication", func(t *testing.T) {
		p := ipsec.SPDPolicy{
			Name:       "dedup",
			Action:     dataplane.SPActionBypass,
			Direction:  ipsec.SPDDirBoth,
			Order:      100,
			LocalPort:  ipsec.AnyPort(),
			RemotePort: ipsec.AnyPort(),
			Pairs: []ipsec.SPDPrefixPair{
				{LocalPrefix: mustNet(t, "10.1.0.0/24"), RemotePrefix: mustNet(t, "10.1.0.0/24")},
				{LocalPrefix: mustNet(t, "10.1.0.0/24"), RemotePrefix: mustNet(t, "10.1.0.0/24")},
			},
		}
		got := spdPolicyParams(p)
		// Two identical pairs collapse to 1 OUT + 1 IN (different directions are preserved).
		if len(got) != 2 {
			t.Fatalf("spdPolicyParams(duplicate pair, both) = %d entries, want 2 (OUT + IN)", len(got))
		}
		if got[0].Dir == got[1].Dir {
			t.Fatalf("directions collapsed: both entries have dir %d", got[0].Dir)
		}
	})

	t.Run("multi-pair overlap ICMP and forward-bypass checks", func(t *testing.T) {
		peer := testPeer()
		peer.Name = "p1"
		peer.SkipICMPErrorCheck = false
		peer.PolicyPriority = 100
		peer.TrafficSelectors = []ipsec.TrafficSelectorPolicy{
			comboPolicy(t, "1", "10.1.1.0/24", "10.2.1.0/24"),
		}

		// Pair 0 is disjoint from peer; pair 1 collides with peer's selector.
		multiPair := ipsec.SPDPolicy{
			Name:       "multi-overlap",
			Action:     dataplane.SPActionBypass,
			Direction:  ipsec.SPDDirBoth,
			Order:      100,
			LocalPort:  ipsec.AnyPort(),
			RemotePort: ipsec.AnyPort(),
			Pairs: []ipsec.SPDPrefixPair{
				{LocalPrefix: mustNet(t, "10.9.0.0/24"), RemotePrefix: mustNet(t, "10.9.1.0/24")},
				{LocalPrefix: mustNet(t, "10.1.1.0/24"), RemotePrefix: mustNet(t, "10.2.1.0/24")},
			},
		}
		cfg := &ipsec.IPsecConfig{
			Peers:    map[string]ipsec.SiteToSitePeer{"p1": peer},
			Policies: map[string]ipsec.SPDPolicy{"multi-overlap": multiPair},
		}
		if refusals := spdOrderRefusals(cfg); len(refusals) == 0 {
			t.Fatal("spdOrderRefusals missed a peer selector collision on pair index 1")
		}
		if err := refuseICMPErrorBypass(cfg); err == nil {
			t.Fatal("refuseICMPErrorBypass missed an overlap on pair index 1")
		}

		// Forward bypass check: pair 0 is a held host address, pair 1 is a non-held subnet.
		prevHeld := heldAddressesFn
		heldAddressesFn = func() (map[netip.Addr]bool, error) {
			return map[netip.Addr]bool{netip.MustParseAddr("192.0.2.1"): true}, nil
		}
		t.Cleanup(func() { heldAddressesFn = prevHeld })

		portBypass := ipsec.SPDPolicy{
			Name:       "port-bypass",
			Action:     dataplane.SPActionBypass,
			Direction:  ipsec.SPDDirBoth,
			Order:      100,
			Protocol:   6,
			LocalPort:  ipsec.PortSelector{Form: ipsec.PortSingle, Port: 443},
			RemotePort: ipsec.AnyPort(),
			Pairs: []ipsec.SPDPrefixPair{
				{LocalPrefix: mustNet(t, "192.0.2.1/32"), RemotePrefix: mustNet(t, "10.2.0.0/24")},
				{LocalPrefix: mustNet(t, "10.9.0.0/24"), RemotePrefix: mustNet(t, "10.2.0.0/24")},
			},
		}
		inertPortBypass := portBypass
		inertPortBypass.Name = "inert-port-bypass"
		inertPortBypass.Inert = true
		inertPortBypass.Pairs = nil

		fdp := &forwardRefusingSPDDP{}
		refusals := spdForwardBypassRefusals(fdp, map[string]ipsec.SPDPolicy{
			"port-bypass":       portBypass,
			"inert-port-bypass": inertPortBypass,
		})
		if len(refusals) != 1 {
			t.Fatalf("spdForwardBypassRefusals = %d refusals, want 1 (only active multi-pair entry)", len(refusals))
		}
		if !strings.Contains(refusals[0].Error(), "port-bypass") {
			t.Errorf("forward bypass refusal %q does not name port-bypass", refusals[0])
		}
	})
}

// TestSPDGroupPartialInstall verifies startup behavior when a multi-pair SPD policy
// fails mid-expansion in the dataplane.
//
// VALIDATES: a dataplane refusal on the 3rd projected policy of a multi-pair SPD entry
// at startup undoes the first 2 already-written policies of that entry, leaves unrelated
// entries intact, and reports the refusal under codeDoctorIPsecSPDInstallRefused.
// PREVENTS: half-installed multi-pair group policies lingering in XFRM after a startup
// install failure, or silent failure without doctor visibility.
func TestSPDGroupPartialInstall(t *testing.T) {
	resetSPDLeft(t)
	dp := &refusingSPDDP{}
	loadFailClosedBackend(t, dp)
	state := applyTestState(t)

	keep := failClosedBypassEntry(t, "keep", "203.0.113.0/24")
	multi := ipsec.SPDPolicy{
		Name:       "multi",
		Action:     dataplane.SPActionDiscard,
		Direction:  ipsec.SPDDirBoth,
		Order:      100,
		LocalPort:  ipsec.AnyPort(),
		RemotePort: ipsec.AnyPort(),
		Pairs: []ipsec.SPDPrefixPair{
			{LocalPrefix: mustNet(t, "10.1.0.0/24"), RemotePrefix: mustNet(t, "10.2.0.0/24")},
			{LocalPrefix: mustNet(t, "10.1.1.0/24"), RemotePrefix: mustNet(t, "10.2.1.0/24")},
		},
	}
	multiPolicies := spdEntryPolicies(dp, multi)
	if len(multiPolicies) != 4 {
		t.Fatalf("multi entry projected %d policies, want 4", len(multiPolicies))
	}
	failKey := keyOf(multiPolicies[2])
	dp.refuse = func(p dataplane.SPParams) error {
		if keyOf(p) == failKey {
			return errSPDRefusedByTest
		}
		return nil
	}

	cfg := withPolicies(lifecycleConfig(t), map[string]ipsec.SPDPolicy{
		"keep":  keep,
		"multi": multi,
	})
	if err := state.applyConfig(cfg, applyStartup); err != nil {
		t.Fatalf("startup apply was refused instead of recording doctor finding: %v", err)
	}

	// Unrelated entry stays installed.
	wantEntryHeld(t, dp, keep)

	// Zero projected policies of "multi" remain in the dataplane after partial-install undo.
	for i := range multiPolicies {
		if _, held := dp.live[keyOf(multiPolicies[i])]; held {
			t.Fatalf("multi projection %d (%s -> %s) was not undone after partial install failure",
				i, multiPolicies[i].Src, multiPolicies[i].Dst)
		}
	}

	findings := answerSPDInstall(state)
	if len(findings) != 1 {
		t.Fatalf("answerSPDInstall returned %d findings, want 1: %+v", len(findings), findings)
	}
	if findings[0].Code != codeDoctorIPsecSPDInstallRefused {
		t.Errorf("finding code = %q, want %q", findings[0].Code, codeDoctorIPsecSPDInstallRefused)
	}
	if !strings.Contains(findings[0].Message, "multi") {
		t.Errorf("finding message %q does not name entry multi", findings[0].Message)
	}
}

// TestSPDGroupUndo verifies reload partial-install rollback and divergence reporting
// when undo itself cannot remove an already-written projection of a multi-pair entry.
//
// VALIDATES:
//  1. On a reload where a multi-pair group edit fails mid-expansion and undo succeeds,
//     the commit fails, all partial new writes are removed, all previous projections stay
//     installed, and doctor reports zero divergences.
//  2. When undo also fails to remove a newly written projection, the commit fails and
//     answerSPDInstall retains a divergence finding under codeDoctorIPsecSPDUndoIncomplete.
//
// PREVENTS: reload failures leaving half of a group update in XFRM, or dropping
// undo-failure diagnostics when rollback cannot clean up the dataplane.
func TestSPDGroupUndo(t *testing.T) {
	makeEntry := func(cidrs ...string) ipsec.SPDPolicy {
		pairs := make([]ipsec.SPDPrefixPair, len(cidrs))
		for i, c := range cidrs {
			pairs[i] = ipsec.SPDPrefixPair{
				LocalPrefix:  mustNet(t, c),
				RemotePrefix: mustNet(t, "10.20.0.0/24"),
			}
		}
		return ipsec.SPDPolicy{
			Name:       "grp-drop",
			Action:     dataplane.SPActionDiscard,
			Direction:  ipsec.SPDDirBoth,
			Order:      100,
			LocalPort:  ipsec.AnyPort(),
			RemotePort: ipsec.AnyPort(),
			Pairs:      pairs,
		}
	}

	t.Run("clean undo restores previous multi-pair entry", func(t *testing.T) {
		resetSPDLeft(t)
		dp := &refusingSPDDP{}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)

		oldEntry := makeEntry("10.1.0.0/24", "10.1.1.0/24")
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), map[string]ipsec.SPDPolicy{"grp-drop": oldEntry}), applyStartup); err != nil {
			t.Fatalf("startup: %v", err)
		}
		wantEntryHeld(t, dp, oldEntry)

		newEntry := makeEntry("10.5.0.0/24", "10.5.1.0/24", "10.5.2.0/24")
		newPolicies := spdEntryPolicies(dp, newEntry)
		failKey := keyOf(newPolicies[4])
		dp.refuse = func(p dataplane.SPParams) error {
			if keyOf(p) == failKey {
				return errSPDRefusedByTest
			}
			return nil
		}

		err := state.applyConfig(withPolicies(lifecycleConfig(t), map[string]ipsec.SPDPolicy{"grp-drop": newEntry}), applyReload)
		if err == nil {
			t.Fatal("reload succeeded despite partial-install failure on 5th projection")
		}
		if !strings.Contains(err.Error(), "grp-drop") {
			t.Errorf("reload refusal %q does not name grp-drop", err)
		}
		wantEntryHeld(t, dp, oldEntry)
		for i := range newPolicies {
			if _, held := dp.live[keyOf(newPolicies[i])]; held {
				t.Fatalf("partial new projection %d remained after undo", i)
			}
		}
		if findings := answerSPDInstall(state); len(findings) != 0 {
			t.Fatalf("clean undo left doctor findings: %+v", findings)
		}
	})

	t.Run("failed undo retains divergence finding in doctor", func(t *testing.T) {
		resetSPDLeft(t)
		dp := &refusingSPDDP{}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)

		oldEntry := makeEntry("10.1.0.0/24", "10.1.1.0/24")
		if err := state.applyConfig(withPolicies(lifecycleConfig(t), map[string]ipsec.SPDPolicy{"grp-drop": oldEntry}), applyStartup); err != nil {
			t.Fatalf("startup: %v", err)
		}

		newEntry := makeEntry("10.6.0.0/24", "10.6.1.0/24")
		newPolicies := spdEntryPolicies(dp, newEntry)
		stuckKey := keyOf(newPolicies[0])
		failKey := keyOf(newPolicies[2])
		dp.refuse = func(p dataplane.SPParams) error {
			if keyOf(p) == failKey {
				return errSPDRefusedByTest
			}
			return nil
		}
		dp.removeErr = map[spKey]error{stuckKey: errSPDRemoveRefusedByTest}

		err := state.applyConfig(withPolicies(lifecycleConfig(t), map[string]ipsec.SPDPolicy{"grp-drop": newEntry}), applyReload)
		if err == nil {
			t.Fatal("reload succeeded despite partial-install and undo failure")
		}
		wantOneDivergence(t, answerSPDInstall(state), "10.6.0.0/24", errSPDRemoveRefusedByTest)
	})
}
