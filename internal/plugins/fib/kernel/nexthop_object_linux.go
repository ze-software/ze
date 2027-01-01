// Design: docs/architecture/core-design.md -- Linux nexthop objects and ECMP groups
// Related: nexthop_linux.go -- buildRichRoute, addRichRoute, replaceRichRoute, delRichRoute
// Related: backend_linux.go -- netlinkBackend, replaceOwnedRoute, listZeRoutes

//go:build linux

package fibkernel

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"
	"sync"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// attrNexthopID is RTA_NH_ID of linux/rtnetlink.h, which x/sys/unix does not name.
	attrNexthopID = 30
	// nexthopGrpTypeMPATH is NEXTHOP_GRP_TYPE_MPATH of linux/nexthop.h.
	nexthopGrpTypeMPATH uint16 = 0
	// minAllocatedNexthopID keeps Ze's nexthop IDs above low operator-assigned IDs.
	minAllocatedNexthopID uint32 = 0x40000000
	// maxECMPGroupMembers bounds nexthop group membership to Linux's u8/netlink limit.
	maxECMPGroupMembers = 255
	// nlattrTypeMask strips NLA_F_NESTED and NLA_F_NET_BYTEORDER from rta_type.
	nlattrTypeMask uint16 = 0x3fff
	// pathUnreadable names a path whose nexthop object the kernel did not list, or
	// listed with an encapsulation that does not decode.
	pathUnreadable = "a nexthop object that could not be read"
)

// nhMemberKey uniquely identifies one kernel member nexthop object.
// All fields are comparable so it works directly as a Go map key.
type nhMemberKey struct {
	family     uint8
	ifindex    int
	gateway    netip.Addr
	onLink     bool
	encapType  uint16
	encapBytes string
}

// nhMemberSpec describes a resolved ECMP member ready for kernel creation.
type nhMemberSpec struct {
	key    nhMemberKey
	weight uint8 // wire weight: 0 means weight 1, n means weight n+1
}

// nhGroupMember pairs a kernel member nexthop ID with its wire weight.
type nhGroupMember struct {
	id     uint32
	weight uint8
}

// nhRouteSpec describes an RTM_NEWROUTE referencing a Linux nexthop group ID.
type nhRouteSpec struct {
	prefix   netip.Prefix
	table    uint32
	priority uint32
	scope    uint8
	mtu      uint32
	groupID  uint32
}

// routeNHSlot identifies an installed kernel route slot for RTA_NH_ID matching.
type routeNHSlot struct {
	prefix   string
	table    uint32
	priority uint32
}

// dumpedNexthop represents one nexthop object or group returned by RTM_GETNEXTHOP.
type dumpedNexthop struct {
	id         uint32
	family     uint8
	protocol   uint8
	flags      uint32
	ifindex    int
	gateway    netip.Addr
	encapType  uint16
	encapBytes string
	group      []nhGroupMember
	blackhole  bool
}

// nexthopNetlinkOps abstracts raw netlink operations for Linux nexthop objects
// and RTA_NH_ID routes so unit tests can drive exact ordering and failure modes
// without root privileges.
type nexthopNetlinkOps interface {
	CreateMember(id uint32, spec nhMemberSpec) error
	CreateGroup(id uint32, members []nhGroupMember) error
	DeleteNexthop(id uint32) error
	DumpNexthops() ([]dumpedNexthop, error)
	WriteNHRoute(spec nhRouteSpec, replace bool) error
	DumpRouteNexthopIDs() (map[routeNHSlot]uint32, error)
}

type nhMemberRecord struct {
	id   uint32
	key  nhMemberKey
	refs int
}

type nhGroupRecord struct {
	id      uint32
	key     string
	members []nhGroupMember
	refs    int
}

// nexthopManager reference-counts rtprotZE Linux nexthop members and multipath
// groups and coordinates ordered creation, replacement, rollback, stale sweep,
// and flush. Safe for concurrent use.
type nexthopManager struct {
	mu           sync.Mutex
	nextID       uint32
	usedIDs      map[uint32]struct{}
	members      map[uint32]*nhMemberRecord
	memberByKey  map[nhMemberKey]uint32
	groups       map[uint32]*nhGroupRecord
	groupByKey   map[string]uint32
	staleMembers map[uint32]struct{}
	staleGroups  map[uint32]struct{}
	routeGroups  map[routeKey]uint32
}

func newNexthopManager() *nexthopManager {
	return &nexthopManager{
		nextID:       minAllocatedNexthopID,
		usedIDs:      make(map[uint32]struct{}),
		members:      make(map[uint32]*nhMemberRecord),
		memberByKey:  make(map[nhMemberKey]uint32),
		groups:       make(map[uint32]*nhGroupRecord),
		groupByKey:   make(map[string]uint32),
		staleMembers: make(map[uint32]struct{}),
		staleGroups:  make(map[uint32]struct{}),
		routeGroups:  make(map[routeKey]uint32),
	}
}

func (m *nexthopManager) allocIDLocked() (uint32, error) {
	if m.nextID < minAllocatedNexthopID {
		m.nextID = minAllocatedNexthopID
	}
	candidate := m.nextID
	totalRange := uint64(math.MaxUint32) - uint64(minAllocatedNexthopID) + 1
	for range totalRange {
		if _, used := m.usedIDs[candidate]; !used {
			m.usedIDs[candidate] = struct{}{}
			if candidate == math.MaxUint32 {
				m.nextID = minAllocatedNexthopID
			} else {
				m.nextID = candidate + 1
			}
			return candidate, nil
		}
		if candidate == math.MaxUint32 {
			candidate = minAllocatedNexthopID
		} else {
			candidate++
		}
	}
	return 0, errors.New("fib-kernel: exhausted Linux nexthop object ID space")
}

// groupKey builds a canonical comparable key for a sorted member list.
func groupKey(members []nhGroupMember) string {
	var tb textbuf.Buffer
	for i, member := range members {
		if i > 0 {
			tb.Byte(',')
		}
		tb.Uint32(member.id).Byte(':').Uint(uint64(member.weight))
	}
	return tb.String()
}

