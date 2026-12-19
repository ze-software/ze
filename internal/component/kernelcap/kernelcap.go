// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: predicate.go -- the config predicates that say a subsystem is in use
// Detail: probe_linux.go, probe_other.go -- the native probes, one for each capability
// Related: cmd/ze/hub/startup_gate.go -- the sibling refusal, read at the first statement of run
//
// A subsystem declares the kernel capability it needs, a predicate that reports
// whether the running configuration uses it, and a native probe. When the
// configuration uses the subsystem and the host lacks the capability, ze doctor
// reports it, the daemon refuses to start, and ze config validate fails. A
// capability that declares Degrades is reported as a warning instead, and the
// daemon starts without what it names. When
// the configuration does not use the subsystem nothing is probed and nothing is
// reported: an absent feature nobody asked for is not a fault.
//
// This is the ze doctor tier of docs/architecture/doctor-and-health-checks.md,
// not a fourth one. The verdict is produced in the process that answers doctor
// (the daemon when it answers, the operator's own process otherwise). It cannot
// move into the plugin setup registry, whose records are written before main()
// and therefore cannot see the configuration this verdict depends on. Probes
// for module-loadable or sysctl-backed capabilities run at read time with no
// memory of a start; probes for compiled-in boolean kernel features
// (srv6-encap, srv6-forward-ttl) memoize their first definitive present or
// absent verdict for the process life and never memoize unknown or denied.

// Package kernelcap enrolls the kernel features a configured subsystem cannot
// work without, so ze doctor reports a missing one, the daemon refuses to
// start, a reload is refused and ze config validate fails, all from one verdict.
package kernelcap

