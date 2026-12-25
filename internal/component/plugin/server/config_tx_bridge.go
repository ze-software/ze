// Design: docs/architecture/config/transaction-protocol.md -- engine-side RPC bridge for the stream-based orchestrator
// Related: reload.go -- builds a bridge per reload and feeds the coordinator
// Related: engine_event_gateway.go -- gateway the coordinator publishes on
// Related: ../../config/transaction/orchestrator.go -- emits the per-plugin events the bridge reacts to

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config/transaction"
	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// configTxBridge translates the transaction orchestrator's per-plugin stream
// events into plugin RPC calls (config-verify, config-apply, config-rollback,
// config-operation-apply)
// and feeds the resulting status back onto the stream as ack events. It is a
// thin engine-side adapter between the typed orchestrator state machine and
// the existing plugin SDK callback surface.
//
// One bridge instance is created per transaction in reload.go. Subscribe is
// called once before TxCoordinator.Execute runs so that the handlers are in
// place when the coordinator starts publishing verify-<plugin> events. Close
// unsubscribes and MUST be called when the transaction completes; callers
// typically defer it immediately after construction.
//
// Concurrency model: engine event handlers fire synchronously inside the
// orchestrator's publish goroutine (see Server.dispatchEngineEvent), so the
// bridge's verify/apply handlers block that goroutine while the plugin RPC
// is in flight. This intentionally serializes verify/apply across
// participants in registration order -- reload_tx.go sorts the participant
// list so the "bgp" subsystem applies last, matching the legacy reload.go
// semantic that BGP peer reconciliation sees every other plugin's state
// committed first. A per-RPC deadline derived from the event's DeadlineMS
// field bounds each RPC so a hung plugin cannot stall the transaction past
// the orchestrator's own deadline.
//
// The bridge's mutable state is the subscription handles and the staged
// capability declarations, each under its own lock, so it is safe for
// concurrent Close calls from Subscribe/defer paths. Every other field a
// handler reads (server, gateway, verifySections, participantNames) is
// immutable, and each RPC call is independent.
type configTxBridge struct {
	server  *Server
	gateway *ConfigEventGateway

	// participantNames lists the plugins this bridge handles, in the
	// order the orchestrator will emit verify/apply events. reload_tx.go
	// sorts this list so the "bgp" participant comes last; the bridge
	// treats the slice as opaque but preserves ordering when fanning out
	// rollback.
	participantNames []string
	participants     map[string]reloadParticipant

	// verifySections maps plugin name -> full post-change config sections
	// for the roots that plugin declared interest in. The bridge hands
	// these verbatim to conn.SendConfigVerify, matching the legacy
	// reload.go behavior where plugins received the candidate subtree
	// (not the diff) during verify. reload.go computed this via
	// ExtractConfigSubtree + WantsConfigRoots.
	verifySections map[string][]rpc.ConfigSection

	// capabilities holds the capability declarations verify answers carried
	// until the first apply installs them (config_tx_capabilities.go).
	capabilities capabilityStage

	// mu guards unsubs so Close is idempotent even under concurrent calls.
	mu     sync.Mutex
	unsubs []func()
	closed bool
}

// newConfigTxBridge constructs an inactive bridge. Call Subscribe to wire it
// up; the bridge performs no work until Subscribe runs. Participant names MUST
// already satisfy transaction.ValidatePluginName; the orchestrator rejects
// reserved names in its own constructor, so the bridge trusts that check.
//
// verifySections MUST contain one entry per participant, with the full
// candidate subtree sections that plugin should receive during verify. Apply
// data comes from the orchestrator's ApplyEvent payload (which is already
// filtered per participant), so the bridge does not need a separate apply map.
func newConfigTxBridge(s *Server, gw *ConfigEventGateway, participantNames []string, verifySections map[string][]rpc.ConfigSection) *configTxBridge {
	captured := make(map[string]reloadParticipant, len(participantNames))
	if pm := s.procManager.Load(); pm != nil {
		for _, name := range participantNames {
			if proc := pm.Get(reloadKey(name)); proc != nil {
				captured[name] = reloadParticipant{proc: proc, conn: proc.Conn()}
			}
		}
	}
	return &configTxBridge{
		server: s, gateway: gw, participantNames: participantNames,
		verifySections: verifySections, participants: captured,
	}
}

// Subscribe registers engine-side handlers for every per-plugin verify/apply
// event the orchestrator will publish, plus a single handler for each of the
// broadcast rollback and committed events. Must be called exactly once before TxCoordinator.Execute.
// Returns an error if any per-plugin event type fails to register in the
// plugin event registry (which the stream system validates on emit).
func (b *configTxBridge) Subscribe(ctx context.Context) error {
	// Register per-plugin event types so the orchestrator's emits pass
	// validation. RegisterEventType is idempotent, so re-registering across
	// successive transactions is cheap. Do it outside the subscribe loop so
	// a registration failure fails fast before any handler goes live.
	for _, name := range b.participantNames {
		if err := events.RegisterEventType(txevents.Namespace, transaction.EventVerifyFor(name)); err != nil {
			return fmt.Errorf("register verify event for %s: %w", name, err)
		}
		if err := events.RegisterEventType(txevents.Namespace, transaction.EventApplyFor(name)); err != nil {
			return fmt.Errorf("register apply event for %s: %w", name, err)
		}
		if err := events.RegisterEventType(txevents.Namespace, transaction.EventOperationDecomposeFor(name)); err != nil {
			return fmt.Errorf("register operation decompose event for %s: %w", name, err)
		}
		if err := events.RegisterEventType(txevents.Namespace, transaction.EventOperationVerifyFor(name)); err != nil {
			return fmt.Errorf("register operation verify event for %s: %w", name, err)
		}
		if err := events.RegisterEventType(txevents.Namespace, transaction.EventOperationApplyFor(name)); err != nil {
			return fmt.Errorf("register operation apply event for %s: %w", name, err)
		}
		if err := events.RegisterEventType(txevents.Namespace, transaction.EventOperationRollbackFor(name)); err != nil {
			return fmt.Errorf("register operation rollback event for %s: %w", name, err)
		}
		if err := events.RegisterEventType(txevents.Namespace, transaction.EventOperationCommitFor(name)); err != nil {
			return fmt.Errorf("register operation commit event for %s: %w", name, err)
		}
	}

	for _, name := range b.participantNames {
		b.subscribePhase(ctx, name, phaseVerify)
		b.subscribePhase(ctx, name, phaseApply)
		b.subscribeOperationDecompose(ctx, name)
		b.subscribeOperationVerify(ctx, name)
		b.subscribeOperationApply(ctx, name)
		b.subscribeOperationRollback(ctx, name)
		b.subscribeOperationCommit(ctx, name)
	}
	b.subscribeRollback(ctx)
	b.subscribeCommitted(ctx)
	return nil
}

