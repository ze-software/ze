// Design: docs/architecture/cli/output-and-pipes.md -- lazy structured `show host` tree
// Related: inventory.go -- hardware section types and Detector

package host

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	branchHost     = "host"
	branchPlatform = sectionPlatform
	branchKernel   = sectionKernel
	branchCPU      = sectionCPU
	branchMemory   = sectionMemory
	branchNICs     = "nics"
	branchStorage  = sectionStorage
	branchThermal  = sectionThermal
	branchDMI      = sectionDMI

	showHostCmdPrefix = "show host | "
	maxShowGetDepth   = 32
)

// SectionDetector abstracts per-section hardware detection so both daemon and
// offline `show host` handlers can collect only the sections requested by the
// operator's pipe chain, and unit tests can verify lazy collection.
type SectionDetector interface {
	DetectHost() (*HostInfo, error)
	DetectPlatform() (*PlatformInfo, error)
	DetectKernel() (*KernelInfo, error)
	DetectCPU() (*CPUInfo, error)
	DetectMemory() (*MemoryInfo, error)
	DetectNICs() ([]NICInfo, error)
	DetectStorage() (*StorageInfo, error)
	DetectThermal() (*ThermalInfo, error)
	DetectDMI() (*DMIInfo, error)
}

// ShowView selects which view of the `show host` hardware tree is built when
// no `| get <branch>` or branch alias narrows the answer to one branch.
type ShowView uint8

const (
	// ShowViewOverview builds the default depth-limited hardware overview
	// (host, platform, kernel, cpu, memory) and skips heavy probes (nics,
	// storage, thermal, dmi).
	ShowViewOverview ShowView = iota
	// ShowViewStatus builds a flat health and platform status document from the
	// fast overview sections.
	ShowViewStatus
	// ShowViewSummary builds a compact summary document from the fast overview
	// sections.
	ShowViewSummary
	// ShowViewRecursive collects every hardware section (full inventory).
	ShowViewRecursive
)

// ShowRequest captures the parsed pipe intent for `show host`.
type ShowRequest struct {
	View     ShowView
	GetPaths []string
}

// treeBranches is the canonical sorted list of top-level hardware tree
// branches reachable via `show host | get <branch>` or short branch aliases.
var treeBranches = []string{
	branchCPU,
	branchDMI,
	branchHost,
	branchKernel,
	branchMemory,
	branchNICs,
	branchPlatform,
	branchStorage,
	branchThermal,
}

// maxNameInError bounds the length of an operator-typed word echoed in a
// show host refusal. Without a cap, a 1 MiB argv or a misbehaving caller would
// produce a 1 MiB error string that lands in logs and responses. 256 bytes is
// enough to surface the typo an operator actually typed while keeping the
// error string small.
const maxNameInError = 256

// treeBranchList returns the sorted `show host` tree branch names joined with ", ".
func treeBranchList() string {
	return textbuf.Join(treeBranches, ", ")
}

// TreeBranchNamesForTest returns a copy of the sorted `show host` tree branch
// names. It exists for the host plugin and host-cmd tests, which live in other
// packages and so cannot reach treeBranches through an export_test.go file.
// The copy keeps a caller from reordering the canonical list.
func TreeBranchNamesForTest() []string {
	return slices.Clone(treeBranches)
}

