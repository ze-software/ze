// Design: docs/architecture/iface/management.md -- which commits change the network instances
// Related: instance_config.go -- parseInstances, which reads the `network` section
// Related: register.go -- the start and the verify that ask these

package iface

import (
	"slices"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// concernsInterfaces reports whether a commit that delivers sections has work for this
// component. Without an `interface` section it has when the commit brings a named network
// instance, or takes away one of running.
func concernsInterfaces(sections []sdk.ConfigSection, running *ifaceConfig) (bool, error) {
	if carriesInterfaceSection(sections) {
		return true, nil
	}
	instances, delivered, err := parseInstances(sections)
	if err != nil {
		return false, err
	}
	if !delivered {
		return false, nil
	}
	return len(instances.Named()) > 0 || running.hasInstances(), nil
}

// refuseInstanceBackend refuses the named instances of cfg when its backend cannot hold
// them, and in a commit that changes the backend too: place-interfaces would make them with
// the backend that goes. running is nil when no config runs.
func (cfg *ifaceConfig) refuseInstanceBackend(running *ifaceConfig) error {
	if !cfg.hasInstances() {
		return nil
	}
	instance := cfg.Instances.Named()[0].Name
	if cfg.Backend == vppBackendName {
		return instancesUnsupported(instance)
	}
	if running == nil {
		return nil
	}
	if cfg.Backend == running.Backend {
		return nil
	}
	var problem, fix textbuf.Buffer
	problem.Str("network instance ").Str(instance).Str(": this commit also changes the interface backend to ").Str(cfg.Backend)
	fix.Str("set interface backend ").Str(cfg.Backend)
	return opererr.New(problem.String(),
		"the instance needs the new backend before its interfaces move, so change the backend first, in a commit without a named instance",
		fix.String())
}

// placedByConfigure reports whether the configure operation alone places the interfaces of cfg:
// its instances need a backend that running does not have. The instances of running go with the
// backend that has them, in an operation of their own.
func (cfg *ifaceConfig) placedByConfigure(running *ifaceConfig) bool {
	return cfg.hasInstances() && running.Backend != cfg.Backend
}

// verifyWithoutInterfaces judges a config that has no `interface` section. The only thing
// in it for this component is a named network instance.
func verifyWithoutInterfaces(sections []sdk.ConfigSection) error {
	concerned, err := concernsInterfaces(sections, nil)
	if err != nil {
		return err
	}
	if !concerned {
		return nil
	}
	cfg, err := parseAndVerifyIfaceSections(sections)
	if err != nil {
		return err
	}
	return cfg.refuseInstanceBackend(nil)
}

func carriesNetworkSection(sections []sdk.ConfigSection) bool {
	return slices.ContainsFunc(sections, func(s sdk.ConfigSection) bool { return s.Root == networkinstance.ConfigRoot })
}

func (cfg *ifaceConfig) hasInstances() bool {
	return cfg != nil && len(cfg.Instances.Named()) > 0
}

// keepUndeliveredInstances gives cfg the instances of running when the commit delivers no
// `network` section, because such a commit does not change them.
func (cfg *ifaceConfig) keepUndeliveredInstances(sections []sdk.ConfigSection, running *ifaceConfig) {
	if !carriesNetworkSection(sections) && running != nil {
		cfg.Instances = running.Instances
	}
}

// nothingToConfigure reports whether a start with no interface backend has nothing for one
// to do: the `network` block started this component, it has no named instance, and there is
// no `interface` section.
func nothingToConfigure(sections []sdk.ConfigSection, cfg *ifaceConfig) bool {
	return carriesNetworkSection(sections) && !carriesInterfaceSection(sections) && !cfg.hasInstances()
}
