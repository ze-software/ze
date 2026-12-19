package iface

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// TestConfiguredInterfaceReferenceNames checks which names the
// configured-interface source offers. Method: build one interface section
// holding an entry of several kinds, a veth with a peer and an ethernet with a
// VLAN unit and a plain unit, and require the exact sorted set: every entry,
// the veth peer, the VLAN unit as <entry>.<vlan-id>, nothing for the plain unit
// or the loopback container, and the empty set for a config with no interface
// section.
func TestConfiguredInterfaceReferenceNames(t *testing.T) {
	root := map[string]any{
		"interface": map[string]any{
			"backend": "kernel",
			"ethernet": map[string]any{
				"eth0": map[string]any{
					"unit": map[string]any{
						"0":   map[string]any{},
						"100": map[string]any{"vlan-id": "100"},
					},
				},
			},
			"dummy":    map[string]any{"capture0": map[string]any{}},
			"veth":     map[string]any{"v0": map[string]any{"peer": "v0p"}},
			"bridge":   map[string]any{"br0": map[string]any{}},
			"loopback": map[string]any{"unit": map[string]any{"0": map[string]any{}}},
		},
	}
	got := configuredInterfaceReference(root, nil).Names
	want := []string{"br0", "capture0", "eth0", "eth0.100", "v0", "v0p"}
	if !slices.Equal(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
	if got := configuredInterfaceReference(map[string]any{}, nil).Names; len(got) != 0 {
		t.Errorf("a config with no interface section offered %v, want none", got)
	}
}

// TestConfiguredInterfaceReferenceCheck checks the commit judge of the
// source. Method: accept every offered name, then refuse an undeclared name,
// an undeclared VLAN unit and a name in a config that declares no interface,
// and require each refusal to name the value, the fix and, where any exist,
// the declared choices.
func TestConfiguredInterfaceReferenceCheck(t *testing.T) {
	root := map[string]any{
		"interface": map[string]any{
			"ethernet": map[string]any{"eth0": map[string]any{}, "eth1": map[string]any{}},
		},
	}
	answer := configuredInterfaceReference(root, nil)
	for _, name := range answer.Names {
		if err := answer.Check(name); err != nil {
			t.Errorf("Check(%q) refused an offered name: %v", name, err)
		}
	}

	cases := []struct {
		name  string
		root  map[string]any
		value string
		want  []string
	}{
		{
			name:  "undeclared interface",
			root:  root,
			value: "eth9",
			want:  []string{`interface "eth9" is not configured`, "set interface ethernet eth9", `name one of "eth0 eth1"`},
		},
		{
			name:  "undeclared VLAN unit",
			root:  root,
			value: "eth0.200",
			want:  []string{`interface "eth0.200" is not configured`, "set interface ethernet eth0 unit 200 vlan-id 200"},
		},
		{
			name:  "no interface declared",
			root:  map[string]any{},
			value: "eth9",
			want:  []string{`interface "eth9" is not configured`, "this config declares no interface"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := configuredInterfaceReference(tc.root, nil).Check(tc.value)
			if err == nil {
				t.Fatalf("Check(%q) accepted a name the config does not declare", tc.value)
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("Check(%q) = %q, want it to contain %q", tc.value, err.Error(), part)
				}
			}
		})
	}
}

// TestConfiguredInterfaceKindsAreTheSchemaLists keeps configuredInterfaceKinds
// equal to the compiled schema. Method: read the lists directly under the
// interface container of the compiled schema and require the same set, so a
// kind the schema gains, or loses, fails here rather than being refused as a
// mirror target.
func TestConfiguredInterfaceKindsAreTheSchemaLists(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	node, err := schema.Lookup(configRootInterface)
	if err != nil {
		t.Fatalf("lookup %s: %v", configRootInterface, err)
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		t.Fatalf("%s is %T, want a container", configRootInterface, node)
	}
	var lists []string
	for _, child := range container.Children() {
		if container.Get(child).Kind() == config.NodeList {
			lists = append(lists, child)
		}
	}
	slices.Sort(lists)
	kinds, err := configuredInterfaceKinds()
	if err != nil {
		t.Fatalf("read configured interface kinds: %v", err)
	}
	slices.Sort(kinds)
	if !slices.Equal(lists, kinds) {
		t.Errorf("schema lists under %s = %v, configuredInterfaceKinds = %v", configRootInterface, lists, kinds)
	}
}

// TestSupportedTypesAreTheSchemaKinds compares SupportedTypes, a list written
// by hand, with the interface kinds of the configuration schema. Method: build
// the schema as Linux does, where every kind exists, so the answer is the same
// on each host; take its lists and the loopback container, leave out the one
// kind named below, and require the same set.
//
// VALIDATES: SupportedTypes holds every kind the configuration names, and no
// other word.
// PREVENTS: a kind added to the schema that `show interface | limit type`
// refuses as unknown and the web interface pages do not offer.
func TestSupportedTypesAreTheSchemaKinds(t *testing.T) {
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	loopback, err := schema.Lookup(configRootInterface + "/" + zeTypeLoopback)
	if err != nil {
		t.Fatalf("lookup the loopback of %s: %v", configRootInterface, err)
	}
	if loopback.Kind() != config.NodeContainer {
		t.Fatalf("loopback is %T, want a container beside the lists", loopback)
	}
	kinds, err := configuredInterfaceKinds()
	if err != nil {
		t.Fatalf("read configured interface kinds: %v", err)
	}

	// A PPPoE client has its own command, `show interface pppoe-client`, and
	// its interface has the link type "ppp".
	const ownCommand = "pppoe-client"
	if !slices.Contains(kinds, ownCommand) {
		t.Errorf("the schema has no %s list, so the exception for it is stale: %v", ownCommand, kinds)
	}
	want := []string{zeTypeLoopback}
	for _, kind := range kinds {
		if kind != ownCommand {
			want = append(want, kind)
		}
	}
	slices.Sort(want)
	got := SupportedTypes()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("SupportedTypes() = %v, the schema names %v", got, want)
	}
}

// TestHasInterfaceTypeTellsAVLANByItsID asks which words find a VLAN whose backend
// reports another link type, as VPP does for its subinterface.
//
// VALIDATES: `vlan` and the link type reported both find it, and `ethernet` does not.
// PREVENTS: a VLAN with its parent's MAC listed as a physical port, or missed by `vlan`.
func TestHasInterfaceTypeTellsAVLANByItsID(t *testing.T) {
	info := &InterfaceInfo{Name: "port0.200", Type: "IF_API_TYPE_SUB", VlanID: 200, MAC: "02:00:00:00:00:01"}
	for wanted, want := range map[string]bool{"vlan": true, "VLAN": true, "IF_API_TYPE_SUB": true, "ethernet": false} {
		if got := HasInterfaceType(info, wanted); got != want {
			t.Errorf("HasInterfaceType(%q) = %v, want %v", wanted, got, want)
		}
	}
}