// RefuseShowHostPositionalArgs returns an actionable operator error when any
// positional tokens follow `show host`, translating retired subcommand paths
// onto their pipe replacements. Returns nil when args is empty.
func RefuseShowHostPositionalArgs(args []string) *opererr.Error {
	if len(args) == 0 {
		return nil
	}
	first := strings.ToLower(strings.TrimSpace(args[0]))
	if first == "" {
		return opererr.New(
			"show host takes no positional arguments",
			"select a hardware branch after a pipe (valid: "+treeBranchList()+")",
			"show host",
		)
	}
	switch first {
	case sectionAll:
		return opererr.New(
			"show host all was retired",
			"bare show host returns the hardware overview directly, and | recursive expands every section",
			"show host | recursive",
		)
	case sectionNIC:
		return opererr.New(
			"show host nic was retired",
			"hardware sections are selected after a pipe on show host, using the plural branch name nics",
			showHostCmdPrefix+branchNICs,
		)
	case branchCPU, branchNICs, branchDMI, branchMemory, branchThermal, branchStorage, branchKernel, branchPlatform:
		return opererr.New(
			"show host "+first+" was retired",
			"hardware sections are selected after a pipe on show host rather than as subcommands",
			showHostCmdPrefix+first,
		)
	default:
		echoed := first
		if len(echoed) > maxNameInError {
			echoed = echoed[:maxNameInError] + "...(truncated)"
		}
		var problem textbuf.Buffer
		problem.Str("unknown section ").Quoted(echoed).Str(" on show host")
		return opererr.New(
			problem.String(),
			"show host takes no positional section arguments; select a branch after a pipe (valid: "+treeBranchList()+", status, summary, recursive)",
			showHostCmdPrefix+branchCPU,
		)
	}
}

// EvaluateShowHost evaluates a `show host` request lazily against det.
// When req.GetPaths is non-empty, only the single requested root branch is
// detected; on overview/status/summary views, only the fast overview sections
// (host, platform, kernel, cpu, memory) are detected; on recursive views, all
// nine sections are detected.
func EvaluateShowHost(det SectionDetector, req ShowRequest) (any, error) {
	if det == nil {
		det = defaultDetector
	}
	if len(req.GetPaths) > 0 {
		return answerShowHostGet(det, req.GetPaths)
	}
	switch req.View {
	case ShowViewOverview:
		return collectOverviewInventory(det), nil
	case ShowViewRecursive:
		return collectFullInventory(det), nil
	case ShowViewStatus:
		return buildHostStatus(collectOverviewInventory(det)), nil
	case ShowViewSummary:
		return buildHostSummary(collectOverviewInventory(det)), nil
	default:
		panic("BUG: host.EvaluateShowHost: unknown ShowView")
	}
}

func collectOverviewInventory(det SectionDetector) *Inventory {
	inv := &Inventory{}
	if h, err := det.DetectHost(); err == nil {
		inv.Host = h
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchHost, Err: err.Error()})
	}
	if p, err := det.DetectPlatform(); err == nil {
		inv.Platform = p
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchPlatform, Err: err.Error()})
	}
	if k, err := det.DetectKernel(); err == nil {
		inv.Kernel = k
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchKernel, Err: err.Error()})
	}
	if c, err := det.DetectCPU(); err == nil {
		inv.CPU = c
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchCPU, Err: err.Error()})
	}
	if m, err := det.DetectMemory(); err == nil {
		inv.Memory = m
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchMemory, Err: err.Error()})
	}
	return inv
}

func collectFullInventory(det SectionDetector) *Inventory {
	inv := collectOverviewInventory(det)
	if nics, err := det.DetectNICs(); err == nil {
		inv.NICs = nics
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchNICs, Err: err.Error()})
	}
	if s, err := det.DetectStorage(); err == nil {
		inv.Storage = s
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchStorage, Err: err.Error()})
	}
	if t, err := det.DetectThermal(); err == nil {
		inv.Thermal = t
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchThermal, Err: err.Error()})
	}
	if dmi, err := det.DetectDMI(); err == nil {
		inv.DMI = dmi
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: branchDMI, Err: err.Error()})
	}
	return inv
}

func buildHostStatus(inv *Inventory) map[string]any {
	healthy := len(inv.Errors) == 0
	out := make(map[string]any, 12)
	if inv.Host != nil {
		if inv.Host.Hostname != "" {
			out["hostname"] = inv.Host.Hostname
		}
		out["uptime-seconds"] = inv.Host.UptimeSeconds
	}
	if inv.Platform != nil {
		out[branchPlatform] = inv.Platform.Type.String()
		out["read-only-root"] = inv.Platform.ReadOnlyRoot
		out["reboot-allowed"] = inv.Platform.RebootAllowed
		out["persistent-storage-writable"] = inv.Platform.PersistentStorageWritable
	}
	if inv.Kernel != nil {
		if inv.Kernel.Release != "" {
			out["kernel-release"] = inv.Kernel.Release
		}
		if inv.Kernel.Architecture != "" {
			out["architecture"] = inv.Kernel.Architecture
		}
	}
	if inv.CPU != nil {
		out["logical-cpus"] = inv.CPU.LogicalCPUs
	}
	if inv.Memory != nil {
		out["memory-total-bytes"] = inv.Memory.TotalBytes
		out["memory-available-bytes"] = inv.Memory.AvailableBytes
		out["ecc-present"] = inv.Memory.ECCPresent
		out["ecc-uncorrectable-errors"] = inv.Memory.ECCUncorrectableErrors
		if inv.Memory.ECCUncorrectableErrors > 0 {
			healthy = false
		}
	}
	out["healthy"] = healthy
	if len(inv.Errors) > 0 {
		out["error-count"] = len(inv.Errors)
	}
	return out
}

