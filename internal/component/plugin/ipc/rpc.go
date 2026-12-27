// Design: docs/architecture/api/process-protocol.md — plugin process management
// Related: socketpair.go — package marker for plugin IPC
// Related: tls.go — TLS transport for external plugins

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// PluginConn provides typed RPC communication over a plugin connection.
// It embeds *rpc.Conn for low-level newline-framed JSON RPC and adds typed methods
// for each YANG RPC in the plugin protocol.
//
// PluginConn supports two wiring modes:
//   - Direct: NewPluginConn(conn, conn) -- read and write on the same connection.
//   - Muxed: NewMuxPluginConn(mux) -- all traffic via MuxConn (production path).
//     ReadRequest reads from MuxConn.Requests(), CallRPC/SendResult delegate to MuxConn.
type PluginConn struct {
	*rpc.Conn
	mux    *rpc.MuxConn                     // Non-nil for single-conn mode.
	bridge atomic.Pointer[rpc.DirectBridge] // Published after bridge transport negotiation.
	// filters batches the routes sent to this plugin's filters (filter_batch.go).
	filters filterBatcher
	// pendingStartup belongs to the sequential startup request reader. Configure
	// can receive the next stage before its callback waiter has been scheduled.
	pendingStartup *rpc.Request
	// startupState tracks background state RPCs offloaded during Stage 5
	// initialization (SendRuntimeReadyServing) that may still be running when
	// runtime request serving starts.
	startupState startupRequestTracker
}

// NewPluginConn creates a PluginConn that reads from readConn and writes to writeConn.
// For per-socket wiring (matching SDK pattern), pass the same conn for both arguments.
// For cross-socket wiring (test scenarios), pass different conns.
func NewPluginConn(readConn, writeConn net.Conn) *PluginConn {
	return &PluginConn{Conn: rpc.NewConn(readConn, writeConn)}
}

// NewMuxPluginConn creates a PluginConn backed by a MuxConn for single-connection mode.
// ReadRequest reads from MuxConn.Requests(), all outbound calls go through MuxConn.CallRPC().
func NewMuxPluginConn(mux *rpc.MuxConn) *PluginConn {
	return &PluginConn{mux: mux}
}

// ReadRequest reads the next plugin request. In muxed mode, reads from
// MuxConn.Requests() channel. In direct mode, reads from the underlying connection.
func (pc *PluginConn) ReadRequest(ctx context.Context) (*rpc.Request, error) {
	if pc.pendingStartup != nil {
		request := pc.pendingStartup
		pc.pendingStartup = nil
		return request, nil
	}
	if pc.mux == nil {
		return pc.Conn.ReadRequest(ctx)
	}
	select {
	case req, ok := <-pc.mux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-pc.mux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// HoldStartupRequest reads the plugin's next request and keeps it, unanswered,
// for the startup handshake: the next ReadRequest answers this same request
// before it reads the connection again. The daemon calls it at boot to read
// the Stage 1 declaration of an external plugin before it can parse the full
// config, so the answer, and every refusal a Stage 1 check gives, still
// travels on the request the plugin is waiting on.
//
// MUST be called before the startup handshake reads this connection, and from
// the one goroutine that owns the connection's startup: the kept request is
// not synchronized. A second call answers the kept request again and reads
// nothing.
func (pc *PluginConn) HoldStartupRequest(ctx context.Context) (*rpc.Request, error) {
	request, err := pc.ReadRequest(ctx)
	if err != nil {
		return nil, err
	}
	pc.pendingStartup = request
	return request, nil
}

// SetBridge publishes the negotiated bridge for engine->plugin callbacks.
// The startup owner MUST publish it before acknowledging ready and MUST NOT
// replace or clear it. Safe for concurrent use with transport readers.
func (pc *PluginConn) SetBridge(b *rpc.DirectBridge) {
	pc.bridge.Store(b)
}

// HasBridge reports whether bridge transport has been negotiated.
// The SDK can close its mux after receiving the ready acknowledgement, so
// server-side mux readers MUST NOT treat that close as a plugin-exited signal.
func (pc *PluginConn) HasBridge() bool {
	return pc.bridge.Load() != nil
}

// CallRPC sends an RPC and waits for the response.
// Routes through: bridge (if set) -> MuxConn (if set) -> direct Conn.
// Most typed methods call this; SendExecuteCommandAnswer has a typed bridge fast path.
func (pc *PluginConn) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if bridge := pc.bridge.Load(); bridge != nil {
		paramsRaw, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshal params: %w", err)
		}
		return bridge.SendCallback(ctx, method, paramsRaw)
	}
	if pc.mux != nil {
		return pc.mux.CallRPC(ctx, method, params)
	}
	return pc.Conn.CallRPC(ctx, method, params)
}

