// Design: docs/architecture/api/process-protocol.md -- VPP lifecycle event types

// Package events defines event constants for the VPP component.
// This is a leaf package with no dependencies, safe to import from anywhere.
package events

// Namespace is the event namespace for the VPP component.
const Namespace = "vpp"

// VPP lifecycle event types.
const (
	EventConnected    = "connected"    // VPP component -> dependents: GoVPP connection established
	EventDisconnected = "disconnected" // VPP component -> dependents: GoVPP connection lost
	EventReconnected  = "reconnected"  // VPP component -> dependents: GoVPP reconnected after crash
	EventLost         = "lost"         // VPP component -> dependents: VPP loss declared before adoption or restart
	EventAdopted      = "adopted"      // VPP component -> dependents: same VPP process adopted within verify-time
	EventWithdrawn    = "withdrawn"    // VPP component -> dependents: recovery failed past deadline or crash-loop limit
	EventRecovered    = "recovered"    // VPP component -> dependents: first Ready state after a withdrawal
)

// Loss causes carried in LostPayload.Cause.
const (
	LossCauseAliveTest   = "alive-test"
	LossCauseTransport   = "transport"
	LossCauseProcessExit = "process-exit"
)

// Withdrawal reasons carried in WithdrawnPayload.Reason.
const (
	WithdrawReasonRecoveryDeadline = "recovery-deadline"
	WithdrawReasonCrashLoop        = "crash-loop"
)

// LostPayload is the JSON payload emitted with EventLost.
type LostPayload struct {
	Cause       string `json:"cause"`
	OutsideUnit bool   `json:"outside-unit,omitempty"`
}

// WithdrawnPayload is the JSON payload emitted with EventWithdrawn.
type WithdrawnPayload struct {
	Reason   string `json:"reason"`
	Restarts int    `json:"restarts"`
}
