// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges
// Related: rule_ranges_test.go -- TestRuleInputInterfaceNamesInstance, the name of an instance in the same leaf

package routingtable

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/routingtable/yang"
)

// ruleInterfaceUse answers the one registration that covers the input interface
// of a rule, a path the compiled schema must have.
func ruleInterfaceUse(t *testing.T) ni.InterfaceUse {
	t.Helper()
	const path = "routing/rule/input-interface"
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := schema.Lookup(path); err != nil {
		t.Fatalf("the schema has no %s: %v", path, err)
	}
	uses := slices.DeleteFunc(ni.InterfaceUses(), func(use ni.InterfaceUse) bool {
		return !slices.Contains(use.SchemaPaths, path)
	})
	if len(uses) != 1 {
		t.Fatalf("%s: %d registrations, want 1", path, len(uses))
	}
	return uses[0]
}

// VALIDATES: AC-17 for `routing rule`: an input interface of a named instance is
// refused with the path of the leaf, the feature and the fix, also in a rule
// that is not the first. The name of the rule is quoted when a command needs it.
// Another interface is accepted, and so are `any` and `auto`, which are ordinary
// names in this leaf.
// PREVENTS: a rule that the operator sees in place and that never acts, because
// the kernel compares the device of the instance.
//
// MUTATION: in ruleInputInterfaces return after the first rule, and "second
// rule" is accepted. Write rule.Key without QuoteCommandWord, and "quoted rule"
// has another path. Remove the registration, and ruleInterfaceUse fails.
func TestRoutingRuleInterfaceUse(t *testing.T) {
	use := ruleInterfaceUse(t)
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	t.Cleanup(ni.ReplaceInterfaceUsesForTest(use))
	judge := func(t *testing.T, rules string) error {
		t.Helper()
		tree, err := config.ParseTreeForValidation("routing {\n" + rules + "\n}\n")
		if err != nil {
			t.Fatalf("parse %s: %v", rules, err)
		}
		return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
	}

	for _, tc := range []struct{ name, rules, path string }{
		{"one rule", "rule lab { input-interface eth0; }", "routing rule lab input-interface"},
		{
			"second rule", "rule a { input-interface eth1; }\nrule b { input-interface eth0; }",
			"routing rule b input-interface",
		},
		{"quoted rule", `rule "to lab" { input-interface eth0; }`, `routing rule "to lab" input-interface`},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			err := judge(t, tc.rules)
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if want := tc.path + `: interface "eth0" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "a routing rule works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}

	for _, name := range []string{"eth1", "eth0.100", "any", "auto"} {
		t.Run("accepted/"+name, func(t *testing.T) {
			if err := judge(t, "rule lab { input-interface "+name+"; }"); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no routing block, no rule, or a rule with no input
// interface or an empty one gives the check no value.
// PREVENTS: an empty name compared with the interfaces of an instance.
//
// MUTATION: in ruleInputInterfaces remove the check of an empty name, and the
// last two cases answer a value.
func TestRoutingRuleInterfaceUseAbsent(t *testing.T) {
	use := ruleInterfaceUse(t)
	rule := func(fields map[string]any) map[string]any {
		return map[string]any{"routing": map[string]any{"rule": map[string]any{"lab": fields}}}
	}
	for name, root := range map[string]map[string]any{
		"no routing":      {},
		"no rule":         {"routing": map[string]any{"table": map[string]any{}}},
		"no interface":    rule(map[string]any{"mark": "0x1"}),
		"empty interface": rule(map[string]any{"input-interface": ""}),
	} {
		if got := use.Values(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}
}
