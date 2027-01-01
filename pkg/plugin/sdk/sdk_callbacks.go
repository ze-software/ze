// Design: docs/architecture/api/process-protocol.md — callback registration methods
// Design: docs/architecture/api/commands.md — the pipe list an OnExecuteCommand handler receives
// Overview: sdk.go — plugin SDK core

package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ConfigureHandler handles Stage 2 config delivery. Return nil to accept, error to reject.
type ConfigureHandler func([]ConfigSection) error

// ShareRegistryHandler handles Stage 4 registry delivery.
type ShareRegistryHandler func([]RegistryCommand)

// EventHandler handles runtime text event delivery (one JSON-encoded event string per call).
type EventHandler func(event string) error

// StructuredEventHandler handles structured event delivery via DirectBridge.
// Each element is a *rpc.StructuredEvent.
type StructuredEventHandler func(events []any) error

// ByeHandler completes removal before acknowledging it. An error keeps the
// plugin running so the engine can retain its dependencies and retry removal.
type ByeHandler func(reason string) error

// EncodeNLRIHandler handles NLRI encoding requests. Returns hex-encoded NLRI.
type EncodeNLRIHandler func(family string, args []string) (string, error)

// DecodeNLRIHandler handles NLRI decoding requests. Returns a Go value (JSON-marshaled by the SDK).
// addPath states whether each NLRI in hex carries a 4-octet Path Identifier
// ahead of it (RFC 7911 Section 3).
// withdraw selects MP_UNREACH withdrawal semantics rather than announcement semantics.
type DecodeNLRIHandler func(family string, hex string, addPath, withdraw bool) (any, error)

// ExecuteCommandHandler handles command execution requests.
// Returns status, data (JSON-marshaled by the SDK), and error.
//
// pipe is the command's own share of the pipe chain the operator typed: the
// operations this plugin declared for the command (a Registration Pipes entry
// with an Argument), in the order typed, each with its decoded argument words.
// It is nil when the line declared none. The engine runs every other operation
// of the chain over the answer, so a handler that declared operations computes
// with this list and answers data; one that declared none ignores it. The words
// never reach args.
//
// A command that walks a large collection returns a Records as its data: the
// walk itself rather than the collection it would build. The SDK then writes
// the answer one row at a time and holds no more than one row, and the handler
// MUST keep whatever those rows read alive until it returns, because the walk
// runs before the call it was returned from is answered
// (Records, pkg/plugin/records.go).
//
// Every other data value keeps the answer it has always had: one marshaled
// value in ExecuteCommandOutput.Data, byte for byte.
type ExecuteCommandHandler func(serial, command string, args []string, peer string, pipe []PipeOperation) (string, any, error)

// ExecuteInstanceCommandHandler is ExecuteCommandHandler for a plugin that
// declares commands which answer in a network instance (CommandDecl.Instance).
// instance is the one the operator named, and the zero value for the bare command. The
// handler MUST answer a named instance with the data of that instance alone,
// and MUST answer an error where it cannot, never the bare command's data.
type ExecuteInstanceCommandHandler func(instance CommandInstance, serial, command string, args []string, peer string, pipe []PipeOperation) (string, any, error)

// ConfigVerifyHandler handles config verification in the reload pipeline.
// Return nil to accept the candidate config, error to reject.
type ConfigVerifyHandler func([]ConfigSection) error

// ConfigApplyHandler handles config apply in the reload pipeline.
type ConfigApplyHandler func([]ConfigDiffSection) error

// ConfigRollbackHandler handles config rollback in the transaction protocol.
type ConfigRollbackHandler func(txID string) error

// ConfigCommittedHandler handles the commit of a transaction the plugin
// applied in: no rollback can undo that apply any more.
type ConfigCommittedHandler func(txID string) error

// ConfigOperationDecomposeHandler handles operation decomposition.
type ConfigOperationDecomposeHandler func(ConfigOperationDecomposeInput) (*ConfigOperationDecomposeOutput, error)

// ConfigOperationVerifyHandler handles operation verification.
type ConfigOperationVerifyHandler func(ConfigOperationVerifyInput) error

// ConfigOperationApplyHandler handles applying one config operation.
type ConfigOperationApplyHandler func(ConfigOperationApplyInput) (*ConfigOperationApplyOutput, error)

// ConfigOperationRollbackHandler handles rolling back config operations.
type ConfigOperationRollbackHandler func(ConfigOperationRollbackInput) error

// ConfigOperationCommitHandler acknowledges reversible operation commit.
type ConfigOperationCommitHandler func(ConfigOperationCommitInput) error

// ValidateOpenHandler handles OPEN validation requests. Returns accept/reject decision.
type ValidateOpenHandler func(*ValidateOpenInput) *ValidateOpenOutput

// PeerReadyHandler answers whether a peer may start (OnPeerReady).
type PeerReadyHandler func(*PeerReadyInput) *PeerReadyOutput

// FilterEvaluator judges one route for a filter, on either transport: the
// verdict and the sets, or an error that fails the route under the filter's
// on-error (OnFilter).
type FilterEvaluator func(route *FilterRoute) (*FilterUpdateOutput, error)

// FilterRoute is one route a filter judges (rpc.FilterRoute).
type FilterRoute = rpc.FilterRoute

// DoctorCheckHandler handles doctor check requests. Receives the check name, returns diagnostics.
// Each diagnostic sets Fix to the command that clears it; the answer carries
// Fix to the daemon unchanged.
type DoctorCheckHandler func(name string) ([]rpc.DoctorCheckDiagnostic, error)

// EnrichShowHandler handles show enrichment requests. Receives the command, key, mode
// ("detail" or "brief"), and base data map. Returns enrichment data to merge into the base map.
type EnrichShowHandler func(command, key, mode string, base map[string]any) (map[string]any, error)

// StartedHandler initializes local runtime resources after ready, before the
// event loop. It MUST return only when those resources are usable. The engine
// MUST join its runtime-ready receipt before starting a dependent tier.
// Do NOT call DispatchCommand from here targeting other plugins; use AllPluginsReadyHandler.
type StartedHandler func(ctx context.Context) error

// AllPluginsReadyHandler runs via the event loop after all plugins are loaded and registries frozen.
// This is the only safe place to DispatchCommand targeting another plugin at startup.
type AllPluginsReadyHandler func() error

