// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- a renamed device keeps its snapshot
// Related: rename_linux.go -- followRenames
// Related: restore_linux_test.go -- restoreOps and the helpers

//go:build linux

package trafficnetlink

import (
	"errors"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/traffic"
)

// desiredTBF is a classless root. The check for class state refuses to record a
// leftover HTB root, so only a classless one shows a snapshot of Ze's own qdisc.
func desiredTBF(names ...string) map[string]traffic.InterfaceQoS {
	desired := map[string]traffic.InterfaceQoS{}
	for _, name := range names {
		desired[name] = traffic.InterfaceQoS{
			Interface: name,
			Qdisc:     traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: 1_000_000},
		}
	}
	return desired
}

func mustApplyTBF(t *testing.T, b *backend, names ...string) {
	t.Helper()
	if err := b.Apply(t.Context(), desiredTBF(names...)); err != nil {
		t.Fatalf("Apply(%v): %v", names, err)
	}
}

// removeDevice deletes a device, and its qdisc with it.
func (o *restoreOps) removeDevice(name string) {
	delete(o.links, name)
	delete(o.qdiscs, name)
	delete(o.classes, name)
}

// renameDevice gives a device another name. It keeps its index and its qdisc.
func (o *restoreOps) renameDevice(old, now string) {
	index, qdiscs := o.links[old].Attrs().Index, o.qdiscs[old]
	o.removeDevice(old)
	o.links[now] = testLink(now, index)
	o.qdiscs[now] = qdiscs
}

// mustStoreOriginals checks that every stored snapshot is of an original FQ root.
func mustStoreOriginals(t *testing.T) {
	t.Helper()
	stored, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load the stored snapshots: %v", err)
	}
	for name, snap := range stored {
		if snap.Qdisc.Type != "fq" {
			t.Errorf("the stored snapshot of %s is of a %q root, want the original fq", name, snap.Qdisc.Type)
		}
	}
}

// VALIDATES: a shaped device that takes the name of a deleted one keeps its own
// snapshot, in the same process and after a restart that was not clean.
// PREVENTS: Ze's own qdisc recorded as the original one, which Close then
// "restores", so the device stays shaped for ever.
func TestRenamedDeviceKeepsItsOriginalQdisc(t *testing.T) {
	for name, restarted := range map[string]bool{"same process": false, "after a restart": true} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			ops.addDevice("eth1", 6, 1600)
			mustApplyTBF(t, b, "eth0", "eth1")
			ops.removeDevice("eth0")
			ops.renameDevice("eth1", "eth0")

			if restarted {
				stored, err := loadTCSnapshots()
				if err != nil {
					t.Fatalf("load the stored snapshots: %v", err)
				}
				b = newBackendWithOps(ops, nil, "boot-1", stored)
			}
			mustApplyTBF(t, b, "eth0")
			mustStoreOriginals(t)
			mustSnapshots(t, b, "eth0")
			if err := b.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			ops.mustRoot(t, "eth0", "fq", 1600)
			mustSnapshots(t, b)
		})
	}
}

// VALIDATES: a shaped device that was renamed gets its original qdisc back, from
// the release of its entry and from Close.
// PREVENTS: a release that finds no device under the old name, reports success and
// leaves the device shaped with no record of it.
func TestRenamedDeviceIsReleasedUnderItsNewName(t *testing.T) {
	for name, release := range map[string]func(*testing.T, *backend) error{
		"RestoreOriginal": func(t *testing.T, b *backend) error { return b.RestoreOriginal(t.Context(), "eth0") },
		"Close":           func(_ *testing.T, b *backend) error { return b.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			mustApplyTBF(t, b, "eth0")
			ops.renameDevice("eth0", "uplink0")

			if err := release(t, b); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			ops.mustRoot(t, "uplink0", "fq", 1514)
			mustSnapshots(t, b)
		})
	}
}

// VALIDATES: two shaped devices that exchange their names each get their own
// original qdisc back, with and without an Apply in between.
// PREVENTS: one snapshot that overwrites the other while they move.
func TestDevicesThatExchangeTheirNamesKeepTheirOriginals(t *testing.T) {
	for name, applied := range map[string]bool{"applied again": true, "closed at once": false} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			ops.addDevice("eth1", 6, 1600)
			mustApplyTBF(t, b, "eth0", "eth1")
			ops.renameDevice("eth0", "swap")
			ops.renameDevice("eth1", "eth0")
			ops.renameDevice("swap", "eth1")

			if applied {
				mustApplyTBF(t, b, "eth0", "eth1")
				mustStoreOriginals(t)
				mustSnapshots(t, b, "eth0", "eth1")
			}
			if err := b.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			ops.mustRoot(t, "eth0", "fq", 1600)
			ops.mustRoot(t, "eth1", "fq", 1514)
			mustSnapshots(t, b)
		})
	}
}

