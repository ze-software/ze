// Design: docs/features/ai-first.md -- doctor check registration
// Related: doctor_provider.go -- provider bridge for show doctor

package diagnostic

import (
	"errors"
	"slices"
	"sort"
	"sync"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/host"
	zeplugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DoctorCheckPhase determines when a doctor check runs relative to config loading.
// It is the plugin protocol's phase set, declared once in pkg/plugin/rpc, so an
// in-tree check and a plugin-declared check name the same phases and Valid
// judges both alike.
type DoctorCheckPhase = rpc.DoctorCheckPhase

const (
	DoctorPhasePreConfig     = rpc.DoctorPhasePreConfig
	DoctorPhaseMissingConfig = rpc.DoctorPhaseMissingConfig
	DoctorPhaseParsedConfig  = rpc.DoctorPhaseParsedConfig
	DoctorPhasePostConfig    = rpc.DoctorPhasePostConfig
	// DoctorPhaseRuntime checks read live daemon state. Only the daemon route
	// (show doctor) runs them; the local ze doctor process never does.
	DoctorPhaseRuntime = rpc.DoctorPhaseRuntime
)

// DoctorPlatformAny matches all platforms.
const DoctorPlatformAny = "any"

// TargetStoreCapability describes whether the target daemon or launch mode
// can store a self-signed TLS certificate for an unnamed looking-glass
// listener. It is passed separately from DoctorCheckContext.Store, which is
// the read handle used to inspect configuration.
type TargetStoreCapability uint8

const (
	// TargetStoreUnknown means no deployment target capability is known
	// (detached editing/publication or a caller that did not specify one).
	TargetStoreUnknown TargetStoreCapability = iota
	// TargetStorePresent means the target has (or creates at start) a store
	// capable of persisting a self-signed TLS certificate, including a memory
	// store.
	TargetStorePresent
	// TargetStoreAbsent means the target runs without a store.
	TargetStoreAbsent
	// TargetStoreInspectError means inspecting local storage failed with an
	// error other than ErrNoStore.
	TargetStoreInspectError
)

// DoctorCheckContext is the runtime context passed to each doctor check.
// Tree is typed as any to avoid a cycle between diagnostic and config;
// check functions that need *config.Tree should type-assert.
//
// A runtime-phase check is handed Platform and Tree: the tree the post-config
// phase of the same answer judged, nil when that phase did not run. That tree
// is the saved configuration, never the running one, so a runtime check reads
// it only to agree with a config-phase check that read the same file. It reads
// its owner's live state, never a store or directory, so ConfigDir, Plugins
// and Store are empty for it by design.
//
// PluginCheckCodes is handed to the runtime phase on the daemon route only:
// the codes declared by the doctor checks of the running plugins that
// answered in the same show doctor answer. Those checks run beside the
// runtime phase through the plugin callback, outside this registry, so this
// is the only way the recent-events check learns that a plugin check already
// reports a warning's state. Nil on every other route, and nil when no plugin
// check answered.
type DoctorCheckContext struct {
	Tree                  any
	ConfigDir             string
	Plugins               []zeplugin.PluginConfig
	Store                 storage.Storage
	TargetStore           TargetStoreCapability
	TargetStoreInspectErr error
	Platform              *host.PlatformInfo
	PluginCheckCodes      map[string]bool
	// DaemonConfig is true when the daemon checks its own configuration.
	// An explicit candidate and the offline route leave it false.
	DaemonConfig bool
}

// DoctorCheckFunc is the signature of a doctor check function.
type DoctorCheckFunc func(DoctorCheckContext) []Diagnostic

// DoctorCheck is a registered doctor readiness check.
//
// Codes names every code Check can put in a diagnostic, spelled as the
// producer spells it. A check that bridges another surface's validator
// declares that surface's codes (config.ValidateSemantics emits config-*), so
// the namespace is not constrained here: a doctor- alias would be a second
// code for one fact, and a prefix rule on the declaration cannot change what
// the producer emits. Each code MUST resolve through Lookup, so that `ze
// explain` answers for it. The builtin codes register after every init() has
// run, so that resolution is proven by the owner's registry-reach test and by
// TestDoctorRegisteredCheckCodesHaveMetadata (internal/component/doctor),
// never by the validator below.
//
// DeclaresEventCodes marks the check that reports the transient codes owners
// register with RegisterEventCode (the recent-events check, which renders
// report-bus events): every listing of the registry (DoctorChecks,
// DoctorChecksForPhase) answers that check's Codes followed by EventCodes().
// The owners register from init() in any order, so the codes are added when
// the registry is read, never copied in at registration.
type DoctorCheck struct {
	Name               string
	Phase              DoctorCheckPhase
	Order              int
	Component          string
	Dependencies       []string
	Platforms          []string
	Codes              []string
	DeclaresEventCodes bool
	Check              DoctorCheckFunc
}

var doctorCheckRegistry = struct {
	sync.Mutex
	entries []DoctorCheck
	names   map[string]struct{}
}{names: make(map[string]struct{})}

// RegisterDoctorCheck adds a doctor check to the global registry.
// Returns an error on validation failure or duplicate name.
// Owner packages call this from init() to register their runtime dependency checks.
func RegisterDoctorCheck(check DoctorCheck) error {
	doctorCheckRegistry.Lock()
	defer doctorCheckRegistry.Unlock()
	if err := validateDoctorCheckReg(check); err != nil {
		return err
	}
	if _, exists := doctorCheckRegistry.names[check.Name]; exists {
		var tb textbuf.Buffer
		return errors.New(tb.Str("diagnostic: duplicate doctor check ").Str(check.Name).String())
	}
	doctorCheckRegistry.names[check.Name] = struct{}{}
	doctorCheckRegistry.entries = append(doctorCheckRegistry.entries, cloneDoctorCheckReg(check))
	return nil
}

// DoctorChecksForPhase returns all registered checks for the given phase,
// sorted by order then name.
func DoctorChecksForPhase(phase DoctorCheckPhase) []DoctorCheck {
	events := EventCodes()
	doctorCheckRegistry.Lock()
	defer doctorCheckRegistry.Unlock()
	checks := make([]DoctorCheck, 0, len(doctorCheckRegistry.entries))
	for i := range doctorCheckRegistry.entries {
		if doctorCheckRegistry.entries[i].Phase == phase {
			checks = append(checks, listedDoctorCheckReg(doctorCheckRegistry.entries[i], events))
		}
	}
	sort.Slice(checks, func(i, j int) bool {
		return doctorCheckLessReg(checks[i], checks[j])
	})
	return checks
}

// DoctorCheckNames returns the names of all registered checks, sorted.
func DoctorCheckNames() []string {
	doctorCheckRegistry.Lock()
	defer doctorCheckRegistry.Unlock()
	names := make([]string, 0, len(doctorCheckRegistry.entries))
	for i := range doctorCheckRegistry.entries {
		names = append(names, doctorCheckRegistry.entries[i].Name)
	}
	slices.Sort(names)
	return names
}

// DoctorCheckSupportsPlatform reports whether a check should run on the given platform.
func DoctorCheckSupportsPlatform(check DoctorCheck, platform *host.PlatformInfo) bool {
	for _, allowed := range check.Platforms {
		if allowed == DoctorPlatformAny {
			return true
		}
		if platform != nil && allowed == platform.Type.String() {
			return true
		}
	}
	return false
}

// UnregisterDoctorCheckForTest removes one check by name. Test use only.
//
// It is the pair of RegisterDoctorCheck for a test that installs a fixture
// check into the process-wide registry: the test MUST call it from a cleanup,
// so the next test in the same binary reads the set the binary really carries.
// ResetDoctorChecksForTest is the wrong tool there, because it also drops every
// registration the binary's init() functions made.
func UnregisterDoctorCheckForTest(name string) {
	doctorCheckRegistry.Lock()
	defer doctorCheckRegistry.Unlock()
	delete(doctorCheckRegistry.names, name)
	kept := doctorCheckRegistry.entries[:0]
	for i := range doctorCheckRegistry.entries {
		if doctorCheckRegistry.entries[i].Name == name {
			continue
		}
		kept = append(kept, doctorCheckRegistry.entries[i])
	}
	doctorCheckRegistry.entries = kept
}

// ResetDoctorChecksForTest clears the doctor check registry. Test use only.
func ResetDoctorChecksForTest() {
	doctorCheckRegistry.Lock()
	defer doctorCheckRegistry.Unlock()
	doctorCheckRegistry.entries = nil
	doctorCheckRegistry.names = make(map[string]struct{})
}

func validateDoctorCheckReg(check DoctorCheck) error {
	const p = "diagnostic doctor check: "
	var tb textbuf.Buffer
	if check.Name == "" || !isLowerKebabDiag(check.Name) {
		return errors.New(tb.Str(p).Str("invalid name ").Str(check.Name).String())
	}
	if !check.Phase.Valid() {
		return errors.New(tb.Reset().Str(p).Str("unknown phase ").Str(string(check.Phase)).String())
	}
	if check.Component == "" || !isLowerKebabDiag(check.Component) {
		return errors.New(tb.Reset().Str(p).Str("invalid component ").Str(check.Component).String())
	}
	if check.Check == nil {
		return errors.New(tb.Reset().Str(p).Str("missing check function for ").Str(check.Name).String())
	}
	if err := validateDoctorCheckKebabListReg("dependency", check.Dependencies); err != nil {
		return err
	}
	if err := validateDoctorCheckPlatformsReg(check.Platforms); err != nil {
		return err
	}
	return validateDoctorCheckCodesReg(check.Codes)
}

func validateDoctorCheckKebabListReg(field string, values []string) error {
	const p = "diagnostic doctor check: "
	var tb textbuf.Buffer
	if len(values) == 0 {
		return errors.New(tb.Str(p).Str("missing ").Str(field).String())
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !isLowerKebabDiag(value) {
			return errors.New(tb.Reset().Str(p).Str("invalid ").Str(field).Byte(' ').Str(value).String())
		}
		if _, exists := seen[value]; exists {
			return errors.New(tb.Reset().Str(p).Str("duplicate ").Str(field).Byte(' ').Str(value).String())
		}
		seen[value] = struct{}{}
	}
	return nil
}

func validateDoctorCheckPlatformsReg(platforms []string) error {
	const p = "diagnostic doctor check: "
	var tb textbuf.Buffer
	if len(platforms) == 0 {
		return errors.New(tb.Str(p).Str("missing platform").String())
	}
	seen := make(map[string]struct{}, len(platforms))
	for _, platform := range platforms {
		if !validDoctorCheckPlatformReg(platform) {
			return errors.New(tb.Reset().Str(p).Str("invalid platform ").Str(platform).String())
		}
		if _, exists := seen[platform]; exists {
			return errors.New(tb.Reset().Str(p).Str("duplicate platform ").Str(platform).String())
		}
		seen[platform] = struct{}{}
	}
	return nil
}

func validDoctorCheckPlatformReg(platform string) bool {
	// "any" is the doctor-specific wildcard; everything else must be a name the
	// host package owns. host.ValidPlatformName is the single source of truth so
	// this validator cannot drift from the platform set.
	return platform == DoctorPlatformAny || host.ValidPlatformName(platform)
}

func validateDoctorCheckCodesReg(codes []string) error {
	const p = "diagnostic doctor check: "
	var tb textbuf.Buffer
	if len(codes) == 0 {
		return errors.New(tb.Str(p).Str("missing diagnostic code").String())
	}
	seen := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		if !isLowerKebabDiag(code) {
			return errors.New(tb.Reset().Str(p).Str("invalid diagnostic code ").Str(code).String())
		}
		if _, exists := seen[code]; exists {
			return errors.New(tb.Reset().Str(p).Str("duplicate diagnostic code ").Str(code).String())
		}
		seen[code] = struct{}{}
	}
	return nil
}

