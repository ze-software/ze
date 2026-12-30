// Design: docs/architecture/doctor-and-health-checks.md -- BGP doctor codes one package registers and another reports
// Related: ../configop/configop.go -- the two codes the BGP config participant shares with the reactor

// Package doctorcode spells the BGP doctor codes that more than one BGP package
// reports.
//
// A BGP plugin may not import another one (docs/architecture/module-tiers.md,
// "Plugin import ownership"), and bgp-rib, bgp-rr and bgp-rs each register codes
// the others report. The spelling is therefore declared here, and the package
// that registers a code and each package that reports it read the one constant.
//
// This package registers nothing. The owner of a code registers its title,
// description and examples from its own init(), and a code only its owner
// reports stays in the owner's package.
package doctorcode

// The codes bgp-rib registers.
const (
	NLRIUnsplittable   = "doctor-bgp-nlri-unsplittable"
	RIBGateUnannounced = "doctor-bgp-rib-gate-unannounced"
	RIBEventNotEmitted = "doctor-bgp-rib-event-not-emitted"
	SessionReadyFailed = "doctor-bgp-session-ready-failed"
	ForwardRefused     = "doctor-bgp-forward-refused"
)

// The codes bgp-rr registers.
const (
	ReplayUnclaimed       = "doctor-bgp-replay-unclaimed"
	ValidationRelayFailed = "doctor-bgp-validation-relay-failed"
)

// WithdrawalUntracked is the code bgp-rs registers.
const WithdrawalUntracked = "doctor-bgp-withdrawal-untracked"

// MalformedFromPeer is the code the BGP reactor registers.
const MalformedFromPeer = "doctor-bgp-malformed-from-peer"

// GRMarker is the code the BGP reactor registers for a failure of the record
// that authorizes a restart, or of the routes retained with it.
const GRMarker = "doctor-bgp-gr-marker"
