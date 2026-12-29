// VALIDATES: spec-ipsec-vpp-policy-interface AC-3 and AC-7 engine wiring:
//   - verifyIPsecCommit refuses a `vpn ipsec` config with no `vpn ipsec interface`
//     when the loaded dataplane requires a WAN policy interface (naming the fix
//     `set vpn ipsec interface <name>`), accepts a leaf naming a late WAN that
//     does not exist yet, and accepts an unset leaf on XFRM/node-wide backends
//   - applyConfig refuses a reload when SetPolicyInterface fails, while at
//     startup it logs at Error, keeps ze starting, and records the finding in
//     ipsec-spd-install with the matching doctor code
//   - followAddress retries SetPolicyInterface on interface events and clears
//     the doctor finding once the interface resolves and binds
// PREVENTS: a VPP deployment committing with no WAN interface and silently
// dropping every SPD entry, or startup failing when the WAN appears after ze.

package engine

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// rkyDP is declared in rfc7296_rekey_test.go (an RFC-tagged test file);
// implementing the new Dataplane policy-interface no-op methods here keeps
// rfc7296_rekey_test.go byte-identical.
func (d *rkyDP) RequiresPolicyInterface() bool   { return false }
func (d *rkyDP) SetPolicyInterface(string) error { return nil }

// policyIfaceDP is a mock Dataplane that declares RequiresPolicyInterface()
// (modeling a per-interface-SPD backend such as VPP without importing VPP).
type policyIfaceDP struct {
	bypassDP
	requireIface bool
	requireFwd   bool
	bound        string
	boundNames   []string
	setErr       func(name string) error
	installErr   func(p dataplane.SPParams) error
	sas          []dataplane.SAParams
}

func (d *policyIfaceDP) RequiresForwardPolicy() bool   { return d.requireFwd }
func (d *policyIfaceDP) RequiresPolicyInterface() bool { return d.requireIface }

func (d *policyIfaceDP) SetPolicyInterface(name string) error {
	d.boundNames = append(d.boundNames, name)
	if d.setErr != nil {
		if err := d.setErr(name); err != nil {
			return err
		}
	}
	d.bound = name
	return nil
}

func (d *policyIfaceDP) InstallSA(p dataplane.SAParams) error {
	d.sas = append(d.sas, p)
	return nil
}

func (d *policyIfaceDP) InstallPolicy(p dataplane.SPParams) error {
	if d.requireIface && p.IfIndex != 0 {
		return fmt.Errorf("%w: non-zero kernel ifindex %d refused", dataplane.ErrNotSupported, p.IfIndex)
	}
	if d.installErr != nil {
		if err := d.installErr(p); err != nil {
			return err
		}
	}
	if d.requireIface && d.bound == "" {
		return opererr.Wrap(
			dataplane.ErrPolicyInterfaceUnresolvable,
			"vpp: IPsec WAN policy interface is not configured (vpn ipsec interface is unset)",
			"VPP has no node-wide SPD; set vpn ipsec interface before installing policies",
			"set vpn ipsec interface <name>",
		)
	}
	return d.bypassDP.InstallPolicy(p)
}

func (d *policyIfaceDP) CatchAllSupported() error {
	if d.requireIface {
		return nil
	}
	return dataplane.ErrNoNodeWideSPD
}

func (d *policyIfaceDP) GathersForwardFragments() (bool, error) { return false, nil }

var policyIfaceTestBackendSeq atomic.Uint64

func loadPolicyIfaceTestBackend(t *testing.T, dp dataplane.Dataplane, label string) {
	t.Helper()
	name := label + "-" + string(rune('a'+policyIfaceTestBackendSeq.Add(1)%26)) + "-" + t.Name()
	if err := dataplane.Register(name, func() (dataplane.Dataplane, error) { return dp, nil }); err != nil {
		t.Fatalf("dataplane.Register(%q): %v", name, err)
	}
	if err := dataplane.Load(name); err != nil {
		t.Fatalf("dataplane.Load(%q): %v", name, err)
	}
	t.Cleanup(func() { _ = dataplane.CloseBackend() })
}