import (
	"errors"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// State is the answer one probe gives about one kernel capability.
//
// Zero is StateUnspecified so a Result nobody wrote can never read as a
// verdict. A probe that cannot reach its evidence returns StateUnknown and says
// why; it MUST NOT return StatePresent (ai/rules/evidence.md).
type State uint8

const (
	// StateUnspecified is the zero value. No probe ran, or a probe returned no
	// verdict. It is never a pass and never a refusal.
	StateUnspecified State = iota
	// StatePresent means the kernel holds the capability.
	StatePresent
	// StateAbsent means the kernel does not hold the capability.
	StateAbsent
	// StateUnknown means the probe could not reach its evidence, so neither
	// presence nor absence was established.
	StateUnknown
	// StateDenied means a security policy confining this process (an
	// AppArmor profile, an SELinux label) refused a step the probe needs, so
	// the kernel was never asked. It is told apart from StateUnknown because
	// the fix is the host's policy, not the kernel and not ze's privileges,
	// and the Reason names that policy and the grant.
	StateDenied
)

// unspecifiedLabel is the String() spelling of zero-valued enums in this package.
const unspecifiedLabel = "unspecified"

// String names the state for a log line or a test failure.
func (s State) String() string {
	switch s {
	case StatePresent:
		return "present"
	case StateAbsent:
		return "absent"
	case StateUnknown:
		return "unknown"
	case StateDenied:
		return "denied"
	case StateUnspecified:
		return unspecifiedLabel
	default:
		panic("BUG: invalid kernel capability state")
	}
}

// Result is one probe's answer and the evidence behind it.
type Result struct {
	State State
	// Reason is why the kernel gave this answer. It is nil for a probed
	// StatePresent, errForced for a forced one, and set for every other state, so a message can separate "the kernel lacks the
	// feature" from "this process was not allowed to ask".
	Reason error
}

// errProbeNoVerdict is what an enrolled probe that returned StateUnspecified is
// reported as. That is a ze defect rather than a host fault, so it is reported
// as cannot-determine and never as absence: refusing a start on it would stop a
// working router because of a bug in the probe.
var errProbeNoVerdict = errors.New("the capability probe returned no verdict")

// ModuleSource declares where kernel support for a capability comes from on
// vendor distribution kernels.
//
// Zero is SourceUnspecified and is refused by MustRegister so no enrolment can
// leave its module source implicit.
type ModuleSource uint8

const (
	// SourceUnspecified is the zero value. MustRegister refuses it.
	SourceUnspecified ModuleSource = iota
	// SourceModules means vendor kernels supply this capability through the
	// named loadable kernel modules in Capability.Modules.
	SourceModules
	// SourceBuiltIn means the capability is a boolean or built-in kernel
	// option with no loadable module.
	SourceBuiltIn
	// SourceZeKernelOnly means only Ze's patched kernel provides this
	// capability; no vendor kernel ships it as a module or built-in.
	SourceZeKernelOnly
)

// String names the module source for diagnostics, logs, and tests.
func (s ModuleSource) String() string {
	switch s {
	case SourceUnspecified:
		return unspecifiedLabel
	case SourceModules:
		return "modules"
	case SourceBuiltIn:
		return "built-in"
	case SourceZeKernelOnly:
		return "ze-kernel-only"
	default:
		panic("BUG: invalid kernel capability module source")
	}
}

// Capability is one subsystem's kernel requirement.
//
// The owning package fills it in and calls MustRegister from its own init(). No
// shared package enumerates subsystems: removing the owner removes the
// capability with it.
type Capability struct {
	// Subsystem names what needs the capability, in lower-kebab: "mpls", "ipsec".
	Subsystem string
	// Component is the lower-kebab owner name carried onto the doctor check row.
	Component string
	// Kernel names the kernel feature, spelled as the build-time symbol so this
	// enrolment reads against internal/appliance/kernelreq.go.
	Kernel string
	// ConfigLeaf names the configuration that required the capability, so the
	// operator is told which part of their config asked for it.
	ConfigLeaf string
	// ModuleSource declares whether vendor kernels supply this capability via
	// loadable modules, as a built-in option, or only on Ze's patched kernel.
	// MustRegister refuses SourceUnspecified.
	ModuleSource ModuleSource
	// Modules names the Linux kernel modules that supply this capability on
	// vendor kernels, in load order. Required when ModuleSource is
	// SourceModules; forbidden for SourceBuiltIn and SourceZeKernelOnly.
	Modules []string
	// Degrades is empty for a capability the subsystem cannot work without: its
	// absence is an error, and the daemon refuses to start. A capability whose
	// absence only weakens the subsystem names, here, what the operator loses
	// without it; its absence is then a warning carrying that text, and the
	// daemon starts.
	Degrades string
	// CodeAbsent and CodeUnknown are the diagnostic codes for the two faulty
	// states. Both MUST be registered by the package that owns the
	// capability: in internal/core/diagnostic/codes.go for an always-on
	// owner, and through diagnostic.Register from its own registration for a
	// plugin a build can leave out, so a build without the plugin holds
	// neither code.
	CodeAbsent  string
	CodeUnknown string
	// Order places this capability's check among the registered doctor checks.
	Order int
	// InUse reports whether the configuration uses the subsystem. A false answer
	// ends the evaluation and nothing is probed.
	InUse func(*config.Tree) bool
	// Probe reads the host. It uses the netlink socket, procfs or a syscall, and it MUST
	// NOT execute an external binary: a second dependency that can be absent for
	// its own reasons is the fault this enrolment removes, not a way to find it.
	Probe func() Result
}

var capabilities = struct {
	sync.Mutex
	entries []Capability
	names   map[string]struct{}
}{names: make(map[string]struct{})}

// MustRegister enrolls one capability and registers the doctor check that
// reports it. It panics on an invalid or duplicate enrolment, which only a ze
// defect can produce: every caller is an init() with a literal.
func MustRegister(capability Capability) {
	if err := validate(capability); err != nil {
		panic("BUG: kernelcap: " + err.Error())
	}

	if len(capability.Modules) > 0 {
		capability.Modules = append([]string(nil), capability.Modules...)
	}

	capabilities.Lock()
	if _, exists := capabilities.names[capability.Subsystem]; exists {
		capabilities.Unlock()
		panic("BUG: kernelcap: duplicate capability " + capability.Subsystem)
	}
	capabilities.names[capability.Subsystem] = struct{}{}
	capabilities.entries = append(capabilities.entries, capability)
	capabilities.Unlock()

	// One call from the owner registers both the enrolment and its doctor row.
	// A second call would be a second declaration of the same fact, and the two
	// would drift (ai/rules/principles.md).
	var name textbuf.Buffer
	check := diagnostic.DoctorCheck{
		Name:         name.Str("kernel-capability-").Str(capability.Subsystem).String(),
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        capability.Order,
		Component:    capability.Component,
		Dependencies: []string{"config-tree", "kernel"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{capability.CodeAbsent, capability.CodeUnknown, CodeDoctorKernelCapabilityForced},
		Check:        checkFor(capability.Subsystem),
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: kernelcap: register doctor check: " + err.Error())
	}
}

// EnrolForTest adds a capability to the enrolment WITHOUT registering a doctor
// check for it. The doctor check registry is process-global and refuses a
// duplicate name, so a test that enrolls the same subsystem in two cases (or
// runs under -count=N) would panic on the second. Test use only.
func EnrolForTest(capability Capability) {
	if len(capability.Modules) > 0 {
		capability.Modules = append([]string(nil), capability.Modules...)
	}
	capabilities.Lock()
	defer capabilities.Unlock()
	capabilities.names[capability.Subsystem] = struct{}{}
	capabilities.entries = append(capabilities.entries, capability)
}

// ResetForTest empties the enrolment. Test use only. A test whose binary links
// an owner that enrolls from init() MUST register SnapshotForTest's restore
// first, or every later test of that binary reads an empty enrolment.
func ResetForTest() {
	capabilities.Lock()
	defer capabilities.Unlock()
	capabilities.entries = nil
	capabilities.names = make(map[string]struct{})
}

// SnapshotForTest returns a function that puts the enrolment back to what it
// holds now. The caller MUST register it with t.Cleanup. Test use only.
func SnapshotForTest() (restore func()) {
	capabilities.Lock()
	defer capabilities.Unlock()
	entries := slices.Clone(capabilities.entries)
	names := maps.Clone(capabilities.names)
	return func() {
		capabilities.Lock()
		defer capabilities.Unlock()
		capabilities.entries = entries
		capabilities.names = names
	}
}

// Capabilities returns a sorted defensive copy of every enrolled capability,
// including copied Modules slices. Safe for concurrent use.
func Capabilities() []Capability {
	capabilities.Lock()
	entries := make([]Capability, len(capabilities.entries))
	for i := range capabilities.entries {
		entry := capabilities.entries[i]
		if len(entry.Modules) > 0 {
			entry.Modules = append([]string(nil), entry.Modules...)
		}
		entries[i] = entry
	}
	capabilities.Unlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].Subsystem < entries[j].Subsystem })
	return entries
}

