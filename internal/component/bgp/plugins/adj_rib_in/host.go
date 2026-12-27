// Design: docs/architecture/plugin/rib-storage-design.md -- per-network-instance Adj-RIB-In host
// Related: rib.go -- AdjRIBInManager, the isolated per-instance receive store
// Related: pre_policy_config.go -- per-instance pre-policy stores and config transaction

package adj_rib_in

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"sync"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/seqmap"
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

	mu               sync.RWMutex
	started          bool
	issues           *issuequeue.Queue
	claimActive      func(string) bool
	inspectionPolicy *policy.Registry
	instances        map[string]*AdjRIBInManager
	scanners         []func()
}

func newAdjRIBHost(p *sdk.Plugin) *adjRIBHost {
	h := &adjRIBHost{
		plugin:        p,
		ingestTracked: p != nil && p.IsInternal(),
		instances:     make(map[string]*AdjRIBInManager),
	}
	h.instances[""] = h.newInstanceManagerLocked("")
	return h
}

func (h *adjRIBHost) newInstanceManagerLocked(inst string) *AdjRIBInManager {
	r := &AdjRIBInManager{
		plugin:          h.plugin,
		host:            h,
		networkInstance: inst,
		issues:          h.issues,
		ribIn:           make(map[receivedPeer]*seqmap.Map[compactRouteKey, *RawRoute]),
		peerUp:          make(map[netip.Addr]bool),
		pending:         make(map[compactPendingKey]*pendingRoute),
		earlyDecisions:  make(map[compactPendingKey]*earlyDecision),
		ingestTracked:   h.ingestTracked,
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
	if h.started {
		h.startInstanceScannerLocked(r)
	}
	return r
}

func (h *adjRIBHost) startInstanceScannerLocked(r *AdjRIBInManager) {
	stopCh := make(chan struct{})
	scannerDone := r.startTimeoutScanner(stopCh)
	h.scanners = append(h.scanners, sync.OnceFunc(func() {
		close(stopCh)
		<-scannerDone
	}))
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
	for _, r := range h.instances {
		r.issues = issues
		h.startInstanceScannerLocked(r)
	}
}

// stopScanners stops and joins every per-instance validation timeout scanner.
func (h *adjRIBHost) stopScanners() {
	h.mu.Lock()
	stops := slices.Clone(h.scanners)
	h.scanners = nil
	h.mu.Unlock()
	for _, stop := range stops {
		stop()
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

func (h *adjRIBHost) handleBatchValidateTyped(decisions []rpc.ValidationDecision) (*rpc.BatchValidateResult, error) {
	if len(decisions) == 0 {
		return &rpc.BatchValidateResult{}, nil
	}
	// Fast path: all decisions belong to a single network instance.
	firstInst := normalizeAdjRIBInInstance(decisions[0].NetworkInstance)
	single := true
	for i := 1; i < len(decisions); i++ {
		if normalizeAdjRIBInInstance(decisions[i].NetworkInstance) != firstInst {
			single = false
			break
		}
	}
	if single {
		return h.forInstance(firstInst).handleBatchValidateTyped(decisions)
	}
	// Mixed batch: group by instance while preserving order per instance.
	grouped := make(map[string][]rpc.ValidationDecision)
	var order []string
	for i := range decisions {
		inst := normalizeAdjRIBInInstance(decisions[i].NetworkInstance)
		if _, seen := grouped[inst]; !seen {
			order = append(order, inst)
		}
		grouped[inst] = append(grouped[inst], decisions[i])
	}
	total := &rpc.BatchValidateResult{}
	for _, inst := range order {
		part, err := h.forInstance(inst).handleBatchValidateTyped(grouped[inst])
		if err != nil {
			return nil, err
		}
		total.Accepted += part.Accepted
		total.Rejected += part.Rejected
		total.Early += part.Early
		total.Dropped += part.Dropped
	}
	return total, nil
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

func (h *adjRIBHost) validationStateReady() error {
	for _, r := range h.snapshotInstances() {
		if err := r.validationStateReady(); err != nil {
			return err
		}
	}
	return nil
}
