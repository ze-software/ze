// Design: docs/architecture/host/inventory.md -- offline `show system kernel` fallback
// Related: register.go -- registers the offline data fallback for `show system kernel`
// Related: host.go -- sibling offline `show host` fallback using the same pipe semantics
// Related: internal/plugins/host-cmd/cmd/show_system_kernel.go -- online `show system kernel` RPC

package host

import (
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	hostinv "github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdOfflineShowSystemKernel = "show system kernel"
	offlinePipeGet             = "get"
)

var (
	offlineKernelAuditDetectorMu sync.RWMutex
	offlineKernelAuditDetector   hostinv.KernelAuditDetector = hostinv.DefaultKernelAuditDetector()
)

func activeOfflineKernelAuditDetector() hostinv.KernelAuditDetector {
	offlineKernelAuditDetectorMu.RLock()
	det := offlineKernelAuditDetector
	offlineKernelAuditDetectorMu.RUnlock()
	return det
}

// setOfflineKernelAuditDetectorForTest swaps the detector used by
// runShowSystemKernelOffline and returns a restore function for t.Cleanup.
func setOfflineKernelAuditDetectorForTest(det hostinv.KernelAuditDetector) func() {
	offlineKernelAuditDetectorMu.Lock()
	prev := offlineKernelAuditDetector
	offlineKernelAuditDetector = det
	offlineKernelAuditDetectorMu.Unlock()
	return func() {
		offlineKernelAuditDetectorMu.Lock()
		offlineKernelAuditDetector = prev
		offlineKernelAuditDetectorMu.Unlock()
	}
}

// runShowSystemKernelOffline is the structured-data offline fallback
// registered for `show system kernel`. Returning LocalAnswer lets
// command.ServeOfflineDataWithOptions run the full pipe chain (declared views,
// branch aliases, generic row filters, and rendering formats) identically to
// the daemon RPC.
func runShowSystemKernelOffline(validated command.ValidatedArgs, _ command.DaemonUnanswered) command.LocalAnswer {
	req, conflict := parseOfflineKernelAuditRequest(validated.PipeOperations())
	if conflict != nil {
		return command.LocalRefusal(1, conflict)
	}

	data, err := hostinv.EvaluateShowSystemKernel(activeOfflineKernelAuditDetector(), req)
	if err != nil {
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		if !isRefusal {
			panic("BUG: host.EvaluateShowSystemKernel answered an error that is not an operator error: " + err.Error())
		}
		return command.LocalRefusal(1, refusal)
	}
	return command.LocalAnswer{Payload: data, Code: 0}
}

func parseOfflineKernelAuditRequest(ops []command.PipeOperation) (hostinv.ShowSystemKernelRequest, *opererr.Error) {
	hasStatus := command.HasPipeOperation(ops, offlinePipeStatus)
	hasSummary := command.HasPipeOperation(ops, offlinePipeSummary)
	getPaths := command.PipeGetPaths(ops)

	if conflict := checkOfflineKernelViewConflicts(hasStatus, hasSummary, getPaths); conflict != nil {
		return hostinv.ShowSystemKernelRequest{}, conflict
	}
	if len(getPaths) > 0 {
		return hostinv.ShowSystemKernelRequest{GetPaths: getPaths}, nil
	}
	return hostinv.ShowSystemKernelRequest{View: resolveOfflineKernelAuditView(ops, hasStatus, hasSummary)}, nil
}

func checkOfflineKernelViewConflicts(hasStatus, hasSummary bool, getPaths []string) *opererr.Error {
	if hasStatus {
		if hasSummary {
			return command.TwoViewsFault(cmdOfflineShowSystemKernel, offlinePipeStatus, offlinePipeSummary)
		}
	}
	if len(getPaths) == 0 {
		return nil
	}
	fix := cmdOfflineShowSystemKernel + " | " + offlinePipeGet + " " + getPaths[0]
	if hasStatus {
		return opererr.New(
			"conflicting show system kernel views: get and status",
			"branch extraction and status cannot be combined in one pipe chain",
			fix,
		)
	}
	if hasSummary {
		return opererr.New(
			"conflicting show system kernel views: get and summary",
			"branch extraction and summary cannot be combined in one pipe chain",
			fix,
		)
	}
	return nil
}

func resolveOfflineKernelAuditView(ops []command.PipeOperation, hasStatus, hasSummary bool) hostinv.ShowSystemKernelView {
	depth, recursive := command.PipeDepth(ops)
	switch {
	case hasStatus:
		return hostinv.ShowSystemKernelViewStatus
	case hasSummary:
		return hostinv.ShowSystemKernelViewSummary
	case recursive:
		return hostinv.ShowSystemKernelViewRecursive
	case depth >= 2:
		return hostinv.ShowSystemKernelViewRecursive
	default:
		return hostinv.ShowSystemKernelViewDefault
	}
}
