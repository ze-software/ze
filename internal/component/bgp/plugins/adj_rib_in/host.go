// Design: docs/architecture/plugin/rib-storage-design.md -- per-network-instance Adj-RIB-In host
// Related: rib.go -- AdjRIBInManager, the isolated per-instance receive store
// Related: pre_policy_config.go -- per-instance pre-policy stores and config transaction

package adj_rib_in

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// normalizeAdjRIBInInstance maps wire network-instance names to the canonical
// in-memory map key: "" for default, "<vrf>" for named instances.
func normalizeAdjRIBInInstance(inst string) string {
	if inst == "" {
		return ""
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

// adjRIBHost isolates Adj-RIB-In state per network instance inside the single
// bgp-adj-rib-in process. Every network instance owns its own AdjRIBInManager
// (stores, pending validation, source-policy ledgers, denial bounds, and
// retention ledger), preserving uint64 owner keys inside each instance.
type adjRIBHost struct {
	plugin        *sdk.Plugin
	ingestTracked bool

	// gateMu puts the validation-gate announcements of all instances in one
	// order: it is held from the read of the state until the emission ended, so
	// a later announcement never carries an older state. It MUST be taken before
	// mutationMu, mu and the mu of a store. The emission never enters this store
	// again: the engine queues the event for each subscriber, and the engine's
	// own subscriber only replaces its gate.
	gateMu sync.Mutex

	// shared holds the attributes and next hops that the routes of every instance
	// share, and locks itself. Nothing else crosses from one instance to another.
	shared *sharedOctets

	mu               sync.RWMutex
	started          bool
	issues           *issuequeue.Queue
	claimActive      func(string) bool
	inspectionPolicy *policy.Registry
	instances        map[string]*AdjRIBInManager
	// scanners stops and joins the timeout scanner of each instance.
	scanners map[string]func()
	// worker frees what the stores released in shared. start makes it, and
	// releaseStores joins it after the last release, so the removal of one
	// instance leaves it running.
	worker *attrtable.Worker
	// configured holds the named instances whose configuration has a `bgp`
	// block, nil until the first configuration was read (setConfigured).
	configured map[string]bool
	// metricPeers are the peers of the configuration applied last.
	metricPeers metricPeers
}

func newAdjRIBHost(p *sdk.Plugin) *adjRIBHost {
	h := &adjRIBHost{
		plugin:        p,
		ingestTracked: p != nil && p.IsInternal(),
		shared:        newSharedOctets(),
		instances:     make(map[string]*AdjRIBInManager),
	}
	h.instances[""] = h.buildInstanceManagerLocked("")
	return h
}

func (h *adjRIBHost) buildInstanceManagerLocked(inst string) *AdjRIBInManager {
	r := &AdjRIBInManager{
		plugin:          h.plugin,
		host:            h,
		networkInstance: inst,
		issues:          h.issues,
		// The place of NEXT_HOP is the rule the relay writer follows too.
		store:          newReceivedStore(h.shared, attribute.NextHopInsertOffset),
		peerUp:         make(map[netip.Addr]bool),
		pending:        make(map[compactPendingKey]*pendingRoute),
		earlyDecisions: make(map[compactPendingKey]*earlyDecision),
		ingestTracked:  h.ingestTracked,
	}
	if h.plugin != nil {
		r.emitValidation = r.emitValidationEvent
		r.announceGate = r.emitValidationGateEvent
		p := h.plugin
		r.querySelectedDispatch = func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
			return p.DispatchCommandArgsInInstance(ctx, inst, command, args, "")
		}
	}
	if h.inspectionPolicy != nil {
		r.inspectionPolicy.Store(h.inspectionPolicy)
	}
	if h.claimActive != nil {
		r.applyStartupClaims(h.claimActive)
	}
	return r
}

func (h *adjRIBHost) newInstanceManagerLocked(inst string) *AdjRIBInManager {
	r := h.buildInstanceManagerLocked(inst)
	if h.started {
		h.startInstanceScannerLocked(r)
	}
	return r
}

func (h *adjRIBHost) startInstanceScannerLocked(r *AdjRIBInManager) {
	stopCh := make(chan struct{})
	scannerDone := r.startTimeoutScanner(stopCh)
	if h.scanners == nil {
		h.scanners = make(map[string]func())
	}
	h.scanners[r.networkInstance] = sync.OnceFunc(func() {
		close(stopCh)
		<-scannerDone
	})
}

// start attaches the issue queue and starts timeout scanners for existing
// instances; instances created later inherit both.
func (h *adjRIBHost) start(issues *issuequeue.Queue) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.started {
		return
	}
	h.started = true
	h.issues = issues
	h.startSharedWorkerLocked()
	for _, r := range h.instances {
		r.issues = issues
		h.startInstanceScannerLocked(r)
	}
}