// RoutingActivateHandler activates a routing protocol plugin when the engine
// delivers ze-plugin-callback:routing-activate in ascending rib/distance order.
type RoutingActivateHandler func(ctx context.Context) error

// RoutingActivateInputHandler activates a routing protocol plugin with the
// decoded RoutingActivateInput (including optional NetworkInstances bucket)
// when the engine delivers ze-plugin-callback:routing-activate.
type RoutingActivateInputHandler func(ctx context.Context, input rpc.RoutingActivateInput) error

// initCallbackDefaults registers default handlers for callbacks that have
// graceful no-handler behavior (accept/no-op). Called from constructors.
func (p *Plugin) initCallbackDefaults() {
	p.callbacks = map[string]callbackHandler{
		// Events: no-op when no handler registered.
		callbackDeliverEvent: func(json.RawMessage) (json.RawMessage, error) { return nil, nil },
		callbackDeliverBatch: func(json.RawMessage) (json.RawMessage, error) { return nil, nil },
		// A refused removal can redeliver the committed configuration without
		// killing the live plugin or losing its retryable cleanup state.
		callbackConfigure: func(params json.RawMessage) (json.RawMessage, error) {
			return nil, p.handleConfigure(params)
		},
		// Config verify: a plugin that can apply a change accepts it when it
		// registered no verify handler, and one that cannot is refused here,
		// before any participant applies.
		callbackConfigVerify: p.configVerifyCallback(acceptConfigSections),
		// Config apply: refused until OnConfigApply or DeclareAppliesNothing
		// replaces it. Verify already refused such a plugin, so this answers
		// only an engine that skipped verify, and it never answers OK.
		callbackConfigApply: p.refuseConfigApply,
		callbackConfigRollback: func(json.RawMessage) (json.RawMessage, error) {
			p.configTx.rollbackOwed()
			return nil, nil
		},
		// Commit closes the open apply, so a later transaction's rollback
		// does not replay an undo that belongs to this committed one.
		callbackConfigCommitted: func(json.RawMessage) (json.RawMessage, error) {
			p.configTx.committed()
			return nil, nil
		},
		// Validate-open: accept when no handler registered.
		callbackValidateOpen: func(json.RawMessage) (json.RawMessage, error) {
			return json.Marshal(&rpc.ValidateOpenOutput{Accept: true})
		},
		// Doctor check: empty diagnostics when no handler registered.
		callbackDoctorCheck: func(json.RawMessage) (json.RawMessage, error) {
			return json.Marshal(&rpc.DoctorCheckOutput{Diagnostics: []rpc.DoctorCheckDiagnostic{}})
		},
		// Drift check: unavailable with empty findings when no handler registered.
		callbackDriftCheck: defaultDriftCheck,
		// Enrich-show: empty data when no handler registered.
		callbackEnrichShow: func(json.RawMessage) (json.RawMessage, error) {
			return json.Marshal(&rpc.EnrichShowOutput{})
		},
		// Bye: no-op when no handler registered.
		callbackBye: func(json.RawMessage) (json.RawMessage, error) { return nil, nil },
		// Post-startup: no-op when no handler registered. Plugins that need
		// to dispatch to other plugins at startup register via OnAllPluginsReady.
		callbackPostStartup: func(json.RawMessage) (json.RawMessage, error) { return nil, nil },
		// The event loop starts only after OnStarted succeeds. A typed bridge
		// slot MUST NOT answer this callback before that lifecycle boundary.
		rpc.MethodRuntimeReady: func(json.RawMessage) (json.RawMessage, error) { return nil, nil },
		// Live bus participant filter rebuild: store the latest filter and notify
		// any registered handler, answering with an empty ok response.
		rpc.MethodParticipantFilter: func(params json.RawMessage) (json.RawMessage, error) {
			return nil, p.handleParticipantFilter(params)
		},
	}
	p.onlyForCaller = map[string]bool{callbackDriftCheck: true}
}

// marshalStatusOK returns a JSON status OK response. Shared default for config callbacks.
func marshalStatusOK(json.RawMessage) (json.RawMessage, error) {
	return json.Marshal(struct {
		Status string `json:"status"`
	}{Status: rpc.StatusOK})
}

// OnConfigure sets the handler for Stage 2 config delivery.
func (p *Plugin) OnConfigure(fn ConfigureHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onConfigure = fn
}

// OnParticipantFilter sets the handler invoked when the engine delivers this
// participant's compiled bus filter at Stage 2 configure and on subsequent
// delivery-graph rebuilds. Safe for concurrent use.
func (p *Plugin) OnParticipantFilter(fn func(*rpc.BusParticipantFilter)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onParticipantFilter = fn
}

// OnShareRegistry sets the handler for Stage 4 registry delivery.
func (p *Plugin) OnShareRegistry(fn ShareRegistryHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onShareRegistry = fn
}

// OnEvent sets the handler for runtime event delivery.
func (p *Plugin) OnEvent(fn EventHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onEvent = fn // Keep field for bridge direct delivery hot path.
	p.callbacks[callbackDeliverEvent] = func(params json.RawMessage) (json.RawMessage, error) {
		var input struct {
			Event string `json:"event"`
		}
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal deliver-event: %w", err)
		}
		return nil, fn(input.Event)
	}
	p.callbacks[callbackDeliverBatch] = func(params json.RawMessage) (json.RawMessage, error) {
		events, err := rpc.ParseBatchEvents(params)
		if err != nil {
			return nil, err
		}
		for _, raw := range events {
			var eventStr string
			if err := json.Unmarshal(raw, &eventStr); err != nil {
				return nil, fmt.Errorf("unmarshal batch event: %w", err)
			}
			if err := fn(eventStr); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
}

// OnStructuredEvent sets the handler for structured event delivery via DirectBridge.
// When registered, the bridge delivers structured events directly (no text formatting).
// The handler receives []any where each element is a *rpc.StructuredEvent.
func (p *Plugin) OnStructuredEvent(fn StructuredEventHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onStructuredEvent = fn
}

// OnBye sets the handler for the engine's `bye`. The engine sends it when it
// removes this plugin while the daemon keeps running (reason `removed`) and
// when it stops a subsystem process. It never sends it on daemon stop, which
// closes the connection instead, so cleanup owed then runs after Run returns.
func (p *Plugin) OnBye(fn ByeHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackBye] = func(params json.RawMessage) (json.RawMessage, error) {
		var input struct {
			Reason string `json:"reason,omitempty"`
		}
		if params != nil {
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, fmt.Errorf("unmarshal bye: %w", err)
			}
		}
		return nil, fn(input.Reason)
	}
}

