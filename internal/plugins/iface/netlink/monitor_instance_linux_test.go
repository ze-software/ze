//go:build linux

// Design: docs/features/interfaces.md -- Bus Topics: the address events of the network instances
// Related: monitor_instance_linux.go -- followLink, readLinkPlace, emitAddr

package ifacenetlink

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

const (
	memberIndex = 9
	redIndex    = 20
	blueIndex   = 21
)

// instanceKernel is the link table the monitor under test asks.
type instanceKernel map[int]netlink.Link

func (k instanceKernel) linkByIndex(index int) (netlink.Link, error) {
	if link, ok := k[index]; ok {
		return link, nil
	}
	return nil, netlink.LinkNotFoundError{}
}

func vrfDevice(index int, name string, table uint32, alias string) netlink.Link {
	return &netlink.Vrf{Name: name, Index: index, Alias: alias, Table: table}
}

func memberLink(master int) netlink.Link {
	return &netlink.Dummy{Name: "member0", Index: memberIndex, MasterIndex: master}
}

// newInstanceMonitor answers a monitor over a kernel that holds red (table 1001) and
// blue (table 1003), and member0 with this master. The router has an instance in use, as
// the code that makes the VRF devices says before it makes the first.
func newInstanceMonitor(master int) (*monitor, *collectingEventBus, instanceKernel) {
	m, bus := newTestMonitor()
	kernel := instanceKernel{
		redIndex:    vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red"),
		blueIndex:   vrfDevice(blueIndex, "blue", 1003, vrfnet.OwnedAliasPrefix+"blue"),
		memberIndex: memberLink(master),
	}
	m.linkByIndex = kernel.linkByIndex
	m.linkAddresses = heldByKernel(m)
	m.use = testInstanceUse(true)
	return m, bus, kernel
}

// heldByKernel answers a kernel that still has every address m holds.
func heldByKernel(m *monitor) func(int) (map[netip.Prefix]bool, error) {
	return func(index int) (map[netip.Prefix]bool, error) {
		present := make(map[netip.Prefix]bool)
		for key := range m.addresses {
			if key.index == index {
				present[key.prefix] = true
			}
		}
		return present, nil
	}
}

func tellLink(m *monitor, messageType uint16, link netlink.Link) {
	m.handleLinkUpdate(netlink.LinkUpdate{Header: unix.NlMsghdr{Type: messageType}, Link: link})
}

// addressEvents answers each address event of the bus as "event address table", with
// table 0 for an event that names none.
func addressEvents(t *testing.T, events []emittedEvent) []string {
	t.Helper()
	var got []string
	for _, event := range events {
		if !strings.Contains(event.EventType, "addr-") {
			continue
		}
		raw, ok := event.Payload.(string)
		if !ok {
			t.Fatalf("%s payload = %T, want string", event.EventType, event.Payload)
		}
		var payload ifaceevents.InstanceAddrPayload
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Name != "member0" || payload.Index != memberIndex {
			t.Fatalf("%s names %s index %d, want member0 index %d", event.EventType, payload.Name, payload.Index, memberIndex)
		}
		got = append(got, event.EventType+" "+payload.Address+" "+strconv.FormatUint(uint64(payload.TableID), 10))
	}
	return got
}

