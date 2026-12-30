// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- traffic control original-qdisc restore regressions

//go:build linux

package trafficnetlink

import (
	"context"
	"errors"
	"fmt"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

type fakeTCOps struct {
	links    map[string]netlink.Link
	qdiscs   map[string][]netlink.Qdisc
	classes  map[string][]netlink.Class
	filters  map[string][]netlink.Filter
	calls    []string
	replaced []netlink.Qdisc
	deleted  []netlink.Qdisc

	// added records every filter accepted by filterAdd, and tcProtoOwner models
	// the kernel's one-protocol-per-(parent, priority) rule. See filterAdd.
	added        []netlink.Filter
	tcProtoOwner map[tcProtoKey]uint16

	// addedQdiscs records every qdisc accepted by qdiscAdd, and deletedFilters
	// every filter accepted by filterDel. The error fields let a test drive
	// kernel answers for readback and ingress-policer error paths.
	addedQdiscs    []netlink.Qdisc
	deletedFilters []netlink.Filter
	qdiscAddErr    error
	filterDelErr   error
	linkListErr    error
	qdiscListErr   error
	classListErr   map[string]error
}

// tcProtoKey identifies one kernel tcf_proto instance: the kernel indexes the
// filter chain by (link, parent, priority) and each instance carries a single
// protocol.
type tcProtoKey struct {
	linkIndex int
	parent    uint32
	priority  uint16
}

func newFakeTCOps() *fakeTCOps {
	return &fakeTCOps{
		links:        map[string]netlink.Link{},
		qdiscs:       map[string][]netlink.Qdisc{},
		classes:      map[string][]netlink.Class{},
		filters:      map[string][]netlink.Filter{},
		tcProtoOwner: map[tcProtoKey]uint16{},
		classListErr: map[string]error{},
	}
}

func (f *fakeTCOps) linkByName(name string) (netlink.Link, error) {
	f.calls = append(f.calls, "link:"+name)
	link, ok := f.links[name]
	if !ok {
		return nil, fmt.Errorf("link %q not found", name)
	}
	return link, nil
}

func (f *fakeTCOps) linkByIndex(index int) (netlink.Link, error) {
	f.calls = append(f.calls, "linkByIndex:"+strconv.Itoa(index))
	for _, link := range f.links {
		if link.Attrs().Index == index {
			return link, nil
		}
	}
	return nil, netlink.LinkNotFoundError{}
}

func (f *fakeTCOps) linkList() ([]netlink.Link, error) {
	f.calls = append(f.calls, "linkList")
	if f.linkListErr != nil {
		return nil, f.linkListErr
	}
	links := make([]netlink.Link, 0, len(f.links))
	for _, link := range f.links {
		links = append(links, link)
	}
	return links, nil
}

func (f *fakeTCOps) qdiscList(link netlink.Link) ([]netlink.Qdisc, error) {
	if f.qdiscListErr != nil {
		return nil, f.qdiscListErr
	}
	if link != nil {
		name := link.Attrs().Name
		f.calls = append(f.calls, "qdiscList:"+name)
		return append([]netlink.Qdisc(nil), f.qdiscs[name]...), nil
	}
	f.calls = append(f.calls, "qdiscList:all")
	var all []netlink.Qdisc
	for _, qdiscs := range f.qdiscs {
		all = append(all, qdiscs...)
	}
	return all, nil
}

// liveRoot answers the root qdisc of the device with that index, and the name of
// the device. The root is nil when there is none.
func (f *fakeTCOps) liveRoot(index int) (string, netlink.Qdisc) {
	for name, link := range f.links {
		if link.Attrs().Index != index {
			continue
		}
		for _, qdisc := range f.qdiscs[name] {
			if qdisc.Attrs().Parent == netlink.HANDLE_ROOT {
				return name, qdisc
			}
		}
		return name, nil
	}
	return "", nil
}

// qdiscReplace models one case in which the kernel installs no new qdisc: a
// request with no handle, for the kind that is live, changes the live one, which
// keeps its handle (tc_modify_qdisc, net/sched/sch_api.c). A live root with
// handle 0 is the kernel's default, and is always replaced.
func (f *fakeTCOps) qdiscReplace(qdisc netlink.Qdisc) error {
	f.calls = append(f.calls, "replace:"+qdisc.Type())
	attrs := qdisc.Attrs()
	if _, live := f.liveRoot(attrs.LinkIndex); live != nil && live.Attrs().Handle != 0 {
		if attrs.Handle == 0 && live.Type() == qdisc.Type() {
			// fq_codel_change refuses a number of flows on a live qdisc.
			if codel, ok := qdisc.(*netlink.FqCodel); ok && codel.Flows != 0 {
				return unix.EINVAL
			}
			attrs.Handle = live.Attrs().Handle
		}
	}
	f.replaced = append(f.replaced, qdisc)
	// A later list answers the new root, so a snapshot taken after this call
	// would record it.
	for name, link := range f.links {
		if link.Attrs().Index != qdisc.Attrs().LinkIndex {
			continue
		}
		kept := f.qdiscs[name][:0:0]
		for _, current := range f.qdiscs[name] {
			if current.Attrs().Parent != netlink.HANDLE_ROOT {
				kept = append(kept, current)
			}
		}
		f.qdiscs[name] = append(kept, qdisc)
		delete(f.classes, name)
	}
	return nil
}

func (f *fakeTCOps) qdiscAdd(qdisc netlink.Qdisc) error {
	f.calls = append(f.calls, "qdiscAdd:"+qdisc.Type())
	if f.qdiscAddErr != nil {
		return f.qdiscAddErr
	}
	f.addedQdiscs = append(f.addedQdiscs, qdisc)
	return nil
}

func (f *fakeTCOps) filterDel(filter netlink.Filter) error {
	f.calls = append(f.calls, "filterDel:"+filter.Type())
	if f.filterDelErr != nil {
		return f.filterDelErr
	}
	f.deletedFilters = append(f.deletedFilters, filter)
	return nil
}

// qdiscDel answers and does what the kernel does for a root (tc_get_qdisc): with
// no root, or with the default one, whose handle is 0, it answers ENOENT, and with
// another handle than the one asked for EINVAL. After a delete the kernel's
// default is back, which is noqueue on a virtual device.
func (f *fakeTCOps) qdiscDel(qdisc netlink.Qdisc) error {
	f.calls = append(f.calls, "del:"+qdisc.Type())
	attrs := qdisc.Attrs()
	// A qdisc at the ingress hook is not the root, and is deleted whatever the root is.
	if attrs.Parent != netlink.HANDLE_ROOT {
		f.deleted = append(f.deleted, qdisc)
		return nil
	}
	name, live := f.liveRoot(attrs.LinkIndex)
	if live == nil || live.Attrs().Handle == 0 {
		return unix.ENOENT
	}
	if attrs.Handle != 0 && attrs.Handle != live.Attrs().Handle {
		return unix.EINVAL
	}
	f.deleted = append(f.deleted, qdisc)
	kept := slices.DeleteFunc(slices.Clone(f.qdiscs[name]), func(q netlink.Qdisc) bool {
		return q.Attrs().Parent == netlink.HANDLE_ROOT
	})
	f.qdiscs[name] = append(kept, &netlink.GenericQdisc{QdiscAttrs: rootAttrs(attrs.LinkIndex), QdiscType: qdiscTypeNoqueue})
	delete(f.classes, name)
	return nil
}

func (f *fakeTCOps) classList(link netlink.Link, _ uint32) ([]netlink.Class, error) {
	name := link.Attrs().Name
	f.calls = append(f.calls, "classList:"+name)
	if err, ok := f.classListErr[name]; ok {
		return nil, err
	}
	return append([]netlink.Class(nil), f.classes[name]...), nil
}

func (f *fakeTCOps) classAdd(class netlink.Class) error {
	f.calls = append(f.calls, "classAdd:"+class.Type())
	for name, link := range f.links {
		if link.Attrs().Index == class.Attrs().LinkIndex {
			f.classes[name] = append(f.classes[name], class)
			break
		}
	}
	return nil
}

func (f *fakeTCOps) filterList(link netlink.Link, _ uint32) ([]netlink.Filter, error) {
	name := link.Attrs().Name
	f.calls = append(f.calls, "filterList:"+name)
	return append([]netlink.Filter(nil), f.filters[name]...), nil
}

// filterAdd models the one kernel rejection this fake needs to reproduce: the
// kernel keeps exactly ONE tcf_proto per (link, parent, priority) and that
// instance carries a single protocol, so RTM_NEWTFILTER for a filter whose
// protocol differs from the protocol already bound to that priority fails with
// EINVAL. Producer: tcf_chain_tp_find in net/sched/cls_api.c returns
// ERR_PTR(-EINVAL) when "tp->prio == prio" and "tp->protocol != protocol &&
// protocol"; tc_new_tfilter surfaces it as the netlink error.
//
// A filter reusing a priority with the SAME protocol is accepted (the kernel
// appends it to the existing tcf_proto), which is why the map stores the
// owning protocol rather than merely marking the priority used.
func (f *fakeTCOps) filterAdd(filter netlink.Filter) error {
	f.calls = append(f.calls, "filterAdd:"+filter.Type())
	attrs := filter.Attrs()
	if attrs.Priority == 0 {
		// Priority 0 asks the kernel to auto-allocate (prio_allocate), which
		// tcf_chain_tp_find rejects outright once any tp holds that slot.
		return fmt.Errorf("tc filter add: priority 0: %w", unix.EINVAL)
	}
	key := tcProtoKey{linkIndex: attrs.LinkIndex, parent: attrs.Parent, priority: attrs.Priority}
	if owner, ok := f.tcProtoOwner[key]; ok && owner != attrs.Protocol {
		return fmt.Errorf("tc filter add: parent %#x priority %d already bound to protocol %#04x, cannot add protocol %#04x: %w",
			attrs.Parent, attrs.Priority, owner, attrs.Protocol, unix.EINVAL)
	}
	f.tcProtoOwner[key] = attrs.Protocol
	f.added = append(f.added, filter)
	return nil
}

// registerSnapshotStore retains one tree owner for all snapshot operations.
// Cleanup clears the process reference before closing the handle.
func registerSnapshotStore(t *testing.T) {
	t.Helper()
	bs, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("storage.Create: %v", err)
	}
	statestore.SetStore(bs)
	t.Cleanup(func() {
		statestore.SetStore(nil)
		// The store stays open for the test's lifetime (shared handle) and is
		// closed best-effort at cleanup, so a close error no longer fails the test
		// as it did when each op reopened the file.
		bs.Close() //nolint:errcheck // best-effort cleanup
	})
}

