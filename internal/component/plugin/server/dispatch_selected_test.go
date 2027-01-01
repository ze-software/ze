// Design: docs/architecture/api/process-protocol.md -- selected-route final completion.
// Related: dispatch_selected.go -- authenticated selected output boundary.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestSelectedRouteOperationRegistered proves selected output has one runtime
// operation from which socket, direct and typed dispatch can be wired.
func TestSelectedRouteOperationRegistered(t *testing.T) {
	operation := lookupEngineOp("ze-plugin-engine:select-routes")
	if operation == nil {
		t.Fatal("selected-route operation is not registered")
	}
	if operation.typedWire == nil {
		t.Fatal("selected-route operation has no typed transport")
	}
}

type selectedBoundaryReactor struct {
	*mockReactor
	owner   plugin.SelectedOwner
	calls   int
	missing bool
}

func (reactor *selectedBoundaryReactor) SelectRoutes(ctx context.Context, batch *plugin.SelectedBatch, owner plugin.SelectedOwner) (*rpc.SelectRoutesOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reactor.owner = owner
	reactor.calls++
	if reactor.missing {
		return nil, nil //nolint:nilnil // Deliberate malformed engine answer under test.
	}
	input := batch.Input()
	results := make([]rpc.SelectedRouteResult, len(input.Routes))
	for i, route := range input.Routes {
		outcome := rpc.SelectedWritten
		// The fixture's received route is new at revision 7, so the fake holds
		// it already when a later revision offers it again.
		held := route.Kind == rpc.SelectedRouteOrigin || route.Revision > 7
		if held && !input.Refresh {
			outcome = rpc.SelectedUnchanged
		}
		results[i] = rpc.SelectedRouteResult{Family: route.Family, KeyNLRI: route.KeyNLRI,
			Revision: route.Revision, CurrentRevision: route.Revision, Outcome: outcome}
	}
	return &rpc.SelectRoutesOutput{Results: results}, nil
}

func selectedServerInput() rpc.SelectRoutesInput {
	return rpc.SelectRoutesInput{Destination: "192.0.2.7", DestinationSession: 3,
		Routes: []rpc.SelectedRoute{{Kind: rpc.SelectedRouteReceived, Family: "ipv4/unicast",
			KeyNLRI: []byte{24, 10, 0, 0}, Revision: 7, SourceReceipt: 11, StaleLevel: rpc.SelectedFresh,
			Route: &rpc.StoredRoute{SourcePeer: "192.0.2.8", Family: "ipv4/unicast",
				Attr: []byte{0x40, 0x01, 0x01, 0x00}, NextHop: []byte{0xc0, 0x00, 0x02, 0x01}, NLRI: []byte{0x18, 0x0a, 0x00, 0x00},
				MsgID: 13, SourcePolicyEpoch: 17, NLRIFraming: rpc.NLRIFramingPrefixOnly}}}}
}

// Socket, direct JSON and typed dispatch use the same authenticated process and
// return the same complete selected receipt. The socket case is what a forked
// plugin gets, for an unchanged received route too. The fake represents final
// completion, not a production writer or a proof that BGP bytes have reached a peer.
func TestSelectedRouteBoundaryTransportParity(t *testing.T) {
	input := selectedServerInput()
	t.Run("received", func(t *testing.T) { checkSelectedBoundaryTransports(t, input, rpc.SelectedWritten) })
	route := &input.Routes[0]
	route.Revision = 8
	t.Run("received-unchanged", func(t *testing.T) { checkSelectedBoundaryTransports(t, input, rpc.SelectedUnchanged) })
	input.Refresh = true
	t.Run("received-refresh", func(t *testing.T) { checkSelectedBoundaryTransports(t, input, rpc.SelectedWritten) })
	input.Refresh, route.Revision = false, 7
	route.Kind = rpc.SelectedRouteOrigin
	route.OriginReceipt, route.SourceReceipt = 19, 0
	route.Route.SourcePeer, route.Route.SourcePolicyEpoch = "", 0
	t.Run("ordinary-origin", func(t *testing.T) { checkSelectedBoundaryTransports(t, input, rpc.SelectedUnchanged) })
	input.Refresh = true
	t.Run("refresh-origin", func(t *testing.T) { checkSelectedBoundaryTransports(t, input, rpc.SelectedWritten) })
}

func checkSelectedBoundaryTransports(t *testing.T, input rpc.SelectRoutesInput, expected rpc.SelectedRouteOutcome) {
	t.Helper()
	reactor := &selectedBoundaryReactor{mockReactor: &mockReactor{}}
	host := &Server{ctx: t.Context(), reactor: reactor}
	proc := nativeOwnerProcess(t, host)
	bridge := proc.Bridge()
	bridge.SetReady()
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, transport := range []string{"socket", "direct", "typed"} {
		t.Run(transport, func(t *testing.T) {
			var output *rpc.SelectRoutesOutput
			var err error
			switch transport {
			case "socket":
				client, engine := net.Pipe()
				p := sdk.NewWithConn(proc.Name(), client)
				conn := plugipc.NewPluginConn(engine, engine)
				done := make(chan error, 1)
				go func() {
					request, readErr := conn.ReadRequest(t.Context())
					if readErr == nil {
						host.dispatchPluginRPC(proc, conn, request)
					}
					done <- readErr
				}()
				output, err = p.SelectRoutes(t.Context(), input)
				if closeErr := p.Close(); closeErr != nil {
					t.Error(closeErr)
				}
				if closeErr := engine.Close(); closeErr != nil {
					t.Error(closeErr)
				}
				if readErr := <-done; readErr != nil {
					t.Fatal(readErr)
				}
			case "direct":
				var result json.RawMessage
				result, err = bridge.DispatchRPC(t.Context(), rpc.MethodSelectRoutes, encoded)
				if err == nil {
					err = json.Unmarshal(result, &output)
				}
			case "typed":
				output, err = bridge.SelectRoutes(t.Context(), input)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := output.Validate(input); err != nil {
				t.Fatal(err)
			}
			if got := output.Results[0].Outcome; got != expected {
				t.Fatalf("writer outcome = %v, want %v for refresh=%t", got, expected, input.Refresh)
			}
			name, named := reactor.owner.Sender().Issuer()
			if !named || name != proc.Name() {
				t.Fatalf("selected operation lost process authority: %v", reactor.owner.Sender())
			}
			if reactor.owner.Done() != proc.Done() {
				t.Fatal("selected operation lost exact process incarnation")
			}
		})
	}
	if reactor.calls != 3 {
		t.Fatalf("got %d selected writer calls, want 3", reactor.calls)
	}
	reactor.missing = true
	if _, err := bridge.SelectRoutes(t.Context(), input); err == nil {
		t.Fatal("missing final receipt was accepted")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := bridge.SelectRoutes(canceled, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled typed call: %v", err)
	}
	before := reactor.calls
	invalid := input
	invalid.DestinationSession = 0
	if _, err := bridge.SelectRoutes(t.Context(), invalid); err == nil {
		t.Fatal("unrecorded destination session was admitted")
	}
	if reactor.calls != before {
		t.Fatal("invalid selected input reached writer")
	}
}

// Unsupported output remains a concrete failure until the reactor's selected
// writer exists; registration alone never claims that an output was delivered.
func TestSelectedRouteUnsupportedReactorRefuses(t *testing.T) {
	host := &Server{ctx: t.Context(), reactor: &mockReactor{}}
	proc := nativeOwnerProcess(t, host)
	if _, err := host.selectRoutes(t.Context(), proc, selectedServerInput()); err == nil {
		t.Fatal("unsupported selected output returned success")
	}
}
