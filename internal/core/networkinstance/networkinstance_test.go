// Design: docs/architecture/cli/command-namespacing.md -- names, tables and interfaces of a network instance

package networkinstance

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// requireRefusal asserts that err is an operator refusal whose problem holds
// problem, whose why holds why, and whose fix is fix.
func requireRefusal(t *testing.T, err error, problem, why, fix string) {
	t.Helper()
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "want an operator refusal, got %v", err)
	assert.Contains(t, refusal.Problem(), problem)
	assert.Contains(t, refusal.Why(), why)
	assert.Equal(t, fix, refusal.Fix())
}

// VALIDATES: AC-1, a name is 1 to 15 bytes of the node-name characters and is
// not default, all or lo.
// PREVENTS: a named instance whose Linux device cannot be created, or whose
// name a command reads as something else.
func TestValidateName(t *testing.T) {
	for _, name := range []string{"r", "red", "_red", "9red", "red-1.a_b", "Default", "loop", strings.Repeat("a", 15)} {
		assert.NoError(t, ValidateName(name), "name %q", name)
	}
	refused := []struct {
		name, problem, why, fix string
	}{
		{"default", `"default": the name is reserved`, "always provides", "delete network instance default"},
		{"all", `"all": the name is reserved`, "every network instance", "delete network instance all"},
		{"lo", `"lo": the name is reserved`, "device named lo", "delete network instance lo"},
		{"", "the name is empty", "needs a name", `delete network instance ""`},
		{strings.Repeat("a", 16), "the name is too long", "16 bytes", "delete network instance " + strings.Repeat("a", 16)},
		{"-red", "cannot use", "starts with a letter", "delete network instance -red"},
		{".red", "cannot use", "starts with a letter", "delete network instance .red"},
		{"a/b", "cannot use", "letters, digits", "delete network instance a/b"},
		{"a b", "cannot use", "letters, digits", `delete network instance "a b"`},
		{"r\u00e9d", "cannot use", "letters, digits", "delete network instance r\u00e9d"},
		{"a..b", "cannot use", "two dots", "delete network instance a..b"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			requireRefusal(t, ValidateName(tc.name), tc.problem, tc.why, tc.fix)
		})
	}
}

// VALIDATES: AC-1, a table ID is in iprule.VRFTables, 1000 to 1999.
// PREVENTS: an instance writing its routes to a table another part of Ze, or
// the kernel, owns.
func TestValidateTableID(t *testing.T) {
	for _, id := range []uint32{1000, 1001, 1999} {
		assert.NoError(t, ValidateTableID("red", id), "table %d", id)
	}
	for id, problem := range map[uint32]string{
		0:          "table 0 is outside",
		254:        "table 254 is outside",
		999:        "table 999 is outside",
		2000:       "table 2000 is outside",
		4294967295: "table 4294967295 is outside",
	} {
		requireRefusal(t, ValidateTableID("red", id), "network instance red: "+problem+" 1000 to 1999",
			"1000 to 1999", "set network instance red table <unused ID from 1000 to 1999>")
	}
}

// VALIDATES: a route names the main table, 254, or a table of
// iprule.VRFTables, 1000 to 1999.
// PREVENTS: a route in the kernel's local table, in a table another part of Ze
// owns, or in no table at all.
func TestValidateRouteTable(t *testing.T) {
	for _, id := range []uint32{254, 1000, 1001, 1999} {
		assert.NoError(t, ValidateRouteTable(id), "table %d", id)
	}
	for id, problem := range map[uint32]string{
		0:          "route table 0 is not",
		253:        "route table 253 is not",
		255:        "route table 255 is not",
		999:        "route table 999 is not",
		2000:       "route table 2000 is not",
		3000:       "route table 3000 is not",
		4294967295: "route table 4294967295 is not",
	} {
		requireRefusal(t, ValidateRouteTable(id), problem, "main table, 254, or to a network instance table, 1000 to 1999",
			"name table 254 for the main table, or the table of a network instance, 1000 to 1999")
	}
}