// Enrolled returns the enrolled subsystem names, sorted. It is what a test uses
// to prove an owner registered, and what a report uses to name the set.
func Enrolled() []string {
	capabilities.Lock()
	defer capabilities.Unlock()
	names := make([]string, 0, len(capabilities.entries))
	for i := range capabilities.entries {
		names = append(names, capabilities.entries[i].Subsystem)
	}
	slices.Sort(names)
	return names
}

// KernelSymbols returns the build symbol of every enrolled capability, sorted
// and without repeats. It is what a test compares with the kernel profile's
// require manifest, so Ze's own kernel provides everything Ze enrolls.
func KernelSymbols() []string {
	capabilities.Lock()
	defer capabilities.Unlock()
	symbols := make([]string, 0, len(capabilities.entries))
	for i := range capabilities.entries {
		symbols = append(symbols, capabilities.entries[i].Kernel)
	}
	slices.Sort(symbols)
	return slices.Compact(symbols)
}

// Evaluate returns the diagnostics every enrolled subsystem produces for tree.
//
// An absent capability is a SeverityError, which ze doctor already exits 1 on
// and which the startup and validate gates refuse on, unless the capability
// declares that its absence only Degrades the subsystem: that absence is a
// SeverityWarning. A capability that could
// not be DETERMINED is a SeverityWarning and never a refusal: refusing on an
// unreadable probe turns a working deployment into a dead one.
func Evaluate(tree *config.Tree) []diagnostic.Diagnostic {
	if tree == nil {
		return nil
	}

	capabilities.Lock()
	entries := append([]Capability(nil), capabilities.entries...)
	capabilities.Unlock()

	sort.Slice(entries, func(i, j int) bool { return entries[i].Subsystem < entries[j].Subsystem })

	rec := StartLoadRecord()
	var diags []diagnostic.Diagnostic
	for i := range entries {
		if d, produced := evaluateOneWithRecord(&entries[i], tree, rec, checkConfig); produced {
			diags = append(diags, d)
		}
	}
	return diags
}

