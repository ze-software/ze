// Design: docs/architecture/cli/command-namespacing.md -- what a config with a network instance is refused for

package networkinstance

import (
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// configDoors are the loads that judge a whole config: strict, start, doctor.
var configDoors = map[string]func(string, string, []string) (*config.LoadConfigResult, error){
	"LoadConfig":         config.LoadConfig,
	"LoadConfigForStart": config.LoadConfigForStart,
	"ReadConfig":         config.ReadConfig,
}

// VALIDATES: AC-2, R-1 and R-2: a correct named instance is refused as
// unsupported on every door, start included, and a wrong one is refused for
// what is wrong with it first.
// PREVENTS: a start that drops the block and runs, and a refusal that hides a
// mistake the operator meets again in a later version.
func TestNetworkInstancePhasedRefusal(t *testing.T) {
	const unsupported = ": named network instances are not supported in this version of Ze"
	for _, tc := range []struct {
		name, text, problem, fix string
	}{
		{
			"lowest table", "network { instance red { table 1000; } }",
			"network instance red" + unsupported, "delete network instance red",
		},
		{
			"highest table", "network { instance red { table 1999; } }",
			"network instance red" + unsupported, "delete network instance red",
		},
		{
			"first name of two", "network { instance red { table 1001; } instance blue { table 1002; } }",
			"network instance blue" + unsupported, "delete network instance blue",
		},
		{
			"configured interface",
			"interface { ethernet eth0 { } } network { instance red { table 1001; interface [ eth0 ]; } }",
			"network instance red" + unsupported, "delete network instance red",
		},
		{
			"interface in two instances",
			"interface { ethernet eth0 { } } network { instance blue { table 1001; interface [ eth0 ]; } instance red { table 1002; interface [ eth0 ]; } }",
			`network instance red: interface "eth0" already belongs to network instance blue`,
			"delete network instance red interface eth0",
		},
		{
			"reserved name beside a correct instance",
			"network { instance blue { table 1001; } instance lo { table 1002; } }",
			`network instance "lo": the name is reserved`, "delete network instance lo",
		},
	} {
		for door, load := range configDoors {
			t.Run(tc.name+"/"+door, func(t *testing.T) {
				_, err := load(tc.text, "test.conf", nil)
				require.ErrorIs(t, err, config.ErrCustomValidation)
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "want an operator refusal, got %v", err)
				assert.Equal(t, tc.problem, refusal.Problem())
				assert.Equal(t, tc.fix, refusal.Fix())
			})
		}
	}
}

// VALIDATES: AC-3: a block a later version adds to an instance is an unknown
// field today, and the refusal names it and the keys an instance holds.
// PREVENTS: an instance that accepts a protocol block and runs none.
func TestNetworkInstancePrematureSubblocksRejected(t *testing.T) {
	for keyword, statement := range map[string]string{
		"bgp":                 "bgp { }",
		"ospf":                "ospf { }",
		"isis":                "isis { }",
		"static":              "static { }",
		"import":              "import blue;",
		"route-distinguisher": "route-distinguisher 65000:1;",
		"route-target":        "route-target 65000:1;",
	} {
		for door, load := range configDoors {
			t.Run(keyword+"/"+door, func(t *testing.T) {
				_, err := load("network { instance red { table 1001; "+statement+" } }", "test.conf", nil)
				require.Error(t, err)
				for _, named := range []string{keyword, ni.TableLeaf, ni.InterfaceLeaf} {
					assert.ErrorContains(t, err, named)
				}
			})
		}
	}
}

// VALIDATES: AC-1 and R-4: the names refused as interface names are the names
// the `configured-interface` source offers, for every child of `interface` in
// the schema, and for a kind another module adds.
// PREVENTS: a new interface kind whose names an instance may take.
func TestInterfaceKindsMatchConfiguredInterfaceSource(t *testing.T) {
	t.Run("shipped schema", assertCollisionsMatchSource)
	t.Run("added kind", func(t *testing.T) {
		t.Cleanup(yangtest.UseModule(t, "ze-probe-instance-kind.yang", `module ze-probe-instance-kind {
    yang-version 1.1;
    namespace "urn:ze:probe:instance-kind";
    prefix probe;
    import ze-iface-conf { prefix iface; }
    import ze-extensions { prefix ze; }
    augment "/iface:interface" {
        list probe-port {
            key "name";
            description "An interface kind added for the network-instance test.";
            ze:help "Test interface kind.";
            leaf name {
                type string;
                description "The declared test interface name.";
                ze:help "Test interface name.";
            }
        }
    }
}`))
		kinds, err := interfaceKinds()
		require.NoError(t, err)
		require.Contains(t, kinds, "probe-port")
		assertCollisionsMatchSource(t)
	})
}

// assertCollisionsMatchSource writes one entry under every child of the
// `interface` container, list or not, and compares the two sets of names.
func assertCollisionsMatchSource(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	node, err := schema.Lookup(interfaceSection)
	require.NoError(t, err)
	container, ok := node.(*config.ContainerNode)
	require.True(t, ok, "interface schema node is %T", node)

	section := make(map[string]any)
	var candidates []string
	for i, child := range container.Children() {
		name := "p" + strconv.Itoa(i)
		section[child] = map[string]any{name: map[string]any{
			"peer": name + "peer",
			"unit": map[string]any{"7": map[string]any{"vlan-id": "7"}},
		}}
		candidates = append(candidates, name, name+"peer", name+".7")
	}
	root := map[string]any{
		interfaceSection: section,
		ni.ConfigRoot:    map[string]any{ni.InstanceListKey: map[string]any{"red": map[string]any{ni.TableLeaf: "1001"}}},
	}

	validator, err := config.YANGValidator()
	require.NoError(t, err)
	offered := validator.ReferenceInstances(root, []string{ni.ConfigRoot, ni.InstanceListKey, "red", ni.InterfaceLeaf})
	require.NotEmpty(t, offered)

	kinds, err := interfaceKinds()
	require.NoError(t, err)
	var refused []string
	for _, name := range candidates {
		registry, err := ni.NewRegistry([]ni.Instance{{Name: name, TableID: 1001}})
		require.NoError(t, err)
		if ni.ValidateInterfaceCollisions(registry, root, kinds) != nil {
			refused = append(refused, name)
		}
	}
	assert.ElementsMatch(t, offered, refused)
}