// VALIDATES: AC-1, a table or an interface belongs to one instance, and a
// config that declares no named instance answers the default one.
// PREVENTS: two instances sharing routes or an interface, and a value of the
// wrong shape read as "no instance".
func TestParseConfigValidation(t *testing.T) {
	t.Run("no named instance", func(t *testing.T) {
		for _, data := range []string{`{}`, `{"network":{}}`, `{"network":{"instance":{}}}`} {
			registry, err := ParseConfig(data)
			require.NoError(t, err, data)
			assert.Empty(t, registry.Named(), data)
			assert.Equal(t, []Instance{{Name: "default", TableID: 254}}, registry.Instances(), data)
		}
	})

	t.Run("named instances", func(t *testing.T) {
		registry, err := ParseConfig(`{"network":{"instance":{
			"red":{"table":"1999","interface":["eth1.20","eth0"]},
			"blue":{"table":"1000","interface":"eth2"}}}}`)
		require.NoError(t, err)
		assert.Equal(t, []Instance{
			{Name: "default", TableID: 254},
			{Name: "blue", TableID: 1000, Interfaces: []string{"eth2"}},
			{Name: "red", TableID: 1999, Interfaces: []string{"eth0", "eth1.20"}},
		}, registry.Instances())
	})

	const setRed = "set network instance red table <unused ID from 1000 to 1999>"
	refused := []struct {
		name, instances, problem, why, fix string
	}{
		{"reserved name", `{"all":{"table":"1000"}}`, "reserved", "every network instance", "delete network instance all"},
		{"no table", `{"red":{}}`, "no usable table ID", "1000 to 1999", setRed},
		{"table is no number", `{"red":{"table":"main"}}`, "no usable table ID", "1000 to 1999", setRed},
		{"table below", `{"red":{"table":"999"}}`, "table 999 is outside", "1000 to 1999", setRed},
		{"table above", `{"red":{"table":"2000"}}`, "table 2000 is outside", "1000 to 1999", setRed},
		{"table negative", `{"red":{"table":"-1"}}`, "table -1 is outside", "1000 to 1999", setRed},
		{"table wraps to 1000", `{"red":{"table":"4294968296"}}`, "table 4294968296 is outside", "1000 to 1999", setRed},
		{
			"duplicate table", `{"blue":{"table":"1001"},"red":{"table":"1001"}}`,
			"network instance red: table 1001 already belongs to network instance blue", "share their routes", setRed,
		},
		{
			"duplicate interface",
			`{"blue":{"table":"1001","interface":["eth0","eth1.20"]},"red":{"table":"1002","interface":"eth1.20"}}`,
			`network instance red: interface "eth1.20" already belongs to network instance blue`,
			"one network instance", "delete network instance red interface eth1.20",
		},
		{
			"duplicate name", `{"red":{"table":"1001"},"red#2":{"!list-key":["red"],"table":"1002"}}`,
			"network instance red: the name is declared twice", "one definition", "delete network instance red",
		},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			registry, err := ParseConfig(`{"network":{"instance":` + tc.instances + `}}`)
			assert.Nil(t, registry)
			requireRefusal(t, err, tc.problem, tc.why, tc.fix)
		})
	}

	t.Run("wrong shape", func(t *testing.T) {
		for _, data := range []string{`{`, `{"network":"red"}`, `{"network":{"instance":["red"]}}`, `{"network":{"instance":{"red":"1001"}}}`} {
			_, err := ParseConfig(data)
			assert.Error(t, err, data)
		}
	})
}

