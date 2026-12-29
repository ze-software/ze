package gr

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
)

// statementPeer is a peer that carries ipv4/unicast and writes value for its
// graceful-restart statement, in a group that asks for a Restart Time of 90.
func statementPeer(value string) string {
	return `{"bgp":{"group":{"g":{"session":{"capability":{"graceful-restart":{"short-lived":{"restart-time":90}}}},` +
		`"peer":{"10.0.0.1":{"session":{"family":{"ipv4/unicast":{}},"capability":{"graceful-restart":` + value + `}}}}}}}}`
}

// VALIDATES: a graceful-restart or short-lived statement written as a word turns
// the capability on or off as the word says, and replaces the statement of the group.
// PREVENTS: `graceful-restart;` and `graceful-restart enable;` accepted, and no
// capability sent.
func TestGracefulRestartStatementWrittenAsAWord(t *testing.T) {
	for _, tt := range []struct{ name, value, payload string }{
		{"flag", `"true"`, "0000"},
		{"enable", `"enable"`, "0000"},
		{"require", `"require"`, "0000"},
		{"empty block", `{}`, "0000"},
		{"disable", `"disable"`, ""},
		{"false", `"false"`, ""},
		{"refuse", `"refuse"`, ""},
		{"short-lived flag", `{"short-lived":"true"}`, "007800010100"},
		{"short-lived enable", `{"short-lived":"enable"}`, "007800010100"},
		{"short-lived disable", `{"short-lived":"disable"}`, "0000"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := statementPeer(tt.value)
			require.NoError(t, refuseUncarriedGRFamilies(config))
			caps := extractGRCapabilities(config)
			if tt.payload == "" {
				assert.Empty(t, caps)
				return
			}
			require.Len(t, caps, 1)
			assert.Equal(t, tt.payload, caps[0].Payload)
		})
	}
}

// VALIDATES: a word that is no mode is refused with the words Ze takes.
// PREVENTS: a mistyped word that turns graceful restart off with no message.
func TestGracefulRestartStatementRefusesAnotherWord(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{"graceful-restart", `"enabled"`, `peer 10.0.0.1: graceful-restart "enabled"`},
		{"short-lived", `{"short-lived":"require"}`, `peer 10.0.0.1: graceful-restart short-lived "require"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := refuseUncarriedGRFamilies(statementPeer(tt.value))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			assert.Contains(t, err.Error(), "enable")
		})
	}
}

// VALIDATES: reading a statement leaves the delivered configuration as it was.
func TestGracefulRestartStatementLeavesTheConfiguration(t *testing.T) {
	block := map[string]any{grShortLivedNode: "true"}
	peer := map[string]any{"session": map[string]any{"capability": map[string]any{grConfigName: block}}}
	governing := grCapabilityFor(peer, nil)
	assert.Equal(t, map[string]any{grShortLivedNode: map[string]any{}}, governing[grConfigName])
	assert.Equal(t, "true", block[grShortLivedNode])
	assert.Equal(t, block, configjson.GetCapability(peer)[grConfigName])
}
