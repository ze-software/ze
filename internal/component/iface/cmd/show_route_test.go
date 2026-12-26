package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// kernelRouteKeysBackend answers `show route` with two gatewayed routes on two
// interfaces and one connected route, which carries no gateway.
func kernelRouteKeysBackend() *stage4StubBackend {
	return &stage4StubBackend{routes: []iface.KernelRoute{
		{Destination: "10.0.0.0/8", NextHop: "192.0.2.2", Device: "eth0", Protocol: "bgp", Metric: 20, Family: "ipv4"},
		{Destination: "192.0.2.0/24", Device: "eth0", Protocol: "kernel", Family: "ipv4", Source: "192.0.2.1"},
		{Destination: "203.0.113.0/24", NextHop: "198.51.100.1", Device: "eth1", Protocol: "static", Metric: 5, Family: "ipv4"},
	}}
}

// showRouteJSON renders the `show route` answer through the pipe chain typed
// after `show route` and answers what `| json` prints.
func showRouteJSON(t *testing.T, raw []byte, chain string) string {
	t.Helper()
	_, render, refusal := command.ProcessPipesDefaultFormatChecked(cmdShowRoute+chain+" | json", "")
	require.Empty(t, refusal, "pipe chain %q refused", chain)
	return render(string(raw))
}

// showRouteShapedRows decodes the answer of a chain holding no row-shaping
// step: `| json` unwraps the single-key `routes` envelope, so it prints the
// rows as a bare list.
func showRouteShapedRows(t *testing.T, raw []byte, chain string) []map[string]any {
	t.Helper()
	out := showRouteJSON(t, raw, chain)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &rows), "pipe chain %q answered %s", chain, out)
	return rows
}