// OnEncodeNLRI sets the handler for NLRI encoding requests.
// The handler receives the address family and arguments, and returns hex-encoded NLRI.
func (p *Plugin) OnEncodeNLRI(fn EncodeNLRIHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackEncodeNLRI] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.EncodeNLRIInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal encode-nlri: %w", err)
		}
		hex, err := fn(input.Family, input.Args)
		if err != nil {
			return nil, err
		}
		return json.Marshal(struct {
			Hex string `json:"hex"`
		}{Hex: hex})
	}
}

// OnDecodeNLRI sets the handler for NLRI decoding requests.
//
// The handler receives the address family, the hex-encoded NLRI section,
// whether the session negotiated ADD-PATH for that family, and whether the
// enclosing message withdraws the NLRI. It returns a Go data structure, which
// the SDK marshals once into the response.
//
// The third argument is not advisory. RFC 7911 Section 3 puts a 4-octet Path
// Identifier ahead of EACH NLRI in the section when ADD-PATH is negotiated,
// and nothing in the octets says so, so a handler that ignores it reads the
// identifier as prefix bytes and answers with routes the peer never sent.
// The fourth argument selects MP_UNREACH withdrawal semantics; false or absent
// means announcement. Callers MUST supply the enclosing message's action, and
// handlers MUST NOT infer that action from the NLRI bytes.
// DecodeNLRIHandler carries the same statement over the type.
func (p *Plugin) OnDecodeNLRI(fn DecodeNLRIHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackDecodeNLRI] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.DecodeNLRIInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal decode-nlri: %w", err)
		}
		data, err := fn(input.Family, input.Hex, input.AddPath, input.Withdraw)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("marshal decode-nlri result: %w", err)
		}
		return json.Marshal(struct {
			JSON json.RawMessage `json:"json"`
		}{JSON: raw})
	}
}

// OnInteractiveOpen sets the handler for interactive command sessions
// (ze-plugin-callback:interactive-open). Registering a non-nil handler routes
// all five interactive callbacks through per-session FIFO worker goroutines on
// both socket and DirectBridge transports.
func (p *Plugin) OnInteractiveOpen(fn InteractiveOpenHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onInteractiveOpen = fn
}

// OnExecuteCommand sets the handler for command execution requests.
// The handler receives serial, command, args, peer and returns (status, data, error).
// The SDK marshals the data value into ExecuteCommandOutput.Data as json.RawMessage,
// producing a single marshal instead of double-encoding.
//
// A handler MAY answer with a Records instead, which is a walk rather than a
// built value. The callback registered here is the transport whose result is
// one marshaled value: the direct bridge, where a walk collapses to the
// document the record path would have carried, with its original terminator
// retained beside it (executeCommandRecordOutput). The socket
// event loop reaches the same code with an answer writer, and every answer it
// writes there is a head, its records and a terminator
// (Plugin.answerExecuteCommand, sdk_dispatch.go).
//
// The handler is never handed a network instance: a request that names one is
// refused before it. A plugin whose commands answer in an instance sets
// OnExecuteInstanceCommand in place of this.
func (p *Plugin) OnExecuteCommand(fn ExecuteCommandHandler) {
	p.OnExecuteInstanceCommand(refuseInstance(fn))
}

// OnExecuteInstanceCommand sets the handler for command execution requests of a
// plugin that declares CommandDecl.Instance on a command. It replaces any
// handler OnExecuteCommand set, and answers as that one does.
func (p *Plugin) OnExecuteInstanceCommand(fn ExecuteInstanceCommandHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onExecuteCommand = fn
	p.callbacks[callbackExecuteCommand] = func(params json.RawMessage) (json.RawMessage, error) {
		return executeCommandAnswer(fn, params, nil, 0)
	}
}

// refuseInstance adapts fn, which takes no network instance, so it never
// answers a request for one with the data of the bare command. It answers nil
// for a nil fn, which is no handler.
func refuseInstance(fn ExecuteCommandHandler) ExecuteInstanceCommandHandler {
	if fn == nil {
		return nil
	}
	return func(instance CommandInstance, serial, command string, args []string, peer string, pipe []PipeOperation) (string, any, error) {
		if instance.Name != "" {
			return "", nil, fmt.Errorf("the plugin of %q does not answer in a network instance: run the command without network instance %s", command, instance.Name)
		}
		return fn(serial, command, args, peer, pipe)
	}
}

// errNoCommandHandler is the answer to a command sent to a plugin that set no
// handler for one. Its code tells the engine that no code of the plugin ran.
var errNoCommandHandler = rpc.NewCodedError(rpc.CodeNoHandler, "execute-command handler not set")

// executeCommandValue runs fn, which MUST NOT be nil, over input for a
// transport whose result is one marshaled value, the direct bridge. Every
// error it answers is marked as the handler's (rpc.CommandHandlerError): what
// fn returned, and the failure of the value or walk fn answered with. The
// engine then tells it from a failure of the bridge, which can be the same Go
// error.
func executeCommandValue(fn ExecuteInstanceCommandHandler, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
	status, data, err := fn(input.NamedInstance(), input.Serial, input.Command, input.Args, input.Peer, input.Pipe)
	if err != nil {
		return nil, rpc.NewCommandHandlerError(err)
	}
	out, err := executeCommandOutput(status, data)
	if err != nil {
		return nil, rpc.NewCommandHandlerError(err)
	}
	return out, nil
}

