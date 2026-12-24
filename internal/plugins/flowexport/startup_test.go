// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- worker startup and cleanup
package flowexport

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Hold the ready acknowledgement after configure has opened the collector.
// A refused handshake must close it. An accepted handshake may report the
// dump-only fallback and clear it when a later configuration removes it.
func TestFlowExportStartupReportsAfterReady(t *testing.T) {
	for _, outcome := range []string{"ready", "refused"} {
		t.Run(outcome, func(t *testing.T) {
			testFlowExportStartup(t, outcome == "ready")
		})
	}
}

func testFlowExportStartup(t *testing.T, accept bool) {
	var previous *exporter
	if !accept {
		// A refused generation has no claim on a previously published exporter.
		var err error
		previous, err = newExporter(&Config{})
		require.NoError(t, err)
		require.Nil(t, activeExporter.Swap(previous))
		t.Cleanup(func() {
			activeExporter.CompareAndSwap(previous, nil)
			previous.stop()
		})
	}
	originalReader, originalDestroy := newConntrackReaderFn, newConntrackDestroyListenerFn
	t.Cleanup(func() { newConntrackReaderFn, newConntrackDestroyListenerFn = originalReader, originalDestroy })
	opened := make(chan struct{}, 1)
	newConntrackReaderFn = func() (conntrackReader, error) {
		opened <- struct{}{}
		return stubConntrackReader{}, nil
	}
	newConntrackDestroyListenerFn = func() (conntrackDestroyListener, error) {
		return nil, errors.New("conntrack multicast unavailable in fixture")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, host := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(host, host))
	bridge := rpc.NewDirectBridge()
	reports := make(chan rpc.ReportIssueInput, 4)
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if method == rpc.MethodReportIssue {
			var issue rpc.ReportIssueInput
			if err := json.Unmarshal(params, &issue); err != nil {
				return nil, err
			}
			reports <- issue
		}
		return nil, nil //nolint:nilnil // successful RPC acknowledgement without a payload
	})

	var run exporterRun
	var exit int
	done := make(chan struct{})
	go func() {
		exit = run.serve(rpc.NewBridgedConn(client, bridge))
		close(done)
	}()
	t.Cleanup(func() {
		bridge.CloseCallbacks()
		_ = mux.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("flow-export did not stop after its transport closed")
		}
	})
	next := func(method string) *rpc.Request {
		t.Helper()
		select {
		case req := <-mux.Requests():
			require.NotNil(t, req, "plugin closed before %s", method)
			require.Equal(t, method, req.Method)
			return req
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", method, ctx.Err())
			return nil
		}
	}
	reg := next(rpc.MethodDeclareRegistration)
	require.NoError(t, mux.SendResult(ctx, reg.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion, PluginName: "flow-export"}))
	cfg := rpc.ConfigureInput{Sections: []rpc.ConfigSection{{Root: configRootFlowExport,
		Data: `{"flow-export":{"collector":{"c1":{"address":"127.0.0.1","protocol":"ipfix","source-address":"auto"}},"conntrack":{"enabled":true}}}`}}}
	_, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", cfg)
	require.NoError(t, err)
	capabilities := next("ze-plugin-engine:declare-capabilities")
	require.NoError(t, mux.SendOK(ctx, capabilities.ID))
	_, err = mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{})
	require.NoError(t, err)
	ready := next("ze-plugin-engine:ready")
	require.Empty(t, opened, "the worker opened before the SDK could send its warning")
	require.NotNil(t, run.next)
	require.Same(t, previous, getExporter(), "the prepared exporter escaped before ready")
	sock := run.next.collectors[0].sender.conn
	require.NoError(t, sock.SetWriteDeadline(time.Time{}), "Stage 2 must have opened the collector")
	if !accept {
		require.NoError(t, mux.SendError(ctx, ready.ID, "fixture refuses readiness"))
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("flow-export did not stop after ready was refused")
		}
		require.Equal(t, 1, exit)
		require.Empty(t, opened, "a refused startup ran the worker")
		require.ErrorIs(t, sock.SetWriteDeadline(time.Time{}), net.ErrClosed)
		require.Same(t, previous, getExporter(), "the refused generation displaced the previous exporter")
		return
	}

	require.NoError(t, mux.SendOK(ctx, ready.ID))
	_, err = bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	require.NoError(t, err)
	checkReport := func(action rpc.ReportAction) {
		t.Helper()
		select {
		case issue := <-reports:
			require.Equal(t, action, issue.Action)
			require.Equal(t, codeDoctorFlowexportConntrackDestroyUnavailable, issue.Code)
			require.Equal(t, subjectConntrackDestroy, issue.Subject)
		case <-ctx.Done():
			t.Fatalf("no %s report for dump-only conntrack", action)
		}
	}
	checkReport(rpc.ReportRaise)
	require.NotNil(t, getExporter())
	_, err = bridge.SendCallback(ctx, "ze-plugin-callback:configure", json.RawMessage(`{"sections":[]}`))
	require.NoError(t, err)
	checkReport(rpc.ReportClear)
	require.Nil(t, getExporter())
	require.ErrorIs(t, sock.SetWriteDeadline(time.Time{}), net.ErrClosed)
}
