// Design: docs/architecture/config/transaction-protocol.md -- verify-only pipeline and risk warning gate
// Related: orchestrator.go -- TxCoordinator.Execute invokes the risk gate between Phase 1 and Phase 2
// Related: executor.go -- OperationExecutor carries VerifyOrigin and returns raw operation warnings

package transaction

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type recordedWarning struct {
	plugin  string
	warning rpc.VerifyWarning
}

// cloneVerifyOrigin returns a deep copy of origin (including SessionRoute) so
// caller mutations cannot race with in-flight verify events.
func cloneVerifyOrigin(origin *rpc.VerifyOrigin) *rpc.VerifyOrigin {
	if origin == nil {
		return nil
	}
	copied := *origin
	if origin.SessionRoute != nil {
		route := *origin.SessionRoute
		copied.SessionRoute = &route
	}
	return &copied
}

// SetVerifyOrigin attaches the optional trusted committing session origin
// delivered on VerifyEvent and ConfigOperationVerifyEvent payloads.
func (o *TxCoordinator) SetVerifyOrigin(origin *rpc.VerifyOrigin) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.verifyOrigin = cloneVerifyOrigin(origin)
}

func (o *TxCoordinator) getVerifyOrigin() *rpc.VerifyOrigin {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.verifyOrigin
}

// recordWarnings stores warnings from plugin, normalizing any unknown severity
// to "info" and logging it at WARN level.
func (o *TxCoordinator) recordWarnings(plugin string, warnings []rpc.VerifyWarning) {
	if len(warnings) == 0 {
		return
	}
	normalized := make([]recordedWarning, 0, len(warnings))
	for _, w := range warnings {
		switch w.Severity {
		case rpc.VerifyWarningSeverityInfo, rpc.VerifyWarningSeverityRisk:
		default:
			logger().Warn("unknown verify warning severity; treating as info",
				"tx", o.txID, "plugin", plugin, "warning-code", w.Code, "severity", w.Severity, "code", diagnostic.CodeDoctorInternalDefect)
			w.Severity = rpc.VerifyWarningSeverityInfo
		}
		normalized = append(normalized, recordedWarning{plugin: plugin, warning: w})
	}
	o.mu.Lock()
	o.warnings = append(o.warnings, normalized...)
	o.mu.Unlock()
}

func (o *TxCoordinator) sortedRecordedWarnings() []recordedWarning {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.warnings) == 0 {
		return nil
	}
	sorted := make([]recordedWarning, len(o.warnings))
	copy(sorted, o.warnings)
	slices.SortFunc(sorted, func(a, b recordedWarning) int {
		if c := cmp.Compare(a.plugin, b.plugin); c != 0 {
			return c
		}
		if c := cmp.Compare(a.warning.Code, b.warning.Code); c != 0 {
			return c
		}
		if c := cmp.Compare(a.warning.Subject, b.warning.Subject); c != 0 {
			return c
		}
		return cmp.Compare(a.warning.Message, b.warning.Message)
	})
	return sorted
}

// snapshotWarnings returns all collected warnings sorted deterministically by
// plugin, code, subject, and message.
func (o *TxCoordinator) snapshotWarnings() []rpc.VerifyWarning {
	sorted := o.sortedRecordedWarnings()
	if len(sorted) == 0 {
		return nil
	}
	out := make([]rpc.VerifyWarning, len(sorted))
	for i := range sorted {
		out[i] = sorted[i].warning
	}
	return out
}

func (o *TxCoordinator) riskWarnings() []recordedWarning {
	sorted := o.sortedRecordedWarnings()
	var risks []recordedWarning
	for _, rw := range sorted {
		if rw.warning.Severity == rpc.VerifyWarningSeverityRisk {
			risks = append(risks, rw)
		}
	}
	return risks
}

func (o *TxCoordinator) shouldGateRiskWarnings() bool {
	origin := o.getVerifyOrigin()
	// refuse-by-default: guards Execute -- nil verifyOrigin fails closed on risk warnings
	if origin == nil {
		return true
	}
	if origin.LocalVerified {
		return false
	}
	if origin.Confirmed && origin.SupportsConfirm {
		return false
	}
	if origin.Force {
		return false
	}
	return true
}

// checkRiskGate enforces the Phase 1 -> Phase 2 risk-warning gate. Returns an
// *opererr.Error listing every risk warning and fix when a plain remote commit
// encounters one or more "risk" warnings.
func (o *TxCoordinator) checkRiskGate() error {
	risks := o.riskWarnings()
	if len(risks) == 0 {
		return nil
	}
	if !o.shouldGateRiskWarnings() {
		return nil
	}
	return riskGateRefusal(risks)
}

