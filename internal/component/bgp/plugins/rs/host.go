// Design: docs/architecture/bgp/structural-forwarding.md -- per-network-instance route server host
// Related: server.go -- routeServer, the isolated per-instance route server state

package rs

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// normalizeRSInstance maps wire network-instance names to the canonical
// in-memory map key: "" for default, "<vrf>" for named instances.
func normalizeRSInstance(inst string) string {
	if inst == "" {
		return ""
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

// rsHost isolates route server state per network instance inside the single
// bgp-rs process. Every network instance owns its own routeServer (peers,
// withdrawals, retained ledger, source-policy ledger, worker pool, replays,
// outputs, and departures).
type rsHost struct {
	plugin   *sdk.Plugin
	downCtx  context.Context
	stopDown context.CancelFunc

	mu           sync.RWMutex
	chanSize     int
	issues       *issuequeue.Queue
	receiveGate  string
	flowSpecGate string
	instances    map[string]*routeServer
}

func newRSHost(p *sdk.Plugin, chanSize int) *rsHost {
	downCtx, stopDown := context.WithCancel(context.Background())
	h := &rsHost{
		plugin:    p,
		downCtx:   downCtx,
		stopDown:  stopDown,
		chanSize:  chanSize,
		instances: make(map[string]*routeServer),
	}
	h.instances[""] = h.newInstanceLocked("")
	return h
}

func (h *rsHost) newInstanceLocked(inst string) *routeServer {
	rs := &routeServer{
		networkInstance: inst,
		plugin:          h.plugin,
		issues:          h.issues,
		receiveGate:     h.receiveGate,
		flowSpecGate:    h.flowSpecGate,
		peers:           make(map[workerKey]*PeerState),
		clk:             clock.RealClock{},
		downCtx:         h.downCtx,
	}
	rs.workers = newWorkerPool(func(key workerKey, item workItem) {
		rs.processForward(key, item)
	}, poolConfig{
		chanSize:    h.chanSize,
		idleTimeout: 5 * time.Second,
		clk:         rs.clk,
		issues:      h.issues,
		onDrained:   rs.flushWorkerBatch,
		onIdle:      rs.releaseParkedValidations,
		onClose:     rs.dropParkedValidations,
	})
	rs.wireFlowControl()
	return rs
}

func (h *rsHost) start(issues *issuequeue.Queue) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.issues = issues
	for _, rs := range h.instances {
		rs.issues = issues
		rs.workers.mu.Lock()
		rs.workers.cfg.issues = issues
		rs.workers.mu.Unlock()
	}
}

func (h *rsHost) bootChanSize() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.chanSize
}

func (h *rsHost) setChanSize(size int) {
	h.mu.Lock()
	h.chanSize = size
	instances := make([]*routeServer, 0, len(h.instances))
	for _, rs := range h.instances {
		instances = append(instances, rs)
	}
	h.mu.Unlock()
	for _, rs := range instances {
		rs.workers.setChanSize(size)
	}
}

func (h *rsHost) forInstance(inst string) *routeServer {
	inst = normalizeRSInstance(inst)
	h.mu.RLock()
	rs := h.instances[inst]
	h.mu.RUnlock()
	if rs != nil {
		return rs
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if rs := h.instances[inst]; rs != nil {
		return rs
	}
	rs = h.newInstanceLocked(inst)
	h.instances[inst] = rs
	return rs
}

func (h *rsHost) snapshotInstances() []*routeServer {
	h.mu.RLock()
	names := make([]string, 0, len(h.instances))
	for name := range h.instances {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]*routeServer, 0, len(names))
	for _, name := range names {
		out = append(out, h.instances[name])
	}
	h.mu.RUnlock()
	return out
}

func (h *rsHost) stopAll(started bool) {
	instances := h.snapshotInstances()
	for _, rs := range instances {
		rs.stopping.Store(true)
	}
	if !started {
		h.stopDown()
		return
	}
	for _, rs := range instances {
		rs.resumeAllPaused()
	}
	h.stopDown()
	for _, rs := range instances {
		rs.replays.stop()
		rs.outputs.stop()
		rs.stopDepartures()
		rs.workers.Stop()
	}
}

func (h *rsHost) handleStructuredEvents(events []any) error {
	for _, event := range events {
		se, ok := event.(*rpc.StructuredEvent)
		if !ok {
			continue
		}
		h.forInstance(se.NetworkInstance).handleStructuredEvent(se)
	}
	return nil
}

func (h *rsHost) handleTextEvent(eventStr string) error {
	if _, matched := retention.AcceptsCleanup(eventStr); matched {
		var failed error
		for _, rs := range h.snapshotInstances() {
			if _, err := rs.sealCleanup(eventStr); err != nil {
				failed = errors.Join(failed, err)
			}
		}
		return failed
	}
	if _, matched := retention.Accepts(eventStr); matched {
		for _, rs := range h.snapshotInstances() {
			rs.dispatchText(eventStr)
		}
		return nil
	}
	if h.tryHandleGateEvent(eventStr) {
		return nil
	}
	h.dispatchInstanceText(eventStr)
	return nil
}