// Close unsubscribes every handler registered by Subscribe. Idempotent:
// a second call is a no-op, which means reload.go can defer it right after
// construction regardless of whether Subscribe succeeded.
func (b *configTxBridge) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for _, unsub := range b.unsubs {
		unsub()
	}
	b.unsubs = nil
}

// addUnsub appends an unsubscribe function under the lock. Used by the
// per-event helpers so Close can reliably reach every handle Subscribe
// registered.
func (b *configTxBridge) addUnsub(unsub func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.unsubs = append(b.unsubs, unsub)
}

// phaseKind distinguishes the verify and apply phases the bridge drives.
// The two phases share almost all their logic (subscribe to a per-plugin
// event, look up the plugin process, dispatch an RPC, emit an ack) so the
// bridge encodes the differences in data (a phaseKind value) rather than
// in two near-identical handler functions.
type phaseKind int

const (
	phaseVerify phaseKind = iota
	phaseApply
)

// eventType returns the per-plugin stream event type for this phase. Used
// by the shared subscribe loop to register the handler under the correct
// "verify-<plugin>" or "apply-<plugin>" key.
func (p phaseKind) eventType(name string) string {
	if p == phaseApply {
		return transaction.EventApplyFor(name)
	}
	return transaction.EventVerifyFor(name)
}

// runRPC drives the plugin-side RPC for this phase. Verify consumes the
// per-plugin candidate sections captured at bridge construction; apply uses
// the diff payload decoded from the stream event (which the orchestrator has
// already filtered per participant). A non-empty statusErr means the plugin
// rejected the change; a non-nil err means transport or encoding failure.
// declared is the capability declaration an accepted verify answer carried,
// nil when it carried none (and always nil for apply).
//
// The apply event reaches this method from two places, and SendConfigApply is
// the answer to both: the orchestrator's own apply phase, and the executor
// applying a coarse root node inside the ordered path
// (emitSectionApply in ../../config/transaction/orchestrator.go). The payload
// is the same ApplyEvent either way, so the bridge needs no way to tell them
// apart, and a participant that never registered an operation callback is
// reached through the `config-apply` one it did.
func (p phaseKind) runRPC(ctx context.Context, conn *ipc.PluginConn, verifySections []rpc.ConfigSection, applyDiffs []transaction.DiffSection, origin *rpc.VerifyOrigin) (statusErr string, declared *rpc.DeclareCapabilitiesInput, warnings []rpc.VerifyWarning, err error) {
	if p == phaseApply {
		out, rpcErr := conn.SendConfigApply(ctx, diffSectionsToDiffRPCSections(applyDiffs))
		if rpcErr != nil {
			return "", nil, nil, rpcErr
		}
		if out != nil && out.Status == plugin.StatusError {
			return out.Error, nil, nil, nil
		}
		return "", nil, nil, nil
	}
	out, rpcErr := conn.SendConfigVerifyWithOrigin(ctx, verifySections, origin)
	if rpcErr != nil {
		return "", nil, nil, rpcErr
	}
	if out == nil {
		return "", nil, nil, nil
	}
	if out.Status == plugin.StatusError {
		return out.Error, nil, out.Warnings, nil
	}
	return "", out.Capabilities, out.Warnings, nil
}

// emitFailed publishes the phase's failure ack. The orchestrator keys its
// ack channels off the event type, so verify-failed and apply-failed land
// on different channels even though the payload shapes are identical.
func (p phaseKind) emitFailed(b *configTxBridge, txID, name, errMsg string, warnings []rpc.VerifyWarning) {
	if p == phaseApply {
		b.emitApplyFailed(txID, name, errMsg)
		return
	}
	b.emitVerifyFailed(txID, name, errMsg, warnings)
}

// emitOK publishes the phase's success ack, echoing the plugin's declared
// budgets so the orchestrator picks up fresh estimates for the next tx.
func (p phaseKind) emitOK(b *configTxBridge, txID, name string, proc *process.Process, warnings []rpc.VerifyWarning) {
	if p == phaseApply {
		b.emitApplyOK(txID, name, proc)
		return
	}
	b.emitVerifyOK(txID, name, proc, warnings)
}

// phaseEnvelope is the common decoded shape for VerifyEvent and ApplyEvent.
// The two payload types from transaction/types.go share their wire format
// (transaction id + diffs + deadline), with VerifyEvent adding optional Origin.
// Verify ignores Diffs and uses the bridge's cached sections; apply consumes
// Diffs directly and leaves ApplyEvent bytes unchanged when Origin is omitted.
type phaseEnvelope struct {
	TransactionID string                    `json:"transaction-id"`
	Diffs         []transaction.DiffSection `json:"diffs"`
	DeadlineMS    int64                     `json:"deadline-ms"`
	Origin        *rpc.VerifyOrigin         `json:"origin,omitempty"`
}