func riskGateRefusal(risks []recordedWarning) error {
	var problem textbuf.Buffer
	problem.Str("commit refused due to ").Int(int64(len(risks))).Str(" management-path risk ")
	if len(risks) == 1 {
		problem.Str("warning")
	} else {
		problem.Str("warnings")
	}
	for _, rw := range risks {
		w := rw.warning
		problem.Str("\n  [").Str(w.Code).Byte(']')
		if w.Subject != "" {
			problem.Byte(' ').Str(w.Subject)
		}
		problem.Str(": ").Str(w.Message)
		if w.Fix != "" {
			problem.Str(" (fix: ").Str(w.Fix).Byte(')')
		}
	}
	return opererr.New(
		problem.String(),
		"applying this change without confirmation or force could interrupt the committing remote session",
		"run commit confirmed <seconds> to apply with automatic rollback, or run commit now force to override risk warnings (direct ACL/VRF lockouts still require commit confirmed)",
	)
}

// emitVerifyAbort emits EventVerifyAbort directly without raising a report-bus
// commit error. VerifyOnly calls it directly so a clean `commit verify` does
// not raise reportCodeCommitAborted on `ze show errors`.
func (o *TxCoordinator) emitVerifyAbort(reason string) {
	ev := AbortEvent{TransactionID: o.txID, Reason: reason}
	payload, err := json.Marshal(ev)
	if err != nil {
		logger().Error("marshal abort event", "error", err, "code", diagnostic.CodeDoctorInternalDefect)
		return
	}
	if _, err := o.gateway.EmitConfigEvent(EventVerifyAbort, payload); err != nil {
		logger().Error("emit verify-abort event", "error", err, "code", diagnostic.CodeDoctorInternalDefect)
	}
}

const txPhaseOperationPlanning = "operation planning"

// verifyOperationPlan plans, validates, sorts, and verifies ordered operations
// for diffs without applying anything, recording any operation-verify warnings.
func (o *TxCoordinator) verifyOperationPlan(ctx context.Context, diffs map[string][]DiffSection) ([]ConfigOperation, string, error) {
	ops, err := o.operationPlanner(ctx, OperationPlanRequest{TransactionID: o.txID, Diffs: diffs})
	if err != nil {
		return nil, txPhaseOperationPlanning, err
	}
	if err := ValidateOperations(ops); err != nil {
		return nil, txPhaseOperationPlanning, err
	}
	if err := o.checkOperationRootCoverage(ops, diffs); err != nil {
		return nil, txPhaseOperationPlanning, err
	}
	nodes := o.operationNodes(ops, diffs)
	graph, err := BuildOperationGraph(nodes, ConstraintRules())
	if err != nil {
		return nil, "operation ordering", err
	}
	priorities := RoutingPrioritiesFromParticipants(o.participants)
	instancePriorities := InstanceRoutingPrioritiesFromParticipants(o.participants)
	sorted, err := TopologicalSortWithInstancePriorities(graph, priorities, instancePriorities)
	if err != nil {
		return nil, "operation ordering", err
	}
	executor := NewOperationExecutor(o.gateway, o.txID)
	executor.SetVerifyOrigin(o.getVerifyOrigin())
	verifyCtx, verifyCancel := context.WithTimeout(ctx, o.computeVerifyDeadline())
	verifyDeadlineAt, _ := verifyCtx.Deadline()
	executor.SetDeadlineMS(verifyDeadlineAt.UnixMilli())
	verifyErr := executor.Verify(verifyCtx, sorted)
	verifyCancel()
	for _, rw := range executor.Warnings() {
		o.recordWarnings(rw.plugin, []rpc.VerifyWarning{rw.warning})
	}
	if verifyErr != nil {
		return nil, "operation verify", verifyErr
	}
	return sorted, "", nil
}

// VerifyOnly runs Phase 1 section verification and (when an operation planner
// is installed) operation verification without applying or mutating any state.
// It emits EventVerifyAbort directly with reason "verify-only" so staged OPEN
// capabilities are discarded and no reportCodeCommitAborted is raised.
func (o *TxCoordinator) VerifyOnly(ctx context.Context, diffs map[string][]DiffSection) *TxResult {
	o.subscribeAcks()
	defer o.unsubscribeAcks()

	if err := o.runVerify(ctx, diffs); err != nil {
		if canceledByShutdown(ctx) {
			return o.abortForShutdown("verify", err)
		}
		o.emitVerifyAbort(err.Error())
		return &TxResult{
			State:       StateAborted,
			Err:         err,
			Warnings:    o.snapshotWarnings(),
			PluginSteps: o.snapshotPluginSteps(StateAborted),
		}
	}

	if o.operationPlanner != nil {
		_, phase, err := o.verifyOperationPlan(ctx, diffs)
		if err != nil {
			if canceledByShutdown(ctx) {
				return o.abortForShutdown(phase, err)
			}
			o.emitVerifyAbort(err.Error())
			return &TxResult{
				State:       StateAborted,
				Err:         err,
				Warnings:    o.snapshotWarnings(),
				PluginSteps: o.snapshotPluginSteps(StateAborted),
			}
		}
	}

	o.emitVerifyAbort("verify-only")
	return &TxResult{
		State:       StateAborted,
		Warnings:    o.snapshotWarnings(),
		PluginSteps: o.snapshotPluginSteps(StateAborted),
	}
}
