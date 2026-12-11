// Design: docs/architecture/cli/output-and-pipes.md -- lazy structured `show host` command
// Related: internal/component/host/show_tree.go -- shared lazy tree evaluator
// Related: internal/plugins/host/host.go -- offline fallback sharing the same tree

package cmd

import (
	"encoding/json"
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowHost = "show host"

	hostPipeStatus    = "status"
	hostPipeSummary   = "summary"
	hostPipeGet       = "get"
	hostPipeDepth     = "depth"
	hostPipeRecursive = "recursive"

	// The retired `show host` words that name no view of it. The section
	// words (`cpu`, `nics`, ...) are views, which the dispatcher runs.
	hostRetiredAll    = "all"
	hostRetiredAllWhy = "bare show host returns the hardware overview directly, and | recursive expands every section"
	hostRetiredAllFix = cmdShowHost + " | " + hostPipeRecursive
	hostRetiredNIC    = "nic"
	hostRetiredNICWhy = "hardware sections are selected after a pipe on show host, using the plural branch name nics"
	hostRetiredNICFix = cmdShowHost + " | nics"
)

var (
	showHostDetectorMu sync.RWMutex
	showHostDetector   host.SectionDetector = host.DefaultSectionDetector()
)

func activeShowHostDetector() host.SectionDetector {
	showHostDetectorMu.RLock()
	det := showHostDetector
	showHostDetectorMu.RUnlock()
	return det
}

// setShowHostDetectorForTest swaps the detector used by handleShowHost and
// returns a restore function for t.Cleanup.
func setShowHostDetectorForTest(det host.SectionDetector) func() {
	showHostDetectorMu.Lock()
	prev := showHostDetector
	showHostDetector = det
	showHostDetectorMu.Unlock()
	return func() {
		showHostDetectorMu.Lock()
		showHostDetector = prev
		showHostDetectorMu.Unlock()
	}
}

func registerShowHost() {
	command.RegisterChildBoundary(cmdShowHost, nil)
	command.RegisterShape([]string{cmdShowHost}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowHost},
		command.ColumnOrder{"host", "platform", "kernel", "cpu", "memory"},
	)
	command.RegisterAddressFields([]string{cmdShowHost})
	command.RegisterPipeFilters([]string{cmdShowHost},
		command.PipeFilter{
			Name:        hostPipeStatus,
			Description: "Show host health, platform, and memory status",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        hostPipeSummary,
			Description: "Show compact host overview",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        hostPipeGet,
			Description: "Extract a single hardware section or nested field lazily",
			Argument:    command.ArgText,
		},
		command.PipeFilter{
			Name:        hostPipeDepth,
			Description: "Expand hardware inventory sections up to depth N",
			Argument:    command.ArgCount,
		},
		command.PipeFilter{
			Name:        hostPipeRecursive,
			Description: "Collect and expand every hardware inventory section",
			Argument:    command.ArgNone,
		},
	)
	command.RegisterAliases([]string{cmdShowHost},
		command.Alias{
			Name:        "cpu",
			Description: "Show CPU topology, frequencies, and flags",
			Expansion:   "get cpu",
		},
		command.Alias{
			Name:        "nics",
			Description: "Show physical NICs, drivers, and link speed",
			Expansion:   "get nics",
		},
		command.Alias{
			Name:        "memory",
			Description: "Show installed memory, hugepages, and ECC health",
			Expansion:   "get memory",
		},
		command.Alias{
			Name:        "storage",
			Description: "Show block devices, transport, and SMART status",
			Expansion:   "get storage",
		},
		command.Alias{
			Name:        "thermal",
			Description: "Show temperature sensors and throttle counters",
			Expansion:   "get thermal",
		},
		command.Alias{
			Name:        "dmi",
			Description: "Show SMBIOS/DMI system, board, and BIOS identity",
			Expansion:   "get dmi",
		},
		command.Alias{
			Name:        "kernel",
			Description: "Show running kernel release, cmdline, and flags",
			Expansion:   "get kernel",
		},
		command.Alias{
			Name:        "platform",
			Description: "Show runtime platform type and capabilities",
			Expansion:   "get platform",
		},
	)
	// `show host` has no `| limit` key, so it declares no default selector.
	// Its retired spellings are answered by the dispatcher on every route,
	// and any other word left after it is refused there too.
	command.RegisterRetiredSpellings([]string{cmdShowHost},
		command.RetiredSpelling{Pattern: hostRetiredAll, Why: hostRetiredAllWhy, Replacement: hostRetiredAllFix},
		command.RetiredSpelling{Pattern: hostRetiredNIC, Why: hostRetiredNICWhy, Replacement: hostRetiredNICFix},
	)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-host:show-all",
			Handler:    handleShowHost,
		},
	)
}

func handleShowHost(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// The line reader refuses every word typed after `show host` (its retired
	// spellings and the leftover-word refusal), except beside a client flag
	// the command does not declare: it then keeps the tail as typed
	// (command.judgeTail). Dispatch refuses that flag before this handler,
	// but the RPC wrapper route (Server.wrapHandler, command.ValidateModelArgs)
	// has no flag refusal, so a word can still arrive here and is refused.
	// The refusal is the operator's mistake, never an unknown command.
	if refusal := host.RefuseShowHostPositionalArgs(validated.Tokens()); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	req, conflict := parseShowHostPipeRequest(validated.PipeOperations())
	if conflict != nil {
		return plugin.OperatorErrorResponse(conflict), conflict
	}

	data, err := host.EvaluateShowHost(activeShowHostDetector(), req)
	if err != nil {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(opErr), opErr
		}
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error propagated via Response
	}

	encoded, jsonErr := json.Marshal(data)
	if jsonErr != nil {
		return nil, jsonErr
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(encoded)}, nil
}

func parseShowHostPipeRequest(ops []command.PipeOperation) (host.ShowRequest, *opererr.Error) {
	hasStatus := command.HasPipeOperation(ops, hostPipeStatus)
	hasSummary := command.HasPipeOperation(ops, hostPipeSummary)
	getPaths := command.PipeGetPaths(ops)
	depth, recursive := command.PipeDepth(ops)

	if hasStatus && hasSummary {
		return host.ShowRequest{}, opererr.New(
			"conflicting show host views: status and summary",
			"status and summary build different documents and cannot be combined in one pipe chain",
			"show host | status",
		)
	}
	if len(getPaths) > 0 {
		if hasStatus {
			return host.ShowRequest{}, opererr.New(
				"conflicting show host views: get and status",
				"branch extraction and status cannot be combined in one pipe chain",
				"show host | get "+getPaths[0],
			)
		}
		if hasSummary {
			return host.ShowRequest{}, opererr.New(
				"conflicting show host views: get and summary",
				"branch extraction and summary cannot be combined in one pipe chain",
				"show host | get "+getPaths[0],
			)
		}
		return host.ShowRequest{GetPaths: getPaths}, nil
	}

	switch {
	case hasStatus:
		return host.ShowRequest{View: host.ShowViewStatus}, nil
	case hasSummary:
		return host.ShowRequest{View: host.ShowViewSummary}, nil
	case recursive || depth >= 2:
		return host.ShowRequest{View: host.ShowViewRecursive}, nil
	default:
		return host.ShowRequest{View: host.ShowViewOverview}, nil
	}
}
