// Design: docs/architecture/cli/command-namespacing.md -- show network instance

package networkinstance

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func limit(args ...string) sdk.PipeOperation {
	return sdk.PipeOperation{Name: pipeOpLimit, Args: args}
}

// VALIDATES: AC-4: the answer keeps the contract its declaration states, each
// `| limit` form narrows it, and a value no instance has is refused with the
// values that exist.
// PREVENTS: a mistyped name or table answered with an empty list, and a filter
// that a router without the plugin ignores.
func TestShowNetworkInstancePayloadContract(t *testing.T) {
	named, err := ni.NewRegistry([]ni.Instance{
		{Name: "red", TableID: 1999},
		{Name: "blue", TableID: 1000, Interfaces: []string{"eth2", "eth1"}},
	})
	require.NoError(t, err)
	view := instanceView{instances: named, unassigned: []string{"eth0"}, kernel: linksOf(
		kernelLink{name: "red", index: 11, table: 1999},
		kernelLink{name: "blue", index: 10, table: 1000},
		kernelLink{name: "eth2", index: 3, master: 10},
		kernelLink{name: "eth1", index: 2, master: 10},
	)}
	const (
		defaultRow = `{"name":"default","table-id":254,"state":"active","interfaces":["eth0"]}`
		blueRow    = `{"name":"blue","table-id":1000,"state":"active","interfaces":["eth1","eth2"]}`
		redRow     = `{"name":"red","table-id":1999,"state":"active","interfaces":[]}`
	)

	for _, tc := range []struct {
		name string
		view instanceView
		pipe []sdk.PipeOperation
		rows string
	}{
		{"default alone", instanceView{}, nil, defaultInstanceRows},
		{"every instance", view, nil, `[` + defaultRow + `,` + blueRow + `,` + redRow + `]`},
		{"name", view, []sdk.PipeOperation{limit("name", "red")}, `[` + redRow + `]`},
		{"main table", view, []sdk.PipeOperation{limit("table", "254")}, `[` + defaultRow + `]`},
		{"lowest named table", view, []sdk.PipeOperation{limit("table", "1000")}, `[` + blueRow + `]`},
		{"highest named table", view, []sdk.PipeOperation{limit("table", "1999")}, `[` + redRow + `]`},
		{"name and table", view, []sdk.PipeOperation{limit("name", "red"), limit("table", "1999")}, `[` + redRow + `]`},
		{"name and table of two instances", view, []sdk.PipeOperation{limit("name", "red"), limit("table", "1000")}, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, rows, err := tc.view.handleCommand(cmdShowNetworkInstance, tc.pipe)
			require.NoError(t, err)
			assert.Equal(t, rpc.StatusDone, status)
			document, err := json.Marshal(rows)
			require.NoError(t, err)
			assert.JSONEq(t, tc.rows, string(document))
			commandtest.AssertCommandPayloadContract(t, cmdShowNetworkInstance, document)
		})
	}

	const (
		names  = "the network instances are default, blue, red"
		tables = "the tables of the network instances are 254, 1000, 1999"
		keys   = "the keys are name and table"
	)
	refusals := []struct {
		name              string
		registry          *ni.Registry
		pipe              []sdk.PipeOperation
		problem, why, fix string
	}{
		{"unknown name", named, []sdk.PipeOperation{limit("name", "rde")}, `no network instance is named "rde"`, names, cmdShowNetworkInstance},
		{"unknown name, default alone", nil, []sdk.PipeOperation{limit("name", "red")}, `no network instance is named "red"`, "the network instances are default", cmdShowNetworkInstance},
		{"unknown table, default alone", nil, []sdk.PipeOperation{limit("table", "1001")}, "no network instance uses table 1001", "the tables of the network instances are 254", cmdShowNetworkInstance},
		{"unknown key", named, []sdk.PipeOperation{limit("state", "active")}, `unknown limit key "state"`, keys, fixShowLimit},
		{"key without value", named, []sdk.PipeOperation{limit("name")}, "limit needs a key and a value", keys, fixShowLimit},
		{"empty name", named, []sdk.PipeOperation{limit("name", "")}, "limit name has an empty value", "every network instance has a name", fixShowLimit},
		{"repeated name", named, []sdk.PipeOperation{limit("name", "red"), limit("name", "blue")}, `repeated limit key "name"`, "each key takes one value", fixShowLimit},
		{"repeated table", named, []sdk.PipeOperation{limit("table", "0"), limit("table", "254")}, `repeated limit key "table"`, "each key takes one value", fixShowLimit},
		{"table that is no number", named, []sdk.PipeOperation{limit("table", "main")}, `not a table ID "main"`, "a kernel table ID is a number from 0 to 4294967295", fixShowLimit},
		{"table past 32 bits", named, []sdk.PipeOperation{limit("table", "4294967296")}, `not a table ID "4294967296"`, "a kernel table ID is a number from 0 to 4294967295", fixShowLimit},
		{"other operation", named, []sdk.PipeOperation{{Name: "count"}}, `unsupported pipe operation "count"`, "the command supports | limit name and | limit table", fixShowLimit},
	}
	for _, table := range []string{"0", "253", "255", "999", "2000"} {
		refusals = append(refusals, struct {
			name              string
			registry          *ni.Registry
			pipe              []sdk.PipeOperation
			problem, why, fix string
		}{"unknown table " + table, named, []sdk.PipeOperation{limit("table", table)}, "no network instance uses table " + table, tables, cmdShowNetworkInstance})
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			status, rows, err := instanceView{instances: tc.registry}.handleCommand(cmdShowNetworkInstance, tc.pipe)
			assert.Equal(t, rpc.StatusError, status)
			assert.Nil(t, rows)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, cmdShowNetworkInstance+": "+tc.problem, refusal.Problem())
			assert.Equal(t, tc.why, refusal.Why())
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
}