func requireAddressEvents(t *testing.T, bus *collectingEventBus, want ...string) {
	t.Helper()
	if got := addressEvents(t, bus.snapshot()); !slices.Equal(got, want) {
		t.Fatalf("address events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-20 and AC-27: the old names never carry an
// address of a member, the new names carry its table, and a new master sends each held
// address as removed under the old table and added under the new one, once.
// PREVENTS: another reader of addr-added taking a member's address as the router's own,
// and a prefix left in the table an interface has moved out of.
// METHOD: the monitor's own handlers over a link table the test sets, with link messages
// delivered late, twice or not at all, since they come on another socket than addresses.
func TestAddressEventsOfMember(t *testing.T) {
	const address = "198.51.100.0"

	t.Run("the first announcement of a new member names its table", func(t *testing.T) {
		m, bus, _ := newInstanceMonitor(redIndex)
		// No link message was read yet: neither red nor the join is known.
		m.handleAddrUpdate(gatewayAddr())
		requireAddressEvents(t, bus, "instance-addr-added "+address+" 1001")

		// The messages then arrive in the order the kernel sent them, the first from
		// before the join. None moves the address.
		tellLink(m, unix.RTM_NEWLINK, vrfDevice(redIndex, "red", 1001, ""))
		tellLink(m, unix.RTM_NEWLINK, vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red"))
		tellLink(m, unix.RTM_NEWLINK, memberLink(0))
		tellLink(m, unix.RTM_NEWLINK, memberLink(redIndex))
		requireAddressEvents(t, bus, "instance-addr-added "+address+" 1001")
	})

	t.Run("a new master moves each held address once", func(t *testing.T) {
		m, bus, kernel := newInstanceMonitor(redIndex)
		tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
		tellLink(m, unix.RTM_NEWLINK, kernel[blueIndex])
		tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
		m.handleAddrUpdate(gatewayAddr())

		kernel[memberIndex] = memberLink(blueIndex)
		tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
		tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])

		kernel[memberIndex] = memberLink(0)
		tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
		tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
		requireAddressEvents(t, bus,
			"instance-addr-added "+address+" 1001",
			"instance-addr-removed "+address+" 1001",
			"instance-addr-added "+address+" 1003",
			"instance-addr-removed "+address+" 1003",
			"addr-added "+address+" 0",
		)
	})

	t.Run("a removal names the table of its addition", func(t *testing.T) {
		m, bus, kernel := newInstanceMonitor(redIndex)
		m.handleAddrUpdate(gatewayAddr())
		kernel[memberIndex] = memberLink(blueIndex)
		removal := gatewayAddr()
		removal.NewAddr = false
		m.handleAddrUpdate(removal)
		requireAddressEvents(t, bus,
			"instance-addr-added "+address+" 1001",
			"instance-addr-removed "+address+" 1001",
		)
	})

	t.Run("a failed lookup keeps no address that is gone", func(t *testing.T) {
		m, bus, kernel := newInstanceMonitor(redIndex)
		tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
		m.handleAddrUpdate(gatewayAddr())
		m.linkByIndex = func(int) (netlink.Link, error) { return nil, unix.ENOBUFS }
		removal := gatewayAddr()
		removal.NewAddr = false
		m.handleAddrUpdate(removal)
		requireAddressEvents(t, bus,
			"instance-addr-added "+address+" 1001",
			"instance-addr-removed "+address+" 1001",
		)
		if len(m.addresses) != 0 {
			t.Fatalf("the monitor still holds %+v", m.addresses)
		}
	})

	t.Run("an address announced again after an unread move leaves its old table", func(t *testing.T) {
		m, bus, kernel := newInstanceMonitor(redIndex)
		m.handleAddrUpdate(gatewayAddr())
		kernel[memberIndex] = memberLink(blueIndex)
		m.handleAddrUpdate(gatewayAddr())
		tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
		requireAddressEvents(t, bus,
			"instance-addr-added "+address+" 1001",
			"instance-addr-removed "+address+" 1001",
			"instance-addr-added "+address+" 1003",
		)
	})

	t.Run("a deleted member withdraws in its table", func(t *testing.T) {
		m, bus, kernel := newInstanceMonitor(redIndex)
		m.handleAddrUpdate(gatewayAddr())
		member := kernel[memberIndex]
		delete(kernel, memberIndex)
		tellLink(m, unix.RTM_DELLINK, member)
		requireAddressEvents(t, bus,
			"instance-addr-added "+address+" 1001",
			"instance-addr-removed "+address+" 1001",
		)
	})

	t.Run("a VRF device without Ze's mark is no instance until it has it", func(t *testing.T) {
		m, bus, kernel := newInstanceMonitor(redIndex)
		kernel[redIndex] = vrfDevice(redIndex, "red", 1001, "made by hand")
		tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
		tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
		m.handleAddrUpdate(gatewayAddr())
		requireAddressEvents(t, bus, "addr-added "+address+" 0")

		kernel[redIndex] = vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
		tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
		requireAddressEvents(t, bus,
			"addr-added "+address+" 0",
			"addr-removed "+address+" 0",
			"instance-addr-added "+address+" 1001",
		)
	})

	t.Run("a payload of the default instance names no table", func(t *testing.T) {
		m, bus, _ := newInstanceMonitor(0)
		m.handleAddrUpdate(gatewayAddr())
		raw, ok := bus.snapshot()[0].Payload.(string)
		if !ok || strings.Contains(raw, "table-id") {
			t.Fatalf("payload = %q, want the fields of today and no table-id", raw)
		}
	})
}

// VALIDATES: AC-20: the answer to address-replay-request sends an address of a member
// under the new name with its table, and only the others as addr-added.
// PREVENTS: a consumer that starts late taking a member's address as the router's own.
func TestAddressReplayOfMember(t *testing.T) {
	bus := newReplayBus()
	m := newMonitor(bus)
	m.use = testInstanceUse(true)
	kernel := instanceKernel{
		redIndex:    vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red"),
		memberIndex: memberLink(redIndex),
		7:           &netlink.Dummy{Name: "xe0", Index: 7},
	}
	m.linkByIndex = kernel.linkByIndex
	addresses := make(chan netlink.AddrUpdate)
	m.started.Store(true)
	go m.run(make(chan netlink.LinkUpdate), addresses, make(chan netlink.NeighUpdate))
	t.Cleanup(m.stop)

	addresses <- gatewayAddr()
	awaitReplayEvent(t, bus.observed, ifaceevents.EventInstanceAddrAdded)
	addresses <- replayAddr("192.0.2.7/24", true)
	awaitReplayEvent(t, bus.observed, ifaceevents.EventAddrAdded)

	requestReplay(t, bus)
	var replayed []string
	for range 3 { // The request itself, then one event for each address.
		event := <-bus.observed
		if raw, ok := event.Payload.(string); ok {
			var payload ifaceevents.InstanceAddrPayload
			if err := json.Unmarshal([]byte(raw), &payload); err != nil {
				t.Fatal(err)
			}
			replayed = append(replayed, event.EventType+" "+payload.Name+" "+strconv.FormatUint(uint64(payload.TableID), 10))
		}
	}
	slices.Sort(replayed)
	want := []string{"addr-added xe0 0", "instance-addr-added member0 1001"}
	if !slices.Equal(replayed, want) {
		t.Fatalf("replayed %v, want %v", replayed, want)
	}
}