// txIDProbe is a minimal unmarshal target used to recover the transaction
// ID from a partially-valid event payload. If the full envelope fails to
// unmarshal but the txID field is present, the bridge can still publish a
// failure ack the orchestrator will route correctly.
type txIDProbe struct {
	TransactionID string `json:"transaction-id"`
}

// subscribePhase registers a handler for the per-plugin event of the given
// phase. Each dispatch path is: extract txID (so a failure ack routes back
// even on partial parse), unmarshal the full envelope, look up the plugin
// process, run the phase RPC under a deadline derived from the event, emit
// the matching ack.
func (b *configTxBridge) subscribePhase(parentCtx context.Context, name string, ph phaseKind) {
	eventType := ph.eventType(name)
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, eventType, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string phase payload",
				"plugin", name, "event-type", eventType, "got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: non-string phase payload: got "+events.PayloadTypeName(p))
			return
		}
		raw := []byte(event)

		// Extract txID first so a failure ack from a later step has
		// the correct ack routing key even if the full envelope
		// unmarshal below fails on the diffs field.
		var probe txIDProbe
		if err := json.Unmarshal(raw, &probe); err != nil {
			logger().Error("config tx bridge: extract tx id",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: extract tx id: "+err.Error())
			return
		}

		var env phaseEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			logger().Error("config tx bridge: unmarshal phase event",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: unmarshal phase event: "+err.Error())
			ph.emitFailed(b, probe.TransactionID, name, "unmarshal phase event: "+err.Error(), nil)
			return
		}

		proc := b.lookupProcess(name)
		if proc == nil {
			ph.emitFailed(b, env.TransactionID, name, "plugin process not found (crashed?)", nil)
			return
		}
		conn := b.participants[name].conn
		if conn == nil {
			ph.emitFailed(b, env.TransactionID, name, "plugin connection closed (crashed?)", nil)
			return
		}

		rpcCtx, cancel := deadlineCtx(parentCtx, env.DeadlineMS)
		defer cancel()

		if ph == phaseApply {
			if err := b.installStagedCapabilities(); err != nil {
				ph.emitFailed(b, env.TransactionID, name, err.Error(), nil)
				return
			}
		}
		verifySections := b.verifySections[name]
		statusErr, declared, warnings, err := ph.runRPC(rpcCtx, conn, verifySections, env.Diffs, env.Origin)
		if err != nil {
			ph.emitFailed(b, env.TransactionID, name, err.Error(), warnings)
			return
		}
		if statusErr != "" {
			ph.emitFailed(b, env.TransactionID, name, statusErr, warnings)
			return
		}
		if ph == phaseVerify {
			if refusal := b.stageVerifiedCapabilities(name, declared); refusal != "" {
				ph.emitFailed(b, env.TransactionID, name, refusal, warnings)
				return
			}
		}
		ph.emitOK(b, env.TransactionID, name, proc, warnings)
	})
	b.addUnsub(unsub)
}

type operationIDProbe struct {
	ID string `json:"id"`
}

type opDecomposeProbe struct {
	TransactionID   string `json:"transaction-id"`
	Root            string `json:"root"`
	NetworkInstance string `json:"network-instance"`
}

func (p opDecomposeProbe) key() rpc.SectionKey {
	return rpc.SectionKey{Root: p.Root, NetworkInstance: p.NetworkInstance}
}

type opApplyProbe struct {
	TransactionID string           `json:"transaction-id"`
	Operation     operationIDProbe `json:"operation"`
}

type opRollbackProbe struct {
	TransactionID string             `json:"transaction-id"`
	Operations    []operationIDProbe `json:"operations"`
}

type opCommitProbe struct {
	TransactionID string `json:"transaction-id"`
}

// subscribeOperationDecompose registers the operation decomposition handler for one plugin.
func (b *configTxBridge) subscribeOperationDecompose(parentCtx context.Context, name string) {
	eventType := transaction.EventOperationDecomposeFor(name)
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, eventType, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string operation decompose payload",
				"plugin", name, "event-type", eventType, "got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: non-string operation decompose payload: got "+events.PayloadTypeName(p))
			return
		}
		raw := []byte(event)

		var probe opDecomposeProbe
		if err := json.Unmarshal(raw, &probe); err != nil {
			logger().Error("config tx bridge: extract operation decompose tx id",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: extract operation decompose tx id: "+err.Error())
			return
		}

		var ev transaction.ConfigOperationDecomposeEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			logger().Error("config tx bridge: unmarshal operation decompose event",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: unmarshal operation decompose event: "+err.Error())
			b.emitOperationDecomposeFailed(probe.TransactionID, name, probe.key(), "unmarshal operation decompose event: "+err.Error())
			return
		}

		key := rpc.SectionKey{Root: ev.Root, NetworkInstance: ev.NetworkInstance}

		proc := b.lookupProcess(name)
		if proc == nil {
			b.emitOperationDecomposeFailed(ev.TransactionID, name, key, "plugin process not found (crashed?)")
			return
		}
		conn := b.participants[name].conn
		if conn == nil {
			b.emitOperationDecomposeFailed(ev.TransactionID, name, key, "plugin connection closed (crashed?)")
			return
		}

		rpcCtx, cancel := deadlineCtx(parentCtx, ev.DeadlineMS)
		defer cancel()

		out, err := conn.SendConfigOperationDecompose(rpcCtx, &rpc.ConfigOperationDecomposeInput{
			TransactionID: ev.TransactionID,
			Root:          ev.Root,
			Active: rpc.ConfigSection{
				Root: ev.Root, Data: ev.ActiveRoot, Resolved: ev.ActiveResolved, NetworkInstance: ev.NetworkInstance,
				Table: ev.ActivePlacement.Table, Interfaces: ev.ActivePlacement.Interfaces,
			},
			Candidate: rpc.ConfigSection{
				Root: ev.Root, Data: ev.CandidateRoot, Resolved: ev.CandidateResolved, NetworkInstance: ev.NetworkInstance,
				Table: ev.CandidatePlacement.Table, Interfaces: ev.CandidatePlacement.Interfaces,
			},
			Diff: diffSectionToDiffRPCSection(ev.Diff),
			// The commit's disturbed addresses ride to the plugin with its
			// own diff: a binder whose address moves has no diff of its own
			// and answers from this field alone.
			DisturbedAddresses: ev.DisturbedAddresses,
		})
		if err != nil {
			b.emitOperationDecomposeFailed(ev.TransactionID, name, key, err.Error())
			return
		}
		if out != nil && out.Status == plugin.StatusError {
			b.emitOperationDecomposeFailed(ev.TransactionID, name, key, out.Error)
			return
		}
		var ops []transaction.ConfigOperation
		if out != nil {
			ops = out.Operations
		}
		b.emitOperationDecomposeOK(ev.TransactionID, name, key, ops)
	})
	b.addUnsub(unsub)
}

