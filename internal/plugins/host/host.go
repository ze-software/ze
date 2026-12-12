// Design: docs/architecture/host/inventory.md -- offline `show host` fallback
// Related: internal/component/host/show_tree.go -- shared lazy hardware tree
// Related: internal/plugins/host-cmd/cmd/show_host.go -- online `show host` RPC

// Package host is the offline fallback for `show host`. It reads the hardware
// inventory directly from sysfs/procfs (no daemon required) using the same
// lazy structured hardware tree and pipe semantics (`| cpu`, `| nics`,
// `| memory`, `| storage`, `| thermal`, `| dmi`, `| kernel`, `| platform`,
// `| get <branch>`, `| status`, `| summary`, `| depth <n>`, `| recursive`)
// as the daemon `show host` RPC.
package host

import (
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	hostinv "github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	offlinePipeStatus  = "status"
	offlinePipeSummary = "summary"
)

var (
	offlineDetectorMu sync.RWMutex
	offlineDetector   hostinv.SectionDetector = hostinv.DefaultSectionDetector()
)

func activeOfflineDetector() hostinv.SectionDetector {
	offlineDetectorMu.RLock()
	det := offlineDetector
	offlineDetectorMu.RUnlock()
	return det
}

// setOfflineDetectorForTest swaps the detector used by runShowOfflineData and
// returns a restore function for t.Cleanup.
func setOfflineDetectorForTest(det hostinv.SectionDetector) func() {
	offlineDetectorMu.Lock()
	prev := offlineDetector
	offlineDetector = det
	offlineDetectorMu.Unlock()
	return func() {
		offlineDetectorMu.Lock()
		offlineDetector = prev
		offlineDetectorMu.Unlock()
	}
}

// runShowOfflineData is the structured-data offline fallback registered for
// `show host`. Returning LocalAnswer lets command.ServeOfflineDataWithOptions
// run the full pipe chain (declared branch operations, aliases, generic row
// filters, and rendering formats) identically to the daemon.
func runShowOfflineData(validated command.ValidatedArgs, _ command.DaemonUnanswered) command.LocalAnswer {
	return evaluateOfflineHost(validated)
}

// evaluateOfflineHost answers `show host` from the pipe operations alone. No
// word typed after the command reaches it: the line reader (CanonicalLine)
// runs a word that names a view as its pipe form and refuses any other word,
// the declared retired spellings `all` and `nic` included, and the offline
// route (command.ServeOfflineDataWithOptions) refuses a flag the command does
// not declare before it calls this fallback.
func evaluateOfflineHost(validated command.ValidatedArgs) command.LocalAnswer {
	req, conflict := parseOfflineShowRequest(validated.PipeOperations())
	if conflict != nil {
		return command.LocalRefusal(1, command.LocalErrorLine(conflict))
	}

	data, err := hostinv.EvaluateShowHost(activeOfflineDetector(), req)
	if err != nil {
		// EvaluateShowHost answers every failure as an operator error, the
		// detector's own included, so the refusal is forwarded as worded.
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		if !isRefusal {
			panic("BUG: host.EvaluateShowHost answered an error that is not an operator error: " + err.Error())
		}
		return command.LocalRefusal(1, command.LocalErrorLine(refusal))
	}
	return command.LocalAnswer{Payload: data, Code: 0}
}

func parseOfflineShowRequest(ops []command.PipeOperation) (hostinv.ShowRequest, *opererr.Error) {
	hasStatus := command.HasPipeOperation(ops, offlinePipeStatus)
	hasSummary := command.HasPipeOperation(ops, offlinePipeSummary)
	getPaths := command.PipeGetPaths(ops)
	depth, recursive := command.PipeDepth(ops)

	if hasStatus && hasSummary {
		return hostinv.ShowRequest{}, opererr.New(
			"conflicting show host views: status and summary",
			"status and summary build different documents and cannot be combined in one pipe chain",
			"show host | status",
		)
	}
	if len(getPaths) > 0 {
		if hasStatus {
			return hostinv.ShowRequest{}, opererr.New(
				"conflicting show host views: get and status",
				"branch extraction and status cannot be combined in one pipe chain",
				"show host | get "+getPaths[0],
			)
		}
		if hasSummary {
			return hostinv.ShowRequest{}, opererr.New(
				"conflicting show host views: get and summary",
				"branch extraction and summary cannot be combined in one pipe chain",
				"show host | get "+getPaths[0],
			)
		}
		return hostinv.ShowRequest{GetPaths: getPaths}, nil
	}

	switch {
	case hasStatus:
		return hostinv.ShowRequest{View: hostinv.ShowViewStatus}, nil
	case hasSummary:
		return hostinv.ShowRequest{View: hostinv.ShowViewSummary}, nil
	case recursive || depth >= 2:
		return hostinv.ShowRequest{View: hostinv.ShowViewRecursive}, nil
	default:
		return hostinv.ShowRequest{View: hostinv.ShowViewOverview}, nil
	}
}