// CallBatchRPC sends a batch over the negotiated callback transport. Bridge
// publication commits the cutover even before the SDK activates its handlers.
// Raw JSON events MUST remain embedded values, not base64-encoded byte slices.
func (pc *PluginConn) CallBatchRPC(ctx context.Context, events [][]byte) (json.RawMessage, error) {
	if pc.bridge.Load() == nil {
		if pc.mux != nil {
			return pc.mux.CallBatchRPC(ctx, events)
		}
		return pc.Conn.CallBatchRPC(ctx, events)
	}
	rawEvents := make([]json.RawMessage, len(events))
	for i, e := range events {
		rawEvents[i] = json.RawMessage(e)
	}
	return pc.CallRPC(ctx, "ze-plugin-callback:deliver-batch", map[string]any{"events": rawEvents})
}

// SendResult sends a successful RPC response.
func (pc *PluginConn) SendResult(ctx context.Context, id uint64, data any) error {
	if pc.mux != nil {
		return pc.mux.SendResult(ctx, id, data)
	}
	return pc.Conn.SendResult(ctx, id, data)
}

// AnswerWriter returns the writer one answer sequence is written to. See
// rpc.Conn.AnswerWriter for what each Write owes.
func (pc *PluginConn) AnswerWriter(ctx context.Context) io.Writer {
	if pc.mux != nil {
		return pc.mux.AnswerWriter(ctx)
	}
	return pc.Conn.AnswerWriter(ctx)
}

// SendOK sends an empty successful RPC response.
func (pc *PluginConn) SendOK(ctx context.Context, id uint64) error {
	if pc.mux != nil {
		return pc.mux.SendOK(ctx, id)
	}
	return pc.Conn.SendOK(ctx, id)
}

// SendError sends an error RPC response.
func (pc *PluginConn) SendError(ctx context.Context, id uint64, message string) error {
	if pc.mux != nil {
		return pc.mux.SendError(ctx, id, message)
	}
	return pc.Conn.SendError(ctx, id, message)
}

// SendCodedError sends an error RPC response with a specific error code.
func (pc *PluginConn) SendCodedError(ctx context.Context, id uint64, code, message string) error {
	if pc.mux != nil {
		// MuxConn doesn't have SendCodedError, delegate to underlying conn.
		return pc.mux.SendError(ctx, id, code+": "+message)
	}
	return pc.Conn.SendCodedError(ctx, id, code, message)
}

// Close closes the underlying connection.
func (pc *PluginConn) Close() error {
	pc.filters.close()
	if pc.mux != nil {
		return pc.mux.Close()
	}
	return pc.Conn.Close()
}

// AbortRuntime ends a protocol-corrupt runtime transport before stopping its
// filter queue. A fatal ID collision MUST close the stream before canceling
// handlers, so none can answer under the occupied correlation identity while
// shutdown waits for a filter admission lock. Normal Close keeps its ordering.
// cancelAdmitted MUST cancel this connection's runtime request lifetimes; it
// runs after transport closure and before the filter admission lock. The caller
// MUST still join admitted handlers after this returns.
func (pc *PluginConn) AbortRuntime(cancelAdmitted context.CancelFunc) error {
	var err error
	if pc.mux != nil {
		// Production mux transports have one bidirectional connection.
		err = pc.mux.Close()
	} else {
		if writer := pc.Conn.WriteConn(); writer != nil {
			err = writer.Close()
		}
		if readErr := pc.Conn.Close(); readErr != nil {
			if !errors.Is(readErr, net.ErrClosed) {
				err = errors.Join(err, readErr)
			}
		}
	}
	cancelAdmitted()
	pc.filters.close()
	return err
}

// Err reports an observed transport failure without sending a probe.
// Safe for concurrent use, including during transport negotiation.
func (pc *PluginConn) Err() error {
	if bridge := pc.bridge.Load(); bridge != nil {
		if bridge.Activated() {
			return bridge.DeliveryError()
		}
	}
	var err error
	if pc.mux != nil {
		select {
		case <-pc.mux.Done():
			err = rpc.ErrMuxConnClosed
		default:
			return nil
		}
	} else {
		err = pc.Conn.Err()
	}
	if err != nil {
		// The SDK activates the published bridge before closing startup IPC.
		// Recheck after observing IPC failure so that cutover is not a failure.
		if bridge := pc.bridge.Load(); bridge != nil {
			if bridge.Activated() {
				return bridge.DeliveryError()
			}
		}
	}
	return err
}

