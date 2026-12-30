// Design: docs/guide/pppoe.md -- unsupported access backends fail before apply.
// Related: backend_gate.go -- the registered original-tree validation boundary.

package pppoe

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/l2tp/plugins/shaper/yang"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
)

// TestPPPoEVerifyRefusesVPPBackend drives the shared validation entry point,
// so an unwired validator cannot pass by testing only its helper.
func TestPPPoEVerifyRefusesVPPBackend(t *testing.T) {
	tree := pppoeBackendTree(t,
		"interface { backend vpp; ethernet access0 {} } pppoe { interface access0 {} }")
	_, err := config.ValidateCustomSections(tree)
	if err == nil {
		t.Fatal("validation accepted a PPPoE access interface on VPP")
	}
	for _, want := range []string{
		"/pppoe/interface/access0", `backend "vpp"`, "supported: kernel",
		"no PPPoE session data plane", "set interface backend kernel",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("backend refusal lacks %q: %v", want, err)
		}
	}
	if !strings.HasSuffix(err.Error(), "set interface backend kernel") {
		t.Fatalf("backend refusal does not end with its repair command: %v", err)
	}
}

// TestPPPoEVerifyAcceptsDefaultBackend checks the schema's actual default and
// the public validator on a tree that has no interface backend leaf.
func TestPPPoEVerifyAcceptsDefaultBackend(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	node, err := schema.Lookup("interface/backend")
	if err != nil {
		t.Fatal(err)
	}
	leaf, ok := node.(*config.LeafNode)
	if !ok {
		t.Fatal("interface/backend is not a schema leaf")
	}
	if leaf.Default != "kernel" {
		t.Fatalf("interface/backend default = %q, want kernel", leaf.Default)
	}
	tree := pppoeBackendTree(t, "interface { ethernet access0 {} } pppoe { interface access0 {} }")
	if _, err := config.ValidateCustomSections(tree); err != nil {
		t.Fatalf("default backend refused: %v", err)
	}
}

// TestPPPoEVerifyAllowsNoAccessInterface proves the declaration applies only
// to configured access interfaces, rather than any PPPoE global setting.
func TestPPPoEVerifyAllowsNoAccessInterface(t *testing.T) {
	tree := pppoeBackendTree(t, "interface { backend vpp } pppoe { ac-name proof }")
	if _, err := config.ValidateCustomSections(tree); err != nil {
		t.Fatalf("PPPoE without an access interface refused: %v", err)
	}
}

