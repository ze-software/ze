// Design: docs/architecture/host/inventory.md -- `show system kernel` metadata and RPC handler
// Detail: docs/architecture/cli/output-and-pipes.md -- structured kernel audit tree, pipe views, and branch aliases
// Related: register.go -- wires registerShowSystemKernel into package init
// Related: show_host.go -- sibling host subject using the same ShapeDoc and pipe pattern
// Related: kernel_audit_doctor.go -- pre-config doctor check backed by the same kernel audit detector
// Related: internal/plugins/host/kernel_audit.go -- offline fallback sharing the same command path

package cmd

import (
	"encoding/json"
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowSystemKernel  = "show system kernel"
	wireShowSystemKernel = "ze-host:show-system-kernel"

	kernelFieldInstallationMode = "installation-mode"
	kernelFieldRuntime          = "runtime"
	kernelFieldProvenance       = "provenance"
	kernelFieldVerification     = "verification"
	kernelFieldUnavailable      = "unavailable"
	kernelFieldStatus           = "status"
	kernelFieldArchitecture     = "architecture"
	kernelFieldBuildID          = "build-id"
	kernelFieldBuildDate        = "build-date"
	kernelFieldCompiler         = "compiler"
	kernelFieldConfigSHA256     = "config-sha256"
	kernelFieldDetail           = "detail"
	kernelFieldExpected         = "expected"
	kernelFieldName             = "name"
	kernelFieldPatches          = "patches"
	kernelFieldReason           = "reason"
	kernelFieldRelease          = "release"
	kernelFieldSecurityBackport = "security-backports"
	kernelFieldDiscrepancies    = "discrepancies"
)

var (
	kernelAuditDetectorMu sync.RWMutex
	kernelAuditDetector   host.KernelAuditDetector = host.DefaultKernelAuditDetector()
)

func activeKernelAuditDetector() host.KernelAuditDetector {
	kernelAuditDetectorMu.RLock()
	det := kernelAuditDetector
	kernelAuditDetectorMu.RUnlock()
	return det
}

// setKernelAuditDetectorForTest swaps the detector used by
// handleShowSystemKernel and returns a restore function for t.Cleanup.
func setKernelAuditDetectorForTest(det host.KernelAuditDetector) func() {
	kernelAuditDetectorMu.Lock()
	prev := kernelAuditDetector
	kernelAuditDetector = det
	kernelAuditDetectorMu.Unlock()
	return func() {
		kernelAuditDetectorMu.Lock()
		kernelAuditDetector = prev
		kernelAuditDetectorMu.Unlock()
	}
}

