// Design: docs/architecture/fleet-config.md -- request-bound local device-scope projection.
// Related: fleet_visibility.go -- FleetDeviceScope, ResolveFleetDeviceScope, AuthorizeFleetDevice.

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
)

type testFleetScopeCtx struct {
	auth         aaa.Authorizer
	fallbackAuth aaa.Authorizer
	username     string
}

func (c *testFleetScopeCtx) FleetScopeAuth() (aaa.Authorizer, string, bool) {
	if c == nil {
		return nil, "", false
	}
	if c.auth != nil {
		return c.auth, c.username, true
	}
	return c.fallbackAuth, c.username, true
}

type unsupportedScopeAuthorizer struct {
	calls int
}

func (u *unsupportedScopeAuthorizer) Authorize(string, string, string, bool) bool {
	u.calls++
	return true
}

func fleetVisibilityStoreForTest() *authz.Store {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "fleet-west",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "fleet-core",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name core-.*$", Regex: true},
			},
		},
	})
	store.AssignProfiles("west-op", []string{"fleet-west"})
	store.AssignProfiles("core-op", []string{"fleet-core"})
	return store
}

// VALIDATES: local RBAC mixed allow/deny rules project fleet device visibility
// accurately and reject empty device names.
// PREVENTS: unauthorized devices leaking into fleet sample queries.
func TestResolveFleetDeviceScopeMixedAllowDeny(t *testing.T) {
	t.Parallel()

	ctx := &testFleetScopeCtx{
		fallbackAuth: authz.StoreAuthorizer{Store: fleetVisibilityStoreForTest()},
		username:     "west-op",
	}
	scope := ResolveFleetDeviceScope(ctx)
	require.True(t, scope.AllowsDevice("edge-01"))
	require.False(t, scope.AllowsDevice("core-01"))
	assert.False(t, scope.AllowsDevice(""))
	assert.True(t, AuthorizeFleetDevice(ctx, "edge-02"))
	assert.False(t, AuthorizeFleetDevice(ctx, "core-02"))
	assert.False(t, AuthorizeFleetDevice(ctx, ""))

	filtered := scope.FilterDeviceNames([]string{"edge-01", "core-01", "", "edge-02", "core-02"})
	assert.Equal(t, []string{"edge-01", "edge-02"}, filtered)
}

// VALIDATES: explicit no-RBAC (no installed authorizer) allows all non-empty
// device names while still denying empty names.
// PREVENTS: policy-free hubs hiding every managed device.
func TestResolveFleetDeviceScopeNoRBACAllowsAllNonEmpty(t *testing.T) {
	t.Parallel()

	ctx := &testFleetScopeCtx{username: "operator"}
	scope := ResolveFleetDeviceScope(ctx)
	require.True(t, scope.AllowsDevice("edge-01"))
	assert.True(t, scope.AllowsDevice("core-01"))
	assert.False(t, scope.AllowsDevice(""))
	assert.True(t, AuthorizeFleetDevice(ctx, "edge-01"))
	assert.Equal(t, []string{"edge-01", "core-01"}, scope.FilterDeviceNames([]string{"edge-01", "", "core-01"}))
}

// VALIDATES: untyped nil, typed nil FleetScopeContext, and zero FleetDeviceScope fail closed.
// PREVENTS: uninitialized scope structs or nil contexts allowing devices.
func TestResolveFleetDeviceScopeNilAndZeroFailClosed(t *testing.T) {
	t.Parallel()

	var zero FleetDeviceScope
	assert.False(t, zero.AllowsDevice("edge-01"))
	assert.Nil(t, zero.FilterDeviceNames([]string{"edge-01"}))

	nilScope := ResolveFleetDeviceScope(nil)
	assert.False(t, nilScope.AllowsDevice("edge-01"))
	assert.Nil(t, nilScope.FilterDeviceNames([]string{"edge-01"}))
	assert.False(t, AuthorizeFleetDevice(nil, "edge-01"))

	var typedNil *testFleetScopeCtx
	typedNilScope := ResolveFleetDeviceScope(typedNil)
	assert.False(t, typedNilScope.AllowsDevice("edge-01"))
	assert.Nil(t, typedNilScope.FilterDeviceNames([]string{"edge-01"}))
	assert.False(t, AuthorizeFleetDevice(typedNil, "edge-01"))
}

// VALIDATES: a custom aaa.Authorizer that does not implement
// aaa.LocalScopeAuthorizer fails closed and never calls Authorize per device.
// PREVENTS: unsupported scope providers triggering remote per-device checks or
// failing open.
func TestResolveFleetDeviceScopeUnsupportedAuthorizerFailsClosed(t *testing.T) {
	t.Parallel()

	unsupported := &unsupportedScopeAuthorizer{}
	ctx := &testFleetScopeCtx{
		username: "west-op",
		auth:     unsupported,
	}
	scope := ResolveFleetDeviceScope(ctx)
	assert.False(t, scope.AllowsDevice("edge-01"))
	assert.Nil(t, scope.FilterDeviceNames([]string{"edge-01", "core-01"}))
	assert.Equal(t, 0, unsupported.calls, "unsupported provider must never invoke Authorize")
}

// VALIDATES: request-bound authorizer takes precedence over fallback authorizer.
// PREVENTS: a request-carried session policy being ignored in favor of the
// dispatcher's fallback authorizer.
func TestResolveFleetDeviceScopeRequestAuthorizerOverridesDispatcher(t *testing.T) {
	t.Parallel()

	store := fleetVisibilityStoreForTest()
	ctx := &testFleetScopeCtx{
		fallbackAuth: authz.StoreAuthorizer{Store: store},
		username:     "west-op",
		auth:         authz.StoreAuthorizer{Store: store}.BindProfiles([]string{"fleet-core"}),
	}
	scope := ResolveFleetDeviceScope(ctx)
	require.False(t, scope.AllowsDevice("edge-01"))
	assert.True(t, scope.AllowsDevice("core-01"))
	assert.True(t, AuthorizeFleetDevice(ctx, "core-02"))
}
