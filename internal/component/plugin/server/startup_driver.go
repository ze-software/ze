// Design: docs/architecture/api/process-protocol.md — 5-stage plugin startup protocol
// Overview: startup.go — engineStartupSink (full engine registration + barrier)
// Overview: subsystem.go — hubStartupSink (harvest commands/schema, nil payloads)
//
// This file holds the single shared implementation of the 5-stage plugin
// startup wire choreography. Both the engine (Server.handleProcessStartupRPC)
// and the hub (SubsystemHandler.completeProtocol) drive startup through
// runStartupHandshake; the caller-specific effects between stages live behind
// the startupSink interface, so a protocol change (a new method string, a
// reordered stage, an added validation) touches exactly one place.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Two of the three plugin-initiated stage methods of the 5-stage startup
// handshake. These are the wire contract between the engine/hub and every
// plugin. They live here, in the single shared stage-driver, so the
// choreography is declared once rather than duplicated per orchestrator. The
// two engine-initiated callback methods (ze-plugin-callback:configure and
// :share-registry) live in the ipc layer, inside PluginConn.SendConfigure /
// SendShareRegistry.
//
// Stage 1 is rpc.MethodDeclareRegistration, declared in the protocol package
// instead, because the handshake is no longer its only carrier: a plugin
// started in query mode writes the same method to stdout, and one method
// string spelled twice is a future disagreement.
const (
	methodDeclareCapabilities = "ze-plugin-engine:declare-capabilities"
	methodReady               = "ze-plugin-engine:ready"
)

var (
	// errStartupConnClosed is returned when the sink has no connection to drive
	// the handshake over.
	errStartupConnClosed = errors.New("startup connection closed before protocol")

	// errStartupBarrierAborted is returned when a barrier transition fails
	// (engine tier abort). The barrier already recorded the tier-wide failure,
	// so no error is sent to the plugin; the engine caller ignores this value
	// and relies on the process stage set through the transition.
	errStartupBarrierAborted = errors.New("startup barrier aborted")

	// errStartupPluginEnded is the cause recorded for a plugin that was already
	// gone when its barrier wait ended. It is the plugin's own failure, where
	// errStartupBarrierAborted is a statement about the tier.
	errStartupPluginEnded = errors.New("the plugin exited while waiting for its startup tier: read the plugin's own log for why")
)

// startupSink injects the caller-specific effects of the 5-stage plugin startup
// handshake. runStartupHandshake owns the wire choreography — reading each
// plugin-initiated request, validating its method string, responding, and
// (via the deliver hooks) sending the two engine-initiated callbacks — while
// the sink owns what happens to the decoded input at each stage and how the
// optional barrier advances.
//
// Two sinks implement it. engineStartupSink (startup.go) performs the full set
// of engine-side registrations between stages (registry, families, capabilities,
// commands, subscriptions, bridge dispatch, reactor signaling) and synchronizes
// concurrent plugins in a tier through the Server's StartupCoordinator barrier.
// hubStartupSink (subsystem.go) is minimal: it harvests the plugin's declared
// commands and schema, delivers nil config and nil registry, and runs a single
// connection with no barrier. New callers implement this interface rather than
// the driver growing a per-caller branch (ai/rules/plugins.md).
type startupSink interface {
	// conn returns the connection the handshake runs over. Called once, first.
	conn() *pluginipc.PluginConn

	// pluginName names the plugin in a refusal the driver itself makes.
	pluginName() string

	// registrationName names the registration the process runs, the name a
	// `<plugin>:<filter>` reference and a declared filter insertion carry as
	// their prefix. It differs from pluginName for an aliased block:
	// `bus { endpoint gr { internal bgp-gr; } }` runs "bgp-gr" as "gr".
	registrationName() string

	// onRegistration processes the decoded declare-registration input after the
	// driver validated the method string and before it responds OK. A non-nil
	// error aborts startup: the driver sends err.Error() to the plugin via
	// SendError, then returns the error. Sinks that mutate shared state roll
	// their own changes back before returning the error.
	onRegistration(input *rpc.DeclareRegistrationInput) error

	// deliverConfig sends the Stage-2 configure callback. Each sink builds its
	// own payload (engine: real config sections; hub: nil) and owns its own
	// delivery-error policy. A non-nil error aborts the handshake.
	deliverConfig(ctx context.Context) error

	// onCapabilities processes the decoded declare-capabilities input after the
	// driver validated the method string and before it responds OK. Same error
	// contract as onRegistration.
	onCapabilities(input *rpc.DeclareCapabilitiesInput) error

	// deliverRegistry sends the Stage-4 share-registry callback. Same payload
	// and error contract as deliverConfig.
	deliverRegistry(ctx context.Context) error

	// onReady processes the decoded ready input before the Ready->Running
	// transition (engine registers subscriptions, wires bridge dispatch, and
	// registers dispatcher commands). Same error contract as onRegistration.
	onReady(input *rpc.ReadyInput) error

	// onRunning runs after the Ready->Running transition succeeds and before
	// the final OK response (engine signals the reactor API-ready).
	onRunning()

	// publishTransport publishes the negotiated callback transport on the
	// connection captured by the driver, before onReady registers the startup
	// subscriptions. From onReady on, other plugins' events reach this one,
	// and a bridge plugin closes its pipe once it activates the bridge: an
	// event sent on the pipe before publication is never read and fails EOF.
	// Stop may have cleared the process's connection pointer; the captured
	// transport still owns the final response.
	publishTransport(conn *pluginipc.PluginConn, input *rpc.ReadyInput)

	// transition advances the barrier from one stage to the next and records
	// the new process stage. It returns false to abort the handshake without an
	// error sent to the plugin (the barrier already recorded the tier-wide
	// failure). Sinks with no barrier return true unconditionally.
	transition(from, to plugin.PluginStage) bool

	// readyParamsRefused records that the ready parameters did not parse, so
	// the startup subscriptions they carry were dropped. The handshake goes
	// on: the driver has already logged the refusal.
	readyParamsRefused(err error)

	// replayResultVersion returns the optional Stage 1 replay-result-version
	// this host advertises. Only a host serving update-route replay settlement
	// returns a positive version; hub sinks return zero.
	replayResultVersion() int
}