// VALIDATES: AC-4 and A-3: a typed line narrows the answer the same way
// whether or not the plugin runs, the bare name included. Both answers are the
// ones Dispatch gives an operator: it adds the filter to the plugin's rows, so
// the rows the plugin itself returns are not what an operator sees.
// PREVENTS: a `| limit` or a bare name that works only once a `network` block
// has started the plugin.
func TestShowNetworkInstanceLimitWithoutPlugin(t *testing.T) {
	engine := pluginengine.Start(t, pluginengine.TransportBridge, runNetworkInstancePlugin)
	for _, tc := range []struct {
		line string
		pipe []rpc.PipeOperation
	}{
		{"show network instance default", []rpc.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "default"}}}},
		{"show network instance | limit name default", []rpc.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "default"}}}},
		{"show network instance | limit table 254", []rpc.PipeOperation{{Name: pipeOpLimit, Args: []string{"table", "254"}}}},
	} {
		t.Run(tc.line, func(t *testing.T) {
			absent := dispatchDocument(t, newServer(t), tc.line)
			var answer struct {
				Data json.RawMessage `json:"data"`
			}
			require.NoError(t, json.Unmarshal(absent, &answer))
			assert.JSONEq(t, defaultInstanceRows, string(answer.Data))

			// The process hands each call to the real plugin. received proves
			// the filter reached it: one row reads the same unfiltered.
			var received []rpc.PipeOperation
			server := newServer(t)
			calls := registerProcess(t, server, func(params json.RawMessage) (json.RawMessage, error) {
				var input rpc.ExecuteCommandInput
				if err := json.Unmarshal(params, &input); err != nil {
					return nil, err
				}
				received = input.Pipe
				return engine.ExecutePeerPipe(t.Context(), input.Command, input.Args, input.Peer, input.Pipe)
			})
			running := dispatchDocument(t, server, tc.line)
			require.Equal(t, int32(1), calls.Load())
			assert.Equal(t, tc.pipe, received)
			assert.JSONEq(t, string(absent), string(running))
		})
	}

	for line, want := range map[string]string{
		"show network instance red":                `no network instance is named "red"`,
		"show network instance | limit table 1001": "no network instance uses table 1001",
	} {
		t.Run(line, func(t *testing.T) {
			response := dispatchLine(t, newServer(t), line)
			assert.Equal(t, plugin.StatusError, response.Status)
			assert.Contains(t, response.Error, want)
		})
	}
}

