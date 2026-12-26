// Design: docs/architecture/api/process-protocol.md -- an exclusive resource is free before its reply is readable
// Related: request_cancel.go -- releaseRequestResource

package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// servedSelectedReactor reports each batch its evaluator completed.
type servedSelectedReactor struct {
	*selectedBoundaryReactor
	served chan struct{}
}

func (reactor *servedSelectedReactor) SelectRoutes(ctx context.Context, batch *plugin.SelectedBatch, owner plugin.SelectedOwner) (*rpc.SelectRoutesOutput, error) {
	output, err := reactor.selectedBoundaryReactor.SelectRoutes(ctx, batch, owner)
	reactor.served <- struct{}{}
	return output, err
}

// TestRuntimeResourceIsFreeBeforeItsReplyIsRead holds the first reply partly
// written: the test reads one byte of it and no more, so the engine's write
// cannot return and the first request cannot finish. It then sends a second
// batch for the same destination.
//
// VALIDATES: a plugin that has begun to read an answer can send its next
// request for the same destination and have it served.
// PREVENTS: "cancellable resource already has an admitted request" for a call
// that follows its predecessor, which only the race detector's slowness hid.
func TestRuntimeResourceIsFreeBeforeItsReplyIsRead(t *testing.T) {
	work, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	reactor := &servedSelectedReactor{
		selectedBoundaryReactor: &selectedBoundaryReactor{mockReactor: &mockReactor{}},
		served:                  make(chan struct{}, 2),
	}
	host := &Server{ctx: work, reactor: reactor}
	proc := nativeOwnerProcess(t, host)
	require.NoError(t, host.UpdateDeliveryGraphWithEndpoints(graphNS,
		[]busgraph.DeliveryPeer{{Addr: "192.0.2.7", Name: "p7", Path: "/" + graphNS + "/entry/p7"}},
		[]busgraph.BusParticipantInput{{
			Path:         plugin.EndpointPath(proc.Name()),
			EndpointName: proc.Name(),
			Sends:        []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}, {Message: busMsgBGPUpdate}},
		}}))
	client, engine := net.Pipe()
	serverDone := make(chan struct{})
	go func() { host.serveRuntimeRequests(proc, plugipc.NewPluginConn(engine, engine)); close(serverDone) }()
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
		join, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		select {
		case <-serverDone:
		case <-join.Done():
			t.Error("socket dispatcher did not join")
		}
	})
	require.NoError(t, client.SetDeadline(time.Now().Add(5*time.Second)))

	input := selectedServerInput()
	input.DeadlineMS = time.Now().Add(5 * time.Second).UnixMilli()
	encoded, err := json.Marshal(input)
	require.NoError(t, err)
	send := func(id uint64) {
		t.Helper()
		_, err := client.Write(append(rpc.FormatRequest(id, rpc.MethodSelectRoutes, encoded), '\n'))
		require.NoError(t, err)
	}
	waitServed := func(refusal string) {
		t.Helper()
		select {
		case <-reactor.served:
		case <-work.Done():
			t.Fatal(refusal)
		}
	}

	send(1)
	waitServed("the first batch was not served")
	var first [1]byte
	_, err = io.ReadFull(client, first[:])
	require.NoError(t, err)
	send(2)
	waitServed("the second batch was refused while the first reply was still being written")
}
