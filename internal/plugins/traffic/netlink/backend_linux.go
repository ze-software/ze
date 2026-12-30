// Design: docs/architecture/core-design.md -- kernel traffic control backend Linux implementation
// Related: ops_linux.go -- tcOps seam for kernel traffic control operations
// Related: snapshot_linux.go -- snapshot persistence and identity validation

//go:build linux

package trafficnetlink

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/statestore"
)

var errNoRootQdiscFound = errors.New("no root qdisc found")

var errRenamedDuringRelease = errors.New("the interface was renamed again while Ze gave it its original qdisc back")

// errSnapshotPersistUnavailable gates the destructive qdisc replace: when no state
// store is registered, saveTCSnapshots silently no-ops, so replacing the operator's
// root qdisc would strand the original unrestorable across a crash/restart. The
// backend refuses to snapshot-and-replace in that state, exactly as an unresolved
// config directory did before persistence moved into the shared zefs store.
var errSnapshotPersistUnavailable = errors.New("traffic control snapshot persistence unavailable: no state store registered")

// errBackendClosed refuses to change the kernel through a backend that Close closed:
// the backend after it owns the devices and the stored snapshots.
var errBackendClosed = errors.New("trafficnetlink: this traffic control backend is closed, so it changes no interface")

// classMeta holds the Ze-configured class names and default class name for one
// OS interface so class readback can label kernel handles with operator
// names.
type classMeta struct {
	names        map[uint32]string
	defaultClass string
}

// readOnlyReader implements traffic.QdiscReader with netlink requests
// without mutating state or touching snapshot persistence. Safe for concurrent
// use.
type readOnlyReader struct {
	ops tcOps
}

// backend implements traffic.Backend and traffic.QdiscReader using
// vishvananda/netlink traffic control API. Safe for concurrent use.
type backend struct {
	mu               sync.Mutex
	ops              tcOps
	snapshotReadyErr error
	bootID           string
	snapshots        map[string]tcInterfaceSnapshot
	classNames       map[string]map[uint32]string // osName -> handle -> Ze class name
	defaultClasses   map[string]string            // osName -> Ze default class name
	closed           bool                         // set by Close; every call that writes then answers errBackendClosed

	// kernelDevice answers the kernel device of a config name now
	// (iface.ResolveDevice). Snapshots and holders are kept by that device. After an
	// error the caller MUST NOT look the name itself up: another card can have it.
	kernelDevice func(name string) (string, error)
	// holders is the config name each kernel device was last programmed for. A
	// commit publishes the new interface names before traffic control runs, so
	// kernelDevice no longer finds the device of an entry that was removed or that
	// selects another device. It is not persisted: a restart applies every
	// configured name before it releases one.
	holders map[string]string
}

var (
	_ traffic.QdiscReader = (*backend)(nil)
	_ traffic.QdiscReader = readOnlyReader{}
)

func registerReadOnlyReader() {
	if err := traffic.RegisterReader(backendName, readOnlyReader{ops: netlinkOps{}}); err != nil {
		panic("BUG: trafficnetlink: reader registration failed: " + err.Error())
	}
}

func newBackend() (traffic.Backend, error) {
	// Only a failed boot-id read gates snapshot readiness at construction, since
	// without it snapshot identity cannot be validated. Persistence availability is
	// not captured here: it is re-checked at snapshot time in ensureSnapshot against
	// the process-wide statestore, so a store registered after construction is
	// honored and a missing store blocks the destructive qdisc replace.
	bootID, bootErr := currentBootID()
	snapshots, loadErr := loadTCSnapshots()
	if loadErr != nil {
		return nil, loadErr
	}
	return newBackendWithOps(netlinkOps{}, bootErr, bootID, snapshots), nil
}

func newBackendWithOps(ops tcOps, snapshotReadyErr error, bootID string, snapshots map[string]tcInterfaceSnapshot) *backend {
	if snapshots == nil {
		snapshots = map[string]tcInterfaceSnapshot{}
	}
	return &backend{
		ops:              ops,
		snapshotReadyErr: snapshotReadyErr,
		bootID:           bootID,
		snapshots:        snapshots,
		classNames:       map[string]map[uint32]string{},
		defaultClasses:   map[string]string{},
		kernelDevice:     iface.ResolveDevice,
		holders:          map[string]string{},
	}
}

// Apply programs traffic control configuration on each named interface: snapshot the original
// root qdisc, replace it, then rebuild classes and filters. It finds every interface and
// records every original root before it changes the first one, so an entry that names no
// interface, or one that Ze refuses, changes nothing in the kernel. Removing ownership
// is explicit via RestoreOriginal or Close so callers that manage one dynamic
// interface do not accidentally remove other traffic-control-owned interfaces.
//
// ctx is accepted for interface parity with other backends but is NOT honored:
// vishvananda/netlink's traffic control operations are synchronous CGO-free syscalls with no
// ctx-aware variants. A SIGTERM mid-Apply will wait for the in-flight syscall
// to return (all syscalls here are fast in practice). Do not drop the parameter
// -- the interface would regress and tests rely on the signature.
func (b *backend) Apply(ctx context.Context, desired map[string]traffic.InterfaceQoS) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if err := verifyDesired(desired); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errBackendClosed
	}

	names := sortedDesiredNames(desired)
	links, err := b.findLinks(names)
	if err != nil {
		return err
	}
	current, err := b.recordOriginals(names, desired, links)
	if err != nil {
		return err
	}
	for _, name := range names {
		qos := desired[name]
		if err := b.applyInterface(links[name], &qos); err != nil {
			return fmt.Errorf("trafficnetlink: interface %q: %w", name, err)
		}
	}
	if err := b.releaseMoved(current); err != nil {
		return fmt.Errorf("release the devices these interfaces no longer select: %w", err)
	}
	return nil
}

