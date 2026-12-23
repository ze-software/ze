// Design: docs/features/interfaces.md -- Bond interface management
// Overview: ifacenetlink.go -- package hub
// Related: bond_rtnetlink_linux.go -- raw rtnetlink bond attribute encoding and decoding

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
)

// CreateBond makes the bond and leaves it down: the caller sets it up once it has its
// members.
func (b *netlinkBackend) CreateBond(spec iface.BondSpec) error {
	return b.createBond(spec, nil)
}

func (b *netlinkBackend) createBond(spec iface.BondSpec, place placement) error {
	if err := iface.ValidateIfaceName(spec.Name); err != nil {
		return fmt.Errorf("bond create: %w", err)
	}
	bond := buildNetlinkBond(spec)
	if err := netlink.LinkAdd(bond); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return fmt.Errorf("iface: bond %q: %w", spec.Name, iface.ErrInterfaceExists)
		}
		return fmt.Errorf("iface: create bond %q: %w", spec.Name, err)
	}
	if err := place.join(bond); err != nil {
		if delErr := netlink.LinkDel(bond); delErr != nil {
			err = errors.Join(err, fmt.Errorf("delete it again: %w", delErr))
		}
		return fmt.Errorf("iface: create bond %q: %w", spec.Name, err)
	}
	if spec.Mode != iface.BondMode8023AD {
		return nil
	}
	created, err := netlink.LinkByName(spec.Name)
	if err != nil {
		return fmt.Errorf("iface: read created bond %q: %w", spec.Name, err)
	}
	lacpMode := spec.LACPMode
	if lacpMode == iface.BondLACPModeUnspecified {
		lacpMode = iface.BondLACPModeActive
	}
	if err := setBondLACPActive(spec.Name, created.Attrs().Index, lacpMode); err != nil {
		// Exact-or-reject: remove the newly created bond so a kernel refusing
		// IFLA_BOND_AD_LACP_ACTIVE never leaves an unconfigured bond behind.
		if delErr := netlink.LinkDel(created); delErr != nil {
			logger().Warn("iface: failed to remove bond after LACP active refusal", "bond", spec.Name, "err", delErr, "code", codeDoctorBondUnavailable)
		}
		return err
	}
	return nil
}

func (b *netlinkBackend) UpdateBond(spec iface.BondSpec) error {
	if err := iface.ValidateIfaceName(spec.Name); err != nil {
		return fmt.Errorf("bond update: %w", err)
	}
	link, err := netlink.LinkByName(spec.Name)
	if err != nil {
		return fmt.Errorf("iface: bond %q not found: %w", spec.Name, err)
	}
	if link.Type() != linkTypeBond {
		return fmt.Errorf("iface: %q is not a bond (type %q)", spec.Name, link.Type())
	}

	var current *bondLinkAttrs
	snap, snapErr := b.counters.snapshot(spec.Name)
	if snapErr != nil {
		logger().Warn("iface: could not read current bond attrs before update; sending full desired spec", "bond", spec.Name, "err", snapErr, "code", iface.CodeDoctorIfaceStateUnread)
	} else if len(snap) == 1 {
		current = snap[0].bond
	}

	primaryIndex := 0
	if spec.Mode == iface.BondModeActiveBackup && spec.Primary != "" {
		primaryLink, pErr := netlink.LinkByName(spec.Primary)
		if pErr != nil {
			return fmt.Errorf("iface: bond %q primary member %q not found: %w", spec.Name, spec.Primary, pErr)
		}
		primaryIndex = primaryLink.Attrs().Index
	}

	req, hasAttrs := bondUpdateRequest(link.Attrs().Index, spec, primaryIndex, current)
	if hasAttrs {
		if _, err := req.Execute(unix.NETLINK_ROUTE, 0); err != nil {
			return fmt.Errorf("iface: update bond %q: %w", spec.Name, err)
		}
	}

	if spec.Mode != iface.BondMode8023AD {
		return nil
	}
	wantLACPMode := spec.LACPMode
	if wantLACPMode == iface.BondLACPModeUnspecified {
		wantLACPMode = iface.BondLACPModeActive
	}
	if current != nil && current.hasLACPActive && current.lacpMode == wantLACPMode {
		return nil
	}
	return setBondLACPActive(spec.Name, link.Attrs().Index, wantLACPMode)
}