// subscribeOperationVerify registers the operation verification handler for one plugin.
func (b *configTxBridge) subscribeOperationVerify(parentCtx context.Context, name string) {
	eventType := transaction.EventOperationVerifyFor(name)
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, eventType, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string operation verify payload",
				"plugin", name, "event-type", eventType, "got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: non-string operation verify payload: got "+events.PayloadTypeName(p))
			return
		}
		raw := []byte(event)

		var probe opApplyProbe
		if err := json.Unmarshal(raw, &probe); err != nil {
			logger().Error("config tx bridge: extract operation verify tx id",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: extract operation verify tx id: "+err.Error())
			return
		}

		var ev transaction.ConfigOperationVerifyEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			logger().Error("config tx bridge: unmarshal operation verify event",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: unmarshal operation verify event: "+err.Error())
			b.emitOperationVerifyFailed(probe.TransactionID, name, probe.Operation.ID, "unmarshal operation verify event: "+err.Error(), nil)
			return
		}

		proc := b.lookupProcess(name)
		if proc == nil {
			b.emitOperationVerifyFailed(ev.TransactionID, name, ev.Operation.ID, "plugin process not found (crashed?)", nil)
			return
		}
		conn := b.participants[name].conn
		if conn == nil {
			b.emitOperationVerifyFailed(ev.TransactionID, name, ev.Operation.ID, "plugin connection closed (crashed?)", nil)
			return
		}

		rpcCtx, cancel := deadlineCtx(parentCtx, ev.DeadlineMS)
		defer cancel()

		out, err := conn.SendConfigOperationVerify(rpcCtx, &rpc.ConfigOperationVerifyInput{
			TransactionID: ev.TransactionID,
			Operation:     ev.Operation,
			DeadlineMS:    callbackDeadlineMS(rpcCtx),
			Origin:        ev.Origin,
		})
		if err != nil {
			b.emitOperationVerifyFailed(ev.TransactionID, name, ev.Operation.ID, err.Error(), nil)
			return
		}
		var warnings []rpc.VerifyWarning
		if out != nil {
			warnings = out.Warnings
		}
		if out != nil && out.Status == plugin.StatusError {
			b.emitOperationVerifyFailed(ev.TransactionID, name, ev.Operation.ID, out.Error, warnings)
			return
		}
		b.emitOperationVerifyOK(ev.TransactionID, name, ev.Operation.ID, warnings)
	})
	b.addUnsub(unsub)
}

// subscribeOperationApply registers the operation apply handler for one plugin.
// The operation executor publishes these per-plugin events; the bridge turns
// each event into the public SDK/RPC config-operation-apply callback.
func (b *configTxBridge) subscribeOperationApply(parentCtx context.Context, name string) {
	eventType := transaction.EventOperationApplyFor(name)
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, eventType, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string operation apply payload",
				"plugin", name, "event-type", eventType, "got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: non-string operation apply payload: got "+events.PayloadTypeName(p))
			return
		}
		raw := []byte(event)

		var probe opApplyProbe
		if err := json.Unmarshal(raw, &probe); err != nil {
			logger().Error("config tx bridge: extract operation apply tx id",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: extract operation apply tx id: "+err.Error())
			return
		}

		var ev transaction.ConfigOperationApplyEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			logger().Error("config tx bridge: unmarshal operation apply event",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: unmarshal operation apply event: "+err.Error())
			b.emitOperationApplyFailed(probe.TransactionID, name, probe.Operation.ID, "unmarshal operation apply event: "+err.Error())
			return
		}

		proc := b.lookupProcess(name)
		if proc == nil {
			b.emitOperationApplyFailed(ev.TransactionID, name, ev.Operation.ID, "plugin process not found (crashed?)")
			return
		}
		conn := b.participants[name].conn
		if conn == nil {
			b.emitOperationApplyFailed(ev.TransactionID, name, ev.Operation.ID, "plugin connection closed (crashed?)")
			return
		}

		if err := b.installStagedCapabilities(); err != nil {
			b.emitOperationApplyFailed(ev.TransactionID, name, ev.Operation.ID, err.Error())
			return
		}
		rpcCtx, cancel := deadlineCtx(parentCtx, ev.DeadlineMS)
		defer cancel()

		out, err := conn.SendConfigOperationApply(rpcCtx, &rpc.ConfigOperationApplyInput{
			TransactionID: ev.TransactionID,
			Operation:     ev.Operation,
			DeadlineMS:    callbackDeadlineMS(rpcCtx),
		})
		if err != nil {
			b.emitOperationApplyFailed(ev.TransactionID, name, ev.Operation.ID, err.Error())
			return
		}
		if out != nil && out.Status == plugin.StatusError {
			b.emitOperationApplyFailed(ev.TransactionID, name, ev.Operation.ID, out.Error)
			return
		}
		var readiness []transaction.ConfigOperationReadiness
		if out != nil {
			readiness = out.Readiness
		}
		b.emitOperationApplyOK(ev.TransactionID, name, ev.Operation.ID, readiness)
	})
	b.addUnsub(unsub)
}

