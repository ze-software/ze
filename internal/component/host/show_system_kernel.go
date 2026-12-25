// Design: docs/architecture/cli/output-and-pipes.md -- structured `show system kernel` evaluator
// Related: kernel_audit.go -- KernelAudit types and detectKernelAuditFromRoot
// Related: show_tree.go -- sibling `show host` tree evaluator and shared JSON branch traversal

package host

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	kernelBranchInstallMode   = "installation-mode"
	kernelBranchRuntime       = "runtime"
	kernelBranchProvenance    = "provenance"
	kernelBranchVerification  = "verification"
	kernelBranchUnavailable   = "unavailable"
	kernelSubBranchMitigation = "mitigations"
	kernelSubBranchPatches    = "patches"
	kernelSubBranchBackports  = "security-backports"
	kernelSubBranchChecks     = "checks"
	kernelSubBranchDiscrep    = "discrepancies"

	showSystemKernelCmdName   = "show system kernel"
	showSystemKernelGetPrefix = "show system kernel | get "
)

// KernelAuditDetector abstracts kernel audit collection so both daemon and
// offline `show system kernel` handlers (and unit tests) can inject a detector
// without disturbing existing SectionDetector mocks.
type KernelAuditDetector interface {
	DetectKernelAudit() (*KernelAudit, error)
}

// ShowSystemKernelView selects which projection of `show system kernel` is
// built when no `| get <path>` narrows the answer to one branch.
type ShowSystemKernelView uint8

const (
	// ShowSystemKernelViewDefault returns the full KernelAudit document.
	ShowSystemKernelViewDefault ShowSystemKernelView = iota
	// ShowSystemKernelViewStatus returns installation mode, provenance status,
	// verification status, checks, discrepancies, and unavailable items.
	ShowSystemKernelViewStatus
	// ShowSystemKernelViewSummary returns a compact scalar summary of running
	// kernel identity, provenance source revision, and verification status.
	ShowSystemKernelViewSummary
	// ShowSystemKernelViewRecursive returns the full KernelAudit document for
	// `| recursive` and `| depth` expansion.
	ShowSystemKernelViewRecursive
)

// ShowSystemKernelRequest captures the parsed pipe intent for
// `show system kernel`.
type ShowSystemKernelRequest struct {
	View     ShowSystemKernelView
	GetPaths []string
}

var kernelAuditBranches = []string{
	kernelBranchInstallMode,
	kernelBranchProvenance,
	kernelBranchRuntime,
	kernelBranchUnavailable,
	kernelBranchVerification,
}

// DefaultKernelAuditDetector returns the default filesystem-backed
// KernelAuditDetector.
func DefaultKernelAuditDetector() KernelAuditDetector {
	return defaultDetector
}

// EvaluateShowSystemKernel evaluates a `show system kernel` request against
// det, returning the structured document, status/summary projection, or
// extracted `| get` branch.
func EvaluateShowSystemKernel(det KernelAuditDetector, req ShowSystemKernelRequest) (any, error) {
	if det == nil {
		det = defaultDetector
	}
	if len(req.GetPaths) > 0 {
		return answerShowSystemKernelGet(det, req.GetPaths)
	}

	audit, err := detectKernelAuditOrError(det)
	if err != nil {
		return nil, err
	}

	switch req.View {
	case ShowSystemKernelViewDefault, ShowSystemKernelViewRecursive:
		return audit, nil
	case ShowSystemKernelViewStatus:
		return buildKernelAuditStatus(audit), nil
	case ShowSystemKernelViewSummary:
		return buildKernelAuditSummary(audit), nil
	default:
		panic("BUG: host.EvaluateShowSystemKernel: unknown ShowSystemKernelView")
	}
}

func detectKernelAuditOrError(det KernelAuditDetector) (*KernelAudit, error) {
	audit, err := det.DetectKernelAudit()
	if err == nil {
		return audit, nil
	}
	if _, isOpErr := errors.AsType[*opererr.Error](err); isOpErr {
		return nil, err
	}
	if errors.Is(err, ErrUnsupported) {
		return nil, opererr.Wrap(
			err,
			"show system kernel is only supported on Linux",
			"kernel audit reads Linux /proc and /sys interfaces that are not available on this platform",
			"show host | platform",
		)
	}
	return nil, opererr.Wrap(
		err,
		"show system kernel could not inspect the running kernel",
		"reading kernel audit metadata failed on this host",
		"show host | kernel",
	)
}

func buildKernelAuditStatus(audit *KernelAudit) map[string]any {
	checks := audit.Verification.Checks
	if checks == nil {
		checks = []KernelCheck{}
	}
	discrepancies := audit.Verification.Discrepancies
	if discrepancies == nil {
		discrepancies = []KernelDiscrepancy{}
	}
	unavailable := audit.Unavailable
	if unavailable == nil {
		unavailable = []KernelUnavailable{}
	}
	return map[string]any{
		kernelBranchInstallMode: audit.InstallationMode,
		kernelFieldRelease:      audit.Runtime.Release,
		kernelFieldArchitecture: audit.Runtime.Architecture,
		kernelFieldMachine:      audit.Runtime.Machine,
		kernelBranchProvenance:  audit.Provenance.Status,
		kernelFieldStatus:       audit.Verification.Status,
		kernelSubBranchChecks:   checks,
		kernelSubBranchDiscrep:  discrepancies,
		kernelBranchUnavailable: unavailable,
	}
}

