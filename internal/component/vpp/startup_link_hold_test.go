// Design: docs/research/vpp-deployment-reference.md -- VPP link hold declaration on startup features

package vpp

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: StartupFeature.LinkHold rejects partial declarations with any nil
// deny-ACL callback and accepts a complete declaration without retaining the
// caller's mutable struct.
// PREVENTS: a startup feature declaring a link hold whose tunnel deny-ACL
// removal panics at runtime when the firewall leaves VPP.
func TestStartupFeatureLinkHoldValidation(t *testing.T) {
	noopBind := func(*Connector, uint32) error { return nil }
	noopRemove := func(*Connector, uint32) error { return nil }
	noopSweep := func(*Connector, map[uint32]bool) error { return nil }

	for _, missing := range []string{"bind", "remove", "sweep"} {
		t.Run("missing-"+missing, func(t *testing.T) {
			hold := &StartupLinkHold{
				BindDenyACL:   noopBind,
				RemoveDenyACL: noopRemove,
				SweepDenyACLs: noopSweep,
			}
			switch missing {
			case "bind":
				hold.BindDenyACL = nil
			case "remove":
				hold.RemoveDenyACL = nil
			case "sweep":
				hold.SweepDenyACLs = nil
			default:
				panic("BUG: unknown missing-callback case")
			}
			_, err := newStartupFeature("probe", StartupFeature{
				Plugin:   "probe_plugin.so",
				Enabled:  func(*config.Tree) (bool, error) { return true, nil },
				LinkHold: hold,
			})
			if err == nil {
				t.Fatalf("missing %s callback was accepted", missing)
			}
		})
	}

	called := false
	original := &StartupLinkHold{
		BindDenyACL:   func(*Connector, uint32) error { called = true; return nil },
		RemoveDenyACL: noopRemove,
		SweepDenyACLs: noopSweep,
	}
	var reg startupFeatureRegistry
	if _, err := reg.register("probe", StartupFeature{
		Plugin:   "probe_plugin.so",
		Enabled:  func(*config.Tree) (bool, error) { return true, nil },
		LinkHold: original,
	}); err != nil {
		t.Fatalf("complete link hold rejected: %v", err)
	}
	original.BindDenyACL = func(*Connector, uint32) error { return errors.New("mutated caller struct") }

	holders := reg.linkHolders()
	if len(holders) != 1 {
		t.Fatalf("linkHolders count = %d, want 1", len(holders))
	}
	if err := holders[0].BindDenyACL(nil, 7); err != nil {
		t.Fatalf("registered BindDenyACL saw caller mutation: %v", err)
	}
	if !called {
		t.Fatal("registered BindDenyACL was not invoked")
	}
}

// VALIDATES: ParseConfigSections propagates HoldsLinks from enabled startup
// features while keeping identical VPPSettings comparable by reflect.DeepEqual.
// PREVENTS: function pointers inside VPPSettings breaking ConfigTx equality
// checks and forcing spurious VPP restarts on unrelated commits.
func TestStartupFeatureLinkHoldPropagationAndEquality(t *testing.T) {
	noop := &StartupLinkHold{
		BindDenyACL:   func(*Connector, uint32) error { return nil },
		RemoveDenyACL: func(*Connector, uint32) error { return nil },
		SweepDenyACLs: func(*Connector, map[uint32]bool) error { return nil },
	}
	var reg startupFeatureRegistry
	if _, err := reg.register("hold-probe", StartupFeature{
		Plugin:      "acl_plugin.so",
		ConfigReads: []string{"probe"},
		Enabled:     func(tree *config.Tree) (bool, error) { return tree.GetContainer("probe") != nil, nil },
		LinkHold:    noop,
	}); err != nil {
		t.Fatal(err)
	}

	withoutFeature, err := parseStartupSections([]sdk.ConfigSection{
		{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`},
	}, reg.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if withoutFeature.HoldsLinks() {
		t.Fatal("HoldsLinks = true when holding feature is not enabled")
	}

	sections := []sdk.ConfigSection{
		{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`},
		{Root: "probe", Data: `{"probe":{}}`},
	}
	first, err := parseStartupSections(sections, reg.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	second, err := parseStartupSections(sections, reg.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if !first.HoldsLinks() {
		t.Fatal("HoldsLinks = false when holding feature is enabled")
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("identical VPPSettings with LinkHold compare unequal under reflect.DeepEqual")
	}
	var nilSettings *VPPSettings
	if nilSettings.HoldsLinks() {
		t.Fatal("nil VPPSettings reported HoldsLinks = true")
	}
}

// VALIDATES: LinkHold registers owners uniquely, enforces the hold when desired
// is true, passes links through when desired is false, and delegates deny-ACL
// hooks to registered startup features.
// PREVENTS: silent owner collisions, unfiltered links passing while desired is
// true, or broken deny-ACL hook dispatch.
func TestLinkHoldWiringPassThroughAndDenyACLHooks(t *testing.T) {
	hold := NewLinkHold()
	owner, err := hold.RegisterLinkRaiser("iface", func(*Connector, WaitingLink) RaiseResult {
		return RaiseResult{Outcome: RaiseUp}
	})
	if err != nil {
		t.Fatalf("RegisterLinkRaiser failed: %v", err)
	}
	if owner == LinkOwnerUnspecified {
		t.Fatal("RegisterLinkRaiser returned LinkOwnerUnspecified")
	}
	if _, err := hold.RegisterLinkRaiser("iface", func(*Connector, WaitingLink) RaiseResult {
		return RaiseResult{Outcome: RaiseUp}
	}); err == nil {
		t.Fatal("duplicate owner registration was accepted")
	}
	if _, err := hold.RegisterLinkRaiser("other", nil); err == nil {
		t.Fatal("nil RaiseFunc was accepted")
	}

	if hold.ShouldWait(1) {
		t.Fatal("ShouldWait returned true when hold is off")
	}
	if hold.RequestUp(WaitingLink{SwIfIndex: 1, Name: "wan", Owner: owner}) {
		t.Fatal("RequestUp held the link when hold is off")
	}

	hold.SetDesiredHold(true)
	if !hold.DesiredHold() {
		t.Fatal("DesiredHold = false after SetDesiredHold(true)")
	}
	if !hold.ShouldWait(1) {
		t.Fatal("ShouldWait returned false for unfiltered link when hold is on")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 1, Name: "wan", Owner: owner}) {
		t.Fatal("RequestUp let unfiltered link through when hold is on")
	}

	var events []string
	hold.startupHooks = func() []StartupLinkHold {
		return []StartupLinkHold{{
			BindDenyACL:   func(*Connector, uint32) error { events = append(events, "bind"); return nil },
			RemoveDenyACL: func(*Connector, uint32) error { events = append(events, "remove"); return nil },
			SweepDenyACLs: func(*Connector, map[uint32]bool) error { events = append(events, "sweep"); return nil },
		}}
	}
	if err := hold.BindDenyACL(nil, 3); err != nil {
		t.Fatal(err)
	}
	if err := hold.RemoveDenyACL(nil, 3); err != nil {
		t.Fatal(err)
	}
	if err := hold.SweepDenyACLs(nil, map[uint32]bool{3: true}); err != nil {
		t.Fatal(err)
	}
	want := []string{"bind", "remove", "sweep"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("deny-ACL hook order = %v, want %v", events, want)
	}
}
