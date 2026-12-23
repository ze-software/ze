// Design: docs/architecture/config/transaction-protocol.md -- what a failed apply owes the transaction
// Related: engine.go -- OnConfigApply and OnConfigRollback

package firewall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// refusingBackend refuses every set of tables that holds the table named refused.
// Safe for concurrent use by the engine and the test.
type refusingBackend struct {
	mu      sync.Mutex
	refused string
	err     error
	applied []string
}

func (b *refusingBackend) Apply(desired []Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := tableNames(desired)
	if slices.Contains(names, b.refused) {
		if errors.Is(b.err, sdk.ErrRunningConfigLost) {
			b.applied = nil
		}
		return b.err
	}
	b.applied = names
	return nil
}

func (b *refusingBackend) held() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.applied)
}

func (*refusingBackend) ListTables() ([]Table, error)                { return nil, nil }
func (*refusingBackend) GetCounters(string) ([]ChainCounters, error) { return nil, nil }
func (*refusingBackend) Close() error                                { return nil }

// startConfigEngine runs the firewall engine with a config through the five
// startup stages. The function it answers sends one callback, and returns the
// error the engine answers it with.
func startConfigEngine(t *testing.T, config string) func(method string, input any) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	pluginEnd, engineEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	exited := make(chan int, 1)
	go func() { exited <- runEngine(pluginEnd) }()
	t.Cleanup(func() {
		cancel()
		_ = mux.Close()
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Error("the engine did not exit after its transport closed")
		}
	})

	call := func(method string, input any) error {
		raw, err := mux.CallRPC(ctx, method, input)
		if err != nil {
			return err
		}
		if len(raw) == 0 {
			return nil
		}
		var answer rpc.ConfigApplyOutput
		if err := json.Unmarshal(raw, &answer); err != nil {
			return err
		}
		if answer.Status == rpc.StatusError {
			return errors.New(answer.Error)
		}
		return nil
	}
	answer := func(method string) {
		t.Helper()
		select {
		case req := <-mux.Requests():
			if req == nil || req.Method != method {
				t.Fatalf("waiting for %s, got %+v", method, req)
			}
			if err := mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", method, ctx.Err())
		}
	}
	answer("ze-plugin-engine:declare-registration")
	if err := call("ze-plugin-callback:configure", rpc.ConfigureInput{Sections: []rpc.ConfigSection{{Root: ConfigRoot, Data: config}}}); err != nil {
		t.Fatal(err)
	}
	answer("ze-plugin-engine:declare-capabilities")
	if err := call("ze-plugin-callback:share-registry", rpc.ShareRegistryInput{}); err != nil {
		t.Fatal(err)
	}
	answer("ze-plugin-engine:ready")
	return call
}

// VALIDATES: after an apply the backend refused, the registry holds the previous
// tables again, so the reconcile of another owner succeeds and keeps them. When
// the backend lost the running tables, the rollback of the transaction applies
// them again.
// PREVENTS: a refused ruleset that goes live with the next FlowSpec or DDoS rule,
// and a rollback that answers success and leaves the router with no firewall.
func TestFailedApplyPutsThePreviousTablesBack(t *testing.T) {
	refusal := errors.New("the data plane refused the tables")
	for _, tc := range []struct {
		name    string
		failure error
		lost    bool
	}{
		{name: "refused", failure: refusal},
		{name: "lost", failure: sdk.RunningConfigLost(refusal, "", ""), lost: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backendName := "failed-apply-" + tc.name
			backend := &refusingBackend{refused: tableNamePrefix + "new", err: tc.failure}
			if err := RegisterBackend(backendName, func() (Backend, error) { return backend, nil }); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				setFlushOnShutdown(true)
				if err := RegisterTables("firewall", nil); err != nil {
					t.Error(err)
				}
				if err := CloseBackend(); err != nil {
					t.Error(err)
				}
				if err := UnregisterBackendForTest(backendName); err != nil {
					t.Error(err)
				}
			})
			config := func(table string) string {
				return fmt.Sprintf(`{"firewall":{"backend":%q,"flush-on-shutdown":"false","table":{%q:{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept"}}}}}}`, backendName, table)
			}

			call := startConfigEngine(t, config("kept"))
			want := []string{tableNamePrefix + "kept"}
			if got := backend.held(); !slices.Equal(got, want) {
				t.Fatalf("after the start the backend holds %v, want %v", got, want)
			}

			sections := []rpc.ConfigSection{{Root: ConfigRoot, Data: config("new")}}
			if err := call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: sections}); err != nil {
				t.Fatalf("verify: %v", err)
			}
			if err := call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{}); err == nil {
				t.Fatal("the engine accepted the apply that its backend refused")
			}
			if tc.lost {
				input := struct {
					TransactionID string `json:"transaction-id"`
				}{TransactionID: "failed"}
				if err := call("ze-plugin-callback:config-rollback", input); err != nil {
					t.Fatalf("rollback: %v", err)
				}
			}
			if got := backend.held(); !slices.Equal(got, want) {
				t.Errorf("after the failed apply the backend holds %v, want %v", got, want)
			}

			if err := ApplyAll(); err != nil {
				t.Errorf("the next reconcile applies the refused tables: %v", err)
			}
			if got := backend.held(); !slices.Equal(got, want) {
				t.Errorf("after the next reconcile the backend holds %v, want %v", got, want)
			}
		})
	}
}
