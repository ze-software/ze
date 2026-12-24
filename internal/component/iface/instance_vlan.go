// Design: docs/architecture/iface/management.md -- a VLAN of somebody else that leaves an instance
// Related: instance_moves.go -- releaseMembers, which makes such a VLAN loose
// Related: instance_undo.go -- the undo of a config that took one
// Related: config_apply.go -- applyConfigPass, which calls tightenVLANs

package iface

import (
	"errors"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// isRetired reports whether link is a VLAN as Ze leaves one that has no place: down, and loose
// so that its parent does not set it up. The state itself is the mark, so it holds after a
// restart. A loose VLAN that is up is the choice of an operator.
func isRetired(link *InterfaceInfo) bool {
	return link.LooseBinding && link.AdminState == AdminStateDown
}

// setVLANLoose is SetVLANLoose for a caller with a Backend. A VLAN that is gone is no failure,
// and a backend that holds no instance never made one loose.
func setVLANLoose(b Backend, vlan string, loose bool) error {
	kernel, capable := b.(InstanceBackend)
	// refuse-by-default: guards tightenVLANs and configUndo.clear -- nothing is loose here
	if !capable {
		return nil
	}
	if err := kernel.SetVLANLoose(vlan, loose); !errors.Is(err, ErrInterfaceNotFound) {
		return err
	}
	return nil
}

// tightenVLANs makes each retired VLAN that cfg takes follow its parent again. It MUST run
// before the apply sets the interfaces up, and after placeInterfaces.
func tightenVLANs(cfg *ifaceConfig, infos []InterfaceInfo, devices map[string]string, b Backend, journal *sdk.Journal) error {
	taken := map[string]bool{}
	for _, known := range cfg.interfaceDevices(devices) {
		if !known.Disabled {
			taken[known.Device] = true
		}
	}
	for i := range infos {
		vlan := infos[i].Name
		if !taken[vlan] {
			continue
		}
		if !isRetired(&infos[i]) {
			continue
		}
		if err := applyBackendStep(b, journal,
			func() error { return setVLANLoose(b, vlan, false) },
			func() error { return setVLANLoose(b, vlan, true) },
		); err != nil {
			return err
		}
	}
	return nil
}
