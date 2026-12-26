// Design: docs/architecture/gtsm.md -- doctor check and kernel data-plane feature registration
// Design: ai/patterns/registration.md -- Doctor Check Registry
// Overview: doctor.go -- the check this file installs, and the seam the reactor fills
//
// This package is called by the BGP reactor rather than discovered through
// the component registry, so it registers its readiness check and its
// standalone data-plane feature declaration directly from init(). A refusal is
// a programmer error in the table beside the call, and the daemon must not
// start short of what it declares.

package gtsm

import (
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// gtsmTTLLeaves lists the BGP connection ttl leaves that program GTSM kernel
// state when nonzero, in deterministic evaluation order.
var gtsmTTLLeaves = [...]string{"max", "set", "min"}

func init() {
	if err := diagnostic.RegisterDoctorCheck(kernelStateDoctorCheck()); err != nil {
		panic("BUG: gtsm: doctor check registration failed: " + err.Error())
	}
	if err := registry.RegisterDataPlaneFeature(registry.DataPlaneFeature{
		Name:       filterOwner,
		ConfigPath: "bgp",
		Why:        "GTSM programs Linux kernel host routes and a kernel nftables drop table",
		Planes:     []string{"kernel"},
		InUseKind:  registry.DataPlaneInUsePredicate,
		InUse:      gtsmDataPlaneInUse,
		DisablePaths: []string{
			"bgp/peer[*]/connection/ttl",
			"bgp/group[*]/connection/ttl",
			"bgp/group[*]/peer[*]/connection/ttl",
			"network/instance[*]/bgp/peer[*]/connection/ttl",
			"network/instance[*]/bgp/group[*]/connection/ttl",
			"network/instance[*]/bgp/group[*]/peer[*]/connection/ttl",
		},
	}); err != nil {
		panic("BUG: gtsm: data-plane feature registration failed: " + err.Error())
	}
}

// gtsmDataPlaneInUse reports whether any BGP peer or peer group in tree enables
// GTSM (`ttl max` > 0, `ttl min` > 0, or `ttl set` == 255), which is the exact
// condition under which gtsmPeerOf and gtsm.SetPeers write Linux kernel host
// routes or the ze_gtsm nftables table. Ordinary eBGP TTL values such as
// `ttl { set 1; }` or `ttl { set 2; }` only set IP_TTL/IPV6_UNICAST_HOPS on
// the BGP socket and program no kernel GTSM state.
func gtsmDataPlaneInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	if use := gtsmInBGPMap("bgp ", configvalue.Section("bgp", tree)); use.InUse {
		return use
	}
	netSection := configvalue.Section(networkinstance.ConfigRoot, tree)
	if netSection == nil {
		return registry.DataPlaneFeatureUse{}
	}
	for _, entry := range configvalue.ListEntries(netSection[networkinstance.InstanceListKey]) {
		bgpSection := configvalue.Section("bgp", entry.Fields)
		if bgpSection == nil {
			continue
		}
		var prefix textbuf.Buffer
		prefix.Str("network instance ").Str(entry.Key).Str(" bgp ")
		if use := gtsmInBGPMap(prefix.String(), bgpSection); use.InUse {
			return use
		}
	}
	return registry.DataPlaneFeatureUse{}
}

func gtsmInBGPMap(basePrefix string, bgpSection map[string]any) registry.DataPlaneFeatureUse {
	if bgpSection == nil {
		return registry.DataPlaneFeatureUse{}
	}
	for _, peer := range configvalue.ListEntries(bgpSection["peer"]) {
		if leaf, ok := gtsmTTLLeaf(peer.Fields); ok {
			return gtsmFeatureUse(basePrefix+"peer ", peer.Key, "", leaf)
		}
	}
	for _, group := range configvalue.ListEntries(bgpSection["group"]) {
		if leaf, ok := gtsmTTLLeaf(group.Fields); ok {
			return gtsmFeatureUse(basePrefix+"group ", group.Key, "", leaf)
		}
		for _, peer := range configvalue.ListEntries(group.Fields["peer"]) {
			if leaf, ok := gtsmTTLLeaf(peer.Fields); ok {
				return gtsmFeatureUse(basePrefix+"group ", group.Key, peer.Key, leaf)
			}
		}
	}
	return registry.DataPlaneFeatureUse{}
}

// gtsmTTLLeaf reports the first leaf among max, set, min under scope's
// connection/ttl container that activates GTSM kernel state: nonzero max or
// min, or set == 255 (RFC 5082 Section 3, matching reactor gtsmPeerOf).
func gtsmTTLLeaf(scope map[string]any) (string, bool) {
	conn, ok := scope["connection"].(map[string]any)
	if !ok {
		return "", false
	}
	ttl, ok := conn["ttl"].(map[string]any)
	if !ok {
		return "", false
	}
	for _, leaf := range gtsmTTLLeaves {
		raw, present := ttl[leaf]
		if !present {
			continue
		}
		value, valid := configvalue.Int(raw)
		if !valid {
			continue
		}
		if leaf == "set" {
			if value == 255 {
				return leaf, true
			}
			continue
		}
		if value > 0 {
			return leaf, true
		}
	}
	return "", false
}

// gtsmFeatureUse formats the operator config path and delete fix for a nonzero
// BGP ttl leaf.
func gtsmFeatureUse(prefix, owner, member, leaf string) registry.DataPlaneFeatureUse {
	var tb textbuf.Buffer
	tb.Str(prefix).Str(owner)
	if member != "" {
		tb.Str(" peer ").Str(member)
	}
	tb.Str(" connection ttl ").Str(leaf)
	path := tb.String()

	tb.Reset()
	tb.Str("delete ").Str(path)
	return registry.DataPlaneFeatureUse{
		InUse:      true,
		ConfigPath: path,
		SecondFix:  tb.String(),
	}
}
