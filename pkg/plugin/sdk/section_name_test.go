package sdk

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the refusal of a change that a plugin cannot apply names the network
// instance of each section, at the verify and at the apply.
// PREVENTS: one root printed once for each instance, so the operator cannot see
// which one the commit changed.
// MUTATION: return key.Root from sectionName and both names are gone.
func TestConfigApplyRefusalNamesTheInstance(t *testing.T) {
	t.Parallel()
	const want = "cannot apply a change to static, network/instance/*/static in network instance blue, " +
		"network/instance/*/static in network instance red while ze runs"
	const sections = `{"sections":[{"root":"static"},` +
		`{"root":"network/instance/*/static","network-instance":"blue"},` +
		`{"root":"network/instance/*/static","network-instance":"red"}]}`
	p, _ := newTestPair(t)
	answer, err := p.callbacks[callbackConfigVerify](json.RawMessage(sections))
	require.NoError(t, err)
	assert.Contains(t, decodeConfigAnswer(t, answer).Error, want)
	answer, err = p.refuseConfigApply(json.RawMessage(sections))
	require.NoError(t, err)
	assert.Contains(t, decodeConfigAnswer(t, answer).Error, want)
}
