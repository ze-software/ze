// Design: docs/functional-tests.md -- pure VPP stub JSONL log parsers and ordering assertions for firewall link-hold tests
// Related: vpp_fixture_firewall_wait.go -- shared daemon/stub rig and interface event observer
// Related: vpp_fixture_firewall_wait_drivers.go -- lifecycle fixture drivers using these assertions
// Related: vpp_fixture_firewall_wait_fault_drivers.go -- fault and external-VPP drivers using these assertions
// Related: vpp_fixture_firewall_wait_test.go -- unit tests for these assertions

package fixture

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// vppEntryUint32 extracts a non-negative uint32 JSON number field from entry.
func vppEntryUint32(entry plugin16VPPEntry, key string) (uint32, bool) {
	raw, exists := entry.Fields[key]
	if !exists {
		return 0, false
	}
	number, ok := raw.(float64)
	if !ok {
		return 0, false
	}
	if number < 0 {
		return 0, false
	}
	return uint32(number), true
}

// vppEntryACLs extracts the ACL index slice from an acl_interface_set_acl_list
// entry. It returns (nil, false) when the entry carries no valid acls array.
func vppEntryACLs(entry plugin16VPPEntry) ([]uint32, bool) {
	raw, exists := entry.Fields[vppFieldACLs]
	if !exists {
		return nil, false
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]uint32, 0, len(items))
	for _, item := range items {
		number, ok := item.(float64)
		if !ok {
			continue
		}
		if number < 0 {
			continue
		}
		out = append(out, uint32(number))
	}
	return out, true
}

func vppEntryFaulted(entry plugin16VPPEntry) bool {
	if entry.Fields[vppFieldWithheld] == true {
		return true
	}
	return entry.Fields[vppFieldRefused] == true
}

// vppEntryIsAdminUp reports whether entry is a non-faulted
// sw_interface_set_flags request setting IF_STATUS_API_FLAG_ADMIN_UP.
func vppEntryIsAdminUp(entry plugin16VPPEntry) bool {
	if entry.Message != vppMsgSetFlags {
		return false
	}
	if vppEntryFaulted(entry) {
		return false
	}
	flags, ok := vppEntryUint32(entry, vppFieldFlags)
	if !ok {
		return false
	}
	return flags&vppFlagAdminUp != 0
}

// vppEntryIsAdminDown reports whether entry is a non-faulted
// sw_interface_set_flags request clearing IF_STATUS_API_FLAG_ADMIN_UP.
func vppEntryIsAdminDown(entry plugin16VPPEntry) bool {
	if entry.Message != vppMsgSetFlags {
		return false
	}
	if vppEntryFaulted(entry) {
		return false
	}
	flags, ok := vppEntryUint32(entry, vppFieldFlags)
	if !ok {
		return false
	}
	return flags&vppFlagAdminUp == 0
}

// vppEntryIsNonEmptyACLBind reports whether entry binds at least one ACL to an
// interface.
func vppEntryIsNonEmptyACLBind(entry plugin16VPPEntry) bool {
	if entry.Message != vppMsgACLSetList {
		return false
	}
	if vppEntryFaulted(entry) {
		return false
	}
	acls, ok := vppEntryACLs(entry)
	if !ok {
		return false
	}
	return len(acls) > 0
}

// vppEntryIsEmptyACLBind reports whether entry detaches all ACLs from an
// interface.
func vppEntryIsEmptyACLBind(entry plugin16VPPEntry) bool {
	if entry.Message != vppMsgACLSetList {
		return false
	}
	if vppEntryFaulted(entry) {
		return false
	}
	acls, ok := vppEntryACLs(entry)
	if !ok {
		return false
	}
	return len(acls) == 0
}

// vppEntryCreatedIndex extracts the allocated sw_if_index from an interface
// creation log entry (loopback, VLAN sub-interface, or IPIP tunnel).
func vppEntryCreatedIndex(entry plugin16VPPEntry) (uint32, bool) {
	switch entry.Message {
	case vppMsgCreateLoopback, vppMsgCreateVLANSubif, vppMsgIPIPAddTunnel:
	default:
		return 0, false
	}
	if vppEntryFaulted(entry) {
		return 0, false
	}
	idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
	if !ok {
		return 0, false
	}
	if idx == ^uint32(0) {
		return 0, false
	}
	return idx, true
}