// --- Stage RPCs ---

// sendDeclareRegistration sends Stage 1: declare-registration to the engine.
func (pc *PluginConn) sendDeclareRegistration(ctx context.Context, input *rpc.DeclareRegistrationInput) error {
	_, err := pc.CallRPC(ctx, rpc.MethodDeclareRegistration, input)
	return err
}

// SendConfigure sends Stage 2: configure to the plugin.
//
// claims is the union of exclusive runtime roles claimed by the plugins in this
// daemon's startup set (rpc.ConfigureInput.Claims). busCatalog is the settled
// catalog of messages registered on the daemon's bus (rpc.ConfigureInput.BusCatalog).
// participantFilter is this participant's compiled bus filter
// (rpc.ConfigureInput.ParticipantFilter). All three ride the configure callback
// rather than separate messages because Stage 2 is part of the sequential
// startup handshake: it completes before Stage 5 (ready) and therefore before
// the reactor starts peers. Pass nil when the caller has none to share (the hub
// subsystem sink).
func (pc *PluginConn) SendConfigure(
	ctx context.Context,
	sections []rpc.ConfigSection,
	claims []string,
	busCatalog []rpc.BusCatalogEntry,
	participantFilter *rpc.BusParticipantFilter,
) error {
	input := &rpc.ConfigureInput{
		Sections:          sections,
		Claims:            claims,
		BusCatalog:        busCatalog,
		ParticipantFilter: participantFilter,
	}
	_, err := pc.CallRPC(ctx, "ze-plugin-callback:configure", input)
	return err
}

// SendParticipantFilter delivers an updated compiled bus filter to a running
// plugin after the daemon rebuilds its bus delivery graph.
func (pc *PluginConn) SendParticipantFilter(ctx context.Context, filter *rpc.BusParticipantFilter) error {
	input := &rpc.ParticipantFilterInput{Filter: filter}
	_, err := pc.CallRPC(ctx, rpc.MethodParticipantFilter, input)
	return err
}

// sendDeclareCapabilities sends Stage 3: declare-capabilities to the engine.
func (pc *PluginConn) sendDeclareCapabilities(ctx context.Context, input *rpc.DeclareCapabilitiesInput) error {
	_, err := pc.CallRPC(ctx, "ze-plugin-engine:declare-capabilities", input)
	return err
}

// SendShareRegistry sends Stage 4: share-registry to the plugin.
func (pc *PluginConn) SendShareRegistry(ctx context.Context, commands []rpc.RegistryCommand) error {
	input := &rpc.ShareRegistryInput{Commands: commands}
	_, err := pc.CallRPC(ctx, "ze-plugin-callback:share-registry", input)
	return err
}

// SendReady sends Stage 5: ready to the engine.
func (pc *PluginConn) SendReady(ctx context.Context) error {
	_, err := pc.CallRPC(ctx, "ze-plugin-engine:ready", nil)
	return err
}

// SendPostStartup notifies the plugin that every startup phase has completed
// and both the plugin registry and the dispatcher command registry have been
// frozen. Plugins that registered a handler via OnAllPluginsReady run it on
// receipt; others silently no-op. Delivered best-effort: callers are expected
// to swallow transient errors (closed connection, timeout) rather than treat
// them as fatal.
func (pc *PluginConn) SendPostStartup(ctx context.Context) error {
	_, err := pc.CallRPC(ctx, "ze-plugin-callback:post-startup", nil)
	return err
}

// SendRoutingActivate invokes ze-plugin-callback:routing-activate on the plugin
// over whichever transport is active (DirectBridge for internal plugins,
// MuxConn for external plugins) with empty "{}" payload (all/default).
// Returning an error indicates the plugin refused activation or the transport
// failed.
func (pc *PluginConn) SendRoutingActivate(ctx context.Context) error {
	return pc.SendRoutingActivateInstances(ctx, nil)
}

// SendRoutingActivateInstances invokes ze-plugin-callback:routing-activate on
// the plugin scoped to networkInstances. When networkInstances is empty, the
// JSON wire payload is exact "{}" bytes.
func (pc *PluginConn) SendRoutingActivateInstances(ctx context.Context, networkInstances []string) error {
	input := &rpc.RoutingActivateInput{}
	if len(networkInstances) > 0 {
		if err := rpc.ValidateRoutingActivateInstances(networkInstances); err != nil {
			return err
		}
		input.NetworkInstances = networkInstances
	}
	_, err := pc.CallRPC(ctx, rpc.MethodRoutingActivate, input)
	return err
}

// --- Runtime RPCs ---

