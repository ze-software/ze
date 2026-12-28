//go:build linux

// Design: docs/architecture/core-design.md -- Linux nexthop objects and ECMP groups
// Related: nexthop_object_linux.go -- nexthopManager, rawNexthopNetlinkOps
// Related: nexthop_linux.go -- addRichRoute, replaceRichRoute, delRichRoute

package fibkernel

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/report"
)

type fakeNHOpRecord struct {
	op string
	id uint32
}

type fakeNexthopKernel struct {
	mu           sync.Mutex
	nexthops     map[uint32]dumpedNexthop
	routes       map[routeNHSlot]uint32
	directRoutes []netlink.Route
	ops          []fakeNHOpRecord
	routeGetFn   func(dst net.IP, opts *netlink.RouteGetOptions) ([]netlink.Route, error)
	writeErr     error
	createErr    error
	deleteErr    error
}

func newFakeNexthopKernel() *fakeNexthopKernel {
	return &fakeNexthopKernel{
		nexthops: make(map[uint32]dumpedNexthop),
		routes:   make(map[routeNHSlot]uint32),
	}
}

func (f *fakeNexthopKernel) CreateMember(id uint32, spec nhMemberSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	if _, exists := f.nexthops[id]; exists {
		return unix.EEXIST
	}
	var flags uint32
	if spec.key.onLink {
		flags |= unix.RTNH_F_ONLINK
	}
	f.nexthops[id] = dumpedNexthop{
		id:         id,
		family:     spec.key.family,
		protocol:   uint8(rtprotZE),
		flags:      flags,
		ifindex:    spec.key.ifindex,
		gateway:    spec.key.gateway,
		encapType:  spec.key.encapType,
		encapBytes: spec.key.encapBytes,
	}
	f.ops = append(f.ops, fakeNHOpRecord{op: "create-member", id: id})
	return nil
}

func (f *fakeNexthopKernel) CreateGroup(id uint32, members []nhGroupMember) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	if _, exists := f.nexthops[id]; exists {
		return unix.EEXIST
	}
	for _, m := range members {
		if _, ok := f.nexthops[m.id]; !ok {
			return fmt.Errorf("missing member %d: %w", m.id, unix.ENOENT)
		}
	}
	f.nexthops[id] = dumpedNexthop{
		id:       id,
		family:   unix.AF_UNSPEC,
		protocol: uint8(rtprotZE),
		group:    slices.Clone(members),
	}
	f.ops = append(f.ops, fakeNHOpRecord{op: "create-group", id: id})
	return nil
}

func (f *fakeNexthopKernel) DeleteNexthop(id uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	nh, exists := f.nexthops[id]
	if !exists {
		return unix.ENOENT
	}
	// Enforce kernel invariants:
	// 1. A member referenced by a live group returns EBUSY.
	for _, other := range f.nexthops {
		for _, m := range other.group {
			if m.id == id {
				return fmt.Errorf("member %d still in group %d: %w", id, other.id, unix.EBUSY)
			}
		}
	}
	// 2. Deleting a group while a route references it simulates cascade-delete hazard.
	for slot, gid := range f.routes {
		if gid == id {
			delete(f.routes, slot)
			f.ops = append(f.ops, fakeNHOpRecord{op: "cascade-route-delete", id: id})
		}
	}
	delete(f.nexthops, id)
	if len(nh.group) > 0 {
		f.ops = append(f.ops, fakeNHOpRecord{op: "delete-group", id: id})
	} else {
		f.ops = append(f.ops, fakeNHOpRecord{op: "delete-member", id: id})
	}
	return nil
}

func (f *fakeNexthopKernel) DumpNexthops() ([]dumpedNexthop, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]dumpedNexthop, 0, len(f.nexthops))
	for _, nh := range f.nexthops {
		out = append(out, nh)
	}
	slices.SortFunc(out, func(a, b dumpedNexthop) int {
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	return out, nil
}

func (f *fakeNexthopKernel) WriteNHRoute(spec nhRouteSpec, replace bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return f.writeErr
	}
	if _, ok := f.nexthops[spec.groupID]; !ok {
		return fmt.Errorf("nexthop %d does not exist: %w", spec.groupID, unix.EINVAL)
	}
	slot := routeNHSlot{
		prefix:   spec.prefix.Masked().String(),
		table:    spec.table,
		priority: spec.priority,
	}
	if !replace {
		if _, exists := f.routes[slot]; exists {
			return unix.EEXIST
		}
	}
	f.routes[slot] = spec.groupID
	f.ops = append(f.ops, fakeNHOpRecord{op: "write-route", id: spec.groupID})
	return nil
}