func (b *netlinkBackend) BondAddMember(bondName, portName string, _ iface.BondSpec) error {
	if err := iface.ValidateIfaceName(bondName); err != nil {
		return fmt.Errorf("bond add member: bond: %w", err)
	}
	if err := iface.ValidateIfaceName(portName); err != nil {
		return fmt.Errorf("bond add member: port: %w", err)
	}
	bond, err := netlink.LinkByName(bondName)
	if err != nil {
		return fmt.Errorf("iface: bond %q not found: %w", bondName, err)
	}
	if bond.Type() != linkTypeBond {
		return fmt.Errorf("iface: %q is not a bond (type %q)", bondName, bond.Type())
	}
	port, err := netlink.LinkByName(portName)
	if err != nil {
		return fmt.Errorf("iface: bond member %q not found: %w", portName, err)
	}
	// Bring the member admin-down before enslaving so dev_close flushes any
	// existing fe80::/64 address and bond_enslave sets IFF_NO_ADDRCONF.
	if err := netlink.LinkSetDown(port); err != nil {
		return fmt.Errorf("iface: set bond member %q down before enslave: %w", portName, err)
	}
	if err := netlink.LinkSetMaster(port, bond); err != nil {
		return fmt.Errorf("iface: add member %q to bond %q: %w", portName, bondName, err)
	}
	return nil
}

func (b *netlinkBackend) BondDelMember(portName string) error {
	if err := iface.ValidateIfaceName(portName); err != nil {
		return fmt.Errorf("bond del member: %w", err)
	}
	port, err := netlink.LinkByName(portName)
	if err != nil {
		return fmt.Errorf("iface: bond member %q not found: %w", portName, err)
	}
	if err := netlink.LinkSetNoMaster(port); err != nil {
		return fmt.Errorf("iface: remove member %q from bond: %w", portName, err)
	}
	return nil
}

func buildNetlinkBond(spec iface.BondSpec) *netlink.Bond {
	bond := netlink.NewLinkBond(netlink.LinkAttrs{Name: spec.Name})
	if mode, ok := bondModeToNetlink(spec.Mode); ok {
		bond.Mode = mode
	}
	if spec.Mode == iface.BondMode8023AD || spec.Mode == iface.BondModeBalanceXOR {
		if policy, ok := bondHashPolicyToNetlink(spec.HashPolicy); ok {
			bond.XmitHashPolicy = policy
		}
	}
	bond.MinLinks = int(spec.MinLinks)
	bond.Miimon = int(spec.Miimon)
	if spec.Miimon > 0 || spec.UpDelaySet {
		bond.UpDelay = int(spec.UpDelay)
	}
	if spec.Miimon > 0 || spec.DownDelaySet {
		bond.DownDelay = int(spec.DownDelay)
	}
	if spec.Mode == iface.BondModeActiveBackup {
		if reselect, ok := bondPrimaryReselectToNetlink(spec.PrimaryReselect); ok {
			bond.PrimaryReselect = reselect
		}
	}
	if fom, ok := bondFailOverMacToNetlink(spec.FailOverMac); ok {
		bond.FailOverMac = fom
	}
	if spec.Mode == iface.BondMode8023AD {
		if rate, ok := bondLACPRateToNetlink(spec.LACPRate); ok {
			bond.LacpRate = rate
		}
		if spec.LACPSystemPriority >= 1 {
			bond.AdActorSysPrio = int(spec.LACPSystemPriority)
		}
		if sel, ok := bondLACPSelectToNetlink(spec.LACPSelect); ok {
			bond.AdSelect = sel
		}
	}
	return bond
}

func setBondLACPActive(bondName string, index int, mode iface.BondLACPMode) error {
	_, err := bondSetLACPActiveRequest(index, mode).Execute(unix.NETLINK_ROUTE, 0)
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.EINVAL) {
		return lacpActiveUnsupportedError(bondName, mode, err)
	}
	if errors.Is(err, unix.EOPNOTSUPP) {
		return lacpActiveUnsupportedError(bondName, mode, err)
	}
	return fmt.Errorf("iface: set lacp mode %s on bond %q: %w", mode, bondName, err)
}

func lacpActiveUnsupportedError(bondName string, mode iface.BondLACPMode, err error) error {
	return opererr.Wrap(
		err,
		"interface bond "+bondName+" lacp mode "+mode.String()+" was refused by the kernel (IFLA_BOND_AD_LACP_ACTIVE)",
		"this host kernel does not support setting IEEE 802.3ad LACP active/passive mode over rtnetlink",
		"run a kernel supporting IFLA_BOND_AD_LACP_ACTIVE (such as Ze's runtime kernel) or remove lacp mode "+mode.String(),
	)
}
