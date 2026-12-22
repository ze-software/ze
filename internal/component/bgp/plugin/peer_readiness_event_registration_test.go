package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPeerReadinessEventRegistration proves a filter plugin can declare and
// emit bgp:peer-readiness-changed and bgp receives it.
//
// VALIDATES: the event and its tagless message are registered, and bgp's
// compiled and Stage 1 receptions both hold it.
// PREVENTS: a notice the bus refuses, which would leave the peer to its retry.
func TestPeerReadinessEventRegistration(t *testing.T) {
	message := bgpevents.Namespace + ":" + bgpevents.EventPeerReadinessChanged
	require.True(t, events.IsValidEvent(bgpevents.Namespace, bgpevents.EventPeerReadinessChanged))
	def, ok := events.LookupMessage(message)
	require.True(t, ok)
	assert.Empty(t, def.Tags)

	want := rpc.MessageReceiveDecl{Message: message}
	reg := registry.Lookup(pluginNameBGP)
	require.NotNil(t, reg)
	assert.Contains(t, reg.Receives, want)
	assert.Contains(t, captureStage1Declaration(t, pluginNameBGP, runBGPEngine).Receives, want)
}
