package irr

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// interfaceSettings answers the path of every setting under node that names an interface.
func interfaceSettings(path string, node config.Node) []string {
	parent, ok := node.(interface {
		Children() []string
		Get(name string) config.Node
	})
	if !ok {
		return nil
	}
	var paths []string
	for _, name := range parent.Children() {
		child := strings.TrimPrefix(path+"/"+name, "/")
		if strings.Contains(name, "interface") || strings.Contains(name, "device") {
			paths = append(paths, child)
		}
		paths = append(paths, interfaceSettings(child, parent.Get(name))...)
	}
	return paths
}

// VALIDATES: each interface setting of the firewall and of the IRR plugin, as their YANG lists
// them, reaches the backend in a table whose binding has the name, and the table is written
// with the device alone. A setting with no case fails the test.
// PREVENTS: a new setting, or an owner without the mark, that writes the configured name.
func TestEveryFirewallLeafFollowsItsInterface(t *testing.T) {
	term := func(when string) []firewall.Table {
		return parsedTables(t, `"chain":{"fwd":{"type":"filter","hook":"forward","priority":"0","policy":"accept","term":{"t":{"when":{`+when+`},"then":{"drop":{}}}}}}`)
	}
	cases := map[string]func() []firewall.Table{
		"table/chain/term/when/input-interface":  func() []firewall.Table { return term(`"input-interface":"uplink"`) },
		"table/chain/term/when/output-interface": func() []firewall.Table { return term(`"output-interface":"uplink"`) },
		"table/flowtable/device": func() []firewall.Table {
			return parsedTables(t, `"flowtable":{"fast":{"hook":"ingress","priority":"0","device":["uplink"]}}`)
		},
		"irr/interface": func() []firewall.Table {
			lists := store.New(nil, nil)
			lists.Put("AS-CUSTOMER", []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, nil)
			return buildIfaceTables(lists, []ifaceBinding{{Interface: "uplink", ASSet: "AS-CUSTOMER"}})
		},
	}
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}
	settings := interfaceSettings("", schema.Get("firewall"))
	for path := range cases {
		if !slices.Contains(settings, path) {
			t.Errorf("the schema has no %s, so its case proves nothing: %v", path, settings)
		}
	}
	// A group is a setting of policy, and the rule that names it is the one of the firewall.
	cases["policy/interface-group/interface"] = func() []firewall.Table { return term(`"input-interface":"@lan"`) }

	backend := &scriptedBackend{}
	name := "scripted-" + t.Name()
	if err := firewall.RegisterBackend(name, func() (firewall.Backend, error) { return backend, nil }); err != nil {
		t.Fatalf("RegisterBackend: %v", err)
	}
	t.Cleanup(func() { _ = firewall.UnregisterBackendForTest(name) })
	if err := firewall.LoadBackend(name); err != nil {
		t.Fatalf("LoadBackend: %v", err)
	}
	t.Cleanup(func() {
		_ = firewall.RegisterTables(pluginName, nil)
		_ = firewall.CloseBackend()
	})
	for _, path := range append(settings, "policy/interface-group/interface") {
		t.Run(path, func(t *testing.T) {
			tables, ok := cases[path]
			if !ok {
				t.Fatalf("no case for the setting %s: say here how its interface gets a device", path)
			}
			// The table of the IRR bindings is reserved for this owner.
			if _, err := firewall.ApplyTables(pluginName, tables()); err != nil {
				t.Fatalf("ApplyTables: %v", err)
			}
			holds, _ := backend.state()
			if len(holds) != 1 {
				t.Fatalf("the backend holds %d tables, want 1", len(holds))
			}
			if _, bound := holds[0].Binding["uplink"]; !bound {
				t.Fatalf("uplink is not in the binding %v", holds[0].Binding)
			}
			holds[0].Binding = map[string]firewall.BoundDevice{"uplink": {Name: "enp3s0", Index: 4}}
			written := holds[0].OnDevices()
			text := fmt.Sprintf("%+v %+v %+v", written.Chains, written.Sets, written.Flowtables)
			if !strings.Contains(text, "enp3s0") {
				t.Errorf("no device in what the backend writes: %s", text)
			}
			if strings.Contains(text, "Name:uplink ") || strings.Contains(text, "Value:uplink ") || strings.Contains(text, "[uplink]") {
				t.Errorf("the configured name is in what the backend writes: %s", text)
			}
		})
	}
}

func parsedTables(t *testing.T, body string) []firewall.Table {
	t.Helper()
	groups := policygroup.FromSection(map[string]any{
		"interface-group": map[string]any{"lan": map[string]any{"interface": []any{"uplink"}}},
	})
	tables, err := firewall.ParseFirewallConfig(`{"firewall":{"table":{"web":{"family":"inet",`+body+`}}}}`, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	return tables
}