func testBackend(t *testing.T, ops *fakeTCOps) *backend {
	t.Helper()
	registerSnapshotStore(t)
	return newBackendWithOps(ops, nil, "boot-1", nil)
}

func testLink(name string, index int) netlink.Link {
	hw, _ := net.ParseMAC("02:00:00:00:00:01")
	return &netlink.Dummy{Name: name, Index: index, HardwareAddr: hw}
}

func rootAttrs(index int) netlink.QdiscAttrs {
	return netlink.QdiscAttrs{LinkIndex: index, Handle: 0, Parent: netlink.HANDLE_ROOT}
}

func originalFQ(index int) netlink.Qdisc {
	return &netlink.Fq{QdiscAttrs: installedAttrs(index), Pacing: 1, Quantum: 1514}
}

func desiredHTB(iface string) traffic.InterfaceQoS {
	return traffic.InterfaceQoS{
		Interface: iface,
		Qdisc: traffic.Qdisc{
			Type: traffic.QdiscHTB,
			Classes: []traffic.TrafficClass{
				{Name: "default", Rate: 1_000_000, Ceil: 1_000_000},
			},
		},
	}
}

func TestTranslateHTBUsesKernelDefaults(t *testing.T) {
	qdisc, err := translateQdisc(traffic.Qdisc{
		Type:         traffic.QdiscHTB,
		DefaultClass: "default",
		Classes: []traffic.TrafficClass{
			{Name: "default", Rate: 1_000_000, Ceil: 1_000_000},
		},
	}, 5)
	if err != nil {
		t.Fatalf("translateQdisc: %v", err)
	}
	htb, ok := qdisc.(*netlink.Htb)
	if !ok {
		t.Fatalf("translateQdisc returned %T, want *netlink.Htb", qdisc)
	}
	if htb.Version != 3 || htb.Rate2Quantum != 10 {
		t.Fatalf("htb defaults = version %d rate2quantum %d, want version 3 rate2quantum 10", htb.Version, htb.Rate2Quantum)
	}
	if htb.Defcls != 1 {
		t.Fatalf("htb default class = %d, want 1", htb.Defcls)
	}
}

