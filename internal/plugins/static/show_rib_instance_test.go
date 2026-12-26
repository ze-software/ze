// Design: docs/architecture/static-routes.md -- show rib static in one network instance
// Related: show_rib_provider.go -- answerShowRIB, the answer these tests judge
// Related: instance.go -- answersFor, which row belongs to which instance

package static

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/routingtable"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	redLine     = "show network instance red rib static"
	blueHop     = "192.0.2.2"
	blueRoute   = `"` + redPrefix + `":{"next":{"hop":{"` + blueHop + `":{}}}}`
	redLongest  = `"10.9.1.0/24":{"next":{"hop":{"192.0.2.1":{}}}}`
	insideShort = "10.9.1.1"
)

var (
	inDefault = sdk.CommandInstance{Name: "default", TableID: ni.DefaultTableID}
	inRed     = sdk.CommandInstance{Name: "red", TableID: 1001}
	inBlue    = sdk.CommandInstance{Name: "blue", TableID: 1002}
	inGreen   = sdk.CommandInstance{Name: "green", TableID: 1003}
)

// twoInstances gives rm the shared prefix in the main table and in the routing table
// lab, and overlapping prefixes with different next hops in red and in blue. Only red
// has the longer prefix.
func twoInstances(t *testing.T, rm *routeManager) *routeManager {
	t.Helper()
	applyInstanceSections(t, rm,
		instanceSection("red", inRed.TableID, redRoute+","+redLongest),
		instanceSection("blue", inBlue.TableID, blueRoute))
	return rm
}

// instanceManagers answers a static inside the engine and a forked one, both with the
// routes of twoInstances.
func instanceManagers(t *testing.T) map[string]*routeManager {
	t.Helper()
	tables := locrib.NewTableSet()
	inside := newRouteManager(&mockStaticBackend{})
	inside.setLocRIB(tables.Main(), nil)
	inside.setInstanceStores(localInstanceStores(tables))
	forked := newTestRouteManager(&mockStaticBackend{})
	forked.setInstanceStores(forkedInstanceStores(t.Context(), &tableClient{}))
	return map[string]*routeManager{"inside": twoInstances(t, inside), "forked": twoInstances(t, forked)}
}

// VALIDATES: spec-vrf-4a AC-7: `show network instance <name> rib static` lists the static
// routes of the table of that instance alone, the bare command lists every table, and an
// instance with no static route answers an empty list. A longest match, a table filter and
// the counters read the rows of the instance only. A forked static answers the same.
// PREVENTS: the next hop of blue in the answer for red, the route of a routing table in
// the answer for default, and a counter that reads every table.
//
// MUTATION: answer true from answersFor for every instance, or remove its `table == 0`
// arm, and "default" lists nothing. Remove the slices.DeleteFunc of answerShowRIB, and
// every instance lists every table.
func TestStaticAnswersOneInstance(t *testing.T) {
	for name, rm := range instanceManagers(t) {
		t.Run(name, func(t *testing.T) {
			mainRow, labRow := sharedPrefix+" default -", sharedPrefix+" lab -"
			redRow, redLongRow := redPrefix+" red 192.0.2.1", "10.9.1.0/24 red 192.0.2.1"
			blueRow := redPrefix + " blue " + blueHop
			for _, tc := range []struct {
				name     string
				instance sdk.CommandInstance
				pipes    []sdk.PipeOperation
				want     []string
			}{
				{"every table", sdk.CommandInstance{}, nil, []string{mainRow, labRow, redRow, redLongRow, blueRow}},
				{"default", inDefault, nil, []string{mainRow}},
				{"red", inRed, nil, []string{redRow, redLongRow}},
				{"blue", inBlue, nil, []string{blueRow}},
				{"no static route", inGreen, nil, []string{}},
				{"longest match in red", inRed, []sdk.PipeOperation{limit(ribrows.KeyLongestMatch, insideShort)}, []string{redLongRow}},
				{"longest match in blue", inBlue, []sdk.PipeOperation{limit(ribrows.KeyLongestMatch, insideShort)}, []string{blueRow}},
				{"another table in red", inRed, []sdk.PipeOperation{limit(ribrows.KeyTable, "blue")}, []string{}},
			} {
				routes := providerRoutesOf(t, rm, tc.instance, tc.pipes...)
				assert.ElementsMatch(t, tc.want, rowNames(routes.Routes), tc.name)
				assert.Equal(t, len(tc.want), routes.RoutesTotal, "%s: the counter reads another table", tc.name)
			}

			_, answer, err := rm.answerShowRIB(inGreen, nil)
			require.NoError(t, err)
			text, err := json.Marshal(answer)
			require.NoError(t, err)
			assert.Contains(t, string(text), `"routes":[]`, "an instance with no static route answers a list")
		})
	}
}

