// Design: docs/architecture/cli/command-verbs.md -- explicit targets for actions.
package plugin

import "net/netip"

// BGPSessionResetResult describes what happened to a captured session reset.
type BGPSessionResetResult uint8

const (
	BGPSessionResetUnspecified BGPSessionResetResult = iota
	BGPSessionResetRequested
	BGPSessionResetQueued
	BGPSessionResetSkipped
)

// ReactorBGPSessionReset resets a single captured physical BGP session. The
// sender MUST be the operator and carry both the peer owner and session token.
// A stale tuple is skipped; the action never follows the address to a new session.
type ReactorBGPSessionReset interface {
	ResetBGPSession(netip.Addr, Sender) (BGPSessionResetResult, error)
}