// subscribeOperationRollback registers the operation rollback handler for one plugin.
func (b *configTxBridge) subscribeOperationRollback(parentCtx context.Context, name string) {
	eventType := transaction.EventOperationRollbackFor(name)
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, eventType, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string operation rollback payload",
				"plugin", name, "event-type", eventType, "got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: non-string operation rollback payload: got "+events.PayloadTypeName(p))
			return
		}
		raw := []byte(event)

		var probe opRollbackProbe
		if err := json.Unmarshal(raw, &probe); err != nil {
			logger().Error("config tx bridge: extract operation rollback tx id",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: extract operation rollback tx id: "+err.Error())
			return
		}
		operationID := firstOperationID(probe.Operations)

		var ev transaction.ConfigOperationRollbackEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			logger().Error("config tx bridge: unmarshal operation rollback event",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: unmarshal operation rollback event: "+err.Error())
			b.emitOperationRollbackFailed(probe.TransactionID, name, operationID, "unmarshal operation rollback event: "+err.Error())
			return
		}
		operationID = operationIDFromOperations(ev.Operations)

		proc := b.lookupProcess(name)
		if proc == nil {
			b.emitOperationRollbackFailed(ev.TransactionID, name, operationID, "plugin process not found (crashed?)")
			return
		}
		conn := b.participants[name].conn
		if conn == nil {
			b.emitOperationRollbackFailed(ev.TransactionID, name, operationID, "plugin connection closed (crashed?)")
			return
		}

		rpcCtx, cancel := rollbackRPCCtx(parentCtx, ev.DeadlineMS)
		defer cancel()

		out, err := conn.SendConfigOperationRollback(rpcCtx, &rpc.ConfigOperationRollbackInput{
			TransactionID: ev.TransactionID,
			Operations:    ev.Operations,
			DeadlineMS:    callbackDeadlineMS(rpcCtx),
		})
		if err != nil {
			b.emitOperationRollbackFailed(ev.TransactionID, name, operationID, err.Error())
			return
		}
		if out != nil && out.Status == plugin.StatusError {
			b.emitOperationRollbackFailed(ev.TransactionID, name, operationID, out.Error)
			return
		}
		b.emitOperationRollbackOK(ev.TransactionID, name, operationID)
	})
	b.addUnsub(unsub)
}

// subscribeOperationCommit registers the operation commit handler for one plugin.
func (b *configTxBridge) subscribeOperationCommit(parentCtx context.Context, name string) {
	eventType := transaction.EventOperationCommitFor(name)
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, eventType, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string operation commit payload",
				"plugin", name, "event-type", eventType, "got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: non-string operation commit payload: got "+events.PayloadTypeName(p))
			return
		}
		raw := []byte(event)

		var probe opCommitProbe
		if err := json.Unmarshal(raw, &probe); err != nil {
			logger().Error("config tx bridge: extract operation commit tx id",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: extract operation commit tx id: "+err.Error())
			return
		}

		var ev transaction.ConfigOperationCommitEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			logger().Error("config tx bridge: unmarshal operation commit event",
				"plugin", name, "event-type", eventType, "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: unmarshal operation commit event: "+err.Error())
			b.emitOperationCommitFailed(probe.TransactionID, name, "unmarshal operation commit event: "+err.Error())
			return
		}

		proc := b.lookupProcess(name)
		if proc == nil {
			b.emitOperationCommitFailed(ev.TransactionID, name, "plugin process not found (crashed?)")
			return
		}
		conn := b.participants[name].conn
		if conn == nil {
			b.emitOperationCommitFailed(ev.TransactionID, name, "plugin connection closed (crashed?)")
			return
		}

		rpcCtx, cancel := deadlineCtx(parentCtx, ev.DeadlineMS)
		defer cancel()

		out, err := conn.SendConfigOperationCommit(rpcCtx, &rpc.ConfigOperationCommitInput{TransactionID: ev.TransactionID, DeadlineMS: callbackDeadlineMS(rpcCtx)})
		if err != nil {
			b.emitOperationCommitFailed(ev.TransactionID, name, err.Error())
			return
		}
		if out != nil && out.Status == plugin.StatusError {
			b.emitOperationCommitFailed(ev.TransactionID, name, out.Error)
			return
		}
		b.emitOperationCommitOK(ev.TransactionID, name)
	})
	b.addUnsub(unsub)
}

func firstOperationID(ops []operationIDProbe) string {
	if len(ops) == 0 {
		return ""
	}
	return ops[0].ID
}

func operationIDFromOperations(ops []transaction.ConfigOperation) string {
	if len(ops) == 0 {
		return ""
	}
	return ops[0].ID
}

// deadlineCtx derives a per-RPC context. When the event carries a non-zero
// Unix-millis deadline the returned context honors it; otherwise the parent
// is returned unchanged with a no-op cancel. Derived deadlines use the
// parent so that Close or server shutdown still cancels the RPC.
func deadlineCtx(parent context.Context, deadlineMS int64) (context.Context, context.CancelFunc) {
	if deadlineMS <= 0 {
		return parent, func() {}
	}
	return context.WithDeadline(parent, time.UnixMilli(deadlineMS))
}

// rollbackRPCBudget bounds a rollback RPC whose event carries no deadline,
// which only a caller other than the orchestrator and the executor produces.
// It is the rollback budget of a transaction with no apply deadline.
const rollbackRPCBudget = 90 * time.Second