func (f *fakeNexthopKernel) DumpRouteNexthopIDs() (map[routeNHSlot]uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[routeNHSlot]uint32, len(f.routes))
	for k, v := range f.routes {
		out[k] = v
	}
	return out, nil
}

type fakeNHNetlinkHandle struct {
	netlinkHandle
	kernel         *fakeNexthopKernel
	foreignRoutes  []netlink.Route
	deletedRoutes  []netlink.Route
	supersededFail error
}

func (h *fakeNHNetlinkHandle) RouteAdd(route *netlink.Route) error {
	h.kernel.mu.Lock()
	defer h.kernel.mu.Unlock()
	h.kernel.directRoutes = append(h.kernel.directRoutes, *route)
	h.kernel.ops = append(h.kernel.ops, fakeNHOpRecord{op: "write-direct-route"})
	return nil
}

func (h *fakeNHNetlinkHandle) RouteReplace(route *netlink.Route) error {
	return h.RouteAdd(route)
}

func (h *fakeNHNetlinkHandle) RouteDel(route *netlink.Route) error {
	h.kernel.mu.Lock()
	defer h.kernel.mu.Unlock()
	if route != nil {
		h.deletedRoutes = append(h.deletedRoutes, *route)
	}
	if route.Priority != 0 && h.supersededFail != nil {
		return h.supersededFail
	}
	if route.Dst == nil {
		return unix.ESRCH
	}
	targetPrefix := route.Dst.String()
	targetTable := uint32(route.Table)
	if targetTable == 0 {
		targetTable = mainTableID
	}
	removed := false
	for slot := range h.kernel.routes {
		if slot.prefix != targetPrefix || slot.table != targetTable {
			continue
		}
		if route.Priority != 0 && slot.priority != uint32(route.Priority) {
			continue
		}
		delete(h.kernel.routes, slot)
		h.kernel.ops = append(h.kernel.ops, fakeNHOpRecord{op: "delete-route"})
		removed = true
	}
	for i := len(h.kernel.directRoutes) - 1; i >= 0; i-- {
		dr := h.kernel.directRoutes[i]
		drTable := uint32(dr.Table)
		if drTable == 0 {
			drTable = mainTableID
		}
		if dr.Dst != nil && dr.Dst.String() == targetPrefix && drTable == targetTable {
			h.kernel.directRoutes = slices.Delete(h.kernel.directRoutes, i, i+1)
			removed = true
		}
	}
	if !removed {
		return unix.ESRCH
	}
	return nil
}

func (h *fakeNHNetlinkHandle) RouteListFiltered(family int, filter *netlink.Route, mask uint64) ([]netlink.Route, error) {
	h.kernel.mu.Lock()
	defer h.kernel.mu.Unlock()
	var out []netlink.Route
	addIfMatches := func(r netlink.Route) {
		if filter != nil {
			if mask&netlink.RT_FILTER_DST != 0 && filter.Dst != nil {
				if r.Dst == nil || r.Dst.String() != filter.Dst.String() {
					return
				}
			}
			if mask&netlink.RT_FILTER_TABLE != 0 && filter.Table != unix.RT_TABLE_UNSPEC {
				rt := r.Table
				if rt == 0 {
					rt = int(mainTableID)
				}
				ft := filter.Table
				if ft == 0 {
					ft = int(mainTableID)
				}
				if rt != ft {
					return
				}
			}
			if mask&netlink.RT_FILTER_PROTOCOL != 0 && r.Protocol != filter.Protocol {
				return
			}
		}
		if family == netlink.FAMILY_V4 && (r.Dst == nil || r.Dst.IP.To4() == nil) {
			return
		}
		if family == netlink.FAMILY_V6 && (r.Dst == nil || r.Dst.IP.To4() != nil) {
			return
		}
		out = append(out, r)
	}
	for slot := range h.kernel.routes {
		_, cidr, err := net.ParseCIDR(slot.prefix)
		if err != nil {
			continue
		}
		addIfMatches(netlink.Route{
			Dst:      cidr,
			Table:    int(slot.table),
			Priority: int(slot.priority),
			Protocol: rtprotZE,
			Type:     unix.RTN_UNICAST,
		})
	}
	for _, dr := range h.kernel.directRoutes {
		addIfMatches(dr)
	}
	for _, fr := range h.foreignRoutes {
		addIfMatches(fr)
	}
	return out, nil
}

