// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: the rules that outlive ze
// Related: dataplane.go -- Dataplane and PreBindPolicyInterfaceSetter, the contracts this one stands beside
// Detail: vpp_takeover.go -- the takeover in VPP
// Detail: takeover_linux.go -- the takeover in the Linux kernel
// RFC: standards/rfc/short/rfc4301.md -- Section 5, an unmatched packet; Section 4.4.2.1, the lifetime of an SA

package dataplane

import (
	"errors"
	"net/netip"
)

// ErrTakeoverWaits says that the dataplane holds IPsec rules from before, or can hold them
// because it gave no answer, and that this ze cannot put its own beside them yet. Every rule
// from before is in force until it can. The engine then starts no peer, and tries again with
// its timer for refused entries.
var ErrTakeoverWaits = errors.New("dataplane: the IPsec rules from before are not taken over yet")

// HeldPeer is what a backend has to know about one configured peer to drop its traffic
// while its tunnel is away.
type HeldPeer struct {
	Name string
	// Remote is the configured remote address. It is invalid for a peer named by DNS or
	// with no fixed address, which says that no address can rule the peer out.
	Remote netip.Addr
	// Policies are the configured selectors, each in and out, at the policy-priority.
	Policies []SPParams
}

// LeftRule is one rule that had to go and is still in the dataplane, in the operator's terms.
type LeftRule struct {
	// Problem names the rule and the cause, and Fix is the command that removes it.
	Problem string
	Fix     string
}

// String answers the rule for a log line.
func (r LeftRule) String() string { return r.Problem + " (fix: " + r.Fix + ")" }

// TunnelHold is one hold in force. Policy has the selector and the direction of the traffic
// that it drops, and Peer names the peer whose tunnel ends it.
type TunnelHold struct {
	Peer   string
	Policy SPParams
}

// OldRules is the outcome of one settlement.
type OldRules struct {
	// Entries and SAs count what this call removed, and Holds the holds in force now.
	Entries int
	SAs     int
	Holds   int
	// Refused names each rule that had to go and is still there, with the cause. The next
	// settlement tries it again.
	Refused []LeftRule
	// Unread names each entry that Ze cannot read. It stays as it is, and no later try
	// changes that.
	Unread []LeftRule
	// Waiting says that an old final entry stays because its successor is not in yet, or
	// that the state of this ze is not back in the dataplane yet.
	Waiting bool
}

// TryAgain reports whether a later settlement can remove more.
func (o *OldRules) TryAgain() bool {
	if o.Waiting {
		return true
	}
	return len(o.Refused) > 0
}

// TunnelTakeover is implemented by a backend whose rules stay in force when an engine ended
// without removing them (VPP, the Linux kernel).
//
// A hold is an entry that drops the traffic of one peer until its tunnel is back. It is
// another thing than the DISCARD final entry that the engine keeps back for a while
// (ikeEngineState.holdsDiscard). In VPP the backend makes the holds from the old rules. In the
// Linux kernel they are entries of the engine (engine/tunnel_hold.go), and what is said about
// holds at HoldTunnels, TunnelInForce and Holds does not apply.
//
// The calls are safe for concurrent use, and none of them calls the engine.
type TunnelTakeover interface {
	// HoldTunnels puts the holds of peers in. In each apply it MUST be called after the
	// bind and before any operator entry, and SettleOldRules after them. The first
	// call after a takeover makes the holds from the old rules, and reports it. A later
	// one makes them again from the new configuration, and leaves the earlier ones in
	// until SettleOldRules. So an apply that is refused calls both with the configuration
	// that stays. An error that wraps ErrTakeoverWaits leaves every old rule in force.
	//
	// operator are the entries of `vpn ipsec policy` of the same configuration. An old entry
	// that drops and is one of them is the operator's, and becomes no hold.
	HoldTunnels(peers []HeldPeer, operator []SPParams) (tookOver bool, err error)
	// RemoveOldPasses removes each old entry that lets packets pass and that this configuration
	// does not ask for. In each apply it MUST be called after the operator entries and before
	// the engine puts a hold of its own in: such a hold replaces the tunnel entry that stood
	// before the old one. VPP does nothing here, because its holds keep their rank.
	//
	// An error wraps ErrTakeoverWaits: one of them is still there. Until a later call answers
	// nil, the backend refuses a hold that would replace an old tunnel entry, and the engine
	// MUST neither start a peer nor call SettleOldRules.
	RemoveOldPasses() error
	// SettleOldRules removes what an earlier ze left and this one did not ask for, and each
	// hold that the last HoldTunnels did not ask for.
	SettleOldRules() OldRules
	// TunnelInForce ends the holds of peer. It MUST be called only once every entry of its
	// Child SA is in, and policies are those entries.
	TunnelInForce(peer string, policies []SPParams) error
	// Holds answers the holds that wait for a tunnel, and those that nothing waits for any
	// more and that the dataplane did not remove. It answers from the record of the backend
	// and asks the dataplane nothing.
	Holds() (waiting []TunnelHold, left []LeftRule)
}