// rollbackRPCCtx derives the context rollback RPCs run under. An ordinary end
// of parent does not end it, because a rollback follows exactly such an end
// and the plugin must still be told to undo; it ends at the instant the event
// carries, and at once when a shutdown stands the transaction down
// (transaction.RollbackContext). The caller MUST call the returned function.
func rollbackRPCCtx(parent context.Context, deadlineMS int64) (context.Context, context.CancelFunc) {
	budget := rollbackRPCBudget
	if deadlineMS > 0 {
		budget = time.Until(time.UnixMilli(deadlineMS))
	}
	return transaction.RollbackContext(parent, budget)
}

func callbackDeadlineMS(ctx context.Context) int64 {
	deadline, bounded := ctx.Deadline()
	if bounded {
		return deadline.UnixMilli()
	}
	return 0 // No advertised deadline exists on an unbounded test callback.
}

// subscribeRollback wires a single handler for the broadcast rollback event.
// When the orchestrator rolls back, the bridge fans out config-rollback RPCs
// to every participant and emits rollback-ok acks. RPC errors translate to a
// CodeBroken ack so the orchestrator restarts the plugin via its restartFn.
func (b *configTxBridge) subscribeRollback(parentCtx context.Context) {
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, transaction.EventRollback, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string rollback payload",
				"got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, configTxSubject, "config tx bridge: non-string rollback payload: got "+events.PayloadTypeName(p))
			return
		}
		var ev transaction.RollbackEvent
		if err := json.Unmarshal([]byte(event), &ev); err != nil {
			logger().Error("config tx bridge: unmarshal rollback event", "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, configTxSubject, "config tx bridge: unmarshal rollback event: "+err.Error())
			return
		}
		// Fan out to every participant. Each plugin dispatches in the
		// calling goroutine, so the orchestrator's publish returns only after
		// the last config-rollback RPC has: the bound that holds is this
		// context's, which ends at the instant the event carries (the
		// orchestrator's rollback deadline) and at once on shutdown.
		rollbackCtx, cancel := rollbackRPCCtx(parentCtx, ev.DeadlineMS)
		defer cancel()
		for _, name := range b.participantNames {
			b.dispatchRollback(rollbackCtx, ev.TransactionID, name)
		}
	})
	b.addUnsub(unsub)
}

// configCommittedTimeout bounds one config-committed RPC. The callback only
// closes the SDK's rollback gate, so a healthy plugin answers at once.
const configCommittedTimeout = 5 * time.Second

// subscribeCommitted wires a single handler for the broadcast committed event.
// The bridge fans a config-committed RPC out to every participant so each SDK
// closes its rollback gate: the undo set a plugin kept from this transaction's
// apply belongs to this transaction alone, and the rollback of a later one that
// never reached the plugin's apply must not replay it.
//
// The orchestrator collects no ack for committed, so a failed RPC is logged.
// The plugin then keeps its gate open until its next rollback or commit.
//
// The orchestrator publishes committed synchronously before the reload
// finishes, so each RPC is bounded by configCommittedTimeout: a plugin whose
// event loop is stuck delays the reload by that much, never indefinitely.
func (b *configTxBridge) subscribeCommitted(parentCtx context.Context) {
	unsub := b.server.SubscribeEngineEvent(txevents.Namespace, transaction.EventCommitted, func(p any) {
		event, ok := p.(string)
		if !ok {
			logger().Error("config tx bridge: non-string committed payload",
				"got", reflect.TypeOf(p),
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, configTxSubject, "config tx bridge: non-string committed payload: got "+events.PayloadTypeName(p))
			return
		}
		var ev transaction.CommittedEvent
		if err := json.Unmarshal([]byte(event), &ev); err != nil {
			logger().Error("config tx bridge: unmarshal committed event", "error", err,
				"code", diagnostic.CodeDoctorInternalDefect)
			raiseServerEvent(diagnostic.CodeDoctorInternalDefect, configTxSubject, "config tx bridge: unmarshal committed event: "+err.Error())
			return
		}
		b.server.publishCapabilities(b.capabilities.publishedNames())
		b.server.recordCommitted(ev.TransactionID)
		for _, name := range b.participantNames {
			b.dispatchCommitted(parentCtx, ev.TransactionID, name)
		}
	})
	b.addUnsub(unsub)
}

// dispatchCommitted calls config-committed on one plugin. A plugin that has
// gone away has no gate left to close, so a missing or replaced process is
// not an error; the manager's current process with no connection to send on
// records the commit it was not told of.
func (b *configTxBridge) dispatchCommitted(ctx context.Context, txID, name string) {
	proc, conn, ok := b.committedTarget(name)
	if !ok {
		return
	}
	if conn == nil {
		proc.RecordConfigCommit(txID, errConfigCommittedNoConn)
		logger().Error("config tx bridge: config-committed",
			"plugin", name, "transaction-id", txID, "error", errConfigCommittedNoConn,
			"code", CodeDoctorPluginConfigUnapplied)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, configCommittedTimeout)
	defer cancel()
	err := conn.SendConfigCommitted(ctx, txID)
	// The doctor reads the outcome (AC-22): a plugin not told keeps its
	// rollback gate open on this transaction's undo set.
	proc.RecordConfigCommit(txID, err)
	if err != nil {
		logger().Error("config tx bridge: config-committed",
			"plugin", name, "transaction-id", txID, "error", err,
			"code", CodeDoctorPluginConfigUnapplied)
	}
}

// errConfigCommittedNoConn is the config-committed outcome of a participant
// with no connection to send it on.
var errConfigCommittedNoConn = errors.New("the plugin has no connection to send config-committed on")

