// Design: docs/architecture/static-routes.md -- backend abstraction

package static

import (
	"errors"
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
)

// The data planes static programs a named-table route on, and the fix a VPP
// channel refusal names.
// enumeration: exempt (policy: the interface backend values static accepts for a named-table route, not plugin names; it refuses every other value)
const (
	dataPlaneKernel     = "kernel"
	dataPlaneVPP        = "vpp"
	staticVPPChannelFix = "ze show doctor"
)

// errBackendReplyTimeout marks a request that VPP accepted and did not answer
// in time. VPP can still act on it later, so the state of the route is unknown.
// Only the VPP backend answers it, never for a refusal or a lost connection. It
// exists because this package builds without GoVPP, whose own error the VPP
// backend wraps beside it.
var errBackendReplyTimeout = errors.New("VPP did not answer, so Ze does not know if VPP has this route")

// errBackendLost marks a request that failed because the connection to VPP is
// gone. An external VPP can run on with the route it has, so this is no answer
// either. Only the VPP backend answers it, for a channel it opened before.
var errBackendLost = errors.New("the connection to VPP is lost, so Ze does not know if VPP has this route")

// errBackendNotAsked marks a request static did not send, because an earlier
// one of the same pass got no answer (unansweredRoutes.silent).
var errBackendNotAsked = errors.New("VPP did not answer the request for another route, so Ze did not send this one")

type routeBackend interface {
	applyRoute(r staticRoute) error
	removeRoute(r staticRoute) error
	listRoutes() ([]installedStaticRoute, error)
	close() error
}

type installedStaticRoute struct {
	prefix  string //nolint:unused // read in backend_linux.go
	nextHop string //nolint:unused // read in backend_linux.go
	table   uint32 //nolint:unused // read in backend_linux.go
}

// staticVPPChannelError builds the operator error returned when a named-table
// static route under the VPP data plane cannot open a GoVPP API channel.
func staticVPPChannelError(cause error) *opererr.Error {
	return opererr.Wrap(
		cause,
		"static named-table route cannot open VPP channel ("+doctorCodeVPPChannel+")",
		"interface backend is vpp, so static refuses to fall back to the Linux kernel for named-table routes",
		staticVPPChannelFix,
	)
}

// unrecognizedDataPlaneError builds the fail-closed operator error returned
// when a named-table route requests a data plane static does not implement.
func unrecognizedDataPlaneError(dataPlane string) *opererr.Error {
	return opererr.New(
		"static named-table route cannot use unrecognized data plane "+strconv.Quote(dataPlane),
		"named-table static routes follow the configured interface backend, which must be kernel or vpp",
		"set interface backend kernel",
	)
}