// runStartupHandshake drives the 5-stage plugin startup handshake over the
// sink's connection. It is the single implementation of the wire choreography
// shared by the engine and hub paths; every caller-specific effect lives behind
// the startupSink.
//
// Returns nil when the plugin reaches StageRunning. On a wire error, a method
// mismatch, a sink stage error, or a barrier abort it returns a non-nil error
// (the hub propagates it up its call stack; the engine ignores the value and
// relies on the process stage the sink recorded through transition).
func runStartupHandshake(ctx context.Context, sink startupSink) error {
	conn := sink.conn()
	if conn == nil {
		return errStartupConnClosed
	}

	// Stage 1: declare-registration (plugin-initiated).
	req, err := readStartupStage(ctx, sink, conn, plugin.StageRegistration)
	if err != nil {
		return fmt.Errorf("stage 1 read: %w", err)
	}
	if req.Method != rpc.MethodDeclareRegistration {
		var tb textbuf.Buffer
		_ = conn.SendError(ctx, req.ID, tb.Str("expected declare-registration, got ").Str(req.Method).String())
		return fmt.Errorf("stage 1: expected declare-registration, got %s", req.Method)
	}
	// The one decoder every reader of a declaration uses: JSON that is no
	// declaration, and a declaration carrying a key ze does not know, are both
	// refused here, before any check reads it (rpc.DecodeDeclaration).
	regInput, err := rpc.DecodeDeclaration(sink.pluginName(), req.Params)
	if err != nil {
		var tb textbuf.Buffer
		_ = conn.SendError(ctx, req.ID, tb.Str("invalid registration: ").Err(err).String())
		return fmt.Errorf("stage 1 parse: %w", err)
	}
	// The driver-phase checks of the Stage 1 table run before the sink sees
	// the declaration, in table order: the protocol version first, so a
	// text-era plugin gets that one refusal and no other (D-2), then the
	// filters and their insertions (stage1_checks.go).
	if err := stage1.RefuseDriverChecks(sink.pluginName(), sink.registrationName(), &regInput); err != nil {
		_ = conn.SendError(ctx, req.ID, err.Error())
		return err
	}
	// The table judged the declared version above. This call reads the version
	// both sides speak, which the answer carries.
	version, err := rpc.NegotiateProtocolVersion(sink.pluginName(), regInput.ProtocolVersion)
	if err != nil {
		_ = conn.SendError(ctx, req.ID, err.Error())
		return err
	}
	if err := sink.onRegistration(&regInput); err != nil {
		_ = conn.SendError(ctx, req.ID, err.Error())
		return err
	}
	if err := conn.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{
		ProtocolVersion:     version,
		PluginName:          sink.pluginName(),
		ReplayResultVersion: sink.replayResultVersion(),
	}); err != nil {
		return fmt.Errorf("stage 1 respond: %w", err)
	}

	// Barrier + Stage 2: configure (engine-initiated).
	if !sink.transition(plugin.StageRegistration, plugin.StageConfig) {
		return errStartupBarrierAborted
	}
	if err := runStartupWire(ctx, sink, plugin.StageConfig, regInput.ApplyBudget, sink.deliverConfig); err != nil {
		return err
	}
	if !sink.transition(plugin.StageConfig, plugin.StageCapability) {
		return errStartupBarrierAborted
	}

	// Stage 3: declare-capabilities (plugin-initiated). From here to the ready
	// request, an engine call the plugin makes is answered by the sink's
	// startup policy and the read goes on (readStartupStageServing).
	req, err = readStartupStageServing(ctx, sink, conn, plugin.StageCapability)
	if err != nil {
		return fmt.Errorf("stage 3 read: %w", err)
	}
	if req.Method != methodDeclareCapabilities {
		var tb textbuf.Buffer
		_ = conn.SendError(ctx, req.ID, tb.Str("expected declare-capabilities, got ").Str(req.Method).String())
		return fmt.Errorf("stage 3: expected declare-capabilities, got %s", req.Method)
	}
	var capsInput rpc.DeclareCapabilitiesInput
	if req.Params != nil {
		if err := json.Unmarshal(req.Params, &capsInput); err != nil {
			var tb textbuf.Buffer
			_ = conn.SendError(ctx, req.ID, tb.Str("invalid capabilities: ").Err(err).String())
			return fmt.Errorf("stage 3 parse: %w", err)
		}
	}
	var capsErr error
	if rawSink, ok := sink.(interface {
		onCapabilitiesRaw(json.RawMessage, *rpc.DeclareCapabilitiesInput) error
	}); ok {
		capsErr = rawSink.onCapabilitiesRaw(req.Params, &capsInput)
	} else {
		capsErr = sink.onCapabilities(&capsInput)
	}
	if capsErr != nil {
		_ = conn.SendError(ctx, req.ID, capsErr.Error())
		return capsErr
	}
	if err := conn.SendResult(ctx, req.ID, nil); err != nil {
		return fmt.Errorf("stage 3 respond: %w", err)
	}

	// Barrier + Stage 4: share-registry (engine-initiated).
	if !sink.transition(plugin.StageCapability, plugin.StageRegistry) {
		return errStartupBarrierAborted
	}
	if err := runStartupWire(ctx, sink, plugin.StageRegistry, 0, sink.deliverRegistry); err != nil {
		return err
	}
	if !sink.transition(plugin.StageRegistry, plugin.StageReady) {
		return errStartupBarrierAborted
	}

	// Stage 5: ready (plugin-initiated). An engine call made while Stage 4 or a
	// barrier held the plugin waits on the connection and is answered here,
	// before the ready request behind it.
	req, err = readStartupStageServing(ctx, sink, conn, plugin.StageReady)
	if err != nil {
		return fmt.Errorf("stage 5 read: %w", err)
	}
	if req.Method != methodReady {
		var tb textbuf.Buffer
		_ = conn.SendError(ctx, req.ID, tb.Str("expected ready, got ").Str(req.Method).String())
		return fmt.Errorf("stage 5: expected ready, got %s", req.Method)
	}
	// Transport and per-process wire delivery options ride in the ready params.
	// A parse failure is non-fatal: startup proceeds with a zero-value ReadyInput
	// (default wire options, no bridge transport), matching the pre-refactor
	// engine behavior. The params decode into their own value, published only on
	// success: encoding/json goes on past a field of the wrong type, so a failed
	// decode still holds every field that did parse, and applying those would
	// contradict the drop the refusal records.
	var readyInput rpc.ReadyInput
	if req.Params != nil {
		var decoded rpc.ReadyInput
		if perr := json.Unmarshal(req.Params, &decoded); perr != nil {
			logger().Warn("rpc startup: invalid ready params, the plugin's startup subscriptions are dropped",
				"plugin", sink.pluginName(), "error", perr,
				"code", CodeDoctorPluginSubscriptionDropped)
			sink.readyParamsRefused(perr)
		} else {
			readyInput = decoded
		}
	}
	// Publish the callback transport before onReady makes this plugin a
	// subscriber, so no event is sent on a pipe the SDK is about to close.
	sink.publishTransport(conn, &readyInput)
	if err := sink.onReady(&readyInput); err != nil {
		_ = conn.SendError(ctx, req.ID, err.Error())
		return err
	}

	// Final transition: Ready -> Running. Move the barrier BEFORE the OK below
	// so every plugin in the tier has registered its commands and reached
	// StageReady before any receives OK and starts its runtime event loop.
	if !sink.transition(plugin.StageReady, plugin.StageRunning) {
		return errStartupBarrierAborted
	}
	sink.onRunning()
	if err := conn.SendResult(ctx, req.ID, nil); err != nil {
		return fmt.Errorf("stage 5 respond: %w", err)
	}
	// A published bridge is not active until the SDK consumes the final ACK.
	// Even without OnStarted, startup MUST join the queued runtime-ready
	// receipt before callers can enter typed slots. The SDK loop answers only
	// after SetReady; a false unready result must not become a failed process.
	runtimeReceiptNeeded := regInput.StartedHandler
	if conn.HasBridge() {
		runtimeReceiptNeeded = true
	}
	if runtimeReceiptNeeded {
		if err := joinStartupInitialization(ctx, sink, conn, regInput.ApplyBudget); err != nil {
			return fmt.Errorf("stage 5 initialization: %w", err)
		}
	}
	return nil
}