func doctorCheckLessReg(a, b DoctorCheck) bool {
	ar, br := doctorPhaseRank(a.Phase), doctorPhaseRank(b.Phase)
	if ar != br {
		return ar < br
	}
	if a.Order != b.Order {
		return a.Order < b.Order
	}
	return a.Name < b.Name
}

func doctorPhaseRank(phase DoctorCheckPhase) int {
	switch phase {
	case DoctorPhasePreConfig:
		return 0
	case DoctorPhaseMissingConfig:
		return 1
	case DoctorPhaseParsedConfig:
		return 2
	case DoctorPhasePostConfig:
		return 3
	case DoctorPhaseRuntime:
		return 4
	default:
		panic("BUG: invalid registered doctor phase")
	}
}

func isLowerKebabDiag(value string) bool {
	if value == "" {
		return false
	}
	prevHyphen := true
	for i := range len(value) {
		c := value[i]
		if c == '-' {
			if prevHyphen {
				return false
			}
			prevHyphen = true
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			prevHyphen = false
			continue
		}
		return false
	}
	return !prevHyphen
}

func cloneDoctorCheckReg(check DoctorCheck) DoctorCheck {
	check.Dependencies = append([]string(nil), check.Dependencies...)
	check.Platforms = append([]string(nil), check.Platforms...)
	check.Codes = append([]string(nil), check.Codes...)
	return check
}

// listedDoctorCheckReg answers a registered check as the registry lists it: a
// copy, whose Codes are followed by the event codes when the check declares
// them.
func listedDoctorCheckReg(check DoctorCheck, events []string) DoctorCheck {
	listed := cloneDoctorCheckReg(check)
	if listed.DeclaresEventCodes {
		listed.Codes = append(listed.Codes, events...)
	}
	return listed
}