func sortGroupMembers(members []nhGroupMember) {
	slices.SortFunc(members, func(a, b nhGroupMember) int {
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
}

func (d *dumpedNexthop) toMemberKey() (nhMemberKey, bool) {
	if len(d.group) > 0 {
		return nhMemberKey{}, false
	}
	if d.blackhole {
		return nhMemberKey{}, false
	}
	if d.ifindex <= 0 {
		return nhMemberKey{}, false
	}
	return nhMemberKey{
		family:     d.family,
		ifindex:    d.ifindex,
		gateway:    d.gateway,
		onLink:     d.flags&unix.RTNH_F_ONLINK != 0,
		encapType:  d.encapType,
		encapBytes: d.encapBytes,
	}, true
}

// markStartupStale records every dumped nexthop ID to avoid collisions, marks
// rtprotZE objects stale until replayed or swept, and seeds routeGroups for
// existing RTA_NH_ID routes so shared groups are not cascade-deleted on early
// withdraws or replacements.
func (m *nexthopManager) markStartupStale(dumped []dumpedNexthop, routeIDs map[routeNHSlot]uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()

	clear(m.usedIDs)
	clear(m.members)
	clear(m.memberByKey)
	clear(m.groups)
	clear(m.groupByKey)
	clear(m.staleMembers)
	clear(m.staleGroups)
	clear(m.routeGroups)

	for i := range dumped {
		item := &dumped[i]
		m.usedIDs[item.id] = struct{}{}
		if item.protocol != uint8(rtprotZE) {
			continue
		}
		if len(item.group) > 0 {
			members := slices.Clone(item.group)
			sortGroupMembers(members)
			gKey := groupKey(members)
			m.groups[item.id] = &nhGroupRecord{
				id:      item.id,
				key:     gKey,
				members: members,
			}
			m.groupByKey[gKey] = item.id
			m.staleGroups[item.id] = struct{}{}
			continue
		}
		mKey, hasKey := item.toMemberKey()
		m.members[item.id] = &nhMemberRecord{
			id:  item.id,
			key: mKey,
		}
		m.staleMembers[item.id] = struct{}{}
		if hasKey {
			m.memberByKey[mKey] = item.id
		}
	}

	// Count group -> member references from startup groups so sweeping one
	// unreferenced group does not attempt to delete a member used by another.
	for _, grp := range m.groups {
		for _, member := range grp.members {
			if st, ok := m.members[member.id]; ok {
				st.refs++
			}
		}
	}

	// Record route -> group references from startup routes.
	for slot, nhid := range routeIDs {
		grp, ok := m.groups[nhid]
		if !ok {
			continue
		}
		rk := routeKey{prefix: slot.prefix, table: slot.table}
		if _, exists := m.routeGroups[rk]; exists {
			continue
		}
		m.routeGroups[rk] = nhid
		grp.refs++
	}
}

// dumpAndSync reads the nexthop objects of the kernel and reconciles the cache with
// them. It holds m.mu for the read too, as acquireGroup does while it creates: an
// object created after the kernel answered would be missing from the answer, and the
// cache would forget an object that is there. Nothing would then delete it.
// Safe for concurrent use.
func (m *nexthopManager) dumpAndSync(ops nexthopNetlinkOps) ([]dumpedNexthop, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	dumped, err := ops.DumpNexthops()
	if err != nil {
		return nil, err
	}
	m.syncFromDumpLocked(dumped)
	return dumped, nil
}

// syncFromDumpLocked reconciles cached member and group state against a fresh
// RTM_GETNEXTHOP dump so objects deleted externally or flushed by link-down
// are removed from cache and recreated on the next write. Caller MUST hold m.mu
// since before the dump (dumpAndSync).
func (m *nexthopManager) syncFromDumpLocked(dumped []dumpedNexthop) {
	live := make(map[uint32]*dumpedNexthop, len(dumped))
	for i := range dumped {
		item := &dumped[i]
		m.usedIDs[item.id] = struct{}{}
		live[item.id] = item
	}

	for id, mem := range m.members {
		if _, ok := live[id]; ok {
			continue
		}
		if existing, keyed := m.memberByKey[mem.key]; keyed && existing == id {
			delete(m.memberByKey, mem.key)
		}
		delete(m.members, id)
		delete(m.staleMembers, id)
	}

	for id, grp := range m.groups {
		d, exists := live[id]
		membersMissing := !exists || len(d.group) != len(grp.members)
		if !membersMissing {
			for _, member := range grp.members {
				if _, ok := live[member.id]; !ok {
					membersMissing = true
					break
				}
			}
		}
		if !membersMissing {
			continue
		}
		for _, member := range grp.members {
			if st, ok := m.members[member.id]; ok && st.refs > 0 {
				st.refs--
			}
		}
		if existing, keyed := m.groupByKey[grp.key]; keyed && existing == id {
			delete(m.groupByKey, grp.key)
		}
		delete(m.groups, id)
		delete(m.staleGroups, id)
		for rk, gid := range m.routeGroups {
			if gid == id {
				delete(m.routeGroups, rk)
			}
		}
	}
}

// acquireGroup ensures every member nexthop and the multipath group exist in
// the kernel and increments the group's route reference count by 1. On any
// error, newly created objects are rolled back in reverse order (group before
// unreferenced members).
func (m *nexthopManager) acquireGroup(ops nexthopNetlinkOps, specs []nhMemberSpec, prefix netip.Prefix) (uint32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	groupMembers := make([]nhGroupMember, 0, len(specs))
	var createdMembers []uint32

	for _, spec := range specs {
		if id, ok := m.memberByKey[spec.key]; ok {
			if _, exists := m.members[id]; exists {
				delete(m.staleMembers, id)
				groupMembers = append(groupMembers, nhGroupMember{id: id, weight: spec.weight})
				continue
			}
		}
		id, err := m.allocIDLocked()
		if err != nil {
			m.rollbackCreatedMembersLocked(ops, createdMembers)
			return 0, err
		}
		if err := ops.CreateMember(id, spec); err != nil {
			delete(m.usedIDs, id)
			m.rollbackCreatedMembersLocked(ops, createdMembers)
			return 0, wrapMemberNexthopError(prefix, spec.key.encapType, err)
		}
		m.members[id] = &nhMemberRecord{id: id, key: spec.key}
		m.memberByKey[spec.key] = id
		createdMembers = append(createdMembers, id)
		groupMembers = append(groupMembers, nhGroupMember{id: id, weight: spec.weight})
	}

	sortGroupMembers(groupMembers)
	gKey := groupKey(groupMembers)
	if id, ok := m.groupByKey[gKey]; ok {
		if grp, exists := m.groups[id]; exists {
			grp.refs++
			delete(m.staleGroups, id)
			return id, nil
		}
	}

	groupID, err := m.allocIDLocked()
	if err != nil {
		m.rollbackCreatedMembersLocked(ops, createdMembers)
		return 0, err
	}
	if err := ops.CreateGroup(groupID, groupMembers); err != nil {
		delete(m.usedIDs, groupID)
		m.rollbackCreatedMembersLocked(ops, createdMembers)
		return 0, err
	}

	for _, member := range groupMembers {
		if st, ok := m.members[member.id]; ok {
			st.refs++
			delete(m.staleMembers, member.id)
		}
	}
	m.groups[groupID] = &nhGroupRecord{
		id:      groupID,
		key:     gKey,
		members: groupMembers,
		refs:    1,
	}
	m.groupByKey[gKey] = groupID
	return groupID, nil
}

func (m *nexthopManager) rollbackCreatedMembersLocked(ops nexthopNetlinkOps, created []uint32) {
	for _, id := range slices.Backward(created) {
		st, ok := m.members[id]
		if !ok {
			continue
		}
		if st.refs > 0 {
			continue
		}
		if err := deleteNexthopIgnoringAbsent(ops, id); err != nil {
			// Retain the member marked stale so sweep or flush retries deletion.
			m.staleMembers[id] = struct{}{}
			logger().Warn("fib-kernel: rollback member nexthop delete failed", "nhid", id, "error", err, "code", reportCodeFIBSyncFailure)
			continue
		}
		delete(m.memberByKey, st.key)
		delete(m.members, id)
		delete(m.staleMembers, id)
		delete(m.usedIDs, id)
	}
}

// releaseGroup decrements groupID's reference count and, when it reaches zero,
// deletes the group BEFORE decrementing and deleting unreferenced members.
// Callers MUST invoke releaseGroup only AFTER the referencing route has been
// installed, replaced, or deleted.
func (m *nexthopManager) releaseGroup(ops nexthopNetlinkOps, groupID uint32) error {
	if groupID == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.releaseGroupLocked(ops, groupID)
}

func (m *nexthopManager) releaseGroupLocked(ops nexthopNetlinkOps, groupID uint32) error {
	grp, ok := m.groups[groupID]
	if !ok {
		return fmt.Errorf("nexthop group %d not tracked: %w", groupID, unix.ENOENT)
	}
	if grp.refs > 0 {
		grp.refs--
	}
	if grp.refs > 0 {
		return nil
	}
	return m.deleteUnreferencedGroupLocked(ops, grp)
}

func (m *nexthopManager) deleteUnreferencedGroupLocked(ops nexthopNetlinkOps, grp *nhGroupRecord) error {
	if err := deleteNexthopIgnoringAbsent(ops, grp.id); err != nil {
		m.staleGroups[grp.id] = struct{}{}
		return fmt.Errorf("delete nexthop group %d: %w", grp.id, err)
	}
	delete(m.groupByKey, grp.key)
	delete(m.groups, grp.id)
	delete(m.staleGroups, grp.id)
	delete(m.usedIDs, grp.id)

	var memberErr error
	for _, member := range grp.members {
		st, ok := m.members[member.id]
		if !ok {
			continue
		}
		if st.refs > 0 {
			st.refs--
		}
		if st.refs > 0 {
			continue
		}
		if err := deleteNexthopIgnoringAbsent(ops, st.id); err != nil {
			m.staleMembers[st.id] = struct{}{}
			memberErr = errors.Join(memberErr, fmt.Errorf("delete member nexthop %d: %w", st.id, err))
			continue
		}
		delete(m.memberByKey, st.key)
		delete(m.members, st.id)
		delete(m.staleMembers, st.id)
		delete(m.usedIDs, st.id)
	}
	return memberErr
}

func (m *nexthopManager) swapRouteGroup(key routeKey, newGroupID uint32) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()

	oldGroupID := m.routeGroups[key]
	if newGroupID == 0 {
		delete(m.routeGroups, key)
		return oldGroupID
	}
	m.routeGroups[key] = newGroupID
	return oldGroupID
}

func (m *nexthopManager) takeRouteGroup(key routeKey) uint32 {
	return m.swapRouteGroup(key, 0)
}

// sweepStale deletes unrefreshed stale rtprotZE groups first, then unrefreshed
// stale rtprotZE members with zero references.
func (m *nexthopManager) sweepStale(ops nexthopNetlinkOps) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var errs error
	groupIDs := make([]uint32, 0, len(m.staleGroups))
	for id := range m.staleGroups {
		grp, ok := m.groups[id]
		if !ok {
			delete(m.staleGroups, id)
			continue
		}
		if grp.refs == 0 {
			groupIDs = append(groupIDs, id)
		}
	}
	slices.Sort(groupIDs)
	for _, id := range groupIDs {
		grp, ok := m.groups[id]
		if !ok {
			continue
		}
		if grp.refs > 0 {
			continue
		}
		if err := m.deleteUnreferencedGroupLocked(ops, grp); err != nil {
			errs = errors.Join(errs, err)
		}
	}

	memberIDs := make([]uint32, 0, len(m.staleMembers))
	for id := range m.staleMembers {
		mem, ok := m.members[id]
		if !ok {
			delete(m.staleMembers, id)
			continue
		}
		if mem.refs == 0 {
			memberIDs = append(memberIDs, id)
		}
	}
	slices.Sort(memberIDs)
	for _, id := range memberIDs {
		mem, ok := m.members[id]
		if !ok {
			continue
		}
		if mem.refs > 0 {
			continue
		}
		if err := deleteNexthopIgnoringAbsent(ops, id); err != nil {
			errs = errors.Join(errs, fmt.Errorf("sweep stale member nexthop %d: %w", id, err))
			continue
		}
		delete(m.memberByKey, mem.key)
		delete(m.members, id)
		delete(m.staleMembers, id)
		delete(m.usedIDs, id)
	}
	return errs
}

