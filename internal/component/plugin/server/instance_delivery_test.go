// Design: docs/architecture/api/process-protocol.md -- a section names its network instance
// Related: reload_compensation.go -- reloadConfigSections, one of the producers these tests drive
// Related: reload_tx.go -- declaredDiffSections, the producer of the diffs of an apply

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	instanceStaticRoot = "network/instance/*/static"
	instanceBGPRoot    = "network/instance/*/bgp"
)

// twoInstances is a configuration whose instances red and blue have a static
// block, and red a bgp block beside it. change edits the list of instances.
func twoInstances(change func(instances map[string]any)) map[string]any {
	instances := map[string]any{
		"red": map[string]any{
			"table": "1001", "interface": "eth1",
			"static": map[string]any{"route": "a"}, "bgp": map[string]any{"peer": "p"},
		},
		"blue": map[string]any{
			"table": "1002", "interface": "eth2",
			"static": map[string]any{"route": "b"},
		},
	}
	if change != nil {
		change(instances)
	}
	return map[string]any{"network": map[string]any{"instance": instances}}
}

// setRed answers a change that sets one field of the instance red, or removes
// the field when value is nil.
func setRed(field string, value any) func(map[string]any) {
	return func(instances map[string]any) {
		entry, isEntry := instances["red"].(map[string]any)
		if !isEntry {
			return
		}
		if value == nil {
			delete(entry, field)
			return
		}
		entry[field] = value
	}
}

// staticSection is the section a plugin receives for the static block of an
// instance, or for a block that went when route is empty.
func staticSection(instance string, table uint32, route string, interfaces ...string) rpc.ConfigSection {
	data := "{}"
	if route != "" {
		data = `{"network":{"instance":{"` + instance + `":{"static":{"route":"` + route + `"}}}}}`
	}
	return rpc.ConfigSection{Root: instanceStaticRoot, Data: data, NetworkInstance: instance, Table: table, Interfaces: interfaces}
}

// withoutOperations empties the registry of operation decomposers for one test.
// The test binary links the interface component, whose decomposer plans from
// "network" too. It would ask for an interface backend that these tests do not
// load. The registry is back for the next test.
func withoutOperations(t *testing.T) {
	t.Helper()
	saved := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(saved) })
	transaction.RestoreOperationRegistry(transaction.OperationRegistrySnapshot{})
}

// lastDelivery answers what the responder received last, and how often.
func lastDelivery(responder *mockPluginResponder) (verify []rpc.ConfigSection, apply []rpc.ConfigDiffSection, verifies, applies int) {
	responder.mu.Lock()
	defer responder.mu.Unlock()
	return responder.verifySections, responder.applySections, responder.verifyCalls, responder.applyCalls
}

