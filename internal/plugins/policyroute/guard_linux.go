// Design: docs/architecture/policyroute/policy-routing.md -- the addresses a guard leaves alone
// Related: guard.go -- guardKernel, which this implements

package policyroute

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/google/nftables"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// instanceAddresses reads the members and their addresses from the kernel, so those that a
// PPPoE session or the kernel itself gave are in. A VRF device without Ze's mark is no
// instance.
func (rm *linuxRuleManager) instanceAddresses(instance string) ([]netip.Addr, error) {
	links, err := nldump.Complete(rm.handle.LinkList)
	if err != nil {
		return nil, fmt.Errorf("list the interfaces: %w", err)
	}
	device := 0
	for _, link := range links {
		ours := link.Type() == instanceDeviceKind && strings.HasPrefix(link.Attrs().Alias, vrfnet.OwnedAliasPrefix)
		if ours && link.Attrs().Name == instance {
			device = link.Attrs().Index
		}
	}
	if device == 0 {
		return nil, nil
	}
	// The VRF device can have addresses of its own, and they are the router's too.
	members := map[int]bool{device: true}
	for _, link := range links {
		if link.Attrs().MasterIndex == device {
			members[link.Attrs().Index] = true
		}
	}
	entries, err := nldump.Complete(func() ([]netlink.Addr, error) { return rm.handle.AddrList(nil, netlink.FAMILY_ALL) })
	if err != nil {
		return nil, fmt.Errorf("list the interface addresses: %w", err)
	}
	var addresses []netip.Addr
	for i := range entries {
		if !members[entries[i].LinkIndex] {
			continue
		}
		address, ok := netip.AddrFromSlice(entries[i].IP)
		if !ok {
			continue
		}
		length, _ := entries[i].Mask.Size()
		addresses = append(addresses, routerAddresses(netip.PrefixFrom(address.Unmap(), length))...)
		// An address can have a broadcast address that its prefix does not give.
		if broadcast, ok := netip.AddrFromSlice(entries[i].Broadcast.To4()); ok {
			addresses = append(addresses, broadcast)
		}
	}
	return addresses, nil
}

// syncGuardSet reads the set and writes what differs, in one transaction.
func (rm *linuxRuleManager) syncGuardSet(set firewall.Set) error {
	conn, err := openNftables()
	if err != nil {
		return err
	}
	held, err := conn.GetSetByName(&nftables.Table{Family: nftables.TableFamilyINet, Name: policyRoutingTable}, set.Name)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find the set: %w", err)
	}
	elements, err := conn.GetSetElements(held)
	if err != nil {
		return fmt.Errorf("read the set: %w", err)
	}
	extra := make(map[string]bool, len(elements))
	for _, element := range elements {
		extra[string(element.Key)] = true
	}
	var add, remove []nftables.SetElement
	for _, element := range set.Elements {
		address, err := netip.ParseAddr(element.Value)
		if err != nil {
			return fmt.Errorf("element %q: %w", element.Value, err)
		}
		key := address.AsSlice()
		if extra[string(key)] {
			delete(extra, string(key))
			continue
		}
		add = append(add, nftables.SetElement{Key: key})
	}
	for key := range extra {
		remove = append(remove, nftables.SetElement{Key: []byte(key)})
	}
	if len(add) > 0 {
		if err := conn.SetAddElements(held, add); err != nil {
			return fmt.Errorf("add addresses: %w", err)
		}
	}
	if len(remove) > 0 {
		if err := conn.SetDeleteElements(held, remove); err != nil {
			return fmt.Errorf("delete addresses: %w", err)
		}
	}
	if len(add)+len(remove) == 0 {
		return nil
	}
	if err := conn.Flush(); err != nil {
		return fmt.Errorf("change the set: %w", err)
	}
	return nil
}