// executeCommandAnswer answers one execute-command callback and reports the
// result the caller must send.
//
// answer is non-nil for a transport that carries a line for each record, which
// is every wire connection. On that transport EVERY answer is the SEQUENCE: a
// walk writes its rows, and a value the handler built writes as the one document
// a bounded walk collapses to. The returned result is then nil, because the
// answer is already on the wire and nothing may follow it, and that is the only
// case where both the result and the error are nil.
//
// The frame never follows the payload, because the engine must know which frame
// is arriving before it reads the first line. A frame chosen from the payload
// would leave the reader guessing, and a reader that guesses wrong takes a head
// line's tail for its result (R-1 of spec-record-answers-1-sdk-path).
//
// answer is nil for a transport whose result is one marshaled value, which is
// the direct bridge, and id is then unread. A built value keeps its original
// bytes. A walk keeps the same collapsed document and carries its original
// terminator beside it, so the document's one row cannot change its counts.
// Both paths use the existing collapse (executeCommandRecordOutput).
//
// The walk runs to its end before this returns, which is what lets a handler
// hold the state its rows read for exactly the length of its own call (Records,
// pkg/plugin/records.go).
//
// With no handler set it answers errNoCommandHandler.
func executeCommandAnswer(
	fn ExecuteInstanceCommandHandler,
	params json.RawMessage,
	answer io.Writer,
	id uint64,
) (json.RawMessage, error) {
	if fn == nil {
		return nil, errNoCommandHandler
	}
	var input rpc.ExecuteCommandInput
	if err := json.Unmarshal(params, &input); err != nil {
		return nil, fmt.Errorf("unmarshal execute-command: %w", err)
	}
	if answer == nil {
		out, outErr := executeCommandValue(fn, &input)
		if outErr != nil {
			return nil, outErr
		}
		return json.Marshal(out)
	}
	status, data, err := fn(input.NamedInstance(), input.Serial, input.Command, input.Args, input.Peer, input.Pipe)
	if err != nil {
		return nil, err
	}

	if records, walk := data.(Records); walk {
		// A handler that reported a failure beside a walk gave no text with it,
		// so the terminator states the fixed one. A failure that said nothing
		// would otherwise reach the caller as a completed answer (rpc.Verdict).
		//
		// A handler that reported a warning has its terminator spelled
		// rpc.AnswerKindWarning, so the engine reads the status the handler
		// returned rather than done.
		head := rpc.AnswerTail{
			Key:     records.Key,
			Fields:  records.Fields,
			Message: answerFailureMessage(status, nil),
			Warning: status == rpc.StatusWarning,
		}
		if records.Scalars == nil {
			return nil, rpc.WriteRecordAnswer(answer, id, head, records.Rows)
		}
		return nil, rpc.WriteRecordAnswerFinal(answer, id, head, records.Rows, func() rpc.AnswerTail {
			return rpc.AnswerTail{Message: head.Message, Warning: head.Warning, Scalars: records.Scalars()}
		})
	}
	// The value the handler built is the document a bounded walk collapses to,
	// so it takes the same three lines: the head states how the record is read,
	// the one record line carries the value's bytes unchanged, and the
	// terminator counts it and states the failure, if any (AC-5).
	out, err := executeCommandOutput(status, data)
	if err != nil {
		return nil, err
	}
	head := rpc.AnswerTail{Message: answerFailureMessage(status, out.Data), Warning: status == rpc.StatusWarning}
	if head.Message != "" {
		// A failing answer carries its reason and no payload, which is what the
		// caller rebuilds the failure from.
		return nil, rpc.WriteDocumentAnswer(answer, id, head, nil)
	}
	return nil, rpc.WriteDocumentAnswer(answer, id, head, out.Data)
}

// executeCommandOutput is the value form of a handler's answer: the status it
// reported and its payload marshaled whole. It is the one place that marshal
// happens, so the bridge and the socket carry the same bytes for the same
// value.
func executeCommandOutput(status string, data any) (*rpc.ExecuteCommandOutput, error) {
	if records, walk := data.(Records); walk {
		return executeCommandRecordOutput(status, records)
	}
	var raw json.RawMessage
	if data != nil {
		var err error
		raw, err = json.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("marshal execute-command data: %w", err)
		}
	}
	return &rpc.ExecuteCommandOutput{Status: status, Data: raw}, nil
}

// answerFailureMessage is the operational text an answer's TERMINATOR carries
// for the status a handler reported, and the empty string when the handler
// reported no failure.
//
// The terminator is the one line an answer states its outcome on, so a failure
// that named nothing must still say something: rpc.Verdict reads an empty
// message with zero counts as a completed answer, and a silent failure would
// reach the caller as a success (ai/rules/evidence.md). reason is the payload
// the handler built, which is the text its caller has always reported, and a
// handler that built none earns the fixed text instead.
//
// It is the same repair the engine makes for its own answers (answerMessage,
// internal/component/plugin/dispatch.go).
func answerFailureMessage(status string, reason []byte) string {
	if status != rpc.StatusError {
		return ""
	}
	if len(reason) > 0 {
		return string(reason)
	}
	return rpc.AnswerFailureUnstated
}

// OnConfigVerify sets the handler for config verification requests (reload pipeline).
// The handler receives the full candidate config sections and returns nil to accept
// or an error to reject. If no handler is registered, config-verify accepts.
// Either way a plugin that registered neither OnConfigApply nor
// DeclareAppliesNothing is refused before the handler runs.
func (p *Plugin) OnConfigVerify(fn ConfigVerifyHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackConfigVerify] = p.configVerifyCallback(fn)
}

// acceptConfigSections is the verify of a plugin that registered none: every
// candidate is accepted.
func acceptConfigSections([]ConfigSection) error { return nil }

// configVerifyCallback wraps a verify handler. It refuses first when the
// plugin has no way to apply a change (refuseWithoutApply).
func (p *Plugin) configVerifyCallback(fn ConfigVerifyHandler) callbackHandler {
	return func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigVerifyInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError("unmarshal config-verify: " + err.Error())
		}
		p.mu.Lock()
		applies := p.configApplyRegistered
		p.mu.Unlock()
		if !applies {
			roots := make([]string, 0, len(input.Sections))
			for i := range input.Sections {
				roots = append(roots, sectionName(input.Sections[i].Key()))
			}
			return marshalStatusError(p.refuseWithoutApply(roots))
		}
		if err := fn(input.Sections); err != nil {
			return marshalStatusError(err.Error())
		}
		return marshalStatusOK(nil)
	}
}

// refuseConfigApply is the config-apply of a plugin that registered neither
// OnConfigApply nor DeclareAppliesNothing. It refuses, so no code path answers
// an apply OK without a handler the plugin registered, and it opens no
// rollback.
func (p *Plugin) refuseConfigApply(params json.RawMessage) (json.RawMessage, error) {
	var input rpc.ConfigApplyInput
	if err := json.Unmarshal(params, &input); err != nil {
		return marshalStatusError("unmarshal config-apply: " + err.Error())
	}
	return marshalStatusError(p.refuseWithoutApply(diffSectionRoots(input.Sections)))
}

