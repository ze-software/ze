// Design: docs/features/interfaces.md -- Bus Topics: the address events of the network instances
// Overview: monitor_linux.go -- monitor, whose run goroutine calls everything here
// Related: instance_use_linux.go -- tableOf, which reads Ze's mark on a VRF device

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"

	"github.com/vishvananda/netlink"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

// heldAddress is one address the monitor announced and has not withdrawn.
type heldAddress struct {
	addrEventPayload
	// table is the route table of the network instance the address was announced
	// in, 0 for the default instance.
	table uint32
}

// emitAddr announces or withdraws one address under the names of its instance.
func (m *monitor) emitAddr(added bool, held heldAddress) {
	if held.table == 0 {
		m.emit(addrUpdateToEventType(added), held.addrEventPayload)
		return
	}
	event := ifaceevents.EventInstanceAddrRemoved
	if added {
		event = ifaceevents.EventInstanceAddrAdded
	}
	m.emit(event, ifaceevents.InstanceAddrPayload{AddrPayload: held.addrEventPayload, TableID: held.table})
}

// recordLinkPlace keeps what one link message, or the listing at the start, says
// about the instances: whether the link is the device of one, and its master.
func (m *monitor) recordLinkPlace(link netlink.Link) {
	attrs := link.Attrs()
	if table, isInstance := m.use.tableOf(link); isInstance {
		m.instances[attrs.Index] = table
	} else {
		delete(m.instances, attrs.Index)
	}
	if attrs.MasterIndex == 0 {
		delete(m.masters, attrs.Index)
		return
	}
	m.masters[attrs.Index] = attrs.MasterIndex
}

// toldTable answers the table of the instance the link messages read so far place
// index in, 0 for the default instance.
func (m *monitor) toldTable(index int) uint32 {
	if table, isDevice := m.instances[index]; isDevice {
		return table
	}
	return m.instances[m.masters[index]]
}

// lastTable answers the table an address was last known to be in: the one it is
// announced in, which a lookup can have placed later than any link message read so far,
// or else the one the link messages place its interface in.
func (m *monitor) lastTable(key addressKey) uint32 {
	if held, isHeld := m.addresses[key]; isHeld {
		return held.table
	}
	return m.toldTable(key.index)
}

// readLinkPlace asks the kernel for the link and the table of the instance it is in
// now, 0 for the default instance. A master the link messages gave as the device of an
// instance is not asked for, because the table of a VRF device never changes.
//
// When only the lookup of the master fails, the link comes with the error, so the caller
// still knows what the interface is called. The table is then no answer.
func (m *monitor) readLinkPlace(index int) (netlink.Link, uint32, error) {
	link, err := m.linkByIndex(index)
	if err != nil {
		return nil, 0, err
	}
	if table, isDevice := m.use.tableOf(link); isDevice {
		return link, table, nil
	}
	masterIndex := link.Attrs().MasterIndex
	if masterIndex == 0 {
		return link, 0, nil
	}
	if table, isInstance := m.instances[masterIndex]; isInstance {
		return link, table, nil
	}
	master, err := m.linkByIndex(masterIndex)
	if err != nil {
		// A master deleted between the two reads has released the link first.
		if _, gone := errors.AsType[netlink.LinkNotFoundError](err); gone {
			return link, 0, nil
		}
		return link, 0, fmt.Errorf("look up its master, interface index %d: %w", masterIndex, err)
	}
	table, _ := m.use.tableOf(master)
	return link, table, nil
}

// followLink announces again each held address of a link whose name or instance a
// link message changed: the kernel sends no address message for either. The old
// identity is withdrawn before the new one is announced and retained.
//
// A link message can be older than the kernel read that placed the address, because
// the two arrive on two sockets. So a message that disagrees with a held address is
// checked against the kernel, and an address already in its place is left alone.
func (m *monitor) followLink(index int, name string) {
	parent, unit, _ := resolveVLANUnit(name)
	table := m.toldTable(index)
	if m.placeDoubtful(index, table) {
		_, current, err := m.readLinkPlace(index)
		if err == nil {
			table = current
		} else if _, gone := errors.AsType[netlink.LinkNotFoundError](err); gone {
			// Its RTM_DELLINK follows, and withdraws each address where it is.
			return
		}
		// After any other failure the message is the latest word of the kernel,
		// and a newer message corrects it.
	}
	for key, held := range m.addresses {
		if key.index != index {
			continue
		}
		next := held
		next.Name = parent
		next.Unit = unit
		next.table = table
		if next == held {
			continue
		}
		m.addresses[key] = next
		m.emitAddr(false, held)
		m.emitAddr(true, next)
	}
}

// placeDoubtful reports whether the kernel must say where the held addresses of index
// are, because table, the one the link messages give, may be wrong. It may be when an
// address is held in another table. It may be too when no link message and no listing told
// of the master: it was there before the monitor, and the listing at the start failed.
func (m *monitor) placeDoubtful(index int, table uint32) bool {
	untold := false
	if master, hasMaster := m.masters[index]; hasMaster {
		_, told := m.cachedLinkName(master)
		untold = !told
	}
	for key, held := range m.addresses {
		if key.index != index {
			continue
		}
		if untold {
			return true
		}
		if held.table != table {
			return true
		}
	}
	return false
}

// followMembers places again the held addresses of each member of a VRF device that
// gained or lost Ze's mark, since its members get no message of their own.
func (m *monitor) followMembers(device int) {
	for index, master := range m.masters {
		if master != device {
			continue
		}
		if name, cached := m.cachedLinkName(index); cached {
			m.followLink(index, name)
		}
	}
}
