// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package irr

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/firewall/plugins/irr/yang"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// bindingUse answers the one registration that covers the key of `firewall irr
// interface`. The schema keeps the key of a list on the list itself.
func bindingUse(t *testing.T) ni.InterfaceUse {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	node, err := schema.Lookup("firewall/irr/interface")
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	list, ok := node.(*config.ListNode)
	if !ok {
		t.Fatalf("firewall/irr/interface is %T, want a list", node)
	}
	path := "firewall/irr/interface/" + list.KeyName
	uses := slices.DeleteFunc(ni.InterfaceUses(), func(use ni.InterfaceUse) bool {
		return !slices.Contains(use.SchemaPaths, path)
	})
	if len(uses) != 1 {
		t.Fatalf("%s: %d registrations, want 1", path, len(uses))
	}
	return uses[0]
}

// judgeBindings judges text on a router whose instance red holds eth0.
func judgeBindings(t *testing.T, text string) error {
	t.Helper()
	use := bindingUse(t)
	tree, err := config.ParseTreeForValidation(text)
	if err != nil {
		t.Fatalf("parse %s: %v", text, err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	defer ni.ReplaceInterfaceUsesForTest(use)()
	return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
}

// VALIDATES: AC-17 for `firewall irr interface`: a binding on an interface of a
// named instance is refused with its path, the feature and the fix, also when it
// is not the first one. A binding on another interface is accepted, and so is
// one called `any` or `auto`, which are ordinary names here.
// PREVENTS: an interface that an operator believes is protected against forged
// source addresses, and whose packets no rule sees.
//
// MUTATION: in boundInterfaces return after the first binding, and "second
// binding" is accepted. Remove the registration, and bindingUse fails.
func TestIRRInterfaceUse(t *testing.T) {
	bindings := func(names ...string) string {
		return "firewall {\n\tirr {\n\t\tinterface " +
			strings.Join(names, " { source-as-set AS-TEST; }\n\t\tinterface ") +
			" { source-as-set AS-TEST; }\n\t}\n}\n"
	}

	for name, text := range map[string]string{
		"one binding":    bindings("eth0"),
		"second binding": bindings("br0", "eth0"),
	} {
		t.Run("refused/"+name, func(t *testing.T) {
			err := judgeBindings(t, text)
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if want := `firewall irr interface eth0: interface "eth0" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "the IRR check of source addresses works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}

	t.Run("accepted/other interfaces", func(t *testing.T) {
		if err := judgeBindings(t, bindings("eth1", "eth0.100", "any", "auto")); err != nil {
			t.Errorf("refused: %v", err)
		}
	})
}

// VALIDATES: a config with no firewall block, no irr block or no binding gives
// the check no value.
// PREVENTS: a check that fails on a router that does not use the feature.
//
// MUTATION: in boundInterfaces answer one value before the loop, and each case
// fails.
func TestIRRInterfaceUseAbsent(t *testing.T) {
	use := bindingUse(t)
	for name, root := range map[string]map[string]any{
		"no firewall": {},
		"no irr":      {"firewall": map[string]any{"table": map[string]any{}}},
		"no binding":  {"firewall": map[string]any{"irr": map[string]any{}}},
	} {
		if got := use.Values(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}
}
