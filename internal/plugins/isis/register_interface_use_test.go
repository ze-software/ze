// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package isis

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/isis/yang"
)

// VALIDATES: AC-17 for IS-IS: an interface of a named instance is refused with
// the path an operator types, the feature and the fix, also when it is not the
// first or is disabled. An interface of the default instance is accepted. The
// registration covers the key of the interface list, which the schema has.
// PREVENTS: an IS-IS circuit that commits in the default instance on an
// interface that another instance owns.
//
// MUTATION: remove the registration, and the covered paths differ. In
// interfaceUseValues return after the first entry, and "second interface" is
// accepted. Change the text of Path, and every row has another path.
func TestISISInterfaceUse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "IS-IS" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	if want := []string{"isis/interfaces/interface/name"}; !slices.Equal(covered, want) {
		t.Fatalf("IS-IS covers %q, want %q", covered, want)
	}
	node, err := schema.Lookup("isis/interfaces/interface")
	if err != nil {
		t.Fatalf("the schema has no interface list: %v", err)
	}
	if list, isList := node.(*config.ListNode); !isList || list.KeyName != "name" {
		t.Fatalf("isis/interfaces/interface is no list with the key name: %+v", node)
	}

	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "eth1.100"}}})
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

	const list = "isis interfaces interface "
	for _, tc := range []struct{ name, before, after, member string }{
		{name: "one interface", member: "eth0"},
		{name: "second interface", before: "set " + list + "ens1\n", member: "eth1.100"},
		{name: "disabled interface", after: " enabled false", member: "eth0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := judge(t, tc.before+"set "+list+tc.member+tc.after)
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if want := list + tc.member + `: interface "` + tc.member + `" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "IS-IS works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface " + tc.member; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
			if err := judge(t, tc.before+"set "+list+"eth2"+tc.after); err != nil {
				t.Errorf("eth2 is in the default instance and is refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no IS-IS block, or with one that lists no interface,
// gives the check no value. An entry stored under a generated key answers the
// written name.
// PREVENTS: a panic on a router with no IS-IS, and a generated key compared with
// the interfaces of an instance.
//
// MUTATION: in interfaceUseValues use entry.Key as Value, and the generated key
// answers eth0#1.
func TestISISInterfaceUseValues(t *testing.T) {
	for name, root := range map[string]map[string]any{
		"no block":     {},
		"empty block":  {"isis": map[string]any{}},
		"no interface": {"isis": map[string]any{"interfaces": map[string]any{}}},
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	root := map[string]any{"isis": map[string]any{"interfaces": map[string]any{"interface": map[string]any{
		"eth0#1": map[string]any{"!list-key": []any{"eth0"}},
	}}}}
	if got := interfaceUseValues(root); len(got) != 1 || got[0].Value != "eth0" {
		t.Errorf("a generated key answers %+v, want eth0", got)
	}
}