// TestPPPoEVerifyRefusesKernelShaperOnNonTCBackend verifies AC-9 and C-1:
// standalone VPP PPPoE refuses tbf/htb policy shaper modes and accepts mode
// policer, while co-configured L2TP server listeners preserve AC-26 kernel
// TBF shaping alongside VPP PPPoE policer shaping.
func TestPPPoEVerifyRefusesKernelShaperOnNonTCBackend(t *testing.T) {
	const name = "test-non-tc-vpp"
	if err := dataplane.RegisterSessionDataplane(name, func(context.Context, string) (dataplane.Access, error) {
		return nil, errors.New("test only")
	}); err != nil {
		t.Fatal(err)
	}
	if err := dataplane.RegisterSessionRateSupport(name, false); err != nil {
		t.Fatal(err)
	}

	// Standalone VPP PPPoE referencing a TBF policy shaper is refused.
	tree := pppoeBackendTree(t, `
policy {
    shaper broadband {
        mode tbf
        download-rate 10mbit
    }
}
interface {
    ethernet access0 {}
}
pppoe {
    shaper broadband
    interface access0 {}
}`)
	backend, err := dataplane.LookupSessionDataplane(name)
	if err != nil {
		t.Fatal(err)
	}
	err = validateRateSupportGate(tree, backend)
	if err == nil {
		t.Fatal("expected refusal for VPP PPPoE referencing mode tbf policy shaper")
	}
	if !strings.Contains(err.Error(), "/pppoe/shaper") || !strings.Contains(err.Error(), "set policy shaper broadband mode policer") {
		t.Fatalf("unexpected refusal text: %v", err)
	}

	// Per-interface HTB override on VPP is refused too.
	ifTree := pppoeBackendTree(t, `
policy {
    shaper p_pol { mode policer; download-rate 10mbit; }
    shaper p_htb { mode htb; download-rate 20mbit; }
}
interface {
    ethernet access0 {}
}
pppoe {
    shaper p_pol
    interface access0 {
        shaper p_htb
    }
}`)
	err = validateRateSupportGate(ifTree, backend)
	if err == nil {
		t.Fatal("expected refusal for VPP PPPoE interface referencing mode htb")
	}
	if !strings.Contains(err.Error(), "/pppoe/interface/access0/shaper") || !strings.Contains(err.Error(), "set policy shaper p_htb mode policer") {
		t.Fatalf("unexpected interface refusal text: %v", err)
	}

	// Per-interface "none" opts out of an otherwise-refused transport policy or allows unshaped access0.
	optOutTree := pppoeBackendTree(t, `
policy {
    shaper p_tbf { mode tbf; download-rate 20mbit; }
}
interface {
    ethernet access0 {}
}
pppoe {
    shaper p_tbf
    interface access0 {
        shaper none
    }
}`)
	if err := validateRateSupportGate(optOutTree, backend); err == nil {
		t.Fatal("expected refusal when pppoe transport shaper itself is mode tbf on VPP")
	}

	// AC-26 + C-1: VPP PPPoE with mode policer + co-configured kernel L2TP with mode tbf succeeds.
	l2tpTree := pppoeBackendTree(t, `
policy {
    shaper l2tp_tbf {
        mode tbf
        download-rate 10mbit
    }
    shaper pppoe_pol {
        mode policer
        download-rate 50mbit
        upload-rate 10mbit
    }
}
environment {
    l2tp {
        server s1 {
            ip 192.0.2.1
            port 1701
        }
    }
}
interface {
    ethernet access0 {}
    ethernet access1 {}
}
pppoe {
    shaper pppoe_pol
    interface access0 {}
    interface access1 {
        shaper none
    }
}
l2tp {
    shaper l2tp_tbf
}`)
	if err := validateRateSupportGate(l2tpTree, backend); err != nil {
		t.Fatalf("co-configured L2TP (tbf) + VPP PPPoE (policer) refused: %v", err)
	}

	// Unknown policy reference and transport-level "none" are refused on kernel too.
	for _, src := range []string{
		`interface { ethernet access0 {} } pppoe { shaper missing; interface access0 {} }`,
		`interface { ethernet access0 {} } pppoe { shaper none; interface access0 {} }`,
		`policy { shaper p { mode tbf; download-rate 10mbit; } } interface { ethernet access0 {} } pppoe { interface access0 { shaper missing; } }`,
	} {
		badTree := pppoeBackendTree(t, src)
		if _, err := config.ValidateCustomSections(badTree); err == nil {
			t.Fatalf("accepted invalid pppoe shaper config: %s", src)
		}
	}
}

// TestPPPoEVerifyReadsTheBackendPath distinguishes the interface backend
// from the same spelling in another setting or a comment.
func TestPPPoEVerifyReadsTheBackendPath(t *testing.T) {
	tree := pppoeBackendTree(t, `
interface {
    backend kernel
    ethernet access0 {
    }
}
# backend vpp
pppoe {
    ac-name vpp
    interface access0 {}
}`)
	if _, err := config.ValidateCustomSections(tree); err != nil {
		t.Fatalf("a supported backend was confused with another value: %v", err)
	}
}

// pppoeBackendTree builds the same parsed structure the original-tree gate
// receives; it intentionally does not run validation before the test does.
// A source that configures the access interface access0 declares it as an
// ethernet entry, because a PPPoE access interface must name an interface the
// config declares.
func pppoeBackendTree(t *testing.T, source string) *config.Tree {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := config.NewParser(schema).Parse(source)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}