// refuseWithoutApply is the refusal of a change to roots for a plugin that
// registered neither OnConfigApply nor DeclareAppliesNothing: what is refused,
// why, and the restart that delivers the change at startup instead.
func (p *Plugin) refuseWithoutApply(roots []string) string {
	var message textbuf.Buffer
	message.Str("plugin ").Str(p.name).Str(" cannot apply a change to ")
	for i, root := range roots {
		if i > 0 {
			message.Str(", ")
		}
		message.Str(root)
	}
	message.Str(" while ze runs: it registered no config apply handler and does not declare").
		Str(" that it applies nothing, so it would accept the change and keep running the old config\n").
		Str(RestartSteps())
	return message.String()
}

// sectionName names a section for the operator: its root, and the network
// instance it belongs to when it has one.
func sectionName(key rpc.SectionKey) string {
	if key.NetworkInstance == "" {
		return key.Root
	}
	return key.Root + " in network instance " + key.NetworkInstance
}

// diffSectionRoots names each section of a config-apply.
func diffSectionRoots(sections []ConfigDiffSection) []string {
	roots := make([]string, 0, len(sections))
	for i := range sections {
		roots = append(roots, sectionName(sections[i].Key()))
	}
	return roots
}

// OnConfigApply sets the handler for config apply requests (reload pipeline).
// The handler receives diff sections describing what changed and returns nil to accept
// or an error to reject. fn MUST NOT be nil. A plugin that declares WantsConfig
// MUST register this or DeclareAppliesNothing: without either, every reload
// that reaches it is refused at config-verify.
//
// A handler that returns an error MUST first undo whatever it partly applied:
// the transaction's rollback does not reach a plugin whose own apply failed
// (config_tx_gate.go). The one exception is an error wrapping
// ErrRunningConfigLost, the handler's statement that it could not: the
// rollback then reaches the handler, whose own failure restarts the plugin.
// A handler that accepts an apply without changing
// anything MUST drop the undo set it kept from an earlier apply: the rollback
// handler runs after every accepted apply, and that set belongs to a
// transaction that already committed.
func (p *Plugin) OnConfigApply(fn ConfigApplyHandler) {
	if fn == nil {
		panic("BUG: OnConfigApply needs a handler; a plugin that applies nothing calls DeclareAppliesNothing")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackConfigApply] = p.configApplyCallback(fn)
	p.configApplyRegistered = true
}

// DeclareAppliesNothing states that this plugin consumes its config roots and
// holds nothing a reload can apply: it reads no leaf, or only capability
// leaves, whose candidate DeclareCapabilitiesFrom sends for the engine to
// install when the transaction applies. The
// apply is accepted and a debug line names the plugin, the changed roots and
// reason, so an accepted reload that changed nothing in the plugin says why.
// It is the explicit form of an apply handler, never a default: a plugin that
// reads a leaf it could apply MUST register OnConfigApply instead. reason
// MUST NOT be empty.
func (p *Plugin) DeclareAppliesNothing(reason string) {
	if reason == "" {
		panic("BUG: DeclareAppliesNothing needs the reason the plugin applies nothing")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackConfigApply] = p.configApplyCallback(func(sections []ConfigDiffSection) error {
		slog.Debug("config apply: plugin applies nothing", "plugin", p.name, "roots", diffSectionRoots(sections), "reason", reason)
		return nil
	})
	p.configApplyRegistered = true
}

// configApplyCallback wraps a section apply handler and opens the rollback
// gate when the apply is accepted, or when it failed with ErrRunningConfigLost
// and so left something for the rollback to repair. fn MUST NOT be nil: a
// plugin without one keeps refuseConfigApply.
func (p *Plugin) configApplyCallback(fn ConfigApplyHandler) callbackHandler {
	return func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigApplyInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError("unmarshal config-apply: " + err.Error())
		}
		if err := fn(input.Sections); err != nil {
			if errors.Is(err, ErrRunningConfigLost) {
				p.configTx.applied()
			}
			return marshalStatusError(err.Error())
		}
		p.configTx.applied()
		return marshalStatusOK(nil)
	}
}

// OnConfigCommitted sets the handler for the commit of a transaction
// (transaction protocol). It runs only when this plugin accepted a
// config-apply that is neither committed nor rolled back, as the rollback
// handler does, so it is where a plugin performs a step of its apply that a
// rollback could not undo, such as tearing down state other components hold
// handles into. Without a handler, a commit only closes the rollback gate.
func (p *Plugin) OnConfigCommitted(fn ConfigCommittedHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackConfigCommitted] = func(params json.RawMessage) (json.RawMessage, error) {
		var input struct {
			TransactionID string `json:"transaction-id"`
		}
		if params != nil {
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, fmt.Errorf("unmarshal config-committed: %w", err)
			}
		}
		if !p.configTx.committed() {
			return nil, nil
		}
		return nil, fn(input.TransactionID)
	}
}

// OnConfigComplete registers acknowledged whole-reload cleanup. The handler
// MUST retain transaction-owned undo through operation commit, and MUST finish
// or release its resources before ctx expires. The engine MUST call it only for
// the captured process lifetime, after publication (accepted) or restoration.
// Handlers MUST match TransactionID and never act on a newer transaction.
func (p *Plugin) OnConfigComplete(fn func(context.Context, rpc.ConfigCompleteInput) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackConfigComplete] = func(params json.RawMessage) (json.RawMessage, error) {
		var decoded struct {
			rpc.ConfigCompleteInput
			Accepted *bool `json:"accepted"`
		}
		if err := json.Unmarshal(params, &decoded); err != nil {
			return nil, fmt.Errorf("unmarshal config-complete: %w", err)
		}
		if decoded.Accepted == nil {
			return nil, fmt.Errorf("config-complete requires an explicit boolean accepted decision")
		}
		input := decoded.ConfigCompleteInput
		input.Accepted = *decoded.Accepted
		if input.TransactionID == "" {
			return nil, fmt.Errorf("config-complete requires a transaction")
		}
		if len(input.TransactionID) > 256 {
			return nil, fmt.Errorf("config-complete transaction exceeds 256 bytes")
		}
		if input.DeadlineMS <= 0 {
			return nil, fmt.Errorf("config-complete requires an absolute deadline")
		}
		ctx, cancel := context.WithDeadline(context.Background(), time.UnixMilli(input.DeadlineMS))
		defer cancel()
		out := rpc.ConfigCompleteOutput{TransactionID: input.TransactionID, Accepted: input.Accepted, Status: rpc.StatusOK}
		err := ctx.Err()
		if err == nil {
			err = fn(ctx, input)
			if err == nil {
				err = ctx.Err()
			}
		}
		if err != nil {
			out.Status, out.Error = rpc.StatusError, err.Error()
		}
		return json.Marshal(out)
	}
}

