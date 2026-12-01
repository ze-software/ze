// Design: docs/architecture/config/yang-config-design.md -- bus participant schema grafts.

// Package busparticipant declares BGP's participant schema paths for the
// runtime registrations and the standalone YANG build.
package busparticipant

import "github.com/ze-software/ze/pkg/plugin/rpc"

// Peers returns the BGP peer and group participant declarations.
func Peers() []rpc.ParticipantNodeDecl {
	const module = "ze-bgp-conf"
	const prefix = "bgp"
	return []rpc.ParticipantNodeDecl{
		{Module: module, Prefix: prefix, SchemaPath: "/bgp:bgp/bgp:group"},
		{Module: module, Prefix: prefix, SchemaPath: "/bgp:bgp/bgp:peer", SecondaryIPPath: "/bgp/ip"},
		{Module: module, Prefix: prefix, SchemaPath: "/bgp:bgp/bgp:group/bgp:peer", SecondaryIPPath: "/bgp/ip"},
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