// VALIDATES: `| skipped` in an instance lists the skipped routes of that instance alone.
// PREVENTS: a route red could not install, listed for blue.
//
// MUTATION: remove the slices.DeleteFunc of answerShowRIB.
func TestStaticSkippedRoutesOfOneInstance(t *testing.T) {
	// A run with no store for the instances skips the routes of both.
	rm := twoInstances(t, newTestRouteManager(&mockStaticBackend{}))
	skipped := sdk.PipeOperation{Name: "skipped"}
	assert.Len(t, providerRoutesOf(t, rm, sdk.CommandInstance{}, skipped).Routes, 3)
	assert.Len(t, providerRoutesOf(t, rm, inRed, skipped).Routes, 2)
	assert.Len(t, providerRoutesOf(t, rm, inBlue, skipped).Routes, 1)
	assert.Empty(t, providerRoutesOf(t, rm, inDefault, skipped).Routes)
}

// VALIDATES: no routing table can have a number an instance can have, so the number of a
// row names one instance or none.
// PREVENTS: the routes of a `routing { table }` in the answer for an instance.
//
// MUTATION: remove VRFTables from iprule.ZeTableRanges, and the numbers are accepted.
func TestStaticInstanceNumberIsNoRoutingTable(t *testing.T) {
	for _, id := range []uint32{1000, 1001, 1999, ni.DefaultTableID} {
		_, err := routingtable.ValidateTableID(id)
		require.Error(t, err, "routing table %d has the number of an instance", id)
	}
}

// VALIDATES: spec-vrf-4a AC-7, on a line as an operator types it. `show network instance
// red rib static` reaches static with the name and the table of red, also with a pipe
// that static runs and with one that the engine runs. `show network instance red rib`
// runs the command of show rib itself, in red, although static is one of its providers.
// PREVENTS: static refused by name in an instance, because its hidden command does not
// declare that it answers in one, and a pipe that loses the instance.
//
// MUTATION: remove `Instance: true` from commandDecls, or remove the call of
// command.RegisterDeclaredCommandDeclarations in register_shapes.go, and each static line
// is refused.
func TestShowNetworkInstanceRIBStatic(t *testing.T) {
	known := []command.NetworkInstance{
		{Name: inDefault.Name, TableID: inDefault.TableID},
		{Name: inBlue.Name, TableID: inBlue.TableID},
		{Name: inRed.Name, TableID: inRed.TableID},
	}
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance { return known }))
	rm := instanceManagers(t)["inside"]

	d := plugindispatch.NewDispatcher()
	var own []string
	require.NoError(t, d.Register("show rib", func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		own = append(own, ctx.Instance)
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "the system RIB"))
	// The handler has the place of the plugin connection: it hands static the instance
	// and the operations the dispatcher gave it.
	require.NoError(t, d.Register(cmdShowRIBProvider, func(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		var instance sdk.CommandInstance
		at := slices.IndexFunc(known, func(one command.NetworkInstance) bool { return one.Name == ctx.Instance })
		if at >= 0 {
			instance = sdk.CommandInstance{Name: known[at].Name, TableID: known[at].TableID}
		}
		var pipes []sdk.PipeOperation
		for _, operation := range args.PipeOperations() {
			pipes = append(pipes, sdk.PipeOperation{Name: operation.Name, Args: operation.Args})
		}
		status, answer, err := rm.answerShowRIB(instance, pipes)
		if err != nil {
			return nil, err
		}
		text, err := json.Marshal(answer)
		if err != nil {
			return nil, err
		}
		return plugin.NewResponse(status, plugin.RawJSON(text)), nil
	}, "the hidden command of static"))

	answer := func(line string) string {
		t.Helper()
		resp, err := d.Dispatch(&plugindispatch.CommandContext{Username: "operator", Sender: plugin.OperatorSender()}, line)
		text, err := plugin.ResponseJSON(resp, err)
		require.NoError(t, err, line)
		return text
	}
	red := answer(redLine)
	assert.Contains(t, red, `"next-hop":"192.0.2.1"`)
	assert.NotContains(t, red, blueHop)
	blue := answer("show network instance blue rib static")
	assert.Contains(t, blue, `"next-hop":"`+blueHop+`"`)
	assert.NotContains(t, blue, `"192.0.2.1"`)
	assert.Equal(t, red, answer("show network instance red rib | limit protocol static"))

	longest := answer(redLine + " | limit longest-match " + insideShort)
	assert.Contains(t, longest, `"routes-total":1`)
	assert.Contains(t, longest, "10.9.1.0/24")
	assert.Contains(t, answer(redLine+" | count"), `"count":2`)
	assert.Contains(t, answer("show rib static | count"), `"count":5`, "the bare command lists every table")

	require.Empty(t, own)
	answer("show network instance red rib")
	assert.Equal(t, []string{"red"}, own)
}