// showRouteSelectedRows decodes the answer of a chain holding a row-selection
// step: the chain records that step under `pipe` beside the `routes` rows, so
// `| json` prints an object (docs/architecture/api/json-format.md, "Response
// Format"; command.collectPipeMeta, command.injectPipeMeta). It answers the
// recorded steps and the rows.
func showRouteSelectedRows(t *testing.T, raw []byte, chain string) ([]map[string]string, []map[string]any) {
	t.Helper()
	out := showRouteJSON(t, raw, chain)
	var answer struct {
		Pipe   []map[string]string `json:"pipe"`
		Routes []map[string]any    `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), "pipe chain %q answered %s", chain, out)
	return answer.Pipe, answer.Routes
}

// TestShowRouteKernelRouteKeys verifies that a `show route` row names its
// prefix, gateway and egress interface `prefix`, `next-hop` and `interface`,
// the core row fields `show rib` and `show route lookup` use, and that the
// generic pipes act on those keys.
//
// VALIDATES: spec-show-rib-10-kernel-route-keys AC-1 (the answer keys, with
// `next-hop` absent from a connected route) and AC-2 (`| select` and `| where`
// on the new keys), through handleShowRoute over a stub backend.
// PREVENTS: the old keys `destination`, `nexthop` and `device` surviving in the
// answer, or a second spelling of the same field beside the new one.
func TestShowRouteKernelRouteKeys(t *testing.T) {
	installStage4StubBackend(t, kernelRouteKeysBackend())
	resp, err := handleShowRoute(nil, commandtest.Args())
	require.NoError(t, err)
	raw := marshalRespJSON(t, resp)

	t.Run("answer keys", func(t *testing.T) {
		var answer struct {
			Routes []map[string]any `json:"routes"`
		}
		require.NoError(t, json.Unmarshal(raw, &answer))
		require.Len(t, answer.Routes, 3)
		byPrefix := make(map[string]map[string]any, len(answer.Routes))
		for _, row := range answer.Routes {
			for _, retired := range []string{"destination", "nexthop", "device"} {
				assert.NotContains(t, row, retired, "a show route row must not carry %q: %v", retired, row)
			}
			for _, key := range []string{"prefix", "interface", "protocol", "metric", "family"} {
				assert.Contains(t, row, key, "a show route row must carry %q: %v", key, row)
			}
			prefix, ok := row["prefix"].(string)
			require.True(t, ok, "prefix must be a string: %v", row)
			byPrefix[prefix] = row
		}
		gatewayed := byPrefix["10.0.0.0/8"]
		require.NotNil(t, gatewayed)
		assert.Equal(t, "192.0.2.2", gatewayed["next-hop"])
		assert.Equal(t, "eth0", gatewayed["interface"])
		connected := byPrefix["192.0.2.0/24"]
		require.NotNil(t, connected)
		assert.NotContains(t, connected, "next-hop", "a connected route has no gateway")
		assert.Equal(t, "eth0", connected["interface"])
		assert.Equal(t, "192.0.2.1", connected["source"])
	})

	t.Run("select", func(t *testing.T) {
		rows := showRouteShapedRows(t, raw, " | select prefix next-hop interface")
		require.Len(t, rows, 3)
		for _, row := range rows {
			for key := range row {
				assert.Contains(t, []string{"prefix", "next-hop", "interface"}, key, "| select kept an unselected key: %v", row)
			}
			assert.Contains(t, row, "prefix")
			assert.Contains(t, row, "interface")
		}
	})

	t.Run("where", func(t *testing.T) {
		steps, rows := showRouteSelectedRows(t, raw, " | where interface == eth1")
		assert.Equal(t, []map[string]string{{"op": "where", "arg": "interface == eth1"}}, steps)
		require.Len(t, rows, 1)
		assert.Equal(t, "203.0.113.0/24", rows[0]["prefix"])
		assert.Equal(t, "198.51.100.1", rows[0]["next-hop"])
		assert.Equal(t, "eth1", rows[0]["interface"])
	})
}

// TestShowRouteDeclaredColumnsAndAddressFields verifies the two declarations
// that name the `show route` row keys besides the answer itself: the column
// order `| table` draws, and the address fields `| resolve` and `| origin`
// decorate. `show route lookup` keeps its own declaration, `destination`
// (the address the lookup asked about) included.
//
// VALIDATES: spec-show-rib-10-kernel-route-keys AC-5.
// PREVENTS: a declaration still naming `destination`, `nexthop` or `device`,
// which would leave the renamed fields undecorated and unordered.
func TestShowRouteDeclaredColumnsAndAddressFields(t *testing.T) {
	assert.Equal(t,
		[]command.ColumnOrder{{"prefix", "next-hop", "interface", "protocol", "metric", "family"}},
		command.ColumnsForCommand(cmdShowRoute))
	assert.Equal(t, []string{"prefix", "next-hop"}, command.AddressFieldsForCommand(cmdShowRoute))
	assert.Equal(t, []string{"destination", "next-hop"}, command.AddressFieldsForCommand(cmdShowRouteLookup))
}

// TestShowRoute_RegisteredWireMethod verifies the object-rooted `ze-iface:show-route`
// RPC is installed and the pre-reorg `ze-show:ip-route` / `ze-show:kernel-routes`
// methods are gone (the kernel FIB read is now `show route`).
func TestShowRoute_RegisteredWireMethod(t *testing.T) {
	foundRoute := false
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		switch r.WireMethod {
		case "ze-iface:show-route":
			require.NotNil(t, r.Handler, "ze-iface:show-route handler must not be nil")
			foundRoute = true
		case "ze-show:ip-route", "ze-show:kernel-routes":
			t.Errorf("retired wire method %q is still registered after the object-rooting reorg", r.WireMethod)
		}
	}
	require.True(t, foundRoute, "ze-iface:show-route not registered via pluginserver.RegisterRPCs")
}

// TestHandleShowRoute_DispatchShape verifies the handler dispatches to the
// backend and wraps the result under the `routes` key.
func TestHandleShowRoute_DispatchShape(t *testing.T) {
	resp, err := handleShowRoute(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)

	if resp.Status == plugin.StatusError {
		msg := resp.Error
		assert.True(t,
			strings.Contains(msg, "no backend") ||
				strings.Contains(msg, "ListKernelRoutes") ||
				strings.Contains(msg, "route"),
			"error should name the missing capability: %q", msg,
		)
		return
	}

	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "Data should be map[string]any, got %T", resp.Data)
	_, hasRoutes := data["routes"]
	assert.True(t, hasRoutes, "response should carry the routes key")
}

// The prefix of `| limit prefix` is judged by its route-prefix kind before the
// handler runs, and a word typed after the command (`limit <n>` included) by
// the dispatcher's CanonicalLine: tail_judgment_test.go proves both. A flag
// such as `--limit` passes CanonicalLine unchanged
// and is refused by the daemon dispatcher before the handler runs:
// TestShowRouteDashLimitRefusedByTheDispatcher proves it.

// TestHandleShowRoute_LimitParsing verifies `| first <n>` rejects missing,
// non-positive, or non-numeric values.
func TestHandleShowRoute_LimitParsing(t *testing.T) {
	badPipe := [][]string{
		{},      // missing value
		{"0"},   // zero
		{"-5"},  // negative
		{"abc"}, // not a number
	}
	for _, args := range badPipe {
		resp, err := handleShowRoute(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpFirst, Args: args},
		}))
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status, "first args=%v should reject", args)
	}
}
