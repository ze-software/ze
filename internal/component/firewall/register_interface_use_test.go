// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registrations this file judges

package firewall

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/firewall/yang"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	useInputPath     = "firewall/table/chain/term/when/input-interface"
	useOutputPath    = "firewall/table/chain/term/when/output-interface"
	useFlowtablePath = "firewall/table/flowtable/device"
	useTProxyPath    = "firewall/table/chain/term/then/tproxy/to-address"
)

// interfaceUseOf answers the one registration that covers path, a path the
// compiled schema must have.
func interfaceUseOf(t *testing.T, path string) ni.InterfaceUse {
	t.Helper()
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

// judgeInterfaceUse judges text with use alone, on a router whose instance red
// holds eth0. Address 192.0.2.1 is on eth0 and 192.0.2.2 on eth1. Group uplinks
// holds eth0 and group lans does not.
func judgeInterfaceUse(t *testing.T, use ni.InterfaceUse, text string) error {
	t.Helper()
	tree, err := config.ParseTreeForValidation(`policy {
	interface-group uplinks { interface [ eth9 eth0 ]; }
	interface-group lans { interface [ eth1 eth2 ]; }
}
` + text)
	if err != nil {
		t.Fatalf("parse %s: %v", text, err)
	}
	root := tree.ToPluginMap()
	holding := func(address string) map[string]any {
		return map[string]any{"unit": map[string]any{
			"0": map[string]any{"ipv4": map[string]any{"address": []any{address}}},
		}}
	}
	root["interface"] = map[string]any{"ethernet": map[string]any{
		"eth0": holding("192.0.2.1/24"), "eth1": holding("192.0.2.2/24"),
	}}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	defer ni.ReplaceInterfaceUsesForTest(use)()
	return ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
}

// VALIDATES: AC-17 for the firewall: a term, a flowtable and a tproxy action
// that name an interface or an address of a named instance are refused, by
// name, by pattern and by group, with the path of the leaf, the feature and the
// fix. A value of the default instance is accepted, and so are `any` and `auto`,
// which are no word of these leaves and name no member.
// PREVENTS: a rule the operator sees in place and that never matches.
//
// MUTATION: in init of register_interface_use.go make the kind of the rules
// InterfaceUseName, and the pattern and group rows are accepted. In
// termInterfaces remove "output-interface" from the loop, and the two output
// rows are accepted. In flowtableDevices return after the first device, and "a
// second device" is accepted. In tproxyAddresses read "to-port", and the tproxy
// row is accepted. Remove one registration, and interfaceUseOf fails.
func TestFirewallInterfaceUses(t *testing.T) {
	term := func(when, then string) string {
		return "firewall {\n\ttable edge {\n\t\tchain forward {\n\t\t\tterm t1 {\n" +
			"\t\t\t\twhen { " + when + " }\n\t\t\t\tthen { " + then + " }\n\t\t\t}\n\t\t}\n\t}\n}\n"
	}
	input := func(name string) string { return term("input-interface "+name+";", "accept;") }
	output := func(name string) string {
		return term("input-interface eth1; output-interface "+name+";", "accept;")
	}
	flowtable := func(devices string) string {
		return "firewall {\n\ttable edge {\n\t\tflowtable fast { device [ " + devices + " ]; }\n\t}\n}\n"
	}
	tproxy := func(address string) string {
		return term("protocol tcp;", "tproxy { to-port 12345; to-address "+address+"; }")
	}
	const (
		termPath = "firewall table edge chain forward term t1 "
		member   = `, which belongs to network instance red`
		rule     = "a firewall rule works in the default network instance only"
	)

	for _, tc := range []struct {
		name, schemaPath, text, problem, why string
	}{
		{
			"input name", useInputPath, input("eth0"),
			termPath + `when input-interface: interface "eth0" belongs to network instance red`, rule,
		},
		{
			"input pattern", useInputPath, input(`"eth*"`),
			termPath + `when input-interface: "eth*" matches interface "eth0"` + member, rule,
		},
		{
			"input group", useInputPath, input("@uplinks"),
			termPath + `when input-interface: "@uplinks" matches interface "eth0"` + member, rule,
		},
		{
			"output name", useOutputPath, output("eth0"),
			termPath + `when output-interface: interface "eth0" belongs to network instance red`, rule,
		},
		{
			"output group", useOutputPath, output("@uplinks"),
			termPath + `when output-interface: "@uplinks" matches interface "eth0"` + member, rule,
		},
		{
			"flowtable with one device", useFlowtablePath, flowtable("eth0"),
			`firewall table edge flowtable fast device: interface "eth0" belongs to network instance red`,
			"a firewall flowtable works in the default network instance only",
		},
		{
			"flowtable with a second device", useFlowtablePath, flowtable("eth1 eth0"),
			`firewall table edge flowtable fast device: interface "eth0" belongs to network instance red`,
			"a firewall flowtable works in the default network instance only",
		},
		{
			"tproxy address", useTProxyPath, tproxy("192.0.2.1"),
			termPath + `then tproxy to-address: address 192.0.2.1 is only on interface "eth0"` + member,
			"a tproxy listener works in the default network instance only",
		},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			err := judgeInterfaceUse(t, interfaceUseOf(t, tc.schemaPath), tc.text)
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if !strings.HasPrefix(refusal.Problem(), tc.problem) {
				t.Errorf("problem %q, want %q", refusal.Problem(), tc.problem)
			}
			if refusal.Why() != tc.why {
				t.Errorf("why %q, want %q", refusal.Why(), tc.why)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}

	for _, tc := range []struct{ name, schemaPath, text string }{
		{"input name", useInputPath, input("eth1")},
		{"input pattern", useInputPath, input(`"eth1*"`)},
		{"input group", useInputPath, input("@lans")},
		{"input any", useInputPath, input("any")},
		{"input auto", useInputPath, input("auto")},
		{"output name", useOutputPath, output("eth1")},
		{"output pattern", useOutputPath, output(`"eth1*"`)},
		{"flowtable", useFlowtablePath, flowtable("eth1 eth2")},
		{"tproxy address of the default instance", useTProxyPath, tproxy("192.0.2.2")},
		{"tproxy address no interface holds", useTProxyPath, tproxy("127.0.0.1")},
	} {
		t.Run("accepted/"+tc.name, func(t *testing.T) {
			use := interfaceUseOf(t, tc.schemaPath)
			if err := judgeInterfaceUse(t, use, tc.text); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// VALIDATES: every table, chain, term and flowtable is read, a NAT chain
// included, tables and chains by name and terms in the order of the config.
// PREVENTS: a member that is refused in the first chain and accepted in the next.
//
// MUTATION: in configuredTerms return after the first table, chain or term, and
// values are missing. Sort the terms by name, and t2 and t1 change places. In
// flowtableDevices return after the first flowtable, and eth3 is missing.
func TestFirewallInterfaceUsesReadEveryTerm(t *testing.T) {
	tree, err := config.ParseTreeForValidation(`firewall {
	table lan {
		chain input { term only { when { input-interface eth5; } } }
		flowtable a { device [ eth1 eth2 ]; }
		flowtable b { device [ eth3 ]; }
	}
	table edge {
		chain postrouting {
			type nat;
			hook postrouting;
			term t2 { when { output-interface eth4; } }
			term t1 { when { input-interface eth3; output-interface "ppp*"; } }
		}
		chain forward { term first { when { input-interface @lans; } } }
	}
}
`)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	root := tree.ToPluginMap()

	want := []ni.InterfaceUseValue{
		{Value: "@lans", Path: "firewall table edge chain forward term first when input-interface"},
		{Value: "eth4", Path: "firewall table edge chain postrouting term t2 when output-interface"},
		{Value: "eth3", Path: "firewall table edge chain postrouting term t1 when input-interface"},
		{Value: "ppp*", Path: "firewall table edge chain postrouting term t1 when output-interface"},
		{Value: "eth5", Path: "firewall table lan chain input term only when input-interface"},
	}
	if got := interfaceUseOf(t, useInputPath).Values(root); !slices.Equal(got, want) {
		t.Errorf("rules name %+v, want %+v", got, want)
	}

	want = []ni.InterfaceUseValue{
		{Value: "eth1", Path: "firewall table lan flowtable a device"},
		{Value: "eth2", Path: "firewall table lan flowtable a device"},
		{Value: "eth3", Path: "firewall table lan flowtable b device"},
	}
	if got := interfaceUseOf(t, useFlowtablePath).Values(root); !slices.Equal(got, want) {
		t.Errorf("flowtables name %+v, want %+v", got, want)
	}
}

// VALIDATES: a config without the firewall, without the leaf, or with a value
// that names nothing gives the check no value.
// PREVENTS: an empty name compared with the interfaces of an instance.
//
// MUTATION: remove the check of an empty name in termInterfaces or in
// flowtableDevices, or the address check in tproxyAddresses, and the empty and
// `auto` configs answer a value.
func TestFirewallInterfaceUsesNameNothing(t *testing.T) {
	configured := func(when, then map[string]any, device any) map[string]any {
		return map[string]any{"firewall": map[string]any{"table": map[string]any{"edge": map[string]any{
			"chain":     map[string]any{"c": map[string]any{"term": map[string]any{"t": map[string]any{"when": when, "then": then}}}},
			"flowtable": map[string]any{"f": map[string]any{"device": device}},
		}}}}
	}
	for name, root := range map[string]map[string]any{
		"no firewall":    {},
		"empty firewall": {"firewall": map[string]any{}},
		"no leaf":        configured(map[string]any{}, map[string]any{}, nil),
		"empty values": configured(map[string]any{"input-interface": "", "output-interface": ""},
			map[string]any{"tproxy": map[string]any{"to-address": ""}}, []any{"", ""}),
		"auto address": configured(nil, map[string]any{"tproxy": map[string]any{"to-address": "auto"}}, nil),
		"any address":  configured(nil, map[string]any{"tproxy": map[string]any{"to-address": "any"}}, nil),
	} {
		for _, path := range []string{useInputPath, useFlowtablePath, useTProxyPath} {
			if got := interfaceUseOf(t, path).Values(root); len(got) != 0 {
				t.Errorf("%s: %s names %+v, want nothing", name, path, got)
			}
		}
	}
}