// committedTarget answers the process to tell of a commit and the connection
// to tell it on, false when there is nobody to tell. lookupProcess answers
// the lifetime that applied the transaction. Past it, a participant captured
// with no connection whose process the manager still runs, still with no
// connection, answers its process and a nil connection: that plugin was not
// told, and the doctor reads that process. A replaced process or connection
// answers false: the new lifetime's records start clean, and it holds no
// undo set of this transaction.
func (b *configTxBridge) committedTarget(name string) (*process.Process, *ipc.PluginConn, bool) {
	if proc := b.lookupProcess(name); proc != nil {
		return proc, b.participants[name].conn, true
	}
	participant, ok := b.participants[name]
	if !ok {
		return nil, nil, false
	}
	if participant.proc == nil {
		return nil, nil, false
	}
	if participant.conn != nil {
		return nil, nil, false
	}
	pm := b.server.procManager.Load()
	if pm == nil {
		return nil, nil, false
	}
	if pm.Get(participant.proc.Key()) != participant.proc {
		return nil, nil, false
	}
	if participant.proc.Conn() != nil {
		return nil, nil, false
	}
	return participant.proc, nil, true
}

// dispatchRollback calls config-rollback on one plugin and emits the ack.
// Missing processes or closed connections surface as CodeBroken so the
// orchestrator can restart the plugin via its restart callback.
func (b *configTxBridge) dispatchRollback(ctx context.Context, txID, name string) {
	proc := b.lookupProcess(name)
	if proc == nil {
		b.emitRollbackAck(txID, name, transaction.CodeBroken, "plugin process not found")
		return
	}
	conn := b.participants[name].conn
	if conn == nil {
		b.emitRollbackAck(txID, name, transaction.CodeBroken, "plugin connection closed")
		return
	}
	if err := conn.SendConfigRollback(ctx, txID); err != nil {
		b.emitRollbackAck(txID, name, transaction.CodeBroken, err.Error())
		return
	}
	b.emitRollbackAck(txID, name, transaction.CodeOK, "")
}

// lookupProcess refuses a replacement lifetime, including a replaced connection.
func (b *configTxBridge) lookupProcess(name string) *process.Process {
	participant, ok := b.participants[name]
	if !ok {
		return nil
	}
	if !participant.current(b.server) {
		return nil
	}
	return participant.proc
}

// emitVerifyOK publishes a verify-ok ack. Budgets come straight from the
// plugin registration so the orchestrator's flight deadline math reflects
// the latest declared estimates without plumbing SDK-side updates today.
func (b *configTxBridge) emitVerifyOK(txID, name string, proc *process.Process, warnings []rpc.VerifyWarning) {
	ack := transaction.VerifyAck{
		TransactionID:    txID,
		Plugin:           name,
		Status:           transaction.CodeOK,
		VerifyBudgetSecs: registrationVerifyBudget(proc),
		ApplyBudgetSecs:  registrationApplyBudget(proc),
		Warnings:         warnings,
	}
	b.emitAck(transaction.EventVerifyOK, ack, txID, name)
}

// emitVerifyFailed publishes a verify-failed ack with the provided error
// message. The orchestrator treats any verify-failed as an abort trigger.
func (b *configTxBridge) emitVerifyFailed(txID, name, errMsg string, warnings []rpc.VerifyWarning) {
	ack := transaction.VerifyAck{
		TransactionID: txID,
		Plugin:        name,
		Status:        transaction.CodeError,
		Error:         errMsg,
		Warnings:      warnings,
	}
	b.emitAck(transaction.EventVerifyFailed, ack, txID, name)
}

// emitApplyOK publishes an apply-ok ack, echoing the plugin's registered
// budgets back to the orchestrator for the next transaction.
func (b *configTxBridge) emitApplyOK(txID, name string, proc *process.Process) {
	ack := transaction.ApplyAck{
		TransactionID:    txID,
		Plugin:           name,
		Status:           transaction.CodeOK,
		VerifyBudgetSecs: registrationVerifyBudget(proc),
		ApplyBudgetSecs:  registrationApplyBudget(proc),
	}
	b.emitAck(transaction.EventApplyOK, ack, txID, name)
}

// emitApplyFailed publishes an apply-failed ack. The orchestrator reacts by
// publishing rollback on the broadcast event type.
func (b *configTxBridge) emitApplyFailed(txID, name, errMsg string) {
	ack := transaction.ApplyAck{
		TransactionID: txID,
		Plugin:        name,
		Status:        transaction.CodeError,
		Error:         errMsg,
	}
	b.emitAck(transaction.EventApplyFailed, ack, txID, name)
}

func (b *configTxBridge) emitOperationDecomposeOK(txID, name string, key rpc.SectionKey, ops []transaction.ConfigOperation) {
	ack := transaction.ConfigOperationDecomposeAck{
		TransactionID:   txID,
		Plugin:          name,
		Root:            key.Root,
		NetworkInstance: key.NetworkInstance,
		Status:          transaction.CodeOK,
		Operations:      ops,
	}
	b.emitAck(transaction.EventOperationDecomposeOK, ack, txID, name)
}

func (b *configTxBridge) emitOperationDecomposeFailed(txID, name string, key rpc.SectionKey, errMsg string) {
	ack := transaction.ConfigOperationDecomposeAck{
		TransactionID:   txID,
		Plugin:          name,
		Root:            key.Root,
		NetworkInstance: key.NetworkInstance,
		Status:          transaction.CodeError,
		Error:           errMsg,
	}
	b.emitAck(transaction.EventOperationDecomposeFailed, ack, txID, name)
}

func (b *configTxBridge) emitOperationVerifyOK(txID, name, operationID string, warnings []rpc.VerifyWarning) {
	ack := transaction.ConfigOperationVerifyAck{
		TransactionID: txID,
		Plugin:        name,
		OperationID:   operationID,
		Status:        transaction.CodeOK,
		Warnings:      warnings,
	}
	b.emitAck(transaction.EventOperationVerifyOK, ack, txID, name)
}