// VALIDATES: AC-1 and R-4, an instance name collides with a list entry, a veth
// peer end and an <entry>.<vlan-id> unit.
// PREVENTS: two devices of one name, and a loopback unit read as an interface.
func TestValidateInterfaceCollisions(t *testing.T) {
	const interfaces = `{"interface":{
		"ethernet":{"eth0":{"unit":{"cust":{"vlan-id":"100"},"plain":{}}}},
		"veth":{"v0":{"peer":"v1"}},
		"loopback":{"unit":{"red":{}}}}}`
	var root map[string]any
	require.NoError(t, json.Unmarshal([]byte(interfaces), &root))
	kinds := []string{"veth", "ethernet", "bridge"}

	for name, path := range map[string]string{
		"eth0":     "interface ethernet eth0 creates",
		"eth0.100": "interface ethernet eth0 unit cust creates",
		"v0":       "interface veth v0 creates",
		"v1":       "interface veth v0 peer creates",
	} {
		registry, err := NewRegistry([]Instance{{Name: name, TableID: 1000}})
		require.NoError(t, err)
		requireRefusal(t, ValidateInterfaceCollisions(registry, root, kinds),
			"network instance "+name+": an interface has the same name", path, "delete network instance "+name)
	}

	for _, name := range []string{"red", "unit", "eth0.cust", "eth0.plain", "loopback"} {
		registry, err := NewRegistry([]Instance{{Name: name, TableID: 1000}})
		require.NoError(t, err)
		assert.NoError(t, ValidateInterfaceCollisions(registry, root, kinds), "name %q", name)
		assert.NoError(t, ValidateInterfaceCollisions(registry, map[string]any{}, kinds), "name %q, no interface", name)
	}
	assert.NoError(t, ValidateInterfaceCollisions(nil, root, kinds))
}

func TestRemovedOrTableChangedInstances(t *testing.T) {
	// VALIDATES: RemovedOrTableChangedInstances detects deleted and table-rebound
	// named instances, preserves running TableID/Interfaces, excludes unchanged
	// named instances and default, and rejects invalid instance shapes.
	// PREVENTS: spurious instance drain on unchanged VRFs or missing teardown
	// when a VRF's kernel table ID changes in place.
	running := map[string]any{
		"network": map[string]any{
			"instance": map[string]any{
				"blue": map[string]any{
					"table":     "1001",
					"interface": []any{"eth1"},
				},
				"green": map[string]any{
					"table":     "1002",
					"interface": []any{"eth2", "eth3"},
				},
				"red": map[string]any{
					"table":     "1003",
					"interface": []any{"eth4"},
				},
			},
		},
	}
	candidate := map[string]any{
		"network": map[string]any{
			"instance": map[string]any{
				"blue": map[string]any{
					"table":     "1001",
					"interface": []any{"eth1", "eth5"},
				},
				"green": map[string]any{
					"table":     "1020",
					"interface": []any{"eth2"},
				},
			},
		},
	}

	got, err := RemovedOrTableChangedInstances(running, candidate)
	require.NoError(t, err)
	assert.Equal(t, []string{"green", "red"}, InstanceNames(got))
	assert.Equal(t, []Instance{
		{Name: "green", TableID: 1002, Interfaces: []string{"eth2", "eth3"}},
		{Name: "red", TableID: 1003, Interfaces: []string{"eth4"}},
	}, got)

	same, err := RemovedOrTableChangedInstances(running, running)
	require.NoError(t, err)
	assert.Empty(t, same)
	assert.Nil(t, InstanceNames(same))

	empty, err := RemovedOrTableChangedInstances(nil, candidate)
	require.NoError(t, err)
	assert.Empty(t, empty)

	allRemoved, err := RemovedOrTableChangedInstances(running, map[string]any{})
	require.NoError(t, err)
	assert.Equal(t, []string{"blue", "green", "red"}, InstanceNames(allRemoved))

	_, err = RemovedOrTableChangedInstances(running, map[string]any{
		"network": map[string]any{
			"instance": map[string]any{
				"default": map[string]any{"table": "1001"},
			},
		},
	})
	require.Error(t, err)
}
