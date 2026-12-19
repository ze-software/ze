//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: probe_module_linux.go -- reading the running kernel's configuration

package kernelcap

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// MustRegisterModule keeps the probe and loader on the same module and symbol.
// The plugin that owns the feature supplies the configuration predicate.
func MustRegisterModule(subsystem, component, symbol, module, leaf string, inUse func(*config.Tree) bool) {
	spec := ModuleProbeSpec{Module: module, Config: symbol}
	c := requirement(subsystem, component, symbol, leaf, inUse)
	c.ModuleSource = SourceModules
	c.Modules = []string{module}
	c.Probe = func() Result { return ProbeModules(spec) }
	registerRequirement(c)
}

// MustRegisterOption enrolls a Kconfig option with no independent module.
// Prefer a behavioral probe when the feature has a reliable one.
func MustRegisterOption(subsystem, component, symbol, leaf string, inUse func(*config.Tree) bool) {
	c := requirement(subsystem, component, symbol, leaf, inUse)
	c.ModuleSource = SourceBuiltIn
	c.Probe = func() Result { return probeOption(symbol) }
	registerRequirement(c)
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

func requirement(subsystem, component, symbol, leaf string, inUse func(*config.Tree) bool) Capability {
	return Capability{
		Subsystem: subsystem, Component: component, Kernel: symbol, ConfigLeaf: leaf,
		CodeAbsent:  "doctor-" + subsystem + "-unavailable",
		CodeUnknown: "doctor-" + subsystem + "-unknown",
		Order:       780, InUse: inUse,
	}
}

func registerRequirement(c Capability) {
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