func TestVPPWithoutIPsecInterfaceRefusedAtCommit(t *testing.T) {
	noIfaceSection := []sdk.ConfigSection{{
		Root: configRootVPN,
		Data: `{"vpn":{"ipsec":{"unmatched":"bypass","policy":{"drop-test":{"action":"discard","order":100,"direction":"both","local":{"prefix":"192.0.2.0/24"},"remote":{"prefix":"198.51.100.0/24"}}}}}}`,
	}}
	withIfaceSection := []sdk.ConfigSection{{
		Root: configRootVPN,
		Data: `{"vpn":{"ipsec":{"interface":"wan-late","unmatched":"bypass","policy":{"drop-test":{"action":"discard","order":100,"direction":"both","local":{"prefix":"192.0.2.0/24"},"remote":{"prefix":"198.51.100.0/24"}}}}}}`,
	}}
	emptyVPNSection := []sdk.ConfigSection{{
		Root: configRootVPN,
		Data: `{}`,
	}}

	t.Run("policy-interface backend refuses commit with no vpn ipsec interface", func(t *testing.T) {
		dp := &policyIfaceDP{requireIface: true}
		loadPolicyIfaceTestBackend(t, dp, "vpp-like")
		state := &ikeEngineState{log: slogutil.DiscardLogger()}
		staging := &ikeConfigStaging{apply: func(*ipsec.IPsecConfig) error { return nil }}

		err := verifyIPsecCommit(state, staging, noIfaceSection)
		if err == nil {
			t.Fatal("verifyIPsecCommit succeeded without vpn ipsec interface, want refusal")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("refusal %T is not *opererr.Error: %v", err, err)
		}
		if !strings.Contains(opErr.Error(), "vpn ipsec interface") {
			t.Errorf("refusal %q does not name vpn ipsec interface", opErr.Error())
		}
		if opErr.Fix() != "set vpn ipsec interface <name>" {
			t.Errorf("fix = %q, want %q", opErr.Fix(), "set vpn ipsec interface <name>")
		}

		// A leaf naming a late WAN that does not exist on the host yet IS accepted.
		if err := verifyIPsecCommit(state, staging, withIfaceSection); err != nil {
			t.Fatalf("verifyIPsecCommit with late interface wan-late failed: %v", err)
		}

		// Removing vpn ipsec completely is still accepted.
		if err := verifyIPsecCommit(state, staging, emptyVPNSection); err != nil {
			t.Fatalf("verifyIPsecCommit deleting vpn ipsec failed: %v", err)
		}
	})

	t.Run("node-wide XFRM-like backend accepts commit with no vpn ipsec interface", func(t *testing.T) {
		dp := &policyIfaceDP{requireIface: false}
		loadPolicyIfaceTestBackend(t, dp, "xfrm-like")
		state := &ikeEngineState{log: slogutil.DiscardLogger()}
		staging := &ikeConfigStaging{apply: func(*ipsec.IPsecConfig) error { return nil }}

		if err := verifyIPsecCommit(state, staging, noIfaceSection); err != nil {
			t.Fatalf("verifyIPsecCommit on node-wide backend failed without interface: %v", err)
		}
	})
}