// TestTranslateRejectsIngressHookQdiscs
// VALIDATES: clsact and ingress are refused rather than built. Method: ask
// translateQdisc for each and require an error, because every qdisc this
// function builds attaches at the root with handle 1:0, which is not where
// either of those two lives.
// PREVENTS: reinstating a root-attached clsact, which is both the wrong
// attachment point and a second owner of the ingress hook that the mirror
// (iface/netlink/mirror_linux.go) and the sampling path already share.
func TestTranslateRejectsIngressHookQdiscs(t *testing.T) {
	for _, qt := range []traffic.QdiscType{traffic.QdiscClsact, traffic.QdiscIngress} {
		qdisc, err := translateQdisc(traffic.Qdisc{Type: qt}, 5)
		if err == nil {
			t.Errorf("translateQdisc(%v) returned %T, want an error", qt, qdisc)
		}
	}
}

// desiredFiltered is the shape of test/traffic/traffic-boot-qdisc-tc.ci: an HTB
// root with a filtered "control" class and an unfiltered "default" class.
func desiredFiltered(iface string, filters ...traffic.TrafficFilter) traffic.InterfaceQoS {
	return traffic.InterfaceQoS{
		Interface: iface,
		Qdisc: traffic.Qdisc{
			Type:         traffic.QdiscHTB,
			DefaultClass: "default",
			Classes: []traffic.TrafficClass{
				{Name: "control", Rate: 10_000_000, Ceil: 100_000_000, Priority: 0, Filters: filters},
				{Name: "default", Rate: 90_000_000, Ceil: 100_000_000, Priority: 1},
			},
		},
	}
}

