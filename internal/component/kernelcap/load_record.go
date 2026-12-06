// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: kernelcap.go -- the enrolment and four-caller verdict
// Related: loader/loader.go -- the vendor-kernel module loader that publishes start records
//
// Pure value types describing the outcome of start-time vendor-kernel module
// loading, plus the process-wide slot where internal/component/kernelcap/loader
// publishes its record so Refuse, Evaluate, and doctor can render it without
// this package importing os/exec.

package kernelcap

import (
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

// EnvKeyLoadKernelModules is the Ze env key plumbed from
// `environment { daemon { load-kernel-modules <bool>; } }`. It aliases
// config.EnvKeyLoadKernelModules where the env entry is registered.
const EnvKeyLoadKernelModules = config.EnvKeyLoadKernelModules

// LoadKernelModulesEnabled reports whether automatic kernel module loading on
// vendor Linux kernels is enabled via ze.daemon.load-kernel-modules (default
// true).
func LoadKernelModulesEnabled() bool {
	return env.GetBool(EnvKeyLoadKernelModules, true)
}

// LoadPrecondition classifies why the vendor-kernel module loader ran or
// stopped before executing modprobe.
//
// Zero is PreconditionUnspecified so an uninitialized record never reads as a
// completed load or as Ze's kernel.
type LoadPrecondition uint8

const (
	// PreconditionUnspecified is the zero value. No loader ran.
	PreconditionUnspecified LoadPrecondition = iota
	// PreconditionOK means all preconditions passed and the loader evaluated
	// in-use module declarations.
	PreconditionOK
	// PreconditionZeKernel means the running kernel ends in "-ze" (Ze's own
	// kernel), so no module loading was needed or attempted.
	PreconditionZeKernel
	// PreconditionNotLinux means the host is not Linux, so module loading does
	// not apply.
	PreconditionNotLinux
	// PreconditionIdentityUnknown means /proc/sys/kernel/osrelease was empty
	// or unreadable, so kernel identity could not be determined.
	PreconditionIdentityUnknown
	// PreconditionDisabledByConfig means environment daemon load-kernel-modules
	// (or ze.daemon.load-kernel-modules) is false.
	PreconditionDisabledByConfig
	// PreconditionNoCapability means the process lacks effective CAP_SYS_MODULE.
	PreconditionNoCapability
	// PreconditionModulesDisabled means /proc/sys/kernel/modules_disabled is 1.
	PreconditionModulesDisabled
	// PreconditionModulesDisabledUnknown means /proc/sys/kernel/modules_disabled
	// was unreadable or held a value other than 0 or 1.
	PreconditionModulesDisabledUnknown
	// PreconditionNoModulesDir means /lib/modules/<release>/ does not exist.
	PreconditionNoModulesDir
	// PreconditionNoModprobe means the path in /proc/sys/kernel/modprobe does
	// not exist or is not executable.
	PreconditionNoModprobe
)

// String returns the human-readable name of p.
func (p LoadPrecondition) String() string {
	switch p {
	case PreconditionUnspecified:
		return unspecifiedLabel
	case PreconditionOK:
		return "ok"
	case PreconditionZeKernel:
		return "ze-kernel"
	case PreconditionNotLinux:
		return "not-linux"
	case PreconditionIdentityUnknown:
		return "identity-unknown"
	case PreconditionDisabledByConfig:
		return "disabled-by-config"
	case PreconditionNoCapability:
		return "no-capability"
	case PreconditionModulesDisabled:
		return "modules-disabled"
	case PreconditionModulesDisabledUnknown:
		return "modules-disabled-unknown"
	case PreconditionNoModulesDir:
		return "no-modules-dir"
	case PreconditionNoModprobe:
		return "no-modprobe"
	default:
		panic("BUG: invalid kernel module load precondition")
	}
}

// ModuleStatus is the outcome for one module declared by an in-use capability.
type ModuleStatus uint8

const (
	// ModuleStatusUnspecified is the zero value.
	ModuleStatusUnspecified ModuleStatus = iota
	// ModuleStatusPresent means the module was already in /proc/modules or
	// modules.builtin, so modprobe was not run.
	ModuleStatusPresent
	// ModuleStatusLoaded means modprobe loaded the module successfully.
	ModuleStatusLoaded
	// ModuleStatusFailed means modprobe exited non-zero.
	ModuleStatusFailed
	// ModuleStatusTimedOut means modprobe exceeded its execution bound.
	ModuleStatusTimedOut
	// ModuleStatusNotAttempted means a loader precondition prevented modprobe
	// from running.
	ModuleStatusNotAttempted
)

// String returns the human-readable name of s.
func (s ModuleStatus) String() string {
	switch s {
	case ModuleStatusUnspecified:
		return unspecifiedLabel
	case ModuleStatusPresent:
		return "present"
	case ModuleStatusLoaded:
		return "loaded"
	case ModuleStatusFailed:
		return "failed"
	case ModuleStatusTimedOut:
		return "timed-out"
	case ModuleStatusNotAttempted:
		return "not-attempted"
	default:
		panic("BUG: invalid kernel module load status")
	}
}

// ModuleOutcome records the loader's result for a single kernel module.
type ModuleOutcome struct {
	Module     string
	Subsystems []string
	ConfigLeaf string
	Status     ModuleStatus
	Stderr     string
	Err        string
}

// LoadRecord captures one run of the vendor-kernel module loader.
type LoadRecord struct {
	KernelRelease      string
	KernelIdentity     kernelrelease.Identity
	VendorFamily       string
	VendorID           string
	ModprobePath       string
	Precondition       LoadPrecondition
	PreconditionReason string
	Outcomes           []ModuleOutcome
}

// Clone returns a deep copy of r, or nil when r is nil.
func (r *LoadRecord) Clone() *LoadRecord {
	if r == nil {
		return nil
	}
	cp := *r
	if len(r.Outcomes) > 0 {
		cp.Outcomes = make([]ModuleOutcome, len(r.Outcomes))
		for i := range r.Outcomes {
			out := r.Outcomes[i]
			if len(out.Subsystems) > 0 {
				out.Subsystems = append([]string(nil), out.Subsystems...)
			}
			cp.Outcomes[i] = out
		}
	}
	return &cp
}

var startLoadRecordState = struct {
	sync.Mutex
	record *LoadRecord
}{}

// SetStartLoadRecord publishes a defensive copy of rec as the process's
// start-time module load record. Passing nil clears the record. Safe for
// concurrent use.
func SetStartLoadRecord(rec *LoadRecord) {
	cloned := rec.Clone()
	startLoadRecordState.Lock()
	startLoadRecordState.record = cloned
	startLoadRecordState.Unlock()
}

// StartLoadRecord returns a defensive copy of the published start-time module
// load record, or nil when none has been published. Safe for concurrent use.
func StartLoadRecord() *LoadRecord {
	startLoadRecordState.Lock()
	cloned := startLoadRecordState.record.Clone()
	startLoadRecordState.Unlock()
	return cloned
}

// ResetStartLoadRecordForTest clears the published start-time module load
// record. Test use only.
func ResetStartLoadRecordForTest() {
	SetStartLoadRecord(nil)
}
