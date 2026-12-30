// Design: docs/architecture/core-design.md -- tc ingress policer translation
// Related: translate_linux.go -- root-qdisc translation, which is the egress half
// Related: backend_linux.go -- the Apply and RestoreOriginal call sites

//go:build linux

package trafficnetlink

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/traffic"
)

// The ingress hook at handle ffff: is a SHARED attachment point, and the
// policer is its third owner. The mirror installs mirred filters at priority 1
// (internal/plugins/iface/netlink/mirror_linux.go), flow-export sampling
// installs its sample filter at priority 100
// (internal/plugins/flowexport/sampling, SampleFilterPriority), and this
// backend installs the subscriber upload policer at 200.
//
// 200 is LAST on purpose. The kernel walks the filter chain in priority order
// and stops at the first filter that returns a verdict, so the policer running
// last is the only placement under which neither existing owner's behavior
// changes: a mirror or a sample still sees the packet, and only then does the
// policer decide whether it is within the subscriber's rate.
//
// The qdisc itself is added, never replaced, and teardown removes this
// priority rather than the qdisc: replacing or deleting the qdisc object drops
// every filter of every subsystem on both hooks.
const (
	// policerFilterPriority is the tc filter priority the ingress policer owns.
	policerFilterPriority uint16 = 200
	// policerQdiscHandleMajor is the major number of the ingress-side qdisc
	// handle, ffff:0. The mirror and sampling paths spell the same handle.
	policerQdiscHandleMajor uint16 = 0xffff
)

// policerMTUBytes bounds the largest packet the token bucket can admit: the
// kernel treats anything above it as exceeding, whatever the bucket holds. The
// ingress hook runs AFTER generic receive offload, so a packet arriving here
// can be a coalesced segment far larger than the link MTU. 64 KiB is the
// largest such segment, so this admits every real packet and lets the rate
// alone decide.
const policerMTUBytes uint32 = 64 * 1024

// policerRateBpsMax is the largest rate the kernel can carry. TCA_POLICE_TBF
// holds the rate as a uint32 of BYTES per second, so the bound in bits is that
// value times eight, about 34.359 Gbit/s. A rate above it is refused rather
// than truncated: a truncated rate polices at a wrapped value, which is
// silently wrong in the direction that lets traffic through.
const policerRateBpsMax uint64 = uint64(^uint32(0)) * 8

// errPolicerBurstOverflow names the second uint32 bound. A burst is 100ms of
// the rate, so it can only overflow for a rate the bound above already
// refuses; the check stays because the burst arrives from the caller rather
// than from the rate.
var errPolicerBurstOverflow = errors.New("trafficnetlink: policer burst does not fit the kernel's uint32 byte count")

// ingressClsactQdisc builds the shared clsact qdisc at ffff:0. clsact carries
// both the ingress and the egress hook in one object, which is why the mirror
// path chose it and why this backend must not replace or delete it.
func ingressClsactQdisc(linkIndex int) *netlink.Clsact {
	return &netlink.Clsact{
		LinkIndex: linkIndex,
		Handle:    netlink.MakeHandle(policerQdiscHandleMajor, 0),
		Parent:    netlink.HANDLE_CLSACT,
	}
}

// ingressPolicerFilter translates a ze Policer into the matchall filter that
// carries it. matchall selects every packet, which is what a per-interface rate
// limit means: the interface belongs to one subscriber, so there is nothing on
// it to tell apart.
//
// Exceeding traffic is DROPPED. The ingress hook holds no queue, so delaying a
// packet is not among the options; the choice is to admit it or to drop it.
func ingressPolicerFilter(p traffic.Policer, linkIndex int) (*netlink.MatchAll, error) {
	return policerFilter(p, linkIndex, netlink.HANDLE_MIN_INGRESS, "ingress")
}

func egressPolicerFilter(p traffic.Policer, linkIndex int) (*netlink.MatchAll, error) {
	return policerFilter(p, linkIndex, netlink.HANDLE_MIN_EGRESS, "egress")
}

func policerFilter(p traffic.Policer, linkIndex int, parent uint32, direction string) (*netlink.MatchAll, error) {
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("trafficnetlink: %s policer: %w", direction, err)
	}
	if p.RateBps > policerRateBpsMax {
		return nil, fmt.Errorf("trafficnetlink: %s policer rate %d bps exceeds the kernel's maximum of %d bps", direction, p.RateBps, policerRateBpsMax)
	}
	if p.BurstBytes > uint64(^uint32(0)) {
		return nil, fmt.Errorf("%w: %d", errPolicerBurstOverflow, p.BurstBytes)
	}
	rate, err := rateBytesPerSecond(p.RateBps)
	if err != nil {
		return nil, fmt.Errorf("trafficnetlink: %s policer: %w", direction, err)
	}
	if _, err := burstTicks(rate, uint32(p.BurstBytes)); err != nil {
		return nil, fmt.Errorf("trafficnetlink: %s policer burst: %w", direction, err)
	}

	action := netlink.NewPoliceAction()
	action.Rate = uint32(rate)
	action.Burst = uint32(p.BurstBytes)
	action.Mtu = policerMTUBytes
	action.ExceedAction = netlink.TC_POLICE_SHOT
	action.NotExceedAction = netlink.TC_POLICE_OK

	return &netlink.MatchAll{
		LinkIndex: linkIndex,
		Parent:    parent,
		Priority:  policerFilterPriority,
		Protocol:  unix.ETH_P_ALL,
		Actions:   []netlink.Action{action},
	}, nil
}

