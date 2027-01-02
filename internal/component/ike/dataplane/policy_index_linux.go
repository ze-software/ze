// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "Whose a policy of the kernel is"
// Related: xfrm_linux.go -- InstallPolicy and RemovePolicyParams, which mark each policy they write
// Related: kernel_rules_linux.go -- finds the policies of Ze's IPsec by their mark

//go:build linux

package dataplane

import (
	"errors"
	"fmt"

	"github.com/vishvananda/netlink"
)

// The range that Ze's IPsec takes the indexes of its kernel policies from. The kernel holds no
// name for a policy and lets its writer choose the index, so the index is the only mark of Ze
// on it. Left alone, the kernel counts up from 8 by 8, and reaches the range after 125 million
// policies.
//
// The two ends MUST stay the same in later releases: a policy outlives the Ze that wrote it,
// and the next one can be another release.
const (
	// PolicyIndexFirst and PolicyIndexLast are the two ends of the range, both inside.
	PolicyIndexFirst uint32 = 1_000_000_000
	PolicyIndexLast  uint32 = 1_999_999_999
)

const (
	// policyIndexStep is the distance of two indexes of one direction: the kernel reads the
	// direction from the low three bits.
	policyIndexStep uint32 = 8
	// policyListTries bounds the repeats of a list that the kernel changed meanwhile.
	policyListTries = 5
)

// PolicyIndexIsZes reports whether a kernel policy with this index is one of Ze's IPsec.
func PolicyIndexIsZes(index uint32) bool {
	return index >= PolicyIndexFirst && index <= PolicyIndexLast
}

// policyIndexes gives each policy that Ze writes an index that no other one has. It asks the
// kernel once, at the first policy, and starts above the highest index there. At the end of the
// range it asks again and starts from the front, past each index in use.
//
// NOT safe for concurrent use. The lock of the backend guards it.
type policyIndexes struct {
	// next has the low three bits clear. Zero says that the kernel was not asked yet.
	next  uint32
	taken map[uint32]struct{}
}

// take answers an index for a new policy of direction dir.
func (x *policyIndexes) take(dir netlink.Dir) (uint32, error) {
	if x.next == 0 {
		if err := x.ask(false); err != nil {
			return 0, err
		}
	}
	for range (PolicyIndexLast - PolicyIndexFirst) / policyIndexStep {
		if x.next > PolicyIndexLast-policyIndexStep+1 {
			if err := x.ask(true); err != nil {
				return 0, err
			}
		}
		at := x.next
		x.next += policyIndexStep
		if _, used := x.taken[at]; used {
			continue
		}
		return at | uint32(dir), nil
	}
	return 0, errors.New("every index for a policy of Ze's IPsec is in use")
}

// ask lists the kernel. It sets next above the highest index of the range, or to the front of
// the range when fromFront says so or nothing is above.
func (x *policyIndexes) ask(fromFront bool) error {
	policies, err := listKernelPolicies()
	if err != nil {
		return fmt.Errorf("read the indexes that the kernel's policies have: %w", err)
	}
	x.taken = make(map[uint32]struct{})
	highest := uint32(0)
	for i := range policies {
		index := uint32(policies[i].Index)
		if !PolicyIndexIsZes(index) {
			continue
		}
		index &^= policyIndexStep - 1
		x.taken[index] = struct{}{}
		highest = max(highest, index)
	}
	x.next = PolicyIndexFirst
	if fromFront {
		return nil
	}
	if highest == 0 {
		return nil
	}
	if above := highest + policyIndexStep; above < PolicyIndexLast {
		x.next = above
	}
	return nil
}

// listKernelPolicies answers every policy of the network namespace. The kernel can say that the
// list changed while it was read. It is then read again, because a policy can be missing in it.
func listKernelPolicies() ([]netlink.XfrmPolicy, error) {
	for try := 1; ; try++ {
		policies, err := xfrmPolicyList(netlink.FAMILY_ALL)
		if err == nil {
			return policies, nil
		}
		if !errors.Is(err, netlink.ErrDumpInterrupted) {
			return nil, err
		}
		if try == policyListTries {
			return nil, err
		}
	}
}

// markedRole reports whether a policy with this role gets an index of Ze's range. OSPFv3 writes
// through the same backend and gets none: its entries belong to the OSPF plugin, and the
// command that removes the rules of IPsec leaves them.
func markedRole(role PolicyRole) bool {
	return role != PolicyRoleOSPF && role != PolicyRoleOSPFCatchAll
}

// writePolicyLocked writes pol, with the index that says it is one of Ze's IPsec when its role
// has one. A policy that replaces another one keeps the index of that one, and the kernel then
// ignores this one. The caller holds b.mu.
func (b *xfrmBackend) writePolicyLocked(pol *netlink.XfrmPolicy, role PolicyRole) error {
	if markedRole(role) {
		index, err := b.indexes.take(pol.Dir)
		if err != nil {
			return err
		}
		pol.Index = int(index)
	}
	return xfrmPolicyUpdate(pol)
}
