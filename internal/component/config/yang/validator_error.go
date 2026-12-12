// Design: docs/architecture/config/yang-config-design.md — YANG schema handling
// Related: validator.go — every check returns a ValidationError
// Related: refusal.go — the operator error an enum, range, length or pattern refusal holds

package yang

import "github.com/ze-software/ze/internal/core/textbuf"

// ErrorType represents the type of validation error.
type ErrorType int

const (
	ErrTypeUnknown     ErrorType = iota
	ErrTypeMissing               // Missing mandatory field
	ErrTypeType                  // Wrong type
	ErrTypeRange                 // Value outside allowed range
	ErrTypePattern               // String doesn't match pattern
	ErrTypeEnum                  // Invalid enum value
	ErrTypeLength                // String length outside allowed range
	ErrTypeCardinality           // List/leaf-list has too many or too few entries
	ErrTypeReference             // A leafref or instance-identifier names no existing instance
)

func (e ErrorType) String() string {
	switch e {
	case ErrTypeMissing:
		return "missing"
	case ErrTypeType:
		return "type"
	case ErrTypeRange:
		return "range"
	case ErrTypePattern:
		return "pattern"
	case ErrTypeEnum:
		return "enum"
	case ErrTypeLength:
		return "length"
	case ErrTypeCardinality:
		return "cardinality"
	case ErrTypeReference:
		return "reference"
	case ErrTypeUnknown:
		return "unknown"
	default:
		panic("BUG: unknown YANG validation error type")
	}
}

// ValidationError represents a YANG validation error.
//
// An enum, range, length or pattern refusal built by a refusal constructor
// (refusal.go) or by the tree walk holds an operator error: Error() renders
// it, and Unwrap answers it, so errors.As finds both the ValidationError (its
// typed facts) and the *opererr.Error (its problem, why and fix). Every other
// kind, and a ValidationError written as a composite literal, holds none and
// renders "<type> error at <path>: <message>".
type ValidationError struct {
	Path       string    // Path to the invalid value
	Type       ErrorType // Type of validation error
	Message    string    // Human-readable error message
	Expected   string    // What was expected
	Got        string    // What was provided
	LineNumber int       // Line number in config file (if available)

	// ExternalEndpoint identifies the declaring owner of a failed external
	// reference, including an augment below another endpoint's root.
	ExternalEndpoint string `json:"-"`

	// facts is what the operator error is built from, and that error. nil
	// for a kind that holds no operator error. Immutable once set: WithFix
	// and WithPath answer a copy with new facts.
	facts *refusalFacts

	// secretRedacted reports whether the custom validator that produced this
	// ErrTypeType refusal declared RedactsSecret and passed the
	// non-disclosure guard in applyCustomValidators.
	secretRedacted bool

	// sourceCause holds the original error returned by a ze:reference source.
	sourceCause error
}

func (e *ValidationError) Error() string {
	var b textbuf.Buffer
	if e.LineNumber > 0 {
		b.Str("line ").Int(int64(e.LineNumber)).Str(": ")
	}
	if e.facts != nil {
		return b.Str(e.facts.refusal.Error()).String()
	}
	return b.Str(e.Type.String()).Str(" error at ").Str(e.Path).Str(": ").Str(e.Message).String()
}

// Unwrap answers the source refusal or the operator error, when present.
func (e *ValidationError) Unwrap() error {
	if e.facts == nil {
		return e.sourceCause
	}
	return e.facts.refusal
}

// SecretRedacted reports whether the custom validator that produced this error
// declared RedactsSecret and withheld the input value, so sensitive-leaf
// rendering may preserve Message instead of collapsing to the generic redacted
// text.
func (e *ValidationError) SecretRedacted() bool {
	return e.secretRedacted
}
