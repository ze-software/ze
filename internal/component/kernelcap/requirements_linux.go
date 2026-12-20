//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: probe_module_linux.go -- reading the running kernel's configuration

package kernelcap

import (
	"errors"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// requirementOrder places every requirement enrolled here among the doctor's
// post-config checks.
const requirementOrder = 780

// MustRegisterModule enrolls c, a feature that needs the one kernel module
// c.Modules names, and keeps the probe and the loader on that module and
// c.Kernel. The owner writes c as a Capability literal carrying Subsystem,
// Component, Kernel, Modules, ConfigLeaf, CodeAbsent, CodeUnknown and InUse,
// so each code is spelled where a reader and the doctor-coverage gate find it
// (docs/architecture/doctor-and-health-checks.md, "Every problem site names a
// doctor code"). ModuleSource, Probe and Order are set here.
func MustRegisterModule(c Capability) {
	if len(c.Modules) != 1 {
		panic("BUG: kernelcap: MustRegisterModule needs exactly one module for " + c.Subsystem)
	}
	spec := ModuleProbeSpec{Module: c.Modules[0], Config: c.Kernel}
	refuseRequirementOwnedFields(c)
	c.ModuleSource = SourceModules
	c.Probe = func() Result { return ProbeModules(spec) }
	registerRequirement(c)
}

// MustRegisterOption enrolls c, a Kconfig option with no independent module,
// written as MustRegisterModule describes but with no Modules. Prefer a
// behavioral probe when the feature has a reliable one.
func MustRegisterOption(c Capability) {
	if len(c.Modules) != 0 {
		panic("BUG: kernelcap: MustRegisterOption takes no module for " + c.Subsystem + "; use MustRegisterModule")
	}
	refuseRequirementOwnedFields(c)
	symbol := c.Kernel
	c.ModuleSource = SourceBuiltIn
	c.Probe = func() Result { return probeOption(symbol) }
	registerRequirement(c)
}

// refuseRequirementOwnedFields panics when the owner set a field the
// requirement registration sets, which it would otherwise overwrite in silence.
func refuseRequirementOwnedFields(c Capability) {
	if c.ModuleSource != SourceUnspecified {
		panic("BUG: kernelcap: " + c.Subsystem + " sets ModuleSource, which the requirement registration owns")
	}
	if c.Probe != nil {
		panic("BUG: kernelcap: " + c.Subsystem + " sets Probe, which the requirement registration owns")
	}
	if c.Order != 0 {
		panic("BUG: kernelcap: " + c.Subsystem + " sets Order, which the requirement registration owns")
	}
}

func probeOption(symbol string) Result {
	values, err := moduleProbeReadConfigGz(ProcPath("config.gz"))
	if err != nil {
		return Result{State: StateUnknown, Reason: err}
	}
	// Family switches can be tristate when their parent is modular. The
	// parent has its own module probe and must actually be available.
	switch values[symbol] {
	case "y", "m":
		return Result{State: StatePresent}
	}
	return Result{State: StateAbsent, Reason: errors.New(symbol + " is not enabled in the running kernel")}
}

// registerRequirement registers the explanation of c's two codes, then c.
func registerRequirement(c Capability) {
	c.Order = requirementOrder
	fix := "Boot a kernel with " + c.Kernel + " enabled."
	if c.ModuleSource == SourceModules {
		fix = "Load " + c.Modules[0] + " or boot a kernel with " + c.Kernel + " built in."
	}
	for _, meta := range []diagnostic.CodeMeta{
		{
			Code: c.CodeAbsent, Title: c.Subsystem + " kernel support unavailable",
			Description:  c.ConfigLeaf + " requires " + c.Kernel + ". " + fix,
			RelatedCodes: []string{c.CodeUnknown},
		},
		{
			Code: c.CodeUnknown, Title: c.Subsystem + " kernel support could not be verified",
			Description:  "Ze could not verify " + c.Kernel + " for " + c.ConfigLeaf + ". Check the probe error in ze doctor.",
			RelatedCodes: []string{c.CodeAbsent},
		},
	} {
		meta.HostVerdict = true
		meta.Examples = []string{"ze doctor", "ze show diagnostic " + meta.Code}
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: kernelcap: register diagnostic: " + err.Error())
		}
	}
	MustRegister(c)
}
