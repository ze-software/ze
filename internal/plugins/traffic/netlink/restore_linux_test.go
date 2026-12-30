// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- which device a snapshot is restored to
// Related: backend_linux.go -- restoreOriginalLocked, ensureSnapshot and releaseMoved
// Related: backend_linux_test.go -- fakeTCOps and the helpers

//go:build linux

package trafficnetlink

import (
	"errors"
	"maps"
	"net"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/traffic"
)

var (
	errRestoreKernel     = errors.New("the test kernel does not answer")
	errPolicerUnrecorded = errors.New("the store does not say that Ze installs its policer, so a crash now would leave it for ever")
)

// tcLinkGone is the kernel's answer for a device that does not exist.
type tcLinkGone struct{}

func (tcLinkGone) Error() string { return "Link not found" }

func (tcLinkGone) Unwrap() error { return netlink.LinkNotFoundError{} }

// restoreOps is fakeTCOps with the kernel's typed answer for a missing device.
// linkErr, when not nil, is the answer to every lookup, and replaceErr holds the
// answer to a new root by device index. defaults holds the root the kernel makes
// itself on a device when its root is deleted, noqueue for a device it does not name.
// ingress holds the filter at the priority of Ze's policer by device index, which a
// device keeps when its name or its root changes. otherChain, when not nil, is one that
// the kernel lists at the ingress hook of every device and that is in another chain.
// linkListFailures is how many of the next lists of the devices fail.
type restoreOps struct {
	*fakeTCOps
	linkErr    error
	replaceErr map[int]error
	defaults   map[string]netlink.Qdisc
	ingress    map[int]netlink.Filter
	otherChain netlink.Filter

	linkListFailures int
}

func (o *restoreOps) linkList() ([]netlink.Link, error) {
	if o.linkListFailures > 0 {
		o.linkListFailures--
		return nil, errRestoreKernel
	}
	return o.fakeTCOps.linkList()
}

func (o *restoreOps) filterList(link netlink.Link, parent uint32) ([]netlink.Filter, error) {
	if parent != netlink.HANDLE_MIN_INGRESS {
		return o.fakeTCOps.filterList(link, parent)
	}
	var filters []netlink.Filter
	if o.otherChain != nil {
		filters = append(filters, o.otherChain)
	}
	if filter := o.ingress[link.Attrs().Index]; filter != nil {
		filters = append(filters, filter)
	}
	return filters, nil
}

// atPolicer reports whether a filter is in the place of Ze's ingress policer.
func atPolicer(filter netlink.Filter) bool {
	attrs := filter.Attrs()
	return attrs.Parent == netlink.HANDLE_MIN_INGRESS && attrs.Priority == policerFilterPriority
}

// besidePolicer is Linux's answer to a request for filter where held is. A priority has
// one kind and one protocol, and another is EINVAL (net/sched/cls_api.c). A second
// matchall is EEXIST (mall_change, net/sched/cls_matchall.c).
func besidePolicer(held, filter netlink.Filter) error {
	if held.Type() != filter.Type() {
		return unix.EINVAL
	}
	if held.Attrs().Protocol != filter.Attrs().Protocol {
		return unix.EINVAL
	}
	return unix.EEXIST
}

// mustBeRecorded answers an error unless the store says that Ze has its policer on the
// device with that index.
func mustBeRecorded(index int) error {
	stored, err := loadTCSnapshots()
	if err != nil {
		return err
	}
	for _, snap := range stored {
		if snap.IfIndex == index && snap.Policer {
			return nil
		}
	}
	return errPolicerUnrecorded
}

// filterAdd refuses Ze's policer while the store has no record of it.
func (o *restoreOps) filterAdd(filter netlink.Filter) error {
	if !atPolicer(filter) {
		return o.fakeTCOps.filterAdd(filter)
	}
	index := filter.Attrs().LinkIndex
	if err := mustBeRecorded(index); err != nil {
		return err
	}
	if held := o.ingress[index]; held != nil {
		return besidePolicer(held, filter)
	}
	if err := o.fakeTCOps.filterAdd(filter); err != nil {
		return err
	}
	if o.ingress == nil {
		o.ingress = map[int]netlink.Filter{}
	}
	o.ingress[index] = filter
	return nil
}

// filterDel answers ENOENT when there is no filter at that priority, and EINVAL when it
// has another kind or protocol.
func (o *restoreOps) filterDel(filter netlink.Filter) error {
	index := filter.Attrs().LinkIndex
	if o.filterDelErr == nil && atPolicer(filter) {
		held := o.ingress[index]
		if held == nil {
			return unix.ENOENT
		}
		if err := besidePolicer(held, filter); !errors.Is(err, unix.EEXIST) {
			return err
		}
	}
	if err := o.fakeTCOps.filterDel(filter); err != nil {
		return err
	}
	if atPolicer(filter) {
		delete(o.ingress, index)
	}
	return nil
}

