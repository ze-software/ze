// Design: docs/architecture/api/process-protocol.md -- the ended-session cause on every transport.
// Related: dispatch_selected.go, dispatch_selected_refresh.go -- the engine operations that type it.
package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// selectedRefusingReactor refuses both selected operations with one error.
type selectedRefusingReactor struct {
	*mockReactor
	refusal error
}

func (reactor *selectedRefusingReactor) SelectRoutes(context.Context, *plugin.SelectedBatch, plugin.SelectedOwner) (*rpc.SelectRoutesOutput, error) {
	return nil, reactor.refusal
}

func (reactor *selectedRefusingReactor) SelectRefresh(context.Context, *plugin.SelectedRefresh, plugin.SelectedOwner) (*rpc.SelectRefreshOutput, error) {
	return nil, reactor.refusal
}

// VALIDATES: the reactor's ended-session refusal reaches a plugin as the typed
// cause and as an error it can test, on the socket a forked plugin uses and on
// the in-process bridge. Any other retired-session refusal stays an error with
// no cause, so the plugin retries it.
// PREVENTS: a forked deciding process that sees only error text and waits for a
// session that has ended.
func TestSelectedEndedSessionCauseReachesEveryTransport(t *testing.T) {
	family.RegisterTestFamilies()
	for _, test := range []struct {
		name    string
		refusal error
		ended   bool
	}{
		{"ended session", rpc.ErrSelectedSessionEnded, true},
		{"changed owner snapshot", fmt.Errorf("publication changed: %w", rpc.ErrTargetSessionRetired), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			host := &Server{ctx: t.Context(), reactor: &selectedRefusingReactor{mockReactor: &mockReactor{}, refusal: test.refusal}}
			proc := nativeOwnerProcess(t, host)
			bridge := proc.Bridge()
			bridge.SetReady()
			input := selectedServerInput()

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
			socket, socketErr := p.SelectRoutes(t.Context(), input)
			if err := p.Close(); err != nil {
				t.Error(err)
			}
			if err := engine.Close(); err != nil {
				t.Error(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			typed, typedErr := bridge.SelectRoutes(t.Context(), input)
			for transport, answer := range map[string]struct {
				output *rpc.SelectRoutesOutput
				err    error
			}{"socket": {socket, socketErr}, "typed": {typed, typedErr}} {
				if answer.err == nil {
					t.Fatalf("%s: a refused batch answered no error", transport)
				}
				if got := errors.Is(answer.err, rpc.ErrSelectedSessionEnded); got != test.ended {
					t.Fatalf("%s: ended-session error = %t, want %t: %v", transport, got, test.ended, answer.err)
				}
				if !test.ended {
					if answer.output != nil {
						t.Fatalf("%s: an unclassified refusal carried an output: %+v", transport, answer.output)
					}
					continue
				}
				if answer.output == nil {
					t.Fatalf("%s: the typed cause was lost", transport)
				}
				if answer.output.FailureCause != rpc.SelectedFailureSessionEnded {
					t.Fatalf("%s: failure cause = %d", transport, answer.output.FailureCause)
				}
			}

			marker := rpc.SelectRefreshInput{Destination: "192.0.2.7", PeerOwner: 17, DestinationSession: 71,
				Family: "ipv4/unicast", Action: rpc.SelectedRefreshBegin, DeadlineMS: time.Now().Add(5 * time.Second).UnixMilli()}
			receipt, err := host.selectRefresh(t.Context(), proc, marker)
			if !test.ended {
				if err == nil {
					t.Fatal("an unclassified marker refusal answered no error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := receipt.Validate(marker); err != nil {
				t.Fatal(err)
			}
			if err := receipt.Err(); !errors.Is(err, rpc.ErrSelectedSessionEnded) {
				t.Fatalf("marker receipt answered %v", err)
			}
		})
	}
}