func (h *fakeNHNetlinkHandle) RouteList(_ netlink.Link, _ int) ([]netlink.Route, error) {
	return nil, nil
}

func (h *fakeNHNetlinkHandle) RouteGetWithOptions(dst net.IP, opts *netlink.RouteGetOptions) ([]netlink.Route, error) {
	if h.kernel.routeGetFn != nil {
		return h.kernel.routeGetFn(dst, opts)
	}
	return []netlink.Route{{LinkIndex: 3, Type: unix.RTN_UNICAST}}, nil
}

func (h *fakeNHNetlinkHandle) LinkList() ([]netlink.Link, error) {
	return nil, nil
}

func (h *fakeNHNetlinkHandle) LinkByName(name string) (netlink.Link, error) {
	return &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: name, Index: 4}}, nil
}

func (h *fakeNHNetlinkHandle) LinkByIndex(index int) (netlink.Link, error) {
	return &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: "eth0", Index: index}}, nil
}

func newFakeNHBackend(k *fakeNexthopKernel) (*netlinkBackend, *fakeNHNetlinkHandle) {
	h := &fakeNHNetlinkHandle{kernel: k}
	return &netlinkBackend{
		handle: h,
		nhOps:  k,
	}, h
}

// VALIDATES: AC-8 -- Kernel RTA_PRIORITY preserves routePriority(Distance, Metric)
// across both direct routes and RTA_NH_ID ECMP routes.
// PREVENTS: ECMP nexthop-object routes dropping administrative distance or
// falling back to metric 0/1024.
func TestKernelMetricNexthopPriority(t *testing.T) {
	k := newFakeNexthopKernel()
	backend, _ := newFakeNHBackend(k)

	require.NoError(t, backend.addRichRoute(RichRoute{
		Prefix:   netip.MustParsePrefix("10.1.0.0/24"),
		NextHop:  netip.MustParseAddr("192.0.2.1"),
		TableID:  mainTableID,
		Distance: 20,
		Metric:   1024,
	}))
	require.NoError(t, backend.addRichRoute(RichRoute{
		Prefix:   netip.MustParsePrefix("10.2.0.0/24"),
		NextHop:  netip.MustParseAddr("192.0.2.1"),
		TableID:  mainTableID,
		Distance: 0,
		Metric:   77,
	}))
	require.NoError(t, backend.addRichRoute(RichRoute{
		Prefix:    netip.MustParsePrefix("10.3.0.0/24"),
		NextHop:   netip.MustParseAddr("192.0.2.1"),
		TableID:   mainTableID,
		Distance:  110,
		Metric:    500,
		ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
	}))
	require.NoError(t, backend.addRichRoute(RichRoute{
		Prefix:    netip.MustParsePrefix("10.4.0.0/24"),
		NextHop:   netip.MustParseAddr("192.0.2.1"),
		TableID:   mainTableID,
		Distance:  0,
		Metric:    250,
		ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
	}))

	require.Len(t, k.directRoutes, 2)
	assert.Equal(t, 20, k.directRoutes[0].Priority)
	assert.Equal(t, 77, k.directRoutes[1].Priority)

	ids, err := k.DumpRouteNexthopIDs()
	require.NoError(t, err)
	assert.NotZero(t, ids[routeNHSlot{prefix: "10.3.0.0/24", table: mainTableID, priority: 110}])
	assert.NotZero(t, ids[routeNHSlot{prefix: "10.4.0.0/24", table: mainTableID, priority: 250}])
}