// VALIDATES: Apply installs BOTH halves of a DSCP match (IPv4 + IPv6) on one
// HTB parent without the kernel rejecting the second. This is the exact
// test/traffic/traffic-boot-qdisc-tc.ci config that failed in QEMU with
// `class "control" filter add: invalid argument`.
// PREVENTS: regression to a constant tc filter priority, which binds the
// IPv6 half to the priority already owned by the IPv4 half and makes
// tcf_chain_tp_find (net/sched/cls_api.c) return -EINVAL, failing the whole
// traffic-control config apply and cascading into a failed daemon startup.
func TestApplyInstallsBothAddressFamiliesOfADSCPMatch(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	b := testBackend(t, ops)

	desired := desiredFiltered("eth0", traffic.TrafficFilter{Type: traffic.FilterDSCP, Value: 48}) // CS6
	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desired}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	byProtocol := map[uint16]uint16{} // protocol -> priority it was installed at
	for _, f := range ops.added {
		attrs := f.Attrs()
		byProtocol[attrs.Protocol] = attrs.Priority
	}
	v4Prio, okV4 := byProtocol[ethPIP]
	if !okV4 {
		t.Fatal("no IPv4 (ETH_P_IP) filter reached the kernel")
	}
	v6Prio, okV6 := byProtocol[ethPIPv6]
	if !okV6 {
		t.Fatal("no IPv6 (ETH_P_IPV6) filter reached the kernel")
	}
	if v4Prio == v6Prio {
		t.Fatalf("IPv4 and IPv6 filters share traffic control priority %d; the kernel binds one protocol per priority and rejects the second with EINVAL", v4Prio)
	}
}

// VALIDATES: every filter type the backend can emit, applied together on one
// interface, lands on a priority whose protocol is unique -- the kernel's
// one-protocol-per-(parent, priority) rule.
// PREVENTS: a config that mixes `match mark` with `match dscp`/`match protocol`
// on the same interface failing the apply with EINVAL.
func TestApplyMixedFilterTypesRespectKernelPriorityRule(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	b := testBackend(t, ops)

	desired := desiredFiltered("eth0",
		traffic.TrafficFilter{Type: traffic.FilterMark, Value: 0x10},
		traffic.TrafficFilter{Type: traffic.FilterDSCP, Value: 48},
		traffic.TrafficFilter{Type: traffic.FilterProtocol, Value: 6},
	)
	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desired}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// One filter per address family per u32 match, plus the single fw filter.
	if got, want := len(ops.added), 5; got != want {
		t.Fatalf("installed %d filters, want %d (mark + dscp v4/v6 + protocol v4/v6)", got, want)
	}
	owner := map[uint16]uint16{} // priority -> protocol
	for _, f := range ops.added {
		attrs := f.Attrs()
		if attrs.Priority == 0 {
			t.Fatalf("filter for protocol %#04x installed at priority 0", attrs.Protocol)
		}
		if prev, ok := owner[attrs.Priority]; ok && prev != attrs.Protocol {
			t.Fatalf("priority %d carries protocols %#04x and %#04x; the kernel allows only one protocol per priority",
				attrs.Priority, prev, attrs.Protocol)
		}
		owner[attrs.Priority] = attrs.Protocol
	}
	for _, proto := range []uint16{ethPAll, ethPIP, ethPIPv6} {
		var seen bool
		for _, got := range owner {
			if got == proto {
				seen = true
			}
		}
		if !seen {
			t.Errorf("protocol %#04x never reached the kernel", proto)
		}
	}
}

// VALIDATES: two classes each carrying a DSCP match apply cleanly. This is the
// first case where a traffic control priority is REUSED (both classes' IPv4 halves), which
// the kernel allows precisely because they carry the same protocol -- it
// appends the second to the existing tcf_proto.
// PREVENTS: a fix that avoids the protocol collision by making every filter's
// priority unique per class while leaving some other pair colliding, and a
// regression where a second filtered class fails the apply.
func TestApplyTwoFilteredClassesShareProtocolPriorities(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	b := testBackend(t, ops)

	desired := traffic.InterfaceQoS{
		Interface: "eth0",
		Qdisc: traffic.Qdisc{
			Type:         traffic.QdiscHTB,
			DefaultClass: "default",
			Classes: []traffic.TrafficClass{
				{Name: "control", Rate: 10_000_000, Ceil: 100_000_000, Filters: []traffic.TrafficFilter{
					{Type: traffic.FilterDSCP, Value: 48}, // CS6
				}},
				{Name: "voice", Rate: 20_000_000, Ceil: 100_000_000, Filters: []traffic.TrafficFilter{
					{Type: traffic.FilterDSCP, Value: 46}, // EF
				}},
				{Name: "default", Rate: 70_000_000, Ceil: 100_000_000},
			},
		},
	}
	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desired}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if got, want := len(ops.added), 4; got != want {
		t.Fatalf("installed %d filters, want %d (two classes x IPv4+IPv6)", got, want)
	}
	owner := map[uint16]uint16{} // priority -> protocol
	classIDs := map[uint32]int{}
	for _, f := range ops.added {
		attrs := f.Attrs()
		if prev, ok := owner[attrs.Priority]; ok && prev != attrs.Protocol {
			t.Fatalf("priority %d carries protocols %#04x and %#04x", attrs.Priority, prev, attrs.Protocol)
		}
		owner[attrs.Priority] = attrs.Protocol
		u32, ok := f.(*netlink.U32)
		if !ok {
			t.Fatalf("got %T, want *netlink.U32", f)
		}
		classIDs[u32.ClassId]++
	}
	// Each class must be the target of its own IPv4 and IPv6 filter.
	for _, want := range []uint32{tcHandle(1), tcHandle(2)} {
		if got := classIDs[want]; got != 2 {
			t.Errorf("class %#x is the target of %d filters, want 2 (IPv4 + IPv6)", want, got)
		}
	}
}

