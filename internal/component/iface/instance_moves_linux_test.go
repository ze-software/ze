//go:build linux

// Design: docs/architecture/iface/management.md -- the kernel is brought to the network instances of a config
// Related: instance_moves.go -- the order this file proves on a kernel
// Related: instance_place_test.go -- the same steps on a fake kernel, with each failure

package iface

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	moveParent = "zepar0"
	moveVLAN   = "zepar0.100"
)

// linkWatch reads the link messages of the kernel in order.
type linkWatch struct {
	updates chan netlink.LinkUpdate
	// instances holds the name of each VRF device that the messages told of, by its index.
	instances map[int]string
}

func watchLinkMessages(t *testing.T) *linkWatch {
	t.Helper()
	// Room for every message of the test, so that the reader of the socket never waits.
	watch := &linkWatch{updates: make(chan netlink.LinkUpdate, 4096), instances: map[int]string{}}
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	if err := netlink.LinkSubscribe(watch.updates, done); err != nil {
		t.Fatal(err)
	}
	return watch
}

// each calls see for every message since the last call. A device made here ends the read,
// because the kernel sends the messages in order.
func (w *linkWatch) each(t *testing.T, see func(update *netlink.LinkUpdate)) {
	t.Helper()
	marker := &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: "zelast0"}}
	if err := netlink.LinkAdd(marker); err != nil {
		t.Fatal(err)
	}
	const wait = 10 * time.Second // Only a lost message takes it.
	expired := time.After(wait)
	for ended := false; !ended; {
		select {
		case update, open := <-w.updates:
			if !open {
				t.Fatal("the kernel ended the link messages")
			}
			ended = update.Attrs().Index == marker.Index
			see(&update)
		case <-expired:
			t.Fatalf("the link message of the marker did not come in %v", wait)
		}
	}
	if err := netlink.LinkDel(marker); err != nil {
		t.Fatal(err)
	}
}

// upOutside counts the messages since the last call that say the device is up with no
// master.
func (w *linkWatch) upOutside(t *testing.T, name string) (seen, outside int) {
	t.Helper()
	w.each(t, func(update *netlink.LinkUpdate) {
		attributes := update.Attrs()
		if attributes.Name != name {
			return
		}
		seen++
		if attributes.Flags&net.FlagUp != 0 && attributes.MasterIndex == 0 {
			outside++
		}
	})
	return seen, outside
}

func readTestLink(t *testing.T, name string) *netlink.LinkAttrs {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return link.Attrs()
}

// placeOnKernel runs placeInterfaces, and skips the test on a kernel with no VRF driver.
func placeOnKernel(t *testing.T, cfg, previous *ifaceConfig, journal *sdk.Journal) {
	t.Helper()
	_, err := placeInterfaces(cfg, previous, GetBackend(), journal)
	if errors.Is(err, unix.EOPNOTSUPP) {
		t.Skipf("this kernel has no VRF driver: %v", err)
	}
	if err != nil {
		t.Fatalf("placeInterfaces: %v", err)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-1 -- a VLAN that goes from one instance to
// another has a master in each link message that says it is up: when its parent leaves for
// the default instance, when its parent joins from there, and in the undo of both. A VLAN
// that was down before is down after each.
// Method: read the link messages of the kernel, which has one for each change.
// PREVENTS: a VLAN that the kernel sets up in the default instance, because its parent went
// down and up when it changed its master.
//
// MUTATION: lower only the devices of between in planMoves, or have the undo of lowered set
// a parent up before its VLAN is back, and a message has the VLAN up with no master. Drop
// quietVLANs, and the VLAN that was down is up. Linux 7.3 sets a VLAN up in deferred work,
// so there it can miss the moment that an older kernel always shows.
func TestIntegrationVLANNeverRunsBetweenInstances(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, tc := range []struct {
		name            string
		previous, moved []networkinstance.Instance
	}{
		{
			"the parent leaves",
			[]networkinstance.Instance{instance("red", 1001, moveParent, moveVLAN)},
			[]networkinstance.Instance{instance("blue", 1002, moveVLAN)},
		},
		{
			"the parent joins",
			[]networkinstance.Instance{instance("blue", 1002, moveVLAN)},
			[]networkinstance.Instance{instance("red", 1001, moveParent), instance("green", 1003, moveVLAN)},
		},
	} {
		for _, up := range []bool{true, false} {
			name := tc.name + ", the VLAN is down"
			if up {
				name = tc.name + ", the VLAN is up"
			}
			t.Run(name, func(t *testing.T) {
				withNetNS(t, func() { moveVLANOnKernel(t, tc.previous, tc.moved, up) })
			})
		}
	}
}

func moveVLANOnKernel(t *testing.T, before, after []networkinstance.Instance, up bool) {
	t.Helper()
	// The sysctl plugin does not run here, and the values play no part in the order.
	bus, read, held := GetEventBus(), readInstanceSocket, instanceSocketsHeld.Load()
	SetEventBus(&collectingBus{})
	readInstanceSocket = func(string) (string, error) { return instanceSocketClosed, nil }
	t.Cleanup(func() {
		SetEventBus(bus)
		readInstanceSocket = read
		instanceSocketsHeld.Store(held)
	})
	config := func(instances []networkinstance.Instance) *ifaceConfig {
		cfg := instancesConfig(t, instances...)
		cfg.Ethernet = nil
		cfg.Dummy = []ifaceEntry{{Name: moveParent, Units: []unitEntry{{Label: "100", VLANID: 100}}}}
		return cfg
	}

	backend := GetBackend()
	vrftest.AddDummy(t, moveParent, nil)
	if err := backend.CreateVLAN(VLANSpec{Parent: moveParent, VLANID: 100}); err != nil {
		t.Fatal(err)
	}
	previous, cfg := config(before), config(after)
	placeOnKernel(t, previous, nil, nil)
	if !up {
		if err := backend.SetAdminDown(moveVLAN); err != nil {
			t.Fatal(err)
		}
	}
	home := readTestLink(t, moveVLAN).MasterIndex
	if home == 0 {
		t.Fatal("the VLAN is in no instance before the move")
	}

	watch := watchLinkMessages(t)
	journal := sdk.NewJournal()
	check := func(what string) {
		t.Helper()
		seen, outside := watch.upOutside(t, moveVLAN)
		if seen == 0 {
			t.Errorf("%s: no link message about the VLAN, so nothing was proven", what)
		}
		if outside != 0 {
			t.Errorf("%s: %d of %d link messages have the VLAN up in the default instance", what, outside, seen)
		}
		now := readTestLink(t, moveVLAN)
		if isUp := now.Flags&net.FlagUp != 0; isUp != up {
			t.Errorf("%s: the VLAN is up: %v, want %v", what, isUp, up)
		}
		if now.MasterIndex == 0 {
			t.Errorf("%s: the VLAN is in no instance", what)
		}
		if readTestLink(t, moveParent).Flags&net.FlagUp == 0 {
			t.Errorf("%s: the parent is down", what)
		}
	}
	placeOnKernel(t, cfg, previous, journal)
	check("the move")
	if errs := journal.Rollback(); len(errs) != 0 {
		t.Fatalf("rollback: %v", errs)
	}
	check("the undo")
}