// findLinks answers the link of each config name. When one does not exist, or its
// selector finds no device or several, it answers a traffic.MissingInterfaceError
// for each of them, joined. Any other failure is answered at once: the entry can
// still have its device. It changes nothing.
func (b *backend) findLinks(names []string) (map[string]netlink.Link, error) {
	links := make(map[string]netlink.Link, len(names))
	var missing []error
	for _, name := range names {
		device, err := b.kernelDevice(name)
		if iface.SelectorNamesNoSingleDevice(err) {
			missing = append(missing, &traffic.MissingInterfaceError{Interface: name, Cause: fmt.Errorf("trafficnetlink: %w", err)})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("trafficnetlink: %w", err)
		}
		link, err := b.ops.linkByName(device)
		if _, gone := errors.AsType[netlink.LinkNotFoundError](err); gone {
			missing = append(missing, &traffic.MissingInterfaceError{Interface: name, Cause: fmt.Errorf("trafficnetlink: interface %q: %w", name, err)})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("trafficnetlink: interface %q: %w", name, err)
		}
		links[name] = link
	}
	if len(missing) > 0 {
		return nil, errors.Join(missing...)
	}
	return links, nil
}

// recordOriginals makes sure that the root qdisc before Ze is recorded for each
// link, with the ingress policer that desired wants there, and answers the kernel
// device of each config name. For each name that ensureSnapshot refuses it answers a
// traffic.RefusedInterfaceError, joined. Any other failure is answered at once. It
// changes nothing in the kernel. The caller MUST hold b.mu.
func (b *backend) recordOriginals(names []string, desired map[string]traffic.InterfaceQoS, links map[string]netlink.Link) (map[string]string, error) {
	devices := make(map[string]string, len(names))
	var refusals []error
	for _, name := range names {
		link := links[name]
		qos := desired[name]
		err := b.ensureSnapshot(link, qos.Ingress.Set(), qos.Egress.Set(), qos.Qdisc.Type != 0)
		if refused, ok := errors.AsType[*traffic.RefusedInterfaceError](err); ok {
			refusals = append(refusals, &traffic.RefusedInterfaceError{
				Interface: name,
				Fix:       refused.Fix,
				Cause:     fmt.Errorf("trafficnetlink: interface %q: %w", name, refused.Cause),
			})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("trafficnetlink: interface %q: snapshot original qdisc: %w", name, err)
		}
		// Now and not once it is programmed, so that the undo of an Apply which stops
		// before that forgets the snapshot too.
		device := link.Attrs().Name
		devices[name] = device
		b.holders[device] = name
	}
	if len(refusals) > 0 {
		return nil, errors.Join(refusals...)
	}
	return devices, nil
}

func (b *backend) applyInterface(link netlink.Link, qos *traffic.InterfaceQoS) error {
	linkIdx := link.Attrs().Index
	osName := link.Attrs().Name

	if qos.Qdisc.Type == 0 {
		// Switching from root qdisc to egress policer restores the original root first.
		if snap := b.snapshots[osName]; snap.hasRootSnapshot() {
			if err := b.restoreRoot(link, snap); err != nil {
				return fmt.Errorf("restore root qdisc before egress policer: %w", err)
			}
			snap.Qdisc = tcQdiscSnapshot{}
			delete(b.classNames, osName)
			delete(b.defaultClasses, osName)
			if err := b.storeSnapshot(osName, snap); err != nil {
				return err
			}
		}
		if err := b.applyEgressPolicer(link, qos.Egress); err != nil {
			return err
		}
	} else {
		// Switching from egress policer to root qdisc drops the stale egress filter.
		if b.snapshots[osName].EgressPolicer {
			if err := errors.Join(b.removeEgressPolicer(link), b.saveSnapshots()); err != nil {
				return fmt.Errorf("remove egress policer before qdisc replace: %w", err)
			}
		}
		// Replace root qdisc.
		rootQdisc, err := translateQdisc(qos.Qdisc, linkIdx)
		if err != nil {
			return fmt.Errorf("translate qdisc: %w", err)
		}
		if err := b.replaceRootQdisc(link, rootQdisc); err != nil {
			return fmt.Errorf("qdisc replace: %w", err)
		}

		// Replacing the root qdisc drops every prior class in the kernel; clear
		// cached class metadata now so a partial class-install failure never
		// leaves stale Ze names behind.
		delete(b.classNames, osName)
		delete(b.defaultClasses, osName)

		// Add classes under root qdisc (for classful qdiscs like HTB/HFSC).
		rootHandle := rootQdisc.Attrs().Handle
		names := make(map[uint32]string, len(qos.Qdisc.Classes))
		for i, tc := range qos.Qdisc.Classes {
			class, err := translateClass(qos.Qdisc.Type, tc, linkIdx, rootHandle, uint32(i+1))
			if err != nil {
				return fmt.Errorf("class %q: translate: %w", tc.Name, err)
			}
			if err := b.ops.classAdd(class); err != nil {
				return fmt.Errorf("class %q: add: %w", tc.Name, err)
			}

			// Add filters for this class.
			classHandle := class.Attrs().Handle
			names[classHandle] = tc.Name
			for _, f := range tc.Filters {
				filters, err := translateFilter(f, linkIdx, rootHandle, classHandle)
				if err != nil {
					return fmt.Errorf("class %q filter: %w", tc.Name, err)
				}
				for _, filter := range filters {
					if err := b.ops.filterAdd(filter); err != nil {
						return fmt.Errorf("class %q filter add: %w", tc.Name, err)
					}
				}
			}
		}

		if len(names) > 0 {
			b.classNames[osName] = names
			if qos.Qdisc.DefaultClass != "" {
				b.defaultClasses[osName] = qos.Qdisc.DefaultClass
			}
		}
	}

	// The egress qdisc or policer above shapes/polices download traffic toward
	// the subscriber. The upload direction arrives on the ingress hook
	// (policer_linux.go).
	return b.applyIngressPolicer(link, qos.Ingress)
}

