// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the steps of an apply and of its undo
// Design: docs/architecture/config/transaction-protocol.md -- what a failed apply owes the transaction
// Related: backend_linux.go -- reconcileWithOps, which orders these steps
// Related: classify_linux.go -- the same steps for the rate limits
// Related: answer_linux.go -- what VPP can have done with a failed request

//go:build linux

package firewallvpp

import (
	"fmt"
	"maps"
	"slices"

	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// plannedACL is the ACL of one filter chain (or one per-instance slice of a
// network-instance-scoped chain). The index in request is unset.
type plannedACL struct {
	request  govppacl.ACLAddReplace
	input    bool
	instance string
}

type plannedInterfaceBind struct {
	name          string
	swIfIndex     interface_types.InterfaceIndex
	nInput        uint8
	list          []uint32
	prevNonDenyIn []uint32
	prevNonDenyOt []uint32
}

// planACLs translates every filter chain, expanding network-instance-scoped
// chains into per-instance ACLs, so that a chain it refuses leaves VPP as it was.
func planACLs(desired []firewall.Table) ([]plannedACL, error) {
	var acls []plannedACL
	for i := range desired {
		tbl := &desired[i]
		for j := range tbl.Chains {
			ch := &tbl.Chains[j]
			targets, err := expandChainACLTargets(tbl, ch)
			if err != nil {
				return nil, fmt.Errorf("table %q: %w", tbl.Name, err)
			}
			for k := range targets {
				target := &targets[k]
				rules, err := tableACLRules(tbl.Family, target.chain)
				if err != nil {
					return nil, fmt.Errorf("table %q: %w", tbl.Name, err)
				}
				acls = append(acls, plannedACL{
					input:    target.input,
					instance: target.instance,
					request: govppacl.ACLAddReplace{
						Tag:   target.tag,
						Count: uint32(len(rules)),
						R:     rules,
					},
				})
			}
		}
	}
	return acls, nil
}

// programACLs writes every planned ACL. One that VPP already holds is replaced in
// place, which its interfaces see at once.
func (b *backend) programACLs(
	ops vppOps,
	acls []plannedACL,
	held map[uint32]aclDumpEntry,
	newACLIndexes map[string]uint32,
	undo *[]func() error,
) error {
	for i := range acls {
		request := acls[i].request
		tag := request.Tag
		previous, isUpdate := b.aclIndexes[tag]
		if !isUpdate {
			request.ACLIndex = ^uint32(0)
			index, err := ops.aclAddReplace(&request)
			if err != nil {
				return fmt.Errorf("ACL %q: %w", tag, err)
			}
			newACLIndexes[tag] = index
			b.aclIndexes[tag] = index
			*undo = append(*undo, func() error {
				if err := ops.aclDel(index); err != nil {
					return fmt.Errorf("ACL %q index %d: %w", tag, index, err)
				}
				delete(b.aclIndexes, tag)
				return nil
			})
			continue
		}

		request.ACLIndex = previous
		_, err := ops.aclAddReplace(&request)
		if err == nil || mayHaveTakenEffect(err) {
			before := held[previous]
			*undo = append(*undo, func() error {
				_, err := ops.aclAddReplace(&govppacl.ACLAddReplace{
					ACLIndex: before.Index, Tag: before.Tag, Count: uint32(len(before.Rules)), R: before.Rules,
				})
				if err != nil {
					return fmt.Errorf("ACL %q index %d: %w", tag, before.Index, err)
				}
				return nil
			})
		}
		if err != nil {
			return fmt.Errorf("ACL %q: %w", tag, err)
		}
		newACLIndexes[tag] = previous
	}
	return nil
}

// undoApply puts back what VPP held before a failed apply, and answers the error
// the apply returns. The last step goes first: the NAT state and ACLs come back
// before the limits that the new ACLs rely on go away. It stops at a step that
// fails, so what is left in VPP keeps ownership records and limits ahead of what
// relies on them.
//
// When any undo step fails, the previous config may not be back. The error then
// wraps sdk.ErrRunningConfigLost, and the caller MUST apply the previous config
// again.
//
// Called with b.mu held.
func (b *backend) undoApply(cause error, undo []func() error) error {
	if mayHaveTakenEffect(cause) {
		// VPP can hold an object whose index this process never learned.
		b.limits = nil
	}
	complete := true
	cause = fmt.Errorf("firewall-vpp: %w", cause)
	for _, step := range slices.Backward(undo) {
		if err := step(); err != nil {
			cause = fmt.Errorf("%w; rollback: %w", cause, err)
			b.limits = nil
			complete = false
			break
		}
	}
	if complete {
		return cause
	}
	return sdk.RunningConfigLost(cause,
		"backend vpp could not apply the firewall, and could not confirm that VPP holds the one that ran before",
		"correct what the error above names")
}

// removeReplaced takes out the ACLs, limits, and NAT objects that the new
// config does not use. It MUST run only after every interface has the new ACLs
// and every new NAT object is in place.
func removeReplaced(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	heldACLs map[uint32]aclDumpEntry,
	newACLIndexes map[string]uint32,
	previous, next *limitState,
	natState *natReconcileState,
) error {
	wanted := make(map[uint32]bool, len(newACLIndexes))
	for _, index := range newACLIndexes {
		wanted[index] = true
	}
	for index := range heldACLs {
		if wanted[index] {
			continue
		}
		if err := ops.aclDel(index); err != nil {
			return fmt.Errorf("delete detached ACL index %d: %w", index, err)
		}
	}
	if err := removeLimits(ops, nameIndex, previous, next); err != nil {
		return fmt.Errorf("remove the previous limits: %w", err)
	}
	if err := removeDepartedNAT(ops, natState); err != nil {
		return fmt.Errorf("remove the departed NAT state: %w", err)
	}
	return nil
}

// bindACLs writes the new ACL list of every interface under aclMu: any
// waiting-tunnel deny-all ACL (ze-hold/deny) stays at the front of the input
// vector, followed by other programs' input ACLs, then Ze's input ACLs, then
// other programs' output ACLs, then Ze's output ACLs.
//
// Holding aclMu across the live read, merge, and write prevents a concurrent
// bindWaitingTunnelDenyACL from being overwritten by a stale list, and vice
// versa. aclMu is released before bindACLs returns and is never held across
// LinkHold or iface/vpp calls.
//
// VPP's ACLInterfaceSetACLList replaces the entire ACL vector in one call:
// the first nInput entries are input ACLs, the rest are output. Base chains
// bind to ALL known interfaces in the direction determined by the chain's
// hook point.
func bindACLs(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	ifaceInsts map[interface_types.InterfaceIndex]string,
	held map[uint32]aclDumpEntry,
	acls []plannedACL,
	aclIndexes map[string]uint32,
	undo *[]func() error,
) ([]uint32, error) {
	owned := make(map[uint32]bool, len(held)+len(aclIndexes))
	for index := range held {
		owned[index] = true
	}
	for _, index := range aclIndexes {
		owned[index] = true
	}

	aclMu.Lock()
	defer aclMu.Unlock()

	denyACLs, err := discoverDenyACLsLocked(ops)
	if err != nil {
		return nil, fmt.Errorf("discover waiting-tunnel deny ACLs: %w", err)
	}

	planned := make([]plannedInterfaceBind, 0, len(nameIndex))
	for _, name := range slices.Sorted(maps.Keys(nameIndex)) {
		swIfIndex := nameIndex[name]
		ifaceInst := ifaceInsts[swIfIndex]
		var zeInput, zeOutput []uint32
		for i := range acls {
			if !aclAppliesToInstance(acls[i].instance, ifaceInst) {
				continue
			}
			index := aclIndexes[acls[i].request.Tag]
			if acls[i].input {
				zeInput = append(zeInput, index)
			} else {
				zeOutput = append(zeOutput, index)
			}
		}
		current, err := ops.aclInterfaceListDump(swIfIndex)
		if err != nil {
			return nil, fmt.Errorf("dump ACL list for interface %q: %w", name, err)
		}
		denyInput, foreignInput, foreignOutput := splitInterfaceACLs(current, owned, denyACLs)
		input := slices.Concat(denyInput, foreignInput, zeInput)
		output := slices.Concat(foreignOutput, zeOutput)
		if err := refuseTooManyACLs(name, len(input), len(output)); err != nil {
			return nil, err
		}
		prevIn, prevOut := splitWithoutDenyACLs(current, denyACLs)
		planned = append(planned, plannedInterfaceBind{
			name:          name,
			swIfIndex:     swIfIndex,
			nInput:        uint8(len(input)),
			list:          slices.Concat(input, output),
			prevNonDenyIn: prevIn,
			prevNonDenyOt: prevOut,
		})
	}

	boundIndexes := make([]uint32, 0, len(planned))
	for i := range planned {
		item := planned[i]
		// Recorded first: VPP writes the two directions one after the other, so a
		// failed write can have changed one.
		*undo = append(*undo, func() error {
			return restoreInterfaceACLListLocked(ops, item.swIfIndex, item.name, item.prevNonDenyIn, item.prevNonDenyOt)
		})
		if err := ops.aclInterfaceSetACLList(item.swIfIndex, item.nInput, item.list); err != nil {
			return nil, fmt.Errorf("bind ACLs to interface %q: %w", item.name, err)
		}
		boundIndexes = append(boundIndexes, uint32(item.swIfIndex))
	}
	slices.Sort(boundIndexes)
	return boundIndexes, nil
}

func restoreInterfaceACLListLocked(
	ops vppOps,
	swIfIndex interface_types.InterfaceIndex,
	name string,
	prevInput, prevOutput []uint32,
) error {
	aclMu.Lock()
	defer aclMu.Unlock()

	denyACLs, err := discoverDenyACLsLocked(ops)
	if err != nil {
		return fmt.Errorf("bind the previous ACLs to interface %q: %w", name, err)
	}
	live, err := ops.aclInterfaceListDump(swIfIndex)
	if err != nil {
		return fmt.Errorf("bind the previous ACLs to interface %q: %w", name, err)
	}
	liveDeny, _, _ := splitInterfaceACLs(live, nil, denyACLs)
	input := slices.Concat(liveDeny, prevInput)
	if err := refuseTooManyACLs(name, len(input), len(prevOutput)); err != nil {
		return fmt.Errorf("bind the previous ACLs to interface %q: %w", name, err)
	}
	list := slices.Concat(input, prevOutput)
	if err := ops.aclInterfaceSetACLList(swIfIndex, uint8(len(input)), list); err != nil {
		return fmt.Errorf("bind the previous ACLs to interface %q: %w", name, err)
	}
	return nil
}

func splitInterfaceACLs(
	existing ifaceACLList,
	zeACLs, denyACLs map[uint32]bool,
) (denyInput, foreignInput, foreignOutput []uint32) {
	nInput := min(int(existing.nInput), len(existing.acls))
	var seenDeny map[uint32]bool
	for i, idx := range existing.acls {
		if denyACLs[idx] {
			if seenDeny == nil {
				seenDeny = make(map[uint32]bool)
			}
			if !seenDeny[idx] {
				seenDeny[idx] = true
				denyInput = append(denyInput, idx)
			}
			continue
		}
		if zeACLs[idx] {
			continue
		}
		if i < nInput {
			foreignInput = append(foreignInput, idx)
		} else {
			foreignOutput = append(foreignOutput, idx)
		}
	}
	return denyInput, foreignInput, foreignOutput
}

func splitWithoutDenyACLs(existing ifaceACLList, denyACLs map[uint32]bool) (input, output []uint32) {
	nInput := min(int(existing.nInput), len(existing.acls))
	for i, idx := range existing.acls {
		if denyACLs[idx] {
			continue
		}
		if i < nInput {
			input = append(input, idx)
		} else {
			output = append(output, idx)
		}
	}
	return input, output
}

func aclAppliesToInstance(aclInst, ifaceInst string) bool {
	return aclInst == "" || aclInst == ifaceInst
}
