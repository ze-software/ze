// Design: docs/architecture/config/transaction-protocol.md -- a commit another plugin refuses puts flow export back
// Related: startup_test.go -- the same engine up to its first configuration
// Related: sampling_reload_test.go -- stubLinuxFilters

package flowexport

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// startRollbackEngine runs the engine with data as its boot configuration, and
// answers a function that sends it one callback of a config transaction and fails
// the test unless the plugin accepts it.
func startRollbackEngine(t *testing.T, data string) (send func(callback string, params any)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	client, host := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(host, host))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return nil, nil //nolint:nilnil // successful RPC acknowledgement without a payload
	})
	done := make(chan struct{})
	go func() {
		runEngine(rpc.NewBridgedConn(client, bridge))
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		bridge.CloseCallbacks()
		_ = mux.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("flow-export did not stop after its transport closed")
		}
	})
	acknowledge := func(method string, answer any) {
		t.Helper()
		select {
		case req := <-mux.Requests():
			require.NotNil(t, req, "plugin closed before %s", method)
			require.Equal(t, method, req.Method)
			require.NoError(t, mux.SendResult(ctx, req.ID, answer))
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", method, ctx.Err())
		}
	}

	acknowledge(rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion, PluginName: "flow-export"})
	_, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", rollbackSections(data))
	require.NoError(t, err)
	acknowledge("ze-plugin-engine:declare-capabilities", nil)
	_, err = mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{})
	require.NoError(t, err)
	acknowledge("ze-plugin-engine:ready", nil)
	_, err = bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	require.NoError(t, err)

	return func(callback string, params any) {
		t.Helper()
		raw, err := json.Marshal(params)
		require.NoError(t, err)
		answer, err := bridge.SendCallback(ctx, "ze-plugin-callback:"+callback, raw)
		require.NoError(t, err, callback)
		var status struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if len(answer) > 0 {
			require.NoError(t, json.Unmarshal(answer, &status), "%s answered %s", callback, answer)
		}
		require.NotEqual(t, "error", status.Status, "%s: %s", callback, status.Error)
	}
}

func rollbackSections(data string) rpc.ConfigureInput {
	return rpc.ConfigureInput{Sections: []rpc.ConfigSection{{Root: configRootFlowExport, Data: data}}}
}

// VALIDATES: when a commit is rolled back after flow export applied it, flow
// export runs the configuration from before the commit again, with its collectors
// and its sampling filters, also when the commit removed the section. A commit
// that is not rolled back is what the next rollback goes back to.
// PREVENTS: flow export that keeps a refused configuration, or stays stopped, while
// the daemon runs the old one.
func TestRollbackPutsThePreviousConfigurationBack(t *testing.T) {
	const (
		before = `{"flow-export":{"collector":{"before":{"address":"127.0.0.1","protocol":"ipfix","source-address":"auto"}},` +
			`"sampling":{"interface":{"eth0":{"rate":"100"}}}}}`
		after = `{"flow-export":{"collector":{"after":{"address":"127.0.0.1","protocol":"ipfix","source-address":"auto"}},` +
			`"sampling":{"interface":{"eth1":{"rate":"200"}}}}}`
		removed = `{}`
	)
	for _, tt := range []struct {
		name        string
		commit      string
		wantName    string // the collector while the commit is applied, "" for none
		wantFilters map[uint32]uint32
	}{
		{name: "changed", commit: after, wantName: "after", wantFilters: map[uint32]uint32{4: 200}},
		{name: "removed", commit: removed, wantFilters: map[uint32]uint32{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			filters := stubLinuxFilters(t)
			stubLinks(t,
				sampling.Link{Index: 3, Name: "eth0", Ethernet: true},
				sampling.Link{Index: 4, Name: "eth1", Ethernet: true})
			require.Nil(t, getExporter())
			check := func(when, wantName string, wantFilters map[uint32]uint32) {
				t.Helper()
				name := ""
				if exp := getExporter(); exp != nil {
					require.Len(t, exp.collectors, 1, when)
					name = exp.collectors[0].cfg.Name
				}
				if name != wantName {
					t.Errorf("%s: the collector is %q, want %q", when, name, wantName)
				}
				if !maps.Equal(filters, wantFilters) {
					t.Errorf("%s: filters = %v, want %v", when, filters, wantFilters)
				}
			}
			send := startRollbackEngine(t, before)
			atBoot := map[uint32]uint32{3: 100}
			check("at boot", "before", atBoot)

			apply := func() {
				t.Helper()
				send("config-verify", rollbackSections(tt.commit))
				send("config-apply", rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{{Root: configRootFlowExport, Changed: tt.commit}}})
			}
			apply()
			check("applied", tt.wantName, tt.wantFilters)
			send("config-rollback", map[string]string{"transaction-id": "t1"})
			check("rolled back", "before", atBoot)

			apply()
			send("config-committed", map[string]string{"transaction-id": "t2"})
			send("config-rollback", map[string]string{"transaction-id": "t3"})
			check("committed", tt.wantName, tt.wantFilters)
		})
	}
}