// VALIDATES: a plugin that declares network/instance/*/static receives, at a
// reload, the static block of each instance that changed and of no other, an
// empty section for a block that went, a section for an instance whose table or
// interfaces alone changed, and the original again when the reload is undone.
// PREVENTS: a block inside an instance reaching nobody, a plugin receiving the
// block of another feature, and a rejected commit leaving the candidate applied.
// MUTATION: compare entry.Root in place of entry.Path in reloadConfigSections
// and every delivery of a changed block turns red. Drop entry.PlacementChanged
// there and "table" and "interfaces" turn red. Pass declaredRoots in place of
// paths to buildDiffSections in declaredDiffSections and no apply arrives.
func TestNestedInstanceConfigDelivery(t *testing.T) {
	withoutOperations(t)
	red := staticSection("red", 1001, "a", "eth1")
	cases := []struct {
		name   string
		change func(map[string]any)
		want   []rpc.ConfigSection // what the commit delivers
		undo   []rpc.ConfigSection // what the undo delivers
		// placement says that no value in the block changed.
		placement bool
	}{
		{
			name: "one leaf", change: setRed("static", map[string]any{"route": "c"}),
			want: []rpc.ConfigSection{staticSection("red", 1001, "c", "eth1")}, undo: []rpc.ConfigSection{red},
		},
		{
			name: "both instances",
			change: func(instances map[string]any) {
				setRed("static", map[string]any{"route": "c"})(instances)
				instances["blue"] = map[string]any{"table": "1002", "interface": "eth2", "static": map[string]any{"route": "d"}}
			},
			want: []rpc.ConfigSection{staticSection("blue", 1002, "d", "eth2"), staticSection("red", 1001, "c", "eth1")},
			undo: []rpc.ConfigSection{staticSection("blue", 1002, "b", "eth2"), red},
		},
		{
			name: "instance added",
			change: func(instances map[string]any) {
				instances["green"] = map[string]any{"table": "1003", "static": map[string]any{"route": "g"}}
			},
			want: []rpc.ConfigSection{staticSection("green", 1003, "g")}, undo: []rpc.ConfigSection{staticSection("green", 1003, "")},
		},
		{
			name: "instance removed", change: func(instances map[string]any) { delete(instances, "red") },
			want: []rpc.ConfigSection{staticSection("red", 1001, "", "eth1")}, undo: []rpc.ConfigSection{red},
		},
		{
			name: "block removed", change: setRed("static", nil),
			want: []rpc.ConfigSection{staticSection("red", 1001, "", "eth1")}, undo: []rpc.ConfigSection{red},
		},
		{
			name: "table", change: setRed("table", "1004"), placement: true,
			want: []rpc.ConfigSection{staticSection("red", 1004, "a", "eth1")}, undo: []rpc.ConfigSection{red},
		},
		{
			name: "interfaces", change: setRed("interface", []any{"eth3", "eth1"}), placement: true,
			want: []rpc.ConfigSection{staticSection("red", 1001, "a", "eth1", "eth3")}, undo: []rpc.ConfigSection{red},
		},
		{name: "block of another feature", change: setRed("bgp", map[string]any{"peer": "q"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plugins := []pluginDef{
				{name: "static-like", roots: []string{instanceStaticRoot}},
				{name: "bgp-like", roots: []string{instanceBGPRoot}},
			}
			s := newTestReloadServer(t, &mockReloadReactor{tree: twoInstances(nil)}, plugins)
			ctx, finish := s.DeferReloadAcceptance(t.Context())
			defer finish(false) //nolint:errcheck // Cleanup on assertion failure.
			require.NoError(t, s.ReloadConfig(ctx, twoInstances(tc.change)))

			owner := plugins[0].responder
			verify, apply, verifies, applies := lastDelivery(owner)
			if tc.want == nil {
				require.Zero(t, verifies)
				require.Zero(t, applies)
				require.Equal(t, 1, plugins[1].responder.getApplyCalls())
				return
			}
			require.Equal(t, tc.want, verify)
			require.Equal(t, 1, applies)
			require.Len(t, apply, len(tc.want))
			for i, diff := range apply {
				require.Equal(t, tc.want[i].Key(), diff.Key())
				require.Equal(t, tc.want[i].Table, diff.Table)
				require.Equal(t, tc.want[i].Interfaces, diff.Interfaces)
				require.Equal(t, tc.placement, diff.Added+diff.Removed+diff.Changed == "")
				require.NotContains(t, diff.Added+diff.Removed+diff.Changed, "peer")
			}

			require.NoError(t, finish(false))
			verify, _, verifies, applies = lastDelivery(owner)
			require.Equal(t, 2, verifies)
			require.Equal(t, 2, applies)
			require.Equal(t, tc.undo, verify)
		})
	}
}

// VALIDATES: a plugin that only reads the block of another feature in each
// instance receives every instance whole to verify, as for any root it reads,
// and applies the one that changed.
// PREVENTS: a verifier that checks a relation between two instances seeing one.
// MUTATION: remove the len(reg.ConfigReads) == 0 condition before the
// DeleteFunc over sections in reloadConfigSections and blue is missing.
func TestInstanceReaderReceivesEveryInstance(t *testing.T) {
	withoutOperations(t)
	plugins := []pluginDef{{name: "reader", roots: []string{instanceStaticRoot}, reads: []string{instanceStaticRoot}}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: twoInstances(nil)}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), twoInstances(setRed("static", map[string]any{"route": "c"}))))
	verify, apply, _, _ := lastDelivery(plugins[0].responder)
	require.Equal(t, []rpc.ConfigSection{staticSection("blue", 1002, "b", "eth2"), staticSection("red", 1001, "c", "eth1")}, verify)
	require.Len(t, apply, 1)
	require.Equal(t, "red", apply[0].NetworkInstance)
}

// VALIDATES: a configure names the instance, its table and its interfaces, and
// a section of the default instance has the bytes it had before those fields.
// PREVENTS: a plugin installing the routes of an instance in the main table,
// and an external plugin of a router without instances reading new keys.
// MUTATION: remove NetworkInstance from the section BuildReloadSections makes
// and the boot delivery turns red. Remove omitempty from one new field of
// rpc.ConfigSection or rpc.ConfigDiffSection and the bytes turn red.
func TestConfigSectionNamesItsInstance(t *testing.T) {
	for _, tc := range []struct {
		section any
		want    string
	}{
		{rpc.ConfigSection{Root: "static", Data: "{}"}, `{"root":"static","data":"{}"}`},
		{rpc.ConfigDiffSection{Root: "static", Added: "x"}, `{"root":"static","added":"x"}`},
		{
			staticSection("red", 1001, "", "eth1"),
			`{"root":"network/instance/*/static","data":"{}","network-instance":"red","table":1001,"interface":["eth1"]}`,
		},
	} {
		raw, err := json.Marshal(tc.section)
		require.NoError(t, err)
		require.Equal(t, tc.want, string(raw))
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s, proc, mux := newStage2Server(t, ctx)
	proc.SetRegistration(&plugin.PluginRegistration{WantsConfigRoots: []string{"static", instanceStaticRoot}})
	tree := twoInstances(nil)
	tree["static"] = map[string]any{"route": "main"}
	procs := []*process.Process{proc}
	require.NoError(t, s.bindConfigureConfig(procs, configureConfig{tree: tree}))
	defer s.clearConfigureConfig(procs)
	received := make(chan json.RawMessage, 1)
	go func() {
		select {
		case req := <-mux.Requests():
			received <- append(json.RawMessage(nil), req.Params...)
			mux.SendOK(ctx, req.ID) //nolint:errcheck // test plugin side
		case <-ctx.Done():
		}
	}()
	require.NoError(t, s.deliverConfigRPC(ctx, proc))
	params := <-received
	require.Contains(t, string(params), `{"root":"static","data":"{\"static\":{\"route\":\"main\"}}"}`)
	var in rpc.ConfigureInput
	require.NoError(t, json.Unmarshal(params, &in))
	require.Equal(t, []rpc.ConfigSection{
		{Root: "static", Data: `{"static":{"route":"main"}}`},
		staticSection("blue", 1002, "b", "eth2"),
		staticSection("red", 1001, "a", "eth1"),
	}, in.Sections)
}
