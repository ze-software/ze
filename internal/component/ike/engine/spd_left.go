// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions
// Related: apply.go -- releaseSPD, which keeps the catch-all while this ledger is not empty
// Related: child.go -- the Child SA policy removals that report here

package engine

import (
	"errors"
	"log/slog"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
)

// spdSelector is the identity of one SPD entry: the fields a backend matches a removal
// on, and whether it is the transit gate of an operator bypass. The dataplane keeps a gate
// and another entry on one selector as two records (dataplane/policy_final.go), so a commit
// that swaps the sides of a bypass has the old half and the new gate there. Two entries with
// the same spdSelector are one record. The kernel's own identity has no gate in it
// (kernelSelectorOf).
type spdSelector struct {
	source, target   string
	dir              dataplane.SADir
	upperProto       uint8
	srcPort, dstPort dataplane.PortMatch
	ifID             uint32
	ifIndex          int
	gate             bool
}

func selectorOf(p *dataplane.SPParams) spdSelector {
	var sel spdSelector
	if p.Src != nil {
		sel.source = p.Src.String()
	}
	if p.Dst != nil {
		sel.target = p.Dst.String()
	}
	sel.dir = p.Dir
	sel.upperProto = p.UpperProto
	sel.srcPort = p.SrcPort
	sel.dstPort = p.DstPort
	sel.ifID = p.IfID
	sel.ifIndex = p.IfIndex
	// An operator order ends at 2147483647, so a gate alone has this rank.
	sel.gate = p.Priority == dataplane.PriorityTransitGate
	return sel
}

// kernelSelectorOf is selectorOf without the gate: what the kernel tells policies apart by.
func kernelSelectorOf(p *dataplane.SPParams) spdSelector {
	sel := selectorOf(p)
	sel.gate = false
	return sel
}

// spdLeftover is the ledger of Ze SPD entries a removal failed to take out of the
// dataplane. releaseSPD (apply.go) reads it before it removes the catch-all: an entry
// still installed with no catch-all beneath it is the window RFC 4301 Section 4.4.1's
// final entry exists to close, so a non-empty ledger keeps the catch-all in place.
//
// It is process-wide because the SPD is: a Child SA policy that failed to leave during
// a rekey is still in the database at exit, whichever session removed it. A later
// successful removal of the same entry takes it back out of the ledger.
//
// Two peers can want an entry on one selector (dataplane/policy_final.go): the tunnel of
// one and the delivery entry of the other. The removal of the second succeeds without a
// kernel call while the first is still in the kernel, so the ledger tells them apart.
//
// Safe for concurrent use: Child SA teardown runs on each session's goroutine.
type spdLeftover struct {
	mu      sync.Mutex
	entries map[spdLeftKey]dataplane.SPParams
}

// spdLeftKey is one entry among those wanted on a selector: who installed it, and whether
// it protects, drops what the tunnel would carry (a hold), or hands a packet on. The
// selector tells a gate from an entry, and the role an interface exemption from either.
type spdLeftKey struct {
	selector spdSelector
	owner    string
	protects bool
	role     dataplane.PolicyRole
}

// spdLeft is the engine's one ledger.
var spdLeft = &spdLeftover{entries: map[spdLeftKey]dataplane.SPParams{}}

// removeZePolicy removes one SPD entry Ze installed and records the outcome in the
// ledger. It returns the backend's error unchanged, so each caller keeps its own log.
//
// Three refusals do not leave the entry behind. ENOENT is the kernel saying it holds no
// such entry (dataplane/policy_owner.go), so the entry is gone. A PolicyOwnedError means
// another peer's Child SA owns the selector, and that peer's own removal answers for it.
// dataplane.ErrNotSupported is the backend saying it cannot hold this entry at all, from
// a check it makes before any write reaches the dataplane and that refused the install
// the same way: the VPP backend for an entry naming no interface (the IKE bypass, which
// VPP has no node-wide SPD for) or when it created no SPD, and a platform with no XFRM.
// A kernel answering the raw errno of a platform with no XFRM (isXFRMUnsupported) is the
// same refusal, the one installChildSA kept a degraded Child SA on. The entry was never
// installed, so recording it would make warnSPDLeft name entries
// that do not exist and keep the catch-all on every exit.
//
// Why the refusal and not a record of which installs succeeded: the ledger's question
// is whether the entry is in the dataplane, and the backend's removal answer is the
// one fact about that taken at exit. An install whose error came back after the entry
// landed is still removed, and still recorded if that removal fails.
func removeZePolicy(dp dataplane.Dataplane, p dataplane.SPParams) error {
	err := dp.RemovePolicyParams(p)
	spdLeft.record(&p, err)
	return err
}