// VALIDATES: a Close that cannot list the devices at first, and then releases every one,
// succeeds.
// PREVENTS: a warning about limits that are gone.
func TestCloseThatReleasesEveryDeviceSucceeds(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	ops.addDevice("eth1", 6, 1600)
	mustApplyTBF(t, b, "eth0", "eth1")
	ops.linkListFailures = 1

	if err := b.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
	if ops.linkListFailures != 0 {
		t.Error("Close did not list the devices, so nothing failed")
	}
	ops.mustRoot(t, "eth0", "fq", 1514)
	ops.mustRoot(t, "eth1", "fq", 1600)
	mustSnapshots(t, b)
}

// VALIDATES: such a Close fails when it leaves a device shaped. The release of the first
// device moves the snapshots of two that exchanged their names, and the second one is
// then under a name that is released already.
// PREVENTS: a device that stays shaped after a Close that reports success.
func TestCloseThatLeavesADeviceFails(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	ops.addDevice("eth1", 6, 1600)
	mustApplyTBF(t, b, "eth0", "eth1")
	ops.renameDevice("eth0", "swap")
	ops.renameDevice("eth1", "eth0")
	ops.renameDevice("swap", "eth1")
	ops.linkListFailures = 1

	if err := b.Close(); !errors.Is(err, errRestoreKernel) {
		t.Errorf("Close = %v, want the kernel's error", err)
	}
	mustSnapshots(t, b, "eth0")
}

// VALIDATES: when a new device takes the name of a shaped one that was renamed, the
// new one is shaped and the renamed one gets its original qdisc back.
// PREVENTS: the snapshot of the new device overwriting that of the renamed one.
func TestNewDeviceUnderTheNameOfARenamedOne(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	mustApplyTBF(t, b, "eth0")
	ops.renameDevice("eth0", "old0")
	ops.addDevice("eth0", 9, 9000)

	mustApplyTBF(t, b, "eth0")
	ops.mustRoot(t, "eth0", "tbf", 0)
	ops.mustRoot(t, "old0", "fq", 1514)
	mustSnapshots(t, b, "eth0")
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	ops.mustRoot(t, "eth0", "fq", 9000)
}

// VALIDATES: a root with Ze's handle and no snapshot fails the apply with the
// command that removes it, and nothing is recorded or changed.
// PREVENTS: a root Ze left behind that is recorded as the original one.
func TestRootWithZeHandleAndNoSnapshotIsRefused(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	attrs := rootAttrs(5)
	attrs.Handle = tcHandle(0)
	ops.qdiscs["eth0"] = []netlink.Qdisc{&netlink.Tbf{QdiscAttrs: attrs}}

	err := b.Apply(t.Context(), desiredTBF("eth0"))
	if err == nil {
		t.Fatal("Apply = nil, want a refusal of the root Ze has no record of")
	}
	if want := "tc qdisc del dev eth0 root"; !strings.Contains(err.Error(), want) {
		t.Errorf("Apply = %v, want one that names %q", err, want)
	}
	if len(ops.replaced) != 0 {
		t.Errorf("Apply replaced %v before it refused", ops.replaced)
	}
	mustSnapshots(t, b)
}

// VALIDATES: a commit that moves an entry to another device and fails on a later
// one is undone, once the names are back, to the first device shaped and the other
// with its original qdisc.
// PREVENTS: an undo that loses the first device or keeps the second one shaped.
func TestHalfDoneMoveIsUndoneOnceTheNamesAreBack(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	ops.addDevice("eth1", 6, 1600)
	ops.addDevice("eth9", 7, 1700)
	names := map[string]string{"wan": "eth0", "wlan": "eth9"}
	b.kernelDevice = func(name string) (string, error) { return names[name], nil }
	mustApplyHTB(t, b, "wan")

	names["wan"] = "eth1"
	ops.replaceErr = map[int]error{7: errRestoreKernel}
	if err := b.Apply(t.Context(), map[string]traffic.InterfaceQoS{
		"wan":  desiredHTB("wan"),
		"wlan": desiredHTB("wlan"),
	}); !errors.Is(err, errRestoreKernel) {
		t.Fatalf("Apply = %v, want the kernel's error for the second device", err)
	}
	ops.mustRoot(t, "eth1", "htb", 0)

	names["wan"] = "eth0"
	if err := b.RestoreOriginal(t.Context(), "wlan"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	mustApplyHTB(t, b, "wan")
	ops.mustRoot(t, "eth0", "htb", 0)
	ops.mustRoot(t, "eth1", "fq", 1600)
	ops.mustRoot(t, "eth9", "fq", 1700)
	mustSnapshots(t, b, "eth0")
}