// classList adds the class that Linux lists for a tbf root, <major>:1.
func (o *restoreOps) classList(link netlink.Link, parent uint32) ([]netlink.Class, error) {
	classes, err := o.fakeTCOps.classList(link, parent)
	if err != nil {
		return nil, err
	}
	if _, root := o.liveRoot(link.Attrs().Index); root != nil && root.Type() == "tbf" {
		handle := root.Attrs().Handle
		classes = append(classes, &netlink.GenericClass{LinkIndex: link.Attrs().Index, Parent: handle, Handle: handle | 1, ClassType: "tbf"})
	}
	return classes, nil
}

func (o *restoreOps) qdiscReplace(qdisc netlink.Qdisc) error {
	if err := o.replaceErr[qdisc.Attrs().LinkIndex]; err != nil {
		return err
	}
	return o.fakeTCOps.qdiscReplace(qdisc)
}

// setDefault gives a device the root the kernel makes itself. An mq has one class
// for each queue.
func (o *restoreOps) setDefault(name string, root netlink.Qdisc) {
	if o.defaults == nil {
		o.defaults = map[string]netlink.Qdisc{}
	}
	o.defaults[name] = root
	o.qdiscs[name] = []netlink.Qdisc{root}
	if root.Type() == "mq" {
		o.classes[name] = []netlink.Class{&netlink.GenericClass{LinkIndex: root.Attrs().LinkIndex, ClassType: "mq"}}
	}
}

func (o *restoreOps) qdiscDel(qdisc netlink.Qdisc) error {
	if err := o.fakeTCOps.qdiscDel(qdisc); err != nil {
		return err
	}
	// Only the delete of a root makes the kernel's default again.
	if qdisc.Attrs().Parent != netlink.HANDLE_ROOT {
		return nil
	}
	name, _ := o.liveRoot(qdisc.Attrs().LinkIndex)
	if root, ok := o.defaults[name]; ok {
		o.setDefault(name, root)
	}
	return nil
}

// installedAttrs is rootAttrs with a handle, as the kernel gives one to each root
// that a request installed.
func installedAttrs(index int) netlink.QdiscAttrs {
	attrs := rootAttrs(index)
	attrs.Handle = netlink.MakeHandle(0x8001, 0)
	return attrs
}

func (o *restoreOps) linkByName(name string) (netlink.Link, error) {
	if o.linkErr != nil {
		return nil, o.linkErr
	}
	link, ok := o.links[name]
	if !ok {
		return nil, tcLinkGone{}
	}
	return link, nil
}

func (o *restoreOps) linkByIndex(index int) (netlink.Link, error) {
	if o.linkErr != nil {
		return nil, o.linkErr
	}
	for _, link := range o.links {
		if link.Attrs().Index == index {
			return link, nil
		}
	}
	return nil, tcLinkGone{}
}

// addDevice makes a device on which somebody installed an FQ root with that
// quantum, which tells the original root of one device from that of another.
func (o *restoreOps) addDevice(name string, index int, quantum uint32) {
	o.links[name] = testLink(name, index)
	delete(o.classes, name) // the classes of an earlier device of that name went with it
	o.qdiscs[name] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(index), Pacing: 1, Quantum: quantum}}
}

func (o *restoreOps) mustRoot(t *testing.T, device, kind string, quantum uint32) {
	t.Helper()
	root, err := rootQdisc(o.qdiscs[device])
	if err != nil {
		t.Fatalf("root of %s: %v", device, err)
	}
	if root.Type() != kind {
		t.Fatalf("the root of %s is %q, want %q", device, root.Type(), kind)
	}
	if fq, ok := root.(*netlink.Fq); ok && fq.Quantum != quantum {
		t.Errorf("the root of %s has quantum %d, want %d", device, fq.Quantum, quantum)
	}
}

func newRestoreBackend(t *testing.T) (*backend, *restoreOps) {
	t.Helper()
	registerSnapshotStore(t)
	ops := &restoreOps{fakeTCOps: newFakeTCOps()}
	return newBackendWithOps(ops, nil, "boot-1", nil), ops
}

func mustApplyHTB(t *testing.T, b *backend, names ...string) {
	t.Helper()
	desired := map[string]traffic.InterfaceQoS{}
	for _, name := range names {
		desired[name] = desiredHTB(name)
	}
	if err := b.Apply(t.Context(), desired); err != nil {
		t.Fatalf("Apply(%v): %v", names, err)
	}
}