// startSharedWorkerLocked starts the one worker of the shared tables. No read of
// this plugin is marked: each one holds the lock of its store, so none can keep the
// worker from freeing, and a report that one does is a defect of Ze.
func (h *adjRIBHost) startSharedWorkerLocked() {
	worker, err := h.shared.group.StartWorker(attrtable.WorkerConfig{
		Clock: clock.RealClock{},
		LongRead: func(long attrtable.LongRead) {
			logger().Error("a read keeps Adj-RIB-In from freeing released attributes, and this plugin marks no read; this is a bgp-adj-rib-in defect, report it with this line",
				"code", diagnostic.CodeDoctorInternalDefect, "waiting", long.Waiting)
		},
		LongReadEnded: func() {
			logger().Info("Adj-RIB-In frees released attributes again")
		},
	})
	if err != nil {
		panic("BUG: bgp-adj-rib-in: attribute table worker: " + err.Error())
	}
	h.worker = worker
}

// releaseStores empties the store of every instance, then joins the worker of the
// shared tables, which works on what those releases leave. It MUST run after
// stopScanners and releaseValidationOwner: by then nothing changes a store any
// more, and a lookup that is still registered finds no route.
func (h *adjRIBHost) releaseStores() {
	for _, r := range h.snapshotInstances() {
		r.releaseStore()
	}
	h.mu.Lock()
	worker := h.worker
	h.worker = nil
	h.mu.Unlock()
	if worker != nil {
		worker.Stop()
	}
}

// stopScanners stops and joins every per-instance validation timeout scanner.
func (h *adjRIBHost) stopScanners() {
	h.mu.Lock()
	stops := h.scanners
	h.scanners = nil
	h.mu.Unlock()
	for _, stop := range stops {
		stop()
	}
}

// setConfigured records the named instances whose configuration has a `bgp`
// block. The caller MUST NOT change instances afterwards.
func (h *adjRIBHost) setConfigured(instances map[string]bool) {
	if instances == nil {
		instances = map[string]bool{}
	}
	h.mu.Lock()
	h.configured = instances
	h.mu.Unlock()
}

// dropRemovedInstances removes the store of each named instance that the
// configuration no longer runs BGP in, then tells the readers when no store
// validates any more. A store that stayed would keep the gate enabled for the
// whole process, with nobody left to disable it. An instance that comes back
// gets a new store.
//
// It MUST run once the commit is final: a rollback cannot put the routes back.
// A late event of a removed peer can make an empty store that does not
// validate; the next commit this plugin takes part in drops that one too, unless
// that commit brings the instance back, which then uses it.
func (h *adjRIBHost) dropRemovedInstances() error {
	h.gateMu.Lock()
	defer h.gateMu.Unlock()

	h.mu.Lock()
	var dropped []*AdjRIBInManager
	var stops []func()
	if h.configured != nil {
		for inst, r := range h.instances {
			if inst == "" {
				continue
			}
			if h.configured[inst] {
				continue
			}
			dropped = append(dropped, r)
			delete(h.instances, inst)
			if stop := h.scanners[inst]; stop != nil {
				stops = append(stops, stop)
				delete(h.scanners, inst)
			}
		}
	}
	h.mu.Unlock()

	for _, stop := range stops {
		stop()
	}
	validated := false
	var errs []error
	for _, r := range dropped {
		if err := r.removeValidationOwner(""); err != nil {
			errs = append(errs, fmt.Errorf("network instance %q: remove its receive store: %w", r.networkInstance, err))
		}
		if r.releaseRemoved() {
			validated = true
		}
	}
	if !validated {
		return errors.Join(errs...)
	}
	if h.validationEnabledAnywhere() {
		return errors.Join(errs...)
	}
	// The endpoints pinned to a dropped instance are told as well.
	state := ribevents.ValidationGateState{Command: eligibilityCommand}
	for _, r := range slices.Concat(h.snapshotInstances(), dropped) {
		if err := r.tellGate(state); err != nil {
			errs = append(errs, fmt.Errorf("network instance %q: %w", r.networkInstance, err))
		}
	}
	return errors.Join(errs...)
}

