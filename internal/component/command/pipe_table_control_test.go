package command

import (
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
)

// VALIDATES: a table prints no control character of a value, a key or a section name,
// and keeps the lines of a value.
// PREVENTS: a peer or a fleet device driving the terminal of the operator who reads
// its answer.
func TestTableRemovesControlCharacters(t *testing.T) {
	const esc = `\u001b[2J\u009b\u0007\r`
	for name, input := range map[string]string{
		"rows":       `{"rows":[{"name":"` + esc + `a","state":"up"},{"name":"b","state":"` + esc + `down"}]}`,
		"record":     `{"name":"` + esc + `a","` + esc + `key":"up"}`,
		"section":    `{"name":"a","` + esc + `rows":[{"x":1},{"x":2}]}`,
		"primitives": `["` + esc + `a","b"]`,
		"nested":     `{"name":"a","child":{"deep":"` + esc + `x","other":["` + esc + `y"]}}`,
		"scalar":     `"` + esc + `a"`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, style := range []tableStyle{{}, {plain: true}} {
				for _, r := range applyTableStyled(input, style) {
					assert.False(t, unicode.IsControl(r) && r != '\n', "control character %U printed", r)
				}
			}
		})
	}
	assert.Equal(t, []string{"one", "two"}, cellFromString("one\ntwo").lines)
}