func (l *spdLeftover) record(p *dataplane.SPParams, err error) {
	key := spdLeftKey{selector: selectorOf(p), owner: p.Owner,
		protects: p.Action == dataplane.SPActionProtect, role: p.Role}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, owned := errors.AsType[*dataplane.PolicyOwnedError](err); owned {
		return
	}
	// policyGone (child.go) is the one answer to whether the entry left the dataplane,
	// so the ledger and the cross-peer record a Child SA keeps never disagree.
	if policyGone(err) {
		delete(l.entries, key)
		return
	}
	l.entries[key] = *p
}

// childPolicies answers the policies of Child SAs still in the ledger, for the
// ipsec-spd-install doctor check, in no order.
func (l *spdLeftover) childPolicies() []dataplane.SPParams {
	l.mu.Lock()
	defer l.mu.Unlock()
	var left []dataplane.SPParams
	for key := range l.entries {
		if key.role == dataplane.PolicyRoleChildSA {
			left = append(left, l.entries[key])
		}
	}
	return left
}

// describe names every entry still in the ledger as the command dp names for removing
// it (policyDeleteCommand): `ip xfrm policy delete` on XFRM, `vppctl ipsec policy del`
// on VPP. One string each, sorted, for the warning releaseSPD logs; it is empty when
// every removal succeeded. dp is the backend that installed the entries, the engine's
// one backend for its life (dataplane.Load in runEngine), and only it can name a VPP
// entry, from the entry it recorded.
//
// The XFRM command carries every field of spdSelector, because two entries that share
// direction and prefixes still differ by protocol, port or if_id: the IKE bypass on
// port 500 and the one on port 4500 are two entries, and a line naming neither port
// left the operator unable to tell which command removes which
// (dataplane.XFRMPolicyDeleteCommand).
func (l *spdLeftover) describe(dp dataplane.Dataplane) []string {
	// The entries are copied out and named after l.mu is released: naming asks the
	// backend, which takes its own lock.
	l.mu.Lock()
	left := make([]dataplane.SPParams, 0, len(l.entries))
	for key := range l.entries {
		left = append(left, l.entries[key])
	}
	l.mu.Unlock()

	names := make([]string, 0, len(left))
	for i := range left {
		names = append(names, policyDeleteCommand(dp, &left[i]))
	}
	slices.Sort(names)
	return names
}

// dirLabel is the `ip xfrm policy` keyword for a direction, the one
// dataplane.XFRMPolicyDeleteCommand writes, so a log line and a removal command name a
// direction the same way.
func dirLabel(dir dataplane.SADir) string {
	return dataplane.XFRMDirKeyword(dir)
}

// warnSPDLeft logs the entries the ledger holds and reports whether there were any.
// The catch-all stays installed when it returns true. dp names each entry's removal
// command (describe).
func warnSPDLeft(dp dataplane.Dataplane, log *slog.Logger) bool {
	left := spdLeft.describe(dp)
	if len(left) == 0 {
		return false
	}
	log.Warn("ike: the SPD catch-all stays installed after exit, because these Ze SPD entries could not be removed; "+
		"without the catch-all beneath them, traffic they do not name would meet no final entry. "+
		"Remove each by running the command listed for it in entries, then remove the catch-all the same way, "+
		"or start ze again: its next exit removes them",
		"entries", left)
	return true
}