// tellOthersGateOff announces a gate that no instance needs any more in every
// instance but the one of said, which announced it already. Without it, an
// endpoint pinned to an instance that stopped validating earlier keeps the
// gate it was told then. A failure is logged and kept as a doctor finding, and
// costs that endpoint questions it need not ask. The caller MUST hold gateMu.
func (h *adjRIBHost) tellOthersGateOff(said *AdjRIBInManager, state ribevents.ValidationGateState) {
	for _, r := range h.snapshotInstances() {
		if r == said {
			continue
		}
		if err := r.tellGate(state); err != nil {
			logger().Warn("bgp-adj-rib-in: the end of validation was not announced: a reader in another process keeps asking for verdicts",
				"code", codeDoctorBGPRIBGateUnannounced, "fix", fixShowDoctor,
				"network-instance", r.networkInstance, "error", err)
		}
	}
}

// forInstance returns the AdjRIBInManager for canonical network instance inst,
// creating it lazily if absent. Never falls back to default for a named VRF.
func (h *adjRIBHost) forInstance(inst string) *AdjRIBInManager {
	inst = normalizeAdjRIBInInstance(inst)
	h.mu.RLock()
	r := h.instances[inst]
	h.mu.RUnlock()
	if r != nil {
		return r
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.instances[inst]; r != nil {
		return r
	}
	r = h.newInstanceManagerLocked(inst)
	h.instances[inst] = r
	return r
}

// handleInstanceCommand runs command in the store of caller, the instance as the
// engine sent it: `default` for a process pinned to it, "" for a request that
// runs in none. Both reach the default store, and only the eligibility command
// tells them apart (refuseForeignInstance).
func (h *adjRIBHost) handleInstanceCommand(caller, command string, args []string, peer string, pipes ...sdk.PipeOperation) (string, any, error) {
	if command == eligibilityCommand {
		return h.forInstance(caller).eligibilityAnswerCommand(caller, args)
	}
	return h.forInstance(caller).handleCommand(command, args, peer, pipes...)
}

// forInstanceIfExists returns the AdjRIBInManager for canonical network
// instance inst, or nil if that instance has no manager yet.
func (h *adjRIBHost) forInstanceIfExists(inst string) *AdjRIBInManager {
	inst = normalizeAdjRIBInInstance(inst)
	h.mu.RLock()
	r := h.instances[inst]
	h.mu.RUnlock()
	return r
}

// snapshotInstances returns all instances sorted by canonical instance name
// (default "" first).
func (h *adjRIBHost) snapshotInstances() []*AdjRIBInManager {
	h.mu.RLock()
	names := make([]string, 0, len(h.instances))
	for name := range h.instances {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]*AdjRIBInManager, 0, len(names))
	for _, name := range names {
		out = append(out, h.instances[name])
	}
	h.mu.RUnlock()
	return out
}

func (h *adjRIBHost) applyStartupClaims(claimActive func(string) bool) {
	h.mu.Lock()
	h.claimActive = claimActive
	for _, r := range h.instances {
		r.applyStartupClaims(claimActive)
	}
	h.mu.Unlock()
}

func (h *adjRIBHost) setInspectionPolicy(reg *policy.Registry) {
	h.mu.Lock()
	h.inspectionPolicy = reg
	for _, r := range h.instances {
		r.inspectionPolicy.Store(reg)
	}
	h.mu.Unlock()
}