// Row is one enrolled capability's answer when every enrolment is probed with
// the configuration ignored (ProbeAll). It is the JSON a Docker-host check reads,
// so its State is the spelled word, never the numeric enum.
type Row struct {
	Subsystem string `json:"subsystem"`
	Kernel    string `json:"kernel"`
	State     string `json:"state"`
	Reason    string `json:"reason,omitempty"`
}

// ProbeAll probes EVERY enrolled capability, whether or not any configuration
// uses its subsystem, and returns one row per enrolment in Enrolled order.
//
// Evaluate asks "does this configuration's subsystem have its feature". This
// asks "does this kernel hold every feature Ze can use", which is what a host
// that runs Ze's labs must answer, so InUse is the one switch between the two.
// A probe that gave no verdict is reported unknown with errProbeNoVerdict:
// StateUnspecified is never spelled as an answer, and never as present.
func ProbeAll() []Row {
	capabilities.Lock()
	entries := append([]Capability(nil), capabilities.entries...)
	capabilities.Unlock()

	sort.Slice(entries, func(i, j int) bool { return entries[i].Subsystem < entries[j].Subsystem })
	return probeEntries(entries)
}

// ProbeSubsystems probes only the enrolled capabilities matching selectors,
// sorted and deduplicated by Subsystem. Each selector is either an exact
// enrolled subsystem name ("mpls", "wireguard") or a trailing wildcard prefix
// ("ipsec-esp-*", "ipsec-transform-*"). An empty selector list, a malformed
// wildcard, or a selector matching no enrolled capability is refused so a
// misspelled or renamed subsystem never silently skips its kernel check.
func ProbeSubsystems(selectors []string) ([]Row, error) {
	if len(selectors) == 0 {
		return nil, errors.New("kernelcap: at least one subsystem selector is required")
	}

	capabilities.Lock()
	entries := append([]Capability(nil), capabilities.entries...)
	capabilities.Unlock()

	sort.Slice(entries, func(i, j int) bool { return entries[i].Subsystem < entries[j].Subsystem })

	selected := make([]bool, len(entries))
	for _, raw := range selectors {
		selector := strings.TrimSpace(raw)
		if selector == "" {
			return nil, errors.New("kernelcap: empty subsystem selector")
		}
		prefix, wildcard := strings.CutSuffix(selector, "*")
		if wildcard {
			if prefix == "" {
				return nil, errors.New("kernelcap: wildcard selector \"*\" is not allowed; omit subsystem to probe all capabilities")
			}
			if strings.Contains(prefix, "*") {
				return nil, errors.New("kernelcap: invalid subsystem selector " + selector + ": '*' is only allowed at the end")
			}
		} else if strings.Contains(selector, "*") {
			return nil, errors.New("kernelcap: invalid subsystem selector " + selector + ": '*' is only allowed at the end")
		}
		matched := false
		for i := range entries {
			if wildcard {
				if strings.HasPrefix(entries[i].Subsystem, prefix) {
					selected[i] = true
					matched = true
				}
				continue
			}
			if entries[i].Subsystem == selector {
				selected[i] = true
				matched = true
			}
		}
		if !matched {
			enrolled := make([]string, 0, len(entries))
			for i := range entries {
				enrolled = append(enrolled, entries[i].Subsystem)
			}
			var msg textbuf.Buffer
			msg.Str("kernelcap: unknown subsystem selector ").Str(selector)
			if len(enrolled) > 0 {
				msg.Str("; enrolled subsystems: ").Join(enrolled, ", ")
			}
			return nil, errors.New(msg.String())
		}
	}

	var matched []Capability
	for i := range entries {
		if selected[i] {
			matched = append(matched, entries[i])
		}
	}
	return probeEntries(matched), nil
}

func probeEntries(entries []Capability) []Row {
	rows := make([]Row, 0, len(entries))
	for i := range entries {
		result := probe(&entries[i])
		if result.State == StateUnspecified {
			result = Result{State: StateUnknown, Reason: errProbeNoVerdict}
		}
		row := Row{Subsystem: entries[i].Subsystem, Kernel: entries[i].Kernel, State: result.State.String()}
		if result.Reason != nil {
			row.Reason = result.Reason.Error()
		}
		rows = append(rows, row)
	}
	return rows
}

