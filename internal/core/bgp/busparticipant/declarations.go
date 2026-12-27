// Design: docs/architecture/config/yang-config-design.md -- bus participant schema grafts.

// Package busparticipant declares BGP's participant schema paths for the
// runtime registrations and the standalone YANG build.
package busparticipant

import "github.com/ze-software/ze/pkg/plugin/rpc"

// Peers returns the BGP peer and group participant declarations for both the
// default instance (`/bgp/...`) and named network instances
// (`/network/instance/bgp/...`).
func Peers() []rpc.ParticipantNodeDecl {
	const module = "ze-bgp-conf"
	const prefix = "bgp"
	const secondaryIPPath = "/bgp/ip"
	return []rpc.ParticipantNodeDecl{
		{Module: module, Prefix: prefix, SchemaPath: "/bgp:bgp/bgp:group"},
		{Module: module, Prefix: prefix, SchemaPath: "/bgp:bgp/bgp:peer", SecondaryIPPath: secondaryIPPath},
		{Module: module, Prefix: prefix, SchemaPath: "/bgp:bgp/bgp:group/bgp:peer", SecondaryIPPath: secondaryIPPath},
		{Module: module, Prefix: prefix, SchemaPath: "/network-instance:network/network-instance:instance/bgp:bgp/bgp:group"},
		{Module: module, Prefix: prefix, SchemaPath: "/network-instance:network/network-instance:instance/bgp:bgp/bgp:peer", SecondaryIPPath: secondaryIPPath},
		{Module: module, Prefix: prefix, SchemaPath: "/network-instance:network/network-instance:instance/bgp:bgp/bgp:group/bgp:peer", SecondaryIPPath: secondaryIPPath},
	}
}

// RouteServer returns the route-server participant declarations.
func RouteServer() []rpc.ParticipantNodeDecl {
	return []rpc.ParticipantNodeDecl{{
		Module:     "ze-rs-conf",
		Prefix:     "rs",
		SchemaPath: "/bgp:bgp/rs:route-server",
	}}
}