func (h *adjRIBHost) handleSourcePolicy(ctx context.Context, input rpc.SourcePolicyInput) error {
	return h.forInstance(input.Source.NetworkInstance).handleSourcePolicy(ctx, input)
}

func (h *adjRIBHost) handleStructuredEvents(events []any) error {
	for _, event := range events {
		se, ok := event.(*rpc.StructuredEvent)
		if !ok {
			continue
		}
		if se.PeerAddress == "" {
			continue
		}
		r := h.forInstance(se.NetworkInstance)
		switch se.EventType {
		case rpc.EventKindState:
			r.handleStructuredState(se)
		case rpc.EventKindUpdate, rpc.EventKindUpdateFiltered:
			r.handleReceivedStructured(se)
		case rpc.EventKindUnspecified, rpc.EventKindOpen, rpc.EventKindNotification,
			rpc.EventKindKeepalive, rpc.EventKindRefresh, rpc.EventKindEOR,
			rpc.EventKindBoRR, rpc.EventKindEoRR, rpc.EventKindSent,
			rpc.EventKindNegotiated, rpc.EventKindUpdatePrePolicyOut, rpc.EventKindCount:
			// These events do not change Adj-RIB-In.
		default:
			// The plugin event set is open; unknown events do not change Adj-RIB-In.
		}
	}
	return nil
}

