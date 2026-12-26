// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- deny ACL and ACL lock for waiting tunnels
// Related: register_startup.go -- registers these callbacks on firewall-acl
// Related: backend_linux.go -- bindACLs shares aclMu to serialize interface ACL list updates
// Related: link_hold_linux.go -- sweeps orphaned deny ACLs after marking passes

//go:build linux

package firewallvpp

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"

	"go.fd.io/govpp/adapter"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// denyACLTag tags the deny-all ACL bound to waiting tunnels while their
// firewall rules are not yet in VPP. Its prefix is distinct from aclTagPrefix
// ("ze/") so discoverACLs never treats it as an orphaned firewall table ACL.
const denyACLTag = "ze-hold/deny"

// aclMu serializes every VPP interface ACL list read-merge-write in this
// package: bindACLs and its undo in reconcileWithOps, binding a waiting
// tunnel's deny-all ACL, removing that deny-all ACL, and sweeping leftover
// deny-all ACLs.
//
// Lock discipline: aclMu is a leaf lock for VPP ACL list I/O. Holders MUST NOT
// call LinkHold or iface/vpp while holding aclMu.
var aclMu sync.Mutex

// denyACLOps is the narrow GoVPP ACL surface used by waiting-tunnel deny-ACL
// operations. Extracted as an interface so unit tests exercise the full
// read-merge-write and locking logic without a running VPP daemon.
type denyACLOps interface {
	aclAddReplace(req *govppacl.ACLAddReplace) (uint32, error)
	aclDel(aclIndex uint32) error
	aclDump() ([]aclDumpEntry, error)
	aclInterfaceListDump(swIfIndex interface_types.InterfaceIndex) (ifaceACLList, error)
	aclInterfaceListDumpAll() (map[interface_types.InterfaceIndex]ifaceACLList, error)
	aclInterfaceSetACLList(swIfIndex interface_types.InterfaceIndex, nInput uint8, acls []uint32) error
	close()
}

type govppDenyACLOps struct {
	*govppOps
}

func (g *govppDenyACLOps) close() {
	if g.ch != nil {
		g.ch.Close()
	}
}

var newDenyACLOps = openDenyACLOps

func openDenyACLOps(conn *vppcomp.Connector) (denyACLOps, error) {
	if conn == nil {
		return nil, fmt.Errorf("firewall-vpp: %w", core.ErrNotConnected)
	}
	ch, err := conn.NewChannel()
	if err != nil {
		return nil, fmt.Errorf("firewall-vpp: new channel: %w", err)
	}
	ops := newGovppOps(ch)
	ops.openStream = conn.NewStream
	return &govppDenyACLOps{govppOps: ops}, nil
}

// denyAllACLRules returns VPP ACL rules denying all IPv4 (0.0.0.0/0) and
// IPv6 (::/0) traffic.
func denyAllACLRules() []acl_types.ACLRule {
	rule := defaultPolicyRule(firewall.PolicyDrop)
	return rule.inFamilies(familiesBoth)
}

// bindWaitingTunnelDenyACL binds a deny-all ACL at the front of swIfIndex's
// input ACL vector before the tunnel receives addresses. Safe for concurrent
// use with firewall applies because both serialize under aclMu.
func bindWaitingTunnelDenyACL(conn *vppcomp.Connector, swIfIndex uint32) error {
	ops, err := newDenyACLOps(conn)
	if err != nil {
		return asDataplaneTimeout(err)
	}
	defer ops.close()
	return asDataplaneTimeout(bindDenyACLWithOps(ops, interface_types.InterfaceIndex(swIfIndex)))
}

// removeWaitingTunnelDenyACL strips any denyACLTag ACL from swIfIndex while
// preserving all other ACLs and deletes the deny ACL object if no interface
// still binds it. Uses conn directly so it works even when the firewall plugin
// is not running.
func removeWaitingTunnelDenyACL(conn *vppcomp.Connector, swIfIndex uint32) error {
	ops, err := newDenyACLOps(conn)
	if err != nil {
		return asDataplaneTimeout(err)
	}
	defer ops.close()
	return asDataplaneTimeout(removeDenyACLWithOps(ops, interface_types.InterfaceIndex(swIfIndex)))
}