// OnSourcePolicy declares retained source ownership and its lifecycle handler.
// The coordinator MUST drain prior event application before prepare. The owner
// MUST fence its asynchronous workers and downstream settlement before returning,
// honor ctx cancellation, and retain prepare pins until abort or finalize.
// The handler runs on the connection's source-policy worker, concurrently with
// event delivery and the other callbacks (SourcePolicyHandler,
// sdk_source_policy.go). Registration MUST finish before Run; no SDK lock
// survives a handler call. A nil fn removes the handler and the declaration.
func (p *Plugin) OnSourcePolicy(fn SourcePolicyHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onSourcePolicy = fn
	if fn == nil {
		p.setAsyncCallback(callbackSourcePolicy, nil)
		return
	}
	p.setAsyncCallback(callbackSourcePolicy, p.sourcePolicyCallbackWorker)
}

// OnConfigRollback sets the handler for config rollback requests (transaction protocol).
// The handler receives the transaction ID and should undo changes applied during this
// transaction (typically by calling journal.Rollback()). If no handler is registered,
// rollback is a no-op.
//
// The handler runs only when this plugin accepted a config-apply that is neither
// committed nor rolled back. The engine broadcasts a rollback to every
// participant, and for one that never applied in the failed transaction the
// rollback is a no-op, so a journal kept from an earlier, committed apply is
// never replayed (config_tx_gate.go).
func (p *Plugin) OnConfigRollback(fn ConfigRollbackHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackConfigRollback] = func(params json.RawMessage) (json.RawMessage, error) {
		var input struct {
			TransactionID string `json:"transaction-id"`
		}
		if params != nil {
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, fmt.Errorf("unmarshal config-rollback: %w", err)
			}
		}
		if !p.configTx.rollbackOwed() {
			return nil, nil
		}
		return nil, fn(input.TransactionID)
	}
}

// OnConfigOperationDecompose sets the handler for operation decomposition.
func (p *Plugin) OnConfigOperationDecompose(fn ConfigOperationDecomposeHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackOpDecompose] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigOperationDecomposeInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError(fmt.Sprintf("unmarshal config-operation-decompose: %v", err))
		}
		out, err := fn(input)
		if err != nil {
			return marshalStatusError(err.Error())
		}
		if out == nil {
			out = &rpc.ConfigOperationDecomposeOutput{Status: rpc.StatusOK}
		}
		if out.Status == "" {
			out.Status = rpc.StatusOK
		}
		return json.Marshal(out)
	}
}

// OnConfigOperationVerify sets the handler for operation verification.
func (p *Plugin) OnConfigOperationVerify(fn ConfigOperationVerifyHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackOpVerify] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigOperationVerifyInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError(fmt.Sprintf("unmarshal config-operation-verify: %v", err))
		}
		if err := fn(input); err != nil {
			return marshalStatusError(err.Error())
		}
		return json.Marshal(&rpc.ConfigOperationVerifyOutput{Status: rpc.StatusOK})
	}
}

// OnConfigOperationApply sets the handler for applying one operation.
func (p *Plugin) OnConfigOperationApply(fn ConfigOperationApplyHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackOpApply] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigOperationApplyInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError(fmt.Sprintf("unmarshal config-operation-apply: %v", err))
		}
		out, err := fn(input)
		if err != nil {
			return marshalStatusError(err.Error())
		}
		if out == nil {
			out = &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}
		}
		if out.Status == "" {
			out.Status = rpc.StatusOK
		}
		return json.Marshal(out)
	}
}

// OnConfigOperationRollback sets the handler for rolling back operations.
func (p *Plugin) OnConfigOperationRollback(fn ConfigOperationRollbackHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackOpRollback] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigOperationRollbackInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError(fmt.Sprintf("unmarshal config-operation-rollback: %v", err))
		}
		if err := fn(input); err != nil {
			return marshalStatusError(err.Error())
		}
		return json.Marshal(&rpc.ConfigOperationRollbackOutput{Status: rpc.StatusOK})
	}
}

// OnConfigOperationCommit registers reversible commit. The owner MUST retain
// operation undo until OnConfigComplete receives the matching accepted decision.
func (p *Plugin) OnConfigOperationCommit(fn ConfigOperationCommitHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackOpCommit] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigOperationCommitInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError(fmt.Sprintf("unmarshal config-operation-commit: %v", err))
		}
		if err := fn(input); err != nil {
			return marshalStatusError(err.Error())
		}
		return json.Marshal(&rpc.ConfigOperationCommitOutput{Status: rpc.StatusOK})
	}
}

// OnValidateOpen sets the handler for OPEN validation requests.
// The handler receives both local and remote OPEN messages and returns accept/reject.
// A provisional input MUST check policy without publishing peer-scoped learned state.
// Selection repeats that same pair once with Provisional false before peer-up.
// A plugin that starts while sessions are up is asked about each running session
// too, with Repeated true: a refusal then ends no session. The plugin MUST learn
// from that pair as from a selected one, unless what it holds has the same or a
// newer Generation.
// When registered, WantsValidateOpen is automatically set in Stage 1 registration.
// If no handler is registered, validate-open returns accept (no-op).
func (p *Plugin) OnValidateOpen(fn ValidateOpenHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.wantsValidateOpen = true
	p.callbacks[callbackValidateOpen] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ValidateOpenInput
		if err := json.Unmarshal(params, &input); err != nil {
			return json.Marshal(&rpc.ValidateOpenOutput{
				Accept: false, Reason: fmt.Sprintf("unmarshal validate-open: %v", err),
			})
		}
		return json.Marshal(fn(&input))
	}
}