func TestPolicyInterfaceApplyStartupReloadAndDynamicWAN(t *testing.T) {
	origResolve := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = origResolve })

	t.Run("startup records unresolvable interface in doctor and followAddress clears it", func(t *testing.T) {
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
		loadPolicyIfaceTestBackend(t, dp, "vpp-start")

		state := &ikeEngineState{
			table:        NewSATable(),
			peers:        map[string]*PeerSession{},
			installedSPD: map[string]ipsec.SPDPolicy{},
			log:          slogutil.DiscardLogger(),
		}
		cfg := &ipsec.IPsecConfig{
			Interface:           "wan0",
			Unmatched:           dataplane.SPActionBypass,
			ApplicationOverride: ipsec.ApplicationOverrideAllow,
			ESPGroups:           map[string]ipsec.ESPGroup{},
			IKEGroups:           map[string]ipsec.IKEGroup{},
			Peers:               map[string]ipsec.SiteToSitePeer{},
		}

		// Startup must not refuse when the WAN interface is absent yet; both the
		// interface bind and the catch-all install record doctor findings.
		if err := state.applyConfig(cfg, applyStartup); err != nil {
			t.Fatalf("applyConfig(startup) returned error %v, want nil", err)
		}
		findings := answerSPDInstall(state)
		if len(findings) != 2 {
			t.Fatalf("doctor findings at startup = %d (%v), want 2", len(findings), findings)
		}
		if findings[0].Code != codeDoctorIPsecSPDInterfaceUnresolvable {
			t.Errorf("doctor code[0] = %q, want %q", findings[0].Code, codeDoctorIPsecSPDInterfaceUnresolvable)
		}
		if findings[0].Fix != "show interface" {
			t.Errorf("doctor fix[0] = %q, want %q", findings[0].Fix, "show interface")
		}
		if findings[1].Code != codeDoctorIPsecSPDCatchAllMissing {
			t.Errorf("doctor code[1] = %q, want %q", findings[1].Code, codeDoctorIPsecSPDCatchAllMissing)
		}

		// Reload refuses while the interface is still absent.
		if err := state.applyConfig(cfg, applyReload); !errors.Is(err, dataplane.ErrPolicyInterfaceUnresolvable) {
			t.Fatalf("applyConfig(reload) error = %v, want ErrPolicyInterfaceUnresolvable", err)
		}

		// Once the WAN interface appears, followAddress retries both the bind and
		// the catch-all and clears all findings.
		absent.Store(false)
		state.followAddress()
		if got := answerSPDInstall(state); len(got) != 0 {
			t.Errorf("doctor findings after followAddress recovery = %v, want none", got)
		}
		if len(dp.installed) != 4 {
			t.Errorf("catch-all policies installed after recovery = %d, want 4 (IN+OUT x v4+v6)", len(dp.installed))
		}
	})

	t.Run("startup records SPD conflict with conflict doctor code", func(t *testing.T) {
		dp := &policyIfaceDP{
			requireIface: true,
			setErr: func(name string) error {
				return opererr.Wrap(
					dataplane.ErrPolicyInterfaceSPDConflict,
					"vpp: cannot bind IPsec SPD to interface "+name+": the interface already holds another VPP SPD",
					"VPP allows at most one SPD per interface",
					"vppctl show ipsec spd",
				)
			},
		}
		loadPolicyIfaceTestBackend(t, dp, "vpp-conflict")

		state := &ikeEngineState{
			table:        NewSATable(),
			peers:        map[string]*PeerSession{},
			installedSPD: map[string]ipsec.SPDPolicy{},
			log:          slogutil.DiscardLogger(),
		}
		cfg := &ipsec.IPsecConfig{
			Interface:           "wan-busy",
			Unmatched:           dataplane.SPActionBypass,
			ApplicationOverride: ipsec.ApplicationOverrideAllow,
			ESPGroups:           map[string]ipsec.ESPGroup{},
			IKEGroups:           map[string]ipsec.IKEGroup{},
			Peers:               map[string]ipsec.SiteToSitePeer{},
		}

		if err := state.applyConfig(cfg, applyStartup); err != nil {
			t.Fatalf("applyConfig(startup) returned error %v, want nil", err)
		}
		findings := answerSPDInstall(state)
		if len(findings) != 2 {
			t.Fatalf("doctor findings = %d (%v), want 2", len(findings), findings)
		}
		if findings[0].Code != codeDoctorIPsecSPDInterfaceConflict {
			t.Errorf("doctor code[0] = %q, want %q", findings[0].Code, codeDoctorIPsecSPDInterfaceConflict)
		}
		if findings[0].Fix != "vppctl show ipsec spd" {
			t.Errorf("doctor fix[0] = %q, want %q", findings[0].Fix, "vppctl show ipsec spd")
		}
		if findings[1].Code != codeDoctorIPsecSPDCatchAllMissing {
			t.Errorf("doctor code[1] = %q, want %q", findings[1].Code, codeDoctorIPsecSPDCatchAllMissing)
		}
	})
}