// deletePolicerFix is the command that removes Ze's ingress policer from device. It
// names the filter that policerAt selects.
func deletePolicerFix(device string) string {
	return "tc filter del dev " + device + " ingress protocol all prio " + strconv.Itoa(int(policerFilterPriority))
}

// deleteEgressPolicerFix is the command that removes Ze's egress policer from device.
func deleteEgressPolicerFix(device string) string {
	return "tc filter del dev " + device + " egress protocol all prio " + strconv.Itoa(int(policerFilterPriority))
}

// refuseIngressFilter refuses link when somebody else has a filter at the priority of
// Ze's ingress policer, whatever its kind and protocol. Linux keeps one kind and one
// protocol at each priority of a chain (tc_new_tfilter, net/sched/cls_api.c), so the
// policer fits beside none. Ze uses chain 0, and a filter of another chain is not in
// its place. The caller MUST hold b.mu.
func (b *backend) refuseIngressFilter(link netlink.Link) error {
	return b.refuseHookFilter(link, netlink.HANDLE_MIN_INGRESS, "ingress", "upload", func(snap tcInterfaceSnapshot) bool {
		return snap.Policer
	})
}

func (b *backend) refuseEgressFilter(link netlink.Link) error {
	return b.refuseHookFilter(link, netlink.HANDLE_MIN_EGRESS, "egress", "download", func(snap tcInterfaceSnapshot) bool {
		return snap.EgressPolicer
	})
}

func (b *backend) refuseHookFilter(link netlink.Link, parent uint32, direction, rateRole string, recorded func(tcInterfaceSnapshot) bool) error {
	device, index := link.Attrs().Name, link.Attrs().Index
	for _, snap := range b.snapshots {
		if recorded(snap) && snap.BootID == b.bootID && snap.IfIndex == index {
			return nil // the filter there is Ze's own
		}
	}
	filters, err := b.ops.filterList(link, parent)
	if err != nil {
		return fmt.Errorf("list %s filters: %w", direction, err)
	}
	for _, filter := range filters {
		attrs := filter.Attrs()
		if attrs.Priority != policerFilterPriority {
			continue
		}
		if attrs.Chain != nil && *attrs.Chain != 0 {
			continue
		}
		return &traffic.RefusedInterfaceError{
			// With no protocol, the command removes a filter of any protocol.
			Fix:   "tc filter del dev " + device + " " + direction + " prio " + strconv.Itoa(int(policerFilterPriority)),
			Cause: fmt.Errorf("it has an %s filter %q with priority %d that Ze did not install, where Ze puts its %s limit", direction, filter.Type(), policerFilterPriority, rateRole),
		}
	}
	return nil
}

// recordPolicers persists Ze's recorded ingress and egress policers on device,
// which MUST have a snapshot. The caller MUST hold b.mu.
func (b *backend) recordPolicers(device string, ingress, egress bool) error {
	snap := b.snapshots[device]
	if (!ingress || snap.Policer) && (!egress || snap.EgressPolicer) {
		return nil
	}
	snap.Policer = snap.Policer || ingress
	snap.EgressPolicer = snap.EgressPolicer || egress
	return b.storeSnapshot(device, snap)
}

// applyIngressPolicer programs the interface's upload rate limit. An interface
// that asks for none loses the one Ze installed, and keeps every other filter of
// the shared hook. For one that asks for a limit, ensureSnapshot MUST have run: it
// refuses a filter of somebody else in the place of the policer, and records the
// policer. So a filter that is there now is Ze's own. The caller MUST hold b.mu.
func (b *backend) applyIngressPolicer(link netlink.Link, p traffic.Policer) error {
	if !p.Set() {
		if !b.snapshots[link.Attrs().Name].Policer {
			return nil
		}
		return errors.Join(b.removeIngressPolicer(link), b.saveSnapshots())
	}
	return b.installHookPolicer(link, p, netlink.HANDLE_MIN_INGRESS, "ingress")
}

func (b *backend) applyEgressPolicer(link netlink.Link, p traffic.Policer) error {
	if !p.Set() {
		if !b.snapshots[link.Attrs().Name].EgressPolicer {
			return nil
		}
		return errors.Join(b.removeEgressPolicer(link), b.saveSnapshots())
	}
	return b.installHookPolicer(link, p, netlink.HANDLE_MIN_EGRESS, "egress")
}