// OnPeerReady sets the handler that says whether a peer may start. The engine
// calls it for each peer whose import chain runs a filter of this plugin that
// declared FilterDecl.PeersWait. A plugin that declares PeersWait MUST call
// OnPeerReady before Run, which refuses to start it otherwise.
//
// The handler runs on the plugin's event loop and has rpc.PeerReadyTimeout, so
// it MUST answer from what the plugin holds and MUST NOT fetch or call the
// engine. A nil or malformed answer reaches the engine as an error, and the
// peer waits. Once the plugin has the data a waiting peer lacked, it emits
// bgp:peer-readiness-changed. A ready answer it can no longer give needs no
// notice: the engine asks again just before a session is Established.
func (p *Plugin) OnPeerReady(fn PeerReadyHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[rpc.MethodPeerReady] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.PeerReadyInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal peer-ready: %w", err)
		}
		out := fn(&input)
		if out == nil {
			return nil, errors.New("the peer-ready handler returned no answer")
		}
		if err := out.Check(&input); err != nil {
			return nil, fmt.Errorf("peer-ready handler: %w", err)
		}
		return json.Marshal(out)
	}
}

// refuseUnansweredPeersWait refuses a declaration whose filters hold peers back
// while the plugin has no handler that could ever release them: every such
// peer would stay down.
func (p *Plugin) refuseUnansweredPeersWait(filters []rpc.FilterDecl) error {
	if p.getCallback(rpc.MethodPeerReady) != nil {
		return nil
	}
	for i := range filters {
		if !filters[i].PeersWait {
			continue
		}
		name := filters[i].Name
		if name == "" {
			name = filters[i].NamePattern
		}
		return fmt.Errorf("filter %q declares peers-wait and the plugin has no peer-ready handler, "+
			"so its peers would never start: call OnPeerReady before Run, or drop PeersWait", name)
	}
	return nil
}

// OnFilter installs the plugin's filter evaluator, the one registration a
// filter has for both transports (FR-8). Running internal, the SDK installs
// eval as the typed DirectBridge filter slot at Stage 5: the engine calls it
// on its own goroutines with its lazy view of the route, nothing encoded.
// Running forked, the SDK answers each filter-update batch by calling eval
// once per route, in request order, with one verdict per route. An error eval
// returns, or a nil verdict, fails that route alone: the engine applies the
// filter's on-error to it. eval MUST honor the fast-path contract on both
// transports (docs/plugin-development/handlers.md, "Route filters").
//
// On both transports eval runs beside OnEvent, OnStarted and every other
// callback, so the state it shares with them MUST be guarded by a lock or read
// from a snapshot. Forked, one worker makes every call, one at a time
// (filterWorker).
func (p *Plugin) OnFilter(eval FilterEvaluator) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onFilter = eval
	// filterWorker answers filter-update ahead of the event loop once Run has
	// started it. This entry is the same batch path without a connection.
	p.callbacks[callbackFilterUpdate] = func(params json.RawMessage) (json.RawMessage, error) {
		return answerFilterBatch(eval, params)
	}
}

// answerFilterBatch is the forked transport of eval: one filter-update batch
// in, one verdict per route out.
func answerFilterBatch(eval FilterEvaluator, params json.RawMessage) (json.RawMessage, error) {
	var batch rpc.FilterUpdateBatchInput
	if err := json.Unmarshal(params, &batch); err != nil {
		return nil, fmt.Errorf("unmarshal filter-update: %w", err)
	}
	out := rpc.FilterUpdateBatchOutput{Verdicts: make([]rpc.FilterUpdateOutput, len(batch.Routes))}
	// Evaluators cannot retain the borrowed route past their call.
	// Reuse one wrapper per batch instead of letting one escape per route.
	var route rpc.FilterRoute
	for i := range batch.Routes {
		route = rpc.InputFilterRoute(&batch.Routes[i])
		verdict, err := eval(&route)
		if err != nil {
			out.Verdicts[i] = rpc.FilterUpdateOutput{Action: rpc.FilterReject, Error: err.Error()}
			continue
		}
		if verdict == nil {
			out.Verdicts[i] = rpc.FilterUpdateOutput{Action: rpc.FilterReject,
				Error: "the filter handler answered no verdict"}
			continue
		}
		out.Verdicts[i] = *verdict
	}
	return json.Marshal(out)
}

// OnDoctorCheck sets the handler for doctor check requests.
// The handler receives the check name and returns diagnostics.
// If no handler is registered, doctor-check returns empty diagnostics (no-op).
func (p *Plugin) OnDoctorCheck(fn DoctorCheckHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackDoctorCheck] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.DoctorCheckInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal doctor-check: %w", err)
		}
		diags, err := fn(input.Name)
		if err != nil {
			return nil, err
		}
		if diags == nil {
			diags = []rpc.DoctorCheckDiagnostic{}
		}
		return json.Marshal(&rpc.DoctorCheckOutput{Diagnostics: diags})
	}
}

// defaultDriftCheck answers drift-check when no handler is registered.
func defaultDriftCheck(params json.RawMessage) (json.RawMessage, error) {
	var input rpc.DriftCheckInput
	if len(params) > 0 {
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal drift-check: %w", err)
		}
	}
	return json.Marshal(&rpc.DriftCheckOutput{
		Subsystem: input.Subsystem,
		Status:    "unavailable",
		Findings:  []rpc.DriftFinding{},
	})
}

// OnDriftCheck sets the handler for read-only dataplane drift check requests.
// The handler receives the declared subsystem name and returns a bounded drift
// output. If no handler is registered (or fn is nil), drift-check returns
// status "unavailable" with empty findings. The handler runs for one request at a
// time. In a plugin that runs inside the daemon, it does not run for a request
// whose caller stopped waiting before its turn came. Safe for concurrent use.
func (p *Plugin) OnDriftCheck(fn func(subsystem string) (rpc.DriftCheckOutput, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if fn == nil {
		p.callbacks[callbackDriftCheck] = defaultDriftCheck
		return
	}
	p.callbacks[callbackDriftCheck] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.DriftCheckInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal drift-check: %w", err)
		}
		out, err := fn(input.Subsystem)
		if err != nil {
			return nil, err
		}
		if out.Subsystem == "" {
			out.Subsystem = input.Subsystem
		}
		if out.Findings == nil {
			out.Findings = []rpc.DriftFinding{}
		}
		return json.Marshal(&out)
	}
}