// VALIDATES: spec-ipsec-vpp-policy-interface AC-1 and AC-2 from the engine:
//   - Child SA policies produced by createFirstChildSA carry IfIndex == 0 and land
//     in the bound WAN SPD when the dataplane declares RequiresPolicyInterface
//   - policy-interface refusal sentinels (ErrPolicyInterfaceUnresolvable,
//     ErrPolicyInterfaceSPDConflict) are never swallowed by isXFRMUnsupported
//   - on a node-wide XFRM-like backend, Child SA and operator policies keep IfIndex == 0
//     even when vpn ipsec interface is configured
//
// PREVENTS: engine Child SA policies passing a VPP index through SPParams.IfIndex or
// silently downgrading an unbound VPP Child SA to degraded instead of failing install.
func TestVPPChildSAPolicyLandsInTheWANSPD(t *testing.T) {
	origResolve := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "192.0.2.1", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = origResolve })

	t.Run("Child SA policies carry IfIndex 0 and land in the bound WAN SPD", func(t *testing.T) {
		dp := &policyIfaceDP{requireIface: true}
		loadPolicyIfaceTestBackend(t, dp, "vpp-child")

		state := &ikeEngineState{
			table:        NewSATable(),
			peers:        map[string]*PeerSession{},
			installedSPD: map[string]ipsec.SPDPolicy{},
			log:          slogutil.DiscardLogger(),
		}
		cfg := &ipsec.IPsecConfig{
			Interface:           "wan0",
			Unmatched:           dataplane.SPActionBypass,
			ApplicationOverride: ipsec.ApplicationOverrideAllow,
			ESPGroups:           map[string]ipsec.ESPGroup{},
			IKEGroups:           map[string]ipsec.IKEGroup{},
			Peers:               map[string]ipsec.SiteToSitePeer{},
		}
		if err := state.applyConfig(cfg, applyStartup); err != nil {
			t.Fatalf("applyConfig(startup): %v", err)
		}
		if dp.bound != "wan0" {
			t.Fatalf("bound WAN interface = %q, want %q", dp.bound, "wan0")
		}

		sa := testSA()
		child, err := createFirstChildSA(sa, testESPGroup(), "192.0.2.1", "198.51.100.1", 0, dp, slogutil.DiscardLogger())
		if err != nil {
			t.Fatalf("createFirstChildSA: %v", err)
		}
		defer child.Clear()

		if !child.ESPInstalled {
			t.Fatal("child.ESPInstalled = false, want true")
		}
		if len(dp.sas) != 2 {
			t.Fatalf("installed SAs = %d, want 2", len(dp.sas))
		}
		if len(dp.installed) != 6 {
			t.Fatalf("installed policies = %d, want 6 (4 catch-all + 2 child PROTECT)", len(dp.installed))
		}
		var catchAllCount, protectCount int
		for i, sp := range dp.installed {
			if sp.IfIndex != 0 {
				t.Errorf("policy[%d] IfIndex = %d, want 0 (routed to bound WAN SPD)", i, sp.IfIndex)
			}
			if sp.Role == dataplane.PolicyRoleCatchAll {
				catchAllCount++
				if sp.Action != dataplane.SPActionBypass {
					t.Errorf("policy[%d] catch-all Action = %v, want BYPASS", i, sp.Action)
				}
			} else {
				protectCount++
				if sp.Action != dataplane.SPActionProtect {
					t.Errorf("policy[%d] child Action = %v, want PROTECT", i, sp.Action)
				}
			}
		}
		if catchAllCount != 4 || protectCount != 2 {
			t.Fatalf("installed catch-all=%d protect=%d, want 4 and 2", catchAllCount, protectCount)
		}
	})

	t.Run("policy-interface refusals are never swallowed by isXFRMUnsupported", func(t *testing.T) {
		for _, err := range []error{
			dataplane.ErrPolicyInterfaceUnresolvable,
			dataplane.ErrPolicyInterfaceSPDConflict,
			errors.Join(dataplane.ErrPolicyInterfaceUnresolvable, dataplane.ErrNotSupported),
			errors.Join(dataplane.ErrPolicyInterfaceSPDConflict, dataplane.ErrNotSupported),
		} {
			if isXFRMUnsupported(err) {
				t.Errorf("isXFRMUnsupported(%v) = true, want false", err)
			}
		}

		dp := &policyIfaceDP{requireIface: true} // unbound WAN interface
		sa := testSA()
		if _, err := createFirstChildSA(sa, testESPGroup(), "192.0.2.1", "198.51.100.1", 0, dp, slogutil.DiscardLogger()); !errors.Is(err, dataplane.ErrPolicyInterfaceUnresolvable) {
			t.Fatalf("createFirstChildSA on unbound VPP backend = %v, want ErrPolicyInterfaceUnresolvable", err)
		}
	})

	t.Run("node-wide XFRM-like backend keeps IfIndex 0 with vpn ipsec interface set", func(t *testing.T) {
		dp := &policyIfaceDP{requireIface: false, requireFwd: true}
		sa := testSA()
		child, err := createFirstChildSA(sa, testESPGroup(), "192.0.2.1", "198.51.100.1", 0, dp, slogutil.DiscardLogger())
		if err != nil {
			t.Fatalf("createFirstChildSA(xfrm-like): %v", err)
		}
		defer child.Clear()

		for i, sp := range dp.installed {
			if sp.IfIndex != 0 {
				t.Errorf("XFRM-like Child SA policy[%d] IfIndex = %d, want 0", i, sp.IfIndex)
			}
		}
	})
}

