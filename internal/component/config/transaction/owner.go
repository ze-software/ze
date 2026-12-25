// Design: docs/architecture/config/transaction-protocol.md -- which copy of a plugin a transaction means
// Related: types.go -- the payloads that carry owner-instance
// Related: orchestrator.go -- Participant

package transaction

import (
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/opererr"
)

// errEmptyOwnerInstance is one value for every refusal. It is not the refusal
// of instancekey.FromWire, whose text names the field network-instance.
var errEmptyOwnerInstance error = opererr.New(
	"the field owner-instance is present and empty",
	"an absent field means the copy of the plugin that serves the default network instance, and an empty one names no copy",
	"leave the field out for the default network instance, or write the name of an instance in it")

// ownerScope reads the field owner-instance of a payload. An absent field is
// the default instance, and a present and empty one is refused.
func ownerScope(field *string) (instancekey.Scope, error) {
	if field != nil {
		if *field == "" {
			return instancekey.Scope{}, errEmptyOwnerInstance
		}
	}
	return instancekey.FromWire(field)
}

// ownerKey is the key of the plugin that a payload names with its two fields.
func ownerKey(field *string, name string) (instancekey.Key, error) {
	scope, err := ownerScope(field)
	if err != nil {
		return instancekey.Key{}, err
	}
	return instancekey.New(scope, name)
}

// Key finds the running plugin that takes part. It refuses a participant whose
// scope nobody stated with instancekey.ErrUnstated.
func (p Participant) Key() (instancekey.Key, error) { return instancekey.New(p.Scope, p.Name) }

// OwnerOf is the key of the plugin that applies op. op.NetworkInstance is not
// part of it: that field says whose section the operation applies.
func OwnerOf(op *ConfigOperation) (instancekey.Key, error) {
	return ownerKey(op.OwnerInstance, op.Owner)
}

// Scope is the network instance of the copy that the event asks. The name of
// the plugin is in the type of the event, not in its payload.
func (e *VerifyEvent) Scope() (instancekey.Scope, error) { return ownerScope(e.OwnerInstance) }

// Scope is the network instance of the copy that the event asks.
func (e *ApplyEvent) Scope() (instancekey.Scope, error) { return ownerScope(e.OwnerInstance) }

// Scope is the network instance of the copy that the event asks. The field
// NetworkInstance says whose section the event is about.
func (e *ConfigOperationDecomposeEvent) Scope() (instancekey.Scope, error) {
	return ownerScope(e.OwnerInstance)
}

// Scope is the network instance of the copy that the event asks.
func (e *ConfigOperationCommitEvent) Scope() (instancekey.Scope, error) {
	return ownerScope(e.OwnerInstance)
}

// Scope is the network instance of the copy that the event asks.
func (e *ConfigOperationRollbackEvent) Scope() (instancekey.Scope, error) {
	return ownerScope(e.OwnerInstance)
}

// Key finds the running plugin that answers.
func (a *VerifyAck) Key() (instancekey.Key, error) { return ownerKey(a.OwnerInstance, a.Plugin) }

// Key finds the running plugin that answers.
func (a *ApplyAck) Key() (instancekey.Key, error) { return ownerKey(a.OwnerInstance, a.Plugin) }

// Key finds the running plugin that answers.
func (a *ConfigOperationApplyAck) Key() (instancekey.Key, error) {
	return ownerKey(a.OwnerInstance, a.Plugin)
}

// Key finds the running plugin that answers.
func (a *ConfigOperationDecomposeAck) Key() (instancekey.Key, error) {
	return ownerKey(a.OwnerInstance, a.Plugin)
}

// Key finds the running plugin that answers.
func (a *ConfigOperationVerifyAck) Key() (instancekey.Key, error) {
	return ownerKey(a.OwnerInstance, a.Plugin)
}

// Key finds the running plugin that answers.
func (a *ConfigOperationCommitAck) Key() (instancekey.Key, error) {
	return ownerKey(a.OwnerInstance, a.Plugin)
}

// Key finds the running plugin that answers.
func (a *ConfigOperationRollbackAck) Key() (instancekey.Key, error) {
	return ownerKey(a.OwnerInstance, a.Plugin)
}

// Key finds the running plugin that answers.
func (a *RollbackAck) Key() (instancekey.Key, error) { return ownerKey(a.OwnerInstance, a.Plugin) }