// mustSnapshots checks the snapshots in memory and in the store.
func mustSnapshots(t *testing.T, b *backend, want ...string) {
	t.Helper()
	if got := slices.Sorted(maps.Keys(b.snapshots)); !slices.Equal(got, want) {
		t.Errorf("snapshots = %v, want %v", got, want)
	}
	stored, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load the stored snapshots: %v", err)
	}
	if got := slices.Sorted(maps.Keys(stored)); !slices.Equal(got, want) {
		t.Errorf("stored snapshots = %v, want %v", got, want)
	}
}

// VALIDATES: the release of a device that is gone succeeds and forgets its
// snapshot, and a device made again under that name is shaped.
// PREVENTS: a commit that removes a device with its shaping and always fails, and
// a rollback that fails because the device it added is already deleted.
func TestRestoreOriginalOfAGoneDeviceForgetsIt(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	mustApplyHTB(t, b, "eth0")
	delete(ops.links, "eth0")

	if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal of a gone device = %v, want nil", err)
	}
	mustSnapshots(t, b)
	if meta := b.snapshotMetaFor("eth0"); len(meta.names) != 0 {
		t.Errorf("class names of a gone device = %v, want none", meta.names)
	}

	ops.addDevice("eth0", 9, 9000)
	mustApplyHTB(t, b, "eth0")
	if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	ops.mustRoot(t, "eth0", "fq", 9000)
}

// VALIDATES: a lookup that fails for another reason fails the release and the
// Close, names the device, and keeps its snapshot for the next start.
// PREVENTS: a snapshot dropped while Ze's root is in force, after which the next
// start records that root as the original one.
func TestFailedRestoreKeepsTheSnapshotAndNamesTheDevice(t *testing.T) {
	for name, release := range map[string]func(*testing.T, *backend) error{
		"RestoreOriginal": func(t *testing.T, b *backend) error { return b.RestoreOriginal(t.Context(), "eth0") },
		"Close":           func(_ *testing.T, b *backend) error { return b.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			b, ops := newRestoreBackend(t)
			ops.addDevice("eth0", 5, 1514)
			mustApplyHTB(t, b, "eth0")
			ops.linkErr = errRestoreKernel

			err := release(t, b)
			if !errors.Is(err, errRestoreKernel) {
				t.Fatalf("%s = %v, want the kernel's error", name, err)
			}
			shaped, ok := errors.AsType[*traffic.ShapedInterfaceError](err)
			if !ok {
				t.Fatalf("%s = %v, want a traffic.ShapedInterfaceError", name, err)
			}
			if shaped.Device != "eth0" {
				t.Errorf("%s names device %q, want eth0", name, shaped.Device)
			}
			if want := "tc qdisc del dev eth0 root"; shaped.Fix != want {
				t.Errorf("%s names the fix %q, want %q", name, shaped.Fix, want)
			}
			mustSnapshots(t, b, "eth0")

			ops.linkErr = nil
			stored, err := loadTCSnapshots()
			if err != nil {
				t.Fatalf("load the stored snapshots: %v", err)
			}
			next := newBackendWithOps(ops, nil, "boot-1", stored)
			mustApplyHTB(t, next, "eth0")
			if err := next.Close(); err != nil {
				t.Fatalf("Close of the next backend: %v", err)
			}
			ops.mustRoot(t, "eth0", "fq", 1514)
		})
	}
}

// VALIDATES: a stored snapshot of another device, or of another boot, is replaced
// by the live root at the next Apply, and is never written by a release.
// PREVENTS: traffic control that fails for ever after a power loss or after a
// device was made again, and one device that gets the qdisc of another.
func TestSnapshotOfAnotherDeviceIsNeverUsed(t *testing.T) {
	otherAddress, err := net.ParseMAC("02:00:00:00:00:99")
	if err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		index   int
		address net.HardwareAddr
		boot    string
	}{
		"another ifindex":                        {index: 6, address: testLink("eth0", 6).Attrs().HardwareAddr, boot: "boot-1"},
		"another boot":                           {index: 5, address: testLink("eth0", 5).Attrs().HardwareAddr, boot: "boot-0"},
		"another address and a root not from Ze": {index: 5, address: otherAddress, boot: "boot-1"},
	} {
		stored := func(t *testing.T) (*backend, *restoreOps) {
			t.Helper()
			registerSnapshotStore(t)
			ops := &restoreOps{fakeTCOps: newFakeTCOps()}
			ops.addDevice("eth0", 5, 9000)
			old := &netlink.Dummy{Name: "eth0", Index: tt.index, HardwareAddr: tt.address}
			snap, err := newInterfaceSnapshot(old, tt.boot, originalFQ(tt.index))
			if err != nil {
				t.Fatalf("newInterfaceSnapshot: %v", err)
			}
			b := newBackendWithOps(ops, nil, "boot-1", nil)
			if err := b.storeSnapshot("eth0", snap); err != nil {
				t.Fatalf("store the snapshot: %v", err)
			}
			return b, ops
		}
		t.Run(name+", apply", func(t *testing.T) {
			b, ops := stored(t)
			mustApplyHTB(t, b, "eth0")
			ops.mustRoot(t, "eth0", "htb", 0)
			if err := b.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			ops.mustRoot(t, "eth0", "fq", 9000)
			mustSnapshots(t, b)
		})
		t.Run(name+", release", func(t *testing.T) {
			b, ops := stored(t)
			if err := b.RestoreOriginal(t.Context(), "eth0"); err != nil {
				t.Fatalf("RestoreOriginal: %v", err)
			}
			if len(ops.replaced) != 0 {
				t.Errorf("the release wrote %v to a device the snapshot is not of", ops.replaced)
			}
			ops.mustRoot(t, "eth0", "fq", 9000)
			mustSnapshots(t, b)
		})
	}
}