// VALIDATES: `show rib static | limit table red`, on a line as an operator types it,
// lists the static routes of the network instance red alone, and `| limit table lab`
// those of the routing table lab, also with a forked static. A name nothing has is
// refused.
// PREVENTS: the filter the static route guide gives refused as an unknown routing table.
//
// MUTATION: ask routingtable.GetRegistry().Resolve alone in checkRoutingTable
// (internal/component/sysrib), and the line for red is refused.
func TestShowRIBStaticLimitTable(t *testing.T) {
	instances, tables := ni.GetRegistry(), routingtable.GetRegistry()
	t.Cleanup(func() { ni.SetRegistry(instances) })
	t.Cleanup(func() { routingtable.SetRegistry(tables) })
	published, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: inRed.TableID}, {Name: "blue", TableID: inBlue.TableID}})
	require.NoError(t, err)
	ni.SetRegistry(published)
	routingtable.SetRegistry(routingtable.New(map[string]uint32{"lab": 100}))

	for name, rm := range instanceManagers(t) {
		t.Run(name, func(t *testing.T) {
			d := plugindispatch.NewDispatcher()
			require.NoError(t, d.Register("show rib", func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
				return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
			}, "the system RIB"))
			require.NoError(t, d.Register(cmdShowRIBProvider, func(_ *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
				var pipes []sdk.PipeOperation
				for _, operation := range args.PipeOperations() {
					pipes = append(pipes, sdk.PipeOperation{Name: operation.Name, Args: operation.Args})
				}
				status, answer, err := rm.answerShowRIB(sdk.CommandInstance{}, pipes)
				if err != nil {
					return nil, err
				}
				text, err := json.Marshal(answer)
				if err != nil {
					return nil, err
				}
				return plugin.NewResponse(status, plugin.RawJSON(text)), nil
			}, "the hidden command of static"))
			run := func(line string) (string, error) {
				resp, err := d.Dispatch(&plugindispatch.CommandContext{Username: "operator", Sender: plugin.OperatorSender()}, line)
				return plugin.ResponseJSON(resp, err)
			}

			red, err := run("show rib static | limit table red")
			require.NoError(t, err)
			assert.Contains(t, red, `"routes-total":2`)
			assert.Contains(t, red, `"table":"red"`)
			assert.NotContains(t, red, blueHop)

			lab, err := run("show rib static | limit table lab")
			require.NoError(t, err)
			assert.Contains(t, lab, `"routes-total":1`)
			assert.Contains(t, lab, `"table":"lab"`)

			_, err = run("show rib static | limit table nosuch")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "unknown routing table nosuch")
		})
	}
}
