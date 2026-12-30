// Design: docs/architecture/api/process-protocol.md -- the End-of-RIB cause of a selected refresh.
// Related: dispatch_selected_refresh.go -- selectedRefreshFailure
package server

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the reactor's refusal of a begin before the End-of-RIB leaves the engine as
// the typed cause, which both transports carry. The same refusal of an End, and any
// other refusal of a begin, stays an error without an output.
// PREVENTS: a forked bgp-rib that sees only error text.
func TestSelectedRefreshEndOfRIBCauseLeavesTheEngine(t *testing.T) {
	family.RegisterTestFamilies()
	refusal := fmt.Errorf("begin refused: %w", rpc.ErrEndOfRIBNotSent)
	for _, test := range []struct {
		name    string
		action  rpc.SelectedRefreshAction
		refusal error
		typed   bool
	}{
		{"begin", rpc.SelectedRefreshBegin, refusal, true},
		{"end", rpc.SelectedRefreshEnd, refusal, false},
		{"another refusal", rpc.SelectedRefreshBegin, errors.New("the writer is busy"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			host := &Server{ctx: t.Context(), reactor: &selectedRefusingReactor{mockReactor: &mockReactor{}, refusal: test.refusal}}
			proc := nativeOwnerProcess(t, host)
			input := rpc.SelectRefreshInput{Destination: "192.0.2.7", PeerOwner: 17, DestinationSession: 71,
				Family: "ipv4/unicast", Action: test.action, DeadlineMS: time.Now().Add(5 * time.Second).UnixMilli()}
			output, err := host.selectRefresh(t.Context(), proc, input)
			if !test.typed {
				if err == nil {
					t.Fatal("the refusal was lost")
				}
				if output != nil {
					t.Fatalf("an unclassified refusal carried an output: %+v", output)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !errors.Is(output.Err(), rpc.ErrEndOfRIBNotSent) {
				t.Fatalf("answered %v", output.Err())
			}
		})
	}
}
