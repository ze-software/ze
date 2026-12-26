// Design: docs/architecture/cli/error-surface.md -- the refusal a BGP command gives on a daemon that runs no BGP

package server

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const testNoBGPConsequence = "there is nothing for this test to act on"

// TestRequireBGPRefusesWhenNoBGPRuns covers each way a command context holds no
// BGP, and the one way it does.
//
// VALIDATES: a nil context, a server with no reactor, and the bare Coordinator
// of a daemon with no bgp block each answer plugin.BGPNotRunning, as the error
// and as the response; an attached reactor is answered as it is.
// PREVENTS: a BGP command running on the Coordinator, whose empty peer list
// reads as peers that are gone.
func TestRequireBGPRefusesWhenNoBGPRuns(t *testing.T) {
	for name, ctx := range map[string]*dispatch.CommandContext{
		"nil context":      nil,
		"no server":        {},
		"no reactor":       {Server: &Server{}},
		"bare coordinator": {Server: &Server{reactor: plugin.NewCoordinator(nil)}},
	} {
		t.Run(name, func(t *testing.T) {
			reactor, resp, err := dispatch.RequireBGP(ctx, testNoBGPConsequence)
			assert.Nil(t, reactor)
			require.EqualError(t, err, plugin.BGPNotRunning(testNoBGPConsequence).Error())
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Equal(t, err.Error(), resp.Error)
		})
	}

	attached := &mockReactor{}
	reactor, resp, err := dispatch.RequireBGP(&dispatch.CommandContext{Server: &Server{reactor: attached}}, testNoBGPConsequence)
	require.NoError(t, err)
	assert.Nil(t, resp)
	assert.Same(t, attached, reactor)
}

// TestRequireBGPAsSeparatesAMissingOperationFromNoBGP covers a reactor that
// runs and does not implement what the command needs.
//
// VALIDATES: that reactor is refused as a defect in Ze, and a daemon with no
// BGP is still refused as BGP not running.
// PREVENTS: an operator whose BGP runs being told to add a bgp block.
func TestRequireBGPAsSeparatesAMissingOperationFromNoBGP(t *testing.T) {
	type unimplemented interface{ operationNoReactorHas() }

	_, resp, err := dispatch.RequireBGPAs[unimplemented](&dispatch.CommandContext{Server: &Server{reactor: &mockReactor{}}}, testNoBGPConsequence)
	fault, typed := errors.AsType[*opererr.Error](err)
	require.True(t, typed, "the refusal must be an operator error: %v", err)
	assert.Equal(t, "this command cannot use the running BGP engine", fault.Problem())
	require.NotNil(t, resp)
	assert.Equal(t, fault.Error(), resp.Error)

	_, _, err = dispatch.RequireBGPAs[unimplemented](&dispatch.CommandContext{Server: &Server{reactor: plugin.NewCoordinator(nil)}}, testNoBGPConsequence)
	require.EqualError(t, err, plugin.BGPNotRunning(testNoBGPConsequence).Error())
}

// TestRequireDaemonAdmitsADaemonWithNoBGP keeps the daemon-wide guard apart
// from the BGP one.
//
// VALIDATES: a daemon with no bgp block passes, and a process with no daemon is
// refused with a fix that starts one.
// PREVENTS: `request reload` and the daemon status being refused on a router
// that runs no BGP.
func TestRequireDaemonAdmitsADaemonWithNoBGP(t *testing.T) {
	coordinator := plugin.NewCoordinator(nil)
	reactor, resp, err := dispatch.RequireDaemon(&dispatch.CommandContext{Server: &Server{reactor: coordinator}})
	require.NoError(t, err)
	assert.Nil(t, resp)
	assert.Same(t, coordinator, reactor)

	_, resp, err = dispatch.RequireDaemon(&dispatch.CommandContext{Server: &Server{}})
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "no Ze daemon is running in this process\n"+
		"The process serves commands without a daemon, so there is nothing to report on or reload\n"+
		"fix: ze start", resp.Error)
}
