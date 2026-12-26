// Design: docs/architecture/api/process-protocol.md — direct transport bridge
// Related: conn.go — socket-based RPC transport (replaced by bridge for internal plugins)
// Related: filter_slot.go — the typed filter-update slot

package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/selector"
)

// structuredEventPool eliminates per-event heap allocation of StructuredEvent
// on the DirectBridge hot path. Get, fill fields, deliver, then put back.
var structuredEventPool = sync.Pool{
	New: func() any { return new(StructuredEvent) },
}

// DirectBridge mediates direct function calls between engine and plugin sides
// for internal plugins, bypassing JSON serialization and socket I/O.
//
// After the 5-stage startup completes, both sides register their handlers and
// signal ready. Once ready, the engine calls DeliverEvents directly (bypassing
// SendDeliverBatch) and the plugin calls DispatchRPC directly (bypassing
// engineMux.CallRPC).
// ErrBridgeClosed is returned by callback senders when callback channels are closed.
var ErrBridgeClosed = errors.New("bridge closed")

// ErrBridgeFailed is returned by callback senders after the plugin callback loop failed.
var ErrBridgeFailed = errors.New("bridge failed")

// BridgeCallback is an engine->plugin callback delivered through the bridge channel.
// The engine pushes these; the plugin's bridge event loop drains them serially.
type BridgeCallback struct {
	Method string                      // Callback method name (e.g., "ze-plugin-callback:execute-command")
	Params json.RawMessage             // Callback params (JSON -- reuses existing handler signatures)
	Result chan<- BridgeCallbackResult // Engine blocks on this until plugin responds
}

// BridgeCallbackResult is the plugin's response to a bridge callback.
type BridgeCallbackResult struct {
	Data json.RawMessage
	Err  error
}

type DirectBridge struct {
	deliverEvents            func(events []string) error
	deliverStructured        func(events []any) error
	hasStructured            atomic.Bool // set atomically when deliverStructured is written
	filterSlot               FilterSlotHandler
	hasFilterSlot            atomic.Bool // set atomically when filterSlot is written (filter_slot.go)
	dispatchRPC              func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)
	hasDispatchRPC           atomic.Bool // set atomically when dispatchRPC is written
	dispatchNative           func(context.Context, string, any) (any, bool, error)
	dispatchCommand          DispatchCommandInstanceHandler     // Typed fast path (no JSON)
	hasDispatchCmd           atomic.Bool                        // set atomically when dispatchCommand is written
	dispatchCommandArgs      DispatchCommandArgsInstanceHandler // Typed fast path with pre-tokenized args (no JSON)
	hasDispatchCmdArgs       atomic.Bool                        // set atomically when dispatchCommandArgs is written
	dispatchCommandAnswer    DispatchCommandAnswerHandler       // Typed answer path: a head, its records, a terminator
	hasDispatchCmdAnswer     atomic.Bool                        // set atomically when dispatchCommandAnswer is written
	executeCommand           ExecuteCommandHandler              // Typed engine->plugin command handler (no JSON input)
	hasExecuteCommand        atomic.Bool                        // set atomically when executeCommand is written
	executeCommandCh         chan ExecuteCommandRequest         // Engine->plugin typed execute-command callbacks
	emitEvent                EmitEventInstanceHandler           // Typed fast path (no JSON)
	hasEmitEvent             atomic.Bool                        // set atomically when emitEvent is written
	forwardCached            ForwardCachedHandler               // Typed fast path (no JSON) -- rs-fastpath-3
	hasForwardCached         atomic.Bool                        // set atomically when forwardCached is written
	releaseCached            ReleaseCachedInstanceHandler       // Typed fast path (no JSON) -- rs-fastpath-3
	hasReleaseCached         atomic.Bool                        // set atomically when releaseCached is written
	relayStoredRoute         RelayStoredRouteHandler            // Typed fast path (no JSON) -- egress-rail
	hasRelayStoredRoute      atomic.Bool                        // set atomically when relayStoredRoute is written
	selectRoutes             SelectRoutesHandler
	hasSelectRoutes          atomic.Bool
	originIntake             OriginIntakeHandler
	hasOriginIntake          atomic.Bool
	currentSelection         CurrentSelectionHandler
	hasCurrentSelection      atomic.Bool
	currentExportOffer       CurrentExportOfferHandler
	hasCurrentExportOffer    atomic.Bool
	originAdmissionLookup    OriginAdmissionLookupHandler
	hasOriginAdmissionLookup atomic.Bool
	runtimeInspect           RuntimeInspectHandler
	hasRuntimeInspect        atomic.Bool
	interactiveOpen          InteractiveOpenHandler
	hasInteractiveOpen       atomic.Bool
	interactiveInput         InteractiveInputHandler
	hasInteractiveInput      atomic.Bool
	interactiveResize        InteractiveResizeHandler
	hasInteractiveResize     atomic.Bool
	interactiveSignal        InteractiveSignalHandler
	hasInteractiveSignal     atomic.Bool
	interactiveClose         InteractiveCloseHandler
	hasInteractiveClose      atomic.Bool
	interactiveOutput        InteractiveOutputHandler
	hasInteractiveOutput     atomic.Bool
	interactiveExit          InteractiveExitHandler
	hasInteractiveExit       atomic.Bool
	injectWireRoute          InjectWireRouteInstanceHandler // Typed fast path (no JSON) -- bmp-6
	hasInjectWireRoute       atomic.Bool                    // set atomically when injectWireRoute is written
	updateRouteSel           UpdateRouteSelInstanceHandler  // Typed fast path with *selector.Selector
	hasUpdateRouteSel        atomic.Bool                    // set atomically when updateRouteSel is written
	batchValidate            BatchValidateHandler           // Typed fast path (no string serialization) -- rpki batching
	hasBatchValidate         atomic.Bool                    // set atomically when batchValidate is written
	callbackCh               chan BridgeCallback            // Engine->plugin callbacks (replaces pipe after startup)
	callbacksStopped         chan struct{}                  // Wakes queue and result waiters before channel closure.
	closeOnce                sync.Once                      // Guards callbackCh close (Stop may be called multiple times)
	sendMu                   sync.RWMutex                   // Held for reading by senders, for writing by CloseCallbacks
	sendClosed               bool                           // Guarded by sendMu: the callback channels are closed
	dispatchMu               sync.Mutex                     // Serializes dispatch admission with StopDispatch.
	dispatchClosed           bool
	dispatchWG               sync.WaitGroup
	deliveryMu               sync.Mutex // Serializes event admission with StopDelivery.
	deliveryClosed           bool
	deliveryWG               sync.WaitGroup
	failed                   atomic.Bool  // Set after callback loop failure; callers fail fast.
	failureMu                sync.RWMutex // Guards failureErr, read only after failed is set.
	failureErr               error        // First callback loop failure reported to later callers.
	ready                    atomic.Bool
	activated                atomic.Bool // Remains set after readiness is withdrawn during shutdown.
}

// NewDirectBridge creates a bridge. Both sides must register handlers and call
// SetReady before the bridge activates.
func NewDirectBridge() *DirectBridge {
	return &DirectBridge{
		callbackCh:       make(chan BridgeCallback, 16),
		callbacksStopped: make(chan struct{}),
		executeCommandCh: make(chan ExecuteCommandRequest, 16),
	}
}

// CallbackCh returns the channel for engine->plugin callbacks.
// The plugin's bridge event loop reads from this after pipe shutdown.
func (b *DirectBridge) CallbackCh() <-chan BridgeCallback {
	return b.callbackCh
}

// SendCallback sends an engine->plugin callback through the bridge channel.
// Blocks until the plugin returns a result, callbacks stop, or ctx expires.
// Used by PluginConn methods that do not have a typed bridge callback.
// Returns ErrBridgeClosed if the callback channel was closed during shutdown.
func (b *DirectBridge) SendCallback(ctx context.Context, method string, params json.RawMessage) (result json.RawMessage, err error) {
	if failErr := b.callbackFailure(); failErr != nil {
		return nil, failErr
	}
	defer func() {
		if r := recover(); r != nil {
			if failErr := b.callbackFailure(); failErr != nil {
				err = failErr
				return
			}
			err = ErrBridgeClosed
		}
	}()
	if !b.beginSend() {
		return nil, ErrBridgeClosed
	}
	resultCh := make(chan BridgeCallbackResult, 1)
	select {
	case b.callbackCh <- BridgeCallback{
		Method: method,
		Params: params,
		Result: resultCh,
	}:
		b.endSend()
	case <-ctx.Done():
		b.endSend()
		return nil, ctx.Err()
	case <-b.callbacksStopped:
		b.endSend()
		return nil, b.callbackStopError()
	}
	select {
	case r := <-resultCh:
		return r.Data, r.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-b.callbacksStopped:
		// A completed reply remains authoritative when closure races its reader.
		select {
		case r := <-resultCh:
			return r.Data, r.Err
		default:
			return nil, b.callbackStopError()
		}
	}
}