func TestApplySnapshotsOriginalBeforeReplace(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	b := testBackend(t, ops)

	err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// The fake's replace rewrites the listed root qdisc, so a snapshot taken
	// after the replace would read the desired qdisc, not the original.
	if got := b.snapshots["eth0"].Qdisc.Type; got != "fq" {
		t.Fatalf("snapshot qdisc = %q, want fq", got)
	}
	listIndex, replaceIndex := -1, -1
	for i, call := range ops.calls {
		if listIndex < 0 && strings.HasPrefix(call, "qdiscList:") {
			listIndex = i
		}
		if replaceIndex < 0 && strings.HasPrefix(call, "replace:") {
			replaceIndex = i
		}
	}
	if listIndex < 0 || replaceIndex < 0 || listIndex > replaceIndex {
		t.Fatalf("snapshot list must precede replace, calls = %v", ops.calls)
	}
	persisted, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load persisted snapshots: %v", err)
	}
	if got := persisted["eth0"].Qdisc.Type; got != "fq" {
		t.Fatalf("persisted snapshot qdisc = %q, want fq", got)
	}
}

// VALIDATES: replaceRootQdisc deletes a root qdisc that already holds the
// desired handle before replacing it, and leaves a root with another handle
// alone.
func TestReplaceRootQdiscDeletesSameHandleRoot(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	desired := &netlink.Htb{QdiscAttrs: netlink.QdiscAttrs{LinkIndex: 5, Handle: netlink.MakeHandle(1, 0), Parent: netlink.HANDLE_ROOT}}                           //nolint:modernize // netlink.Htb embeds QdiscAttrs, and naming it is how the field is set
	ops.qdiscs["eth0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: netlink.QdiscAttrs{LinkIndex: 5, Handle: netlink.MakeHandle(1, 0), Parent: netlink.HANDLE_ROOT}}} //nolint:modernize // netlink.Fq embeds QdiscAttrs, and naming it is how the field is set
	b := testBackend(t, ops)

	if err := b.replaceRootQdisc(ops.links["eth0"], desired); err != nil {
		t.Fatalf("replaceRootQdisc: %v", err)
	}
	if !slices.Contains(ops.calls, "del:fq") {
		t.Fatalf("same-handle root must be deleted before replace, calls = %v", ops.calls)
	}
	if slices.Index(ops.calls, "del:fq") > slices.Index(ops.calls, "replace:htb") {
		t.Fatalf("delete must precede replace, calls = %v", ops.calls)
	}

	other := newFakeTCOps()
	other.links["eth0"] = testLink("eth0", 5)
	other.qdiscs["eth0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: netlink.QdiscAttrs{LinkIndex: 5, Handle: netlink.MakeHandle(2, 0), Parent: netlink.HANDLE_ROOT}}} //nolint:modernize // netlink.Fq embeds QdiscAttrs, and naming it is how the field is set
	b = testBackend(t, other)
	if err := b.replaceRootQdisc(other.links["eth0"], desired); err != nil {
		t.Fatalf("replaceRootQdisc: %v", err)
	}
	if slices.Contains(other.calls, "del:fq") {
		t.Fatalf("a root with another handle must not be deleted, calls = %v", other.calls)
	}
}

func TestRestoreOriginalUsesSnapshotNotFQCodelDefault(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	b := testBackend(t, ops)

	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	ops.calls = nil
	ops.replaced = nil

	if err := b.RestoreOriginal(context.Background(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}

	if len(ops.replaced) != 1 || !reflect.DeepEqual(ops.replaced[0], originalFQ(5)) {
		t.Fatalf("restored qdisc = %+v, want original fq parameters", ops.replaced)
	}
	if len(b.snapshots) != 0 {
		t.Fatalf("snapshots after restore = %v, want empty", b.snapshots)
	}
	persisted, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load persisted snapshots after restore: %v", err)
	}
	if len(persisted) != 0 {
		t.Fatalf("persisted snapshots after restore = %v, want empty", persisted)
	}
}

func TestApplyRejectsUnrestorableOriginalBeforeReplace(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{
		&netlink.GenericQdisc{QdiscAttrs: installedAttrs(5), QdiscType: "cake"},
	}
	b := testBackend(t, ops)

	err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")})
	if err == nil {
		t.Fatal("Apply returned nil, want unrestorable qdisc error")
	}
	if !strings.Contains(err.Error(), "cannot be snapshotted exactly") {
		t.Fatalf("Apply error = %v, want exact snapshot rejection", err)
	}
	for _, call := range ops.calls {
		if strings.HasPrefix(call, "replace:") {
			t.Fatalf("Apply replaced qdisc before rejecting: calls=%v", ops.calls)
		}
	}
}

func TestApplyRejectsOriginalWithClassStateBeforeReplace(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{&netlink.Htb{QdiscAttrs: installedAttrs(5)}}
	ops.classes["eth0"] = []netlink.Class{
		&netlink.GenericClass{LinkIndex: 5, ClassType: "htb"},
	}
	b := testBackend(t, ops)

	err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")})
	if err == nil {
		t.Fatal("Apply returned nil, want class-state rejection")
	}
	if !strings.Contains(err.Error(), "cannot snapshot class state exactly") {
		t.Fatalf("Apply error = %v, want class-state rejection", err)
	}
	for _, call := range ops.calls {
		if strings.HasPrefix(call, "replace:") {
			t.Fatalf("Apply replaced qdisc before rejecting: calls=%v", ops.calls)
		}
	}
}

func TestPersistedSnapshotSurvivesBackendRestart(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	registerSnapshotStore(t)
	snap, err := newInterfaceSnapshot(ops.links["eth0"], "boot-1", originalFQ(5))
	if err != nil {
		t.Fatalf("newInterfaceSnapshot: %v", err)
	}
	if err := saveTCSnapshots(map[string]tcInterfaceSnapshot{"eth0": snap}); err != nil {
		t.Fatalf("saveTCSnapshots: %v", err)
	}
	loaded, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("loadTCSnapshots: %v", err)
	}
	b := newBackendWithOps(ops, nil, "boot-1", loaded)

	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")}); err != nil {
		t.Fatalf("Apply with persisted snapshot: %v", err)
	}
	persisted, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load persisted snapshot after apply: %v", err)
	}
	if !reflect.DeepEqual(persisted["eth0"], snap) {
		t.Fatalf("Apply changed the original snapshot: got %+v, want %+v", persisted["eth0"], snap)
	}
	ops.calls = nil
	ops.replaced = nil

	if err := b.RestoreOriginal(context.Background(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal persisted snapshot: %v", err)
	}
	if len(ops.replaced) != 1 || !reflect.DeepEqual(ops.replaced[0], originalFQ(5)) {
		t.Fatalf("restored qdisc = %+v, want persisted original fq parameters", ops.replaced)
	}
}

