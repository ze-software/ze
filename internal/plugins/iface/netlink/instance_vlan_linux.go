// Design: docs/architecture/iface/management.md -- a VLAN that stays down when its parent goes up
// Related: instance_linux.go -- the other writes about the members of a network instance
// Related: manage_linux.go -- UpdateVLANQoSMap, the other change of a VLAN that is there

//go:build linux

package ifacenetlink

import (
	"fmt"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
)

// SetVLANLoose changes VLAN_FLAG_LOOSE_BINDING alone (iface.InstanceBackend contract). The
// kernel changes only the flags that the mask of the message names, and reads this one each
// time the parent goes up or down (vlan_device_event, and vlan_dev_work since Linux 7.3), so
// the VLAN can be up or down here.
func (b *netlinkBackend) SetVLANLoose(vlan string, loose bool) error {
	if err := iface.ValidateIfaceName(vlan); err != nil {
		return fmt.Errorf("bind VLAN %q to its parent: %w", vlan, err)
	}
	qosMapMu.Lock() // It also guards nativeVLANs.
	defer qosMapMu.Unlock()

	link, err := netlink.LinkByName(vlan)
	if err != nil {
		return fmt.Errorf("bind VLAN %q to its parent: %w", vlan, linkLookupError(err))
	}
	if err := b.nativeVLANs.legacyTargetLocked(link); err != nil {
		return err
	}
	installed, isVLAN := link.(*netlink.Vlan)
	if !isVLAN {
		return fmt.Errorf("bind VLAN %q to its parent: it is of type %s", vlan, link.Type())
	}
	if installed.LooseBinding != nil && *installed.LooseBinding == loose {
		return nil
	}
	// As in UpdateVLANQoSMap, no other field of the link reaches the kernel.
	modify := &netlink.Vlan{
		Index:        installed.Attrs().Index,
		Name:         installed.Attrs().Name,
		TxQLen:       -1,
		VlanId:       installed.VlanId,
		LooseBinding: &loose,
	}
	if err := netlink.LinkModify(modify); err != nil {
		return fmt.Errorf("bind VLAN %q to its parent: %w", vlan, err)
	}
	return nil
}