// vppFWCreatedIndexes lists every unique sw_if_index created in entries
// in creation order.
func vppFWCreatedIndexes(entries []plugin16VPPEntry) []uint32 {
	var indexes []uint32
	for _, entry := range entries {
		idx, ok := vppEntryCreatedIndex(entry)
		if !ok {
			continue
		}
		if !slices.Contains(indexes, idx) {
			indexes = append(indexes, idx)
		}
	}
	return indexes
}

// vppFWLastCreatedIndex finds the last created sw_if_index for msg in
// entries[start:].
func vppFWLastCreatedIndex(entries []plugin16VPPEntry, msg string, start int) (uint32, bool) {
	if start >= len(entries) {
		return 0, false
	}
	var found uint32
	hasFound := false
	for _, entry := range entries[start:] {
		if entry.Message != msg {
			continue
		}
		idx, ok := vppEntryCreatedIndex(entry)
		if !ok {
			continue
		}
		found = idx
		hasFound = true
	}
	return found, hasFound
}

// vppFWAllBoundAndUp reports whether every sw_if_index in required received
// both a non-empty ACL binding and an admin-up flag update in entries.
func vppFWAllBoundAndUp(entries []plugin16VPPEntry, required ...uint32) bool {
	if len(required) == 0 {
		return false
	}
	bound := make(map[uint32]bool, len(required))
	up := make(map[uint32]bool, len(required))
	for _, entry := range entries {
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if vppEntryIsNonEmptyACLBind(entry) {
			bound[idx] = true
		}
		if vppEntryIsAdminUp(entry) {
			up[idx] = true
		}
	}
	for _, idx := range required {
		if !bound[idx] {
			return false
		}
		if !up[idx] {
			return false
		}
	}
	return true
}

// vppFWAllAdminUp reports whether every sw_if_index in required received
// sw_interface_set_flags admin-up in entries.
func vppFWAllAdminUp(entries []plugin16VPPEntry, required ...uint32) bool {
	if len(required) == 0 {
		return false
	}
	up := make(map[uint32]bool, len(required))
	for _, entry := range entries {
		if !vppEntryIsAdminUp(entry) {
			continue
		}
		if idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex); ok {
			up[idx] = true
		}
	}
	for _, idx := range required {
		if !up[idx] {
			return false
		}
	}
	return true
}

// vppFWAssertACLBeforeAdminUp verifies that for every sw_interface_set_flags
// admin-up in entries, a non-empty acl_interface_set_acl_list for that same
// sw_if_index appeared earlier (and after the latest creation or detach of that
// index). Every index in required (or every created index when required is
// empty) MUST have been both bound and raised.
func vppFWAssertACLBeforeAdminUp(entries []plugin16VPPEntry, required ...uint32) error {
	hasACL := make(map[uint32]bool)
	everBound := make(map[uint32]bool)
	everUp := make(map[uint32]bool)
	var created []uint32

	for i, entry := range entries {
		if idx, ok := vppEntryCreatedIndex(entry); ok {
			hasACL[idx] = false
			if !slices.Contains(created, idx) {
				created = append(created, idx)
			}
			continue
		}
		switch entry.Message {
		case vppMsgDeleteLoopback, vppMsgDeleteSubif, vppMsgIPIPDelTunnel:
			if idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex); ok {
				hasACL[idx] = false
			}
			continue
		}
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if vppEntryIsNonEmptyACLBind(entry) {
			hasACL[idx] = true
			everBound[idx] = true
			continue
		}
		if vppEntryIsEmptyACLBind(entry) {
			hasACL[idx] = false
			continue
		}
		if vppEntryIsAdminUp(entry) {
			if !hasACL[idx] {
				return fmt.Errorf("entry %d: sw_interface_set_flags admin-up on sw_if_index %d before non-empty acl_interface_set_acl_list", i, idx)
			}
			everUp[idx] = true
		}
	}

	targets := required
	if len(targets) == 0 {
		targets = created
	}
	if len(targets) == 0 {
		return errors.New("no created interfaces found in VPP stub log")
	}
	for _, idx := range targets {
		if !everBound[idx] {
			return fmt.Errorf("sw_if_index %d never received a non-empty acl_interface_set_acl_list", idx)
		}
		if !everUp[idx] {
			return fmt.Errorf("sw_if_index %d never received sw_interface_set_flags admin-up", idx)
		}
	}
	return nil
}

