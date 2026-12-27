// Design: docs/features/interfaces.md -- Interface-kind registry: cross-connect

package iface

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

const crossConnectText = `interface { backend kernel; cross-connect rb { port rb-red { unit 0 { ipv4 { address [ 192.0.2.1/30 ]; } } } port rb-blue { } } }`

// crossConnectSection answers an interface section with the given entry as cross-connect rb.
func crossConnectSection(entry string) string {
	return `{"interface":{"backend":"kernel","cross-connect":{"rb":` + entry + `}}}`
}

// VALIDATES: spec-vrf-3-linux-instances AC-15, on every door: a config with a
// cross-connect loads, a start included, and the component reads it.
// PREVENTS: a door that still refuses what the others accept.
//
// MUTATION: make parseCrossConnect refuse every entry, and the component refuses.
// Register a tree validator that refuses the list again, and each load does.
func TestCrossConnectIsAcceptedOnEveryDoor(t *testing.T) {
	registerKernelBackend(t)
	for door, load := range map[string]func(string, string, []string) (*config.LoadConfigResult, error){
		"LoadConfig":         config.LoadConfig,
		"LoadConfigForStart": config.LoadConfigForStart,
		"ReadConfig":         config.ReadConfig,
	} {
		t.Run(door, func(t *testing.T) {
			loaded, err := load(crossConnectText, "test.conf", nil)
			require.NoError(t, err)
			require.NotNil(t, loaded)
		})
	}
	t.Run("interface component", func(t *testing.T) {
		cfg, err := parseIfaceConfig(crossConnectSection(`{"port":{"rb-red":{},"rb-blue":{}}}`))
		require.NoError(t, err)
		require.Len(t, cfg.CrossConnect, 1)
	})
}

// VALIDATES: the two ports are interfaces of the config, each with its units, its
// config path and the one MTU of the pair. Ze makes both, the second one with the
// first, and the name of the entry is no interface.
// PREVENTS: a port that a member list, a bridge or the prune does not know, and an
// interface called rb that nobody makes.
//
// MUTATION: drop port.MTU from parseCrossConnect, Entries or DesiredManaged from the
// kind, or its FurtherDevices, and the assertion of that name fails.
func TestCrossConnectKind(t *testing.T) {
	cfg, err := parseIfaceConfig(crossConnectSection(`{"mtu":"9000","port":{
		"rb-red":{"unit":{"0":{"ipv4":{"address":"192.0.2.1/30"}},"100":{"vlan-id":"100","ipv4":{"address":"198.51.100.1/30"}}}},
		"rb-blue":{}}}`))
	require.NoError(t, err)

	entries := allIfaceEntries(cfg)
	require.Len(t, entries, 2)
	assert.Equal(t, "rb-blue", entries[0].Name)
	assert.Equal(t, "rb-red", entries[1].Name)
	assert.Equal(t, "interface cross-connect rb port rb-red", entries[1].path)
	assert.Len(t, entries[1].Units, 2)
	assert.Equal(t, []int{9000, 9000}, []int{entries[0].MTU, entries[1].MTU})

	addrs, managed, _ := cfg.desiredState(nil)
	assert.Equal(t, map[string]bool{"rb-red": true, "rb-blue": true, "rb-red.100": true}, managed)
	assert.Equal(t, []string{"192.0.2.1/30"}, addrs["rb-red"])
	assert.Equal(t, []string{"198.51.100.1/30"}, addrs["rb-red.100"])

	assert.Equal(t, zeTypeCrossConnect, cfg.ifaceType("rb-red"))
	assert.Empty(t, cfg.ifaceType("rb"))
	assert.False(t, ifaceTypeSupportsOperations(zeTypeCrossConnect))
	assert.Equal(t, []furtherDevice{{name: "rb-red", maker: "rb-blue"}}, cfg.furtherDevices())
}