func registerShowSystemKernel() {
	command.RegisterChildBoundary(cmdShowSystemKernel)
	// `show system kernel` has no `| limit` key, so it declares no default
	// selector, and the dispatcher refuses any word left after it on every route.
	command.RegisterShape([]string{cmdShowSystemKernel}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowSystemKernel},
		// Top-level KernelAudit document.
		command.ColumnOrder{
			kernelFieldInstallationMode, kernelFieldRuntime, kernelFieldProvenance,
			kernelFieldVerification, kernelFieldUnavailable,
		},
		// Compact `| status` and `| summary` projections.
		command.ColumnOrder{
			kernelFieldInstallationMode, kernelFieldRelease, kernelFieldArchitecture,
			"machine", kernelFieldProvenance, kernelFieldBuildID,
			"upstream-version", "source-revision",
			kernelFieldStatus, "checks", kernelFieldDiscrepancies, kernelFieldUnavailable,
		},
		// `runtime` branch (KernelRuntime).
		command.ColumnOrder{
			kernelFieldRelease, kernelFieldArchitecture, "machine",
			kernelFieldBuildID, kernelFieldBuildDate, kernelFieldCompiler, kernelFieldConfigSHA256,
			"tainted", "microcode-revision", "command-line", "command-line-redacted",
			"version", "security-flags", "mitigations",
		},
		// `provenance` branch (KernelProvenance).
		command.ColumnOrder{
			kernelFieldStatus, "manifest-path", kernelFieldReason, "schema-version",
			"kernel-release", kernelFieldArchitecture, "upstream-version", "source-revision",
			kernelFieldBuildID, kernelFieldBuildDate, kernelFieldCompiler, kernelFieldConfigSHA256,
			"vmlinuz-sha256", "source-url", "source-sha256", "builder", "profile",
			kernelFieldPatches, kernelFieldSecurityBackport,
		},
		// `runtime.mitigations` row (KernelMitigation).
		command.ColumnOrder{kernelFieldName, kernelFieldStatus, kernelFieldDetail},
		// `provenance.patches` row (KernelPatch).
		command.ColumnOrder{kernelFieldName, "sha256", "subject", kernelFieldSecurityBackport},
		// `provenance.security-backports` row (KernelSecurityBackport).
		command.ColumnOrder{"id", "patch", "upstream-commit", "description"},
		// `verification` branch (KernelVerification).
		command.ColumnOrder{kernelFieldStatus, "checks", kernelFieldDiscrepancies},
		// `verification.checks` row (KernelCheck).
		command.ColumnOrder{kernelFieldName, kernelFieldStatus, kernelFieldRuntime, kernelFieldExpected, kernelFieldDetail},
		// `verification.discrepancies` row (KernelDiscrepancy).
		command.ColumnOrder{"field", kernelFieldRuntime, kernelFieldExpected, kernelFieldDetail},
		// `unavailable` row (KernelUnavailable).
		command.ColumnOrder{"item", kernelFieldReason},
	)
	command.RegisterAddressFields([]string{cmdShowSystemKernel})
	command.RegisterPipeFilters([]string{cmdShowSystemKernel},
		command.PipeFilter{
			Name:        hostPipeStatus,
			Description: "Show kernel installation mode, provenance, and verification status",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        hostPipeSummary,
			Description: "Show compact running kernel and provenance summary",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        hostPipeGet,
			Description: "Extract a single kernel audit branch or nested field",
			Argument:    command.ArgText,
		},
		command.PipeFilter{
			Name:        hostPipeDepth,
			Description: "Expand kernel audit branches up to depth N",
			Argument:    command.ArgCount,
		},
		command.PipeFilter{
			Name:        hostPipeRecursive,
			Description: "Expand every nested kernel audit branch",
			Argument:    command.ArgNone,
		},
	)
	command.RegisterAliases([]string{cmdShowSystemKernel},
		command.Alias{
			Name:        kernelFieldRuntime,
			Description: "Show live running kernel metadata and mitigations",
			Expansion:   "get runtime",
		},
		command.Alias{
			Name:        kernelFieldProvenance,
			Description: "Show appliance kernel build provenance manifest",
			Expansion:   "get provenance",
		},
		command.Alias{
			Name:        "mitigations",
			Description: "Show CPU vulnerability mitigations reported by sysfs",
			Expansion:   "get runtime.mitigations",
		},
		command.Alias{
			Name:        kernelFieldPatches,
			Description: "Show ordered kernel patches from build provenance",
			Expansion:   "get provenance.patches",
		},
		command.Alias{
			Name:        kernelFieldVerification,
			Description: "Show running-versus-installed kernel verification checks",
			Expansion:   "get verification",
		},
	)
	command.RegisterExamples([]string{cmdShowSystemKernel},
		command.CommandExample{
			Command: cmdShowSystemKernel,
			Summary: "Show running kernel metadata, mitigations, provenance, and verification",
		},
		command.CommandExample{
			Command: cmdShowSystemKernel + " | status",
			Summary: "Show kernel installation mode, provenance, and verification status",
		},
		command.CommandExample{
			Command: cmdShowSystemKernel + " | mitigations",
			Summary: "Show CPU vulnerability mitigations reported by sysfs",
		},
		command.CommandExample{
			Command: cmdShowSystemKernel + " | provenance",
			Summary: "Show appliance kernel build provenance manifest",
		},
		command.CommandExample{
			Command: cmdShowSystemKernel + " | json",
			Summary: "Show the full kernel audit document as JSON",
		},
	)

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: wireShowSystemKernel,
			Handler:    handleShowSystemKernel,
		},
	)
}

func handleShowSystemKernel(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// The handler reads the pipe operations alone. The line reader rewrites a
	// lone registered view word into its pipe stage and refuses any other word
	// before this handler runs.
	req, conflict := parseShowSystemKernelPipeRequest(validated.PipeOperations())
	if conflict != nil {
		return plugin.OperatorErrorResponse(conflict), conflict
	}

	data, err := host.EvaluateShowSystemKernel(activeKernelAuditDetector(), req)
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

func parseShowSystemKernelPipeRequest(ops []command.PipeOperation) (host.ShowSystemKernelRequest, *opererr.Error) {
	hasStatus := command.HasPipeOperation(ops, hostPipeStatus)
	hasSummary := command.HasPipeOperation(ops, hostPipeSummary)
	getPaths := command.PipeGetPaths(ops)

	if conflict := checkKernelViewConflicts(hasStatus, hasSummary, getPaths); conflict != nil {
		return host.ShowSystemKernelRequest{}, conflict
	}
	if len(getPaths) > 0 {
		return host.ShowSystemKernelRequest{GetPaths: getPaths}, nil
	}
	return host.ShowSystemKernelRequest{View: resolveKernelAuditView(ops, hasStatus, hasSummary)}, nil
}

func checkKernelViewConflicts(hasStatus, hasSummary bool, getPaths []string) *opererr.Error {
	if hasStatus {
		if hasSummary {
			return command.TwoViewsFault(cmdShowSystemKernel, hostPipeStatus, hostPipeSummary)
		}
	}
	if len(getPaths) == 0 {
		return nil
	}
	fix := cmdShowSystemKernel + " | " + hostPipeGet + " " + getPaths[0]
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

func resolveKernelAuditView(ops []command.PipeOperation, hasStatus, hasSummary bool) host.ShowSystemKernelView {
	depth, recursive := command.PipeDepth(ops)
	switch {
	case hasStatus:
		return host.ShowSystemKernelViewStatus
	case hasSummary:
		return host.ShowSystemKernelViewSummary
	case recursive:
		return host.ShowSystemKernelViewRecursive
	case depth >= 2:
		return host.ShowSystemKernelViewRecursive
	default:
		return host.ShowSystemKernelViewDefault
	}
}
