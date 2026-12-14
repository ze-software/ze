// VALIDATES: show traffic feature declares ShapeTab, human-first Columns,
// AddressFields, a keyed | limit name typed by the name kind with name as its
// default selector; the dispatcher judges a word typed after it, and the
// handler refuses a source it does not hold.
// PREVENTS: Gate 1/2/3 regressions on show traffic feature; a handler reading
// a positional word (AC-9); an unknown source answered with no rows (AC-13).

package cmd

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/trafficfeature"
	"github.com/ze-software/ze/internal/core/opererr"
)

func TestShowTrafficFeatureMetadataAndPipes(t *testing.T) {
	shape, ok := command.ShapeForCommand(cmdShowTrafficFeature)
	require.True(t, ok)
	assert.Equal(t, command.ShapeTab, shape)
	assert.Equal(t, []string{fieldAddress}, command.AddressFieldsForCommand(cmdShowTrafficFeature))

	filters := command.PipeFiltersForCommand(cmdShowTrafficFeature)
	require.Len(t, filters, 1)
	assert.Equal(t, pipeOpLimit, filters[0].Name)
	assert.Equal(t, command.ArgText, filters[0].Argument)
	assert.Equal(t, []string{limitKeyName}, filters[0].Keys)
	assert.Equal(t, map[string]string{limitKeyName: command.ValueKindName}, filters[0].KeyKinds)

	selector, declared := command.DefaultSelectorForCommand(cmdShowTrafficFeature)
	require.True(t, declared)
	key, isKey := selector.Key()
	assert.True(t, isKey)
	assert.Equal(t, limitKeyName, key)
}

// TestShowTrafficFeatureWordJudgedByDispatcher drives command.CanonicalLine
// over this package's declarations: one word is the source address, the word
// `name` included (the name kind takes any word), and two words are refused by
// the leftover-word refusal with the `| limit name` usage as the fix.
func TestShowTrafficFeatureWordJudgedByDispatcher(t *testing.T) {
	restore := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(restore) })
	require.NoError(t, command.RegisterCommandPath(cmdShowTrafficFeature))

	got, err := command.CanonicalLine("show traffic feature 203.0.113.1")
	require.NoError(t, err)
	assert.Equal(t, "show traffic feature | limit name 203.0.113.1", got)

	got, err = command.CanonicalLine("show traffic feature name")
	require.NoError(t, err)
	assert.Equal(t, "show traffic feature | limit name name", got)

	for _, tc := range []struct{ input, fix string }{
		{"show traffic feature name 203.0.113.1", "show traffic feature | limit name name1"},
	} {
		_, err := command.CanonicalLine(tc.input)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: want an operator refusal, got %v", tc.input, err)
		assert.Equal(t, tc.fix, refusal.Fix(), tc.input)
		assert.Equal(t, "show traffic feature declares no argument or view that takes them; one word after it is the value of its default selector, never two or more", refusal.Why(), tc.input)
	}

	_, err = command.CanonicalLine("show traffic feature 203.0.113.1 203.0.113.2")
	_, ok := errors.AsType[*opererr.Error](err)
	assert.True(t, ok, "two words: want an operator refusal, got %v", err)
}

// TestShowTrafficFeatureRefusesUnknownSource proves a source the sampled
// snapshot does not hold is refused, listing the held sources, and a held
// source and a degraded (unsampled) snapshot pass.
func TestShowTrafficFeatureRefusesUnknownSource(t *testing.T) {
	snap := &trafficfeature.Snapshot{Sources: []trafficfeature.FeatureEntry{
		{Addr: netip.MustParseAddr("203.0.113.2")},
		{Addr: netip.MustParseAddr("203.0.113.1")},
	}}

	assert.Nil(t, unknownSourceRefusal(snap, ""))
	assert.Nil(t, unknownSourceRefusal(snap, "203.0.113.1"))

	refusal := unknownSourceRefusal(snap, "198.51.100.9")
	require.NotNil(t, refusal)
	assert.Contains(t, refusal.Problem(), `"198.51.100.9"`)
	assert.Contains(t, refusal.Why(), "203.0.113.1, 203.0.113.2")
	assert.Equal(t, cmdShowTrafficFeature, refusal.Fix())

	assert.Nil(t, unknownSourceRefusal(&trafficfeature.Snapshot{Degraded: true}, "198.51.100.9"))
}
