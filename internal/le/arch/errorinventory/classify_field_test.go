// Design: docs/contributing/error-inventory.md -- operator errors carried by struct fields.
//
// Related: classify.go -- isOperatorError resolves the selected field.

package archerrorinventory

import "testing"

// VALIDATES: a field gets its operator error type from the receiver declaration.
// PREVENTS: accepting a same-named field on a different or ambiguous type.
func TestErrorInventoryFollowsDeclaredOperatorErrorFields(t *testing.T) {
	const path = "internal/component/config/answer.go"
	const source = `package config
import "github.com/ze-software/ze/internal/component/command"
func (outcome diffOutcome) answer() {
	if outcome.refusal != nil {
		command.LocalRefusal(1, outcome.refusal) // case:typed-field
		command.LocalRefusal(1, outcome.refusal.Problem()) // case:partial
	}
	command.LocalRefusal(1, outcome.diag) // case:other-field
}
func other(outcome *plainOutcome) {
	command.LocalRefusal(1, outcome.refusal) // case:plain-field
}
func ambiguous(outcome variant) {
	command.LocalRefusal(1, outcome.refusal) // case:variant
}
`
	const declarations = `package config
import op "github.com/ze-software/ze/internal/core/opererr"
type diffOutcome struct {
	refusal *op.Error
	diag string
}
type plainOutcome struct { refusal error }
`
	const linux = `package config
import "github.com/ze-software/ze/internal/core/opererr"
type variant struct { refusal *opererr.Error }
`
	const darwin = `package config
type variant struct { refusal error }
`
	rows := scanSources(t, map[string]string{
		path:                                    source,
		"internal/component/config/outcomes.go": declarations,
		"internal/component/config/outcome_linux.go":  linux,
		"internal/component/config/outcome_darwin.go": darwin,
	})
	for _, test := range []struct {
		marker string
		want   Status
	}{
		{"case:typed-field", StatusTyped},
		{"case:partial", StatusPlain},
		{"case:other-field", StatusPlain},
		{"case:plain-field", StatusPlain},
		{"case:variant", StatusPlain},
	} {
		row := rowAt(t, rows, path, lineOf(t, source, test.marker))
		if row.Status != test.want {
			t.Errorf("%s status = %s, want %s", test.marker, row.Status, test.want)
		}
	}
}
