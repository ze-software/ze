// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the steps of an apply and of its undo
// Design: docs/architecture/config/transaction-protocol.md -- what a failed apply owes the transaction
// Related: backend_linux.go -- reconcileWithOps, which orders these steps
// Related: classify_linux.go -- the same steps for the rate limits
// Related: answer_linux.go -- what VPP can have done with a failed request

//go:build linux

package firewallvpp

import (
	"fmt"
	"slices"

	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// plannedACL is the ACL of one filter chain. The index in request is unset.
type plannedACL struct {
	request govppacl.ACLAddReplace
	input   bool
}

// planACLs translates every filter chain, so that a chain it refuses leaves VPP
// as it was.
func planACLs(desired []firewall.Table) ([]plannedACL, error) {
	var acls []plannedACL
	for i := range desired {
		tbl := &desired[i]
		for j := range tbl.Chains {
			ch := &tbl.Chains[j]
			if !ch.IsBase {
				continue
			}
			if ch.Type == firewall.ChainNAT {
				continue
			}
			rules, err := tableACLRules(tbl.Family, ch)
			if err != nil {
				return nil, fmt.Errorf("table %q: %w", tbl.Name, err)
			}
			acls = append(acls, plannedACL{
				input: hookIsInput(ch.Hook),
				request: govppacl.ACLAddReplace{
					Tag:   aclTag(tbl.Name, ch.Name),
					Count: uint32(len(rules)),
					R:     rules,
				},
			})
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
