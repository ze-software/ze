// Design: docs/architecture/api/commands.md — `show bgp | summary` and the peer rows keep the RIB's counts (the 2026-12-14 rows)
// Related: summary.go — ribStatusLine and fetchRIBSummary, the sender this file drives

package peer

import (
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ribQueryRoutesCommand is bgp-rib's hidden plugin command, the one the bgp
// provider's hidden RPC (request bgp rib provider-query, forwardRibRoutes in
// bgp/plugins/cmd/rib) forwards every non-Adj-RIB-In line to. Named by its
// string, as summary.go names the line it sends: this package reaches the
// RIB by dispatch only.
const ribQueryRoutesCommand = "request bgp rib query-routes"

// ribStatusAnswer is a `| status` answer of bgp-rib, in the keys
// parseRIBSummary reads (RIBManager.status in bgp/plugins/rib).
var ribStatusAnswer = json.RawMessage(`{"running":true,"rib-entries":7,"rib-record-bytes":640,"table-version":42,` +
	`"route-counts":[{"address":"192.0.2.1","peer":"edge1","in":5,"out":2}],` +
	`"route-counts-by-owner":[{"owner":"edge1","address":"192.0.2.1","in":5,"out":2}]}`)

// ribQueryCall is one request bgp-rib's stand-in received.
type ribQueryCall struct {
	name string
	pipe []rpc.PipeOperation
}

// ribQueryTarget records the requests the stand-in for bgp-rib receives and
// answers each with ribStatusAnswer. Safe for concurrent use.
type ribQueryTarget struct {
	mu    sync.Mutex
	calls []ribQueryCall
}

func (r *ribQueryTarget) answer(name string, pipe []rpc.PipeOperation) *rpc.ExecuteCommandOutput {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, ribQueryCall{name: name, pipe: slices.Clone(pipe)})
	return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: ribStatusAnswer}
}

func (r *ribQueryTarget) received() []ribQueryCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// serveRIBQueryRoutes registers a running bgp-rib stand-in holding the plugin
// command request bgp rib query-routes, answered in process over a
// DirectBridge, as the internal bgp-rib answers it. The worker stands in for
// the SDK's bridge loop and ends with the test.
func serveRIBQueryRoutes(t *testing.T, srv *pluginserver.Server) *ribQueryTarget {
	t.Helper()
	target := &ribQueryTarget{}
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { _ = engineMux.Close() })
	conn := ipc.NewMuxPluginConn(engineMux)
	bridge := rpc.NewDirectBridge()
	bridge.SetExecuteCommand(func(_, name string, _ []string, _ string, pipe []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		return target.answer(name, pipe), nil
	})
	bridge.SetReady()
	conn.SetBridge(bridge)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case req := <-bridge.ExecuteCommandRequests():
				out, err := bridge.RunExecuteCommand(req)
				req.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(bridge.CloseCallbacks)
	t.Cleanup(func() { close(stop) })
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	proc.SetConn(conn)
	proc.SetRunning(true)
	results := srv.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: ribQueryRoutesCommand}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
	return target
}

