// Design: docs/architecture/api/commands.md -- required values in model order.
package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/textbuf"
)

func TestOrderedInvocationRoundTrip(t *testing.T) {
	opts := ArgOptions{Mandatory: true, PositionalOnly: true}
	defs := []ArgDef{
		mustArgDef(NewStringArg("protocol", nil, nil, opts)),
		mustArgDef(NewStringArg("family", nil, nil, opts)),
	}

	var output textbuf.Buffer
	WriteInvocation(&output, []string{"show", "routing"}, InvocationArgs(defs), map[string]string{
		"protocol": "bgp",
		"family":   "ipv4",
	})
	line := output.String()
	require.Equal(t, "show routing bgp ipv4", line)
	words, _, err := ScanExecution(line)
	require.NoError(t, err)
	arguments, matched, ok := MatchInvocationPath(words, "show routing", defs)
	require.True(t, ok)
	validated, err := ValidateArgs(arguments, defs, matched)
	require.NoError(t, err)

	protocol, found := validated.Value("protocol")
	assert.True(t, found)
	assert.Equal(t, "bgp", protocol)
	family, found := validated.Value("family")
	assert.True(t, found)
	assert.Equal(t, "ipv4", family)
}

func TestOrderedInvocationRefusesKeywordForm(t *testing.T) {
	opts := ArgOptions{Mandatory: true, PositionalOnly: true}
	defs := []ArgDef{
		mustArgDef(NewStringArg("protocol", nil, nil, opts)),
		mustArgDef(NewStringArg("family", nil, nil, opts)),
	}

	_, err := ValidateArgs([]string{"protocol", "bgp", "family", "ipv4"}, defs, nil)
	require.ErrorContains(t, err, "unexpected argument")
}