func (h *rsHost) dispatchInstanceText(eventStr string) {
	inst, err := textEventNetworkInstance(eventStr)
	// refuse-by-default: guards RunRouteServer -- dispatchText handles unwrapping failure by logging and reporting on the default store
	if err != nil {
		h.forInstance("").dispatchText(eventStr)
		return
	}
	h.forInstance(inst).dispatchText(eventStr)
}

func (h *rsHost) tryHandleGateEvent(eventStr string) bool {
	// refuse-by-default: guards RunRouteServer -- dispatchText records the malformed flowspec-gate event as an internal defect without aborting subsequent events
	if matched, err := ribevents.ApplyFlowSpecGate(eventStr); err != nil {
		h.forInstance("").dispatchText(eventStr)
		return true
	} else if matched {
		if gate, gMatched, gErr := ribevents.DecodeFlowSpecGate(eventStr); gMatched && gErr == nil {
			h.mu.Lock()
			h.flowSpecGate = gate.Command
			for _, rs := range h.instances {
				rs.mu.Lock()
				rs.flowSpecGate = gate.Command
				rs.mu.Unlock()
				rs.clearGateQueryFailure()
			}
			h.mu.Unlock()
		}
		return true
	}
	// refuse-by-default: guards RunRouteServer -- dispatchText records the malformed validation-gate event as an internal defect without aborting subsequent events
	if gate, matched, err := ribevents.DecodeValidationGate(eventStr); err != nil {
		h.forInstance("").dispatchText(eventStr)
		return true
	} else if matched {
		h.mu.Lock()
		h.receiveGate = gate.Command
		for _, rs := range h.instances {
			rs.mu.Lock()
			rs.receiveGate = gate.Command
			rs.mu.Unlock()
		}
		h.mu.Unlock()
		ribevents.NoteValidationGate(gate)
		return true
	}
	// refuse-by-default: guards RunRouteServer -- malformed validation-change is logged and reported as doctor-internal-defect rather than aborting subsequent events
	if routes, matched, err := ribevents.DecodeValidationChange(eventStr); err != nil {
		defaultRS := h.forInstance("")
		reportErr := defaultRS.reportInternalDefect(rsPluginName, textbuf.New().Str("bgp-rs: validation-change refused: ").Err(err).String())
		logger().Warn("bgp-rs: validation-change refused",
			"code", diagnostic.CodeDoctorInternalDefect,
			"err", err,
			"fix", lifecycleDoctorFix,
			issuequeue.Outcome(reportErr))
		return true
	} else if matched {
		h.dispatchValidationChanged(routes)
		return true
	}
	return false
}

func (h *rsHost) dispatchValidationChanged(routes []ribevents.ValidationRoute) {
	if len(routes) == 0 {
		return
	}
	firstInst := normalizeRSInstance(routes[0].NetworkInstance)
	single := true
	for i := 1; i < len(routes); i++ {
		if normalizeRSInstance(routes[i].NetworkInstance) != firstInst {
			single = false
			break
		}
	}
	if single {
		h.forInstance(firstInst).validationChanged(routes)
		return
	}
	grouped := make(map[string][]ribevents.ValidationRoute)
	var order []string
	for _, route := range routes {
		inst := normalizeRSInstance(route.NetworkInstance)
		if _, seen := grouped[inst]; !seen {
			order = append(order, inst)
		}
		grouped[inst] = append(grouped[inst], route)
	}
	for _, inst := range order {
		h.forInstance(inst).validationChanged(grouped[inst])
	}
}

func textEventNetworkInstance(text string) (string, error) {
	unwrapped, _, _, err := bgptypes.UnwrapUpdateText(text)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(strings.TrimRight(unwrapped, "\n"))
	for i := 5; i+1 < len(fields); i++ {
		switch fields[i] {
		case "network-instance":
			return normalizeRSInstance(fields[i+1]), nil
		case "nlri", "mp", "cap":
			return "", nil
		}
	}
	return "", nil
}

func (h *rsHost) handleSourcePolicy(ctx context.Context, input rpc.SourcePolicyInput) error {
	return h.forInstance(input.Source.NetworkInstance).handleSourcePolicy(ctx, input)
}

func (h *rsHost) settleRetainedEvents(ctx context.Context) error {
	var failed error
	for _, rs := range h.snapshotInstances() {
		if err := rs.settleRetainedEvents(ctx); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (h *rsHost) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case lifecycleDoctorName, rsRuntimeDoctorName:
		var findings []rpc.DoctorCheckDiagnostic
		for _, rs := range h.snapshotInstances() {
			part, err := rs.doctorCheck(name)
			if err != nil {
				return nil, err
			}
			findings = append(findings, part...)
		}
		return findings, nil
	default:
		return h.forInstance("").doctorCheck(name)
	}
}

func (h *rsHost) handleCurrentExportOffer(ctx context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	return h.forInstance(input.NetworkInstance).handleCurrentExportOffer(ctx, input)
}

func (h *rsHost) handleCommandWithPipes(instance sdk.CommandInstance, command string, pipes []sdk.PipeOperation) (string, any, error) {
	return h.forInstance(instance.Name).handleCommandWithPipes(command, pipes)
}
