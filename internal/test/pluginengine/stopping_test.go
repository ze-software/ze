// Design: docs/architecture/api/process-protocol.md -- Shutdown, what ends before Run returns
// Related: ../../../pkg/plugin/sdk/sdk_stopping.go -- OnStopping, under test

package pluginengine

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: Run calls the OnStopping function once, after the engine removed the plugin
// and before Run returns. In process, that is before Run joins an event handler that still
// runs, so the function can end the wait of that handler.
// PREVENTS: a plugin whose removal waits for as long as its event handler does.
func TestRunCallsOnStoppingBeforeItJoins(t *testing.T) {
	for _, transport := range Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			steps := make(chan string, 8)
			entered := make(chan struct{})
			engine := Start(t, transport, func(conn net.Conn) int {
				p := sdk.NewWithConn("stopping-probe", conn)
				defer p.Close() //nolint:errcheck // the fixture also closes both connection ends
				work, end := context.WithCancel(context.Background())
				defer end()
				p.OnStructuredEvent(func([]any) error {
					close(entered)
					<-work.Done()
					steps <- "handler"
					return nil
				})
				p.OnStopping(func() {
					steps <- "stopping"
					end()
				})
				err := p.Run(context.Background(), &sdk.Registration{})
				steps <- "returned"
				close(steps)
				if err != nil {
					return 1
				}
				return 0
			})
			want := []string{"stopping", "returned"}
			if transport == TransportBridge {
				want = []string{"stopping", "handler", "returned"}
				go engine.DeliverStructured([]any{&rpc.StructuredEvent{}}) //nolint:errcheck // the handler answers no error
				select {
				case <-entered:
				case <-ctx.Done():
					t.Fatal("the event did not reach its handler")
				}
			}
			if err := engine.Bye(ctx, "removed"); err != nil {
				t.Fatal(err)
			}
			var got []string
			for open := true; open; {
				var step string
				select {
				case step, open = <-steps:
					if open {
						got = append(got, step)
					}
				case <-ctx.Done():
					t.Fatalf("Run did not return, it got as far as %v", got)
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("the plugin ended in the order %v, want %v", got, want)
			}
		})
	}
}