// FailCallbacks marks the callback bridge failed and closes callback channels.
// Safe to call multiple times; the first error is retained for future callers.
func (b *DirectBridge) FailCallbacks(err error) {
	if err == nil {
		err = ErrBridgeFailed
	}
	b.failureMu.Lock()
	if b.failureErr == nil {
		b.failureErr = err
	}
	b.failureMu.Unlock()
	if b.failed.CompareAndSwap(false, true) {
		b.ready.Store(false)
	}
	b.CloseCallbacks()
}

func (b *DirectBridge) callbackFailure() error {
	if !b.failed.Load() {
		return nil
	}
	b.failureMu.RLock()
	err := b.failureErr
	b.failureMu.RUnlock()
	if err == nil {
		return ErrBridgeFailed
	}
	return err
}

// CloseCallbacks closes the callback channels, signaling the plugin's bridge
// event loop to exit. Called during shutdown. Safe to call multiple times.
//
// Queue senders hold sendMu for reading. Wake them before taking it for writing,
// since a full callback queue may no longer have a reader during shutdown.
// Result waiters wake too, so an admitted event cannot wait on the stopped loop.
func (b *DirectBridge) CloseCallbacks() {
	b.StopDelivery()
	b.StopDispatch()
	b.closeOnce.Do(func() {
		close(b.callbacksStopped)
		b.sendMu.Lock()
		b.sendClosed = true
		close(b.callbackCh)
		close(b.executeCommandCh)
		b.sendMu.Unlock()
	})
}

// callbackStopError preserves the failure cause when a callback loop failed,
// and distinguishes ordinary shutdown from that failure.
func (b *DirectBridge) callbackStopError() error {
	if err := b.callbackFailure(); err != nil {
		return err
	}
	return ErrBridgeClosed
}

// beginSend takes the send side of sendMu and reports whether the caller CAN
// send. It returns false when the channels are already closed, and the caller
// must not call endSend in that case.
//
// A sender that blocks on a full channel holds the read lock. CloseCallbacks
// closes callbacksStopped first, waking the sender so it releases the lock even
// when the callback loop has already exited.
func (b *DirectBridge) beginSend() bool {
	b.sendMu.RLock()
	if b.sendClosed {
		b.sendMu.RUnlock()
		return false
	}
	return true
}

func (b *DirectBridge) endSend() { b.sendMu.RUnlock() }

// beginDispatch admits one plugin-to-engine call before shutdown. The caller
// MUST call endDispatch once for each admission it takes, on every path out,
// or WaitDispatch never returns.
func (b *DirectBridge) beginDispatch() bool {
	b.dispatchMu.Lock()
	defer b.dispatchMu.Unlock()
	if b.dispatchClosed {
		return false
	}
	b.dispatchWG.Add(1)
	return true
}

// endDispatch releases one admission. MUST be called exactly once for each
// beginDispatch that returned true, and MUST NOT be called for one that
// returned false.
func (b *DirectBridge) endDispatch() {
	b.dispatchWG.Done()
}

// StopDispatch rejects new plugin-to-engine calls without waiting for active calls.
// Safe to call multiple times.
func (b *DirectBridge) StopDispatch() {
	b.dispatchMu.Lock()
	b.dispatchClosed = true
	b.ready.Store(false)
	b.dispatchMu.Unlock()
}

// WaitDispatch waits for admitted plugin-to-engine calls to finish.
// Caller MUST call StopDispatch before WaitDispatch.
func (b *DirectBridge) WaitDispatch() {
	b.dispatchWG.Wait()
}

// beginDelivery admits one engine-to-plugin event batch. A successful caller
// MUST call deliveryWG.Done after the handler returns, including on panic.
func (b *DirectBridge) beginDelivery() bool {
	b.deliveryMu.Lock()
	defer b.deliveryMu.Unlock()
	if b.deliveryClosed {
		return false
	}
	b.deliveryWG.Add(1)
	return true
}

// StopDelivery rejects new event batches without waiting for admitted handlers.
// Safe for concurrent use and from a handler requesting its own shutdown. The
// lifecycle owner MUST call WaitDelivery outside all delivery handlers afterward.
func (b *DirectBridge) StopDelivery() {
	b.deliveryMu.Lock()
	b.deliveryClosed = true
	b.deliveryMu.Unlock()
}

// WaitDelivery joins every admitted event handler. The lifecycle owner MUST call
// StopDelivery first and MUST NOT call WaitDelivery from a delivery handler.
// No admission lock is held while a handler calls back into the engine.
func (b *DirectBridge) WaitDelivery() {
	b.deliveryWG.Wait()
}

// SetDeliverEvents registers the plugin-side event handler (engine→plugin direction).
// Called by the SDK after startup to register the onEvent dispatcher.
func (b *DirectBridge) SetDeliverEvents(fn func(events []string) error) {
	b.deliverEvents = fn
}

// SetDispatchRPC registers the engine-side RPC handler (plugin→engine direction).
// Called by the engine after startup to register the dispatch function.
func (b *DirectBridge) SetDispatchRPC(fn func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)) {
	b.dispatchRPC = fn
	b.hasDispatchRPC.Store(fn != nil)
}

// SetReady signals that both sides have registered their handlers and the bridge
// can be used for direct transport. Must be called after both SetDeliverEvents
// and SetDispatchRPC.
func (b *DirectBridge) SetReady() {
	b.dispatchMu.Lock()
	if !b.dispatchClosed {
		// Publish readiness before sticky activation: an observer of Activated
		// must not mistake the remaining startup write for bridge shutdown.
		b.ready.Store(true)
		b.activated.Store(true)
	}
	b.dispatchMu.Unlock()
}

// Ready reports whether the bridge is ready for direct transport.
func (b *DirectBridge) Ready() bool {
	return b.ready.Load()
}

// Activated reports whether the bridge ever became the delivery transport.
// Unlike Ready, it remains true after shutdown or callback failure, so callers
// MUST NOT fall back to startup IPC after an activated bridge stops.
func (b *DirectBridge) Activated() bool {
	return b.activated.Load()
}

// DeliveryError reports whether the bridge rejects event delivery now.
// Safe for concurrent use. It does not invoke handlers or reserve admission.
func (b *DirectBridge) DeliveryError() error {
	b.deliveryMu.Lock()
	defer b.deliveryMu.Unlock()
	if b.deliveryClosed {
		return ErrBridgeClosed
	}
	if !b.ready.Load() {
		return ErrBridgeClosed
	}
	return b.callbackFailure()
}

// SetDeliverStructured registers the plugin-side structured event handler.
// Called by the SDK after startup to enable structured delivery (engine→plugin).
// When set, the engine delivers structured events directly instead of formatting text.
// The hasStructured atomic bool creates a happens-before edge so that readers
// calling HasStructuredHandler or DeliverStructured see the function pointer.
func (b *DirectBridge) SetDeliverStructured(fn func(events []any) error) {
	b.deliverStructured = fn
	b.hasStructured.Store(fn != nil)
}

// HasStructuredHandler reports whether a structured delivery handler is registered.
// Uses atomic hasStructured flag — no direct read of the function pointer.
func (b *DirectBridge) HasStructuredHandler() bool {
	return b.ready.Load() && b.hasStructured.Load()
}

// DeliverStructured calls the plugin's structured event handler directly.
// Returns error if the handler is not set. The hasStructured atomic load
// creates a happens-before from SetDeliverStructured's write.
func (b *DirectBridge) DeliverStructured(events []any) error {
	if !b.beginDelivery() {
		return ErrBridgeClosed
	}
	defer b.deliveryWG.Done()
	if !b.hasStructured.Load() {
		return errors.New("structured handler not set")
	}
	return b.deliverStructured(events)
}

// DeliverEvents calls the plugin's event handler directly. Returns error if
// the bridge is not ready or the handler is not set.
func (b *DirectBridge) DeliverEvents(events []string) error {
	if !b.beginDelivery() {
		return ErrBridgeClosed
	}
	defer b.deliveryWG.Done()
	if !b.ready.Load() {
		return errors.New("bridge not ready")
	}
	if b.deliverEvents == nil {
		return errors.New("deliver handler not set")
	}
	return b.deliverEvents(events)
}

