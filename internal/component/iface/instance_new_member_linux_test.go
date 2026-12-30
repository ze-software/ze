//go:build linux

// Design: docs/architecture/iface/management.md -- an interface that one commit makes and puts in an instance
// Related: instance_kernel_linux_test.go -- kernelCommit, and the life of an instance
// Related: monitor_integration_linux_test.go -- startTestMonitor

package iface

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	newDummy = "zelc7"
	newVLAN  = kernelCard + ".200"
	// lastDummy ends each read: the monitor tells of the addresses in the order the kernel
	// has them.
	lastDummy = "zelc9"
)

var newAddresses = map[string][]string{
	newDummy: {"10.5.0.1/24", "2001:db8:5::1/64"},
	newVLAN:  {"10.6.0.1/24", "2001:db8:6::1/64"},
}

// rootWithNewMembers is kernelRoot with the dummy and the VLAN of newAddresses.
func rootWithNewMembers(t *testing.T) string {
	t.Helper()
	unit := func(device, more string) string {
		return `{` + more + `"ipv4":{"address":"` + newAddresses[device][0] + `"},"ipv6":{"address":"` + newAddresses[device][1] + `"}}`
	}
	root := strings.Replace(kernelRoot, `"unit":{`, `"unit":{"200":`+unit(newVLAN, `"vlan-id":"200",`)+`,`, 1)
	root = strings.Replace(root, `"backend":"kernel",`, `"backend":"kernel","dummy":{"`+newDummy+`":{"unit":{"default":`+unit(newDummy, "")+`}}},`, 1)
	if !strings.Contains(root, newDummy) || !strings.Contains(root, `"200"`) {
		t.Fatalf("kernelRoot has another form now: %s", root)
	}
	return root
}

// commitChangeOnKernel is commitOnKernel for a change of the interface root too. A kernel
// with no VRF driver skips the test.
func commitChangeOnKernel(t *testing.T, change *instanceChange) *kernelCommit {
	t.Helper()
	c := &kernelCommit{
		running: parsedConfig(t, change.active, change.from), candidate: parsedConfig(t, change.candidate, change.to),
		journals: map[string]*sdk.Journal{}, holds: commitHolds{},
	}
	if err := c.candidate.readHeld(c.running); err != nil { // The verify of a commit does it.
		t.Fatal(err)
	}
	ops := change.plan(t)
	for i := range ops {
		journal, err := c.apply(&ops[i])
		if errors.Is(err, unix.EOPNOTSUPP) {
			t.Skipf("this kernel has no VRF driver: %v", err)
		}
		if err != nil {
			t.Fatalf("%s: %v", ops[i].Type, err)
		}
		key := operationJournalKey("tx-instance", ops[i].ID)
		c.journals[key] = journal
		c.done = append(c.done, key)
	}
	return c
}

