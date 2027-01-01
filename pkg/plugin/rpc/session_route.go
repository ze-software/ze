// Design: docs/architecture/config/transaction-protocol.md -- which route a risk check judges, and when it may stay silent
// Related: types.go -- VerifyOrigin and SessionRoute

package rpc

import "strings"

// SessionRouteFor answers the route by which the answers to the committing
// session leave, and whether a risk check of protocol must judge it. protocol is
// the name the protocol registers for its routes, such as "static".
//
// It answers false, and the check stays silent, only when the protocol cannot
// own the route: the commit is local, the origin names neither a route nor a
// remote address, or another protocol owns the route.
//
// An owner nobody could tell is not "another protocol". The answer is then true
// with an empty RouteProtocol, and the check MUST judge the change by the other
// facts it has (the prefix, the egress interface, the next hop, RemoteAddr) as if
// the route were its own. Every other empty field is unknown too, and all of them
// are empty when the hub resolved no route.
//
// Safe for concurrent use. The receiver may be nil.
func (o *VerifyOrigin) SessionRouteFor(protocol string) (SessionRoute, bool) {
	if o == nil {
		return SessionRoute{}, false
	}
	if o.LocalVerified {
		return SessionRoute{}, false
	}
	if o.SessionRoute == nil {
		return SessionRoute{}, strings.TrimSpace(o.RemoteAddr) != ""
	}
	route := *o.SessionRoute
	route.RouteProtocol = strings.TrimSpace(route.RouteProtocol)
	if route.RouteProtocol == "" {
		return route, true
	}
	if !strings.EqualFold(route.RouteProtocol, protocol) {
		return SessionRoute{}, false
	}
	return route, true
}