// OnEnrichShow sets the handler for show enrichment requests.
// The handler receives the command, enricher key, and base data map, and returns
// enrichment data to merge into the base map. If no handler is registered,
// enrich-show returns empty data (no-op).
func (p *Plugin) OnEnrichShow(fn EnrichShowHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackEnrichShow] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.EnrichShowInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, fmt.Errorf("unmarshal enrich-show: %w", err)
		}
		data, err := fn(input.Command, input.Key, input.Mode, input.Base)
		if err != nil {
			return nil, err
		}
		return json.Marshal(&rpc.EnrichShowOutput{Data: data})
	}
}

// OnStarted sets a callback that runs after ready is acknowledged
// but before the event loop begins. This is the safe place to make engine
// calls (e.g., SubscribeEvents) because the connection is no longer blocked
// by the startup coordinator. OnConfigure may call operations whose owner
// registered ConfigureSafe startup admission. Ordinary runtime operations MUST
// wait until OnStarted. OnShareRegistry MUST NOT make engine calls while the
// engine waits for its response.
// The callback MUST return only after local initialization succeeds; the SDK
// declares it at Stage 1, and the engine joins its runtime-ready receipt before
// completing this startup tier. An error fails this plugin's startup.
//
// IMPORTANT: OnStarted fires after this plugin's ready acknowledgment, within
// Stage 5; its runtime-ready receipt still owes completion. Later startup phases
// may not have loaded their plugins yet. Do
// NOT call DispatchCommand from OnStarted targeting a plugin that lives in a
// different startup phase: the dispatcher command registry may not yet contain
// the target command. Use OnAllPluginsReady for cross-plugin dispatches.
func (p *Plugin) OnStarted(fn StartedHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onStarted = fn
}

// OnAllPluginsReady sets a callback that runs via the event loop after the
// engine has finished loading ALL plugins across ALL startup phases (config-
// path auto-load, explicit, family, event-type, send-type) and has frozen the
// dispatcher and plugin registries. This is the only place in startup where a
// plugin can safely DispatchCommand targeting another plugin, because only at
// this point is every other plugin's command guaranteed to be registered.
//
// The handler is dispatched via the normal event loop, so it runs AFTER
// OnStarted has returned. It is delivered best-effort by the engine -- a
// plugin that has died before this point does not receive the callback.
//
// The fn parameter takes no context: runtime calls should use
// context.Background() with an explicit timeout. Errors returned from fn are
// propagated as an RPC error response to the engine and logged there; the
// plugin continues running.
func (p *Plugin) OnAllPluginsReady(fn AllPluginsReadyHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onAllPluginsReady = fn
	p.callbacks[callbackPostStartup] = func(json.RawMessage) (json.RawMessage, error) {
		p.mu.Lock()
		handler := p.onAllPluginsReady
		p.mu.Unlock()
		if handler == nil {
			return nil, nil
		}
		return nil, handler()
	}
}

// OnRoutingActivate sets the handler invoked when the engine activates this
// routing protocol plugin via ze-plugin-callback:routing-activate in ascending
// configured rib/distance order. Registering a non-nil handler automatically
// sets DeferRoutingActivate in Stage 1 declare-registration.
//
// Returning an error propagates an RPC error response to the engine so startup
// or reload refuses cleanly.
func (p *Plugin) OnRoutingActivate(fn func(context.Context) error) {
	if fn == nil {
		p.OnRoutingActivateInput(nil)
		return
	}
	p.OnRoutingActivateInput(func(ctx context.Context, _ rpc.RoutingActivateInput) error {
		return fn(ctx)
	})
}

// OnRoutingActivateInput sets the VRF-aware handler invoked when the engine
// activates this routing protocol plugin via ze-plugin-callback:routing-activate,
// receiving optional NetworkInstances from RoutingActivateInput (empty means
// default or all configured instances). Registering a non-nil handler
// automatically sets DeferRoutingActivate in Stage 1 declare-registration.
func (p *Plugin) OnRoutingActivateInput(fn RoutingActivateInputHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onRoutingActivate = fn
	if fn == nil {
		delete(p.callbacks, rpc.MethodRoutingActivate)
		return
	}
	p.callbacks[rpc.MethodRoutingActivate] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.RoutingActivateInput
		if len(bytes.TrimSpace(params)) > 0 {
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, fmt.Errorf("unmarshal routing-activate: %w", err)
			}
		}
		p.mu.Lock()
		handler := p.onRoutingActivate
		ctx := p.runCtx
		p.mu.Unlock()
		if handler == nil {
			return nil, errors.New("routing-activate handler not registered")
		}
		if ctx == nil {
			ctx = context.Background()
		}
		return nil, handler(ctx, input)
	}
}

// SetEventFormat sets the wire event format preference (e.g. "full", "parsed",
// "json") carried in the Stage 5 ready RPC for subscriptions activated from
// Stage 1 Receives declarations. Must be called before Run().
func (p *Plugin) SetEventFormat(format string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.readyFormat = format
}

// SetEnvelope opts this plugin into enveloped event delivery: each delivered
// event string becomes an rpc.EventEnvelope ({namespace, event, payload}) so a
// plugin subscribed to several event types can discriminate which one arrived
// without parsing payload-specific fields (parse with rpc.ParseEventEnvelope).
// Like SetEncoding it applies process-wide. Default false preserves the
// bare-payload delivery every pre-existing consumer relies on. Must be called
// before Run().
func (p *Plugin) SetEnvelope(enabled bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.readyEnvelope = enabled
}

// SetEncoding sets the event encoding preference ("json" or "text").
// Must be called before Run().
// Text encoding uses space-delimited output parseable by strings.Fields
// instead of nested JSON requiring json.Unmarshal.
func (p *Plugin) SetEncoding(enc string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.readyEncoding = enc
}

// marshalStatusError returns a JSON status error response with the given message.
func marshalStatusError(msg string) (json.RawMessage, error) {
	return json.Marshal(struct {
		Status string `json:"status"`
		Error  string `json:"error,omitempty"`
	}{Status: rpc.StatusError, Error: msg})
}
