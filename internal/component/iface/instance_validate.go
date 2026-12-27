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

// refuseInstanceBackend refuses the named instances of cfg when a commit changes the
// interface backend too: place-interfaces would make them with the backend that goes.
// running is nil when no config runs.
func (cfg *ifaceConfig) refuseInstanceBackend(running *ifaceConfig) error {
	if !cfg.hasInstances() {
		return nil
	}
	if running == nil {
		return nil
	}
	if cfg.Backend == running.Backend {
		return nil
	}
	instance := cfg.Instances.Named()[0].Name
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

// lostInstance reports whether a named instance of cfg has no VRF device with its name and its
// table in the kernel: somebody deleted the device by hand, or another one has the name. Then
// place-interfaces makes it again, or refuses the commit for a device that Ze did not make. A
// config with no named instance asks the kernel nothing.
//
// It answers an error when nothing lists the VRF devices: no answer is not an absent device.
func (cfg *ifaceConfig) lostInstance(b Backend) (bool, error) {
	if !cfg.hasInstances() {
		return false, nil
	}
	named := cfg.Instances.Named()
	if b == nil {
		return false, instanceDevicesUnread(named[0].Name, nil, "no interface backend is loaded", fixInstanceRestart)
	}
	if tb, ok := b.(TableInstanceBackend); ok {
		tables, err := tb.ListInstanceTables()
		if err != nil {
			return false, instanceDevicesUnread(named[0].Name, err, "the list of the VPP FIB tables failed", fixListVRF)
		}
		have4 := make(map[uint32]bool, len(tables))
		have6 := make(map[uint32]bool, len(tables))
		for i := range tables {
			if tables[i].IsIP6 {
				have6[tables[i].TableID] = true
			} else {
				have4[tables[i].TableID] = true
			}
		}
		return slices.ContainsFunc(named, func(instance networkinstance.Instance) bool {
			return !have4[instance.TableID] || !have6[instance.TableID]
		}), nil
	}
	kernel, capable := b.(InstanceBackend)
	if !capable {
		return false, instancesUnsupported(named[0].Name)
	}
	devices, err := kernel.ListInstanceDevices()
	if err != nil {
		return false, instanceDevicesUnread(named[0].Name, err, "the list of the VRF devices failed", fixListVRF)
	}
	tables := make(map[string]uint32, len(devices))
	for i := range devices {
		tables[devices[i].Name] = devices[i].Table
	}
	return slices.ContainsFunc(named, func(instance networkinstance.Instance) bool {
		return tables[instance.Name] != instance.TableID // An absent device has 0, which is the table of no instance.
	}), nil
}

// lostInstanceOnReturn is lostInstance for an earlier config that comes back, which the look
// must never refuse. With no answer, or with a device in the way that place-interfaces would
// refuse, it answers false and warns.
func (cfg *ifaceConfig) lostInstanceOnReturn(b Backend) bool {
	lost, err := cfg.lostInstance(b)
	if lost {
		err = cfg.refusedDevice(b)
	}
	// refuse-by-default: guards decomposeIfaceOperations -- a return is never refused here, and the warning carries the error
	if err != nil {
		reportLostInstanceKept(err)
		return false
	}
	return lost
}

// instanceDevicesUnread refuses a commit whose plan needs the VRF devices. reason says why
// nothing listed them, and cause is the evidence, or nil.
func instanceDevicesUnread(instance string, cause error, reason, fix string) error {
	var problem, why textbuf.Buffer
	problem.Str("network instance ").Str(instance).Str(": Ze cannot tell whether its VRF device is there")
	why.Str("a commit first makes a VRF device again that somebody deleted, and ").Str(reason)
	return opererr.Wrap(cause, problem.String(), why.String(), fix)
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
