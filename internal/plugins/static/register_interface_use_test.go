// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package static

import (
	"errors"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/static/yang"
)

// VALIDATES: AC-17 for static routes: an interface of a named instance is
// refused in the main table and in a named table, as the interface of a hop, as
// an interface next hop and as the interface of a local route, with the path an
// operator types, the feature and the fix. An interface of the default instance
// is accepted. The schema has each covered leaf.
// PREVENTS: a route of the default table that leaves by a device of another
// table, which carries traffic from one instance to the other.
//
// MUTATION: remove one schema path, and the covered paths differ. In
// interfaceUseValues leave out one of the two loops, and its rows are accepted.
// In routeInterfaceValues leave out one of the three readers, and its rows are
// accepted; return after the first route, and "second route" is accepted.
func TestStaticRouteInterfaceUse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "a static route" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	slices.Sort(covered)
	if want := []string{
		"network/instance/static/route/next/hop/interface",
		"network/instance/static/route/next/interface/name",
		"routing/table/static/route/local/interface",
		"routing/table/static/route/next/hop/interface",
		"routing/table/static/route/next/interface/name",
		"static/table/route/next/hop/interface",
		"static/table/route/next/interface/name",
	}; !slices.Equal(covered, want) {
		t.Fatalf("a static route covers %q, want %q", covered, want)
	}
	for _, leaf := range covered {
		if _, err := schema.Lookup(leaf); err == nil {
			continue
		}
		parent, err := schema.Lookup(path.Dir(leaf)) // Lookup does not find the key of a list as a child
		if err != nil {
			t.Fatalf("the schema has no %s: %v", leaf, err)
		}
		if list, isList := parent.(*config.ListNode); !isList || list.KeyName != path.Base(leaf) {
			t.Errorf("the schema has no %s", leaf)
		}
	}

	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	judge := func(t *testing.T, lines string) error {
		t.Helper()
		tree, err := config.NewSetParser(schema).Parse(lines)
		if err != nil {
			t.Fatalf("parse %s: %v", lines, err)
		}
		return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
	}

	const (
		mainRoute  = "static table default route 10.0.0.0/8 "
		namedRoute = "routing table lab static route 0.0.0.0/0 "
	)
	// A list entry holds the interface in its path. A leaf holds it as its value.
	for _, tc := range []struct {
		name, before, path string
		entry              bool
	}{
		{name: "hop", path: mainRoute + "next hop 192.0.2.254 interface"},
		{name: "interface next hop", path: mainRoute + "next interface", entry: true},
		{name: "second route", before: "set static table default route 10.0.0.0/7 next interface eth2\n", path: mainRoute + "next interface", entry: true},
		{name: "hop of a named table", path: namedRoute + "next hop 192.0.2.254 interface"},
		{name: "interface next hop of a named table", path: namedRoute + "next interface", entry: true},
		{name: "local route", path: namedRoute + "local interface"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal, ok := errors.AsType[*opererr.Error](judge(t, tc.before+"set "+tc.path+" eth0"))
			if !ok {
				t.Fatal("want an operator refusal")
			}
			usePath := tc.path
			if tc.entry {
				usePath += " eth0"
			}
			if want := usePath + `: interface "eth0" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "a static route works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
			if err := judge(t, tc.before+"set "+tc.path+" eth2"); err != nil {
				t.Errorf("eth2 is in the default instance and is refused: %v", err)
			}
		})
	}
}

// VALIDATES: a static route that names a network instance where an interface goes is
// refused in the main table and in a named one: as an interface next hop, as the
// interface of a hop, as the zone of a gateway and as the interface of a local route.
// blue has no interface, and its device is there all the same. A name that is no
// instance is accepted.
// PREVENTS: a route out of the VRF device of an instance. It carries packets of one
// instance into another, and an IPv6 packet that a policy steers to it circles in the
// router until its hop limit ends.
//
// MUTATION: remove SendsPackets from the registration of the interfaces, and each row but
// "gateway zone" is accepted. Remove it from that of the gateways, and "gateway zone" is
// accepted.
func TestStaticRouteIntoAnInstance(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}},
		{Name: "blue", TableID: 1002},
	})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	const namedRoute = "routing table lab static route ::/0 "
	for _, tc := range []struct {
		name, feature, before string
		leaf                  bool // The name is the value of a leaf, so the path ends before it.
	}{
		{"interface next hop", "a static route", "static table default route 10.0.0.0/8 next interface ", false},
		{"interface next hop of a named table", "a static route", namedRoute + "next interface ", false},
		{"local route", "a static route", namedRoute + "local interface ", true},
		{"hop", "a static route", namedRoute + "next hop fe80::1 interface ", true},
		{"gateway zone", "a link-local next hop of a static route", namedRoute + "next hop fe80::1%", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			judge := func(name string) error {
				tree, err := config.NewSetParser(schema).Parse("set " + tc.before + name)
				if err != nil {
					t.Fatalf("parse: %v", err)
				}
				return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
			}
			refusal, ok := errors.AsType[*opererr.Error](judge("blue"))
			if !ok {
				t.Fatal("want an operator refusal")
			}
			usePath := tc.before + "blue"
			if tc.leaf {
				usePath = strings.TrimSpace(tc.before)
			}
			if want := usePath + `: "blue" is a network instance, not an interface`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := tc.feature + " works in the default network instance only"; !strings.HasPrefix(refusal.Why(), want) {
				t.Errorf("why %q, want it to start with %q", refusal.Why(), want)
			}
			if want := "delete " + usePath; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
			if err := judge("green"); err != nil {
				t.Errorf("green is no instance and is refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no routes, or with routes that name no interface,
// gives the check no value. The name of a table is quoted in the path when a
// command needs it, and the interface of a local route is read without the
// spaces around it, as parseRoute reads it.
// PREVENTS: an empty name compared with the interfaces of an instance, and a
// member that one space hides.
//
// MUTATION: in routeInterfaceValues remove the check of an empty name, and "no
// interface" answers a value. Remove TrimSpace, and the value has its spaces.
// Write table.Key without QuoteCommandWord, and the path has no quotes.
func TestStaticRouteInterfaceUseValues(t *testing.T) {
	for name, root := range map[string]map[string]any{
		"no block":    {},
		"empty block": {"static": map[string]any{}, "routing": map[string]any{}},
		"no static":   {"routing": map[string]any{"table": map[string]any{"lab": map[string]any{"id": "100"}}}},
		"no interface": {"static": map[string]any{"table": map[string]any{"default": map[string]any{"route": map[string]any{
			"10.0.0.0/8": map[string]any{"next": map[string]any{"hop": map[string]any{"192.0.2.254": map[string]any{}}}},
			"10.0.0.0/7": map[string]any{"blackhole": map[string]any{}},
		}}}}},
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	root := map[string]any{"routing": map[string]any{"table": map[string]any{"to lab": map[string]any{
		"static": map[string]any{"route": map[string]any{
			"0.0.0.0/0": map[string]any{"local": map[string]any{"interface": " eth0 "}},
		}},
	}}}}
	want := []ni.InterfaceUseValue{{Value: "eth0", Path: `routing table "to lab" static route 0.0.0.0/0 local interface`}}
	if got := interfaceUseValues(root); !slices.Equal(got, want) {
		t.Errorf("names %+v, want %+v", got, want)
	}
}
