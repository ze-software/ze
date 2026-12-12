// Design: docs/architecture/plugin/rib-storage-design.md — Stage 2 `show bgp rpki | summary` declared override
package rpki

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: `bgp-rpki` declares `summary` on `show bgp rpki` as a pipe
// override (`Argument: "none"`, empty `Expansion`) rather than a `display`
// alias.
// PREVENTS: Stage 1 pipe registration colliding with the standard `summary`
// catalog operator or emitting a retired `display` expansion.
func TestRPKISummaryDeclaredAsPipeOverride(t *testing.T) {
	decls := pipeDecls()
	require.Len(t, decls, 9)
	var summaryDecls []sdk.PipeDecl
	for _, decl := range decls {
		if decl.Name == pipeOpSummary {
			summaryDecls = append(summaryDecls, decl)
		}
	}
	require.Len(t, summaryDecls, 1)
	assert.Equal(t, commandShowRPKI, summaryDecls[0].Command)
	assert.Equal(t, pipeOpSummary, summaryDecls[0].Name)
	assert.Equal(t, "none", summaryDecls[0].Argument)
	assert.Empty(t, summaryDecls[0].Expansion)
}

// VALIDATES: `show bgp rpki | summary` returns the exact 7 scalar
// summaryFieldNames in order, byte-identical to `show bgp rpki summary`, and
// omits `cache-servers` while bare `show bgp rpki` keeps `cache-servers`.
// PREVENTS: the summary override serializing cache-servers or drifting from
// summaryFieldNames.
func TestRPKISummaryOverrideOmitsCacheServers(t *testing.T) {
	rp := twoServerPlugin()

	status, overrideData, err := rp.handleCommandWithPipes(
		commandShowRPKI,
		nil,
		[]sdk.PipeOperation{{Name: pipeOpSummary}},
	)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	_, directSummary, err := rp.summaryCommand(rpkiLimitFilter{})
	require.NoError(t, err)

	overrideRaw, ok := overrideData.(json.RawMessage)
	require.True(t, ok)
	directRaw, ok := directSummary.(json.RawMessage)
	require.True(t, ok)
	assert.Equal(t, string(directRaw), string(overrideRaw))
	assert.Equal(t, summaryFieldNames, orderedKeys(t, overrideData))

	parsed := parseJSON(t, overrideData)
	assert.NotContains(t, parsed, "cache-servers")
	assert.EqualValues(t, 2, parsed["vrp-count"])
	assert.Equal(t, false, parsed["validation-enabled"])
	assert.EqualValues(t, 2, parsed["sessions-total"])
	assert.EqualValues(t, 0, parsed["sessions-established"])
	assert.EqualValues(t, 0, parsed["sessions-synced"])
	assert.Equal(t, true, parsed["aspa-enabled"])
	assert.EqualValues(t, 1, parsed["aspa-records"])

	_, bareData, err := rp.handleCommandWithPipes(commandShowRPKI, nil, nil)
	require.NoError(t, err)
	bareParsed := parseJSON(t, bareData)
	assert.Contains(t, bareParsed, "cache-servers")
}
