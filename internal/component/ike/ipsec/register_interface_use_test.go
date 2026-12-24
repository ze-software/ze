// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registrations this file judges

package ipsec

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/ike/ipsec/yang"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	useInterfacePath    = "vpn/ipsec/interface"
	useBindPath         = "vpn/ipsec/site-to-site/peer/vti/bind"
	useLocalAddressPath = "vpn/ipsec/site-to-site/peer/local-address"
)

// ipsecUseOf answers the one registration that covers path, a path the compiled
// schema must have.
func ipsecUseOf(t *testing.T, path string) ni.InterfaceUse {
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

// judgeIPsecUse judges the content of a `vpn ipsec` block with use alone, on a
// router whose instance red holds eth0 and xfrm0. Address 192.0.2.1 is on eth0
// and 192.0.2.2 on eth1.
func judgeIPsecUse(t *testing.T, use ni.InterfaceUse, block string) error {
	t.Helper()
	tree, err := config.ParseTreeForValidation("vpn {\n\tipsec {\n" + block + "\n\t}\n}\n")
	if err != nil {
		t.Fatalf("parse %s: %v", block, err)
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
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "xfrm0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	defer ni.ReplaceInterfaceUsesForTest(use)()
	return ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
}

// VALIDATES: AC-17 for IPsec: the interface of `vpn ipsec`, the XFRM interface
// and the local address of a peer are refused when a named instance has them,
// with the path of the leaf, the feature and the fix, also in a peer that is not
// the first. The name of the peer is quoted when a command needs it. A value of
// the default instance is accepted, and so are `any` and `auto`.
// PREVENTS: a tunnel whose outer packets leave by an interface they cannot
// reach, and that never comes up.
//
// MUTATION: in ipsecInterfaces remove the append of the interface, or the loop
// over the peers, and its rows are accepted. In siteToSitePeers keep the first
// peer alone, and the two "second peer" rows are accepted. In peerPath write
// name without QuoteCommandWord, and "bind of a quoted peer" has another path.
// Make the kind of local-address InterfaceUseName, and its rows are accepted.
func TestIPsecInterfaceUses(t *testing.T) {
	peers := func(lines ...string) string {
		return "site-to-site {\n" + strings.Join(lines, "\n") + "\n}"
	}
	const (
		fixEth0  = "delete network instance red interface eth0"
		fixXFRM0 = "delete network instance red interface xfrm0"
	)

	for _, tc := range []struct {
		name, schemaPath, block, problem, fix string
	}{
		{
			"interface", useInterfacePath, "interface eth0;",
			`vpn ipsec interface: interface "eth0" belongs to network instance red`, fixEth0,
		},
		{
			"bind", useBindPath, peers("peer lab { vti { bind xfrm0; } }"),
			`vpn ipsec site-to-site peer lab vti bind: interface "xfrm0" belongs to network instance red`, fixXFRM0,
		},
		{
			"bind of a second peer", useBindPath, peers("peer a { vti { bind xfrm1; } }", "peer b { vti { bind xfrm0; } }"),
			`vpn ipsec site-to-site peer b vti bind: interface "xfrm0" belongs to network instance red`, fixXFRM0,
		},
		{
			"bind of a quoted peer", useBindPath, peers(`peer "the lab" { vti { bind xfrm0; } }`),
			`vpn ipsec site-to-site peer "the lab" vti bind: interface "xfrm0" belongs to network instance red`, fixXFRM0,
		},
		{
			"local address", useLocalAddressPath, peers("peer lab { local-address 192.0.2.1; }"),
			`vpn ipsec site-to-site peer lab local-address: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`,
			fixEth0,
		},
		{
			"local address of a second peer", useLocalAddressPath,
			peers("peer a { local-address 192.0.2.2; }", "peer b { local-address 192.0.2.1; }"),
			`vpn ipsec site-to-site peer b local-address: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`,
			fixEth0,
		},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			err := judgeIPsecUse(t, ipsecUseOf(t, tc.schemaPath), tc.block)
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if !strings.HasPrefix(refusal.Problem(), tc.problem) {
				t.Errorf("problem %q, want %q", refusal.Problem(), tc.problem)
			}
			if want := "IPsec works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if refusal.Fix() != tc.fix {
				t.Errorf("fix %q, want %q", refusal.Fix(), tc.fix)
			}
		})
	}

	for _, tc := range []struct{ name, schemaPath, block string }{
		{"interface", useInterfacePath, "interface eth1;"},
		{"interface any", useInterfacePath, "interface any;"},
		{"interface auto", useInterfacePath, "interface auto;"},
		{"bind", useBindPath, peers("peer lab { vti { bind xfrm1; } }")},
		{"local address of the default instance", useLocalAddressPath, peers("peer lab { local-address 192.0.2.2; }")},
		{"local address no interface holds", useLocalAddressPath, peers("peer lab { local-address 198.51.100.1; }")},
	} {
		t.Run("accepted/"+tc.name, func(t *testing.T) {
			use := ipsecUseOf(t, tc.schemaPath)
			if err := judgeIPsecUse(t, use, tc.block); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no `vpn ipsec` block, without the leaves, or with a
// value that names nothing gives the check no value.
// PREVENTS: an empty name compared with the interfaces of an instance.
//
// MUTATION: in ipsecInterfaces remove one of the two checks of an empty name, or
// in sourceAddressInterfaceUses the address check, and the empty, `auto` and `any`
// configs answer a value.
func TestIPsecInterfaceUsesNameNothing(t *testing.T) {
	block := func(name string, peer map[string]any) map[string]any {
		return map[string]any{"vpn": map[string]any{"ipsec": map[string]any{
			"interface":    name,
			"site-to-site": map[string]any{"peer": map[string]any{"lab": peer}},
		}}}
	}
	for name, root := range map[string]map[string]any{
		"no vpn":       {},
		"no ipsec":     {"vpn": map[string]any{}},
		"no leaf":      {"vpn": map[string]any{"ipsec": map[string]any{"site-to-site": map[string]any{}}}},
		"empty values": block("", map[string]any{"local-address": "", "vti": map[string]any{"bind": ""}}),
		"auto address": block("", map[string]any{"local-address": "auto"}),
		"any address":  block("", map[string]any{"local-address": "any"}),
	} {
		for _, path := range []string{useInterfacePath, useLocalAddressPath} {
			if got := ipsecUseOf(t, path).Values(root); len(got) != 0 {
				t.Errorf("%s: %s names %+v, want nothing", name, path, got)
			}
		}
	}
}