// flushAll deletes all remaining rtprotZE groups before all remaining rtprotZE
// members, including any dumped from the kernel that were not cached in memory.
func (m *nexthopManager) flushAll(ops nexthopNetlinkOps) error {
	dumped, dumpErr := ops.DumpNexthops()

	m.mu.Lock()
	defer m.mu.Unlock()

	var errs error
	if dumpErr != nil {
		errs = errors.Join(errs, fmt.Errorf("dump nexthops for flush: %w", dumpErr))
	} else {
		for i := range dumped {
			item := &dumped[i]
			if item.protocol != uint8(rtprotZE) {
				continue
			}
			if len(item.group) > 0 {
				if _, exists := m.groups[item.id]; !exists {
					members := slices.Clone(item.group)
					sortGroupMembers(members)
					gKey := groupKey(members)
					m.groups[item.id] = &nhGroupRecord{
						id:      item.id,
						key:     gKey,
						members: members,
					}
					m.groupByKey[gKey] = item.id
				}
				continue
			}
			if _, exists := m.members[item.id]; !exists {
				mKey, hasKey := item.toMemberKey()
				m.members[item.id] = &nhMemberRecord{id: item.id, key: mKey}
				if hasKey {
					m.memberByKey[mKey] = item.id
				}
			}
		}
	}

	groupIDs := make([]uint32, 0, len(m.groups))
	for id := range m.groups {
		groupIDs = append(groupIDs, id)
	}
	slices.Sort(groupIDs)
	for _, id := range groupIDs {
		grp, ok := m.groups[id]
		if !ok {
			continue
		}
		if err := deleteNexthopIgnoringAbsent(ops, grp.id); err != nil {
			errs = errors.Join(errs, fmt.Errorf("flush nexthop group %d: %w", grp.id, err))
			continue
		}
		delete(m.groupByKey, grp.key)
		delete(m.groups, grp.id)
		delete(m.staleGroups, grp.id)
		delete(m.usedIDs, grp.id)
	}

	memberIDs := make([]uint32, 0, len(m.members))
	for id := range m.members {
		memberIDs = append(memberIDs, id)
	}
	slices.Sort(memberIDs)
	for _, id := range memberIDs {
		mem, ok := m.members[id]
		if !ok {
			continue
		}
		if err := deleteNexthopIgnoringAbsent(ops, mem.id); err != nil {
			errs = errors.Join(errs, fmt.Errorf("flush member nexthop %d: %w", mem.id, err))
			continue
		}
		delete(m.memberByKey, mem.key)
		delete(m.members, mem.id)
		delete(m.staleMembers, mem.id)
		delete(m.usedIDs, mem.id)
	}
	clear(m.routeGroups)
	return errs
}

func deleteNexthopIgnoringAbsent(ops nexthopNetlinkOps, id uint32) error {
	err := ops.DeleteNexthop(id)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}

