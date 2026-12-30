// Design: docs/architecture/cli/command-namespacing.md -- what a config with a network instance is refused for

package networkinstance

import (
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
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

// VALIDATES: AC-10: a correct named instance is accepted on Linux on every door,
// start included, with its name, table and interfaces kept in the tree. Another
// system refuses the same config, for the system, under a code that says the
// verdict is about this host.
// PREVENTS: a door that still refuses every named instance, a start that drops
// the block and runs, and a sweep on a Mac that calls a correct file wrong.
//
// MUTATION: in validateNetworkInstanceTree return refusedInstance(err) for the
// system refusal, and the code differs. Remove that refusal, and the darwin rows
// are accepted. Return an error at the end, and the linux rows are refused.
func TestNetworkInstanceAcceptedOnLinuxOnly(t *testing.T) {
	// zeSetup of cmd/ze registers the built-in codes; no init() does it for a test.
	diagnostic.RegisterBuiltinCodes()
	for _, tc := range []struct {
		name, text string
		want       []ni.Instance
	}{
		{"lowest table", "network { instance red { table 1000; } }", []ni.Instance{{Name: "red", TableID: 1000}}},
		{"highest table", "network { instance red { table 1999; } }", []ni.Instance{{Name: "red", TableID: 1999}}},
		{
			"two instances", "network { instance red { table 1001; } instance blue { table 1002; } }",
			[]ni.Instance{{Name: "blue", TableID: 1002}, {Name: "red", TableID: 1001}},
		},
		{
			"configured interface",
			"interface { backend kernel; ethernet eth0 { } } network { instance red { table 1001; interface [ eth0 ]; } }",
			[]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}},
		},
	} {
		for door, load := range configDoors {
			t.Run("linux/"+tc.name+"/"+door, func(t *testing.T) {
				registerKernelBackend(t)
				t.Cleanup(config.SetSchemaOSForTest("linux"))
				result, err := load(tc.text, "test.conf", nil)
				require.NoError(t, err)
				instances, err := ni.ParseMap(result.Tree.ToPluginMap())
				require.NoError(t, err)
				assert.Equal(t, tc.want, instances.Named())
			})
			t.Run("darwin/"+tc.name+"/"+door, func(t *testing.T) {
				registerKernelBackend(t)
				t.Cleanup(config.SetSchemaOSForTest("darwin"))
				_, err := load(tc.text, "test.conf", nil)
				require.ErrorIs(t, err, config.ErrCustomValidation)
				coded, ok := errors.AsType[*config.CodedError](err)
				require.True(t, ok, "want a refusal with a code, got %v", err)
				assert.Equal(t, "config-host-backend", coded.Code)
				require.NotNil(t, diagnostic.Lookup(coded.Code))
				assert.True(t, diagnostic.Lookup(coded.Code).HostVerdict)
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "want an operator refusal, got %v", err)
				first := tc.want[0].Name
				assert.Equal(t, "network instance "+first+": network instances need Linux", refusal.Problem())
				assert.Contains(t, refusal.Why(), "this host runs on darwin")
				assert.Equal(t, "run ze config validate on the Linux router this config is for, or delete network instance "+first, refusal.Fix())
			})
		}
	}
}

// VALIDATES: AC-2, R-1 and R-2: on every door a wrong instance is refused for
// what is wrong with it, on Linux and on another system, and also when a correct
// instance stands beside it.
// PREVENTS: a system refusal that hides a mistake, which the operator then meets
// on the router.
//
// MUTATION: in validateNetworkInstanceTree ask systemRefusal before
// ni.ParseMap, and the darwin rows get the system refusal.
func TestNetworkInstanceMistakeRefusedFirst(t *testing.T) {
	for _, tc := range []struct {
		name, text, problem, fix string
	}{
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
			for _, system := range []string{"linux", "darwin"} {
				t.Run(system+"/"+tc.name+"/"+door, func(t *testing.T) {
					t.Cleanup(config.SetSchemaOSForTest(system))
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
}

// VALIDATES: AC-3: a block a later version adds to an instance is an unknown
// field today, and the refusal names it and the keys an instance holds.
// PREVENTS: an instance that accepts a protocol block and runs none.
func TestNetworkInstancePrematureSubblocksRejected(t *testing.T) {
	gated := map[string]struct {
		statement string
		tag       string
	}{
		"bgp":                 {statement: "bgp { }", tag: "ze_bgp"},
		"ospf":                {statement: "ospf { }", tag: "ze_ospf"},
		"isis":                {statement: "isis { }", tag: "ze_isis"},
		"route-distinguisher": {statement: "route-distinguisher 65000:1;", tag: "ze_bgp"},
		"route-target":        {statement: "route-target 65000:1;", tag: "ze_bgp"},
	}
	for keyword, tc := range gated {
		for door, load := range configDoors {
			t.Run(keyword+"/"+door, func(t *testing.T) {
				_, err := load("network { instance red { table 1001; "+tc.statement+" } }", "test.conf", nil)
				require.Error(t, err)
				for _, named := range []string{keyword, tc.tag, "compiled without"} {
					assert.ErrorContains(t, err, named)
				}
			})
		}
	}
	ungatedOrUnknown := map[string]string{
		"static":     "static { }",
		"import":     "import blue;",
		"vrf-policy": "vrf-policy { }",
	}
	for keyword, statement := range ungatedOrUnknown {
		for door, load := range configDoors {
			t.Run(keyword+"/"+door, func(t *testing.T) {
				_, err := load("network { instance red { table 1001; "+statement+" } }", "test.conf", nil)
				require.Error(t, err)
				for _, named := range []string{keyword, ni.TableLeaf, ni.InterfaceLeaf} {
					assert.ErrorContains(t, err, named)
				}
				assert.NotContains(t, err.Error(), "build tag")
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
