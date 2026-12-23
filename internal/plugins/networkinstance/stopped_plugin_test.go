// Design: docs/architecture/cli/command-namespacing.md -- the show command of a plugin that does not run
// Related: interfaces_test.go -- the router with no named instance, and the web-only process

package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/plugin"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: spec-vrf-3-linux-instances AC-31 -- the plugin does not run and the running
// config has a named instance: `show network instance` is refused, says which instance the
// config has, and gives a command to go on with. A filter does not get around it, not even one
// for the default instance. A `network` block that holds no instance is no reason to refuse.
// PREVENTS: an answer of `default` alone, which says that the router has no other instance.
//
// MUTATION: remove the `if use.InUse` block of showWithoutPlugin, and each line is answered
// with a row or with "no network instance is named". Refuse on the `network` block and not
// on its instances, and the last two are refused.
func TestShowNetworkInstanceRefusedWithoutItsPlugin(t *testing.T) {
	withRed := map[string]any{ni.ConfigRoot: map[string]any{ni.InstanceListKey: map[string]any{
		"red": map[string]any{"table": "1001"},
	}}}
	for _, line := range []string{
		cmdShowNetworkInstance,
		cmdShowNetworkInstance + " red",
		cmdShowNetworkInstance + " default",
		cmdShowNetworkInstance + " | limit table 254",
	} {
		response := dispatchLine(t, newServerWithConfig(t, withRed), line)
		assert.Equal(t, plugin.StatusError, response.Status, line)
		assert.Nil(t, response.Data, line)
		for _, part := range []string{
			"plugin network-instance is not running, so the instances cannot be shown",
			"the running config has network instance red",
			"ze show doctor",
		} {
			assert.Contains(t, response.Error, part, line)
		}
	}

	for name, network := range map[string]any{
		"an empty block": map[string]any{},
		"an empty list":  map[string]any{ni.InstanceListKey: map[string]any{}},
	} {
		server := newServerWithConfig(t, map[string]any{ni.ConfigRoot: network})
		assert.JSONEq(t, defaultInstanceRows, dispatchShow(t, server), name)
	}
}