// replaceRootQdisc installs desired, which MUST name a handle, as a new root. When
// the live root has that handle, Linux changes it and installs no new qdisc
// (tc_modify_qdisc, net/sched/sch_api.c): HTB has no change callback and returns
// EINVAL, another kind is refused, and stale classes and filters can stay. So that
// root is deleted first.
// Both callers retain the durable original snapshot until restoration succeeds.
func (b *backend) replaceRootQdisc(link netlink.Link, desired netlink.Qdisc) error {
	live, _, err := b.liveRoot(link)
	if err != nil {
		return err
	}
	return b.replaceRoot(live, desired)
}

// liveRoot answers the root qdisc of link and every qdisc it has. The root is
// hiddenRoot when the kernel lists none.
func (b *backend) liveRoot(link netlink.Link) (netlink.Qdisc, []netlink.Qdisc, error) {
	qdiscs, err := b.ops.qdiscList(link)
	if err != nil {
		return nil, nil, fmt.Errorf("list qdiscs: %w", err)
	}
	root, err := rootQdisc(qdiscs)
	if errors.Is(err, errNoRootQdiscFound) {
		return hiddenRoot(link.Attrs().Index), qdiscs, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return root, qdiscs, nil
}

// replaceRoot is replaceRootQdisc for a caller that read live, the live root.
func (b *backend) replaceRoot(live, desired netlink.Qdisc) error {
	if live.Attrs().Handle == desired.Attrs().Handle {
		if err := b.ops.qdiscDel(live); err != nil {
			return fmt.Errorf("delete the root qdisc before its replacement: %w", err)
		}
	}
	return b.ops.qdiscReplace(desired)
}

// replaceRootFix is the command that gives device a root qdisc Ze can record and
// put back, whatever qdiscs it has now. fq holds no classes.
func replaceRootFix(device string, qdiscs []netlink.Qdisc) string {
	return "tc qdisc replace dev " + device + " root handle " + freeRootHandle(qdiscs) + " fq"
}

// deleteRootFix is the command that removes the root qdisc of device. The kernel
// then runs its own root there.
func deleteRootFix(device string) string { return "tc qdisc del dev " + device + " root" }

// unrecordedRootError refuses a root with Ze's handle that no snapshot describes.
// Deleting it brings the kernel's own root back, which Ze accepts whatever its
// kind.
func unrecordedRootError(device, kind string) error {
	return &traffic.RefusedInterfaceError{
		Fix:   deleteRootFix(device),
		Cause: fmt.Errorf("its root qdisc %q has handle 1:0, the one Ze gives its own, and Ze has no record of the qdisc before it, so Ze could not restore the interface later", kind),
	}
}

// ensureSnapshot records the root qdisc of link (when replaceRoot is true), unless
// it is recorded already. A root that somebody installed in place of Ze's takes the
// place of the recorded one. With ingress or egress policers set, it records those
// policers too before the caller installs them: after a crash, the next Ze removes
// only what is recorded.
//
// For a root that Ze could not give back later, and for a filter of somebody else in
// the place of a policer, it answers a traffic.RefusedInterfaceError without the name
// of the config entry. The caller MUST hold b.mu.
func (b *backend) ensureSnapshot(link netlink.Link, ingress, egress, replaceRoot bool) error {
	name := link.Attrs().Name
	// First, because without a boot id every stored snapshot looks foreign.
	if b.snapshotReadyErr != nil {
		return b.snapshotReadyErr
	}
	if ingress {
		if err := b.refuseIngressFilter(link); err != nil {
			return err
		}
	}
	if egress {
		if err := b.refuseEgressFilter(link); err != nil {
			return err
		}
	}
	kept, err := b.keepSnapshot(link)
	if err != nil {
		return err
	}
	if !kept && b.renameSeen(link) {
		if _, err := b.followRenames(); err != nil {
			return err
		}
		kept, err = b.keepSnapshot(link)
		if err != nil {
			return err
		}
	}
	if kept {
		snap := b.snapshots[name]
		if replaceRoot && !snap.hasRootSnapshot() {
			rootSnap, err := b.captureRootSnapshot(link)
			if err != nil {
				return err
			}
			snap.Qdisc = rootSnap
			if err := b.storeSnapshot(name, snap); err != nil {
				return err
			}
		}
		if ingress {
			return b.recordPolicers(name, ingress, egress)
		}
		if egress {
			return b.recordPolicers(name, ingress, egress)
		}
		return nil
	}
	// Persistence interlock: a NEW snapshot is only durable if a state store is
	// registered. With none, saveSnapshots no-ops, so replacing the root qdisc
	// would leave the original unrestorable after a restart. Bail BEFORE the
	// caller's qdiscReplace rather than destroy state we cannot persist.
	if statestore.Store() == nil {
		return errSnapshotPersistUnavailable
	}
	attrs := link.Attrs()
	snap := tcInterfaceSnapshot{
		Interface:     attrs.Name,
		IfIndex:       attrs.Index,
		HardwareAddr:  attrs.HardwareAddr.String(),
		BootID:        b.bootID,
		Policer:       ingress,
		EgressPolicer: egress,
	}
	if replaceRoot {
		rootSnap, err := b.captureRootSnapshot(link)
		if err != nil {
			return err
		}
		snap.Qdisc = rootSnap
	}
	return b.replaceSnapshots(name, snap)
}

func (b *backend) captureRootSnapshot(link netlink.Link) (tcQdiscSnapshot, error) {
	name := link.Attrs().Name
	root, qdiscs, err := b.liveRoot(link)
	if err != nil {
		return tcQdiscSnapshot{}, err
	}
	if root.Attrs().Handle == tcHandle(0) {
		return tcQdiscSnapshot{}, unrecordedRootError(name, root.Type())
	}
	// The kind first: an mq that somebody installed has a class for each queue, and
	// the refusal of a class would not name the kind.
	snap, err := newInterfaceSnapshot(link, b.bootID, root)
	if err != nil {
		return tcQdiscSnapshot{}, &traffic.RefusedInterfaceError{Fix: replaceRootFix(name, qdiscs), Cause: err}
	}
	// The kernel makes its own root again with the classes it gave it, those of mq,
	// but not with a filter that somebody added.
	if !snap.Qdisc.restoredByDelete() {
		if err := b.refuseClasses(link, root, qdiscs); err != nil {
			return tcQdiscSnapshot{}, err
		}
	}
	if err := b.refuseFilters(link, root, qdiscs); err != nil {
		return tcQdiscSnapshot{}, err
	}
	return snap.Qdisc, nil
}

// replaceSnapshots records snap for device in place of every snapshot of that device
// from this boot, one under an earlier name included, and persists it. Ze's policers
// are not below the root, so snap takes over what they say of them. When the store
// refuses, the record is what it was. The caller MUST hold b.mu.
func (b *backend) replaceSnapshots(device string, snap tcInterfaceSnapshot) error {
	snapshots := maps.Clone(b.snapshots)
	for name, old := range b.snapshots {
		if old.BootID == b.bootID && old.IfIndex == snap.IfIndex {
			snap.Policer = snap.Policer || old.Policer
			snap.EgressPolicer = snap.EgressPolicer || old.EgressPolicer
			delete(snapshots, name)
		}
	}
	snapshots[device] = snap
	if err := saveTCSnapshots(snapshots); err != nil {
		return err
	}
	b.snapshots = snapshots
	return nil
}

// refuseClasses refuses a root that has classes. qdiscs is every qdisc of link.
//
// A classless root holds no class state, also when Linux lists classes of it, as it
// does for tbf. The one of tbf or netem can hold a qdisc that somebody put there,
// and Ze could not give that one back.
func (b *backend) refuseClasses(link netlink.Link, root netlink.Qdisc, qdiscs []netlink.Qdisc) error {
	if isClasslessQdisc(root) {
		below := qdiscBelow(root, qdiscs)
		if below == nil {
			return nil
		}
		return &traffic.RefusedInterfaceError{
			Fix:   replaceRootFix(link.Attrs().Name, qdiscs),
			Cause: fmt.Errorf("qdisc %q has a qdisc %q below it, which backend kernel cannot snapshot", root.Type(), below.Type()),
		}
	}
	classes, err := b.ops.classList(link, root.Attrs().Handle)
	if err != nil {
		return fmt.Errorf("list classes for qdisc %q: %w", root.Type(), err)
	}
	if len(classes) == 0 {
		return nil
	}
	return &traffic.RefusedInterfaceError{
		Fix:   replaceRootFix(link.Attrs().Name, qdiscs),
		Cause: fmt.Errorf("qdisc %q has %d class(es); backend kernel cannot snapshot class state exactly", root.Type(), len(classes)),
	}
}

// refuseFilters refuses a root that has filters. For a root with handle 0 Linux
// lists the filters of the root (tc_dump_tfilter, net/sched/cls_api.c). qdiscs is
// every qdisc of link.
func (b *backend) refuseFilters(link netlink.Link, root netlink.Qdisc, qdiscs []netlink.Qdisc) error {
	filters, err := b.ops.filterList(link, root.Attrs().Handle)
	if err != nil {
		return fmt.Errorf("list filters for qdisc %q: %w", root.Type(), err)
	}
	if len(filters) == 0 {
		return nil
	}
	return &traffic.RefusedInterfaceError{
		Fix:   replaceRootFix(link.Attrs().Name, qdiscs),
		Cause: fmt.Errorf("qdisc %q has %d filter(s); backend kernel cannot snapshot filter state exactly", root.Type(), len(filters)),
	}
}

func rootQdisc(qdiscs []netlink.Qdisc) (netlink.Qdisc, error) {
	for _, qdisc := range qdiscs {
		if qdisc.Attrs().Parent == netlink.HANDLE_ROOT {
			return qdisc, nil
		}
	}
	return nil, errNoRootQdiscFound
}

// RestoreOriginal restores and drops the pre-Ze qdisc snapshot for ifaceName.
func (b *backend) RestoreOriginal(ctx context.Context, ifaceName string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errBackendClosed
	}
	if len(b.devicesHeldBy(ifaceName)) == 0 {
		device, err := b.kernelDevice(ifaceName)
		// refuse-by-default: guards RestoreOriginal -- no device is programmed for this name and it selects none, so there is nothing to give back; RestoreLeftovers releases what an earlier Ze shaped
		if iface.SelectorNamesNoSingleDevice(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("trafficnetlink: %w", err)
		}
		// refuse-by-default: guards RestoreOriginal -- the device now belongs to another config name, which still shapes it
		if _, held := b.holders[device]; held {
			return nil
		}
		return b.restoreOriginalLocked(device)
	}
	return b.releaseDevices(func() []string { return b.devicesHeldBy(ifaceName) })
}