// DispatchCommandHandler is the typed handler for dispatch-command via DirectBridge.
// Returns the full DispatchCommandOutput struct to preserve raw JSON data and
// the separate error field without re-encoding.
type DispatchCommandHandler func(ctx context.Context, command string) (*DispatchCommandOutput, error)

// DispatchCommandInstanceHandler is the VRF-aware typed handler for
// dispatch-command via DirectBridge. Empty networkInstance means default.
type DispatchCommandInstanceHandler func(ctx context.Context, networkInstance, command string) (*DispatchCommandOutput, error)

// SetDispatchCommandInstance registers the VRF-aware engine-side typed
// dispatch-command handler.
func (b *DirectBridge) SetDispatchCommandInstance(fn DispatchCommandInstanceHandler) {
	b.dispatchCommand = fn
	b.hasDispatchCmd.Store(fn != nil)
}

// SetDispatchCommand registers the engine-side typed dispatch-command handler.
// Called by the engine after startup alongside SetDispatchRPC.
// The hasDispatchCmd atomic creates a happens-before edge so that readers
// calling HasDispatchCommand or DispatchCommand see the function pointer.
func (b *DirectBridge) SetDispatchCommand(fn DispatchCommandHandler) {
	if fn == nil {
		b.SetDispatchCommandInstance(nil)
		return
	}
	b.SetDispatchCommandInstance(func(ctx context.Context, networkInstance, command string) (*DispatchCommandOutput, error) {
		if networkInstance != "" {
			return nil, errors.New("dispatch-command handler does not support network-instance")
		}
		return fn(ctx, command)
	})
}

// DispatchCommand calls the engine's typed dispatch-command handler directly.
// Returns error if the handler is not set. The caller owns any transport
// completion action attached to the returned output.
func (b *DirectBridge) DispatchCommand(ctx context.Context, command string) (*DispatchCommandOutput, error) {
	return b.DispatchCommandInInstance(ctx, "", command)
}

