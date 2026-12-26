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
	"errors"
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
	boundNames   []string
	setErr       func(name string) error
}

func (d *policyIfaceDP) RequiresPolicyInterface() bool { return d.requireIface }

func (d *policyIfaceDP) SetPolicyInterface(name string) error {
	d.boundNames = append(d.boundNames, name)
	if d.setErr != nil {
		return d.setErr(name)
	}
	return nil
}

func (d *policyIfaceDP) CatchAllSupported() error { return dataplane.ErrNoNodeWideSPD }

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

		// Startup must not refuse when the WAN interface is absent yet.
		if err := state.applyConfig(cfg, applyStartup); err != nil {
			t.Fatalf("applyConfig(startup) returned error %v, want nil", err)
		}
		findings := answerSPDInstall(state)
		if len(findings) != 1 {
			t.Fatalf("doctor findings at startup = %d (%v), want 1", len(findings), findings)
		}
		if findings[0].Code != codeDoctorIPsecSPDInterfaceUnresolvable {
			t.Errorf("doctor code = %q, want %q", findings[0].Code, codeDoctorIPsecSPDInterfaceUnresolvable)
		}
		if findings[0].Fix != "show interface" {
			t.Errorf("doctor fix = %q, want %q", findings[0].Fix, "show interface")
		}

		// Reload refuses while the interface is still absent.
		if err := state.applyConfig(cfg, applyReload); !errors.Is(err, dataplane.ErrPolicyInterfaceUnresolvable) {
			t.Fatalf("applyConfig(reload) error = %v, want ErrPolicyInterfaceUnresolvable", err)
		}

		// Once the WAN interface appears, followAddress retries and clears the finding.
		absent.Store(false)
		state.followAddress()
		if got := answerSPDInstall(state); len(got) != 0 {
			t.Errorf("doctor findings after followAddress recovery = %v, want none", got)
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
		if len(findings) != 1 {
			t.Fatalf("doctor findings = %d (%v), want 1", len(findings), findings)
		}
		if findings[0].Code != codeDoctorIPsecSPDInterfaceConflict {
			t.Errorf("doctor code = %q, want %q", findings[0].Code, codeDoctorIPsecSPDInterfaceConflict)
		}
		if findings[0].Fix != "vppctl show ipsec spd" {
			t.Errorf("doctor fix = %q, want %q", findings[0].Fix, "vppctl show ipsec spd")
		}
	})
}