// RestoreLeftovers restores and drops the snapshot of every device that no Apply of
// this backend programmed. An earlier Ze shaped it, and crashed before it released
// it.
func (b *backend) RestoreLeftovers(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errBackendClosed
	}
	return b.releaseDevices(func() []string {
		var left []string
		for _, device := range slices.Sorted(maps.Keys(b.snapshots)) {
			if _, held := b.holders[device]; !held {
				left = append(left, device)
			}
		}
		return left
	})
}

// devicesHeldBy answers the kernel devices last programmed for the config name
// ifaceName, sorted. There is more than one only after an Apply that failed. The
// caller MUST hold b.mu.
func (b *backend) devicesHeldBy(ifaceName string) []string {
	var devices []string
	for _, device := range slices.Sorted(maps.Keys(b.holders)) {
		if b.holders[device] == ifaceName {
			devices = append(devices, device)
		}
	}
	return devices
}

// shapedDevice answers the kernel device programmed for the config name ifaceName,
// or the one the name resolves to when none is.
func (b *backend) shapedDevice(ifaceName string) (string, error) {
	resolved, err := b.kernelDevice(ifaceName)
	b.mu.Lock()
	defer b.mu.Unlock()
	devices := b.devicesHeldBy(ifaceName)
	if len(devices) == 0 {
		return resolved, err
	}
	if slices.Contains(devices, resolved) {
		return resolved, nil
	}
	return devices[0], nil
}