func buildKernelAuditSummary(audit *KernelAudit) map[string]any {
	out := map[string]any{
		kernelBranchInstallMode: audit.InstallationMode,
		kernelFieldRelease:      audit.Runtime.Release,
		kernelFieldArchitecture: audit.Runtime.Architecture,
		kernelFieldMachine:      audit.Runtime.Machine,
		kernelBranchProvenance:  audit.Provenance.Status,
		kernelFieldStatus:       audit.Verification.Status,
		kernelSubBranchChecks:   len(audit.Verification.Checks),
		kernelSubBranchDiscrep:  len(audit.Verification.Discrepancies),
		kernelBranchUnavailable: len(audit.Unavailable),
	}
	if audit.Runtime.BuildID != "" {
		out[kernelFieldBuildID] = audit.Runtime.BuildID
	}
	if audit.Provenance.UpstreamVersion != "" {
		out["upstream-version"] = audit.Provenance.UpstreamVersion
	}
	if audit.Provenance.SourceRevision != "" {
		out["source-revision"] = audit.Provenance.SourceRevision
	}
	return out
}

func answerShowSystemKernelGet(det KernelAuditDetector, paths []string) (any, error) {
	segments, err := splitGetSegmentsForCommand(
		paths,
		showSystemKernelCmdName,
		kernelAuditBranchList(),
		showSystemKernelGetPrefix+kernelBranchRuntime,
	)
	if err != nil {
		return nil, err
	}
	root := strings.ToLower(segments[0])
	if !isKernelAuditRootBranch(root) {
		return nil, unknownKernelBranchError(root)
	}

	audit, err := detectKernelAuditOrError(det)
	if err != nil {
		return nil, err
	}

	return extractKernelAuditPath(audit, root, segments[1:])
}

func isKernelAuditRootBranch(branch string) bool {
	return slices.Contains(kernelAuditBranches, branch)
}

func kernelAuditBranchList() string {
	return textbuf.Join(kernelAuditBranches, ", ")
}

func unknownKernelBranchError(branch string) *opererr.Error {
	echoed := branch
	if len(echoed) > maxNameInError {
		echoed = echoed[:maxNameInError] + "...(truncated)"
	}
	var problem textbuf.Buffer
	problem.Str("get could not find branch ").Quoted(echoed)
	return opererr.New(
		problem.String(),
		"available show system kernel branches: "+kernelAuditBranchList(),
		showSystemKernelGetPrefix+kernelBranchRuntime,
	)
}

func extractKernelAuditPath(audit *KernelAudit, root string, rest []string) (any, error) {
	if len(rest) == 0 {
		return kernelAuditRootValue(audit, root), nil
	}
	if len(rest) == 1 {
		if wrapped, handled := kernelAuditDirectRowList(audit, root, strings.ToLower(rest[0])); handled {
			return wrapped, nil
		}
	}

	var branchVal any
	switch root {
	case kernelBranchInstallMode:
		branchVal = audit.InstallationMode
	case kernelBranchRuntime:
		branchVal = audit.Runtime
	case kernelBranchProvenance:
		branchVal = audit.Provenance
	case kernelBranchVerification:
		branchVal = audit.Verification
	case kernelBranchUnavailable:
		branchVal = audit.Unavailable
	default:
		return nil, unknownKernelBranchError(root)
	}

	return traverseJSONBranch(showSystemKernelGetPrefix, root, branchVal, rest)
}

func kernelAuditRootValue(audit *KernelAudit, root string) any {
	switch root {
	case kernelBranchInstallMode:
		return map[string]any{kernelBranchInstallMode: audit.InstallationMode}
	case kernelBranchRuntime:
		return audit.Runtime
	case kernelBranchProvenance:
		return audit.Provenance
	case kernelBranchVerification:
		return audit.Verification
	case kernelBranchUnavailable:
		items := audit.Unavailable
		if items == nil {
			items = []KernelUnavailable{}
		}
		return map[string]any{kernelBranchUnavailable: items}
	default:
		panic("BUG: host.kernelAuditRootValue: validated root branch missing case")
	}
}

func kernelAuditDirectRowList(audit *KernelAudit, root, sub string) (any, bool) {
	switch root {
	case kernelBranchRuntime:
		if sub == kernelSubBranchMitigation {
			items := audit.Runtime.Mitigations
			if items == nil {
				items = []KernelMitigation{}
			}
			return map[string]any{kernelSubBranchMitigation: items}, true
		}
	case kernelBranchProvenance:
		switch sub {
		case kernelSubBranchPatches:
			items := audit.Provenance.Patches
			if items == nil {
				items = []KernelPatch{}
			}
			return map[string]any{kernelSubBranchPatches: items}, true
		case kernelSubBranchBackports:
			items := audit.Provenance.SecurityBackports
			if items == nil {
				items = []KernelSecurityBackport{}
			}
			return map[string]any{kernelSubBranchBackports: items}, true
		}
	case kernelBranchVerification:
		switch sub {
		case kernelSubBranchChecks:
			items := audit.Verification.Checks
			if items == nil {
				items = []KernelCheck{}
			}
			return map[string]any{kernelSubBranchChecks: items}, true
		case kernelSubBranchDiscrep:
			items := audit.Verification.Discrepancies
			if items == nil {
				items = []KernelDiscrepancy{}
			}
			return map[string]any{kernelSubBranchDiscrep: items}, true
		}
	}
	return nil, false
}