// VALIDATES: a device Ze shapes keeps its snapshot when its hardware address
// changes, through a restart of Ze that was not clean.
// PREVENTS: Ze's own root recorded as the original one.
func TestAddressChangeOfAShapedDeviceKeepsItsSnapshot(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	mustApplyHTB(t, b, "eth0")
	ops.classes["eth0"] = nil // so that only the snapshot rule keeps Ze's root from being recorded
	address, err := net.ParseMAC("02:00:00:00:00:99")
	if err != nil {
		t.Fatal(err)
	}
	ops.links["eth0"] = &netlink.Dummy{Name: "eth0", Index: 5, HardwareAddr: address}

	stored, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load the stored snapshots: %v", err)
	}
	next := newBackendWithOps(ops, nil, "boot-1", stored)
	mustApplyHTB(t, next, "eth0")
	if got := next.snapshots["eth0"].compareLink(ops.links["eth0"], "boot-1"); got != linkSame {
		t.Errorf("the kept snapshot compares as %d with its device, want linkSame", got)
	}
	if err := next.RestoreOriginal(t.Context(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	ops.mustRoot(t, "eth0", "fq", 1514)
}

// VALIDATES: an entry that selected its device by os-name is released although its
// config name no longer resolves, and its class names are read until then.
// PREVENTS: a device that stays shaped after a commit that reports success.
func TestRemovedEntryReleasesTheDeviceItSelected(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	names := map[string]string{"uplink": "eth0"}
	b.kernelDevice = func(name string) (string, error) {
		if device, ok := names[name]; ok {
			return device, nil
		}
		return name, nil
	}
	mustApplyHTB(t, b, "uplink")
	// The interface component publishes the new mapping first.
	delete(names, "uplink")

	got, err := b.shapedDevice("uplink")
	if err != nil {
		t.Fatalf("shapedDevice(uplink): %v", err)
	}
	if got != "eth0" {
		t.Errorf("shapedDevice(uplink) = %q, want eth0", got)
	}
	if err := b.RestoreOriginal(t.Context(), "uplink"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}
	ops.mustRoot(t, "eth0", "fq", 1514)
	mustSnapshots(t, b)
}

// VALIDATES: an entry that selects another device releases the one before it, and
// two entries that exchange their devices keep both shaped.
// PREVENTS: a device that stays shaped by an entry that left it, and one that
// loses its shaping to the entry that took it.
func TestEntryThatSelectsAnotherDeviceReleasesTheFirst(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.addDevice("eth0", 5, 1514)
	ops.addDevice("eth1", 6, 1600)
	ops.addDevice("eth2", 7, 1700)
	names := map[string]string{"lan": "eth0", "wan": "eth1"}
	b.kernelDevice = func(name string) (string, error) { return names[name], nil }
	mustApplyHTB(t, b, "lan", "wan")

	names["lan"], names["wan"] = "eth1", "eth0"
	mustApplyHTB(t, b, "lan", "wan")
	ops.mustRoot(t, "eth0", "htb", 0)
	ops.mustRoot(t, "eth1", "htb", 0)

	names["lan"] = "eth2"
	mustApplyHTB(t, b, "lan", "wan")
	ops.mustRoot(t, "eth0", "htb", 0)
	ops.mustRoot(t, "eth1", "fq", 1600)
	ops.mustRoot(t, "eth2", "htb", 0)
	mustSnapshots(t, b, "eth0", "eth2")
}
