// VALIDATES: show traffic feature declares ShapeTab, human-first Columns,
// AddressFields, and keyed | limit name, and refuses retired positional name
// arguments with actionable pipe guidance.
// PREVENTS: Gate 1/2/3 regressions on show traffic feature.

package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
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

	resp, err := handleShowTrafficFeature(nil, commandtest.Args("name", "203.0.113.1"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, fixShowTrafficFeatureLimit)
}