// TestFetchRIBSummaryShowRib proves that the RIB's counts of show bgp, show bgp
// peer and show bgp | summary are fetched through show rib's bgp provider: the
// line fetchRIBSummary dispatches is the canonical `show rib | limit protocol
// bgp`, narrowed by `| limit peer` and `| limit family` before `| status`; the
// daemon's dispatcher, with every builtin of the composition root linked
// (all_import_test.go) and the system RIB never started, so show rib's
// `| limit` keys and default selector are the ones the system RIB's init()
// records, hands it to the provider's hidden RPC, whose handler
// forwards it to bgp-rib's request bgp rib query-routes with the operations
// less the stage that selected the provider; and the counts bgp-rib answers
// are the counts the snapshot carries. With bgp-rib absent the snapshot
// carries no count, so the answers omit the keys rather than write zero.
//
// VALIDATES: AC-7 of spec-show-rib-4-bgp-commands, R-3.
// PREVENTS: the RIB's counts of show bgp disappearing because the line names
// the deleted show bgp rib, is refused as non-canonical, or reaches bgp-rib
// with the protocol stage or without its narrowing; and an absent RIB written
// as zero routes.
func TestFetchRIBSummaryShowRib(t *testing.T) {
	newContext := func(t *testing.T) (*plugindispatch.CommandContext, *pluginserver.Server) {
		t.Helper()
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
		require.NoError(t, err)
		return &plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}, srv
	}

	t.Run("the selection and family narrow the line before | status", func(t *testing.T) {
		ctx, srv := newContext(t)
		target := serveRIBQueryRoutes(t, srv)
		selected := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")}

		summary := fetchRIBSummary(ctx, "ipv4/unicast", selected)

		calls := target.received()
		require.Len(t, calls, 1, "the line reaches bgp-rib once, through the bgp provider")
		assert.Equal(t, ribQueryRoutesCommand, calls[0].name)
		assert.Equal(t, []rpc.PipeOperation{
			{Name: "limit", Args: []string{"peer", "192.0.2.1,2001:db8::1"}},
			{Name: "limit", Args: []string{"family", "ipv4/unicast"}},
			{Name: "status"},
		}, calls[0].pipe, "every | limit before | status, and no protocol stage, reaches bgp-rib")

		require.NotNil(t, summary.RIBEntries, "the RIB's entries reach the speaker header")
		assert.Equal(t, uint64(7), *summary.RIBEntries)
		require.NotNil(t, summary.RIBRecordBytes)
		assert.Equal(t, uint64(640), *summary.RIBRecordBytes)
		require.NotNil(t, summary.TableVersion, "the RIB's table version reaches the speaker header")
		assert.Equal(t, uint64(42), *summary.TableVersion)
		require.Contains(t, summary.RouteCounts, "192.0.2.1", "the per-peer counts reach the peer rows")
		assert.Equal(t, 5, summary.RouteCounts["192.0.2.1"].In)
		assert.Equal(t, 2, summary.RouteCounts["192.0.2.1"].Out)
		require.Contains(t, summary.RouteCountsByOwner, "edge1")
		assert.Equal(t, 5, summary.RouteCountsByOwner["edge1"].In)
	})

	t.Run("bare show bgp asks for every peer and every family", func(t *testing.T) {
		ctx, srv := newContext(t)
		target := serveRIBQueryRoutes(t, srv)

		summary := fetchRIBSummary(ctx, "", nil)

		calls := target.received()
		require.Len(t, calls, 1)
		assert.Equal(t, []rpc.PipeOperation{{Name: "status"}}, calls[0].pipe)
		require.NotNil(t, summary.RIBEntries)
		assert.Equal(t, uint64(7), *summary.RIBEntries)
	})

	t.Run("an absent bgp-rib leaves every count out", func(t *testing.T) {
		ctx, _ := newContext(t)

		summary := fetchRIBSummary(ctx, "ipv4/unicast", nil)

		assert.Nil(t, summary.RIBEntries, "no RIB answers, so no entry count, never zero")
		assert.Nil(t, summary.RIBRecordBytes)
		assert.Nil(t, summary.TableVersion)
		assert.Nil(t, summary.RouteCounts)
		assert.Nil(t, summary.RouteCountsByOwner)
	})
}

// recordingAuthorizer records every line it judges and admits it.
type recordingAuthorizer struct{ lines []string }

func (a *recordingAuthorizer) Authorize(_, _, line string, _ bool) bool {
	a.lines = append(a.lines, line)
	return true
}

// TestFetchRIBSummaryPluginProfile reads the counts as a plugin whose bus
// profile admits show bgp peer alone, then as one that also admits show rib.
//
// VALIDATES: a plugin that may read the peers and not the RIB gets the peers
// without their counts, and no line of the RIB is judged in its name.
// PREVENTS: a warning that a plugin was refused a command it never sent, each
// time bgp-filter-irr reads show bgp peer; and the counts disappearing for a
// plugin that may read them.
func TestFetchRIBSummaryPluginProfile(t *testing.T) {
	const endpoint = "bgp-filter-irr"
	for _, test := range []struct {
		name    string
		profile aaa.PluginCommandProfile
		counts  bool
	}{
		{"show rib not admitted", aaa.PluginCommandProfile{Endpoint: endpoint, AllowedPrefixes: []string{"show bgp peer"}}, false},
		{"nothing admitted", aaa.PluginCommandProfile{Endpoint: endpoint, AllowNone: true}, false},
		{"show rib admitted", aaa.PluginCommandProfile{Endpoint: endpoint, AllowedPrefixes: []string{"show bgp peer", "show rib"}}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
			require.NoError(t, err)
			target := serveRIBQueryRoutes(t, srv)
			aaa.SetPluginCommandProfileLookup(func(name string) (aaa.PluginCommandProfile, bool) {
				return test.profile, name == endpoint
			})
			t.Cleanup(func() { aaa.SetPluginCommandProfileLookup(nil) })
			authorizer := &recordingAuthorizer{}
			ctx := &plugindispatch.CommandContext{
				Server:     srv,
				Sender:     plugin.OperatorSender(),
				Username:   aaa.ReservedInternalPluginPrefix + endpoint,
				Authorizer: authorizer,
			}

			summary := fetchRIBSummary(ctx, "", nil)

			if test.counts {
				require.Len(t, target.received(), 1)
				require.NotNil(t, summary.RIBEntries)
				assert.NotEmpty(t, authorizer.lines, "the dispatcher still judges the line")
				return
			}
			assert.Empty(t, authorizer.lines, "no line is judged in the plugin's name")
			assert.Empty(t, target.received())
			assert.Nil(t, summary.RIBEntries, "the counts are left out, never zero")
			assert.Nil(t, summary.RouteCounts)
		})
	}
}