func (b *configTxBridge) emitOperationVerifyFailed(txID, name, operationID, errMsg string, warnings []rpc.VerifyWarning) {
	ack := transaction.ConfigOperationVerifyAck{
		TransactionID: txID,
		Plugin:        name,
		OperationID:   operationID,
		Status:        transaction.CodeError,
		Error:         errMsg,
		Warnings:      warnings,
	}
	b.emitAck(transaction.EventOperationVerifyFailed, ack, txID, name)
}

func (b *configTxBridge) emitOperationApplyOK(txID, name, operationID string, readiness []transaction.ConfigOperationReadiness) {
	ack := transaction.ConfigOperationApplyAck{
		TransactionID: txID,
		Plugin:        name,
		OperationID:   operationID,
		Status:        transaction.CodeOK,
		Readiness:     readiness,
	}
	b.emitAck(transaction.EventOperationApplyOK, ack, txID, name)
}

func (b *configTxBridge) emitOperationApplyFailed(txID, name, operationID, errMsg string) {
	ack := transaction.ConfigOperationApplyAck{
		TransactionID: txID,
		Plugin:        name,
		OperationID:   operationID,
		Status:        transaction.CodeError,
		Error:         errMsg,
	}
	b.emitAck(transaction.EventOperationApplyFailed, ack, txID, name)
}

func (b *configTxBridge) emitOperationRollbackOK(txID, name, operationID string) {
	ack := transaction.ConfigOperationRollbackAck{
		TransactionID: txID,
		Plugin:        name,
		OperationID:   operationID,
		Status:        transaction.CodeOK,
	}
	b.emitAck(transaction.EventOperationRollbackOK, ack, txID, name)
}

func (b *configTxBridge) emitOperationRollbackFailed(txID, name, operationID, errMsg string) {
	ack := transaction.ConfigOperationRollbackAck{
		TransactionID: txID,
		Plugin:        name,
		OperationID:   operationID,
		Status:        transaction.CodeError,
		Error:         errMsg,
	}
	b.emitAck(transaction.EventOperationRollbackFailed, ack, txID, name)
}

func (b *configTxBridge) emitOperationCommitOK(txID, name string) {
	ack := transaction.ConfigOperationCommitAck{
		TransactionID: txID,
		Plugin:        name,
		Status:        transaction.CodeOK,
	}
	b.emitAck(transaction.EventOperationCommitOK, ack, txID, name)
}

func (b *configTxBridge) emitOperationCommitFailed(txID, name, errMsg string) {
	ack := transaction.ConfigOperationCommitAck{
		TransactionID: txID,
		Plugin:        name,
		Status:        transaction.CodeError,
		Error:         errMsg,
	}
	b.emitAck(transaction.EventOperationCommitFailed, ack, txID, name)
}

// emitRollbackAck publishes a rollback-ok ack. A non-OK code signals the
// orchestrator to restart the plugin via restartFn before draining the
// next dependency tier.
func (b *configTxBridge) emitRollbackAck(txID, name, code, errMsg string) {
	ack := transaction.RollbackAck{
		TransactionID: txID,
		Plugin:        name,
		Code:          code,
		Error:         errMsg,
	}
	b.emitAck(transaction.EventRollbackOK, ack, txID, name)
}

// emitAck marshals an ack payload and pushes it onto the gateway. Errors
// are logged rather than propagated because ack emission happens from an
// engine event handler with no caller to receive an error -- the
// orchestrator will time out and report a coherent failure instead.
func (b *configTxBridge) emitAck(eventType string, payload any, txID, name string) {
	data, err := json.Marshal(payload)
	if err != nil {
		logger().Error("config tx bridge: marshal ack",
			"event-type", eventType, "plugin", name, "tx", txID, "error", err,
			"code", diagnostic.CodeDoctorInternalDefect)
		raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: marshal ack: "+err.Error())
		return
	}
	if _, err := b.gateway.EmitConfigEvent(eventType, data); err != nil {
		logger().Error("config tx bridge: emit ack",
			"event-type", eventType, "plugin", name, "tx", txID, "error", err,
			"code", diagnostic.CodeDoctorInternalDefect)
		raiseServerEvent(diagnostic.CodeDoctorInternalDefect, name, "config tx bridge: emit ack: "+err.Error())
	}
}

// registrationVerifyBudget reads the plugin's declared verify budget from
// its registration. Returns 0 when the plugin did not declare one, matching
// the orchestrator's "trivial" default.
func registrationVerifyBudget(proc *process.Process) int {
	reg := proc.Registration()
	if reg == nil {
		return 0
	}
	return reg.VerifyBudget
}

// registrationApplyBudget mirrors registrationVerifyBudget for apply.
func registrationApplyBudget(proc *process.Process) int {
	reg := proc.Registration()
	if reg == nil {
		return 0
	}
	return reg.ApplyBudget
}

// diffSectionsToDiffRPCSections converts to rpc.ConfigDiffSection, carrying
// Added/Removed/Changed through verbatim. This is the format config-apply
// already consumes.
func diffSectionsToDiffRPCSections(diffs []transaction.DiffSection) []rpc.ConfigDiffSection {
	out := make([]rpc.ConfigDiffSection, 0, len(diffs))
	for _, d := range diffs {
		out = append(out, diffSectionToDiffRPCSection(d))
	}
	return out
}

func diffSectionToDiffRPCSection(d transaction.DiffSection) rpc.ConfigDiffSection {
	return rpc.ConfigDiffSection{
		Root:     d.Root,
		Added:    d.Added,
		Removed:  d.Removed,
		Changed:  d.Changed,
		Resolved: d.Resolved,

		NetworkInstance: d.NetworkInstance,
		Table:           d.Table,
		Interfaces:      d.Interfaces,
	}
}