// releaseMoved releases each device that a config name of current held before
// this Apply and no longer selects. current maps those names to their devices.
// The caller MUST hold b.mu.
func (b *backend) releaseMoved(current map[string]string) error {
	return b.releaseDevices(func() []string {
		var left []string
		for _, device := range slices.Sorted(maps.Keys(b.holders)) {
			now, applied := current[b.holders[device]]
			if !applied {
				continue
			}
			if now != device {
				left = append(left, device)
			}
		}
		return left
	})
}

// identifyLink answers whether link is the device snap was taken of: linkSame,
// linkAddressChanged for that device with a new hardware address, or linkOther.
// When the address alone differs, the live root decides. Only the device Ze
// shaped has Ze's root handle, and to forget its snapshot would make Ze record
// its own qdisc as the original one.
func (b *backend) identifyLink(link netlink.Link, snap tcInterfaceSnapshot) (linkIdentity, error) {
	identity := snap.compareLink(link, b.bootID)
	if identity != linkAddressChanged {
		return identity, nil
	}
	if !snap.hasRootSnapshot() {
		return linkAddressChanged, nil
	}
	root, _, err := b.liveRoot(link)
	if err != nil {
		return linkIdentityUnspecified, err
	}
	if root.Attrs().Handle != tcHandle(0) {
		return linkOther, nil
	}
	return linkAddressChanged, nil
}

// storeSnapshot records snap for device and persists it. When that fails, the
// record is what it was.
func (b *backend) storeSnapshot(device string, snap tcInterfaceSnapshot) error {
	previous, had := b.snapshots[device]
	b.snapshots[device] = snap
	err := b.saveSnapshots()
	if err == nil {
		return nil
	}
	if had {
		b.snapshots[device] = previous
	} else {
		delete(b.snapshots, device)
	}
	return err
}

// forgetDevice drops what the backend remembers of device: its snapshot, on disk
// too, its class names and its holder. When the store refuses, it keeps them.
func (b *backend) forgetDevice(device string) error {
	if snap, ok := b.snapshots[device]; ok {
		delete(b.snapshots, device)
		if err := b.saveSnapshots(); err != nil {
			b.snapshots[device] = snap
			return err
		}
	}
	delete(b.classNames, device)
	delete(b.defaultClasses, device)
	delete(b.holders, device)
	return nil
}

