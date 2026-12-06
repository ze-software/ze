// Design: docs/architecture/api/process-protocol.md -- engine calls a plugin makes before ready.
// Related: startup_wire.go -- readStartupStageServing answers them at Stage 3 and Stage 5

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedBeforeReady is the engine sink's answer to a call made before ready.
const refusedBeforeReady = "unavailable until the plugin's startup handshake ends"

// refusedBySubsystemHost is the hub sink's answer to every engine call.
const refusedBySubsystemHost = "unavailable from this subsystem host"

// earlyReport is the report-issue a plugin's worker raises before ready, as
// the BFD engine does when its first Control packet cannot be sent.
var earlyReport = &rpc.ReportIssueInput{
	Action: rpc.ReportRaise, Severity: rpc.ReportWarning, Code: "doctor-bfd-send-failed",
	Subject: "peer 198.51.100.9", Message: "sendmsg: network is unreachable", Fix: "ze show bfd session address 198.51.100.9",
}

// expectStartupRefusal makes one engine call and requires the sink's error
// answer, carrying want.
func expectStartupRefusal(ctx context.Context, pluginMux *rpc.MuxConn, method string, params any, want string) error {
	_, err := pluginMux.CallRPC(ctx, method, params)
	callErr, refused := errors.AsType[*rpc.RPCCallError](err)
	if !refused {
		return fmt.Errorf("%s before ready must get an error answer, got %w", method, err)
	}
	if !strings.Contains(callErr.Error(), want) {
		return fmt.Errorf("%s refusal does not say %q: %w", method, want, callErr)
	}
	return nil
}

// TestEngineCallBeforeReadyAnsweredAndStartupCompletes proves a plugin that
// makes engine calls after configure and before ready still starts: a
// report-issue where the driver reads declare-capabilities, and another where
// it reads ready, are refused with an answer, a configure-safe owner call is
// served, a runtime-only one is refused, and the handshake reaches Running.
//
// The production engine sink drives the handshake, so its serveStartupRPC is
// the path under test.
//
// VALIDATES: the startup driver answers an interleaved engine call at Stage 3
// and Stage 5 by the Stage 2 admission, and keeps reading the stage.
// PREVENTS: "stage 5: expected ready, got ze-plugin-engine:report-issue", which
// failed bfd at boot and with it every plugin of its tier.
func TestEngineCallBeforeReadyAnsweredAndStartupCompletes(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.StartWithContext(t.Context()))
	t.Cleanup(s.Stop)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	engineConn, pluginMux := newDriverPipe(t)
	proc := process.NewProcess(plugin.PluginConfig{Name: "early-caller"})
	markProcessRunning(t, proc)
	proc.SetConn(engineConn)
	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.AddProcess(proc.Name(), proc))
	s.procManager.Store(pm)
	const safeMethod = "ze-plugin:early-safe-test"
	registerTestEngineOperation(t, EngineOperation{
		Method: safeMethod, Startup: EngineOperationConfigureSafe, BusExemptReason: "test operation",
		Handler: func(_ *Server, _ context.Context, authenticated *process.Process, _ json.RawMessage) (any, error) {
			return map[string]string{"owner": authenticated.Registration().Name}, nil
		},
	})
	const runtimeMethod = "ze-plugin:early-runtime-test"
	registerTestEngineOperation(t, EngineOperation{
		Method: runtimeMethod, Startup: EngineOperationRuntimeOnly, BusExemptReason: "test operation",
		Handler: func(*Server, context.Context, *process.Process, json.RawMessage) (any, error) {
			return nil, errors.New("runtime handler must remain behind ready")
		},
	})

	pluginDone := make(chan error, 1)
	go func() { pluginDone <- playEarlyCaller(ctx, pluginMux, safeMethod, runtimeMethod, proc.Name()) }()

	sink := &engineStartupSink{s: s, proc: proc, startup: ctx}
	require.NoError(t, runStartupHandshake(ctx, sink), "a plugin whose engine calls were answered completes startup")
	require.NoError(t, <-pluginDone)
	assert.Equal(t, plugin.StageRunning, proc.Stage(), "the plugin reached running")
}

// TestHubStartupCallBeforeReadyRefused proves the subsystem host's sink
// refuses an engine call made before ready, at Stage 3 and at Stage 5, and the
// subsystem's startup still completes.
//
// VALIDATES: hubStartupSink.serveStartupRPC answers with the subsystem host's
// refusal and the driver keeps reading the stage.
// PREVENTS: a forked subsystem failed at boot by a call its worker made early.
func TestHubStartupCallBeforeReadyRefused(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	engineConn, pluginMux := newDriverPipe(t)
	handler := NewSubsystemHandler(SubsystemConfig{Name: "early-hub"})
	handler.proc = process.NewProcess(plugin.PluginConfig{Name: "subsystem-" + handler.config.Name})
	handler.proc.SetConn(engineConn)

	pluginDone := make(chan error, 1)
	go func() { pluginDone <- playHubEarlyCaller(ctx, pluginMux) }()

	// Start holds handler.mu while the hub sink runs; the test follows that
	// contract.
	handler.mu.Lock()
	err := runStartupHandshake(ctx, &hubStartupSink{h: handler})
	handler.mu.Unlock()
	require.NoError(t, err, "a subsystem whose engine calls were refused completes startup")
	require.NoError(t, <-pluginDone)
}

