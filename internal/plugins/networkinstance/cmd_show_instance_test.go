// Design: docs/architecture/cli/command-namespacing.md -- show network instance, run in one instance

package networkinstance

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: `show network instance` run in one instance answers the row of that
// instance alone, on a kernel and on VPP. A `| limit` that names another instance
// or its table is refused as it is for one that does not exist.
// PREVENTS: an endpoint pinned to red that lists every instance of the router, or
// that learns from a refusal which instances there are.
//
// MUTATION: answer held for every name in heldInstances: each refusal. Drop
// filter.only in rows or in rowsOnVPP: nothing alone, since heldInstances narrows
// the rows too; drop both and the listing rows.
func TestShowNetworkInstanceInOneInstance(t *testing.T) {
	named, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001}, {Name: "blue", TableID: 1002}})
	require.NoError(t, err)
	view := instanceView{instances: named, unassigned: []string{"eth0"}, kernel: linksOf(
		kernelLink{name: "red", index: 11, table: 1001},
		kernelLink{name: "blue", index: 12, table: 1002},
	)}
	tables := &fakeVPPShowTableBackend{tables: []iface.InstanceTable{
		{TableID: 1001, Name: "red"}, {TableID: 1001, IsIP6: true, Name: "red"},
		{TableID: 1002, Name: "blue"}, {TableID: 1002, IsIP6: true, Name: "blue"},
	}}
	for plane, show := range map[string]func(only string, pipe []sdk.PipeOperation) ([]showNetworkInstanceRow, error){
		"kernel": func(only string, pipe []sdk.PipeOperation) ([]showNetworkInstanceRow, error) {
			return view.in(only).rows(pipe)
		},
		"vpp": func(only string, pipe []sdk.PipeOperation) ([]showNetworkInstanceRow, error) {
			return rowsOnVPP(named, map[string]any{}, nil, pipe, tables, only)
		},
	} {
		t.Run(plane, func(t *testing.T) {
			names := func(only string, pipe ...sdk.PipeOperation) []string {
				rows, err := show(only, pipe)
				require.NoError(t, err)
				answer := make([]string, 0, len(rows))
				for i := range rows {
					answer = append(answer, rows[i].Name)
				}
				return answer
			}
			assert.Equal(t, []string{"red"}, names("red"))
			assert.Equal(t, []string{"red"}, names("red", limit("name", "red")))
			assert.Equal(t, []string{ni.DefaultName}, names(ni.DefaultName))
			assert.Equal(t, []string{ni.DefaultName, "blue", "red"}, names(""))

			for _, pipe := range []sdk.PipeOperation{
				limit("name", "blue"), limit("name", "green"), limit("name", ni.DefaultName),
				limit("table", "1002"), limit("table", "254"),
			} {
				_, err := show("red", []sdk.PipeOperation{pipe})
				var refusal *opererr.Error
				require.ErrorAs(t, err, &refusal, pipe.Args[1])
				assert.NotContains(t, refusal.Why(), "blue")
				assert.NotContains(t, refusal.Why(), "1002")
				assert.NotContains(t, refusal.Why(), ni.DefaultName)
			}

			_, err := show("green", nil)
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			assert.NotContains(t, refusal.Problem()+refusal.Why()+refusal.Fix(), "blue")
		})
	}
}

// VALIDATES: `show network instance` declares the instance form, so the engine
// hands the plugin the instance it runs in, and a router with no plugin answers for
// that instance itself.
// PREVENTS: a pinned endpoint whose bare `show network instance` runs in no
// instance, because the command never declared that it answers in one.
//
// MUTATION: drop `Instance: true` from commandDecls: every line is refused. Drop
// .in(ctx.Instance) from showWithoutPlugin: only the rows of a router with a named
// instance would show it, which TestShowNetworkInstanceInOneInstance covers.
func TestShowNetworkInstanceDeclaresTheInstanceForm(t *testing.T) {
	require.True(t, command.AnswersInInstance(cmdShowNetworkInstance))
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "default", TableID: 254}, {Name: "red", TableID: 1001}}
	}))

	var ranIn string
	server := newServer(t)
	calls := registerProcess(t, server, func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ExecuteCommandInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		ranIn = input.NamedInstance().Name
		return json.RawMessage(`[]`), nil
	})
	response := dispatchLine(t, server, "show network instance red network instance")
	require.Equal(t, plugin.StatusDone, response.Status, response.Error)
	require.Equal(t, int32(1), calls.Load())
	assert.Equal(t, "red", ranIn)

	document := dispatchDocument(t, newServer(t), "show network instance default network instance")
	assert.Contains(t, string(document), `"name":"default"`)
}