// sweepWaitingTunnelDenyACLs detaches any denyACLTag ACL from every interface
// not in keepWaiting and deletes any denyACLTag ACL that is no longer bound
// anywhere. When the link hold is off, keepWaiting is empty so every leftover
// deny ACL is removed. Uses conn directly so it works without the firewall
// plugin running.
func sweepWaitingTunnelDenyACLs(conn *vppcomp.Connector, keepWaiting map[uint32]bool) error {
	ops, err := newDenyACLOps(conn)
	if err != nil {
		return asDataplaneTimeout(err)
	}
	defer ops.close()
	return asDataplaneTimeout(sweepDenyACLsWithOps(ops, keepWaiting))
}

func bindDenyACLWithOps(ops denyACLOps, swIfIndex interface_types.InterfaceIndex) error {
	aclMu.Lock()
	defer aclMu.Unlock()

	denyIndex, err := ensureDenyACLLocked(ops)
	if err != nil {
		return fmt.Errorf("firewall-vpp: bind deny ACL on interface %d: %w", swIfIndex, err)
	}
	current, err := ops.aclInterfaceListDump(swIfIndex)
	if err != nil {
		return fmt.Errorf("firewall-vpp: dump ACL list for interface %d: %w", swIfIndex, err)
	}
	if denyACLAtFront(current, denyIndex) {
		return nil
	}
	nInput := min(int(current.nInput), len(current.acls))
	newInput := make([]uint32, 0, nInput+1)
	newInput = append(newInput, denyIndex)
	for _, idx := range current.acls[:nInput] {
		if idx == denyIndex {
			continue
		}
		newInput = append(newInput, idx)
	}
	newOutput := make([]uint32, 0, len(current.acls)-nInput)
	for _, idx := range current.acls[nInput:] {
		if idx == denyIndex {
			continue
		}
		newOutput = append(newOutput, idx)
	}
	total := len(newInput) + len(newOutput)
	if total > math.MaxUint8 {
		return fmt.Errorf("firewall-vpp: interface %d needs %d ACLs with deny ACL, and VPP holds at most %d",
			swIfIndex, total, math.MaxUint8)
	}
	merged := slices.Concat(newInput, newOutput)
	if err := ops.aclInterfaceSetACLList(swIfIndex, uint8(len(newInput)), merged); err != nil {
		return fmt.Errorf("firewall-vpp: bind deny ACL on interface %d: %w", swIfIndex, err)
	}
	return nil
}

func removeDenyACLWithOps(ops denyACLOps, swIfIndex interface_types.InterfaceIndex) error {
	aclMu.Lock()
	defer aclMu.Unlock()

	denyIndexes, sortedIndexes, err := findDenyACLsLocked(ops)
	if err != nil {
		if isAbsentACLPluginError(err) {
			return nil
		}
		return fmt.Errorf("firewall-vpp: remove deny ACL on interface %d: %w", swIfIndex, err)
	}
	if len(denyIndexes) == 0 {
		return nil
	}
	current, err := ops.aclInterfaceListDump(swIfIndex)
	if err != nil {
		return fmt.Errorf("firewall-vpp: dump ACL list for interface %d: %w", swIfIndex, err)
	}
	stripped, changed := stripACLIndexes(current, denyIndexes)
	if changed {
		if err := ops.aclInterfaceSetACLList(swIfIndex, stripped.nInput, stripped.acls); err != nil {
			return fmt.Errorf("firewall-vpp: detach deny ACL from interface %d: %w", swIfIndex, err)
		}
	}
	return deleteUnusedDenyACLsLocked(ops, denyIndexes, sortedIndexes)
}

