// Design: docs/architecture/fleet-config.md -- request-bound local device-scope projection.
// Related: ../../plugin/server/fleet_seams.go -- CommandContext.FleetScopeAuth.

package hub

import (
	"github.com/ze-software/ze/internal/component/aaa"
)

type fleetScopeMode uint8

const (
	fleetScopeDenyAll fleetScopeMode = iota
	fleetScopeAllowAll
	fleetScopeEvaluate
)

// FleetScopeContext supplies the caller identity and effective authorizer for
// resolving per-device read visibility. Implementations MUST return ok=false
// when the receiver is nil so a typed nil fails closed.
type FleetScopeContext interface {
	FleetScopeAuth() (authorizer aaa.Authorizer, username string, ok bool)
}

// FleetDeviceScope projects per-device read visibility for one dispatched fleet
// query against the caller's authenticated policy without performing remote
// authorization per device. The zero value denies every device.
type FleetDeviceScope struct {
	mode      fleetScopeMode
	username  string
	scopeAuth aaa.LocalScopeAuthorizer
}

// ResolveFleetDeviceScope derives the request-bound device visibility scope for
// ctx. When ctx is nil or reports ok=false (including a typed nil), the returned
// scope fails closed.
//
// When no authorizer is installed on either the request or the dispatcher
// (explicit policy-free installation), every non-empty device name is allowed.
// When an authorizer is installed and does not implement
// aaa.LocalScopeAuthorizer, the returned scope fails closed.
func ResolveFleetDeviceScope(ctx FleetScopeContext) FleetDeviceScope {
	if ctx == nil {
		return FleetDeviceScope{mode: fleetScopeDenyAll}
	}

	effective, username, ok := ctx.FleetScopeAuth()
	if !ok {
		return FleetDeviceScope{mode: fleetScopeDenyAll}
	}

	// refuse-by-default: guards FleetDeviceScope.AllowsDevice -- a dispatcher and
	// request with no installed authorizer operate in explicit no-RBAC mode,
	// matching Dispatcher.isAuthorizedCommandArgs.
	if effective == nil {
		return FleetDeviceScope{mode: fleetScopeAllowAll, username: username}
	}

	scopeAuth, ok := effective.(aaa.LocalScopeAuthorizer)
	if !ok {
		return FleetDeviceScope{mode: fleetScopeDenyAll}
	}

	return FleetDeviceScope{
		mode:      fleetScopeEvaluate,
		username:  username,
		scopeAuth: scopeAuth,
	}
}

// Username returns the caller account name bound to this scope, or "" when
// the request carried no authenticated user name.
func (s FleetDeviceScope) Username() string {
	return s.username
}

// AllowsDevice reports whether the caller represented by s may read fleet state
// for the named device. Empty names are always denied.
func (s FleetDeviceScope) AllowsDevice(name string) bool {
	if name == "" {
		return false
	}

	switch s.mode {
	case fleetScopeDenyAll:
		return false
	case fleetScopeAllowAll:
		return true
	case fleetScopeEvaluate:
		if s.scopeAuth == nil {
			return false
		}
		cmd, args := aaa.FleetDeviceReadTokens(name)
		return s.scopeAuth.AuthorizeLocalScope(s.username, cmd, args, true)
	}
	return false
}

const (
	hubScopeProbeAlpha = "z0-ze-hub-scope-probe-a"
	hubScopeProbeDigit = "0z-ze-hub-scope-probe-b"
)

// AllowsHubScope reports whether the caller represented by s may read
// hub-wide operational state gated by hubCommand. RBAC-evaluated scopes are
// allowed only when the caller is authorized for hubCommand and holds
// unrestricted device read visibility across disjoint synthetic probes (so an
// empty fleet never fails open) as well as every name in knownDevices.
func (s FleetDeviceScope) AllowsHubScope(hubCommand string, knownDevices []string) bool {
	switch s.mode {
	case fleetScopeAllowAll:
		return true
	case fleetScopeDenyAll:
		return false
	case fleetScopeEvaluate:
		if s.scopeAuth == nil {
			return false
		}
		if !s.scopeAuth.AuthorizeLocalScope(s.username, hubCommand, nil, true) {
			return false
		}
		if !s.AllowsDevice(hubScopeProbeAlpha) {
			return false
		}
		if !s.AllowsDevice(hubScopeProbeDigit) {
			return false
		}
		for _, name := range knownDevices {
			if !s.AllowsDevice(name) {
				return false
			}
		}
		return true
	default:
		panic("BUG: server: unknown fleetScopeMode")
	}
}

// FilterDeviceNames returns the subset of names permitted by s, preserving
// input order. Empty names are omitted.
func (s FleetDeviceScope) FilterDeviceNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	if s.mode == fleetScopeDenyAll {
		return nil
	}
	allowed := make([]string, 0, len(names))
	for _, name := range names {
		if s.AllowsDevice(name) {
			allowed = append(allowed, name)
		}
	}
	return allowed
}

// AuthorizeFleetDevice reports whether ctx may read fleet state for the named
// device using local scope projection.
func AuthorizeFleetDevice(ctx FleetScopeContext, name string) bool {
	return ResolveFleetDeviceScope(ctx).AllowsDevice(name)
}