// vppFWAssertParentUpBeforeVLAN verifies that every VLAN sub-interface created
// in entries went admin-up strictly after its parent interface went admin-up.
func vppFWAssertParentUpBeforeVLAN(entries []plugin16VPPEntry) error {
	parentOf := make(map[uint32]uint32)
	firstUp := make(map[uint32]int)

	for i, entry := range entries {
		if entry.Message == vppMsgCreateVLANSubif {
			child, okChild := vppEntryCreatedIndex(entry)
			parent, okParent := vppEntryUint32(entry, vppFieldParentSwIfIndex)
			if okChild && okParent {
				parentOf[child] = parent
			}
			continue
		}
		if !vppEntryIsAdminUp(entry) {
			continue
		}
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if _, seen := firstUp[idx]; !seen {
			firstUp[idx] = i
		}
	}
	if len(parentOf) == 0 {
		return errors.New("no VLAN sub-interface creation found in VPP stub log")
	}
	for child, parent := range parentOf {
		childPos, childUp := firstUp[child]
		if !childUp {
			return fmt.Errorf("VLAN sw_if_index %d never went admin-up", child)
		}
		parentPos, parentUp := firstUp[parent]
		if !parentUp {
			return fmt.Errorf("parent sw_if_index %d of VLAN %d never went admin-up", parent, child)
		}
		if parentPos >= childPos {
			return fmt.Errorf("VLAN sw_if_index %d went admin-up at entry %d before parent %d at entry %d", child, childPos, parent, parentPos)
		}
	}
	return nil
}

// vppFWAssertNoAdminUpAfter fails if any index in indexes (or any interface
// when indexes is empty) received sw_interface_set_flags admin-up in
// entries[start:].
func vppFWAssertNoAdminUpAfter(entries []plugin16VPPEntry, start int, indexes ...uint32) error {
	if start >= len(entries) {
		return nil
	}
	for i, entry := range entries[start:] {
		if !vppEntryIsAdminUp(entry) {
			continue
		}
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if len(indexes) == 0 {
			return fmt.Errorf("entry %d: unexpected sw_interface_set_flags admin-up on sw_if_index %d", start+i, idx)
		}
		if slices.Contains(indexes, idx) {
			return fmt.Errorf("entry %d: unexpected sw_interface_set_flags admin-up on sw_if_index %d", start+i, idx)
		}
	}
	return nil
}

// vppFWAssertNoAdminDownAfter fails if any index in indexes received
// sw_interface_set_flags admin-down in entries[start:].
func vppFWAssertNoAdminDownAfter(entries []plugin16VPPEntry, start int, indexes ...uint32) error {
	if start >= len(entries) {
		return nil
	}
	for i, entry := range entries[start:] {
		if !vppEntryIsAdminDown(entry) {
			continue
		}
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if slices.Contains(indexes, idx) {
			return fmt.Errorf("entry %d: unexpected sw_interface_set_flags admin-down on sw_if_index %d", start+i, idx)
		}
	}
	return nil
}

// vppFWAssertNoACLBind proves that with no VPP firewall configured, every
// created interface went admin-up and zero ACL mutations were sent to VPP.
func vppFWAssertNoACLBind(entries []plugin16VPPEntry) error {
	created := vppFWCreatedIndexes(entries)
	if len(created) == 0 {
		return errors.New("no created interfaces found in VPP stub log")
	}
	for i, entry := range entries {
		switch entry.Message {
		case vppMsgACLAddReplace, vppMsgACLSetList, vppMsgACLDel:
			return fmt.Errorf("entry %d: unexpected firewall ACL message %s without VPP firewall", i, entry.Message)
		}
	}
	if !vppFWAllAdminUp(entries, created...) {
		return fmt.Errorf("created interfaces %s did not all go admin-up", vppFWFormatIndexes(created))
	}
	return nil
}

// vppFWAssertDenyACLRemovedBeforeUp proves that in entries[start:], tunnelIdx
// had its deny ACL detached (empty acl_interface_set_acl_list) before
// sw_interface_set_flags admin-up, and that acl_del removed the deny ACL.
func vppFWAssertDenyACLRemovedBeforeUp(entries []plugin16VPPEntry, start int, tunnelIdx uint32) error {
	if start >= len(entries) {
		return errors.New("no stub log entries recorded after firewall removal")
	}
	detachPos := -1
	upPos := -1
	deletedACL := false
	for i, entry := range entries[start:] {
		if entry.Message == vppMsgACLDel {
			if !vppEntryFaulted(entry) {
				deletedACL = true
			}
			continue
		}
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if idx != tunnelIdx {
			continue
		}
		if vppEntryIsEmptyACLBind(entry) && detachPos < 0 {
			detachPos = i
		}
		if vppEntryIsAdminUp(entry) && upPos < 0 {
			upPos = i
		}
	}
	if upPos < 0 {
		return fmt.Errorf("tunnel sw_if_index %d never went admin-up after firewall removal", tunnelIdx)
	}
	if detachPos < 0 {
		return fmt.Errorf("tunnel sw_if_index %d never detached its deny ACL before admin-up", tunnelIdx)
	}
	if detachPos >= upPos {
		return fmt.Errorf("tunnel sw_if_index %d went admin-up at +%d before deny ACL detach at +%d", tunnelIdx, upPos, detachPos)
	}
	if !deletedACL {
		return errors.New("no acl_del removed the waiting-tunnel deny ACL after firewall removal")
	}
	return nil
}

