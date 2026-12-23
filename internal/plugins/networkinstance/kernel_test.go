// Design: docs/architecture/cli/command-namespacing.md -- show network instance reads named instances from the kernel

package networkinstance

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// linksOf returns a reader of a kernel that holds links.
func linksOf(links ...kernelLink) kernelReader {
	return func(string) ([]kernelLink, error) { return links, nil }
}

// VALIDATES: AC-19, the rows: default lists the configured interfaces in no
// instance. A named instance lists what the kernel has in it, by the configured
// name of each device, and a link the config does not know by its device name. A
// member that did not join is in no row. An instance has the state failed when
// its device is missing, is not Ze's, or has another table.
// PREVENTS: a row that says active and lists the interfaces of the config while
// the kernel has none of it.
//
// MUTATION: in rows remove `state = stateFailed`, and blue, green and grey are
// active. In kernelInstances.interfaces remove the comparison of the table, and
// blue and green are active. Remove `name = configured`, and red lists eth0. In
// deviceWithMAC remove the stacked check or the master check, and two devices
// carry the address, so red lists eth3. In rows give `instances[i].Interfaces`
// in place of members, and red lists eth7.
func TestInstanceRowsWithInterfaces(t *testing.T) {
	mac := net.HardwareAddr{2, 0, 0, 0, 0, 1}
	unit := map[string]any{"100": map[string]any{"vlan-id": "100"}}
	root := map[string]any{"interface": map[string]any{"ethernet": map[string]any{
		"wan":  map[string]any{"os-name": "eth0", "unit": unit},
		"card": map[string]any{"mac": map[string]any{"match": "02:00:00:00:00:01"}, "unit": unit},
		"eth7": map[string]any{},
		"lan":  map[string]any{},
	}}}
	named, err := ni.NewRegistry([]ni.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"wan", "wan.100", "card", "card.100", "eth7"}},
		{Name: "blue", TableID: 1002},
		{Name: "green", TableID: 1003},
		{Name: "grey", TableID: 1004},
	})
	require.NoError(t, err)
	view, err := newInstanceView(named, root)
	require.NoError(t, err)
	view.kernel = linksOf(
		kernelLink{name: "red", index: 10, table: 1001},
		kernelLink{name: "blue", index: 11},
		kernelLink{name: "green", index: 12, table: 1999},
		kernelLink{name: "eth0", index: 2, master: 10},
		kernelLink{name: "eth0.100", index: 3, master: 10, stacked: true},
		kernelLink{name: "eth3", index: 4, master: 10, hardwareMAC: mac},
		kernelLink{name: "eth3.100", index: 5, master: 10, hardwareMAC: mac, stacked: true},
		kernelLink{name: "br0", index: 6, hardwareMAC: mac},
		kernelLink{name: "eth5", index: 7, master: 6},
		kernelLink{name: "tap0", index: 8, master: 10},
		kernelLink{name: "eth6", index: 9, master: 11},
		kernelLink{name: "eth7", index: 20},
	)

	rows, err := view.rows(nil)
	require.NoError(t, err)
	assert.Equal(t, []showNetworkInstanceRow{
		{Name: "default", TableID: 254, State: "active", Interfaces: []string{"lan"}},
		{Name: "blue", TableID: 1002, State: "failed", Interfaces: []string{}},
		{Name: "green", TableID: 1003, State: "failed", Interfaces: []string{}},
		{Name: "grey", TableID: 1004, State: "failed", Interfaces: []string{}},
		{Name: "red", TableID: 1001, State: "active", Interfaces: []string{"card", "card.100", "tap0", "wan", "wan.100"}},
	}, rows)

	t.Run("two devices with one address", func(t *testing.T) {
		kernel := newKernelInstances([]kernelLink{
			{name: "red", index: 10, table: 1001},
			{name: "eth3", index: 4, master: 10, hardwareMAC: mac},
			{name: "eth4", index: 5, hardwareMAC: mac},
		}, view.devices)
		members, present := kernel.interfaces(&ni.Instance{Name: "red", TableID: 1001})
		assert.True(t, present)
		assert.Equal(t, []string{"eth3"}, members, "no config says which device is card")
	})

	t.Run("kernel that does not answer", func(t *testing.T) {
		refused := errors.New("the kernel did not answer")
		asked := ""
		view.kernel = func(instance string) ([]kernelLink, error) {
			asked = instance
			return nil, refused
		}
		rows, err := view.rows([]sdk.PipeOperation{limit("name", "default")})
		require.NoError(t, err)
		assert.Len(t, rows, 1)
		assert.Empty(t, asked, "the row of default needs no kernel")

		rows, err = view.rows([]sdk.PipeOperation{limit("name", "red")})
		require.ErrorIs(t, err, refused, "an unread kernel is an error, not an instance with no interface")
		assert.Nil(t, rows)
		assert.Equal(t, "red", asked)
	})
}

// VALIDATES: AC-31, the plugin that does not run: a running config with a named
// instance is refused with the plugin and the command that says why it stopped. A
// `network` block with no instance and no `network` block answer default.
// PREVENTS: an answer of default alone on a router that has another instance.
//
// MUTATION: in showWithoutPlugin remove the return under namedInstanceInUse, and
// the first case answers rows.
func TestShowRefusesWithoutPlugin(t *testing.T) {
	refused := dispatchLine(t, newServerWithConfig(t, map[string]any{"network": map[string]any{
		"instance": map[string]any{"red": map[string]any{"table": "1001"}},
	}}), cmdShowNetworkInstance)
	assert.Equal(t, plugin.StatusError, refused.Status)
	assert.Contains(t, refused.Error, "plugin network-instance is not running, so the instances cannot be shown")
	assert.Contains(t, refused.Error, "network instance red")
	assert.Contains(t, refused.Error, "ze show doctor")

	for name, running := range map[string]map[string]any{
		"network block with no instance": {"network": map[string]any{}},
		"no network block":               {},
	} {
		t.Run(name, func(t *testing.T) {
			assert.JSONEq(t, defaultInstanceRows, dispatchShow(t, newServerWithConfig(t, running)))
		})
	}
}