// Refuse returns an operator error when any enrolled non-degrading subsystem
// the configuration uses is absent on this host, or nil when every required
// capability is supported. When a start-time LoadRecord was published by
// internal/component/kernelcap/loader, the refusal includes the loader outcome
// and exact operator fix command.
//
// EVERY failing subsystem is named, not the first one. An operator who repairs
// one fault and restarts to meet the next pays a whole boot for each fault
// after the first, which is why the sibling plugin setup gate names them all
// too (cmd/ze/hub/startup_gate.go).
func Refuse(tree *config.Tree) error {
	return refuse(tree, StartLoadRecord(), checkConfig)
}

// RefuseForStart checks the configuration immediately after module loading.
func RefuseForStart(tree *config.Tree, record *LoadRecord) error {
	return refuse(tree, record, checkStart)
}

// RefuseForReload applies the same kernel capability gate on a live daemon
// reload. Because the running daemon does not hold CAP_SYS_MODULE, any absent
// module-backed capability on a non-Ze kernel produces an operator error
// listing the `sudo modprobe -- <module>` commands and the reload remedy from
// privilege.ServiceRemedy.
func RefuseForReload(tree *config.Tree) error {
	return refuse(tree, StartLoadRecord(), checkReload)
}

type checkMode uint8

const (
	checkConfig checkMode = iota
	checkStart
	checkReload
)

func refuse(tree *config.Tree, rec *LoadRecord, mode checkMode) error {
	if tree == nil {
		return nil
	}

	capabilities.Lock()
	entries := append([]Capability(nil), capabilities.entries...)
	capabilities.Unlock()

	sort.Slice(entries, func(i, j int) bool { return entries[i].Subsystem < entries[j].Subsystem })

	var failures []refusalFailure
	for i := range entries {
		d, produced := evaluateOneWithRecord(&entries[i], tree, rec, mode)
		if !produced {
			continue
		}
		if d.Severity != diagnostic.SeverityError {
			continue
		}
		failures = append(failures, refusalFailure{capability: &entries[i], diag: d})
	}
	if len(failures) == 0 {
		return nil
	}
	return buildRefusalError(failures, rec, mode == checkReload)
}

// evaluateOne runs one capability against tree. The bool says whether a
// diagnostic was produced, so a present capability adds nothing.
func evaluateOne(capability *Capability, tree *config.Tree) (diagnostic.Diagnostic, bool) {
	return evaluateOneWithRecord(capability, tree, StartLoadRecord(), checkConfig)
}

func evaluateOneWithRecord(capability *Capability, tree *config.Tree, rec *LoadRecord, mode checkMode) (diagnostic.Diagnostic, bool) {
	if !capability.InUse(tree) {
		return diagnostic.Diagnostic{}, false
	}

	result := probe(capability)
	if result.State == StatePresent {
		return forcedPresent(capability, result)
	}

	if result.State == StateAbsent {
		return renderAbsentDiagnostic(capability, result, rec), true
	}

	reason := result.Reason
	if reason == nil {
		reason = errProbeNoVerdict
	}
	// A probe alone can be inconclusive. A failed load in this very start
	// is independent evidence that a required module could not be supplied.
	if mode == checkStart && capability.ModuleSource == SourceModules && capability.Degrades == "" {
		if d, failed := unconfirmedModuleLoad(capability, reason, rec); failed {
			return d, true
		}
	}
	if result.State == StateDenied {
		return deniedDiagnostic(capability, reason), true
	}

	var text textbuf.Buffer
	text.Str(capability.Subsystem).Str(": cannot determine whether the kernel holds ").Str(capability.Kernel).
		Str(", which ").Str(capability.ConfigLeaf).Str(" requires: ").Err(reason).
		Str("; ze starts")
	// A degrading capability's subsystem works either way, so the warning
	// names the loss instead of claiming the subsystem may fail.
	if capability.Degrades == "" {
		text.Str(", and the subsystem may not work")
	} else {
		text.Str(", and without it ").Str(capability.Degrades)
	}
	return diagnostic.Diagnostic{
		Code:     capability.CodeUnknown,
		Severity: diagnostic.SeverityWarning,
		Message:  text.String(),
		Fix:      defaultCapFix,
	}, true
}