// restoreOriginalLocked gives the kernel device its pre-Ze root qdisc back and
// forgets the device, under its new name when it was renamed. A device that is
// gone holds nothing of Ze, because the kernel dropped Ze's qdisc with it. Its
// snapshot is forgotten and never written to a device that took the name. A device
// with a new hardware address and a root that is not Ze's loses Ze's policer alone.
//
// A device that can still be shaped answers a traffic.ShapedInterfaceError. The
// caller MUST hold b.mu.
func (b *backend) restoreOriginalLocked(device string) error {
	snap, ok := b.snapshots[device]
	if !ok {
		return b.forgetDevice(device)
	}
	if b.snapshotReadyErr != nil {
		return b.stillShaped(device, b.snapshotReadyErr)
	}
	found, err := b.restoreNamed(device)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	// The device has not this name any more. It is gone only when no device has
	// its index: a renamed one still has Ze's qdisc.
	moved, err := b.followRenames()
	if err != nil {
		return b.stillShaped(device, err)
	}
	now, renamed := moved[device]
	// refuse-by-default: guards releaseDevices -- a device that is not found under any name is gone or has a root that is not Ze's, so there is no root to give back
	if !renamed {
		// The device can still be there: identifyLink gives it up when its address
		// changed and its root is not Ze's. That root stays, and Ze's policer goes.
		if err := b.removeSnapshotPolicer(snap); err != nil {
			return err
		}
		// Another device can have taken the name, with its own snapshot.
		if b.snapshots[device].IfIndex == snap.IfIndex {
			return b.forgetDevice(device)
		}
		return nil
	}
	found, err = b.restoreNamed(now)
	if err != nil {
		return err
	}
	if !found {
		return b.stillShaped(now, errRenamedDuringRelease)
	}
	return nil
}

// restoreNamed gives the device that has the name device now its original root
// back and forgets it. found is false when no device has that name, or another
// one than the snapshot was taken of, and then nothing changed. The caller MUST
// hold b.mu, and device MUST have a snapshot.
func (b *backend) restoreNamed(device string) (found bool, err error) {
	snap := b.snapshots[device]
	link, err := b.ops.linkByName(device)
	if _, gone := errors.AsType[netlink.LinkNotFoundError](err); gone {
		return false, nil
	}
	if err != nil {
		return false, b.stillShaped(device, err)
	}
	identity, err := b.identifyLink(link, snap)
	if err != nil {
		return false, b.stillShaped(device, err)
	}
	if identity == linkOther {
		return false, nil
	}
	if err := b.writeOriginal(link, snap); err != nil {
		return false, err
	}
	return true, b.forgetDevice(device)
}

// keepSnapshot reports whether the snapshot under the name of link is of link,
// and stays. It does not stay when somebody else installed the live root: Apply
// replaces that root, so that is the one to give back later. It stores the new
// address of a device whose address changed. The caller MUST hold b.mu.
func (b *backend) keepSnapshot(link netlink.Link) (bool, error) {
	name := link.Attrs().Name
	snap, ok := b.snapshots[name]
	if !ok {
		return false, nil
	}
	identity, err := b.identifyLink(link, snap)
	if err != nil {
		return false, err
	}
	if identity == linkOther {
		return false, nil
	}
	if !snap.hasRootSnapshot() {
		if identity == linkAddressChanged {
			snap.HardwareAddr = link.Attrs().HardwareAddr.String()
			return true, b.storeSnapshot(name, snap)
		}
		return true, nil
	}
	root, _, err := b.liveRoot(link)
	if err != nil {
		return false, err
	}
	if foreignRoot(root) {
		return false, nil
	}
	if identity == linkAddressChanged {
		snap.HardwareAddr = link.Attrs().HardwareAddr.String()
		return true, b.storeSnapshot(name, snap)
	}
	return true, nil
}

// writeOriginal removes Ze's ingress and egress policers from link and puts the root
// qdisc of snap back when snap recorded one. It tries all of them, so that one failure
// does not leave both limits. The error is a traffic.ShapedInterfaceError whose fix
// removes what is left. snap MUST be the snapshot under the name of link and of that
// device. The caller MUST hold b.mu.
func (b *backend) writeOriginal(link netlink.Link, snap tcInterfaceSnapshot) error {
	device := link.Attrs().Name
	// A policer left on either hook rate-limits whoever gets this interface next,
	// and a pppN number is reused as soon as the subscriber count drops.
	policerErr := errors.Join(b.removeIngressPolicer(link), b.removeEgressPolicer(link))
	if snap.hasRootSnapshot() {
		if err := b.restoreRoot(link, snap); err != nil {
			// The snapshot stays, and the store has to say which policers do.
			return b.stillShaped(device, errors.Join(policerErr, err, b.saveSnapshots()))
		}
	}
	if policerErr != nil {
		return stillPolicedSnapshot(device, b.snapshots[device], errors.Join(policerErr, b.saveSnapshots()))
	}
	return nil
}

// restoreRoot puts the root qdisc of snap back on link. A root that has neither Ze's
// handle nor the kernel's 0 was installed by somebody else since, and stays.
func (b *backend) restoreRoot(link netlink.Link, snap tcInterfaceSnapshot) error {
	live, _, err := b.liveRoot(link)
	if err != nil {
		return err
	}
	if foreignRoot(live) {
		return nil
	}
	if snap.Qdisc.restoredByDelete() {
		// The kernel runs its own root already after a failed install, or after somebody
		// ran `tc qdisc del dev <device> root`, and Linux answers ENOENT to a delete.
		if live.Attrs().Handle == 0 {
			return nil
		}
		if err := b.ops.qdiscDel(live); err != nil {
			return fmt.Errorf("restore original %q by deleting the root qdisc: %w", snap.Qdisc.Type, err)
		}
		return nil
	}
	qdisc, err := snap.Qdisc.toNetlink(link.Attrs().Index)
	if err != nil {
		return err
	}
	if err := b.replaceRoot(live, qdisc); err != nil {
		return fmt.Errorf("restore qdisc %q: %w", qdisc.Type(), err)
	}
	return nil
}