// VALIDATES: spec-ipsec-vpp-policy-interface AC-6 in the engine:
//   - operator BYPASS and DISCARD entries install into a bound policy-interface backend
//     with IfIndex == 0
//   - every VPP refusal (ErrSAOptionRefused, ErrPolicyInterfaceUnresolvable,
//     ErrPolicyInterfaceSPDConflict, VPP API error, AND ErrNotSupported) fails reload
//     naming the entry and fix instead of being dropped silently
//   - at startup, VPP refusals never refuse ze start, log at Error with
//     codeDoctorIPsecSPDInstallRefused, and report via ipsec-spd-install; once a late
//     WAN appears, followAddress binds it and installs the deferred operator entry
//
// PREVENTS: isXFRMUnsupported swallowing VPP operator SPD refusals and silently
// dropping configured BYPASS/DISCARD policies.
func TestVPPOperatorSPDRefusalsFailApply(t *testing.T) {
	origResolve := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) { return "", nil }
	t.Cleanup(func() { resolveInterfaceAddrFn = origResolve })

	_, localNet, _ := net.ParseCIDR("192.0.2.0/24")
	_, remoteNet, _ := net.ParseCIDR("198.51.100.0/24")
	_, keepNet, _ := net.ParseCIDR("203.0.113.0/24")
	dropEntry := ipsec.SPDPolicy{
		Name:         "drop-icmp",
		Action:       dataplane.SPActionDiscard,
		Order:        100,
		Direction:    ipsec.SPDDirBoth,
		LocalPrefix:  localNet,
		RemotePrefix: remoteNet,
	}
	keepEntry := ipsec.SPDPolicy{
		Name:         "allow-mgmt",
		Action:       dataplane.SPActionBypass,
		Order:        200,
		Direction:    ipsec.SPDDirOut,
		LocalPrefix:  keepNet,
		RemotePrefix: remoteNet,
	}

	t.Run("reload fails on every VPP refusal kind including ErrNotSupported", func(t *testing.T) {
		refusalCases := []struct {
			name    string
			err     error
			wantFix string
		}{
			{
				name: "ErrSAOptionRefused",
				err: opererr.Wrap(
					dataplane.ErrSAOptionRefused,
					"vpp: protocol 1 has an ICMP type 8 / code 0 selector that this backend cannot match",
					"VPP compares ports only for TCP, UDP and SCTP",
					"set vpn ipsec policy <name> icmp-type any; delete vpn ipsec policy <name> icmp-code",
				),
				wantFix: "set vpn ipsec policy drop-icmp icmp-type any; delete vpn ipsec policy drop-icmp icmp-code",
			},
			{
				name: "ErrPolicyInterfaceUnresolvable",
				err: opererr.Wrap(
					dataplane.ErrPolicyInterfaceUnresolvable,
					"vpp: cannot resolve IPsec WAN interface \"wan0\"",
					"without a resolved VPP sw_if_index Ze cannot bind its VPP SPD",
					"show interface",
				),
				wantFix: "show interface",
			},
			{
				name: "ErrPolicyInterfaceSPDConflict",
				err: opererr.Wrap(
					dataplane.ErrPolicyInterfaceSPDConflict,
					"vpp: cannot bind IPsec SPD to interface \"wan0\": already holds another VPP SPD",
					"VPP allows at most one SPD per interface",
					"vppctl show ipsec spd",
				),
				wantFix: "vppctl show ipsec spd",
			},
			{
				name:    "VPP API error",
				err:     errors.New("vpp: ipsec spd entry add: retval -1"),
				wantFix: spdInstallFixCommit,
			},
			{
				name:    "ErrNotSupported on active VPP backend",
				err:     fmt.Errorf("%w: vpp: upper-layer protocol 255 is IANA reserved", dataplane.ErrNotSupported),
				wantFix: spdInstallFixCommit,
			},
		}

		for _, tc := range refusalCases {
			t.Run(tc.name, func(t *testing.T) {
				dp := &policyIfaceDP{
					requireIface: true,
					bound:        "wan0",
					installErr: func(p dataplane.SPParams) error {
						if p.Dir == dataplane.SADirIn {
							return tc.err
						}
						return nil
					},
				}
				_, err := reconcileSPDPolicies(dp, nil, map[string]ipsec.SPDPolicy{"drop-icmp": dropEntry}, slogutil.DiscardLogger())
				if err == nil {
					t.Fatalf("%s: reconcileSPDPolicies succeeded, want refusal", tc.name)
				}
				opErr, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("%s: err %T is not *opererr.Error: %v", tc.name, err, err)
				}
				if !strings.Contains(opErr.Problem(), "drop-icmp") {
					t.Errorf("%s: problem %q does not name entry drop-icmp", tc.name, opErr.Problem())
				}
				if opErr.Fix() != tc.wantFix {
					t.Errorf("%s: fix = %q, want %q", tc.name, opErr.Fix(), tc.wantFix)
				}
				if len(dp.removed) != 1 {
					t.Errorf("%s: rollback removed %d entries, want 1 (the written outbound half)", tc.name, len(dp.removed))
				}
			})
		}

		// A node-wide backend with no XFRM behind it (the non-Linux stub) refuses the entry
		// the same way: reported as installed, no retry would ever install it.
		stubDP := &policyIfaceDP{
			requireIface: false,
			installErr: func(dataplane.SPParams) error {
				return fmt.Errorf("%w: xfrm not available on darwin", dataplane.ErrNotSupported)
			},
		}
		if _, err := reconcileSPDPolicies(stubDP, nil, map[string]ipsec.SPDPolicy{"drop-icmp": dropEntry}, slogutil.DiscardLogger()); err == nil {
			t.Fatal("non-Linux stub: reconcileSPDPolicies succeeded, want refusal")
		} else if refusal, ok := errors.AsType[*opererr.Error](err); !ok || !strings.Contains(refusal.Problem(), "drop-icmp") {
			t.Fatalf("non-Linux stub: the refusal %v does not name entry drop-icmp", err)
		} else if refusal.Fix() != spdInstallFixCommit {
			t.Fatalf("non-Linux stub: fix = %q, want %q", refusal.Fix(), spdInstallFixCommit)
		}
		if len(stubDP.removed) != 0 {
			t.Fatalf("non-Linux stub: rollback removed %d entries, want 0: none was written", len(stubDP.removed))
		}
	})

	t.Run("startup logs doctor code without refusing ze start and late WAN retry installs deferred entries", func(t *testing.T) {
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
		loadPolicyIfaceTestBackend(t, dp, "vpp-spd-start")

		var logged bytes.Buffer
		state := &ikeEngineState{
			table:        NewSATable(),
			peers:        map[string]*PeerSession{},
			installedSPD: map[string]ipsec.SPDPolicy{},
			log:          slog.New(slog.NewTextHandler(&logged, nil)),
		}
		cfg := &ipsec.IPsecConfig{
			Interface:           "wan0",
			Unmatched:           dataplane.SPActionBypass,
			ApplicationOverride: ipsec.ApplicationOverrideAllow,
			ESPGroups:           map[string]ipsec.ESPGroup{},
			IKEGroups:           map[string]ipsec.IKEGroup{},
			Peers:               map[string]ipsec.SiteToSitePeer{},
			Policies:            map[string]ipsec.SPDPolicy{"allow-mgmt": keepEntry},
		}

		if err := state.applyConfig(cfg, applyStartup); err != nil {
			t.Fatalf("applyConfig(startup) refused ze start: %v", err)
		}
		logText := logged.String()
		if !strings.Contains(logText, "level=ERROR") || !strings.Contains(logText, "code="+codeDoctorIPsecSPDInstallRefused) {
			t.Fatalf("startup log missing ERROR with %s:\n%s", codeDoctorIPsecSPDInstallRefused, logText)
		}
		findings := answerSPDInstall(state)
		if len(findings) != 3 {
			t.Fatalf("doctor findings at startup = %d (%+v), want 3 (interface unresolvable + catch-all missing + spd install refused)", len(findings), findings)
		}
		if findings[0].Code != codeDoctorIPsecSPDInterfaceUnresolvable {
			t.Errorf("finding[0] code = %q, want %q", findings[0].Code, codeDoctorIPsecSPDInterfaceUnresolvable)
		}
		if findings[1].Code != codeDoctorIPsecSPDCatchAllMissing {
			t.Errorf("finding[1] code = %q, want %q", findings[1].Code, codeDoctorIPsecSPDCatchAllMissing)
		}
		if findings[2].Code != codeDoctorIPsecSPDInstallRefused {
			t.Errorf("finding[2] code = %q, want %q", findings[2].Code, codeDoctorIPsecSPDInstallRefused)
		}

		// Late WAN appears: followAddress binds wan0, installs catch-all BEFORE
		// allow-mgmt, and clears all three findings.
		absent.Store(false)
		state.followAddress()
		if len(dp.installed) != 5 {
			t.Fatalf("installed after late WAN recovery = %d (%+v), want 4 catch-all + 1 allow-mgmt", len(dp.installed), dp.installed)
		}
		for i := range 4 {
			if dp.installed[i].Role != dataplane.PolicyRoleCatchAll || dp.installed[i].IfIndex != 0 {
				t.Errorf("installed[%d] = %+v, want PolicyRoleCatchAll with IfIndex 0 before operator entry", i, dp.installed[i])
			}
		}
		if dp.installed[4].Role != dataplane.PolicyRoleOperator || dp.installed[4].IfIndex != 0 || dp.installed[4].Action != dataplane.SPActionBypass {
			t.Fatalf("installed[4] = %+v, want operator BYPASS with IfIndex 0", dp.installed[4])
		}
		if got := answerSPDInstall(state); len(got) != 0 {
			t.Errorf("doctor findings after late WAN recovery = %+v, want none", got)
		}
	})
}