// announced answers each address event about the devices of newAddresses in order, as
// "event device address table". Table 0 stands for an event that names none. It returns
// when the monitor has told of mark, an address that the caller put on lastDummy.
func announced(t *testing.T, bus *collectingBus, mark string) []string {
	t.Helper()
	for deadline := time.Now().Add(monitorEventTimeout); ; {
		var told []string
		for _, event := range bus.snapshot() {
			if event.Namespace != ifaceevents.Namespace || !strings.Contains(event.EventType, "addr-") {
				continue
			}
			var payload ifaceevents.InstanceAddrPayload
			if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil {
				t.Fatalf("%s: %v (payload %q)", event.EventType, err, event.Payload)
			}
			if payload.Address == mark {
				return told
			}
			device := payload.Name
			if payload.Unit != 0 { // An event names a VLAN by its parent and its unit.
				device += "." + strconv.Itoa(payload.Unit)
			}
			if _, isNew := newAddresses[device]; isNew && !strings.HasPrefix(payload.Address, "fe80:") {
				told = append(told, event.EventType+" "+device+" "+payload.Address+" "+strconv.FormatUint(uint64(payload.TableID), 10))
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the monitor did not tell of %s; of the new interfaces it told %v", mark, told)
		}
		time.Sleep(10 * time.Millisecond) // sleep(poll-interval): the bus of the test keeps what it gets and wakes nobody
	}
}

// watchMainRoutes answers how to read which networks of newAddresses the main table got a
// route to since the call. A route made here ends the read, because the kernel sends the
// messages in order.
func watchMainRoutes(t *testing.T) func() []string {
	t.Helper()
	updates, done := make(chan netlink.RouteUpdate, 4096), make(chan struct{})
	t.Cleanup(func() { close(done) })
	if err := netlink.RouteSubscribe(updates, done); err != nil {
		t.Fatal(err)
	}
	networks := map[string]bool{}
	for _, addresses := range newAddresses {
		for _, address := range addresses {
			prefix, err := netlink.ParseIPNet(address)
			if err != nil {
				t.Fatal(err)
			}
			prefix.IP = prefix.IP.Mask(prefix.Mask)
			networks[prefix.String()] = true
		}
	}
	return func() []string {
		t.Helper()
		const markTable = 99
		mark := addUnreachable(t, markTable, "203.0.113.0/24", 100)
		var got []string
		expired := time.After(monitorEventTimeout)
		for {
			select {
			case update, open := <-updates:
				if !open {
					t.Fatal("the kernel ended the route messages")
				}
				if update.Type != unix.RTM_NEWROUTE {
					continue
				}
				if update.Table == markTable {
					if err := netlink.RouteDel(mark); err != nil {
						t.Fatal(err)
					}
					return got
				}
				if update.Table == unix.RT_TABLE_MAIN && update.Dst != nil && networks[update.Dst.String()] {
					got = append(got, update.Dst.String())
				}
			case <-expired:
				t.Fatal("the message about the last route did not come")
			}
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-27 -- one commit makes a dummy interface and a VLAN,
// each with an address of both families, and puts both in red: once with red new in that
// commit, and once with red there before. The first and only event about each address is
// instance-addr-added with table 1001, and main never gets a route to its network. After the
// undo neither device is there, and no address of theirs was announced as one of the
// default instance.
// Method: the monitor of the running code reads the kernel while the commit runs, and a
// second reader takes the route messages. An address of the default instance, which comes
// last, is announced as addr-added: it is the control, and it ends the read.
// PREVENTS: a BGP next hop, a router ID or a listener that takes the address of a new member
// for one of the default instance, in the moment before it joins.
//
// MUTATION: let applyConfigPass add the addresses of a new interface before
// placeInterfaces puts it in its instance, and both the first event and the route in main are
// wrong. Emit EventAddrAdded beside the event of the instance in the monitor, and the list has
// one event too many.
func TestIntegrationNewMemberIsAnnouncedInItsInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// No withNetNS here: the reader of the monitor runs on a thread of its own, and it must
	// be in the network namespace of the test. The process has one from userns.Enter.
	ensureBackendForIntegration(t)
	startOnKernel(t)
	last := vrftest.AddDummy(t, lastDummy, nil)
	bus := &collectingBus{}
	startTestMonitor(t, bus)
	marks := 0
	told := func() []string {
		t.Helper()
		marks++
		// The kernel announces an IPv4 address at once, and an IPv6 one from a queue. So an
		// IPv6 mark comes after every address of the commit, and an IPv4 one may not.
		mark := "2001:db8:99::" + strconv.Itoa(marks)
		vrftest.AddAddress(t, last, mark+"/128")
		return announced(t, bus, mark)
	}
	mainRoutes := watchMainRoutes(t)
	if early := told(); len(early) != 0 {
		t.Fatalf("before the commit the monitor told %v", early)
	}

	full := rootWithNewMembers(t)
	red := []networkinstance.Instance{instance("red", 1001, newDummy, newVLAN)}
	for _, tc := range []struct {
		name string
		from []networkinstance.Instance
	}{
		{"red is new", nil},
		{"red was there", []networkinstance.Instance{instance("red", 1001)}},
	} {
		if len(tc.from) != 0 {
			commitOnKernel(t, nil, tc.from)
		}
		before := len(told())
		commit := commitChangeOnKernel(t, &instanceChange{
			active: kernelRoot, candidate: full, from: networkOf(t, tc.from), to: networkOf(t, red),
		})
		var want []string
		for device, addresses := range newAddresses {
			requireLinkUp(t, device)
			for _, address := range addresses {
				requireAddress(t, device, address)
				bare, _, _ := strings.Cut(address, "/")
				want = append(want, ifaceevents.EventInstanceAddrAdded+" "+device+" "+bare+" 1001")
			}
		}
		got := slices.Clone(told()[before:])
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: the monitor told\n  %s\nwant\n  %s", tc.name, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}

		commit.undo(t)
		for device := range newAddresses {
			requireNoLink(t, device)
		}
		for _, event := range told()[before:] {
			if strings.HasPrefix(event, ifaceevents.EventAddrAdded+" ") {
				t.Errorf("%s: an address of a new member was announced as one of the default instance: %s", tc.name, event)
			}
		}
		if routes := mainRoutes(); len(routes) != 0 {
			t.Errorf("%s: main got a route to %v", tc.name, routes)
		}
	}
}