// dispatchDocument runs an accepted line and returns its answer as JSON.
func dispatchDocument(t *testing.T, server *pluginserver.Server, line string) []byte {
	t.Helper()
	response := dispatchLine(t, server, line)
	require.Equal(t, plugin.StatusDone, response.Status, response.Error)
	document, err := json.Marshal(response.Data)
	require.NoError(t, err)
	return document
}

func dispatchLine(t *testing.T, server *pluginserver.Server, line string) *plugin.Response {
	t.Helper()
	ctx := &plugindispatch.CommandContext{Server: server, Sender: plugin.OperatorSender()}
	response, err := server.Dispatcher().Dispatch(ctx, line)
	require.NoError(t, err)
	require.NotNil(t, response)
	return response
}

// VALIDATES: a refusal lists at most heldListed values and counts the rest.
// PREVENTS: a router with many instances answering one unbounded line.
func TestShowNetworkInstanceRefusalBoundsTheList(t *testing.T) {
	values := make([]string, 0, heldListed+1)
	for i := range heldListed {
		values = append(values, strconv.Itoa(i))
	}
	const listed = "0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15"
	var atBound textbuf.Buffer
	writeHeld(&atBound, values)
	assert.Equal(t, listed, atBound.String())
	var pastBound textbuf.Buffer
	writeHeld(&pastBound, append(values, "16"))
	assert.Equal(t, listed+" and 1 more", pastBound.String())
}

// VALIDATES: `show network instance` surfaces configured RD and Route Targets
// while keeping the default and non-VPN instances free of L3VPN keys and
// preserving command payload contract invariants.
func TestShowNetworkInstanceSurfacesL3VPNFields(t *testing.T) {
	root := map[string]any{
		ni.ConfigRoot: map[string]any{
			ni.InstanceListKey: map[string]any{
				"red": map[string]any{
					ni.TableLeaf:              "1001",
					ni.RouteDistinguisherLeaf: "65000:10",
					ni.RouteTargetContainer: map[string]any{
						ni.RouteTargetImportLeaf:  []string{"65000:10", "65000:20"},
						ni.RouteTargetExportLeaf:  []string{"65000:10"},
						ni.RouteTargetAllowCELeaf: []string{"65000:99"},
					},
				},
				"plain": map[string]any{
					ni.TableLeaf: "1002",
				},
			},
		},
	}
	reg, err := ni.ParseMap(root)
	require.NoError(t, err)
	view, err := newInstanceView(reg, root)
	require.NoError(t, err)
	view.kernel = linksOf(
		kernelLink{name: "red", index: 11, table: 1001},
		kernelLink{name: "plain", index: 12, table: 1002},
	)

	rows, err := view.rows(nil)
	require.NoError(t, err)
	encoded, err := json.Marshal(rows)
	require.NoError(t, err)

	commandtest.AssertCommandPayloadContract(t, cmdShowNetworkInstance, encoded)

	var decoded []map[string]any
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	byName := make(map[string]map[string]any, len(decoded))
	for _, r := range decoded {
		name, _ := r["name"].(string)
		byName[name] = r
	}

	// Default and non-VPN instances omit L3VPN fields.
	for _, omitted := range []string{"default", "plain"} {
		row := byName[omitted]
		require.NotNil(t, row)
		assert.NotContains(t, row, "route-distinguisher")
		assert.NotContains(t, row, "route-target-import")
		assert.NotContains(t, row, "route-target-export")
		assert.NotContains(t, row, "route-target-allow-ce")
	}

	red := byName["red"]
	require.NotNil(t, red)
	assert.Equal(t, "0:65000:10", red["route-distinguisher"])
	assert.Equal(t, []any{"65000:10", "65000:20"}, red["route-target-import"])
	assert.Equal(t, []any{"65000:10"}, red["route-target-export"])
	assert.Equal(t, []any{"65000:99"}, red["route-target-allow-ce"])
}