// SendDeliverEvent sends a BGP event to the plugin via callback.
func (pc *PluginConn) SendDeliverEvent(ctx context.Context, eventJSON string) error {
	input := &rpc.DeliverEventInput{Event: eventJSON}
	_, err := pc.CallRPC(ctx, "ze-plugin-callback:deliver-event", input)
	return err
}

// SendDeliverBatch sends multiple BGP events to the plugin in a single batch.
// Uses a pooled buffer to construct the JSON-RPC frame directly, bypassing
// json.Marshal and FrameWriter.Write allocations. One write + one ack per batch.
func (pc *PluginConn) SendDeliverBatch(ctx context.Context, events []string) error {
	rawEvents := make([][]byte, len(events))
	for i, e := range events {
		b, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("marshal event %d: %w", i, err)
		}
		rawEvents[i] = b
	}
	_, err := pc.CallBatchRPC(ctx, rawEvents)
	return err
}

// SendEncodeNLRI requests NLRI encoding from the plugin. Returns hex result.
func (pc *PluginConn) SendEncodeNLRI(ctx context.Context, family string, args []string) (string, error) {
	input := &rpc.EncodeNLRIInput{Family: family, Args: args}
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:encode-nlri", input)
	if err != nil {
		return "", err
	}
	var decoded struct {
		Hex string `json:"hex"`
	}
	if err := json.Unmarshal(result, &decoded); err != nil {
		return "", fmt.Errorf("unmarshal encode-nlri result: %w", err)
	}
	return decoded.Hex, nil
}

// SendDecodeNLRI requests NLRI decoding from the plugin. Returns JSON result.
// addPath states whether each NLRI in hex carries a 4-octet Path Identifier
// ahead of it (RFC 7911 Section 3).
// withdraw selects MP_UNREACH withdrawal semantics; false means announcement.
func (pc *PluginConn) SendDecodeNLRI(ctx context.Context, family, hex string, addPath, withdraw bool) (string, error) {
	input := &rpc.DecodeNLRIInput{Family: family, Hex: hex, AddPath: addPath, Withdraw: withdraw}
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:decode-nlri", input)
	if err != nil {
		return "", err
	}
	var decoded rpc.DecodeNLRIOutput
	if err := json.Unmarshal(result, &decoded); err != nil {
		return "", fmt.Errorf("unmarshal decode-nlri result: %w", err)
	}
	return string(decoded.JSON), nil
}

// methodExecuteCommand is the engine-to-plugin RPC that runs one command the
// plugin registered. Spelled once because two readings of its answer send it.
const methodExecuteCommand = "ze-plugin-callback:execute-command"

// errRecordAnswerNeedsMux refuses an answer on a connection with no
// multiplexer. An answer is many lines routed by id, and only MuxConn routes
// them; a direct Conn reads one frame for one call and would take the head line
// for the whole result. Production wires every plugin through NewMuxPluginConn
// (Process.attachConn), so this names a test wiring rather than a peer.
var errRecordAnswerNeedsMux = errors.New(
	"execute-command answer: this connection has no multiplexer to route an answer's lines")

// SendExecuteCommandAnswer asks the plugin to run one command and returns its
// answer: the head that states how each record is read, the records the walk
// produced, and the terminator carrying the counts.
//
// Every peer on the wire writes that sequence, for EVERY answer, and nothing is
// declared: one answer has one encoding, so the reader knows which frame is
// arriving before it reads the first line rather than guessing from what
// arrived (R-1 of spec-record-answers-1-sdk-path).
//
// The direct bridge is the one transport that carries no line, so its result is
// one marshaled value. It answers the same shape through rpc.NewAnswer, so one
// caller reads one shape whichever transport carried it.
//
// What the engine holds for an answer is bounded by the reader and never by the
// plugin: MuxConn queues at most answerQueueMaxBytes of payload for one answer
// and ends it with rpc.ErrAnswerQueueFull when a consumer falls that far behind, each
// line is at most rpc.MaxMessageSize, and the connection ending ends every
// answer still open (endPendingAnswers, pkg/plugin/rpc/mux.go). A plugin that
// never writes a terminator therefore costs the queue and the caller's deadline,
// not the engine's memory.
//
// The caller MUST range over Answer.Records to its end, or stop that range
// deliberately, and MUST read Answer.Verdict, Answer.Err and Answer.Message
// after the range has returned (rpc.Answer).
func (pc *PluginConn) SendExecuteCommandAnswer(ctx context.Context, input *rpc.ExecuteCommandInput) (*rpc.Answer, error) {
	if bridge := pc.bridge.Load(); bridge != nil {
		return bridgeAnswer(ctx, bridge, input)
	}
	if pc.mux == nil {
		return nil, errRecordAnswerNeedsMux
	}
	return pc.mux.CallAnswer(ctx, methodExecuteCommand, input)
}

