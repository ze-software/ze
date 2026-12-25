// Design: docs/architecture/testing/interop.md -- dormant BGP peer on local address loss against FRR.
// Related: check_local_address_dormant_frr.go -- the checker registered here.
package bgp

import "time"

const (
	localAddressDormantFRRScenario = "bgp-local-address-dormant-frr"

	// localAddressDormantPrefix is the route FRR announces so both the initial
	// session and the automatic recovery carry live routing exchange.
	localAddressDormantPrefix = "10.249.1.0/24"

	// localAddressDormantHoldTime is the negotiated BGP Hold Time (seconds).
	// FRR 10.7.1 accepts `timers 1 4` and refuses hold times of 1 or 2.
	localAddressDormantHoldTime uint16 = 4

	// localAddressDormantHoldExpiredCode is RFC 4271 Section 4.5 Error Code 4
	// (Hold Timer Expired), proving the session ended by hold timer rather than
	// an administrative shutdown Cease (code 6).
	localAddressDormantHoldExpiredCode uint8 = 4

	localAddressDormantStateIdle         = "idle"
	localAddressDormantPeerStateIdleHold = "idle-hold"
	localAddressDormantStateReasonNone   = "none"
	localAddressDormantStateReasonWait   = "address-wait"
	localAddressDormantNotifSent         = "sent"
	localAddressDormantNotifSendFailed   = "send-failed"
	localAddressDormantIPActionDel       = "del"

	localAddressDormantWait = 45 * time.Second
)

func init() {
	specialCheckers[localAddressDormantFRRScenario] = checkLocalAddressDormantFRR
}