// vppFWAssertNewACLBoundBeforeUp verifies that a new acl_add_replace with more
// rules than oldRuleCount was written, bound to targetIdx, and followed by
// sw_interface_set_flags admin-up on targetIdx.
func vppFWAssertNewACLBoundBeforeUp(entries []plugin16VPPEntry, targetIdx, oldRuleCount uint32) error {
	if err := vppFWAssertACLBeforeAdminUp(entries, targetIdx); err != nil {
		return err
	}
	newACLPos := -1
	var newACLIndex uint32
	for i, entry := range entries {
		if entry.Message != vppMsgACLAddReplace {
			continue
		}
		if vppEntryFaulted(entry) {
			continue
		}
		ruleCount, okCount := vppEntryUint32(entry, vppFieldRuleCount)
		aclIdx, okIdx := vppEntryUint32(entry, vppFieldACLIndex)
		if okCount && okIdx && ruleCount > oldRuleCount {
			newACLPos = i
			newACLIndex = aclIdx
			break
		}
	}
	if newACLPos < 0 {
		return fmt.Errorf("no acl_add_replace with rule_count > %d found in commit log", oldRuleCount)
	}
	bindPos := -1
	upPos := -1
	for i, entry := range entries {
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if idx != targetIdx {
			continue
		}
		if i > newACLPos && vppEntryIsNonEmptyACLBind(entry) && bindPos < 0 {
			acls, okACLs := vppEntryACLs(entry)
			if okACLs && slices.Contains(acls, newACLIndex) {
				bindPos = i
			}
		}
		if vppEntryIsAdminUp(entry) && upPos < 0 {
			upPos = i
		}
	}
	if bindPos < 0 {
		return fmt.Errorf("new ACL index %d was never bound to sw_if_index %d", newACLIndex, targetIdx)
	}
	if upPos < 0 {
		return fmt.Errorf("sw_if_index %d never went admin-up", targetIdx)
	}
	if bindPos >= upPos {
		return fmt.Errorf("sw_if_index %d went admin-up at +%d before new ACL %d bind at +%d", targetIdx, upPos, newACLIndex, bindPos)
	}
	return nil
}

// vppFWHasFlushThenRebind reports whether entries contain an empty ACL detach
// (or acl_del) followed by a non-empty acl_interface_set_acl_list on targetIdx.
func vppFWHasFlushThenRebind(entries []plugin16VPPEntry, targetIdx uint32) bool {
	flushed := false
	for _, entry := range entries {
		if entry.Message == vppMsgACLDel && !vppEntryFaulted(entry) {
			flushed = true
			continue
		}
		idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
		if !ok {
			continue
		}
		if idx != targetIdx {
			continue
		}
		if vppEntryIsEmptyACLBind(entry) {
			flushed = true
			continue
		}
		if flushed && vppEntryIsNonEmptyACLBind(entry) {
			return true
		}
	}
	return false
}

func vppFWCountACLAddReplace(entries []plugin16VPPEntry, start int) int {
	if start >= len(entries) {
		return 0
	}
	count := 0
	for _, entry := range entries[start:] {
		if entry.Message == vppMsgACLAddReplace {
			count++
		}
	}
	return count
}

func vppFWMaxACLRuleCount(entries []plugin16VPPEntry, start int) uint32 {
	if start >= len(entries) {
		return 0
	}
	var best uint32
	for _, entry := range entries[start:] {
		if entry.Message != vppMsgACLAddReplace {
			continue
		}
		if vppEntryFaulted(entry) {
			continue
		}
		if n, ok := vppEntryUint32(entry, vppFieldRuleCount); ok {
			best = max(best, n)
		}
	}
	return best
}

// vppFWFormatIndexes formats a slice of VPP interface indexes for diagnostics.
func vppFWFormatIndexes(indexes []uint32) string {
	var tb textbuf.Buffer
	tb.Byte('[')
	for i, idx := range indexes {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Uint(uint64(idx))
	}
	tb.Byte(']')
	return tb.String()
}