func (b *backend) saveSnapshots() error {
	return saveTCSnapshots(b.snapshots)
}

func (b *backend) snapshotMetaFor(osName string) classMeta {
	b.mu.Lock()
	defer b.mu.Unlock()
	return classMeta{
		names:        maps.Clone(b.classNames[osName]),
		defaultClass: b.defaultClasses[osName],
	}
}

func (b *backend) snapshotAllMeta() map[string]classMeta {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.classNames) == 0 && len(b.defaultClasses) == 0 {
		return nil
	}
	out := make(map[string]classMeta, max(len(b.classNames), len(b.defaultClasses)))
	for osName, names := range b.classNames {
		out[osName] = classMeta{
			names:        maps.Clone(names),
			defaultClass: b.defaultClasses[osName],
		}
	}
	for osName, def := range b.defaultClasses {
		if _, ok := out[osName]; !ok {
			out[osName] = classMeta{defaultClass: def}
		}
	}
	return out
}

// ListQdiscs returns current traffic control state and live statistics for an
// interface.
func (b *backend) ListQdiscs(ifaceName string) (traffic.InterfaceQoS, error) {
	osName, err := b.shapedDevice(ifaceName)
	if err != nil {
		return traffic.InterfaceQoS{}, fmt.Errorf("trafficnetlink: %w", err)
	}
	return readQdiscForInterface(b.ops, ifaceName, osName, b.snapshotMetaFor(osName))
}

// ListAllQdiscs returns current traffic control state and live statistics for
// all kernel links using one bulk qdisc dump.
func (b *backend) ListAllQdiscs() ([]traffic.InterfaceQoS, error) {
	return readAllQdiscs(b.ops, b.snapshotAllMeta())
}

// ListQdiscs returns current traffic control state and live statistics for an
// interface without Ze class-name metadata.
func (r readOnlyReader) ListQdiscs(ifaceName string) (traffic.InterfaceQoS, error) {
	osName, err := iface.ResolveDevice(ifaceName)
	if err != nil {
		return traffic.InterfaceQoS{}, fmt.Errorf("trafficnetlink: %w", err)
	}
	return readQdiscForInterface(r.ops, ifaceName, osName, classMeta{})
}

// ListAllQdiscs returns current traffic control state and live statistics for
// all kernel links without Ze class-name metadata.
func (r readOnlyReader) ListAllQdiscs() ([]traffic.InterfaceQoS, error) {
	return readAllQdiscs(r.ops, nil)
}

func readQdiscForInterface(ops tcOps, ifaceName, osName string, meta classMeta) (traffic.InterfaceQoS, error) {
	link, err := ops.linkByName(osName)
	if err != nil {
		return traffic.InterfaceQoS{}, fmt.Errorf("trafficnetlink: interface %q: %w", ifaceName, err)
	}

	qdiscs, err := ops.qdiscList(link)
	if err != nil {
		return traffic.InterfaceQoS{}, fmt.Errorf("trafficnetlink: list qdiscs: %w", err)
	}

	var root netlink.Qdisc
	for _, q := range qdiscs {
		if q.Attrs().Parent == netlink.HANDLE_ROOT {
			root = q
			break
		}
	}

	qos, err := buildInterfaceQoS(ops, link, ifaceName, root, meta.names, meta.defaultClass)
	if err != nil {
		return traffic.InterfaceQoS{}, fmt.Errorf("trafficnetlink: interface %q: %w", ifaceName, err)
	}
	return qos, nil
}

func readAllQdiscs(ops tcOps, allMeta map[string]classMeta) ([]traffic.InterfaceQoS, error) {
	links, err := ops.linkList()
	if err != nil {
		return nil, fmt.Errorf("trafficnetlink: list links: %w", err)
	}
	qdiscs, err := ops.qdiscList(nil)
	if err != nil {
		return nil, fmt.Errorf("trafficnetlink: list qdiscs: %w", err)
	}

	rootsByIndex := make(map[int]netlink.Qdisc, len(links))
	for _, q := range qdiscs {
		attrs := q.Attrs()
		if attrs.Parent == netlink.HANDLE_ROOT {
			rootsByIndex[attrs.LinkIndex] = q
		}
	}

	slices.SortFunc(links, func(a, b netlink.Link) int {
		return cmp.Compare(a.Attrs().Name, b.Attrs().Name)
	})

	result := make([]traffic.InterfaceQoS, 0, len(links))
	for _, link := range links {
		attrs := link.Attrs()
		meta := allMeta[attrs.Name]
		qos, err := buildInterfaceQoS(ops, link, attrs.Name, rootsByIndex[attrs.Index], meta.names, meta.defaultClass)
		if err != nil {
			if isLinkVanishedErr(err) {
				continue
			}
			return nil, fmt.Errorf("trafficnetlink: interface %q: %w", attrs.Name, err)
		}
		result = append(result, qos)
	}
	return result, nil
}

func isLinkVanishedErr(err error) bool {
	return errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENODEV)
}

