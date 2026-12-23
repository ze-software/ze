// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- the policer of a device that changed its address and its root
// Related: policer_linux.go -- removeSnapshotPolicer
// Related: restore_linux_test.go -- restoreOps and the helpers

//go:build linux

package trafficnetlink

import (
	"errors"
	"net"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/traffic"
)

// mustApplyPolicer limits both directions of eth0, a new device with index 5 and an
// installed root.
func mustApplyPolicer(t *testing.T, b *backend, ops *restoreOps) {
	t.Helper()
	ops.addDevice("eth0", 5, 1514)
	qos := desiredHTB("eth0")
	qos.Ingress = traffic.NewPolicer(5_000_000)
	if err := b.Apply(t.Context(), map[string]traffic.InterfaceQoS{"eth0": qos}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	ops.replaced, ops.deleted, ops.deletedFilters = nil, nil, nil
}

// changeDevice gives eth0 the name now, another hardware address and root.
func (o *restoreOps) changeDevice(t *testing.T, now string, root netlink.Qdisc) {
	t.Helper()
	address, err := net.ParseMAC("02:00:00:00:00:99")
	if err != nil {
		t.Fatal(err)
	}
	o.removeDevice("eth0")
	o.links[now] = &netlink.Dummy{Name: now, Index: 5, HardwareAddr: address}
	o.qdiscs[now] = []netlink.Qdisc{root}
}

// VALIDATES: the release of a device whose hardware address changed, and whose root is
// not Ze's any more, removes Ze's ingress policer, also when the device was renamed. It
// leaves the root and forgets the snapshot.
// PREVENTS: an upload limit that stays with no config entry and no record of it.
func TestReleaseAfterAnAddressChangeRemovesThePolicer(t *testing.T) {
	for kind, attrs := range map[string]netlink.QdiscAttrs{
		"a root somebody installed": installedAttrs(5),
		"the kernel's own root":     rootAttrs(5),
	} {
		for _, now := range []string{"eth0", "uplink0"} {
			t.Run(kind+", "+now, func(t *testing.T) {
				b, ops := newRestoreBackend(t)
				mustApplyPolicer(t, b, ops)
				ops.changeDevice(t, now, &netlink.Fq{QdiscAttrs: attrs, Pacing: 1, Quantum: 4242})

				if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
					t.Fatalf("RestoreOriginal: %v", err)
				}
				if len(ops.deletedFilters) != 1 {
					t.Fatalf("the release removed the filters %v, want Ze's policer", ops.deletedFilters)
				}
				policer := ops.deletedFilters[0]
				if policer.Type() != "matchall" {
					t.Errorf("the release removed a %q filter, want the matchall of the policer", policer.Type())
				}
				if got := policer.Attrs().Priority; got != policerFilterPriority {
					t.Errorf("the removed filter has priority %d, want %d", got, policerFilterPriority)
				}
				if got := policer.Attrs().LinkIndex; got != 5 {
					t.Errorf("the removed filter is of device %d, want 5", got)
				}
				ops.mustRoot(t, now, "fq", 4242)
				if len(ops.deleted) != 0 {
					t.Errorf("the release deleted %v", ops.deleted)
				}
				if len(ops.replaced) != 0 {
					t.Errorf("the release installed %v", ops.replaced)
				}
				mustSnapshots(t, b)
			})
		}
	}
}

// VALIDATES: when the kernel does not remove that policer, the release fails, names the
// device as it is called now, and keeps the snapshot for the next attempt.
// PREVENTS: a release that reports success while the upload limit stays.
func TestReleaseThatCannotRemoveThePolicerKeepsTheSnapshot(t *testing.T) {
	b, ops := newRestoreBackend(t)
	mustApplyPolicer(t, b, ops)
	ops.changeDevice(t, "uplink0", &netlink.Fq{QdiscAttrs: installedAttrs(5), Pacing: 1, Quantum: 4242})
	ops.filterDelErr = errRestoreKernel

	err := b.RestoreOriginal(t.Context(), "eth0")
	if !errors.Is(err, errRestoreKernel) {
		t.Fatalf("RestoreOriginal = %v, want the kernel's error", err)
	}
	shaped, ok := errors.AsType[*traffic.ShapedInterfaceError](err)
	if !ok {
		t.Fatalf("RestoreOriginal = %v, want a traffic.ShapedInterfaceError", err)
	}
	if shaped.Device != "uplink0" {
		t.Errorf("the error names device %q, want uplink0", shaped.Device)
	}
	mustSnapshots(t, b, "eth0")

	ops.filterDelErr = nil
	if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal once the kernel answers: %v", err)
	}
	if len(ops.deletedFilters) != 1 {
		t.Errorf("the release removed the filters %v, want Ze's policer", ops.deletedFilters)
	}
	mustSnapshots(t, b)
}

// VALIDATES: after a reboot, the release of a stored snapshot removes no filter from the
// device that has its index now.
// PREVENTS: a filter of somebody else that a start of Ze deletes.
func TestReleaseAfterARebootRemovesNoFilter(t *testing.T) {
	before, ops := newRestoreBackend(t)
	mustApplyPolicer(t, before, ops)
	ops.changeDevice(t, "eth0", &netlink.Fq{QdiscAttrs: installedAttrs(5), Pacing: 1, Quantum: 4242})
	stored, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load the stored snapshots: %v", err)
	}

	next := newBackendWithOps(ops, nil, "boot-2", stored)
	if err := next.RestoreLeftovers(t.Context()); err != nil {
		t.Fatalf("RestoreLeftovers: %v", err)
	}
	if len(ops.deletedFilters) != 0 {
		t.Errorf("the release removed the filters %v of a device it did not limit", ops.deletedFilters)
	}
	ops.mustRoot(t, "eth0", "fq", 4242)
	mustSnapshots(t, next)
}
