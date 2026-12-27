// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registrations this file judges

package bgpconfig

import (
	"errors"
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for BGP: at a peer, a group and a peer of a group, the local
// address, the link-local address, the zone of the peer address and the BFD
// interface are refused when they belong to a named instance, and so is the next
// hop of an aggregate. The refusal has the path an operator types, the feature
// and the fix. A value of a group is refused at the group, also when its peer
// has one of its own. A value of the default instance is accepted. The schema
// has each covered leaf.
// PREVENTS: a session that commits and never opens, because its source address
// or its interface is in another routing table.
//
// MUTATION: remove one level from the loop of init, and the covered paths
// differ. In peerLevels leave out the peers, the groups or the peers of a group,
// and the rows of that level are accepted. In peerInterfaceValues or
// localAddressValues leave out one leaf, and its rows are accepted. Give a group
// value the path of its peer, and "group value its peer overrides" has another
// path.
func TestBGPInterfaceUses(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	want := []string{"bgp/aggregate/next-hop", "network/instance/bgp/aggregate/next-hop"}
	for _, root := range []string{"bgp", "network/instance/bgp"} {
		for _, level := range []string{root + "/peer", root + "/group", root + "/group/peer"} {
			want = append(want, level+"/connection/local/ip", level+"/connection/remote/ip",
				level+"/connection/bfd/interface", level+"/session/link-local")
		}
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "BGP" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	slices.Sort(covered)
	slices.Sort(want)
	if !slices.Equal(covered, want) {
		t.Fatalf("BGP covers %q, want %q", covered, want)
	}
	for _, leaf := range covered {
		if _, err := schema.Lookup(leaf); err != nil {
			t.Errorf("the schema has no %s: %v", leaf, err)
		}
	}

	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	holding := func(v4, v6 string) map[string]any {
		return map[string]any{"unit": map[string]any{"0": map[string]any{
			"ipv4": map[string]any{"address": []any{v4}},
			"ipv6": map[string]any{"address": []any{v6}},
		}}}
	}
	judge := func(t *testing.T, lines string) error {
		t.Helper()
		tree, err := config.NewSetParser(schema).Parse(lines)
		if err != nil {
			t.Fatalf("parse %s: %v", lines, err)
		}
		root := tree.ToPluginMap()
		root["interface"] = map[string]any{"ethernet": map[string]any{
			"eth0": holding("192.0.2.1/24", "fe80::1/64"), "eth2": holding("192.0.2.9/24", "fe80::9/64"),
		}}
		return ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
	}
	refuse := func(t *testing.T, lines, problem string) {
		t.Helper()
		refusal, ok := errors.AsType[*opererr.Error](judge(t, lines))
		if !ok {
			t.Fatalf("%s: want an operator refusal", lines)
		}
		if !strings.HasPrefix(refusal.Problem(), problem) {
			t.Errorf("problem %q, want %q", refusal.Problem(), problem)
		}
		if want := "BGP works in the default network instance only"; refusal.Why() != want {
			t.Errorf("why %q, want %q", refusal.Why(), want)
		}
		if want := "delete network instance red interface eth0"; refusal.Fix() != want {
			t.Errorf("fix %q, want %q", refusal.Fix(), want)
		}
	}
	accept := func(t *testing.T, lines string) {
		t.Helper()
		if err := judge(t, lines); err != nil {
			t.Errorf("%s: refused: %v", lines, err)
		}
	}

	const (
		named   = `: interface "eth0" belongs to network instance red`
		held    = ` is only on interface "eth0", which belongs to network instance red`
		localIP = " connection local ip"
	)
	for _, level := range []string{"bgp peer edge", "bgp group transit", "bgp group transit peer edge"} {
		for _, tc := range []struct{ leaf, member, problem, outside string }{
			{localIP, "192.0.2.1", ": address 192.0.2.1" + held, "192.0.2.9"},
			{" session link-local", "fe80::1", ": address fe80::1" + held, "fe80::9"},
			{" connection remote ip", "fe80::2%eth0", named, "fe80::2%eth2"},
			{" connection bfd interface", "eth0", named, "eth2"},
		} {
			t.Run(level+tc.leaf, func(t *testing.T) {
				refuse(t, "set "+level+tc.leaf+" "+tc.member, level+tc.leaf+tc.problem)
				accept(t, "set "+level+tc.leaf+" "+tc.outside)
			})
		}
	}
	t.Run("aggregate next hop", func(t *testing.T) {
		const nextHop = "bgp aggregate 10.0.0.0/8 next-hop"
		refuse(t, "set "+nextHop+" 192.0.2.1", nextHop+": address 192.0.2.1"+held)
		accept(t, "set "+nextHop+" 192.0.2.9")
	})
	t.Run("group value its peer overrides", func(t *testing.T) {
		refuse(t, "set bgp group transit"+localIP+" 192.0.2.1\nset bgp group transit peer edge"+localIP+" 192.0.2.9",
			"bgp group transit"+localIP+": address 192.0.2.1"+held)
	})
	t.Run("accepted values", func(t *testing.T) {
		accept(t, "set bgp peer edge"+localIP+" auto")
		accept(t, "set bgp peer edge"+localIP+" 198.51.100.1") // no interface of the config holds it
		accept(t, "set bgp peer edge connection remote ip 192.0.2.1")
	})
}

// VALIDATES: a config with no BGP block, no peer, no leaf, or a value that names
// no address and no zone gives the check no value. Every peer and group is read,
// and a name is quoted in the path when a command needs it.
// PREVENTS: a panic on a router with no BGP, the word auto judged as an address,
// and the peer address, which is of another router, judged as a local one.
//
// MUTATION: in addressLeaf answer true for every text, and the row with words
// answers values. In peerInterfaceValues remove the check of an empty zone, and
// that row answers an empty name. Write group.Key without QuoteCommandWord, and
// the path of the group has no quotes.
func TestBGPInterfaceUsesValues(t *testing.T) {
	peer := func(local, remote, linkLocal string) map[string]any {
		return map[string]any{
			"connection": map[string]any{
				"local": map[string]any{"ip": local}, "remote": map[string]any{"ip": remote},
				"bfd": map[string]any{"interface": ""},
			},
			"session": map[string]any{"link-local": linkLocal},
		}
	}
	for name, root := range map[string]map[string]any{
		"no block":    {},
		"empty block": {"bgp": map[string]any{}},
		"no leaf":     {"bgp": map[string]any{"peer": map[string]any{"edge": map[string]any{}}, "group": map[string]any{"g": map[string]any{}}}},
		"words": {"bgp": map[string]any{
			"peer":      map[string]any{"edge": peer("auto", "dynamic", ""), "core": peer("", "192.0.2.1", "none")},
			"aggregate": map[string]any{"10.0.0.0/8": map[string]any{"next-hop": "self"}},
		}},
	} {
		if got := peerInterfaceValues(root); len(got) != 0 {
			t.Errorf("%s: names interfaces %+v, want nothing", name, got)
		}
		if got := localAddressValues(root); len(got) != 0 {
			t.Errorf("%s: names addresses %+v, want nothing", name, got)
		}
	}

	root := map[string]any{"bgp": map[string]any{
		"peer": map[string]any{"b": peer("192.0.2.2", "", ""), "a": peer("192.0.2.1", "", "")},
		"group": map[string]any{"to lab": map[string]any{
			"connection": map[string]any{"local": map[string]any{"ip": "192.0.2.3"}},
			"peer":       map[string]any{"c": peer("", "", "fe80::1")},
		}},
	}}
	want := []ni.InterfaceUseValue{
		{Value: "192.0.2.1", Path: "bgp peer a connection local ip"},
		{Value: "192.0.2.2", Path: "bgp peer b connection local ip"},
		{Value: "192.0.2.3", Path: `bgp group "to lab" connection local ip`},
		{Value: "fe80::1", Path: `bgp group "to lab" peer c session link-local`},
	}
	if got := localAddressValues(root); !slices.Equal(got, want) {
		t.Errorf("names %+v, want %+v", got, want)
	}
}
