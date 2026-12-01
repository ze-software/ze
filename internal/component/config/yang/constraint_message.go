// Design: docs/architecture/config/yang-config-design.md -- Constraint error messages
// Related: validator.go -- the tree validator that speaks these messages
// Related: command.go -- the command argument definitions that carry them
// Related: rpc.go -- valueText, the reader of an optional statement's argument

package yang

// ConstraintMessages holds the error-message strings that the range, length
// and pattern restrictions of one type declare. The zero value declares none,
// and every refusal then keeps its generic text.
//
// RFC 7950 Section 7.5.4.1: "If the constraint evaluates to "false", the string is passed as <error-message> in the <rpc-error> in NETCONF."
// The substatement tables of "range" (Section 9.2.4.1), "length" (Section
// 9.4.4.1) and "pattern" (Section 9.4.5.1) list "error-message", so a module
// author puts the operator's message on the constraint that refuses first.
// goyang parses the statement but its resolved YangType drops it, so Ze reads
// it from the type statements.
type ConstraintMessages struct {
	rangeText  string            // the error-message of the effective range
	lengthText string            // the error-message of the effective length
	patterns   map[string]string // pattern text to the error-message of that pattern
}

// Range answers the error-message of the effective range, "" when it has none.
func (m ConstraintMessages) Range() string { return m.rangeText }

// Length answers the error-message of the effective length, "" when it has none.
func (m ConstraintMessages) Length() string { return m.lengthText }

// Pattern answers the error-message of the pattern whose text is pattern, ""
// when that pattern has none.
func (m ConstraintMessages) Pattern(pattern string) string { return m.patterns[pattern] }

// WithConstraintMessage joins a refusal and the error-message its constraint
// declares, so the operator reads what was refused and then the module
// author's reason and fix. An empty message leaves the refusal unchanged.
func WithConstraintMessage(refusal, message string) string {
	if message == "" {
		return refusal
	}
	return refusal + ": " + message
}
