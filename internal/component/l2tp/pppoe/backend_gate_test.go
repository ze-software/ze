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

// TestPPPoEVerifyRefusesKernelShaperOnNonTCBackend verifies AC-9: standalone VPP
// PPPoE refuses l2tp shaper (which targets Linux TBF/HTB qdiscs), while
// co-configured L2TP server listeners preserve AC-26 kernel shaping.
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

	// Simulate non-TC VPP capability check via direct validateRateSupportGate
	// on parsed trees so tests remain independent of ze_vpp build tags.
	tree := pppoeBackendTree(t, `
interface {
    ethernet access0 {}
}
pppoe {
    interface access0 {}
}
l2tp {
    shaper {
        qdisc-type tbf
        default-rate 10mbit
    }
}`)
	backend, err := dataplane.LookupSessionDataplane(name)
	if err != nil {
		t.Fatal(err)
	}
	err = validateRateSupportGate(tree, backend)
	if err == nil {
		t.Fatal("expected refusal for standalone PPPoE non-TC backend with l2tp shaper")
	}
	if !strings.Contains(err.Error(), "/l2tp/shaper/qdisc-type") || !strings.Contains(err.Error(), "delete l2tp shaper") {
		t.Fatalf("unexpected refusal text: %v", err)
	}

	// AC-26: co-configured L2TP server listener keeps l2tp shaper valid.
	l2tpTree := pppoeBackendTree(t, `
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
}
pppoe {
    interface access0 {}
}
l2tp {
    shaper {
        qdisc-type tbf
        default-rate 10mbit
    }
}`)
	if err := validateRateSupportGate(l2tpTree, backend); err != nil {
		t.Fatalf("co-configured L2TP server refused: %v", err)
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