// bridgeAnswer runs one command over the in-process bridge and returns its
// value as an answer. The bridge replaced the pipe, so there is no line to
// carry a record on and no frame to read: the typed slot answers a built value,
// and a bridge that has no such slot yet reaches the same handler through the
// generic callback path. The typed slot has no place for a network instance, so
// a request that names one takes the generic path, which carries the whole
// input: the slot would run the bare command in its place.
func bridgeAnswer(ctx context.Context, bridge *rpc.DirectBridge, input *rpc.ExecuteCommandInput) (*rpc.Answer, error) {
	typed := bridge.HasExecuteCommand()
	if input.Instance != "" {
		typed = false
	}
	if typed {
		out, err := bridge.ExecuteCommand(ctx, input.Serial, input.Command, input.Args, input.Peer, input.Pipe)
		if err != nil {
			return nil, err
		}
		return valueAnswer(out), nil
	}
	out, err := executeCommandValue(ctx, bridge, input)
	if err != nil {
		return nil, err
	}
	return valueAnswer(out), nil
}

// SendExecuteCommand asks the plugin to run one command and returns the whole
// answer as one value: the status the answer opened with and the document its
// records carry.
//
// It is the buffered reading of the frame SendExecuteCommandAnswer walks. One
// wire carries the answer and this one holds it, so a caller that must bound its
// memory takes the other (routeToProcess,
// internal/component/plugin/server/command.go).
func (pc *PluginConn) SendExecuteCommand(ctx context.Context, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
	answer, err := pc.SendExecuteCommandAnswer(ctx, input)
	if err != nil {
		return nil, err
	}
	return ExecuteCommandValue(answer)
}

// ExecuteCommandValue walks answer to its end and rebuilds the value the command
// produced: the actual verdict and original terminator beside the document
// its records collapse to. answer MUST NOT be nil; SendExecuteCommandAnswer returns one for
// every transport.
//
// A walk that ended within rpc.AnswerBufferThreshold records arrives as one
// document already, and that document is taken as it stands, so the value is
// byte for byte the value the same command produced before the record frame
// existed (AC-5 of spec-record-answers-1-sdk-path). A longer walk collapses
// through rpc.CollapseRecords, the one collapse both ends of the connection use.
func ExecuteCommandValue(answer *rpc.Answer) (*rpc.ExecuteCommandOutput, error) {
	document, collapseErr := rpc.CollapseAnswer(answer)

	// Read after the range, never before: the range is what fills them.
	if err := answer.Err(); err != nil {
		return nil, fmt.Errorf("execute-command answer: %w", err)
	}
	if collapseErr != nil {
		return nil, fmt.Errorf("execute-command answer: %w", collapseErr)
	}
	metadata, metadataErr := answer.RecordAnswerMetadata()
	if metadataErr != nil {
		return nil, metadataErr
	}
	// A completed no-data answer keeps its absent document and exact tail,
	// including zero counts, failure text and warning lines.
	metadata.DocumentAbsent = len(document) == 0
	if metadata.DocumentAbsent {
		if message := answer.Message(); message != "" {
			return &rpc.ExecuteCommandOutput{Status: answer.Verdict(), Data: json.RawMessage(message), RecordAnswer: metadata}, nil
		}
	}
	return &rpc.ExecuteCommandOutput{Status: answer.Verdict(), Data: document, RecordAnswer: metadata}, nil
}

// executeCommandValue sends one execute-command over the bridge's generic
// callback path and reads the one marshaled value it answers with.
func executeCommandValue(ctx context.Context, bridge *rpc.DirectBridge, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
	params, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("marshal params: %w", err)
	}
	result, err := bridge.SendCallback(ctx, methodExecuteCommand, params)
	if err != nil {
		return nil, err
	}
	var out rpc.ExecuteCommandOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal execute-command result: %w", err)
	}
	return &out, nil
}