func sweepDenyACLsWithOps(ops denyACLOps, keepWaiting map[uint32]bool) error {
	aclMu.Lock()
	defer aclMu.Unlock()

	denyIndexes, sortedIndexes, err := findDenyACLsLocked(ops)
	if err != nil {
		if isAbsentACLPluginError(err) {
			return nil
		}
		return fmt.Errorf("firewall-vpp: sweep deny ACLs: %w", err)
	}
	if len(denyIndexes) == 0 {
		return nil
	}
	allLists, err := ops.aclInterfaceListDumpAll()
	if err != nil {
		return fmt.Errorf("firewall-vpp: sweep deny ACLs: %w", err)
	}
	stillBound := make(map[uint32]bool)
	for _, swIf := range slices.Sorted(maps.Keys(allLists)) {
		list := allLists[swIf]
		if keepWaiting[uint32(swIf)] {
			for _, idx := range list.acls {
				if denyIndexes[idx] {
					stillBound[idx] = true
				}
			}
			continue
		}
		stripped, changed := stripACLIndexes(list, denyIndexes)
		if !changed {
			continue
		}
		if err := ops.aclInterfaceSetACLList(swIf, stripped.nInput, stripped.acls); err != nil {
			return fmt.Errorf("firewall-vpp: sweep deny ACL from interface %d: %w", swIf, err)
		}
	}
	for _, denyIdx := range sortedIndexes {
		if stillBound[denyIdx] {
			continue
		}
		if err := ops.aclDel(denyIdx); err != nil {
			return fmt.Errorf("firewall-vpp: delete unused deny ACL index %d: %w", denyIdx, err)
		}
	}
	return nil
}

func ensureDenyACLLocked(ops denyACLOps) (uint32, error) {
	_, sortedIndexes, err := findDenyACLsLocked(ops)
	if err != nil {
		return 0, err
	}
	if len(sortedIndexes) > 0 {
		return sortedIndexes[0], nil
	}
	rules := denyAllACLRules()
	req := &govppacl.ACLAddReplace{
		ACLIndex: ^uint32(0),
		Tag:      denyACLTag,
		Count:    uint32(len(rules)),
		R:        rules,
	}
	return ops.aclAddReplace(req)
}

func findDenyACLsLocked(ops interface {
	aclDump() ([]aclDumpEntry, error)
}) (map[uint32]bool, []uint32, error) {
	entries, err := ops.aclDump()
	if err != nil {
		return nil, nil, err
	}
	var indexes map[uint32]bool
	var sorted []uint32
	for _, entry := range entries {
		if trimCString(entry.Tag) != denyACLTag {
			continue
		}
		if indexes == nil {
			indexes = make(map[uint32]bool)
		}
		if indexes[entry.Index] {
			continue
		}
		indexes[entry.Index] = true
		sorted = append(sorted, entry.Index)
	}
	slices.Sort(sorted)
	return indexes, sorted, nil
}

func discoverDenyACLsLocked(ops interface {
	aclDump() ([]aclDumpEntry, error)
}) (map[uint32]bool, error) {
	indexes, _, err := findDenyACLsLocked(ops)
	return indexes, err
}

func deleteUnusedDenyACLsLocked(ops denyACLOps, denyIndexes map[uint32]bool, sortedIndexes []uint32) error {
	allLists, err := ops.aclInterfaceListDumpAll()
	if err != nil {
		return fmt.Errorf("firewall-vpp: dump ACL bindings after deny ACL removal: %w", err)
	}
	stillBound := make(map[uint32]bool)
	for _, list := range allLists {
		for _, idx := range list.acls {
			if denyIndexes[idx] {
				stillBound[idx] = true
			}
		}
	}
	for _, denyIdx := range sortedIndexes {
		if stillBound[denyIdx] {
			continue
		}
		if err := ops.aclDel(denyIdx); err != nil {
			return fmt.Errorf("firewall-vpp: delete unused deny ACL index %d: %w", denyIdx, err)
		}
	}
	return nil
}

func denyACLAtFront(list ifaceACLList, denyIndex uint32) bool {
	if list.nInput == 0 {
		return false
	}
	if len(list.acls) == 0 {
		return false
	}
	if list.acls[0] != denyIndex {
		return false
	}
	return !slices.Contains(list.acls[1:], denyIndex)
}

func stripACLIndexes(list ifaceACLList, remove map[uint32]bool) (ifaceACLList, bool) {
	nInput := min(int(list.nInput), len(list.acls))
	var outIn, outOut []uint32
	changed := false
	for i, idx := range list.acls {
		if remove[idx] {
			changed = true
			continue
		}
		if i < nInput {
			outIn = append(outIn, idx)
		} else {
			outOut = append(outOut, idx)
		}
	}
	if !changed {
		return list, false
	}
	return ifaceACLList{
		nInput: uint8(len(outIn)),
		acls:   slices.Concat(outIn, outOut),
	}, true
}

func isAbsentACLPluginError(err error) bool {
	_, unknown := errors.AsType[*adapter.UnknownMsgError](err)
	return unknown
}
