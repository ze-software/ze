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

// VALIDATES: spec-fleet-9 AC-28 -- AuthorizeFleetRelayClass gates read,
// operate, and console classes against both device visibility and edit-section
// local policy projection, failing closed for hidden devices, empty names,
// unknown classes, missing callers, unsupported authorizers, and built-in
// read-only, while built-in admin and no-RBAC allow valid classes.
// PREVENTS: hub callers running or opening consoles on devices or classes their
// policy does not grant.
func TestFleetRelayClassCheck(t *testing.T) {
	t.Parallel()

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "relay-reader",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-01 run"},
				{Number: 20, Action: authz.Allow, Match: "request fleet command device edge-01 console"},
				{Number: 30, Action: authz.Allow, Match: "request fleet command device core-01 run"},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "relay-operator",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-01"},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: authz.ReadOnlyProfile,
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AddProfile(authz.Profile{
		Name: "admin",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	store.AssignProfiles("reader-op", []string{"relay-reader"})
	store.AssignProfiles("op-user", []string{"relay-operator"})
	store.AssignProfiles("ro-user", []string{authz.ReadOnlyProfile})
	store.AssignProfiles("admin-user", []string{"admin"})

	sa := authz.StoreAuthorizer{Store: store}

	t.Run("reader classes and hidden device", func(t *testing.T) {
		t.Parallel()
		ctx := &testFleetScopeCtx{auth: sa, username: "reader-op"}
		assert.True(t, AuthorizeFleetRelayClass(ctx, "edge-01", FleetRelayClassRead))
		assert.False(t, AuthorizeFleetRelayClass(ctx, "edge-01", FleetRelayClassOperate))
		assert.True(t, AuthorizeFleetRelayClass(ctx, "edge-01", FleetRelayClassConsole))
		// core-01 is allowed in Edit rule #30 but denied by visibility (Run).
		assert.False(t, AuthorizeFleetRelayClass(ctx, "core-01", FleetRelayClassRead))
		// edge-02 is visible but has no Edit rule.
		assert.False(t, AuthorizeFleetRelayClass(ctx, "edge-02", FleetRelayClassRead))
	})

	t.Run("operator and built-in profiles", func(t *testing.T) {
		t.Parallel()
		opCtx := &testFleetScopeCtx{auth: sa, username: "op-user"}
		assert.True(t, AuthorizeFleetRelayClass(opCtx, "edge-01", FleetRelayClassRead))
		assert.True(t, AuthorizeFleetRelayClass(opCtx, "edge-01", FleetRelayClassOperate))
		assert.True(t, AuthorizeFleetRelayClass(opCtx, "edge-01", FleetRelayClassConsole))

		roCtx := &testFleetScopeCtx{auth: sa, username: "ro-user"}
		assert.False(t, AuthorizeFleetRelayClass(roCtx, "edge-01", FleetRelayClassRead))
		assert.False(t, AuthorizeFleetRelayClass(roCtx, "edge-01", FleetRelayClassOperate))
		assert.False(t, AuthorizeFleetRelayClass(roCtx, "edge-01", FleetRelayClassConsole))

		adminCtx := &testFleetScopeCtx{auth: sa, username: "admin-user"}
		assert.True(t, AuthorizeFleetRelayClass(adminCtx, "edge-01", FleetRelayClassRead))
		assert.True(t, AuthorizeFleetRelayClass(adminCtx, "edge-01", FleetRelayClassOperate))
		assert.True(t, AuthorizeFleetRelayClass(adminCtx, "edge-01", FleetRelayClassConsole))
	})

	t.Run("missing caller unknown class and unsupported authorizer", func(t *testing.T) {
		t.Parallel()
		var typedNil *testFleetScopeCtx
		assert.False(t, AuthorizeFleetRelayClass(nil, "edge-01", FleetRelayClassRead))
		assert.False(t, AuthorizeFleetRelayClass(typedNil, "edge-01", FleetRelayClassRead))
		assert.False(t, AuthorizeFleetRelayClass(&testFleetScopeCtx{auth: sa, username: ""}, "edge-01", FleetRelayClassRead))

		adminCtx := &testFleetScopeCtx{auth: sa, username: "admin-user"}
		assert.False(t, AuthorizeFleetRelayClass(adminCtx, "edge-01", ""))
		assert.False(t, AuthorizeFleetRelayClass(adminCtx, "edge-01", FleetRelayClass("bogus")))
		assert.False(t, AuthorizeFleetRelayClass(adminCtx, "", FleetRelayClassRead))

		unsupported := &unsupportedScopeAuthorizer{}
		assert.False(t, AuthorizeFleetRelayClass(&testFleetScopeCtx{auth: unsupported, username: "admin-user"}, "edge-01", FleetRelayClassRead))
		assert.Equal(t, 0, unsupported.calls)
	})

	t.Run("no authorizer installed allows known classes only", func(t *testing.T) {
		t.Parallel()
		openCtx := &testFleetScopeCtx{username: "operator"}
		assert.True(t, AuthorizeFleetRelayClass(openCtx, "edge-01", FleetRelayClassRead))
		assert.True(t, AuthorizeFleetRelayClass(openCtx, "edge-01", FleetRelayClassOperate))
		assert.True(t, AuthorizeFleetRelayClass(openCtx, "edge-01", FleetRelayClassConsole))
		assert.False(t, AuthorizeFleetRelayClass(openCtx, "edge-01", ""))
		assert.False(t, AuthorizeFleetRelayClass(openCtx, "edge-01", FleetRelayClass("unknown")))
		assert.False(t, AuthorizeFleetRelayClass(openCtx, "", FleetRelayClassRead))
	})
}

// VALIDATES: spec-fleet-9 AC-8 shared hub-scope visibility check used by both
// hub alarms and hub-wide audit entries.
func TestFleetHubScope(t *testing.T) {
	t.Parallel()

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "all-devices",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: fleetAuditShowCommand},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name .*$", Regex: true},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "listed-only",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: fleetAuditShowCommand},
				{Number: 20, Action: authz.Allow, Match: "show fleet device | limit name edge-01"},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "prefix-only",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: fleetAuditShowCommand},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "deny-one",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Deny, Match: "show fleet device | limit name edge-02"},
				{Number: 20, Action: authz.Allow, Match: fleetAuditShowCommand},
				{Number: 30, Action: authz.Allow, Match: "^show fleet device \\| limit name .*$", Regex: true},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "devices-only-no-audit-cmd",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name .*$", Regex: true},
			},
		},
	})
	store.AssignProfiles("all", []string{"all-devices"})
	store.AssignProfiles("listed", []string{"listed-only"})
	store.AssignProfiles("prefix", []string{"prefix-only"})
	store.AssignProfiles("denyone", []string{"deny-one"})
	store.AssignProfiles("nocmd", []string{"devices-only-no-audit-cmd"})

	sa := authz.StoreAuthorizer{Store: store}
	known := []string{"edge-01", "edge-02"}

	assert.True(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "all"}).AllowsHubScope(fleetAuditShowCommand, known))
	assert.True(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "all"}).AllowsHubScope(fleetAuditShowCommand, nil))
	assert.False(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "listed"}).AllowsHubScope(fleetAuditShowCommand, known))
	assert.False(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "listed"}).AllowsHubScope(fleetAuditShowCommand, nil))
	assert.False(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "prefix"}).AllowsHubScope(fleetAuditShowCommand, known))
	assert.False(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "prefix"}).AllowsHubScope(fleetAuditShowCommand, nil))
	assert.False(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "denyone"}).AllowsHubScope(fleetAuditShowCommand, known))
	assert.True(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "denyone"}).AllowsHubScope(fleetAuditShowCommand, nil))
	assert.False(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: sa, username: "nocmd"}).AllowsHubScope(fleetAuditShowCommand, known))
	assert.True(t, ResolveFleetDeviceScope(&testFleetScopeCtx{username: "no-rbac"}).AllowsHubScope(fleetAuditShowCommand, known))
	assert.False(t, ResolveFleetDeviceScope(&testFleetScopeCtx{auth: &unsupportedScopeAuthorizer{}, username: "all"}).AllowsHubScope(fleetAuditShowCommand, known))
	assert.False(t, ResolveFleetDeviceScope(nil).AllowsHubScope(fleetAuditShowCommand, known))
}