// valueAnswer is the answer a transport carrying one marshaled value gives its
// caller. Original-record metadata retains its exact tail and document
// absence. A built value without that metadata supplies one document or none,
// with the status-derived failure or warning on its terminator.
//
// A value the plugin built is one row, and a plugin that answered with no data
// at all is none, which is what the wire producer states for the same answer
// (WriteDocumentAnswer, pkg/plugin/rpc/answer_write.go). A value stating a
// failure carries its reason on the TERMINATOR and no record, exactly as the
// wire producer writes the same failure (executeCommandAnswer,
// pkg/plugin/sdk/sdk_callbacks.go), so the two transports state one outcome one
// way.
//
// A nil output is a transport that ran the command and reported nothing, which is
// the empty answer rather than no answer: every path out of
// SendExecuteCommandAnswer gives its caller one answer to read.
func valueAnswer(out *rpc.ExecuteCommandOutput) *rpc.Answer {
	head := rpc.AnswerTail{Type: rpc.AnswerTypeDocument}
	if out == nil {
		return rpc.NewAnswer(head, rpc.AnswerTail{}, nil)
	}
	if metadata := out.RecordAnswer; metadata != nil {
		if err := metadata.Validate(out.Status); err != nil {
			return rpc.NewAnswer(head, rpc.AnswerTail{Message: err.Error()}, nil)
		}
		if metadata.DocumentAbsent {
			// A no-record failure retains its pre-existing raw Data reason. This
			// equality checks that representation only after explicit provenance;
			// it never infers absence from a document's bytes or JSON keys.
			if string(out.Data) != metadata.Message {
				return rpc.NewAnswer(head, rpc.AnswerTail{Message: "execute-command absent document has inconsistent failure data"}, nil)
			}
			return rpc.NewAnswer(head, metadata.Tail(), nil)
		}
		if len(out.Data) == 0 {
			return rpc.NewAnswer(head, rpc.AnswerTail{Message: "execute-command record document is absent without absence provenance"}, nil)
		}
		if !json.Valid(out.Data) {
			return rpc.NewAnswer(head, rpc.AnswerTail{Message: "execute-command record document is invalid JSON"}, nil)
		}
		return rpc.NewAnswer(head, metadata.Tail(), slices.Values([]rpc.Record{{Item: out.Data}}))
	}
	if out.Status == rpc.StatusError {
		return rpc.NewAnswer(head, rpc.AnswerTail{Message: failureReason(out.Data)}, nil)
	}
	// A built value's declared warning survives the same zero-or-one
	// document projection as its successful payload.
	tail := rpc.AnswerTail{Warning: out.Status == rpc.StatusWarning}
	if len(out.Data) == 0 {
		return rpc.NewAnswer(head, tail, nil)
	}
	tail.Count = 1
	return rpc.NewAnswer(head, tail, slices.Values([]rpc.Record{{Item: out.Data}}))
}

// SendConfigVerify sends a config verification request to the plugin.
// Returns the plugin's validation result (status + optional error + warnings).
func (pc *PluginConn) SendConfigVerify(ctx context.Context, sections []rpc.ConfigSection) (*rpc.ConfigVerifyOutput, error) {
	return pc.SendConfigVerifyWithOrigin(ctx, sections, nil)
}

// SendConfigVerifyWithOrigin sends a config verification request carrying an
// optional trusted committing session origin.
func (pc *PluginConn) SendConfigVerifyWithOrigin(ctx context.Context, sections []rpc.ConfigSection, origin *rpc.VerifyOrigin) (*rpc.ConfigVerifyOutput, error) {
	input := &rpc.ConfigVerifyInput{Sections: sections, Origin: origin}
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:config-verify", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ConfigVerifyOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal config-verify result: %w", err)
	}
	return &out, nil
}

// SendConfigApply sends a config apply request to the plugin.
// Returns the plugin's apply result (status + optional error).
func (pc *PluginConn) SendConfigApply(ctx context.Context, sections []rpc.ConfigDiffSection) (*rpc.ConfigApplyOutput, error) {
	input := &rpc.ConfigApplyInput{Sections: sections}
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:config-apply", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal config-apply result: %w", err)
	}
	return &out, nil
}

// SendConfigRollback sends a config rollback request to the plugin. The plugin
// is expected to undo any changes applied under this transaction (typically
// via its SDK journal) and return without error. A non-nil error implies the
// plugin is broken and needs restart; the transaction orchestrator reports it
// with CodeBroken in the rollback ack.
func (pc *PluginConn) SendConfigRollback(ctx context.Context, txID string) error {
	input := struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID}
	_, err := pc.CallRPC(ctx, "ze-plugin-callback:config-rollback", input)
	return err
}

// SendConfigCommitted tells the plugin that the transaction committed, so the
// config-apply it accepted in it is permanent. The SDK closes its rollback gate
// on it: a later transaction's config-rollback then reaches the plugin's
// rollback handler only if the plugin applied in that later transaction.
func (pc *PluginConn) SendConfigCommitted(ctx context.Context, txID string) error {
	input := struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID}
	_, err := pc.CallRPC(ctx, "ze-plugin-callback:config-committed", input)
	return err
}