// extractQdiscStats converts kernel qdisc and class statistics to traffic.QdiscStats.
// Returns nil when the netlink reply carries no statistics, keeping absent telemetry
// distinct from real zero counters.
func extractQdiscStats(s *netlink.ClassStatistics) *traffic.QdiscStats {
	if s == nil {
		return nil
	}
	if s.Basic == nil && s.Queue == nil {
		return nil
	}
	stats := &traffic.QdiscStats{}
	if s.Basic != nil {
		stats.Bytes = s.Basic.Bytes
		stats.Packets = uint64(s.Basic.Packets)
	}
	if s.Queue != nil {
		stats.Qlen = s.Queue.Qlen
		stats.Backlog = s.Queue.Backlog
		stats.Drops = s.Queue.Drops
		stats.Requeues = s.Queue.Requeues
		stats.Overlimits = s.Queue.Overlimits
	}
	return stats
}

func buildInterfaceQoS(
	ops tcOps,
	link netlink.Link,
	ifaceName string,
	root netlink.Qdisc,
	classNames map[uint32]string,
	defaultClass string,
) (traffic.InterfaceQoS, error) {
	qos := traffic.InterfaceQoS{Interface: ifaceName}
	if root == nil {
		return qos, nil
	}

	rootAttrs := root.Attrs()
	qos.Qdisc.Kind = root.Type()
	qos.Qdisc.Type = raiseQdiscType(root)
	qos.Qdisc.Handle = formatTCHandle(rootAttrs.Handle)
	qos.Qdisc.Stats = extractQdiscStats((*netlink.ClassStatistics)(rootAttrs.Statistics))

	if tbf, ok := root.(*netlink.Tbf); ok {
		if tbf.Rate > math.MaxUint64/8 {
			return traffic.InterfaceQoS{}, fmt.Errorf("tbf readback rate %d bytes/s overflows bits/s", tbf.Rate)
		}
		qos.Qdisc.RateBps = tbf.Rate * 8
	}

	if !isClasslessQdisc(root) {
		classes, err := readClassesForRoot(ops, link, rootAttrs.Handle, classNames)
		if err != nil {
			return traffic.InterfaceQoS{}, err
		}
		qos.Qdisc.Classes = classes
	}

	qos.Qdisc.DefaultClass = resolveDefaultClass(root, classNames, defaultClass)
	return qos, nil
}

func readClassesForRoot(
	ops tcOps,
	link netlink.Link,
	rootHandle uint32,
	classNames map[uint32]string,
) ([]traffic.TrafficClass, error) {
	kernelClasses, err := ops.classList(link, rootHandle)
	if err != nil {
		return nil, fmt.Errorf("list classes: %w", err)
	}
	if len(kernelClasses) == 0 {
		return []traffic.TrafficClass{}, nil
	}
	slices.SortFunc(kernelClasses, func(a, b netlink.Class) int {
		return cmp.Compare(a.Attrs().Handle, b.Attrs().Handle)
	})

	classes := make([]traffic.TrafficClass, 0, len(kernelClasses))
	for _, cls := range kernelClasses {
		attrs := cls.Attrs()
		handle := formatTCHandle(attrs.Handle)
		name := classNames[attrs.Handle]
		if name == "" {
			name = handle
		}
		tc := traffic.TrafficClass{
			Name:   name,
			Handle: handle,
			Stats:  extractQdiscStats(attrs.Statistics),
		}
		if htb, ok := cls.(*netlink.HtbClass); ok {
			if htb.Rate > math.MaxUint64/8 {
				return nil, fmt.Errorf("htb class %s readback rate %d bytes/s overflows bits/s", handle, htb.Rate)
			}
			if htb.Ceil > math.MaxUint64/8 {
				return nil, fmt.Errorf("htb class %s readback ceil %d bytes/s overflows bits/s", handle, htb.Ceil)
			}
			tc.Rate = htb.Rate * 8
			tc.Ceil = htb.Ceil * 8
			tc.Priority = uint8(min(htb.Prio, math.MaxUint8))
		}
		classes = append(classes, tc)
	}
	return classes, nil
}

func resolveDefaultClass(root netlink.Qdisc, classNames map[uint32]string, defaultClass string) string {
	if defaultClass != "" {
		return defaultClass
	}
	var defMinor uint32
	switch q := root.(type) {
	case *netlink.Htb:
		defMinor = q.Defcls
	case *netlink.Hfsc:
		defMinor = uint32(q.Defcls)
	default:
		return ""
	}
	if defMinor == 0 {
		return ""
	}
	defHandle := tcHandle(defMinor)
	if major := root.Attrs().Handle & 0xFFFF0000; major != 0 {
		defHandle = major | (defMinor & 0xFFFF)
	}
	if name := classNames[defHandle]; name != "" {
		return name
	}
	return formatTCHandle(defHandle)
}

// Close restores qdiscs still owned by this backend instance. The snapshot of a
// device that could not be restored stays in the store. The device still has
// Ze's root, and without the snapshot the next start would take that root for
// the original one.
//
// A caller can still hold this backend, so nothing changes the kernel or the store
// through it afterwards.
func (b *backend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errBackendClosed
	}
	b.closed = true
	err := b.releaseDevices(func() []string { return sortedSnapshotNames(b.snapshots) })
	clear(b.classNames)
	clear(b.defaultClasses)
	clear(b.holders)
	return err
}

func sortedDesiredNames(desired map[string]traffic.InterfaceQoS) []string {
	names := make([]string, 0, len(desired))
	for name := range desired {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func sortedSnapshotNames(snapshots map[string]tcInterfaceSnapshot) []string {
	names := make([]string, 0, len(snapshots))
	for name := range snapshots {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