func (b *backend) installHookPolicer(link netlink.Link, p traffic.Policer, parent uint32, direction string) error {
	linkIndex := link.Attrs().Index
	filter, err := policerFilter(p, linkIndex, parent, direction)
	if err != nil {
		return err
	}
	// EEXIST means another subsystem created the hook first, and the hook is
	// what this call needs. Adding is the only safe verb: qdiscReplace would
	// drop the mirror and sampling filters attached to the existing object.
	if err := b.ops.qdiscAdd(ingressClsactQdisc(linkIndex)); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("add clsact qdisc: %w", err)
	}
	// Replace rather than fail on a re-apply: a mid-session rate change applies
	// the same interface again with a new rate, and the old filter must go.
	if err := b.ops.filterAdd(filter); err != nil {
		if !errors.Is(err, unix.EEXIST) {
			return fmt.Errorf("add %s policer filter: %w", direction, err)
		}
		if delErr := b.ops.filterDel(filter); delErr != nil && !isPolicerAbsent(delErr) {
			return fmt.Errorf("replace %s policer filter: %w", direction, delErr)
		}
		if err := b.ops.filterAdd(filter); err != nil {
			return fmt.Errorf("replace %s policer filter: %w", direction, err)
		}
	}
	return nil
}

// policerAt answers a filter that selects this backend's priority on the ingress
// hook of the device with that index.
func policerAt(index int) *netlink.MatchAll {
	return policerAtParent(index, netlink.HANDLE_MIN_INGRESS)
}

func egressPolicerAt(index int) *netlink.MatchAll {
	return policerAtParent(index, netlink.HANDLE_MIN_EGRESS)
}

func policerAtParent(index int, parent uint32) *netlink.MatchAll {
	return &netlink.MatchAll{
		LinkIndex: index,
		Parent:    parent,
		Priority:  policerFilterPriority,
		Protocol:  unix.ETH_P_ALL,
	}
}

// removeIngressPolicer removes the ingress policer that Ze installed on link, and
// no filter when the snapshot under its name says that Ze installed none. It leaves
// the qdisc: a teardown cannot know who else attached to it, and the set of attached
// filters can change between reading it and acting on it.
//
// It records the removal in memory alone. The caller MUST persist the snapshots or
// forget the device, and MUST hold b.mu.
func (b *backend) removeIngressPolicer(link netlink.Link) error {
	device := link.Attrs().Name
	snap := b.snapshots[device]
	if !snap.Policer {
		return nil
	}
	if err := b.ops.filterDel(policerAt(link.Attrs().Index)); err != nil && !isPolicerAbsent(err) {
		return fmt.Errorf("remove ingress policer filter: %w", err)
	}
	snap.Policer = false
	b.snapshots[device] = snap
	return nil
}

func (b *backend) removeEgressPolicer(link netlink.Link) error {
	device := link.Attrs().Name
	snap := b.snapshots[device]
	if !snap.EgressPolicer {
		return nil
	}
	if err := b.ops.filterDel(egressPolicerAt(link.Attrs().Index)); err != nil && !isPolicerAbsent(err) {
		return fmt.Errorf("remove egress policer filter: %w", err)
	}
	snap.EgressPolicer = false
	b.snapshots[device] = snap
	return nil
}

// removeSnapshotPolicer removes the ingress and egress policers recorded in snap
// for the device snap was taken of, under the name it has now, when its root is not
// Ze's any more. Without that root, only the index tells the device after its
// hardware address changed. A device that is gone took the policers with it. The
// error is a traffic.ShapedInterfaceError. The caller MUST hold b.mu.
func (b *backend) removeSnapshotPolicer(snap tcInterfaceSnapshot) error {
	if !snap.Policer && !snap.EgressPolicer {
		return nil
	}
	// After a reboot another device can have the index, and no policer is left.
	if snap.BootID != b.bootID {
		return nil
	}
	links, err := b.ops.linkList()
	if err != nil {
		return stillPolicedSnapshot(snap.Interface, snap, fmt.Errorf("list the devices to find the one with Ze's policer: %w", err))
	}
	for _, link := range links {
		attrs := link.Attrs()
		if attrs.Index != snap.IfIndex {
			continue
		}
		var errs []error
		if snap.Policer {
			if err := b.ops.filterDel(policerAt(attrs.Index)); err != nil && !isPolicerAbsent(err) {
				errs = append(errs, fmt.Errorf("remove ingress policer filter: %w", err))
			}
		}
		if snap.EgressPolicer {
			if err := b.ops.filterDel(egressPolicerAt(attrs.Index)); err != nil && !isPolicerAbsent(err) {
				errs = append(errs, fmt.Errorf("remove egress policer filter: %w", err))
			}
		}
		if len(errs) > 0 {
			return stillPolicedSnapshot(attrs.Name, snap, errors.Join(errs...))
		}
	}
	return nil
}

// isPolicerAbsent reports whether an error means "there was nothing to
// delete", so the desired state is already reached. The kernel answers a
// FilterDel that matches nothing with one of exactly two errnos: EINVAL when
// the link carries no qdisc at handle ffff: at all, and ENOENT when the qdisc
// is there but the hook holds no filter at that priority. Both are tolerated
// and nothing else is, because this is the only error gate on the teardown
// path and a wider one lets a real failure report success.
func isPolicerAbsent(err error) bool {
	return errors.Is(err, unix.ENOENT) || errors.Is(err, unix.EINVAL)
}