func TestPersistedSnapshotOfAnotherDeviceIsReplaced(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	snap, err := newInterfaceSnapshot(testLink("eth0", 6), "boot-1", originalFQ(6))
	if err != nil {
		t.Fatalf("newInterfaceSnapshot: %v", err)
	}
	registerSnapshotStore(t)
	b := newBackendWithOps(ops, nil, "boot-1", map[string]tcInterfaceSnapshot{"eth0": snap})

	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got := b.snapshots["eth0"]
	if got.IfIndex != 5 {
		t.Fatalf("snapshot ifindex = %d, want 5, the live device", got.IfIndex)
	}
	if got.Qdisc.Type != "fq" {
		t.Fatalf("snapshot qdisc = %q, want fq, the root before Ze", got.Qdisc.Type)
	}
	if want := originalFQ(5).Attrs().Handle; got.Qdisc.Attrs.Handle != want {
		t.Fatalf("snapshot handle = %#x, want %#x, the one of the root before Ze", got.Qdisc.Attrs.Handle, want)
	}
}

func TestApplyRejectsOriginalWithFilterStateBeforeReplace(t *testing.T) {
	for name, root := range map[string]netlink.Qdisc{
		"installed":        originalFQ(5),
		"the kernel's own": &netlink.Fq{QdiscAttrs: rootAttrs(5), Pacing: 1, Quantum: 1514},
	} {
		t.Run(name, func(t *testing.T) {
			ops := newFakeTCOps()
			ops.links["eth0"] = testLink("eth0", 5)
			ops.qdiscs["eth0"] = []netlink.Qdisc{root}
			ops.filters["eth0"] = []netlink.Filter{
				&netlink.GenericFilter{LinkIndex: 5, FilterType: "u32"},
			}
			b := testBackend(t, ops)

			err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")})
			if err == nil {
				t.Fatal("Apply returned nil, want filter-state rejection")
			}
			if !strings.Contains(err.Error(), "cannot snapshot filter state exactly") {
				t.Fatalf("Apply error = %v, want filter-state rejection", err)
			}
			for _, call := range ops.calls {
				if strings.HasPrefix(call, "replace:") {
					t.Fatalf("Apply replaced qdisc before rejecting: calls=%v", ops.calls)
				}
			}
		})
	}
}

func TestCloseRestoresAllOwnedInterfaces(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.links["eth1"] = testLink("eth1", 6)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	hw2, _ := net.ParseMAC("02:00:00:00:00:01")
	ops.links["eth1"] = &netlink.Dummy{Name: "eth1", Index: 6, HardwareAddr: hw2}
	ops.qdiscs["eth1"] = []netlink.Qdisc{originalFQ(6)}
	b := testBackend(t, ops)

	desired := map[string]traffic.InterfaceQoS{
		"eth0": desiredHTB("eth0"),
		"eth1": desiredHTB("eth1"),
	}
	if err := b.Apply(context.Background(), desired); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(b.snapshots) != 2 {
		t.Fatalf("snapshots = %d, want 2", len(b.snapshots))
	}
	ops.calls = nil

	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(b.snapshots) != 0 {
		t.Fatalf("snapshots after Close = %d, want 0", len(b.snapshots))
	}
	persisted, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("load persisted snapshots after Close: %v", err)
	}
	if len(persisted) != 0 {
		t.Fatalf("persisted snapshots after Close = %v, want empty", persisted)
	}
	restored := 0
	for _, call := range ops.calls {
		if strings.HasPrefix(call, "replace:fq") {
			restored++
		}
	}
	if restored != 2 {
		t.Fatalf("Close restored %d interfaces, want 2; calls=%v", restored, ops.calls)
	}
}