func buildHostSummary(inv *Inventory) map[string]any {
	out := make(map[string]any, 10)
	if inv.Host != nil {
		if inv.Host.Hostname != "" {
			out["hostname"] = inv.Host.Hostname
		}
		out["uptime-seconds"] = inv.Host.UptimeSeconds
		if inv.Host.Timezone != "" {
			out["timezone"] = inv.Host.Timezone
		}
	}
	if inv.Platform != nil {
		out[branchPlatform] = inv.Platform.Type.String()
	}
	if inv.Kernel != nil {
		if inv.Kernel.Release != "" {
			out["kernel-release"] = inv.Kernel.Release
		}
		if inv.Kernel.Architecture != "" {
			out["architecture"] = inv.Kernel.Architecture
		}
	}
	if inv.CPU != nil {
		out["cpu-vendor"] = inv.CPU.Vendor.String()
		if inv.CPU.ModelName != "" {
			out["cpu-model"] = inv.CPU.ModelName
		}
		out["logical-cpus"] = inv.CPU.LogicalCPUs
	}
	if inv.Memory != nil {
		out["memory-total-bytes"] = inv.Memory.TotalBytes
		out["memory-available-bytes"] = inv.Memory.AvailableBytes
	}
	return out
}

// answerShowHostGet answers `| get <paths>`, every failure as an operator
// error: a refusal of the paths keeps its own wording, and a failure of the
// host (a hardware detector, or the walk of the branch it read) is named with
// its cause and points at the overview, which lists the branches this host
// can read. Both the online RPC and the offline fallback forward it as worded.
func answerShowHostGet(det SectionDetector, paths []string) (any, error) {
	val, err := evaluateShowHostGet(det, paths)
	if err == nil {
		return val, nil
	}
	if _, isRefusal := errors.AsType[*opererr.Error](err); isRefusal {
		return nil, err
	}
	return nil, opererr.Wrap(err,
		"show host could not answer | get "+strings.Join(paths, " "),
		"reading that branch failed on this host",
		"show host",
	)
}

func evaluateShowHostGet(det SectionDetector, paths []string) (any, error) {
	allSegments, err := splitShowGetSegments(paths)
	if err != nil {
		return nil, err
	}
	root := strings.ToLower(allSegments[0])
	rest := allSegments[1:]

	val, isNICs, err := detectSingleBranch(det, root)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		if isNICs {
			return map[string]any{branchNICs: val}, nil
		}
		return val, nil
	}
	return traverseShowBranch(root, val, rest)
}

func splitShowGetSegments(paths []string) ([]string, error) {
	var out []string
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, opererr.New(
				"get requires a non-empty field path",
				"available show host branches: "+treeBranchList(),
				"show host | get "+branchCPU,
			)
		}
		for seg := range strings.SplitSeq(trimmed, ".") {
			if seg == "" {
				return nil, opererr.New(
					"invalid get path "+trimmed,
					"dot-separated path segments must be non-empty",
					"show host | get "+branchCPU,
				)
			}
			out = append(out, seg)
			if len(out) > maxShowGetDepth {
				return nil, opererr.New(
					"get path exceeds maximum nesting depth",
					"a get path may descend at most 32 segments",
					"show host | get "+branchCPU,
				)
			}
		}
	}
	if len(out) == 0 {
		return nil, opererr.New(
			"get requires a field path",
			"available show host branches: "+treeBranchList(),
			"show host | get "+branchCPU,
		)
	}
	return out, nil
}

