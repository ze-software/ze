// Design: docs/architecture/api/architecture.md -- who issued a command
// Related: server/command.go -- CommandContext.Sender, set by every dispatch path
// Related: ../bgp/reactor/send_permission.go -- the guard that reads it
// Related: instance_key.go -- DefaultKey, for a process named by its name alone

package plugin

import (
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/opererr"
)

// issuerKind is who issued a command. The zero value is nobody.
type issuerKind uint8

const (
	issuerUnset issuerKind = iota
	issuerOperator
	issuerEngine
	issuerProcess
)

// Sender says who issued a command that puts a message on a peer's wire: one
// attached process, the operator, or the engine of Ze itself.
//
// The zero value is none of them, and that is deliberate. An operator command
// carries the operator's own authority, checked by AAA at dispatch, while a
// process command carries only what a peer's `bus` delivery rules grant it. A
// guard that read "no process" as "the operator" would give that operator
// authority to any dispatch path that forgot to say who it was, so a guard MUST
// refuse a Sender whose IsSet reports false (ai/rules/evidence.md).
//
// The private kind says which issuer it is, and key names the process of a
// process sender: two copies of one plugin in two network instances are two
// issuers. The two private destination fields only narrow a request; they never
// change its issuer. Constructors establish both-or-none destination validity.
// The zero value still names nobody and cannot acquire operator authority by
// omission. A Sender is comparable.
type Sender struct {
	kind               issuerKind
	key                instancekey.Key
	destinationOwner   uint64
	destinationSession uint64
}

// operatorName is a name no process may have. It carries the NUL byte for the
// same reason aaa.ReservedInternalPrefix does: a config line is tokenized on
// whitespace, so no configured name can hold one. The operator is told apart by
// the kind of the Sender and not by this name, and SenderOf refuses the name all
// the same, so no log line of a process reads as one of the operator.
const operatorName = "\x00operator"

// OperatorSender is the sender of a command an operator typed at the CLI, the
// SSH surface, the REST API, or any other operator surface.
func OperatorSender() Sender {
	return Sender{kind: issuerOperator}
}

// EngineSender is the sender of a command that the engine of Ze issues itself,
// for no process and no operator. It is no process, so no configured plugin is
// this issuer, one named "engine" included, and it holds no operator authority.
func EngineSender() Sender {
	return Sender{kind: issuerEngine}
}

// SenderOf is the sender of a command the attached process of key issued.
//
// A key that states no instance, or that holds the reserved operator name,
// yields the zero Sender. A process the caller cannot name is the omission this
// type exists to catch, and a guard refuses the result rather than reading it
// as the operator.
func SenderOf(key instancekey.Key) Sender {
	if key.Validate() != nil {
		return Sender{}
	}
	if key.Name() == operatorName {
		return Sender{}
	}
	return Sender{kind: issuerProcess, key: key}
}

// IsSet reports whether anything said who issued the command.
func (s Sender) IsSet() bool {
	return s.kind != issuerUnset
}

// IsOperator reports whether an operator issued the command.
func (s Sender) IsOperator() bool {
	return s.kind == issuerOperator
}

// Issuer returns the key of the attached process that issued the command. The
// second result is false when the operator or the engine issued it, and when
// nothing said who did, so a caller that needs a process handles every miss in
// one branch.
func (s Sender) Issuer() (instancekey.Key, bool) {
	return s.key, s.kind == issuerProcess
}

// String names the sender for a log line, an error, or a metric label. The
// values are bounded: a process name from the config, "operator", "engine", or
// "unset". It is no identity: SameIssuer compares two senders.
func (s Sender) String() string {
	switch s.kind {
	case issuerUnset:
		return "unset"
	case issuerOperator:
		return "operator"
	case issuerEngine:
		return "engine"
	case issuerProcess:
		return s.key.Name()
	}
	return "unset"
}

// WithDestination narrows an existing issuer to one original destination.
// Both zero retains the explicit unbounded command contract. Every other
// successful value holds both nonzero identifiers; neither grants permission.
func (s Sender) WithDestination(owner, session uint64) (Sender, error) {
	if owner == 0 {
		if session == 0 {
			s.destinationOwner = 0
			s.destinationSession = 0
			return s, nil
		}
		return Sender{}, destinationConstraintRefused()
	}
	if session == 0 {
		return Sender{}, destinationConstraintRefused()
	}
	if !s.IsSet() {
		return Sender{}, destinationConstraintRefused()
	}
	s.destinationOwner = owner
	s.destinationSession = session
	return s, nil
}

func destinationConstraintRefused() error {
	return opererr.New("Destination constraint is incomplete",
		"No destination was selected and the command grants no send permission.",
		"Supply both destination-owner and destination-session as nonzero uint64 values, or omit both for an explicit unbounded command.")
}

// Destination returns the immutable narrowing tuple. Both zero is the existing
// unbounded operation. A nonzero tuple still needs the issuer's ordinary grant.
func (s Sender) Destination() (owner, session uint64) {
	return s.destinationOwner, s.destinationSession
}

// SameIssuer compares authenticated identity only: the kind of the issuer, and
// for a process its key. A destination restriction cannot create another
// producer or change an accepted entry's original owner. It does not compare
// Process incarnations; SelectedOwner owns that contract.
func (s Sender) SameIssuer(other Sender) bool {
	return s.kind == other.kind && s.key == other.key
}