// VALIDATES: AC-4 -- Linux nexthop member & NEXTHOP_GRP_TYPE_MPATH group
// lifecycle in fib-kernel: create/reuse, strict delete ordering (route before
// group before members), foreign ID avoidance, failure rollback, gateway-only
// RouteGetWithOptions miss retry, stale sweep, flush, listZeRoutes NH-group
// width resolution, and direct non-ECMP preservation.
// PREVENTS: EBUSY member deletes, route cascade drops, foreign ID collisions,
// and silent ECMP collapse on replay or recovery.
func TestKernelNexhopGroup(t *testing.T) {
	t.Run("create reuse replace and ordered delete", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		k := newFakeNexthopKernel()
		backend, _ := newFakeNHBackend(k)
		fk := newFIBKernel(backend)

		p1 := netip.MustParsePrefix("10.10.0.0/24")
		p2 := netip.MustParsePrefix("10.11.0.0/24")
		nh1 := netip.MustParseAddr("192.0.2.1")
		nh2 := netip.MustParseAddr("192.0.2.2")
		nh3 := netip.MustParseAddr("192.0.2.3")

		fk.processEvent(makeSysribPayload([]incomingChange{
			{
				Action:    routeaction.Add,
				TableID:   mainTableID,
				Prefix:    p1,
				NextHop:   nh1,
				Distance:  20,
				ECMPPaths: []sysribevents.ECMPPath{{NextHop: nh2}},
			},
			{
				Action:    routeaction.Add,
				TableID:   mainTableID,
				Prefix:    p2,
				NextHop:   nh2,
				Distance:  20,
				ECMPPaths: []sysribevents.ECMPPath{{NextHop: nh1}},
			},
		}))
		require.Empty(t, report.Errors(0))

		// Exactly 2 members + 1 shared group allocated above minAllocatedNexthopID.
		dumped, err := k.DumpNexthops()
		require.NoError(t, err)
		require.Len(t, dumped, 3)
		for _, item := range dumped {
			assert.GreaterOrEqual(t, item.id, minAllocatedNexthopID)
			assert.Equal(t, uint8(rtprotZE), item.protocol)
		}
		g1 := k.routes[routeNHSlot{prefix: p1.String(), table: mainTableID, priority: 20}]
		g2 := k.routes[routeNHSlot{prefix: p2.String(), table: mainTableID, priority: 20}]
		assert.NotZero(t, g1)
		assert.Equal(t, g1, g2, "routes with identical member set must share group ID")

		// Replace p1 to [nh1, nh3]: g1 stays alive for p2, nh1 is reused.
		fk.processEvent(makeSysribPayload([]incomingChange{{
			Action:    routeaction.Update,
			TableID:   mainTableID,
			Prefix:    p1,
			NextHop:   nh1,
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: nh3}},
		}}))
		require.Empty(t, report.Errors(0))
		newG1 := k.routes[routeNHSlot{prefix: p1.String(), table: mainTableID, priority: 20}]
		assert.NotEqual(t, g1, newG1)
		assert.Equal(t, g1, k.routes[routeNHSlot{prefix: p2.String(), table: mainTableID, priority: 20}])

		// Replace p2 to [nh1, nh3]: now g1 refcount hits 0 -> deletes g1 BEFORE nh2,
		// while keeping nh1 alive.
		k.ops = nil
		fk.processEvent(makeSysribPayload([]incomingChange{{
			Action:    routeaction.Update,
			TableID:   mainTableID,
			Prefix:    p2,
			NextHop:   nh1,
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: nh3}},
		}}))
		require.Empty(t, report.Errors(0))
		assert.Equal(t, newG1, k.routes[routeNHSlot{prefix: p2.String(), table: mainTableID, priority: 20}])

		// Verify ordering: write-route before delete-group before delete-member, zero cascade deletes.
		var opNames []string
		for _, rec := range k.ops {
			assert.NotEqual(t, "cascade-route-delete", rec.op)
			opNames = append(opNames, rec.op)
		}
		writeIdx := slices.Index(opNames, "write-route")
		delGroupIdx := slices.Index(opNames, "delete-group")
		delMemberIdx := slices.Index(opNames, "delete-member")
		require.NotEqual(t, -1, writeIdx)
		require.NotEqual(t, -1, delGroupIdx)
		require.NotEqual(t, -1, delMemberIdx)
		assert.Less(t, writeIdx, delGroupIdx)
		assert.Less(t, delGroupIdx, delMemberIdx)

		// Withdraw p1 then p2: p1 leaves group alive; p2 deletes route -> group -> remaining members.
		k.ops = nil
		fk.processEvent(makeSysribPayload([]incomingChange{{
			Action: routeaction.Withdraw, TableID: mainTableID, Prefix: p1,
		}}))
		assert.Len(t, k.nexthops, 3, "withdrawing p1 must keep shared group and members for p2")

		k.ops = nil
		fk.processEvent(makeSysribPayload([]incomingChange{{
			Action: routeaction.Withdraw, TableID: mainTableID, Prefix: p2,
		}}))
		assert.Empty(t, k.nexthops, "withdrawing last route must remove group and all members")
		assert.Empty(t, k.routes)

		opNames = nil
		for _, rec := range k.ops {
			assert.NotEqual(t, "cascade-route-delete", rec.op)
			opNames = append(opNames, rec.op)
		}
		assert.Equal(t, []string{"delete-route", "delete-group", "delete-member", "delete-member"}, opNames)
	})

	t.Run("foreign ID avoidance and startup stale sweep plus flush", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		k := newFakeNexthopKernel()
		// Low and high foreign IDs (protocol 4), plus stale rtprotZE objects.
		k.nexthops[1] = dumpedNexthop{id: 1, family: unix.AF_INET, protocol: 4, ifindex: 2}
		k.nexthops[7] = dumpedNexthop{id: 7, family: unix.AF_INET, protocol: 4, ifindex: 2}
		k.nexthops[minAllocatedNexthopID] = dumpedNexthop{id: minAllocatedNexthopID, family: unix.AF_INET, protocol: 4, ifindex: 2}

		staleM1 := minAllocatedNexthopID + 1
		staleM2 := minAllocatedNexthopID + 2
		staleGrp := minAllocatedNexthopID + 3
		k.nexthops[staleM1] = dumpedNexthop{id: staleM1, family: unix.AF_INET, protocol: uint8(rtprotZE), ifindex: 3, gateway: netip.MustParseAddr("192.0.2.10")}
		k.nexthops[staleM2] = dumpedNexthop{id: staleM2, family: unix.AF_INET, protocol: uint8(rtprotZE), ifindex: 3, gateway: netip.MustParseAddr("192.0.2.11")}
		k.nexthops[staleGrp] = dumpedNexthop{
			id: staleGrp, family: unix.AF_UNSPEC, protocol: uint8(rtprotZE),
			group: []nhGroupMember{{id: staleM1}, {id: staleM2}},
		}
		staleRoute := routeNHSlot{prefix: "10.90.0.0/24", table: mainTableID, priority: 20}
		k.routes[staleRoute] = staleGrp

		backend, _ := newFakeNHBackend(k)
		fk := newFIBKernel(backend)
		stale := fk.startupSweep()
		require.Len(t, stale, 1)

		// Install a new ECMP route; allocator must skip foreign 0x40000000 and stale IDs.
		fk.processEvent(makeSysribPayload([]incomingChange{{
			Action:    routeaction.Add,
			TableID:   mainTableID,
			Prefix:    netip.MustParsePrefix("10.91.0.0/24"),
			NextHop:   netip.MustParseAddr("192.0.2.20"),
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.21")}},
		}}))
		newGID := k.routes[routeNHSlot{prefix: "10.91.0.0/24", table: mainTableID, priority: 20}]
		assert.Greater(t, newGID, staleGrp)

		// Sweep stale: removes 10.90.0.0/24, staleGrp, staleM1, staleM2; preserves foreign & 10.91.0.0/24.
		k.ops = nil
		fk.sweepStale(stale)
		_, stillStaleRoute := k.routes[staleRoute]
		assert.False(t, stillStaleRoute)
		_, stillStaleGrp := k.nexthops[staleGrp]
		assert.False(t, stillStaleGrp)
		_, stillStaleM1 := k.nexthops[staleM1]
		assert.False(t, stillStaleM1)
		assert.Contains(t, k.nexthops, uint32(1))
		assert.Contains(t, k.nexthops, uint32(7))
		assert.Contains(t, k.nexthops, minAllocatedNexthopID)

		// Flush removes 10.91.0.0/24 and its rtprotZE NHs while keeping foreign IDs untouched.
		fk.flushRoutes()
		assert.Empty(t, k.routes)
		assert.Len(t, k.nexthops, 3, "flush must leave only the 3 foreign nexthop objects")
		assert.Contains(t, k.nexthops, uint32(1))
		assert.Contains(t, k.nexthops, uint32(7))
		assert.Contains(t, k.nexthops, minAllocatedNexthopID)
	})

	t.Run("rollback on route write failure preserves shared members", func(t *testing.T) {
		k := newFakeNexthopKernel()
		backend, _ := newFakeNHBackend(k)

		require.NoError(t, backend.addRichRoute(RichRoute{
			Prefix:    netip.MustParsePrefix("10.20.0.0/24"),
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			TableID:   mainTableID,
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
		}))
		beforeCount := len(k.nexthops)

		k.writeErr = unix.EINVAL
		k.ops = nil
		err := backend.addRichRoute(RichRoute{
			Prefix:    netip.MustParsePrefix("10.21.0.0/24"),
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			TableID:   mainTableID,
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.9")}},
		})
		require.ErrorIs(t, err, unix.EINVAL)
		assert.Len(t, k.nexthops, beforeCount, "failed route install must roll back new group and new member")
		var rollbackOps []string
		for _, rec := range k.ops {
			rollbackOps = append(rollbackOps, rec.op)
		}
		delGrp := slices.Index(rollbackOps, "delete-group")
		delMem := slices.Index(rollbackOps, "delete-member")
		require.NotEqual(t, -1, delGrp)
		require.NotEqual(t, -1, delMem)
		assert.Less(t, delGrp, delMem, "rollback must delete group before new member")
	})

	t.Run("gateway-only RouteGetWithOptions miss retries via pendingChanges", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		k := newFakeNexthopKernel()
		ready := false
		k.routeGetFn = func(_ net.IP, _ *netlink.RouteGetOptions) ([]netlink.Route, error) {
			if !ready {
				return nil, unix.ENETUNREACH
			}
			return []netlink.Route{{LinkIndex: 5, Type: unix.RTN_UNICAST}}, nil
		}
		backend, _ := newFakeNHBackend(k)
		fk := newFIBKernel(backend)

		pfx := netip.MustParsePrefix("10.30.0.0/24")
		fk.processEvent(makeSysribPayload([]incomingChange{{
			Action:    routeaction.Add,
			TableID:   mainTableID,
			Prefix:    pfx,
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
		}}))
		assert.Empty(t, k.nexthops, "failed RouteGetWithOptions must not create partial nexthop objects")
		assert.Empty(t, k.routes)
		require.Len(t, fk.pendingChanges, 1)

		ready = true
		fk.retryDuePending(time.Now().Add(10 * time.Second))
		assert.Empty(t, fk.pendingChanges)
		assert.Len(t, k.nexthops, 3)
		assert.Len(t, k.routes, 1)
	})

	t.Run("listZeRoutes resolves RTA_NH_ID width and dead members", func(t *testing.T) {
		k := newFakeNexthopKernel()
		backend, _ := newFakeNHBackend(k)
		require.NoError(t, backend.addRichRoute(RichRoute{
			Prefix:    netip.MustParsePrefix("10.40.0.0/24"),
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			TableID:   mainTableID,
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
		}))
		listed, err := backend.listZeRoutes()
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Equal(t, 2, listed[0].nextHops)
		assert.False(t, listed[0].degraded)

		// Mark one member RTNH_F_DEAD in kernel state.
		for id, nh := range k.nexthops {
			if len(nh.group) == 0 {
				nh.flags |= unix.RTNH_F_DEAD
				k.nexthops[id] = nh
				break
			}
		}
		listed, err = backend.listZeRoutes()
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Equal(t, 1, listed[0].nextHops)
		assert.True(t, listed[0].degraded)
	})

	t.Run("IPv4-via-IPv6, onlink, MPLS, SEG6, next-table and direct routes", func(t *testing.T) {
		withStubbedLoopbackIndex(t, 1)
		k := newFakeNexthopKernel()
		backend, _ := newFakeNHBackend(k)

		require.NoError(t, backend.addRichRoute(RichRoute{
			Prefix:    netip.MustParsePrefix("10.50.0.0/24"),
			NextHop:   netip.MustParseAddr("fe80::1%eth0"),
			OnLink:    true,
			TableID:   mainTableID,
			Distance:  20,
			Labels:    []uint32{16001},
			ECMPPaths: []sysribevents.ECMPPath{{NextHopTableID: 1001, Weight: 3}},
		}))

		dumped, err := k.DumpNexthops()
		require.NoError(t, err)
		require.Len(t, dumped, 3)

		var sawV6Via, sawNextTable bool
		for _, item := range dumped {
			if len(item.group) > 0 {
				continue
			}
			if item.gateway == netip.MustParseAddr("fe80::1") {
				sawV6Via = true
				assert.Equal(t, uint8(unix.AF_INET6), item.family)
				assert.NotZero(t, item.flags&unix.RTNH_F_ONLINK)
				assert.Equal(t, uint16(unix.LWTUNNEL_ENCAP_MPLS), item.encapType)
			}
			if item.encapType == lwtunnelEncapNextTable {
				sawNextTable = true
				assert.Equal(t, 1, item.ifindex)
			}
		}
		assert.True(t, sawV6Via)
		assert.True(t, sawNextTable)

		// Single-path, discard, and LFA-backup single-path routes stay direct without NH objects.
		beforeNH := len(k.nexthops)
		require.NoError(t, backend.addRichRoute(RichRoute{
			Prefix:  netip.MustParsePrefix("10.51.0.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.1"),
			TableID: mainTableID,
			Backup:  []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.9")}},
		}))
		require.NoError(t, backend.addRichRoute(RichRoute{
			Prefix:    netip.MustParsePrefix("10.52.0.0/24"),
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			RouteType: sysribevents.RouteTypeBlackhole,
			TableID:   mainTableID,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
		}))
		assert.Len(t, k.nexthops, beforeNH, "single-path, LFA backup, and discard routes must not create nexthop objects")
	})

	t.Run("reassertRichRoute skips ECMP and replace checks foreign owner", func(t *testing.T) {
		k := newFakeNexthopKernel()
		backend, h := newFakeNHBackend(k)

		ecmpRoute := RichRoute{
			Prefix:    netip.MustParsePrefix("10.60.0.0/24"),
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			TableID:   mainTableID,
			Distance:  20,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
		}
		handled, err := backend.reassertRichRoute(ecmpRoute)
		assert.False(t, handled)
		assert.NoError(t, err)

		_, cidr, err := net.ParseCIDR("10.60.0.0/24")
		require.NoError(t, err)
		h.foreignRoutes = []netlink.Route{{
			Dst:      cidr,
			Table:    int(mainTableID),
			Priority: 20,
			Protocol: 99,
		}}
		err = backend.replaceRichRoute(ecmpRoute)
		require.True(t, errors.Is(err, unix.EEXIST))
		assert.Empty(t, k.nexthops, "foreign ownership refusal must not leak nexthop objects")
	})

	t.Run("superseded ECMP priority delete omits compat MultiPath and Gw", func(t *testing.T) {
		k := newFakeNexthopKernel()
		backend, h := newFakeNHBackend(k)

		_, cidr, err := net.ParseCIDR("10.61.0.0/24")
		require.NoError(t, err)
		k.routes[routeNHSlot{prefix: "10.61.0.0/24", table: mainTableID, priority: 20}] = minAllocatedNexthopID + 99
		h.foreignRoutes = []netlink.Route{{
			Dst:      cidr,
			Table:    int(mainTableID),
			Priority: 20,
			Protocol: rtprotZE,
			MultiPath: []*netlink.NexthopInfo{
				{LinkIndex: 2, Gw: net.ParseIP("192.0.2.1")},
				{LinkIndex: 3, Gw: net.ParseIP("192.0.2.2")},
			},
		}}

		ecmpRoute := RichRoute{
			Prefix:    netip.MustParsePrefix("10.61.0.0/24"),
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			TableID:   mainTableID,
			Distance:  200,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2")}},
		}
		require.NoError(t, backend.replaceRichRoute(ecmpRoute))
		require.Len(t, h.deletedRoutes, 1)
		delReq := h.deletedRoutes[0]
		assert.Equal(t, 20, delReq.Priority)
		assert.Equal(t, netlink.RouteProtocol(rtprotZE), delReq.Protocol)
		assert.Equal(t, int(mainTableID), delReq.Table)
		assert.Nil(t, delReq.MultiPath)
		assert.Nil(t, delReq.Gw)
		assert.Nil(t, delReq.Encap)
		assert.Zero(t, delReq.LinkIndex)
	})
}