// DispatchCommandInInstance calls the engine's typed dispatch-command handler
// for networkInstance ("" for default) with zero heap allocations.
func (b *DirectBridge) DispatchCommandInInstance(ctx context.Context, networkInstance, command string) (*DispatchCommandOutput, error) {
	if !b.beginDispatch() {
		return nil, ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ValidateNetworkInstance(networkInstance); err != nil {
		return nil, err
	}
	if !b.hasDispatchCmd.Load() {
		return nil, errors.New("dispatch-command handler not set")
	}
	return b.dispatchCommand(ctx, networkInstance, command)
}

// HasDispatchCommand reports whether the typed dispatch-command handler is set.
func (b *DirectBridge) HasDispatchCommand() bool {
	return b.ready.Load() && b.hasDispatchCmd.Load()
}

// DispatchCommandArgsHandler is the typed handler for dispatch-command-args via DirectBridge.
// It carries the exact registered command name, pre-tokenized args, and peer selector.
type DispatchCommandArgsHandler func(ctx context.Context, command string, args []string, peer string) (*DispatchCommandOutput, error)

// DispatchCommandArgsInstanceHandler is the VRF-aware typed handler for
// dispatch-command-args via DirectBridge. Empty networkInstance means default.
type DispatchCommandArgsInstanceHandler func(ctx context.Context, networkInstance, command string, args []string, peer string) (*DispatchCommandOutput, error)

// SetDispatchCommandArgsInstance registers the VRF-aware engine-side typed
// dispatch-command-args handler.
func (b *DirectBridge) SetDispatchCommandArgsInstance(fn DispatchCommandArgsInstanceHandler) {
	b.dispatchCommandArgs = fn
	b.hasDispatchCmdArgs.Store(fn != nil)
}

// SetDispatchCommandArgs registers the engine-side typed dispatch-command-args handler.
// Called by the engine after startup alongside SetDispatchRPC.
// The hasDispatchCmdArgs atomic creates a happens-before edge so that readers
// calling HasDispatchCommandArgs or DispatchCommandArgs see the function pointer.
func (b *DirectBridge) SetDispatchCommandArgs(fn DispatchCommandArgsHandler) {
	if fn == nil {
		b.SetDispatchCommandArgsInstance(nil)
		return
	}
	b.SetDispatchCommandArgsInstance(func(ctx context.Context, networkInstance, command string, args []string, peer string) (*DispatchCommandOutput, error) {
		if networkInstance != "" {
			return nil, errors.New("dispatch-command-args handler does not support network-instance")
		}
		return fn(ctx, command, args, peer)
	})
}

// DispatchCommandArgs calls the engine's typed dispatch-command-args handler
// directly. Returns error if the handler is not set. The hasDispatchCmdArgs
// atomic load creates a happens-before from SetDispatchCommandArgs' write. The
// caller owns any transport completion action attached to the returned output.
func (b *DirectBridge) DispatchCommandArgs(ctx context.Context, command string, args []string, peer string) (*DispatchCommandOutput, error) {
	return b.DispatchCommandArgsInInstance(ctx, "", command, args, peer)
}

// DispatchCommandArgsInInstance calls the engine's typed dispatch-command-args
// handler for networkInstance ("" for default) with zero heap allocations.
func (b *DirectBridge) DispatchCommandArgsInInstance(ctx context.Context, networkInstance, command string, args []string, peer string) (*DispatchCommandOutput, error) {
	if !b.beginDispatch() {
		return nil, ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ValidateNetworkInstance(networkInstance); err != nil {
		return nil, err
	}
	if !b.hasDispatchCmdArgs.Load() {
		return nil, errors.New("dispatch-command-args handler not set")
	}
	return b.dispatchCommandArgs(ctx, networkInstance, command, args, peer)
}

// HasDispatchCommandArgs reports whether the typed dispatch-command-args handler is set.
func (b *DirectBridge) HasDispatchCommandArgs() bool {
	return b.ready.Load() && b.hasDispatchCmdArgs.Load()
}

// DispatchCommandAnswerHandler is the typed handler for an answer-returning
// dispatch-command via DirectBridge. It hands back the answer itself -- the
// head, the records the walk produced, and the terminator -- rather than the
// {status, data, error} projection DispatchCommandHandler returns, so an
// in-process plugin reads the rows one at a time exactly as a plugin on the
// socket does (AC-7 of spec-record-answers-1-sdk-path).
//
// The handler MUST NOT start a goroutine for the answer or for a row: the
// records are pulled by the caller's own range (ai/rules/goroutine-lifecycle.md).
type DispatchCommandAnswerHandler func(ctx context.Context, command string) (*Answer, error)

// SetDispatchCommandAnswer registers the engine-side answer-returning
// dispatch-command handler. The hasDispatchCmdAnswer atomic creates a
// happens-before edge so that a caller of DispatchCommandAnswer sees the
// function pointer.
func (b *DirectBridge) SetDispatchCommandAnswer(fn DispatchCommandAnswerHandler) {
	b.dispatchCommandAnswer = fn
	b.hasDispatchCmdAnswer.Store(fn != nil)
}

// DispatchCommandAnswer calls the engine's answer-returning dispatch-command
// handler directly. Returns an error when the handler is not set.
//
// The dispatch admission spans the WALK, not just the call: the rows of an
// in-process answer are pulled from engine state after this returns, and
// StopDispatch plus WaitDispatch is the rollback barrier that must cover them.
// Releasing at the call would let a rollback tear that state down under a live
// walk.
//
// The caller therefore MUST range over Answer.Records, to its end or to a stop
// of its own, and MUST read Answer.Verdict, Answer.Err and Answer.Message after
// that range, exactly as it must for an answer that arrived over the socket
// (Answer, types.go). An answer whose records are never ranged holds the
// admission, and WaitDispatch waits for it.
func (b *DirectBridge) DispatchCommandAnswer(ctx context.Context, command string) (*Answer, error) {
	if !b.beginDispatch() {
		return nil, ErrBridgeClosed
	}
	if err := ctx.Err(); err != nil {
		b.endDispatch()
		return nil, err
	}
	if !b.hasDispatchCmdAnswer.Load() {
		b.endDispatch()
		return nil, errors.New("dispatch-command-answer handler not set")
	}
	answer, err := b.dispatchCommandAnswer(ctx, command)
	if err != nil {
		b.endDispatch()
		return nil, err
	}
	if answer == nil {
		b.endDispatch()
		return nil, errors.New("dispatch-command-answer handler returned no answer")
	}
	answer.Records = b.releaseOnWalkEnd(answer.Records)
	return answer, nil
}

// releaseOnWalkEnd wraps the records of an in-process answer so the dispatch
// admission DispatchCommandAnswer took is released when the range over them
// ends, by exhaustion or by the consumer stopping, and released exactly once.
//
// The once is what makes a second range harmless. Whether a second range yields
// anything is the producer's business -- an answer read off the socket is spent
// and one built over a slice is not -- and either way there is exactly ONE
// admission to release. Without the once a second range would release an
// admission this call no longer holds and drive the wait group negative.
//
// MUST be paired with beginDispatch: this is the endDispatch for the call that
// produced the answer, and it is the only one on this path.
func (b *DirectBridge) releaseOnWalkEnd(records iter.Seq[Record]) iter.Seq[Record] {
	var released sync.Once
	return func(yield func(Record) bool) {
		defer released.Do(b.endDispatch)
		if records == nil {
			return
		}
		for record := range records {
			if !yield(record) {
				return
			}
		}
	}
}

// UpdateRouteSelHandler is the typed handler for update-route that carries
// a *selector.Selector instead of a peer selector string.
type UpdateRouteSelHandler func(ctx context.Context, sel *selector.Selector, command string, meta map[string]any, sourcePolicyEpoch uint64) (announced, withdrawn uint32, err error)

// UpdateRouteSelResultHandler returns the complete update-route value. A
// nonnil output remains observable when err reports a partial failure.
type UpdateRouteSelResultHandler func(ctx context.Context, sel *selector.Selector, command string, meta map[string]any, sourcePolicyEpoch uint64) (*UpdateRouteOutput, error)

// UpdateRouteSelInstanceHandler is the VRF-aware typed handler for
// update-route carrying networkInstance by value ("" for default).
type UpdateRouteSelInstanceHandler func(ctx context.Context, networkInstance string, sel *selector.Selector, command string, meta map[string]any, sourcePolicyEpoch uint64) (*UpdateRouteOutput, error)

// SetUpdateRouteSelInstance installs the VRF-aware typed answer for the
// existing update-route RPC.
func (b *DirectBridge) SetUpdateRouteSelInstance(fn UpdateRouteSelInstanceHandler) {
	b.updateRouteSel = fn
	b.hasUpdateRouteSel.Store(fn != nil)
}

// SetUpdateRouteSel preserves the count-only registration contract.
func (b *DirectBridge) SetUpdateRouteSel(fn UpdateRouteSelHandler) {
	if fn == nil {
		b.SetUpdateRouteSelInstance(nil)
		return
	}
	b.SetUpdateRouteSelResult(func(ctx context.Context, sel *selector.Selector, command string, meta map[string]any, epoch uint64) (*UpdateRouteOutput, error) {
		announced, withdrawn, err := fn(ctx, sel, command, meta, epoch)
		return &UpdateRouteOutput{Announced: announced, Withdrawn: withdrawn}, err
	})
}

// SetUpdateRouteSelResult installs the full typed answer for the existing RPC.
func (b *DirectBridge) SetUpdateRouteSelResult(fn UpdateRouteSelResultHandler) {
	if fn == nil {
		b.SetUpdateRouteSelInstance(nil)
		return
	}
	b.SetUpdateRouteSelInstance(func(ctx context.Context, networkInstance string, sel *selector.Selector, command string, meta map[string]any, epoch uint64) (*UpdateRouteOutput, error) {
		if networkInstance != "" {
			return nil, errors.New("update-route-sel handler does not support network-instance")
		}
		return fn(ctx, sel, command, meta, epoch)
	})
}

// UpdateRouteSel returns the legacy counts without suppressing a real failure.
func (b *DirectBridge) UpdateRouteSel(ctx context.Context, sel *selector.Selector, command string, meta map[string]any, epoch uint64) (uint32, uint32, error) {
	output, err := b.UpdateRouteSelResultInInstance(ctx, "", sel, command, meta, epoch)
	if output == nil {
		return 0, 0, err
	}
	return output.Announced, output.Withdrawn, err
}

// UpdateRouteSelResult preserves counts, warnings and admission facts. It
// transfers the returned value to its caller; neither side may mutate aliases.
func (b *DirectBridge) UpdateRouteSelResult(ctx context.Context, sel *selector.Selector, command string, meta map[string]any, epoch uint64) (*UpdateRouteOutput, error) {
	return b.UpdateRouteSelResultInInstance(ctx, "", sel, command, meta, epoch)
}

// UpdateRouteSelResultInInstance calls the VRF-aware typed update-route slot
// for networkInstance ("" for default) with zero added heap allocations.
func (b *DirectBridge) UpdateRouteSelResultInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, command string, meta map[string]any, epoch uint64) (*UpdateRouteOutput, error) {
	if !b.beginDispatch() {
		return nil, ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ValidateNetworkInstance(networkInstance); err != nil {
		return nil, err
	}
	if !b.hasUpdateRouteSel.Load() {
		return nil, errors.New("update-route-sel handler not set")
	}
	output, err := b.updateRouteSel(ctx, networkInstance, sel, command, meta, epoch)
	if err != nil {
		return output, err
	}
	if err := ctx.Err(); err != nil {
		return output, err
	}
	resultErr := output.Err()
	return output, resultErr
}

// HasUpdateRouteSel reports readiness of the shared full/count typed slot.
func (b *DirectBridge) HasUpdateRouteSel() bool { return b.HasUpdateRouteSelResult() }

// HasUpdateRouteSelResult reports the full typed adapter, not origin admission.
func (b *DirectBridge) HasUpdateRouteSelResult() bool {
	return b.ready.Load() && b.hasUpdateRouteSel.Load()
}

// ExecuteCommandHandler is the plugin-side typed handler for execute-command.
// It preserves the existing command callback API while allowing DirectBridge to
// carry typed command data through the plugin callback loop. pipe is
// ExecuteCommandInput.Pipe, the command's declared pipe operations, so a
// plugin running in the daemon receives what a forked one reads off the wire.
type ExecuteCommandHandler func(serial, command string, args []string, peer string, pipe []PipeOperation) (*ExecuteCommandOutput, error)

// ExecuteCommandRequest is an engine->plugin command callback carried through
// DirectBridge without JSON marshaling.
type ExecuteCommandRequest struct {
	Serial  string
	Command string
	Args    []string
	Peer    string
	Pipe    []PipeOperation
	Result  chan<- ExecuteCommandResult
}

// ExecuteCommandResult is the plugin response for ExecuteCommandRequest.
type ExecuteCommandResult struct {
	Output *ExecuteCommandOutput
	Err    error
}

// SetExecuteCommand registers the plugin-side typed execute-command handler.
// Called by the SDK after startup alongside SetDeliverEvents.
func (b *DirectBridge) SetExecuteCommand(fn ExecuteCommandHandler) {
	b.executeCommand = fn
	b.hasExecuteCommand.Store(fn != nil)
}

// ExecuteCommand sends a typed execute-command callback to the plugin event
// loop and waits for the result, shutdown, or caller cancellation. It preserves
// callback-loop serialization without JSON marshaling for the request. pipe is
// the command's declared pipe operations (ExecuteCommandInput.Pipe), nil for
// none.
func (b *DirectBridge) ExecuteCommand(ctx context.Context, serial, command string, args []string, peer string, pipe []PipeOperation) (out *ExecuteCommandOutput, err error) {
	if failErr := b.callbackFailure(); failErr != nil {
		return nil, failErr
	}
	defer func() {
		if r := recover(); r != nil {
			if failErr := b.callbackFailure(); failErr != nil {
				out = nil
				err = failErr
				return
			}
			out = nil
			err = ErrBridgeClosed
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !b.beginSend() {
		return nil, ErrBridgeClosed
	}
	if !b.HasExecuteCommand() {
		b.endSend()
		return nil, errors.New("execute-command handler not set")
	}
	resultCh := make(chan ExecuteCommandResult, 1)
	select {
	case b.executeCommandCh <- ExecuteCommandRequest{
		Serial:  serial,
		Command: command,
		Args:    args,
		Peer:    peer,
		Pipe:    pipe,
		Result:  resultCh,
	}:
		b.endSend()
	case <-ctx.Done():
		b.endSend()
		return nil, ctx.Err()
	case <-b.callbacksStopped:
		b.endSend()
		return nil, b.callbackStopError()
	}
	select {
	case r := <-resultCh:
		return r.Output, r.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-b.callbacksStopped:
		select {
		case r := <-resultCh:
			return r.Output, r.Err
		default:
			return nil, b.callbackStopError()
		}
	}
}

// ExecuteCommandRequests returns the typed execute-command callback channel.
// The SDK bridge event loop drains it serially with the JSON callback channel.
func (b *DirectBridge) ExecuteCommandRequests() <-chan ExecuteCommandRequest {
	return b.executeCommandCh
}

// RunExecuteCommand runs the registered typed execute-command handler for req.
func (b *DirectBridge) RunExecuteCommand(req ExecuteCommandRequest) (*ExecuteCommandOutput, error) {
	if !b.hasExecuteCommand.Load() {
		return nil, errors.New("execute-command handler not set")
	}
	return b.executeCommand(req.Serial, req.Command, req.Args, req.Peer, req.Pipe)
}

// HasExecuteCommand reports whether the typed execute-command handler is set.
func (b *DirectBridge) HasExecuteCommand() bool {
	return b.ready.Load() && b.hasExecuteCommand.Load()
}

// EmitEventHandler is the typed handler for emit-event via DirectBridge.
// Skips all JSON serialization -- takes Go strings, returns delivered count.
type EmitEventHandler func(namespace, eventType, direction, peerAddress, event string) (int, error)

// EmitEventInstanceHandler is the VRF-aware typed handler for emit-event via
// DirectBridge. Empty networkInstance means default.
type EmitEventInstanceHandler func(networkInstance, namespace, eventType, direction, peerAddress, event string) (int, error)

// SetEmitEventInstance registers the VRF-aware engine-side typed emit-event
// handler.
func (b *DirectBridge) SetEmitEventInstance(fn EmitEventInstanceHandler) {
	b.emitEvent = fn
	b.hasEmitEvent.Store(fn != nil)
}

// SetEmitEvent registers the engine-side typed emit-event handler.
// Called by the engine after startup alongside SetDispatchRPC.
// The hasEmitEvent atomic creates a happens-before edge so that readers
// calling HasEmitEvent or EmitEvent see the function pointer.
func (b *DirectBridge) SetEmitEvent(fn EmitEventHandler) {
	if fn == nil {
		b.SetEmitEventInstance(nil)
		return
	}
	b.SetEmitEventInstance(func(networkInstance, namespace, eventType, direction, peerAddress, event string) (int, error) {
		if networkInstance != "" {
			return 0, errors.New("emit-event handler does not support network-instance")
		}
		return fn(namespace, eventType, direction, peerAddress, event)
	})
}

// EmitEvent calls the engine's typed emit-event handler directly.
// Returns error if the handler is not set. The hasEmitEvent atomic load
// creates a happens-before from SetEmitEvent's write.
func (b *DirectBridge) EmitEvent(namespace, eventType, direction, peerAddress, event string) (int, error) {
	return b.EmitEventInInstance("", namespace, eventType, direction, peerAddress, event)
}

// EmitEventInInstance calls the engine's typed emit-event handler for
// networkInstance ("" for default) with zero heap allocations.
func (b *DirectBridge) EmitEventInInstance(networkInstance, namespace, eventType, direction, peerAddress, event string) (int, error) {
	if !b.beginDispatch() {
		return 0, ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ValidateNetworkInstance(networkInstance); err != nil {
		return 0, err
	}
	if !b.hasEmitEvent.Load() {
		return 0, errors.New("emit-event handler not set")
	}
	return b.emitEvent(networkInstance, namespace, eventType, direction, peerAddress, event)
}

// HasEmitEvent reports whether the typed emit-event handler is set.
func (b *DirectBridge) HasEmitEvent() bool {
	return b.ready.Load() && b.hasEmitEvent.Load()
}

// ForwardCachedHandler is the typed handler for forward-cached via DirectBridge.
// Skips JSON entirely -- takes native Go slices. rs-fastpath-3.
//
// ctx is checked before dispatch; a canceled context short-circuits the call.
// Engine-side handlers may also honor ctx for long-running dispatch paths,
// though the current reactor path completes promptly.
type ForwardCachedHandler func(ctx context.Context, input ForwardCachedInput) (*CachedWriteOutput, error)

// SetForwardCached registers the engine-side typed forward-cached handler.
// Called by the engine after startup alongside SetDispatchRPC.
func (b *DirectBridge) SetForwardCached(fn ForwardCachedHandler) {
	b.forwardCached = fn
	b.hasForwardCached.Store(fn != nil)
}

// ForwardCached calls the engine's typed forward-cached handler directly.
// Returns ctx.Err() when ctx is already canceled before dispatch, or the
// handler's error otherwise. Not-set returns an error without dispatching.
func (b *DirectBridge) ForwardCached(ctx context.Context, input ForwardCachedInput) error {
	if !b.beginDispatch() {
		return ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := input.Validate(); err != nil {
		return err
	}
	if !b.hasForwardCached.Load() {
		return errors.New("ForwardCached handler not set")
	}
	output, err := b.forwardCached(ctx, input)
	if err != nil {
		return err
	}
	if !input.Bound() {
		return nil
	}
	return output.Validate(input.DeadlineMS)
}

func (b *DirectBridge) HasForwardCached() bool {
	return b.ready.Load() && b.hasForwardCached.Load()
}

// ReleaseCachedHandler is the typed handler for release-cached via DirectBridge.
// Skips JSON entirely -- takes native Go slices. rs-fastpath-3.
//
// ctx is checked before dispatch; a canceled context short-circuits the call.
type ReleaseCachedHandler func(ctx context.Context, ids []uint64) error

// ReleaseCachedInstanceHandler is the VRF-aware typed handler for
// release-cached via DirectBridge. Empty networkInstance means default.
type ReleaseCachedInstanceHandler func(ctx context.Context, networkInstance string, ids []uint64) error

// SetReleaseCachedInstance registers the VRF-aware engine-side typed
// release-cached handler.
func (b *DirectBridge) SetReleaseCachedInstance(fn ReleaseCachedInstanceHandler) {
	b.releaseCached = fn
	b.hasReleaseCached.Store(fn != nil)
}

// SetReleaseCached registers the engine-side typed release-cached handler.
// Called by the engine after startup alongside SetDispatchRPC.
func (b *DirectBridge) SetReleaseCached(fn ReleaseCachedHandler) {
	if fn == nil {
		b.SetReleaseCachedInstance(nil)
		return
	}
	b.SetReleaseCachedInstance(func(ctx context.Context, networkInstance string, ids []uint64) error {
		if networkInstance != "" {
			return errors.New("release-cached handler does not support network-instance")
		}
		return fn(ctx, ids)
	})
}

// ReleaseCached calls the engine's typed release-cached handler directly.
// Returns ctx.Err() when ctx is already canceled before dispatch, or the
// handler's error otherwise. Not-set returns an error without dispatching.
func (b *DirectBridge) ReleaseCached(ctx context.Context, ids []uint64) error {
	return b.ReleaseCachedInInstance(ctx, "", ids)
}

// ReleaseCachedInInstance calls the engine's typed release-cached handler for
// networkInstance ("" for default) with zero heap allocations.
func (b *DirectBridge) ReleaseCachedInInstance(ctx context.Context, networkInstance string, ids []uint64) error {
	if !b.beginDispatch() {
		return ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateNetworkInstance(networkInstance); err != nil {
		return err
	}
	if !b.hasReleaseCached.Load() {
		return errors.New("release-cached handler not set")
	}
	return b.releaseCached(ctx, networkInstance, ids)
}

// HasReleaseCached reports whether the typed release-cached handler is set.
func (b *DirectBridge) HasReleaseCached() bool {
	return b.ready.Load() && b.hasReleaseCached.Load()
}

// RelayStoredRouteHandler is the typed handler for relay-stored-route via
// DirectBridge. Skips JSON entirely -- takes native Go values.
// spec-fixit-bgp-egress-rail-divergence.
//
// ctx is checked before dispatch; a canceled context short-circuits the call.
type RelayStoredRouteHandler func(ctx context.Context, input RelayStoredRouteInput) (*CachedWriteOutput, error)

// SetRelayStoredRoute registers the engine-side typed relay-stored-route handler.
// Called by the engine after startup alongside SetDispatchRPC.
func (b *DirectBridge) SetRelayStoredRoute(fn RelayStoredRouteHandler) {
	b.relayStoredRoute = fn
	b.hasRelayStoredRoute.Store(fn != nil)
}

// RelayStoredRoute calls the engine's typed relay-stored-route handler directly.
// Returns ctx.Err() when ctx is already canceled before dispatch, or the
// handler's error otherwise. Not-set returns an error without dispatching.
func (b *DirectBridge) RelayStoredRoute(ctx context.Context, input RelayStoredRouteInput) error {
	if !b.beginDispatch() {
		return ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := input.Validate(); err != nil {
		return err
	}
	if !b.hasRelayStoredRoute.Load() {
		return errors.New("RelayStoredRoute handler not set")
	}
	output, err := b.relayStoredRoute(ctx, input)
	if err != nil {
		return err
	}
	if input.DestinationOwner == 0 {
		return nil
	}
	return output.Validate(input.DeadlineMS)
}

func (b *DirectBridge) HasRelayStoredRoute() bool {
	return b.ready.Load() && b.hasRelayStoredRoute.Load()
}

// InjectWireRouteHandler is the typed handler for inject-wire-route via DirectBridge.
// Skips JSON entirely -- takes raw BGP UPDATE body bytes. bmp-6.
// protocol identifies the source (e.g. "bmp"); peerKey identifies the peer
// within that protocol's namespace; updateBody is the BGP UPDATE payload
// (RFC 4271 Section 4.3, without the 19-byte BGP header).
type InjectWireRouteHandler func(protocol, peerKey string, updateBody []byte) error

// InjectWireRouteInstanceHandler is the VRF-aware typed handler for
// inject-wire-route via DirectBridge. Empty networkInstance means default.
type InjectWireRouteInstanceHandler func(networkInstance, protocol, peerKey string, updateBody []byte) error

// globalRouteInjector holds the process-wide InjectWireRouteHandler registered
// by the RIB plugin. The engine-side bridge handler reads this to dispatch
// inject-wire-route calls from any plugin to the RIB.
var globalRouteInjector atomic.Value

// RegisterRouteInjector stores the route injector handler (called by the RIB
// plugin at startup). Thread-safe via atomic.Value.
func RegisterRouteInjector(fn InjectWireRouteHandler) {
	globalRouteInjector.Store(fn)
}

// GetRouteInjector returns the registered route injector, or nil.
func GetRouteInjector() InjectWireRouteHandler {
	v := globalRouteInjector.Load()
	if v == nil {
		return nil
	}
	fn, _ := v.(InjectWireRouteHandler)
	return fn
}

// SetInjectWireRouteInstance registers the VRF-aware engine-side typed
// inject-wire-route handler.
func (b *DirectBridge) SetInjectWireRouteInstance(fn InjectWireRouteInstanceHandler) {
	b.injectWireRoute = fn
	b.hasInjectWireRoute.Store(fn != nil)
}

// SetInjectWireRoute registers the engine-side typed inject-wire-route handler.
// Called by the engine after startup alongside SetDispatchRPC.
func (b *DirectBridge) SetInjectWireRoute(fn InjectWireRouteHandler) {
	if fn == nil {
		b.SetInjectWireRouteInstance(nil)
		return
	}
	b.SetInjectWireRouteInstance(func(networkInstance, protocol, peerKey string, updateBody []byte) error {
		if networkInstance != "" {
			return errors.New("inject-wire-route handler does not support network-instance")
		}
		return fn(protocol, peerKey, updateBody)
	})
}

// InjectWireRoute calls the engine's typed inject-wire-route handler directly.
// Returns error if the handler is not set.
func (b *DirectBridge) InjectWireRoute(protocol, peerKey string, updateBody []byte) error {
	return b.InjectWireRouteInInstance("", protocol, peerKey, updateBody)
}

// InjectWireRouteInInstance calls the engine's typed inject-wire-route handler
// for networkInstance ("" for default) with zero heap allocations.
func (b *DirectBridge) InjectWireRouteInInstance(networkInstance, protocol, peerKey string, updateBody []byte) error {
	if !b.beginDispatch() {
		return ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ValidateNetworkInstance(networkInstance); err != nil {
		return err
	}
	if !b.hasInjectWireRoute.Load() {
		return errors.New("inject-wire-route handler not set")
	}
	return b.injectWireRoute(networkInstance, protocol, peerKey, updateBody)
}

// HasInjectWireRoute reports whether the typed inject-wire-route handler is set.
func (b *DirectBridge) HasInjectWireRoute() bool {
	return b.ready.Load() && b.hasInjectWireRoute.Load()
}

// ValidationDecision carries a route-validation decision through typed or JSON RPC.
// Ineligible retains a rejected route for re-evaluation; it MUST NOT accompany Accept.
// MsgID scopes the decision to one received UPDATE. A non-zero MsgID may buffer
// ahead of its UPDATE. Zero means an unversioned decision that applies only to a
// pending or installed route currently stored for that exact source; when no route
// is stored it is dropped without buffering and counted in BatchValidateResult.Dropped.
type ValidationDecision struct {
	NetworkInstance string `json:"network-instance,omitempty"`
	Accept          bool
	Ineligible      bool
	PeerAddr        string
	// PeerOwner and ConnectionID are captured original received facts.
	// Both zero name observations only; neither is an address wildcard.
	PeerOwner    uint64 `json:"peer-owner,string"`
	ConnectionID uint64 `json:"connection-id,string"`
	Family       string
	Prefix       string
	PathID       uint32
	ValState     uint8 // Origin state for accepted or retained routes: 1=Valid, 2=NotFound, 3=Invalid.
	MsgID        uint64
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (decision *ValidationDecision) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw ValidationDecision
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*decision = ValidationDecision(decoded)
	return nil
}

// BatchValidateResult carries the outcome counters from a batch validation.
type BatchValidateResult struct {
	Accepted int `json:"accepted"`
	Rejected int `json:"rejected"`
	Early    int `json:"early"`
	Dropped  int `json:"dropped"`
}

// BatchValidateHandler is the typed handler for batch-validate via DirectBridge.
// Skips string serialization for internal plugins.
type BatchValidateHandler func(decisions []ValidationDecision) (*BatchValidateResult, error)

// globalBatchValidator holds the legacy process-local BatchValidateHandler.
// Explicitly wired in-process clients may use it. The standard engine RPC
// routes the registered command owner instead, because this pointer cannot
// identify a receive store running forked or under another process lifetime.
var globalBatchValidator atomic.Value

// RegisterBatchValidator stores the batch validate handler (called by
// bgp adj-rib-in at startup). Thread-safe via atomic.Value.
func RegisterBatchValidator(fn BatchValidateHandler) {
	globalBatchValidator.Store(fn)
}

// GetBatchValidator returns the registered batch validate handler, or nil.
func GetBatchValidator() BatchValidateHandler {
	v := globalBatchValidator.Load()
	if v == nil {
		return nil
	}
	fn, _ := v.(BatchValidateHandler)
	return fn
}

// DNSResolveHandler answers a plugin's name lookup from the engine's single
// DNS resolver. records and ttl are what the answer carried; status is the
// response code in the resolver's own spelling (NOERROR, NXDOMAIN, SERVFAIL,
// REFUSED), which the plugin parses back through the package that declares it.
//
// An error means the exchange produced no answer at all. status then carries
// no meaning, and a caller MUST check the error before reading it.
//
// The handler MUST return by the deadline of ctx. A plugin in the daemon waits on
// this very call, so nothing else ends its lookup in time. For a plugin in its own
// process ctx has no deadline, and the plugin stops waiting on its side.
type DNSResolveHandler func(ctx context.Context, name string, qtype uint16) (records []string, ttl uint32, status string, err error)

// globalDNSResolver holds the process-wide DNSResolveHandler the hub registers
// at startup. The engine-side handler reads this to answer resolve-dns from
// any plugin, which keeps a resolver reference out of the plugin server: that
// package's component boundary admits aaa and audit alone.
var globalDNSResolver atomic.Value

// RegisterDNSResolver stores the DNS resolve handler. The hub calls it once at
// startup, beside the call that publishes the same resolver to the show
// commands, so both surfaces answer from one cache. Thread-safe via
// atomic.Value.
func RegisterDNSResolver(fn DNSResolveHandler) {
	globalDNSResolver.Store(fn)
}

// GetDNSResolver returns the registered DNS resolve handler, or nil. A nil
// return is refused by the caller rather than answered with an empty result: a
// plugin cannot tell "no resolver was wired" from "the name holds no address"
// unless the two take different paths.
func GetDNSResolver() DNSResolveHandler {
	v := globalDNSResolver.Load()
	if v == nil {
		return nil
	}
	fn, _ := v.(DNSResolveHandler)
	return fn
}

// SetBatchValidate registers a test-only typed batch-validate handler. When
// DispatchRPC is active on the bridge (every live engine connection),
// HasBatchValidate returns false and BatchValidate refuses so both in-daemon
// and forked callers route through rpc.MethodBatchValidate and its bus gate.
func (b *DirectBridge) SetBatchValidate(fn BatchValidateHandler) {
	b.batchValidate = fn
	b.hasBatchValidate.Store(fn != nil)
}

// BatchValidate calls the test-only typed batch-validate handler when no engine
// DispatchRPC is wired. On a live engine bridge (hasDispatchRPC == true) it
// refuses so callers cannot bypass rpc.MethodBatchValidate's bus send gate.
func (b *DirectBridge) BatchValidate(decisions []ValidationDecision) (*BatchValidateResult, error) {
	if !b.beginDispatch() {
		return nil, ErrBridgeClosed
	}
	defer b.endDispatch()
	if b.hasDispatchRPC.Load() {
		return nil, errors.New("batch-validate direct shortcut is disabled when DispatchRPC is active; call " + MethodBatchValidate)
	}
	if !b.hasBatchValidate.Load() {
		return nil, errors.New("batch-validate handler not set")
	}
	return b.batchValidate(decisions)
}

// HasBatchValidate reports whether the test-only typed batch-validate handler
// is active. Always false when DispatchRPC is wired, ensuring live in-daemon
// plugins route through rpc.MethodBatchValidate identically to forked plugins.
func (b *DirectBridge) HasBatchValidate() bool {
	if b.hasDispatchRPC.Load() {
		return false
	}
	return b.ready.Load() && b.hasBatchValidate.Load()
}

// DispatchRPC calls the engine's RPC handler directly. Returns error if
// the bridge is not ready or the handler is not set.
func (b *DirectBridge) DispatchRPC(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	if !b.beginDispatch() {
		return nil, ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !b.ready.Load() {
		return nil, errors.New("bridge not ready")
	}
	if b.dispatchRPC == nil {
		return nil, errors.New("dispatch handler not set")
	}
	return b.dispatchRPC(ctx, method, params)
}

// StructuredEvent carries peer context and event data through DirectBridge.
// Used by events.go to deliver BGP events to in-process plugins without text formatting.
//
// For UPDATE events, RawMessage is set to *types.RawMessage (carries AttrsWire
// for lazy per-attribute parsing and WireUpdate for zero-copy section access).
// For state events, State and Reason carry the event data; RawMessage is nil.
// For other wire messages (OPEN, NOTIFICATION, etc.), RawMessage is set.
//
// Async safety: RawMessage may reference zero-copy wire buffers that are reused
// after the callback returns. Plugins MUST copy any data they need to retain
// beyond the handler invocation. See types.RawMessage.IsAsyncSafe().
//
// Pooled via GetStructuredEvent/PutStructuredEvent — callers MUST return via
// PutStructuredEvent after all consumers have processed the event.
type StructuredEvent struct {
	// NetworkInstance names the network instance this event belongs to. Empty
	// means the default network instance so reflect.Value.IsZero stays true.
	NetworkInstance string
	PeerAddress     string   // Source peer address string
	PeerName        string   // Peer name from config
	PeerGroup       string   // Peer group name from config
	PeerAS          RemoteAS // Remote peer AS number, unknown before a dynamic peer's OPEN
	LocalAS         uint32   // Local AS number
	// RouterID is THIS speaker's BGP Identifier for the session, taken from the
	// peer's configuration (plugin.PeerInfo.RouterID). It said "Remote peer's
	// BGP Identifier (from OPEN)" until 2026-08-31 and never carried one, which
	// is how RFC 4271 Section 9.1.2.2 step f) came to compare the same number
	// against itself on every candidate.
	RouterID uint32
	// RemoteRouterID is the peer's BGP Identifier, as its OPEN carried it.
	// Zero before the OPEN is read and after teardown.
	RemoteRouterID uint32
	LocalAddress   string // Local address string
	// LocalPort and RemotePort are the established TCP socket endpoints.
	// Zero means no established transport; callers MUST NOT infer a port.
	LocalPort           uint16
	RemotePort          uint16
	EventType           EventKind        // EventKindUpdate, EventKindOpen, etc.
	Direction           MessageDirection // DirectionSent / DirectionReceived
	MessageID           uint64           // Unique message ID (0 for non-message events)
	State               SessionState     // For state events: SessionStateUp, SessionStateDown
	InitialReplay       uint64           // Exact peer-up replay session receipt; zero when absent.
	AttachedAfter       uint64           // On an up with ReasonAttached: the last UPDATE the session carried before this process was fed; none at or below it follows the up.
	DestinationSession  uint64           // Captured connection identity on state, actual SENT UPDATE and refresh events.
	SelectedDestination bool             // This recipient is the complete ordinary output owner.
	OrdinaryReplayOwned bool             // Captured UP has ordinary output; auxiliary automatic replay stands down, without granting authority.
	RIBFromDisable      bool             // Peer's bus rib block disables RIB output and automatic learned-route replay; advisory only.
	RIBToDisable        bool             // Peer's bus rib block disables feeding received routes to the RIB and learned-route stores; advisory only.
	// UpdateSendDenied reports that the captured exact Peer grants this UP
	// recipient no send-update permission. It suppresses destination work only;
	// source identity remains live. False or absence grants no write authority.
	UpdateSendDenied bool
	// Session scope flags copied from PeerInfo on state events (Q-5, AC-19).
	IsIBGP               bool // Session is iBGP (internal); false for eBGP
	RSClient             bool // Session has session rs-client true (RFC 7947)
	RouteReflectorClient bool // Session has route-reflector-client true (RFC 4456)
	// SessionGeneration is, for a down state event, the forward generation of
	// the session the down ended. A forwarding plugin's departure for that
	// down names it as recovery-generation meta, so the engine owes only
	// routes that session or an older one wrote. Zero on every other event.
	SessionGeneration uint64
	// NegotiatedOnly is, for a down state event, true when the connection
	// exchanged its OPENs and its session never came up. A plugin that retains
	// routes past a down keeps none for it, and leaves the routes an earlier
	// session left. False on every other event, the down with ReasonPeerRemoved
	// included, which also goes out for a peer that had no session.
	NegotiatedOnly    bool
	SourceID          uint32 // Registry identity for body-common forwarded source.
	SourcePolicyEpoch uint64 // Original received policy admission, independent of session generation.
	SourceReceipt     uint64 // Original engine-issued source session; zero is unrecorded.
	PeerOwner         uint64 // Event Peer incarnation; sent original-source identity stays in RawMessage.
	ConnectionID      uint64 // Original physical Session, independent of output authority or replay receipts.
	Reason            string // For state events: close reason
	// FSMEvent is, for a down state event, the RFC 4271 Section 8.1 number
	// of the FSM event that closed the session; zero means no relevant event,
	// the meaning RFC 7854 Section 4.9 gives two zero octets.
	FSMEvent      uint16
	RawMessage    any            // *types.RawMessage for wire messages, nil for synthetic events
	Meta          map[string]any // Route metadata (sent events only)
	SourcePeerStr string         // Source peer address for ribOut stale-scoping (sent events only)
	// UnheldRoles names the exclusive roles this plugin was told are claimed
	// (ConfigureInput.Claims) that NO other process taking delivery of this
	// event holds. A plugin that stood its own default behavior down for one of
	// these roles MUST run that behavior for this event. For this peer, nothing
	// else will. Peer-scoped events carry it. It is empty everywhere else.
	UnheldRoles []string
}

// GetStructuredEvent returns a StructuredEvent from the pool.
// All fields are zeroed. Caller MUST call PutStructuredEvent after use.
func GetStructuredEvent() *StructuredEvent {
	se, ok := structuredEventPool.Get().(*StructuredEvent)
	if !ok {
		se = new(StructuredEvent)
	}
	return se
}

// PutStructuredEvent returns a StructuredEvent to the pool after clearing all fields.
// MUST be called after all consumers have processed the event.
func PutStructuredEvent(se *StructuredEvent) {
	se.NetworkInstance = ""
	se.PeerAddress = ""
	se.PeerName = ""
	se.PeerGroup = ""
	se.PeerAS = RemoteAS{}
	se.LocalAS = 0
	se.RouterID = 0
	se.RemoteRouterID = 0
	se.LocalAddress = ""
	se.LocalPort = 0
	se.RemotePort = 0
	se.EventType = EventKindUnspecified
	se.Direction = DirectionUnspecified
	se.MessageID = 0
	se.State = SessionStateUnspecified
	se.InitialReplay = 0
	se.AttachedAfter = 0
	se.DestinationSession = 0
	se.SelectedDestination = false
	se.OrdinaryReplayOwned = false
	se.RIBFromDisable = false
	se.RIBToDisable = false
	se.UpdateSendDenied = false
	se.IsIBGP = false
	se.RSClient = false
	se.RouteReflectorClient = false
	se.SessionGeneration = 0
	se.NegotiatedOnly = false
	se.SourceID = 0
	se.SourcePolicyEpoch = 0
	se.SourceReceipt = 0
	se.PeerOwner = 0
	se.ConnectionID = 0
	se.Reason = ""
	se.FSMEvent = 0
	se.RawMessage = nil
	se.Meta = nil
	se.SourcePeerStr = ""
	se.UnheldRoles = nil
	structuredEventPool.Put(se)
}

// Bridger is implemented by connections that carry a DirectBridge reference.
// The SDK discovers the bridge via type assertion on net.Conn in NewWithConn.
type Bridger interface {
	Bridge() *DirectBridge
}

// BridgedConn wraps a net.Conn and carries a DirectBridge reference.
// It implements net.Conn by delegating all methods to the inner connection,
// and implements Bridger for bridge discovery via type assertion.
type BridgedConn struct {
	net.Conn
	bridge *DirectBridge
}

// NewBridgedConn wraps conn with a bridge reference. The returned connection
// is a drop-in replacement for net.Conn that also implements Bridger.
func NewBridgedConn(conn net.Conn, bridge *DirectBridge) net.Conn {
	return &BridgedConn{Conn: conn, bridge: bridge}
}

// Bridge returns the DirectBridge reference carried by this connection.
func (bc *BridgedConn) Bridge() *DirectBridge {
	return bc.bridge
}

// SetInteractiveOpen registers the plugin-side typed interactive-open handler.
func (b *DirectBridge) SetInteractiveOpen(fn InteractiveOpenHandler) {
	b.interactiveOpen = fn
	b.hasInteractiveOpen.Store(fn != nil)
}

// HasInteractiveOpen reports whether the typed interactive-open handler is ready.
func (b *DirectBridge) HasInteractiveOpen() bool {
	return b.ready.Load() && b.hasInteractiveOpen.Load()
}

// InteractiveOpen calls the plugin-side typed interactive-open handler directly.
func (b *DirectBridge) InteractiveOpen(ctx context.Context, input InteractiveOpenInput) (*InteractiveOpenOutput, error) {
	if !b.beginDelivery() {
		return nil, ErrBridgeClosed
	}
	defer b.deliveryWG.Done()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !b.ready.Load() {
		return nil, ErrBridgeClosed
	}
	if !b.hasInteractiveOpen.Load() {
		return nil, errors.New("interactive-open handler not set")
	}
	if err := input.Validate(); err != nil {
		return nil, err
	}
	out, err := b.interactiveOpen(ctx, input)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("interactive-open handler returned no limits")
	}
	if err := out.Validate(); err != nil {
		return nil, err
	}
	return out, nil
}

// SetInteractiveInput registers the plugin-side typed interactive-input handler.
func (b *DirectBridge) SetInteractiveInput(fn InteractiveInputHandler) {
	b.interactiveInput = fn
	b.hasInteractiveInput.Store(fn != nil)
}

// HasInteractiveInput reports whether the typed interactive-input handler is ready.
func (b *DirectBridge) HasInteractiveInput() bool {
	return b.ready.Load() && b.hasInteractiveInput.Load()
}

// InteractiveInput calls the plugin-side typed interactive-input handler directly.
func (b *DirectBridge) InteractiveInput(ctx context.Context, input InteractiveInputInput) error {
	if !b.beginDelivery() {
		return ErrBridgeClosed
	}
	defer b.deliveryWG.Done()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.ready.Load() {
		return ErrBridgeClosed
	}
	if !b.hasInteractiveInput.Load() {
		return errors.New("interactive-input handler not set")
	}
	if err := input.Validate(); err != nil {
		return err
	}
	return b.interactiveInput(ctx, input)
}

// SetInteractiveResize registers the plugin-side typed interactive-resize handler.
func (b *DirectBridge) SetInteractiveResize(fn InteractiveResizeHandler) {
	b.interactiveResize = fn
	b.hasInteractiveResize.Store(fn != nil)
}

// HasInteractiveResize reports whether the typed interactive-resize handler is ready.
func (b *DirectBridge) HasInteractiveResize() bool {
	return b.ready.Load() && b.hasInteractiveResize.Load()
}

// InteractiveResize calls the plugin-side typed interactive-resize handler directly.
func (b *DirectBridge) InteractiveResize(ctx context.Context, input InteractiveResizeInput) error {
	if !b.beginDelivery() {
		return ErrBridgeClosed
	}
	defer b.deliveryWG.Done()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.ready.Load() {
		return ErrBridgeClosed
	}
	if !b.hasInteractiveResize.Load() {
		return errors.New("interactive-resize handler not set")
	}
	if err := input.Validate(); err != nil {
		return err
	}
	return b.interactiveResize(ctx, input)
}

// SetInteractiveSignal registers the plugin-side typed interactive-signal handler.
func (b *DirectBridge) SetInteractiveSignal(fn InteractiveSignalHandler) {
	b.interactiveSignal = fn
	b.hasInteractiveSignal.Store(fn != nil)
}

// HasInteractiveSignal reports whether the typed interactive-signal handler is ready.
func (b *DirectBridge) HasInteractiveSignal() bool {
	return b.ready.Load() && b.hasInteractiveSignal.Load()
}

// InteractiveSignal calls the plugin-side typed interactive-signal handler directly.
func (b *DirectBridge) InteractiveSignal(ctx context.Context, input InteractiveSignalInput) error {
	if !b.beginDelivery() {
		return ErrBridgeClosed
	}
	defer b.deliveryWG.Done()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.ready.Load() {
		return ErrBridgeClosed
	}
	if !b.hasInteractiveSignal.Load() {
		return errors.New("interactive-signal handler not set")
	}
	if err := input.Validate(); err != nil {
		return err
	}
	return b.interactiveSignal(ctx, input)
}

// SetInteractiveClose registers the plugin-side typed interactive-close handler.
func (b *DirectBridge) SetInteractiveClose(fn InteractiveCloseHandler) {
	b.interactiveClose = fn
	b.hasInteractiveClose.Store(fn != nil)
}

// HasInteractiveClose reports whether the typed interactive-close handler is ready.
func (b *DirectBridge) HasInteractiveClose() bool {
	return b.ready.Load() && b.hasInteractiveClose.Load()
}

// InteractiveClose calls the plugin-side typed interactive-close handler directly.
func (b *DirectBridge) InteractiveClose(ctx context.Context, input InteractiveCloseInput) error {
	if !b.beginDelivery() {
		return ErrBridgeClosed
	}
	defer b.deliveryWG.Done()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.ready.Load() {
		return ErrBridgeClosed
	}
	if !b.hasInteractiveClose.Load() {
		return errors.New("interactive-close handler not set")
	}
	if err := input.Validate(); err != nil {
		return err
	}
	return b.interactiveClose(ctx, input)
}

// SetInteractiveOutput registers the engine-side typed interactive-output handler.
func (b *DirectBridge) SetInteractiveOutput(fn InteractiveOutputHandler) {
	b.interactiveOutput = fn
	b.hasInteractiveOutput.Store(fn != nil)
}

// HasInteractiveOutput reports whether the typed interactive-output handler is ready.
func (b *DirectBridge) HasInteractiveOutput() bool {
	return b.ready.Load() && b.hasInteractiveOutput.Load()
}

// InteractiveOutput calls the engine-side typed interactive-output handler directly.
func (b *DirectBridge) InteractiveOutput(ctx context.Context, input InteractiveOutputInput) error {
	if !b.beginDispatch() {
		return ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.ready.Load() {
		return ErrBridgeClosed
	}
	if !b.hasInteractiveOutput.Load() {
		return errors.New("interactive-output handler not set")
	}
	if err := input.Validate(); err != nil {
		return err
	}
	return b.interactiveOutput(ctx, input)
}

// SetInteractiveExit registers the engine-side typed interactive-exit handler.
func (b *DirectBridge) SetInteractiveExit(fn InteractiveExitHandler) {
	b.interactiveExit = fn
	b.hasInteractiveExit.Store(fn != nil)
}

// HasInteractiveExit reports whether the typed interactive-exit handler is ready.
func (b *DirectBridge) HasInteractiveExit() bool {
	return b.ready.Load() && b.hasInteractiveExit.Load()
}

// InteractiveExit calls the engine-side typed interactive-exit handler directly.
func (b *DirectBridge) InteractiveExit(ctx context.Context, input InteractiveExitInput) error {
	if !b.beginDispatch() {
		return ErrBridgeClosed
	}
	defer b.endDispatch()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.ready.Load() {
		return ErrBridgeClosed
	}
	if !b.hasInteractiveExit.Load() {
		return errors.New("interactive-exit handler not set")
	}
	if err := input.Validate(); err != nil {
		return err
	}
	return b.interactiveExit(ctx, input)
}
