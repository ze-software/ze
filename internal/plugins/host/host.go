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
	"encoding/json"
	"errors"
	"os"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	hostinv "github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// commandShowHost is the command this package answers offline.
	commandShowHost = "show host"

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

// setOfflineDetectorForTest swaps the detector used by RunShow and
// runShowOfflineData and returns a restore function for t.Cleanup.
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

// RunShow implements `show host` as an offline fallback when invoked directly.
// Positional section arguments (`cpu`, `all`, `platform`, etc.) are refused
// with actionable guidance to the pipe form (`show host | <branch>` or
// `show host | recursive`). Returns 0 on success, 1 on error.
//
// It prints through command.PrintLocalAnswerWith, the writer every local route
// prints a LocalAnswer with, so its refusals read as the offline fallback's.
func RunShow(validated command.ValidatedArgs) int {
	return command.PrintLocalAnswerWith(commandShowHost, evaluateOfflineHost(validated), renderJSON)
}

// runShowOfflineData is the structured-data offline fallback registered for
// `show host`. Returning LocalAnswer lets command.ServeOfflineDataWithOptions
// run the full pipe chain (declared branch operations, aliases, generic row
// filters, and rendering formats) identically to the daemon.
func runShowOfflineData(validated command.ValidatedArgs, _ command.DaemonUnanswered) command.LocalAnswer {
	return evaluateOfflineHost(validated)
}

func evaluateOfflineHost(validated command.ValidatedArgs) command.LocalAnswer {
	// CanonicalLine refuses every word typed after `show host`, except on a
	// line that also holds a client flag the command does not declare: it then
	// keeps the tail as typed (command.judgeTail), and this route has no flag
	// refusal of its own, so the word reaches this handler and is refused here.
	if refusal := hostinv.RefuseShowHostPositionalArgs(validated.Tokens()); refusal != nil {
		return command.LocalRefusal(1, command.LocalErrorLine(refusal))
	}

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

// renderJSON writes the inventory as indented JSON to stdout. The path is
// PrintLocalAnswerWith's and is not read: the inventory renders one way.
func renderJSON(_ string, data any) int {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: marshal: ").Err(err).Str("\n").StdErr() //nolint:errcheck // CLI error
		return 1
	}
	if _, err := os.Stdout.Write(append(b, '\n')); err != nil {
		var tb textbuf.Buffer
		tb.Str("error: write: ").Err(err).Str("\n").StdErr() //nolint:errcheck // CLI error
		return 1
	}
	return 0
}