// SendConfigComplete waits for a matching whole-reload completion receipt.
func (pc *PluginConn) SendConfigComplete(ctx context.Context, input *rpc.ConfigCompleteInput) error {
	raw, err := pc.CallRPC(ctx, "ze-plugin-callback:config-complete", input)
	if err != nil {
		return err
	}
	var decoded struct {
		rpc.ConfigCompleteOutput
		Accepted *bool `json:"accepted"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return fmt.Errorf("decode config completion: %w", err)
	}
	if decoded.Accepted == nil {
		return fmt.Errorf("config completion receipt requires an explicit boolean accepted decision")
	}
	out := decoded.ConfigCompleteOutput
	out.Accepted = *decoded.Accepted
	if out.TransactionID != input.TransactionID {
		return fmt.Errorf("config completion receipt does not match transaction %s", input.TransactionID)
	}
	if out.Accepted != input.Accepted {
		return fmt.Errorf("config completion receipt has the wrong decision for transaction %s", input.TransactionID)
	}
	if out.Status != rpc.StatusOK {
		return fmt.Errorf("config completion %s: %s", out.Status, out.Error)
	}
	return ctx.Err()
}

// SendSourcePolicy waits for actual owner completion and an exact receipt.
// The caller MUST preserve the captured owner lifetime across this call.
func (pc *PluginConn) SendSourcePolicy(ctx context.Context, input rpc.SourcePolicyInput) error {
	if err := input.Validate(time.Now()); err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(ctx, time.UnixMilli(input.DeadlineMS))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	// The owner commits against the deadline it receives, so it must see the
	// derived context's deadline: the earlier of the caller's budget and the
	// request's own. WithDeadline above guarantees one is set.
	deadline, _ := ctx.Deadline()
	input.DeadlineMS = deadline.UnixMilli()
	raw, err := pc.CallRPC(ctx, "ze-plugin-callback:source-policy", input)
	if err != nil {
		return err
	}
	var out rpc.SourcePolicyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("decode source-policy receipt: %w", err)
	}
	if out.TransactionID != input.TransactionID {
		return fmt.Errorf("source-policy receipt transaction mismatch")
	}
	if out.Operation != input.Operation {
		return fmt.Errorf("source-policy receipt operation mismatch")
	}
	if out.Source != input.Source {
		return fmt.Errorf("source-policy receipt source identity mismatch")
	}
	if out.NextPolicyEpoch != input.NextPolicyEpoch {
		return fmt.Errorf("source-policy receipt target epoch mismatch")
	}
	if out.Status != rpc.StatusOK {
		return fmt.Errorf("source-policy %s: %s", out.Status, out.Error)
	}
	if out.Error != "" {
		return fmt.Errorf("source-policy success receipt contains error: %s", out.Error)
	}
	return ctx.Err()
}

// SendConfigOperationDecompose sends one operation decomposition request.
func (pc *PluginConn) SendConfigOperationDecompose(ctx context.Context, input *rpc.ConfigOperationDecomposeInput) (*rpc.ConfigOperationDecomposeOutput, error) {
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:config-operation-decompose", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ConfigOperationDecomposeOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal config-operation-decompose result: %w", err)
	}
	return &out, nil
}

// SendConfigOperationVerify sends one operation verification request.
func (pc *PluginConn) SendConfigOperationVerify(ctx context.Context, input *rpc.ConfigOperationVerifyInput) (*rpc.ConfigOperationVerifyOutput, error) {
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:config-operation-verify", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ConfigOperationVerifyOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal config-operation-verify result: %w", err)
	}
	return &out, nil
}

// SendConfigOperationApply sends one operation apply request.
func (pc *PluginConn) SendConfigOperationApply(ctx context.Context, input *rpc.ConfigOperationApplyInput) (*rpc.ConfigOperationApplyOutput, error) {
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:config-operation-apply", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ConfigOperationApplyOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal config-operation-apply result: %w", err)
	}
	return &out, nil
}

// SendConfigOperationRollback sends operation rollback for a transaction.
func (pc *PluginConn) SendConfigOperationRollback(ctx context.Context, input *rpc.ConfigOperationRollbackInput) (*rpc.ConfigOperationRollbackOutput, error) {
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:config-operation-rollback", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ConfigOperationRollbackOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal config-operation-rollback result: %w", err)
	}
	return &out, nil
}

// SendConfigOperationCommit acknowledges reversible operation commit.
func (pc *PluginConn) SendConfigOperationCommit(ctx context.Context, input *rpc.ConfigOperationCommitInput) (*rpc.ConfigOperationCommitOutput, error) {
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:config-operation-commit", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ConfigOperationCommitOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal config-operation-commit result: %w", err)
	}
	return &out, nil
}

// SendValidateOpen sends a validate-open request to the plugin.
// Returns the plugin's validation result (accept/reject with optional NOTIFICATION codes).
func (pc *PluginConn) SendValidateOpen(ctx context.Context, input *rpc.ValidateOpenInput) (*rpc.ValidateOpenOutput, error) {
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:validate-open", input)
	if err != nil {
		return nil, err
	}
	var out rpc.ValidateOpenOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal validate-open result: %w", err)
	}
	return &out, nil
}

// SendPeerReady asks the plugin whether a peer may start. The caller MUST pass
// the output through PeerReadyOutput.Check before it reads the answer: this
// decodes what the plugin wrote and judges nothing.
func (pc *PluginConn) SendPeerReady(ctx context.Context, input *rpc.PeerReadyInput) (*rpc.PeerReadyOutput, error) {
	result, err := pc.CallRPC(ctx, rpc.MethodPeerReady, input)
	if err != nil {
		return nil, err
	}
	var out rpc.PeerReadyOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal peer-ready result: %w", err)
	}
	return &out, nil
}

// SendEnrichShow requests show enrichment from the plugin.
func (pc *PluginConn) SendEnrichShow(ctx context.Context, input *rpc.EnrichShowInput) (*rpc.EnrichShowOutput, error) {
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:enrich-show", input)
	if err != nil {
		return nil, err
	}
	var out rpc.EnrichShowOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal enrich-show result: %w", err)
	}
	return &out, nil
}

// SendDoctorCheck invokes a plugin's doctor check callback and returns diagnostics.
// SendDrain asks the plugin to drain its protocol before the daemon stops
// and waits for its answer. The call MUST run under a context that outlives
// the drain deadline: a mux call whose context ends drops its answer, so the
// deadline bounds how long the caller reads, never this call (server/drain.go).
func (pc *PluginConn) SendDrain(ctx context.Context, input *rpc.DrainInput) error {
	_, err := pc.CallRPC(ctx, rpc.MethodDrain, input)
	return err
}

func (pc *PluginConn) SendDoctorCheck(ctx context.Context, name string) (*rpc.DoctorCheckOutput, error) {
	input := &rpc.DoctorCheckInput{Name: name}
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:doctor-check", input)
	if err != nil {
		return nil, err
	}
	var out rpc.DoctorCheckOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal doctor-check result: %w", err)
	}
	return &out, nil
}

// SendDriftCheck invokes a plugin's read-only dataplane drift check callback
// for one declared subsystem over whichever transport is active (DirectBridge
// or MuxConn).
func (pc *PluginConn) SendDriftCheck(ctx context.Context, subsystem string) (*rpc.DriftCheckOutput, error) {
	input := rpc.DriftCheckInput{Subsystem: subsystem}
	result, err := pc.CallRPC(ctx, "ze-plugin-callback:drift-check", input)
	if err != nil {
		return nil, err
	}
	var out rpc.DriftCheckOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal drift-check result: %w", err)
	}
	if out.Subsystem == "" {
		out.Subsystem = subsystem
	}
	if out.Findings == nil {
		out.Findings = []rpc.DriftFinding{}
	}
	return &out, nil
}

// SendResolverCacheClear asks the plugin to clear one of the resolver caches
// it declared at Stage 1 and returns how many entries it removed.
func (pc *PluginConn) SendResolverCacheClear(ctx context.Context, input *rpc.ResolverCacheClearInput) (*rpc.ResolverCacheClearOutput, error) {
	result, err := pc.CallRPC(ctx, rpc.MethodResolverCacheClear, input)
	if err != nil {
		return nil, err
	}
	var out rpc.ResolverCacheClearOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("unmarshal resolver-cache-clear result: %w", err)
	}
	return &out, nil
}

// SendBye sends a shutdown request to the plugin.
func (pc *PluginConn) SendBye(ctx context.Context, reason string) error {
	input := &rpc.ByeInput{Reason: reason}
	_, err := pc.CallRPC(ctx, "ze-plugin-callback:bye", input)
	return err
}

// failureReason is the terminator's message for a value frame that stated a
// failure: the payload the plugin built, which is the text its caller has always
// reported, and the fixed text when it built none. A failure that said nothing
// would reach the caller as a completed answer (rpc.Verdict).
func failureReason(data []byte) string {
	if len(data) > 0 {
		return string(data)
	}
	return rpc.AnswerFailureUnstated
}