func TestCloseDropsStaleSnapshotsWhenInterfaceGone(t *testing.T) {
	b, ops := newRestoreBackend(t)
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}

	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	delete(ops.links, "eth0")

	if err := b.Close(); err != nil {
		t.Fatalf("Close of a backend whose device is gone = %v, want nil", err)
	}
	if len(b.snapshots) != 0 {
		t.Fatalf("snapshots after Close = %d, want 0 (stale should be dropped)", len(b.snapshots))
	}
	persisted, loadErr := loadTCSnapshots()
	if loadErr != nil {
		t.Fatalf("load persisted snapshots after Close: %v", loadErr)
	}
	if len(persisted) != 0 {
		t.Fatalf("persisted snapshots after Close = %v, want empty (stale should be dropped)", persisted)
	}
}

func TestApplyRejectsWhenSnapshotNotReady(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	readyErr := fmt.Errorf("cannot resolve config directory")
	b := newBackendWithOps(ops, readyErr, "", nil)

	err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")})
	if err == nil {
		t.Fatal("Apply returned nil, want snapshotReadyErr")
	}
	if !strings.Contains(err.Error(), "cannot resolve config directory") {
		t.Fatalf("Apply error = %v, want config directory error", err)
	}
	for _, call := range ops.calls {
		if strings.HasPrefix(call, "replace:") {
			t.Fatalf("Apply replaced qdisc despite snapshot not ready: calls=%v", ops.calls)
		}
	}
}

// VALIDATES: the persistence interlock -- with NO state store registered
// (filesystem-fallback), Apply refuses to snapshot-and-replace the root qdisc,
// because saveTCSnapshots would silently no-op and strand the operator's original
// qdisc unrestorable across a restart. It must bail BEFORE the destructive
// qdiscReplace.
// PREVENTS: regression to the migration bug where a host with no usable store had
// its root qdisc destroyed while Apply reported success and persisted nothing.
func TestApplyRefusesWithoutPersistence(t *testing.T) {
	statestore.SetStore(nil) // filesystem-fallback: saveTCSnapshots would no-op

	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{originalFQ(5)}
	b := newBackendWithOps(ops, nil, "boot-1", nil)

	err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")})
	if err == nil {
		t.Fatal("Apply returned nil, want persistence-unavailable rejection")
	}
	if !errors.Is(err, errSnapshotPersistUnavailable) {
		t.Fatalf("Apply error = %v, want errSnapshotPersistUnavailable", err)
	}
	for _, call := range ops.calls {
		if strings.HasPrefix(call, "replace:") {
			t.Fatalf("Apply replaced qdisc without persistence available: calls=%v", ops.calls)
		}
	}
	if len(b.snapshots) != 0 {
		t.Fatalf("snapshots after refused Apply = %d, want 0", len(b.snapshots))
	}
}

// VALIDATES: a corrupt or version-mismatched blob under the traffic-control snapshot key is
// rejected by loadTCSnapshots, so backend startup surfaces the error instead of
// silently discarding restore state.
// PREVENTS: a garbled snapshot value being read as an empty snapshot set,
// which would strand the original qdisc unrestorable.
func TestLoadTCSnapshotsRejectsCorruptAndVersion(t *testing.T) {
	registerSnapshotStore(t)

	if _, err := statestore.Put(zefs.KeyTrafficTCSnapshot.Pattern, []byte(`{not json`)); err != nil {
		t.Fatalf("seed corrupt blob: %v", err)
	}
	if _, err := loadTCSnapshots(); err == nil {
		t.Error("expected error for corrupt traffic-control snapshot blob")
	}

	if _, err := statestore.Put(zefs.KeyTrafficTCSnapshot.Pattern,
		[]byte(`{"version":999,"interfaces":{}}`)); err != nil {
		t.Fatalf("seed version-mismatch blob: %v", err)
	}
	if _, err := loadTCSnapshots(); err == nil {
		t.Error("expected error for unsupported traffic-control snapshot version")
	}
}

// VALIDATES: an unregistered store yields an empty snapshot set without error,
// preserving best-effort restore semantics.
// PREVENTS: a missing store failing backend startup.
func TestLoadTCSnapshotsAbsentStore(t *testing.T) {
	statestore.SetStore(nil) // filesystem-fallback: no blob store registered

	absent, err := loadTCSnapshots()
	if err != nil {
		t.Fatalf("absent store should not error: %v", err)
	}
	if len(absent) != 0 {
		t.Fatalf("absent store snapshots = %v, want empty", absent)
	}
}

