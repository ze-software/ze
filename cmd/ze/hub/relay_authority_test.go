// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: aaa_lifecycle.go -- liveLocalAuthorizer, the authorizer a grant is bound on

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/managed"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// VALIDATES: a grant bound on the authorizer a running daemon uses: with no
// configured policy the built-in read-only profile reads and changes nothing, even
// under operate, and a profile the running policy no longer has grants nothing.
// PREVENTS: a device with no `system authorization` that lets its hub do
// everything, and a profile that keeps its rights after it is deleted.
//
// MUTATION: bind no profile name in managed.bindRelayProfile: the read-only
// profile changes the device.
func TestRelayGrantOnTheLiveLocalAuthorizer(t *testing.T) {
	const (
		reads   = "show relayauthority"
		changes = "request relayauthority reset"
	)
	resetAAABundleForTest(t)
	d := plugindispatch.NewDispatcher()
	for path, readOnly := range map[string]bool{reads: true, changes: false} {
		require.NoError(t, d.RegisterWithOptions(path, func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		}, "a test command", plugindispatch.RegisterOptions{ReadOnly: readOnly}))
	}
	run := func(profile, line string) error {
		t.Helper()
		grant := managed.ResolveRelayGrant([]plugin.HubClientConfig{{Name: "edge-01", RelayProfile: profile}}, []string{profile})
		admitted, refusal := managed.AdmitRelayCommand(&managed.RelayRequest{
			Line: line, Class: managed.RelayClassOperate, Client: "edge-01", HubAddress: "192.0.2.60:1791",
		}, grant, liveLocalAuthorizer{}, d)
		require.Nil(t, refusal, line)
		caller := admitted.Caller()
		_, err := d.Dispatch(&plugindispatch.CommandContext{
			Username: caller.Username, RemoteAddr: caller.RemoteAddr, Surface: caller.Surface, Authorizer: caller.Authorizer,
		}, line)
		return admitted.Refusal(err)
	}

	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil, nil, ""))
	assert.NoError(t, run(authz.ReadOnlyProfile, reads))
	assert.ErrorIs(t, run(authz.ReadOnlyProfile, changes), plugindispatch.ErrUnauthorized)
	assert.NoError(t, run("admin", changes))

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "noc", Run: authz.Section{Default: authz.Allow}, Edit: authz.Section{Default: authz.Allow},
	})
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, store, nil, ""))
	assert.NoError(t, run("noc", changes))

	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, authz.NewStore(), nil, ""))
	for _, line := range []string{reads, changes} {
		assert.ErrorIs(t, run("noc", line), plugindispatch.ErrUnauthorized, line)
	}
}
