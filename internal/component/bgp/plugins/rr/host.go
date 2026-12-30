// Design: docs/architecture/bgp/structural-forwarding.md -- per-network-instance route reflector host
// Related: rr.go -- routeReflector, the isolated per-instance reflector state

package rr

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// normalizeRRInstance maps wire network-instance names to the canonical
// in-memory map key: "" for default, "<vrf>" for named instances.
func normalizeRRInstance(inst string) string {
	if inst == "" {
		return ""
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

// rrHost isolates route reflector state per network instance inside the single
// bgp-rr process. Every network instance owns its own routeReflector (peers,
// withdrawals, retention ledger, source-policy ledger, forward dispatcher,
// replay lifetimes, and departure workers).
type rrHost struct {
	plugin    *sdk.Plugin
	parentCtx context.Context
	downCtx   context.Context
	stopDown  context.CancelFunc

	mu              sync.RWMutex
	initialized     bool
	issues          *issuequeue.Queue
	receiveGate     string
	instances       map[string]*routeReflector
	stopValidations []func()
}

func newRRHost(p *sdk.Plugin, parentCtx context.Context) *rrHost {
	downCtx, stopDown := context.WithCancel(context.Background())
	h := &rrHost{
		plugin:    p,
		parentCtx: parentCtx,
		downCtx:   downCtx,
		stopDown:  stopDown,
		instances: make(map[string]*routeReflector),
	}
	h.instances[""] = h.newInstanceLocked("")
	return h
}

func (h *rrHost) newInstanceLocked(inst string) *routeReflector {
	rr := &routeReflector{
		networkInstance: inst,
		plugin:          h.plugin,
		issues:          h.issues,
		receiveGate:     h.receiveGate,
		peers:           make(map[peerIdentity]*peerState),
		withdrawals:     make(map[string]map[withdrawalKey]withdrawalInfo),
		downCtx:         h.downCtx,
	}
	rr.forwardDispatch = newRRForwardDispatcher(rr.runForwardTask)
	if h.initialized {
		h.stopValidations = append(h.stopValidations, rr.startValidation(h.parentCtx))
	}
	return rr
}

func (h *rrHost) start(issues *issuequeue.Queue) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.initialized {
		return
	}
	h.initialized = true
	h.issues = issues
	for _, rr := range h.instances {
		rr.issues = issues
		h.stopValidations = append(h.stopValidations, rr.startValidation(h.parentCtx))
	}
}

func (h *rrHost) forInstance(inst string) *routeReflector {
	inst = normalizeRRInstance(inst)
	h.mu.RLock()
	rr := h.instances[inst]
	h.mu.RUnlock()
	if rr != nil {
		return rr
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if rr := h.instances[inst]; rr != nil {
		return rr
	}
	rr = h.newInstanceLocked(inst)
	h.instances[inst] = rr
	return rr
}

func (h *rrHost) snapshotInstances() []*routeReflector {
	h.mu.RLock()
	names := make([]string, 0, len(h.instances))
	for name := range h.instances {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]*routeReflector, 0, len(names))
	for _, name := range names {
		out = append(out, h.instances[name])
	}
	h.mu.RUnlock()
	return out
}

// beginStop marks every reflector as stopping and ends the calls that run on the lifetime
// of the plugin. It waits for nothing, so the SDK can run it while an event handler still
// waits in such a call (sdk.Plugin.OnStopping). stopAll MUST follow it.
func (h *rrHost) beginStop() {
	for _, rr := range h.snapshotInstances() {
		rr.stopping.Store(true)
	}
	h.stopDown()
}

func (h *rrHost) stopAll(started bool) {
	h.beginStop()
	if !started {
		return
	}
	h.mu.Lock()
	stops := slices.Clone(h.stopValidations)
	h.stopValidations = nil
	h.mu.Unlock()
	for _, stop := range stops {
		stop()
	}
	for _, rr := range h.snapshotInstances() {
		rr.forwardDispatch.stop()
		rr.replays.stop()
		rr.stopDepartures()
	}
}

func (h *rrHost) handleStructuredEvents(events []any) error {
	var failed error
	for _, event := range events {
		se, ok := event.(*rpc.StructuredEvent)
		if !ok {
			continue
		}
		rr := h.forInstance(se.NetworkInstance)
		switch se.EventType {
		case rpc.EventKindUpdate:
			if msg, ok := se.RawMessage.(*bgptypes.RawMessage); ok {
				if err := rr.reflectWire(se, msg); err != nil {
					if _, ok := errors.AsType[*forwardOutputError](err); !ok {
						failed = errors.Join(failed, err)
					}
				}
			}
		case rpc.EventKindState:
			if err := rr.handleStructuredState(se); err != nil {
				failed = errors.Join(failed, err)
			}
		case rpc.EventKindOpen:
			if msg, ok := se.RawMessage.(*bgptypes.RawMessage); ok {
				if err := rr.handleStructuredOpen(se, msg); err != nil {
					failed = errors.Join(failed, err)
				}
			}
		case rpc.EventKindUnspecified, rpc.EventKindNotification, rpc.EventKindKeepalive,
			rpc.EventKindRefresh, rpc.EventKindEOR, rpc.EventKindBoRR, rpc.EventKindEoRR,
			rpc.EventKindSent, rpc.EventKindNegotiated, rpc.EventKindUpdateFiltered,
			rpc.EventKindUpdatePrePolicyOut, rpc.EventKindCount:
			// These events do not trigger reflection.
		default:
			// The plugin event set is open; unknown events do not trigger reflection.
		}
	}
	return failed
}

func (h *rrHost) handleTextEvent(text string) error {
	if _, matched := retention.AcceptsCleanup(text); matched {
		var failed error
		for _, rr := range h.snapshotInstances() {
			if err := rr.dispatchText(text); err != nil {
				failed = errors.Join(failed, err)
			}
		}
		return failed
	}
	if _, matched := retention.Accepts(text); matched {
		var failed error
		for _, rr := range h.snapshotInstances() {
			if err := rr.dispatchText(text); err != nil {
				failed = errors.Join(failed, err)
			}
		}
		return failed
	}
	if matched, err := ribevents.ApplyFlowSpecGate(text); matched {
		if err == nil {
			for _, rr := range h.snapshotInstances() {
				rr.clearGateQueryFailure()
			}
		}
		return err
	}
	if gate, matched, err := ribevents.DecodeValidationGate(text); err != nil {
		return err
	} else if matched {
		h.mu.Lock()
		h.receiveGate = gate.Command
		for _, rr := range h.instances {
			rr.mu.Lock()
			rr.receiveGate = gate.Command
			rr.mu.Unlock()
		}
		h.mu.Unlock()
		ribevents.NoteValidationGate(gate)
		return nil
	}
	if routes, matched, err := ribevents.DecodeValidationChange(text); err != nil {
		return err
	} else if matched {
		h.dispatchValidationChanged(routes)
		return nil
	}

	inst, err := textEventNetworkInstance(text)
	if err != nil {
		return err
	}
	err = h.forInstance(inst).dispatchText(text)
	if _, ok := errors.AsType[*forwardOutputError](err); ok {
		return nil
	}
	return err
}

func (h *rrHost) dispatchValidationChanged(routes []ribevents.ValidationRoute) {
	if len(routes) == 0 {
		return
	}
	firstInst := normalizeRRInstance(routes[0].NetworkInstance)
	single := true
	for i := 1; i < len(routes); i++ {
		if normalizeRRInstance(routes[i].NetworkInstance) != firstInst {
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
		inst := normalizeRRInstance(route.NetworkInstance)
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
			return normalizeRRInstance(fields[i+1]), nil
		case "nlri", "mp", openFieldCap:
			return "", nil
		}
	}
	return "", nil
}

func (h *rrHost) settleEvents(ctx context.Context) error {
	var failed error
	for _, rr := range h.snapshotInstances() {
		if err := rr.settleEvents(ctx); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (h *rrHost) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case replayDoctorName, rrRuntimeDoctorName:
		var findings []rpc.DoctorCheckDiagnostic
		for _, rr := range h.snapshotInstances() {
			part, err := rr.doctorCheck(name)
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

func (h *rrHost) handleCurrentExportOffer(ctx context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	return h.forInstance(input.NetworkInstance).handleCurrentExportOffer(ctx, input)
}

func (h *rrHost) handleSourcePolicy(ctx context.Context, input rpc.SourcePolicyInput) error {
	return h.forInstance(input.Source.NetworkInstance).handleSourcePolicy(ctx, input)
}

func (h *rrHost) handleCommand(instance sdk.CommandInstance, command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	return h.forInstance(instance.Name).handleCommand(command, args, pipes)
}
