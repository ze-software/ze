// Design: docs/architecture/config/transaction-protocol.md -- transaction event payloads
// Related: orchestrator.go -- marshals/unmarshals these types via the gateway
// Related: topics.go -- event type constants under which these payloads are delivered
// Related: owner.go -- reads owner-instance, the copy of a plugin that a payload means

package transaction

import (
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The field owner-instance of a payload names the network instance that the
// meant copy of a plugin serves. An event says with it which copy it asks, and
// an acknowledgement says which copy answers. An absent field is the default
// instance, and a present and empty one is refused (ownerScope). An event about
// one operation has no such field, because its operation carries it.

// VerifyEvent is published by the engine to a per-plugin topic.
// Contains the config diffs filtered to roots this plugin owns or watches.
type VerifyEvent struct {
	TransactionID string            `json:"transaction-id"`
	OwnerInstance *string           `json:"owner-instance,omitempty"`
	Diffs         []DiffSection     `json:"diffs"`
	DeadlineMS    int64             `json:"deadline-ms"` // Unix millis for verify deadline.
	Origin        *rpc.VerifyOrigin `json:"origin,omitempty"`
}

// ApplyEvent is published by the engine to a per-plugin topic.
// Contains the same diffs as verify, plus the computed apply deadline.
type ApplyEvent struct {
	TransactionID string        `json:"transaction-id"`
	OwnerInstance *string       `json:"owner-instance,omitempty"`
	Diffs         []DiffSection `json:"diffs"`
	DeadlineMS    int64         `json:"deadline-ms"` // Unix millis for apply deadline.
}

// ConfigOperationApplyEvent asks one plugin to apply one ordered operation.
type ConfigOperationApplyEvent struct {
	TransactionID string          `json:"transaction-id"`
	Operation     ConfigOperation `json:"operation"`
	DeadlineMS    int64           `json:"deadline-ms,omitempty"`
}

// OperationPlacement says where the network instance of a section is in one
// configuration. It is empty for the default instance, and for a configuration
// in which the instance does not have the block.
type OperationPlacement struct {
	Table      uint32   `json:"table,omitempty"`
	Interfaces []string `json:"interface,omitempty"`
}

// ConfigOperationDecomposeEvent asks one plugin to decompose a root diff.
type ConfigOperationDecomposeEvent struct {
	TransactionID string  `json:"transaction-id"`
	OwnerInstance *string `json:"owner-instance,omitempty"`
	Root          string  `json:"root"`
	// NetworkInstance names the instance whose block of Root the event is
	// about. Empty means the default instance.
	NetworkInstance    string             `json:"network-instance,omitempty"`
	ActivePlacement    OperationPlacement `json:"active-placement,omitzero"`
	CandidatePlacement OperationPlacement `json:"candidate-placement,omitzero"`

	ActiveRoot        string      `json:"active-root,omitempty"`
	CandidateRoot     string      `json:"candidate-root,omitempty"`
	ActiveResolved    string      `json:"active-resolved,omitempty"`
	CandidateResolved string      `json:"candidate-resolved,omitempty"`
	Diff              DiffSection `json:"diff"`
	DeadlineMS        int64       `json:"deadline-ms,omitempty"`
	// DisturbedAddresses carries the local addresses this commit takes off
	// the host, so a plugin that binds one can stop before it goes and start
	// after it comes back (docs/architecture/config/apply-ordering.md).
	DisturbedAddresses []string `json:"disturbed-addresses,omitempty"`
}

// ConfigOperationVerifyEvent asks one plugin to verify one operation.
type ConfigOperationVerifyEvent struct {
	TransactionID string            `json:"transaction-id"`
	Operation     ConfigOperation   `json:"operation"`
	DeadlineMS    int64             `json:"deadline-ms,omitempty"`
	Origin        *rpc.VerifyOrigin `json:"origin,omitempty"`
}

// ConfigOperationCommitEvent asks one plugin to acknowledge reversible commit.
type ConfigOperationCommitEvent struct {
	TransactionID string  `json:"transaction-id"`
	OwnerInstance *string `json:"owner-instance,omitempty"`
	DeadlineMS    int64   `json:"deadline-ms,omitempty"`
}

// RollbackEvent is published by the engine to all participants. DeadlineMS is
// the instant the whole rollback ends, as Unix milliseconds: the bound the
// acknowledgement wait uses, so the calls the event turns into end with it.
type RollbackEvent struct {
	TransactionID string `json:"transaction-id"`
	Reason        string `json:"reason"`
	DeadlineMS    int64  `json:"deadline-ms,omitempty"`
}

// AbortEvent is published by the engine when verify fails.
type AbortEvent struct {
	TransactionID string `json:"transaction-id"`
	Reason        string `json:"reason"`
}

// CommittedEvent is published by the engine after all plugins apply successfully.
// Plugins discard their journals upon receiving this.
type CommittedEvent struct {
	TransactionID string `json:"transaction-id"`
}

// TrialEndedEvent is published by the daemon once a confirmed-commit window is over: it was
// accepted, its config was brought back, or the commit that opened it failed. Trial is the number
// that ReloadOrigin.Trial had for each reload of the window. The payload is its JSON text.
type TrialEndedEvent struct {
	Trial uint64 `json:"trial"`
}

// AppliedEvent is published by the engine to observers after CommittedEvent.
// It does not mean the config was saved: the reload publishes the candidate
// after the whole reload is accepted, outside the transaction.
type AppliedEvent struct {
	TransactionID string `json:"transaction-id"`
}

// VerifyAck is published by a plugin to acknowledge verify.
type VerifyAck struct {
	TransactionID    string              `json:"transaction-id"`
	Plugin           string              `json:"plugin"`
	OwnerInstance    *string             `json:"owner-instance,omitempty"`
	Status           string              `json:"status"` // CodeOK or CodeError.
	Error            string              `json:"error,omitempty"`
	ApplyBudgetSecs  int                 `json:"apply-budget-secs,omitempty"`  // Estimated apply time.
	VerifyBudgetSecs int                 `json:"verify-budget-secs,omitempty"` // Updated verify estimate.
	Warnings         []rpc.VerifyWarning `json:"warnings,omitempty"`
}

// ApplyAck is published by a plugin to acknowledge apply.
type ApplyAck struct {
	TransactionID    string  `json:"transaction-id"`
	Plugin           string  `json:"plugin"`
	OwnerInstance    *string `json:"owner-instance,omitempty"`
	Status           string  `json:"status"` // CodeOK or CodeError.
	Error            string  `json:"error,omitempty"`
	VerifyBudgetSecs int     `json:"verify-budget-secs,omitempty"` // Updated for next tx.
	ApplyBudgetSecs  int     `json:"apply-budget-secs,omitempty"`  // Updated for next tx.
}

// ConfigOperationApplyAck acknowledges one operation apply callback.
type ConfigOperationApplyAck struct {
	TransactionID string                     `json:"transaction-id"`
	Plugin        string                     `json:"plugin"`
	OwnerInstance *string                    `json:"owner-instance,omitempty"`
	OperationID   string                     `json:"operation-id"`
	Status        string                     `json:"status"`
	Error         string                     `json:"error,omitempty"`
	Readiness     []ConfigOperationReadiness `json:"readiness,omitempty"`
}

// ConfigOperationDecomposeAck acknowledges one operation decompose callback.
type ConfigOperationDecomposeAck struct {
	TransactionID string            `json:"transaction-id"`
	Plugin        string            `json:"plugin"`
	OwnerInstance *string           `json:"owner-instance,omitempty"`
	Root          string            `json:"root"`
	Status        string            `json:"status"`
	Error         string            `json:"error,omitempty"`
	Operations    []ConfigOperation `json:"operations,omitempty"`
	// NetworkInstance is the one of the event that the ack answers.
	NetworkInstance string `json:"network-instance,omitempty"`
}

// ConfigOperationVerifyAck acknowledges one operation verify callback.
type ConfigOperationVerifyAck struct {
	TransactionID string              `json:"transaction-id"`
	Plugin        string              `json:"plugin"`
	OwnerInstance *string             `json:"owner-instance,omitempty"`
	OperationID   string              `json:"operation-id"`
	Status        string              `json:"status"`
	Error         string              `json:"error,omitempty"`
	Warnings      []rpc.VerifyWarning `json:"warnings,omitempty"`
}

// ConfigOperationCommitAck acknowledges one operation commit callback.
type ConfigOperationCommitAck struct {
	TransactionID string  `json:"transaction-id"`
	Plugin        string  `json:"plugin"`
	OwnerInstance *string `json:"owner-instance,omitempty"`
	Status        string  `json:"status"`
	Error         string  `json:"error,omitempty"`
}

// ConfigOperationRollbackEvent asks one plugin to roll back ordered operations.
type ConfigOperationRollbackEvent struct {
	TransactionID string            `json:"transaction-id"`
	OwnerInstance *string           `json:"owner-instance,omitempty"`
	Operations    []ConfigOperation `json:"operations,omitempty"`
	DeadlineMS    int64             `json:"deadline-ms,omitempty"`
}

// ConfigOperationRollbackAck acknowledges one operation rollback callback.
type ConfigOperationRollbackAck struct {
	TransactionID string  `json:"transaction-id"`
	Plugin        string  `json:"plugin"`
	OwnerInstance *string `json:"owner-instance,omitempty"`
	OperationID   string  `json:"operation-id,omitempty"`
	Status        string  `json:"status"`
	Error         string  `json:"error,omitempty"`
}

// RollbackAck is published by a plugin to acknowledge rollback.
type RollbackAck struct {
	TransactionID string  `json:"transaction-id"`
	Plugin        string  `json:"plugin"`
	OwnerInstance *string `json:"owner-instance,omitempty"`
	Code          string  `json:"code"`            // CodeOK or CodeBroken.
	Error         string  `json:"error,omitempty"` // Details if broken.
}

// DiffSection describes what changed in a single config root, or in the block
// of one network instance below it.
// Mirrors rpc.ConfigDiffSection but lives in the transaction package
// to avoid an import cycle between transaction and plugin/rpc.
type DiffSection struct {
	Resolved string `json:"resolved,omitempty"` // Full replacement for this participant only.
	Root     string `json:"root"`
	Added    string `json:"added,omitempty"`
	Removed  string `json:"removed,omitempty"`
	Changed  string `json:"changed,omitempty"`
	// NetworkInstance, Table and Interfaces say which entry of the list of
	// network instances the section belongs to. All three are empty for a
	// section of the default instance.
	NetworkInstance string   `json:"network-instance,omitempty"`
	Table           uint32   `json:"table,omitempty"`
	Interfaces      []string `json:"interface,omitempty"`
}

// Key answers the root and the network instance that identify the section.
func (d DiffSection) Key() rpc.SectionKey {
	return rpc.SectionKey{Root: d.Root, NetworkInstance: d.NetworkInstance}
}