func detectSingleBranch(det SectionDetector, branch string) (val any, isNICs bool, err error) {
	switch branch {
	case branchCPU:
		v, err := det.DetectCPU()
		return v, false, err
	case branchNICs:
		v, err := det.DetectNICs()
		if err != nil {
			return nil, true, err
		}
		if v == nil {
			v = []NICInfo{}
		}
		return v, true, nil
	case branchDMI:
		v, err := det.DetectDMI()
		return v, false, err
	case branchMemory:
		v, err := det.DetectMemory()
		return v, false, err
	case branchThermal:
		v, err := det.DetectThermal()
		return v, false, err
	case branchStorage:
		v, err := det.DetectStorage()
		return v, false, err
	case branchKernel:
		v, err := det.DetectKernel()
		return v, false, err
	case branchPlatform:
		v, err := det.DetectPlatform()
		return v, false, err
	case branchHost:
		v, err := det.DetectHost()
		return v, false, err
	case sectionNIC:
		return nil, false, opererr.New(
			`get could not find branch "nic"`,
			"the physical NICs branch on show host is named nics (available: "+treeBranchList()+")",
			showHostCmdPrefix+branchNICs,
		)
	default:
		echoed := branch
		if len(echoed) > maxNameInError {
			echoed = echoed[:maxNameInError] + "...(truncated)"
		}
		var problem textbuf.Buffer
		problem.Str("get could not find branch ").Quoted(echoed)
		return nil, false, opererr.New(
			problem.String(),
			"available show host branches: "+treeBranchList(),
			"show host | get "+branchCPU,
		)
	}
}

func traverseShowBranch(root string, val any, segments []string) (any, error) {
	encoded, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	var current any
	if err := json.Unmarshal(encoded, &current); err != nil {
		return nil, err
	}

	var prefix textbuf.Buffer
	prefix.Str(root)
	for _, seg := range segments {
		switch node := current.(type) {
		case map[string]any:
			next, found := node[seg]
			if !found {
				for k, v := range node {
					if strings.EqualFold(k, seg) {
						next, found = v, true
						break
					}
				}
			}
			if !found {
				return nil, missingBranchKeyError(seg, prefix.String(), node)
			}
			current = next
		case []any:
			idx, parseErr := strconv.Atoi(seg)
			if parseErr != nil {
				return nil, badBranchIndexError(seg, prefix.String(), len(node))
			}
			if idx < 0 {
				return nil, badBranchIndexError(seg, prefix.String(), len(node))
			}
			if idx >= len(node) {
				return nil, badBranchIndexError(seg, prefix.String(), len(node))
			}
			current = node[idx]
		default:
			var problem, fix textbuf.Buffer
			problem.Str("get cannot descend into ").Quoted(seg).Str(" under ").Quoted(prefix.String())
			fix.Str("show host | get ").Str(prefix.String())
			return nil, opererr.New(
				problem.String(),
				"the value at this level is a scalar and has no child fields",
				fix.String(),
			)
		}
		prefix.Byte('.').Str(seg)
	}
	return current, nil
}

func missingBranchKeyError(seg, prefix string, obj map[string]any) *opererr.Error {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var problem, why, fix textbuf.Buffer
	problem.Str("get could not find field ").Quoted(seg).Str(" under ").Quoted(prefix)
	if len(keys) == 0 {
		why.Str("the object at this level has no fields")
		fix.Str("show host | get ").Str(prefix)
	} else {
		why.Str("available keys at this level: ").Join(keys, ", ")
		fix.Str("show host | get ").Str(prefix).Byte('.').Str(keys[0])
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

func badBranchIndexError(seg, prefix string, length int) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("get could not index list with ").Quoted(seg).Str(" under ").Quoted(prefix)
	if length == 0 {
		why.Str("the list at this level is empty")
		fix.Str("show host | get ").Str(prefix)
	} else {
		why.Str("the list has ").Int(int64(length)).Str(" entries; valid indices are 0 to ").Int(int64(length - 1))
		fix.Str("show host | get ").Str(prefix).Str(".0")
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}