func wrapMemberNexthopError(prefix netip.Prefix, encapType uint16, err error) error {
	if !errors.Is(err, unix.EOPNOTSUPP) {
		return err
	}
	if encapType == unix.LWTUNNEL_ENCAP_SEG6 {
		var problem textbuf.Buffer
		problem.Str("SRv6 Service SID route for ").Prefix(prefix).
			Str(" was not installed: kernel has no SRv6 encapsulation")
		return opererr.Wrap(
			err,
			problem.String(),
			"The running Linux kernel lacks CONFIG_IPV6_SEG6_LWTUNNEL, so lwtunnel refused the seg6 encap route. Run Ze's kernel or a kernel built with CONFIG_IPV6_SEG6_LWTUNNEL, then confirm with ze doctor",
			"ze doctor",
		)
	}
	if encapType == lwtunnelEncapNextTable {
		var problem textbuf.Buffer
		problem.Str("static next-table route for ").Prefix(prefix).
			Str(" was not installed: kernel has no next-table lwtunnel support")
		return opererr.Wrap(
			err,
			problem.String(),
			"The running Linux kernel lacks CONFIG_LWTUNNEL_NEXT_TABLE, so lwtunnel refused the next-table encap route; run Ze on Ze's own kernel (-ze), then confirm with ze doctor",
			"ze doctor",
		)
	}
	return err
}

func (n *netlinkBackend) hasNexthopOps() bool {
	if n.nhOps != nil {
		return true
	}
	_, real := n.handle.(*netlink.Handle)
	return real
}

func (n *netlinkBackend) ensureNexthopManager() (*nexthopManager, nexthopNetlinkOps) {
	n.nhOnce.Do(func() {
		if n.nh == nil {
			n.nh = newNexthopManager()
		}
		if n.nhOps == nil {
			n.nhOps = newRawNexthopNetlinkOps()
		}
	})
	return n.nh, n.nhOps
}

func normalizeRouteTable(tableID uint32) uint32 {
	if tableID == 0 {
		return mainTableID
	}
	return tableID
}

// resolveMemberIfindex returns the Linux ifindex for an ECMP member, resolving
// explicit interface names via iface, targetless next-table entries via lo, and
// gateway-only entries via RouteGetWithOptions.
func (n *netlinkBackend) resolveMemberIfindex(prefix netip.Prefix, addr netip.Addr, ifaceName string, lookupTable, nextHopTableID uint32) (int, error) {
	if ifaceName != "" {
		return iface.ResolveLinuxIndex(ifaceName)
	}
	if !addr.IsValid() && nextHopTableID != 0 {
		return resolveLoopbackIndex()
	}
	if !addr.IsValid() {
		return 0, fmt.Errorf("next hop for %s has no gateway, device, or next-table target", prefix)
	}
	return n.resolveGatewayIfindex(addr, lookupTable)
}

func (n *netlinkBackend) resolveGatewayIfindex(gateway netip.Addr, lookupTable uint32) (int, error) {
	addr := gateway.Unmap()
	var options netlink.RouteGetOptions
	if zone := addr.Zone(); zone != "" {
		idx, err := n.mplsZoneIndex(zone)
		if err != nil {
			return 0, fmt.Errorf("resolve nexthop interface for gateway %s: zone %s: %w", gateway, zone, err)
		}
		options.OifIndex = idx
	}
	dstIP := addr.WithZone("").AsSlice()
	routes, err := n.handle.RouteGetWithOptions(dstIP, &options)
	if err != nil && iprule.VRFTables.Contains(lookupTable) && options.OifIndex == 0 {
		if vrfName, ok := n.vrfNameForTable(lookupTable); ok {
			options.VrfName = vrfName
			routes, err = n.handle.RouteGetWithOptions(dstIP, &options)
		}
	}
	if err != nil {
		return 0, fmt.Errorf("resolve nexthop interface for gateway %s: %w", gateway, err)
	}
	if len(routes) == 0 {
		return 0, fmt.Errorf("resolve nexthop interface for gateway %s: no route returned", gateway)
	}
	if routes[0].LinkIndex <= 0 {
		return 0, fmt.Errorf("resolve nexthop interface for gateway %s: no outgoing interface", gateway)
	}
	return routes[0].LinkIndex, nil
}

func (n *netlinkBackend) vrfNameForTable(tableID uint32) (string, bool) {
	links, err := n.handle.LinkList()
	if err != nil {
		return "", false
	}
	for _, l := range links {
		vrf, ok := l.(*netlink.Vrf)
		if !ok {
			continue
		}
		if vrf.Table == tableID && vrf.Attrs() != nil && vrf.Attrs().Name != "" {
			return vrf.Attrs().Name, true
		}
	}
	return "", false
}