// VALIDATES: a cross-connect with one active port or three, a port with a name of no
// device and a port with the name of another interface are refused, with the config
// path and the command that repairs it.
// PREVENTS: half a link, and two entries that share one device.
//
// MUTATION: drop the test of the port count, ValidateIfaceName or DuplicateNames, and
// the case of that name is accepted.
func TestCrossConnectRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ section, problem, fix string }{
		"one port": {crossConnectSection(`{"port":{"rb-red":{}}}`), "interface cross-connect rb: it has 1 active ports, and it needs two",
			"set interface cross-connect rb port <name of the other port>"},
		"three ports": {crossConnectSection(`{"port":{"a":{},"b":{},"c":{}}}`), "interface cross-connect rb: it has 3 active ports, and it needs two",
			"delete interface cross-connect rb port c"},
		"no device name": {crossConnectSection(`{"port":{"a":{},"b/c":{}}}`), "the name of a port is no interface name",
			"delete interface cross-connect rb port b/c"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseIfaceConfig(tc.section)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Contains(t, refusal.Problem(), tc.problem)
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
	_, err := parseIfaceConfig(`{"interface":{"dummy":{"a":{}},"cross-connect":{"rb":{"port":{"a":{},"b":{}}}}}}`)
	require.ErrorContains(t, err, `interface name "a" appears as both dummy and cross-connect rb port`)
}

// VALIDATES: a config with no cross-connect has none.
// PREVENTS: a parser that refuses an empty list.
//
// MUTATION: refuse an empty list in the Parse of the kind.
func TestCrossConnectAbsentIsAccepted(t *testing.T) {
	cfg, err := parseIfaceConfig(`{"interface":{"cross-connect":{}}}`)
	require.NoError(t, err)
	assert.Empty(t, cfg.CrossConnect)
}

// VALIDATES: the schema states exactly two ports for a cross-connect, and that
// it supports the kernel and vpp backends.
// PREVENTS: a third port, or a port with no other end, once Ze creates them.
func TestCrossConnectSchema(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	node, err := schema.Lookup(configRootInterface + "/" + zeTypeCrossConnect)
	require.NoError(t, err)
	list, ok := node.(*config.ListNode)
	require.True(t, ok, "cross-connect is %T, want a list", node)
	assert.Equal(t, []string{"kernel", "vpp"}, list.Backend)
	require.NotNil(t, list.Get("port"))
	assert.Equal(t, config.NodeList, list.Get("port").Kind())

	validator, err := config.YANGValidator()
	require.NoError(t, err)
	ports := func(names ...string) map[string]any {
		entries := make(map[string]any, len(names))
		for _, name := range names {
			entries[name] = map[string]any{}
		}
		return map[string]any{zeTypeCrossConnect: map[string]any{"rb": map[string]any{"port": entries}}}
	}
	assert.Empty(t, validator.ValidateTreeAllModules(configRootInterface, ports("a", "b")))
	assert.NotEmpty(t, validator.ValidateTreeAllModules(configRootInterface, ports("a")))
	assert.NotEmpty(t, validator.ValidateTreeAllModules(configRootInterface, ports("a", "b", "c")))
}

// VALIDATES: `show interface | limit type cross-connect` answers the ports of the configured
// cross-connects, alone and with a name, and leaves out a veth of the operator. The kernel
// calls both a veth, so `limit type veth` still answers each.
// PREVENTS: an empty answer for a type that the refusal of an unknown word offers.
//
// MUTATION: make hasShownType answer HasInterfaceType alone, and cross-connect has no port.
// Remove the EqualFold test, and each port is of every type.
func TestShowInterfaceFindsCrossConnectPorts(t *testing.T) {
	cfg, err := parseIfaceConfig(crossConnectSection(`{"port":{"rb-red":{},"rb-blue":{}}}`))
	require.NoError(t, err)
	links := map[string]fakeIface{}
	for _, name := range []string{"rb-red", "rb-blue", "other"} {
		links[name] = fakeIface{name: name, linkType: "veth", mac: "02:00:00:00:00:01"}
	}
	useAsRunning(t, &fakeBackend{ifaces: links}, cfg)

	names := func(limits ...[]string) []string {
		t.Helper()
		ops := make([]command.PipeOperation, 0, len(limits))
		for _, args := range limits {
			ops = append(ops, command.PipeOperation{Name: "limit", Args: args})
		}
		query, refusal := NewShowInterfaceQuery(ops)
		require.Nil(t, refusal)
		found, refusal := query.matched()
		require.Nil(t, refusal)
		var answer []string
		for i := range found {
			answer = append(answer, found[i].Name)
		}
		return answer
	}
	assert.ElementsMatch(t, []string{"rb-red", "rb-blue"}, names([]string{"type", "cross-connect"}))
	assert.Equal(t, []string{"rb-red"}, names([]string{"type", "cross-connect"}, []string{"name", "rb-red"}))
	assert.ElementsMatch(t, []string{"rb-red", "rb-blue", "other"}, names([]string{"type", "veth"}))
	assert.Empty(t, names([]string{"type", "bridge"}))
}