// deniedDiagnostic is the answer for a probe the host's security policy
// refused (D-7). The kernel was never asked, so it is a WARNING and ze starts,
// as for a probe that could not ask; it carries its own code because the fix is
// the host's policy, which reason names with the grant the probe needs.
func deniedDiagnostic(capability *Capability, reason error) diagnostic.Diagnostic {
	var text textbuf.Buffer
	text.Str(capability.Subsystem).Str(": cannot ask whether the kernel holds ").Str(capability.Kernel).
		Str(", which ").Str(capability.ConfigLeaf).Str(" requires: the host's security policy denied the probe: ").
		Err(reason).Str("; ze starts")
	if capability.Degrades == "" {
		text.Str(", and the subsystem may not work")
	} else {
		text.Str(", and without it ").Str(capability.Degrades)
	}
	return diagnostic.Diagnostic{
		Code:     codeDoctorKernelCapabilityDenied,
		Fix:      "ze doctor kernel-capabilities",
		Severity: diagnostic.SeverityWarning,
		Message:  text.String(),
	}
}

// forcedPresent is the answer for a present capability: nothing when a probe
// ran, and a warning when a test forced it. A probed present has no Reason; a
// forced one carries errForced (forcedState), so a forced verdict is never
// read as the host's kernel. The warning never refuses a start.
func forcedPresent(capability *Capability, result Result) (diagnostic.Diagnostic, bool) {
	if result.Reason == nil {
		return diagnostic.Diagnostic{}, false
	}
	var text textbuf.Buffer
	text.Str(capability.Subsystem).Str(": the kernel is taken to hold ").Str(capability.Kernel).
		Str(" without probing it: ").Err(result.Reason)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelCapabilityForced,
		Fix:      "ze doctor kernel-capabilities",
		Severity: diagnostic.SeverityWarning,
		Message:  text.String(),
	}, true
}

// checkFor returns the doctor check function for one enrolled subsystem. The
// doctor runner passes the tree as any, so it is asserted back here.
func checkFor(subsystem string) diagnostic.DoctorCheckFunc {
	return func(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
		tree, ok := ctx.Tree.(*config.Tree)
		if !ok || tree == nil {
			return nil
		}

		capabilities.Lock()
		var found Capability
		hit := false
		for i := range capabilities.entries {
			if capabilities.entries[i].Subsystem == subsystem {
				found = capabilities.entries[i]
				hit = true
				break
			}
		}
		capabilities.Unlock()
		if !hit {
			return nil
		}

		d, produced := evaluateOne(&found, tree)
		// refuse-by-default: guards MustRegister -- evaluateOne returns produced=false when the subsystem is unused or the capability is present, so the registered doctor check emits no diagnostic
		if !produced {
			return nil
		}
		return []diagnostic.Diagnostic{d}
	}
}

func validate(capability Capability) error {
	if capability.Subsystem == "" {
		return errors.New("missing subsystem")
	}
	if capability.Component == "" {
		return errors.New("missing component for " + capability.Subsystem)
	}
	if capability.Kernel == "" {
		return errors.New("missing kernel feature for " + capability.Subsystem)
	}
	if capability.ConfigLeaf == "" {
		return errors.New("missing config leaf for " + capability.Subsystem)
	}
	if capability.CodeAbsent == "" || capability.CodeUnknown == "" {
		return errors.New("missing diagnostic code for " + capability.Subsystem)
	}
	if capability.InUse == nil {
		return errors.New("missing in-use predicate for " + capability.Subsystem)
	}
	if capability.Probe == nil {
		return errors.New("missing probe for " + capability.Subsystem)
	}
	return validateModuleSource(capability)
}

func validateModuleSource(capability Capability) error {
	switch capability.ModuleSource {
	case SourceUnspecified:
		return errors.New("missing module source for " + capability.Subsystem)
	case SourceModules:
		if len(capability.Modules) == 0 {
			return errors.New("SourceModules requires at least one module name for " + capability.Subsystem)
		}
		for _, mod := range capability.Modules {
			if mod == "" {
				return errors.New("empty module name for " + capability.Subsystem)
			}
			if strings.TrimSpace(mod) != mod {
				return errors.New("module name has surrounding whitespace for " + capability.Subsystem)
			}
			if strings.ContainsAny(mod, " \t\r\n") {
				return errors.New("module name contains whitespace for " + capability.Subsystem)
			}
		}
		return nil
	case SourceBuiltIn, SourceZeKernelOnly:
		if len(capability.Modules) > 0 {
			return errors.New(capability.ModuleSource.String() + " capability must not declare modules for " + capability.Subsystem)
		}
		return nil
	default:
		return errors.New("invalid module source for " + capability.Subsystem)
	}
}