func (h *adjRIBHost) handleJSONEvent(jsonStr string) error {
	// Retention verdicts/cleanups carry peer owner + connection without an
	// outer instance tag; fan out to all instances (each ledger ignores owners
	// it never admitted and cleanup only matches stored owner/connection rows).
	if _, matched := retention.Accepts(jsonStr); matched {
		var firstErr error
		for _, r := range h.snapshotInstances() {
			if _, err := r.handleRetainedValidationEvent(jsonStr); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	}
	if _, matched := retention.AcceptsCleanup(jsonStr); matched {
		var firstErr error
		for _, r := range h.snapshotInstances() {
			if _, err := r.handleRetainedValidationEvent(jsonStr); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	}
	// Gate events (flowspec-gate / gate-query) apply across all instances.
	if ribevents.IsGateQuery(jsonStr) {
		for _, r := range h.snapshotInstances() {
			r.handleGateEvent(jsonStr)
		}
		return nil
	}
	if h.forInstance("").handleGateEvent(jsonStr) {
		return nil
	}

	inst, instErr := jsonBGPNetworkInstance(jsonStr)
	r := h.forInstance(inst)
	// refuse-by-default: guards runAdjRIBInPlugin -- malformed JSON event is logged and reported as doctor-internal-defect rather than aborting subsequent events
	if instErr != nil {
		logger().Warn("parse error", "code", diagnostic.CodeDoctorInternalDefect, "network-instance", inst, "error", instErr, "line", jsonStr[:min(100, len(jsonStr))])
		r.reportInternalDefect("event-parse", "failed to parse BGP event JSON", instErr)
		return nil
	}
	event, err := bgp.ParseEvent([]byte(jsonStr))
	// refuse-by-default: guards runAdjRIBInPlugin -- malformed JSON event is logged and reported as doctor-internal-defect rather than aborting subsequent events
	if err != nil {
		logger().Warn("parse error", "code", diagnostic.CodeDoctorInternalDefect, "network-instance", inst, "error", err, "line", jsonStr[:min(100, len(jsonStr))])
		r.reportInternalDefect("event-parse", "failed to parse BGP event JSON", err)
		return nil
	}
	r.dispatch(event)
	return nil
}

func jsonBGPNetworkInstance(jsonStr string) (string, error) {
	var envelope struct {
		BGP struct {
			NetworkInstance string `json:"network-instance"`
		} `json:"bgp"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &envelope); err != nil {
		return "", err
	}
	return normalizeAdjRIBInInstance(envelope.BGP.NetworkInstance), nil
}

// handleBatchValidateTyped applies each decision in the store of the network
// instance it names. A store that fails does not stop the others: a route whose
// verdict is lost can become eligible. A result means every store applied its
// decisions; the error names each instance whose store did not.
func (h *adjRIBHost) handleBatchValidateTyped(decisions []rpc.ValidationDecision) (*rpc.BatchValidateResult, error) {
	total := &rpc.BatchValidateResult{}
	var errs []error
	for _, group := range ni.GroupByInstance(decisions, decisionInstance) {
		part, err := h.forInstance(group.Instance).handleBatchValidateTyped(group.Items)
		if err != nil {
			errs = append(errs, fmt.Errorf("network instance %q: %w", group.Instance, err))
			continue
		}
		total.Accepted += part.Accepted
		total.Rejected += part.Rejected
		total.Early += part.Early
		total.Dropped += part.Dropped
	}
	if len(errs) != 0 {
		return nil, errors.Join(errs...)
	}
	return total, nil
}

func decisionInstance(decision *rpc.ValidationDecision) string {
	return normalizeAdjRIBInInstance(decision.NetworkInstance)
}

// validationEnabledAnywhere reports whether a store of any network instance
// validates. The gate of a reader is one for its whole process, so this is the
// state it is told.
func (h *adjRIBHost) validationEnabledAnywhere() bool {
	for _, r := range h.snapshotInstances() {
		r.mu.RLock()
		enabled := r.validationEnabled
		r.mu.RUnlock()
		if enabled {
			return true
		}
	}
	return false
}

func (h *adjRIBHost) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != adjRIBInRuntimeDoctorName {
		return h.forInstance("").doctorCheck(name)
	}
	var findings []rpc.DoctorCheckDiagnostic
	for _, r := range h.snapshotInstances() {
		findings = append(findings, r.runtimeDoctorCheck()...)
	}
	return findings, nil
}

func (h *adjRIBHost) askGateOwners(ctx context.Context) error {
	return h.forInstance("").askGateOwners(ctx)
}

func (h *adjRIBHost) removeValidationOwner(reason string) error {
	var errs []error
	for _, r := range h.snapshotInstances() {
		if err := r.removeValidationOwner(reason); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (h *adjRIBHost) releaseValidationOwner() {
	for _, r := range h.snapshotInstances() {
		r.releaseValidationOwner()
	}
}

func (h *adjRIBHost) validationFailure() error {
	var errs []error
	for _, r := range h.snapshotInstances() {
		if err := r.validationFailure(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Process-wide validation lookup adapters routing by route.NetworkInstance.
func (h *adjRIBHost) routeEligible(route ribevents.ValidationRoute, msgID uint64) bool {
	r := h.forInstanceIfExists(route.NetworkInstance)
	if r == nil {
		return false
	}
	return r.routeEligible(route, msgID)
}

func (h *adjRIBHost) routePresent(route ribevents.ValidationRoute) bool {
	r := h.forInstanceIfExists(route.NetworkInstance)
	if r == nil {
		return false
	}
	return r.routePresent(route)
}

func (h *adjRIBHost) eligibilityProgress(route ribevents.ValidationRoute, minimum uint64) (bool, error) {
	r := h.forInstanceIfExists(route.NetworkInstance)
	if r == nil {
		return false, nil
	}
	return r.eligibilityProgress(route, minimum)
}

func (h *adjRIBHost) routeValidationState(route ribevents.ValidationRoute, msgID uint64) (ribevents.RouteValidationState, error) {
	r := h.forInstanceIfExists(route.NetworkInstance)
	if r == nil {
		return ribevents.ValidationStateUnavailable, nil
	}
	return r.routeValidationState(route, msgID)
}

// validationStateReady reports whether a request that names no instance can be
// answered. A stopped store refuses it. An instance that does not validate
// refuses it only when no other one validates: a query about one of its routes
// gets that error from routeValidationState.
func (h *adjRIBHost) validationStateReady() error {
	validates := false
	var disabled error
	for _, r := range h.snapshotInstances() {
		err := r.validationStateReady()
		if err == nil {
			validates = true
			continue
		}
		failure, typed := errors.AsType[*ribevents.ValidationStateError](err)
		if !typed {
			return err
		}
		if failure.Kind != ribevents.ValidationStateFailureDisabled {
			return err
		}
		disabled = err
	}
	if validates {
		return nil
	}
	return disabled
}