// buildMultiPathTargets resolves all ECMP forwarding targets in r and merges
// duplicate member keys (combining weights up to 255). Returns the distinct
// member specifications ready for nexthop group creation.
func (n *netlinkBackend) buildMultiPathTargets(r RichRoute) ([]nhMemberSpec, error) {
	specs := make([]nhMemberSpec, 0, len(r.ECMPPaths)+1)
	if namesATarget(r.NextHop, r.Interface, r.NextHopTableID) {
		spec, err := n.buildOneMemberSpec(r.Prefix, r.TableID, r.NextHop, r.Interface, r.Weight, r.OnLink, r.NextHopTableID, r.Labels, r.SRv6SID)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	for _, p := range r.ECMPPaths {
		spec, err := n.buildOneMemberSpec(r.Prefix, r.TableID, p.NextHop, p.Interface, p.Weight, p.OnLink, p.NextHopTableID, p.Labels, r.SRv6SID)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	if len(specs) > maxECMPGroupMembers {
		return nil, fmt.Errorf("ECMP route %s has %d targets, exceeding Linux max %d", r.Prefix, len(specs), maxECMPGroupMembers)
	}
	return mergeDistinctNexthopMembers(specs), nil
}

func (n *netlinkBackend) buildOneMemberSpec(
	prefix netip.Prefix,
	routeTable uint32,
	addr netip.Addr,
	ifaceName string,
	weight uint8,
	onLink bool,
	nextHopTableID uint32,
	labels []uint32,
	sid netip.Addr,
) (nhMemberSpec, error) {
	if !namesATarget(addr, ifaceName, nextHopTableID) {
		return nhMemberSpec{}, fmt.Errorf("next hop for %s has no gateway, device, or next-table target", prefix)
	}
	if _, _, err := buildGatewayForEncap(prefix, addr, !sid.Is6() && len(labels) > 0); err != nil {
		return nhMemberSpec{}, err
	}
	lookupTable := nextHopTableID
	if lookupTable == 0 {
		lookupTable = routeTable
	}
	ifindex, err := n.resolveMemberIfindex(prefix, addr, ifaceName, lookupTable, nextHopTableID)
	if err != nil {
		return nhMemberSpec{}, err
	}
	// Linux refuses a member with no family ("Invalid address family"), so one
	// with no gateway names the family of its route.
	var family uint8 = unix.AF_INET6
	if prefix.Addr().Unmap().Is4() {
		family = unix.AF_INET
	}
	var cleanAddr netip.Addr
	if addr.IsValid() {
		cleanAddr = addr.Unmap().WithZone("")
		if cleanAddr.Is4() {
			family = unix.AF_INET
		} else {
			family = unix.AF_INET6
		}
	}
	var encapType uint16
	var encapBytes string
	if encap := buildRouteEncap(labels, sid, addr, ifaceName, nextHopTableID); encap != nil {
		encapType = uint16(encap.Type()) //nolint:gosec // kernel LWTUNNEL_ENCAP_* enum fits in uint16
		encoded, err := encap.Encode()
		if err != nil {
			return nhMemberSpec{}, fmt.Errorf("encode nexthop encap for %s: %w", prefix, err)
		}
		encapBytes = string(encoded)
	}
	wireWeight := uint8(0)
	if weight > 1 {
		wireWeight = weight - 1
	}
	return nhMemberSpec{
		key: nhMemberKey{
			family:     family,
			ifindex:    ifindex,
			gateway:    cleanAddr,
			onLink:     onLink,
			encapType:  encapType,
			encapBytes: encapBytes,
		},
		weight: wireWeight,
	}, nil
}

func mergeDistinctNexthopMembers(specs []nhMemberSpec) []nhMemberSpec {
	if len(specs) <= 1 {
		return specs
	}
	indexByKey := make(map[nhMemberKey]int, len(specs))
	merged := make([]nhMemberSpec, 0, len(specs))
	for _, spec := range specs {
		idx, exists := indexByKey[spec.key]
		if !exists {
			indexByKey[spec.key] = len(merged)
			merged = append(merged, spec)
			continue
		}
		combined := min(int(merged[idx].weight)+1+int(spec.weight)+1, 255)
		merged[idx].weight = uint8(combined - 1) //nolint:gosec // clamped to 255 above
	}
	return merged
}

func validateRouteScalarBounds(r RichRoute) (uint32, uint32, error) {
	priority := routePriority(r.Distance, r.Metric)
	if uint64(priority) > maxNetlinkInt {
		return 0, 0, fmt.Errorf("metric %d exceeds %d, the largest this build can program through netlink", priority, maxNetlinkInt)
	}
	if uint64(r.TableID) > maxNetlinkInt {
		return 0, 0, fmt.Errorf("table %d exceeds %d, the largest this build can program through netlink", r.TableID, maxNetlinkInt)
	}
	if uint64(r.PathMTU) > maxNetlinkInt {
		return 0, 0, fmt.Errorf("path MTU %d exceeds the netlink attribute integer range", r.PathMTU)
	}
	if r.SRv6SID.IsValid() {
		if err := validateSRv6SID(r.SRv6SID); err != nil {
			return 0, 0, err
		}
	}
	return priority, normalizeRouteTable(r.TableID), nil
}

func (n *netlinkBackend) checkSRv6InstancePatch(r RichRoute) error {
	if !iprule.VRFTables.Contains(r.TableID) {
		return nil
	}
	if !r.SRv6SID.Is6() {
		return nil
	}
	answer := n.srv6Patch.ask()
	if answer.State == kernelcap.StatePresent {
		return nil
	}
	return srv6InstanceRefusal(r, answer)
}

func ecmpRouteScope(prefix netip.Prefix, specs []nhMemberSpec) uint8 {
	if !prefix.Addr().Unmap().Is4() {
		return unix.RT_SCOPE_UNIVERSE
	}
	for _, spec := range specs {
		if spec.key.gateway.IsValid() {
			return unix.RT_SCOPE_UNIVERSE
		}
		if spec.key.encapType == lwtunnelEncapNextTable {
			return unix.RT_SCOPE_UNIVERSE
		}
		if spec.key.ifindex == 0 {
			return unix.RT_SCOPE_UNIVERSE
		}
	}
	return unix.RT_SCOPE_LINK
}

// singleTargetRichRoute collapses a single-target ECMP RichRoute (for example,
// when ECMPPaths has 1 entry and no primary target, or repeated targets merge)
// to a direct single-path RichRoute without nexthop objects.
func singleTargetRichRoute(r RichRoute) RichRoute {
	out := r
	out.ECMPPaths = nil
	if namesATarget(r.NextHop, r.Interface, r.NextHopTableID) {
		return out
	}
	if len(r.ECMPPaths) > 0 {
		first := r.ECMPPaths[0]
		out.NextHop = first.NextHop
		out.Interface = first.Interface
		out.OnLink = first.OnLink
		out.Weight = first.Weight
		out.NextHopTableID = first.NextHopTableID
		if !r.SRv6SID.Is6() {
			out.Labels = first.Labels
		}
	}
	return out
}

func (n *netlinkBackend) acquireAndWriteNHRoute(
	mgr *nexthopManager,
	ops nexthopNetlinkOps,
	r RichRoute,
	specs []nhMemberSpec,
	table, priority uint32,
	replace bool,
) (uint32, error) {
	groupID, err := mgr.acquireGroup(ops, specs, r.Prefix)
	if err != nil {
		return 0, err
	}

	routeSpec := nhRouteSpec{
		prefix:   r.Prefix.Masked(),
		table:    table,
		priority: priority,
		scope:    ecmpRouteScope(r.Prefix, specs),
		mtu:      r.PathMTU,
		groupID:  groupID,
	}
	writeErr := ops.WriteNHRoute(routeSpec, replace)
	if writeErr != nil && (errors.Is(writeErr, unix.ENOENT) || errors.Is(writeErr, unix.EINVAL)) {
		if _, dumpErr := mgr.dumpAndSync(ops); dumpErr == nil {
			_ = mgr.releaseGroup(ops, groupID) //nolint:errcheck // best-effort cleanup before retry
			if retryGroup, acqErr := mgr.acquireGroup(ops, specs, r.Prefix); acqErr == nil {
				groupID = retryGroup
				routeSpec.groupID = groupID
				writeErr = ops.WriteNHRoute(routeSpec, replace)
			}
		}
	}
	if writeErr != nil {
		if relErr := mgr.releaseGroup(ops, groupID); relErr != nil && !errors.Is(relErr, unix.ENOENT) {
			logger().Warn("fib-kernel: rollback nexthop group failed", "nhid", groupID, "error", relErr, "code", reportCodeFIBSyncFailure)
		}
		return 0, writeErr
	}
	return groupID, nil
}

func (n *netlinkBackend) addECMPNexthopRoute(r RichRoute) error {
	priority, table, err := validateRouteScalarBounds(r)
	if err != nil {
		return err
	}
	if err := n.checkSRv6InstancePatch(r); err != nil {
		return err
	}
	specs, err := n.buildMultiPathTargets(r)
	if err != nil {
		return err
	}
	if len(specs) < 2 {
		return n.addDirectRichRoute(singleTargetRichRoute(r))
	}
	if needsLabelSpace(r) {
		ensureLabelSpace()
	}

	mgr, ops := n.ensureNexthopManager()
	groupID, err := n.acquireAndWriteNHRoute(mgr, ops, r, specs, table, priority, false)
	if err != nil {
		return err
	}

	rk := routeKey{prefix: r.Prefix.Masked().String(), table: table}
	if prevGroup := mgr.swapRouteGroup(rk, groupID); prevGroup != 0 {
		if relErr := mgr.releaseGroup(ops, prevGroup); relErr != nil && !errors.Is(relErr, unix.ENOENT) {
			logger().Warn("fib-kernel: release previous nexthop group failed", "nhid", prevGroup, "error", relErr, "code", reportCodeFIBSyncFailure)
		}
	}
	return nil
}

func (n *netlinkBackend) replaceECMPNexthopRoute(r RichRoute) error {
	priority, table, err := validateRouteScalarBounds(r)
	if err != nil {
		return err
	}
	if err := n.checkSRv6InstancePatch(r); err != nil {
		return err
	}
	specs, err := n.buildMultiPathTargets(r)
	if err != nil {
		return err
	}
	if len(specs) < 2 {
		return n.replaceDirectRichRoute(singleTargetRichRoute(r))
	}

	maskedPrefix := r.Prefix.Masked()
	_, cidr, err := net.ParseCIDR(maskedPrefix.String())
	if err != nil {
		return fmt.Errorf("parse prefix %v: %w", r.Prefix, err)
	}
	family := netlink.FAMILY_V6
	lookupPriority := int(priority)
	if maskedPrefix.Addr().Is4() {
		family = netlink.FAMILY_V4
	} else if lookupPriority == 0 {
		lookupPriority = 1024
	}

	current, err := n.handle.RouteListFiltered(family, &netlink.Route{Dst: cidr, Table: int(table)},
		netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
	if err != nil {
		return fmt.Errorf("route ownership lookup %s: %w", cidr, err)
	}
	replace := false
	for i := range current {
		if current[i].Priority != lookupPriority {
			continue
		}
		if current[i].Protocol != rtprotZE {
			return fmt.Errorf("route %s table %d priority %d belongs to protocol %d: %w",
				cidr, table, lookupPriority, current[i].Protocol, unix.EEXIST)
		}
		replace = true
	}

	if needsLabelSpace(r) {
		ensureLabelSpace()
	}

	mgr, ops := n.ensureNexthopManager()
	groupID, err := n.acquireAndWriteNHRoute(mgr, ops, r, specs, table, priority, replace)
	if err != nil {
		return err
	}

	rk := routeKey{prefix: maskedPrefix.String(), table: table}
	if oldGroup := mgr.swapRouteGroup(rk, groupID); oldGroup != 0 {
		if relErr := mgr.releaseGroup(ops, oldGroup); relErr != nil && !errors.Is(relErr, unix.ENOENT) {
			logger().Warn("fib-kernel: release superseded nexthop group failed", "nhid", oldGroup, "error", relErr, "code", reportCodeFIBSyncFailure)
		}
	}

	var delErr error
	failed := 0
	for i := range current {
		if current[i].Protocol != rtprotZE {
			continue
		}
		if current[i].Priority == lookupPriority {
			continue
		}
		dErr := n.handle.RouteDel(&netlink.Route{
			Dst:      cidr,
			Table:    int(table), //nolint:gosec // bounded by validateRouteScalarBounds
			Priority: current[i].Priority,
			Protocol: rtprotZE,
			Tos:      current[i].Tos,
		})
		if errors.Is(dErr, unix.ESRCH) {
			continue
		}
		if dErr != nil {
			failed++
			delErr = errors.Join(delErr, fmt.Errorf("remove superseded route %s priority %d: %w", cidr, current[i].Priority, dErr))
		}
	}
	if delErr != nil {
		return &supersededDeleteError{
			table: table,
			count: failed,
			err:   delErr,
		}
	}
	return nil
}

func (n *netlinkBackend) releaseRouteNexthopGroup(prefix netip.Prefix, tableID uint32) {
	if !n.hasNexthopOps() {
		return
	}
	mgr, ops := n.ensureNexthopManager()
	rk := routeKey{prefix: prefix.Masked().String(), table: normalizeRouteTable(tableID)}
	oldGroup := mgr.takeRouteGroup(rk)
	if oldGroup == 0 {
		return
	}
	if err := mgr.releaseGroup(ops, oldGroup); err != nil && !errors.Is(err, unix.ENOENT) {
		logger().Warn("fib-kernel: release route nexthop group failed", "prefix", rk.prefix, "table", rk.table, "nhid", oldGroup, "error", err, "code", reportCodeFIBSyncFailure)
	}
}

func (n *netlinkBackend) startupNexthopSweep() error {
	if !n.hasNexthopOps() {
		return nil
	}
	mgr, ops := n.ensureNexthopManager()
	dumped, err := ops.DumpNexthops()
	if err != nil {
		return err
	}
	routeIDs, err := ops.DumpRouteNexthopIDs()
	if err != nil {
		return err
	}
	mgr.markStartupStale(dumped, routeIDs)
	return nil
}

func (n *netlinkBackend) sweepStaleNexthops() error {
	if !n.hasNexthopOps() {
		return nil
	}
	mgr, ops := n.ensureNexthopManager()
	return mgr.sweepStale(ops)
}

func (n *netlinkBackend) flushNexthops() error {
	if !n.hasNexthopOps() {
		return nil
	}
	mgr, ops := n.ensureNexthopManager()
	return mgr.flushAll(ops)
}

func (n *netlinkBackend) enrichListedRoutesWithNexthops(listed []installedRoute) ([]installedRoute, error) {
	if !n.hasNexthopOps() {
		return listed, nil
	}
	mgr, ops := n.ensureNexthopManager()
	dumped, err := mgr.dumpAndSync(ops)
	if err != nil {
		return nil, fmt.Errorf("nexthop list: %w", err)
	}
	if len(listed) == 0 {
		return listed, nil
	}

	routeIDs, err := ops.DumpRouteNexthopIDs()
	if err != nil {
		return nil, fmt.Errorf("route nexthop ID list: %w", err)
	}
	if len(routeIDs) == 0 {
		return listed, nil
	}

	dumpedByID := make(map[uint32]*dumpedNexthop, len(dumped))
	for i := range dumped {
		dumpedByID[dumped[i].id] = &dumped[i]
	}
	// Many routes use one group, so its text is built once.
	forwarding := make(map[uint32]string)

	for i := range listed {
		slot := routeNHSlot{
			prefix:   listed[i].prefix,
			table:    listed[i].table,
			priority: listed[i].metric,
		}
		nhid, ok := routeIDs[slot]
		if !ok {
			continue
		}
		if nhid == 0 {
			continue
		}
		paths, built := forwarding[nhid]
		if !built {
			paths = nexthopForwarding(nhid, dumpedByID)
			forwarding[nhid] = paths
		}
		listed[i].paths = paths
		nh, exists := dumpedByID[nhid]
		if !exists {
			listed[i].nextHops = 0
			listed[i].degraded = true
			continue
		}
		if len(nh.group) == 0 {
			if nh.flags&unix.RTNH_F_DEAD == 0 {
				listed[i].nextHops = 1
			} else {
				listed[i].nextHops = 0
				listed[i].degraded = true
			}
			continue
		}
		live := 0
		degraded := nh.flags&unix.RTNH_F_DEAD != 0
		for _, member := range nh.group {
			mem, memExists := dumpedByID[member.id]
			if !memExists {
				degraded = true
				continue
			}
			if mem.flags&unix.RTNH_F_DEAD != 0 {
				degraded = true
				continue
			}
			live++
		}
		listed[i].nextHops = live
		if degraded || live == 0 {
			listed[i].degraded = true
		}
	}
	return listed, nil
}

// nexthopForwarding is the paths of installedRoute for a route that uses the
// nexthop object nhid, a group or a single next hop. What the dump does not hold is
// named as unreadable, never left out, so it does not pass for a plain path.
func nexthopForwarding(nhid uint32, dumped map[uint32]*dumpedNexthop) string {
	object, listed := dumped[nhid]
	if !listed {
		return pathUnreadable
	}
	if len(object.group) == 0 {
		return object.pathForwarding()
	}
	paths := make([]string, 0, len(object.group))
	for _, member := range object.group {
		hop, memberListed := dumped[member.id]
		if !memberListed {
			paths = append(paths, pathUnreadable)
			continue
		}
		paths = append(paths, hop.pathForwarding())
	}
	return joinPathForwarding(paths)
}

// pathForwarding is the text of a nexthop object that is not a group.
func (d *dumpedNexthop) pathForwarding() string {
	if d.encapType != unix.LWTUNNEL_ENCAP_MPLS {
		return pathForwarding(d.gateway, nil)
	}
	push := &netlink.MPLSEncap{}
	if err := push.Decode([]byte(d.encapBytes)); err != nil {
		return pathUnreadable
	}
	return pathForwarding(d.gateway, pushedLabels(push))
}

// rawNexthopNetlinkOps sends raw NETLINK_ROUTE messages for RTM_*NEXTHOP and
// RTA_NH_ID routes over a persistent socket bound to the backend's network
// namespace, so monitor goroutines write into the same namespace as Add/Replace.
type rawNexthopNetlinkOps struct {
	sockets map[int]*nl.SocketHandle
}

func newRawNexthopNetlinkOps() *rawNexthopNetlinkOps {
	s, err := nl.GetNetlinkSocketAt(netns.None(), netns.None(), unix.NETLINK_ROUTE)
	if err != nil {
		return &rawNexthopNetlinkOps{}
	}
	if err := s.SetSendTimeout(&nl.SocketTimeoutTv); err != nil {
		s.Close()
		return &rawNexthopNetlinkOps{}
	}
	if err := s.SetReceiveTimeout(&nl.SocketTimeoutTv); err != nil {
		s.Close()
		return &rawNexthopNetlinkOps{}
	}
	if nl.EnableErrorMessageReporting {
		_ = s.SetExtAck(true)
	}
	return &rawNexthopNetlinkOps{
		sockets: map[int]*nl.SocketHandle{
			unix.NETLINK_ROUTE: {Socket: s},
		},
	}
}

func (o *rawNexthopNetlinkOps) close() {
	if o == nil {
		return
	}
	for _, sh := range o.sockets {
		sh.Close()
	}
	o.sockets = nil
}

func (o *rawNexthopNetlinkOps) newRequest(proto, flags int) *nl.NetlinkRequest {
	if o == nil {
		return nl.NewNetlinkRequest(proto, flags)
	}
	if len(o.sockets) == 0 {
		return nl.NewNetlinkRequest(proto, flags)
	}
	return &nl.NetlinkRequest{
		Len:     uint32(unix.SizeofNlMsghdr),
		Type:    uint16(proto),
		Flags:   unix.NLM_F_REQUEST | uint16(flags),
		Sockets: o.sockets,
	}
}

type nhMsgData struct {
	unix.Nhmsg
}

func (m *nhMsgData) Len() int {
	return unix.SizeofNhmsg
}

func (m *nhMsgData) Serialize() []byte {
	return serializeNhmsg(m.Nhmsg)
}

func serializeNhmsg(msg unix.Nhmsg) []byte {
	var body [unix.SizeofNhmsg]byte
	body[0] = msg.Family
	body[1] = msg.Scope
	body[2] = msg.Protocol
	body[3] = msg.Resvd
	binary.NativeEndian.PutUint32(body[4:8], msg.Flags)
	return body[:]
}

func (o *rawNexthopNetlinkOps) CreateMember(id uint32, spec nhMemberSpec) error {
	hdr := unix.Nhmsg{
		Family:   spec.key.family,
		Scope:    unix.RT_SCOPE_UNIVERSE,
		Protocol: uint8(rtprotZE),
	}
	if spec.key.onLink {
		hdr.Flags |= unix.RTNH_F_ONLINK
	}
	req := o.newRequest(unix.RTM_NEWNEXTHOP, unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	req.AddData(&nhMsgData{Nhmsg: hdr})
	req.AddData(nl.NewRtAttr(unix.NHA_ID, nl.Uint32Attr(id)))
	req.AddData(nl.NewRtAttr(unix.NHA_OIF, nl.Uint32Attr(uint32(spec.key.ifindex)))) //nolint:gosec // kernel ifindex is positive
	if spec.key.gateway.IsValid() {
		if spec.key.gateway.Is4() {
			ip4 := spec.key.gateway.As4()
			req.AddData(nl.NewRtAttr(unix.NHA_GATEWAY, ip4[:]))
		} else {
			ip6 := spec.key.gateway.As16()
			req.AddData(nl.NewRtAttr(unix.NHA_GATEWAY, ip6[:]))
		}
	}
	if spec.key.encapType != 0 {
		et := make([]byte, 2)
		binary.NativeEndian.PutUint16(et, spec.key.encapType)
		req.AddData(nl.NewRtAttr(unix.NHA_ENCAP_TYPE, et))
		req.AddData(nl.NewRtAttr(unix.NHA_ENCAP|unix.NLA_F_NESTED, []byte(spec.key.encapBytes)))
	}
	_, err := req.Execute(unix.NETLINK_ROUTE, 0)
	return err
}

func (o *rawNexthopNetlinkOps) CreateGroup(id uint32, members []nhGroupMember) error {
	hdr := unix.Nhmsg{
		Family:   unix.AF_UNSPEC,
		Scope:    unix.RT_SCOPE_UNIVERSE,
		Protocol: uint8(rtprotZE),
	}
	req := o.newRequest(unix.RTM_NEWNEXTHOP, unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	req.AddData(&nhMsgData{Nhmsg: hdr})
	req.AddData(nl.NewRtAttr(unix.NHA_ID, nl.Uint32Attr(id)))

	grpBuf := make([]byte, len(members)*unix.SizeofNexthopGrp)
	for i, member := range members {
		off := i * unix.SizeofNexthopGrp
		binary.NativeEndian.PutUint32(grpBuf[off:off+4], member.id)
		grpBuf[off+4] = member.weight
	}
	req.AddData(nl.NewRtAttr(unix.NHA_GROUP, grpBuf))

	gt := make([]byte, 2)
	binary.NativeEndian.PutUint16(gt, nexthopGrpTypeMPATH)
	req.AddData(nl.NewRtAttr(unix.NHA_GROUP_TYPE, gt))

	_, err := req.Execute(unix.NETLINK_ROUTE, 0)
	return err
}

func (o *rawNexthopNetlinkOps) DeleteNexthop(id uint32) error {
	req := o.newRequest(unix.RTM_DELNEXTHOP, unix.NLM_F_ACK)
	req.AddData(&nhMsgData{})
	req.AddData(nl.NewRtAttr(unix.NHA_ID, nl.Uint32Attr(id)))
	_, err := req.Execute(unix.NETLINK_ROUTE, 0)
	return err
}

func (o *rawNexthopNetlinkOps) DumpNexthops() ([]dumpedNexthop, error) {
	return nldump.Complete(func() ([]dumpedNexthop, error) {
		req := o.newRequest(unix.RTM_GETNEXTHOP, unix.NLM_F_DUMP)
		req.AddData(&nhMsgData{})
		msgs, err := req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWNEXTHOP)
		if err != nil {
			return nil, err
		}
		result := make([]dumpedNexthop, 0, len(msgs))
		for _, msg := range msgs {
			if len(msg) < unix.SizeofNhmsg {
				continue
			}
			item := dumpedNexthop{
				family:   msg[0],
				protocol: msg[2],
				flags:    binary.NativeEndian.Uint32(msg[4:8]),
			}
			attrs, parseErr := nl.ParseRouteAttr(msg[unix.SizeofNhmsg:])
			if parseErr != nil {
				return nil, fmt.Errorf("parse nexthop attributes: %w", parseErr)
			}
			for _, attr := range attrs {
				switch attr.Attr.Type & nlattrTypeMask {
				case unix.NHA_ID:
					if len(attr.Value) >= 4 {
						item.id = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				case unix.NHA_OIF:
					if len(attr.Value) >= 4 {
						item.ifindex = int(binary.NativeEndian.Uint32(attr.Value[:4]))
					}
				case unix.NHA_GATEWAY:
					if addr, ok := netip.AddrFromSlice(attr.Value); ok {
						item.gateway = addr.Unmap()
					}
				case unix.NHA_ENCAP_TYPE:
					if len(attr.Value) >= 2 {
						item.encapType = binary.NativeEndian.Uint16(attr.Value[:2])
					}
				case unix.NHA_ENCAP:
					item.encapBytes = string(attr.Value)
				case unix.NHA_BLACKHOLE:
					item.blackhole = true
				case unix.NHA_GROUP:
					count := min(len(attr.Value)/unix.SizeofNexthopGrp, maxECMPGroupMembers)
					item.group = make([]nhGroupMember, 0, count)
					for idx := range count {
						off := idx * unix.SizeofNexthopGrp
						item.group = append(item.group, nhGroupMember{
							id:     binary.NativeEndian.Uint32(attr.Value[off : off+4]),
							weight: attr.Value[off+4],
						})
					}
				}
			}
			if item.id != 0 {
				result = append(result, item)
			}
		}
		return result, nil
	})
}

func (o *rawNexthopNetlinkOps) WriteNHRoute(spec nhRouteSpec, replace bool) error {
	flags := unix.NLM_F_CREATE | unix.NLM_F_ACK
	if replace {
		flags |= unix.NLM_F_REPLACE
	} else {
		flags |= unix.NLM_F_EXCL
	}
	req := o.newRequest(unix.RTM_NEWROUTE, flags)

	addr := spec.prefix.Masked().Addr().Unmap()
	msg := nl.NewRtMsg()
	msg.Dst_len = uint8(spec.prefix.Bits()) //nolint:gosec // prefix bits <= 128
	msg.Protocol = uint8(rtprotZE)
	msg.Scope = spec.scope
	msg.Type = unix.RTN_UNICAST
	if spec.table >= 256 {
		msg.Table = unix.RT_TABLE_UNSPEC
	} else {
		msg.Table = uint8(spec.table) //nolint:gosec // guarded by < 256
	}
	var dstBytes []byte
	if addr.Is4() {
		msg.Family = unix.AF_INET
		ip4 := addr.As4()
		dstBytes = ip4[:]
	} else {
		msg.Family = unix.AF_INET6
		ip6 := addr.As16()
		dstBytes = ip6[:]
	}
	req.AddData(msg)
	req.AddData(nl.NewRtAttr(unix.RTA_DST, dstBytes))
	if spec.table >= 256 {
		req.AddData(nl.NewRtAttr(unix.RTA_TABLE, nl.Uint32Attr(spec.table)))
	}
	if spec.priority > 0 {
		req.AddData(nl.NewRtAttr(unix.RTA_PRIORITY, nl.Uint32Attr(spec.priority)))
	}
	req.AddData(nl.NewRtAttr(attrNexthopID, nl.Uint32Attr(spec.groupID)))
	if spec.mtu > 0 {
		metricsAttr := nl.NewRtAttr(unix.RTA_METRICS, nil)
		metricsAttr.AddRtAttr(unix.RTAX_MTU, nl.Uint32Attr(spec.mtu))
		req.AddData(metricsAttr)
	}
	_, err := req.Execute(unix.NETLINK_ROUTE, 0)
	return err
}

func (o *rawNexthopNetlinkOps) DumpRouteNexthopIDs() (map[routeNHSlot]uint32, error) {
	result := make(map[routeNHSlot]uint32)
	for _, family := range []uint8{unix.AF_INET, unix.AF_INET6} {
		msgs, err := nldump.Complete(func() ([][]byte, error) {
			req := o.newRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
			req.AddData(&nl.RtMsg{
				Family:   family,
				Table:    unix.RT_TABLE_UNSPEC,
				Protocol: uint8(rtprotZE),
			})
			return req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
		})
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			if len(m) < unix.SizeofRtMsg {
				continue
			}
			hdr := nl.DeserializeRtMsg(m)
			if hdr.Protocol != uint8(rtprotZE) {
				continue
			}
			attrs, parseErr := nl.ParseRouteAttr(m[unix.SizeofRtMsg:])
			if parseErr != nil {
				return nil, fmt.Errorf("parse route attributes: %w", parseErr)
			}
			dstAddr := netip.IPv6Unspecified()
			if hdr.Family == unix.AF_INET {
				dstAddr = netip.IPv4Unspecified()
			}
			table := uint32(hdr.Table)
			var priority uint32
			var nhid uint32
			for _, attr := range attrs {
				switch attr.Attr.Type & nlattrTypeMask {
				case unix.RTA_DST:
					if a, ok := netip.AddrFromSlice(attr.Value); ok {
						dstAddr = a.Unmap()
					}
				case unix.RTA_TABLE:
					if len(attr.Value) >= 4 {
						table = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				case unix.RTA_PRIORITY:
					if len(attr.Value) >= 4 {
						priority = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				case attrNexthopID:
					if len(attr.Value) >= 4 {
						nhid = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				}
			}
			if nhid == 0 {
				continue
			}
			pfx := netip.PrefixFrom(dstAddr, int(hdr.Dst_len))
			if !pfx.IsValid() {
				continue
			}
			slot := routeNHSlot{
				prefix:   pfx.String(),
				table:    table,
				priority: priority,
			}
			result[slot] = nhid
		}
	}
	return result, nil
}