// playHubEarlyCaller plays a subsystem whose worker calls the engine where
// the hub reads declare-capabilities and where it reads ready.
func playHubEarlyCaller(ctx context.Context, pluginMux *rpc.MuxConn) error {
	if _, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("stage 1: %w", err)
	}
	if err := answerNextCallback(ctx, pluginMux); err != nil {
		return fmt.Errorf("stage 2: %w", err)
	}
	if err := expectStartupRefusal(ctx, pluginMux, rpc.MethodReportIssue, earlyReport, refusedBySubsystemHost); err != nil {
		return err
	}
	if _, err := pluginMux.CallRPC(ctx, methodDeclareCapabilities, &rpc.DeclareCapabilitiesInput{}); err != nil {
		return fmt.Errorf("stage 3 after a refused call: %w", err)
	}
	if err := answerNextCallback(ctx, pluginMux); err != nil {
		return fmt.Errorf("stage 4: %w", err)
	}
	if err := expectStartupRefusal(ctx, pluginMux, rpc.MethodStateGet, nil, refusedBySubsystemHost); err != nil {
		return err
	}
	if _, err := pluginMux.CallRPC(ctx, methodReady, nil); err != nil {
		return fmt.Errorf("stage 5 after refused calls: %w", err)
	}
	return nil
}

// playEarlyCaller plays a plugin whose worker calls the engine between
// configure and ready. owner is the registration name the engine answers a
// configure-safe call for.
func playEarlyCaller(ctx context.Context, pluginMux *rpc.MuxConn, safeMethod, runtimeMethod, owner string) error {
	if _, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("stage 1: %w", err)
	}
	if err := answerNextCallback(ctx, pluginMux); err != nil {
		return fmt.Errorf("stage 2: %w", err)
	}
	// Read where the driver expects declare-capabilities.
	if err := expectStartupRefusal(ctx, pluginMux, rpc.MethodReportIssue, earlyReport, refusedBeforeReady); err != nil {
		return err
	}
	if _, err := pluginMux.CallRPC(ctx, methodDeclareCapabilities, &rpc.DeclareCapabilitiesInput{}); err != nil {
		return fmt.Errorf("stage 3 after a refused call: %w", err)
	}
	if err := answerNextCallback(ctx, pluginMux); err != nil {
		return fmt.Errorf("stage 4: %w", err)
	}
	// Read where the driver expects ready: the CI failure.
	if err := expectStartupRefusal(ctx, pluginMux, rpc.MethodReportIssue, earlyReport, refusedBeforeReady); err != nil {
		return err
	}
	if err := expectStartupRefusal(ctx, pluginMux, runtimeMethod, nil, refusedBeforeReady); err != nil {
		return err
	}
	if err := expectStartupRefusal(ctx, pluginMux, rpc.MethodStateGet, nil, refusedBeforeReady); err != nil {
		return err
	}
	result, err := pluginMux.CallRPC(ctx, safeMethod, nil)
	if err != nil {
		return fmt.Errorf("configure-safe call before ready: %w", err)
	}
	var reply map[string]string
	if err := json.Unmarshal(result, &reply); err != nil {
		return err
	}
	if reply["owner"] != owner {
		return fmt.Errorf("configure-safe call answered for another process: %s", result)
	}
	if _, err := pluginMux.CallRPC(ctx, methodReady, nil); err != nil {
		return fmt.Errorf("stage 5 after answered calls: %w", err)
	}
	return nil
}

// answerNextCallback answers the engine's next stage callback with OK.
func answerNextCallback(ctx context.Context, pluginMux *rpc.MuxConn) error {
	select {
	case request := <-pluginMux.Requests():
		return pluginMux.SendOK(ctx, request.ID)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// TestWrongStageMethodBeforeReadyStillFails proves the leniency covers engine
// calls only: a stage method sent where another stage is expected still ends
// the handshake with the driver's refusal.
//
// VALIDATES: a plugin sending its stages out of order is refused at Stage 5.
// PREVENTS: an out-of-sequence stage request answered as an engine call.
func TestWrongStageMethodBeforeReadyStillFails(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	engineConn, pluginMux := newDriverPipe(t)

	go func() {
		if _, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
			return
		}
		if err := answerNextCallback(ctx, pluginMux); err != nil {
			return
		}
		if _, err := pluginMux.CallRPC(ctx, methodDeclareCapabilities, &rpc.DeclareCapabilitiesInput{}); err != nil {
			return
		}
		if err := answerNextCallback(ctx, pluginMux); err != nil {
			return
		}
		pluginMux.CallRPC(ctx, methodDeclareCapabilities, &rpc.DeclareCapabilitiesInput{}) //nolint:errcheck // the engine's refusal is asserted on its side
	}()

	err := runStartupHandshake(ctx, &recordingSink{pc: engineConn})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stage 5: expected ready, got "+methodDeclareCapabilities)
}