// VALIDATES: saveTCSnapshots is a best-effort no-op when no store is registered,
// never returning an error that would fail Apply/Close.
// PREVENTS: snapshot persistence turning a missing store into a hard failure.
func TestSaveTCSnapshotsAbsentStoreIsNoOp(t *testing.T) {
	statestore.SetStore(nil) // filesystem-fallback: no blob store registered

	snap, err := newInterfaceSnapshot(testLink("eth0", 5), "boot-1", originalFQ(5))
	if err != nil {
		t.Fatalf("newInterfaceSnapshot: %v", err)
	}
	if err := saveTCSnapshots(map[string]tcInterfaceSnapshot{"eth0": snap}); err != nil {
		t.Errorf("save to absent store should be a no-op, got %v", err)
	}
}

// TestApplyAcceptsNoqueueOriginalRoot proves the kernel traffic backend can configure an
// interface that has no queueing discipline yet.
//
// VALIDATES: an interface whose root qdisc is noqueue is snapshotted and
//
//	configured, not refused.
//
// PREVENTS:  the QEMU integration failure `Apply: trafficnetlink: interface
//
//	"ze_cs0": snapshot original qdisc: qdisc "noqueue" cannot be
//	snapshotted exactly by backend kernel`. noqueue is the DEFAULT root on
//	every veth, dummy and bridge, so rejecting it meant ze could not
//	apply traffic control in any container or VM deployment -- the
//	environments it targets.
func TestApplyAcceptsNoqueueOriginalRoot(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{
		&netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: "noqueue"},
	}
	b := testBackend(t, ops)

	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")}); err != nil {
		t.Fatalf("Apply over a noqueue root: %v", err)
	}

	var replacedHTB bool
	for _, q := range ops.replaced {
		if q.Type() == qdiscTypeHTB {
			replacedHTB = true
		}
	}
	if !replacedHTB {
		t.Fatalf("Apply did not install the htb root: calls=%v", ops.calls)
	}
	snap, ok := b.snapshots["eth0"]
	if !ok {
		t.Fatalf("no snapshot recorded for eth0: %v", b.snapshots)
	}
	if snap.Qdisc.Type != "noqueue" {
		t.Fatalf("snapshot qdisc type = %q, want noqueue", snap.Qdisc.Type)
	}
}

// TestRestoreOriginalDeletesRootForNoqueue proves the inverse operation is a
// DELETE, not a replace.
//
// VALIDATES: restoring a noqueue original removes the root qdisc ze installed.
// PREVENTS:  "restoring" by adding a qdisc named noqueue. noqueue is the ABSENCE
//
//	of a discipline; the interface re-enters it when the root is gone,
//	which is exactly what `tc qdisc del dev X root` does. A replace
//	would leave ze's own htb in place, silently keeping the operator's
//	interface configured after ze was told to let go of it.
func TestRestoreOriginalDeletesRootForNoqueue(t *testing.T) {
	ops := newFakeTCOps()
	ops.links["eth0"] = testLink("eth0", 5)
	ops.qdiscs["eth0"] = []netlink.Qdisc{
		&netlink.GenericQdisc{QdiscAttrs: rootAttrs(5), QdiscType: "noqueue"},
	}
	b := testBackend(t, ops)

	if err := b.Apply(context.Background(), map[string]traffic.InterfaceQoS{"eth0": desiredHTB("eth0")}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := b.RestoreOriginal(context.Background(), "eth0"); err != nil {
		t.Fatalf("RestoreOriginal: %v", err)
	}

	if len(ops.deleted) != 1 {
		t.Fatalf("qdiscDel called %d times, want exactly 1: calls=%v", len(ops.deleted), ops.calls)
	}
	if got := ops.deleted[0].Attrs().Parent; got != netlink.HANDLE_ROOT {
		t.Errorf("deleted qdisc parent = %#x, want HANDLE_ROOT %#x", got, netlink.HANDLE_ROOT)
	}
	if got := ops.deleted[0].Attrs().LinkIndex; got != 5 {
		t.Errorf("deleted qdisc link index = %d, want 5", got)
	}
	// Nothing may be replaced AFTER the htb install: a replace here would be the
	// bug this test exists to catch.
	for _, q := range ops.replaced {
		if q.Type() == "noqueue" {
			t.Fatalf("restore installed a qdisc named noqueue instead of deleting the root: calls=%v", ops.calls)
		}
	}
	if _, ok := b.snapshots["eth0"]; ok {
		t.Errorf("snapshot still present after restore: %v", b.snapshots)
	}
}

// TestNoqueueSnapshotRefusesToBuildAQdisc pins the guard inside the snapshot
// type itself, so a future caller that routes a noqueue snapshot down the
// replace path gets a named error rather than handing the kernel a nil qdisc.
func TestNoqueueSnapshotRefusesToBuildAQdisc(t *testing.T) {
	snap := tcQdiscSnapshot{Type: "noqueue", Attrs: tcQdiscAttrs{Parent: netlink.HANDLE_ROOT}}
	if !snap.restoredByDelete() {
		t.Fatal("noqueue snapshot must report restoredByDelete")
	}
	q, err := snap.toNetlink(5)
	if err == nil {
		t.Fatalf("toNetlink returned %v, want an error for a delete-restored snapshot", q)
	}
	if q != nil {
		t.Errorf("toNetlink returned a qdisc %v alongside the error", q)
	}
}
