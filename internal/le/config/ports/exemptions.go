// Design: docs/architecture/le-tooling.md -- the listener default check
// Overview: portdefaults.go -- the check these entries excuse a leaf from

package configports

import "strings"

// exemptionsFile is where an exemption is written, as a finding names it.
const exemptionsFile = "internal/le/config/ports/exemptions.go"

// exemption excuses one endpoint leaf of one service from having a schema
// default. Reason says why the service states none.
type exemption struct {
	Service string
	Leaf    string
	Reason  string
}

// shippedExemptions holds the leaves that have no default on purpose. An entry
// that excuses nothing is refused, so it cannot outlive its reason.
var shippedExemptions = []exemption{
	{"bus-hub", leafIP, "the operator names the address the plugin transport is reachable on: " +
		"extractHubServerConfig (internal/component/config/loader_extract.go) reads it as written and completes nothing"},
	{"bus-hub", leafPort, "the operator names the port each hub block listens on, and two blocks need two ports: " +
		"extractHubServerConfig (internal/component/config/loader_extract.go) reads it as written and completes nothing"},
	{"service-dns-resolver-listener", leafIP, "the resolver answers only on a LAN or loopback address the operator names: " +
		"parseListener (internal/plugins/dnsresolver/config.go) refuses an entry with no ip"},
	{"wireguard", leafIP, "the list carries listen-port and no ip leaf: the kernel binds the port on 0.0.0.0 and ::"},
	{"wireguard", leafPort, "an interface with no listen-port gets an ephemeral port from the kernel: " +
		"buildWireguardConfig (internal/plugins/iface/netlink/wireguard_linux.go) sends a port only when one is set"},
}

// excusing answers the index of the first entry that excuses the leaf, or -1
// when none does. An entry with no reason excuses nothing.
func excusing(exemptions []exemption, service, leaf string) int {
	for i, one := range exemptions {
		if strings.TrimSpace(one.Reason) == "" {
			continue
		}
		if one.Service != service {
			continue
		}
		if one.Leaf == leaf {
			return i
		}
	}
	return -1
}

// refusedExemptions answers a finding for each entry the check did not use:
// one that gives no reason, and one that no longer matches a missing default.
func refusedExemptions(exemptions []exemption, used map[int]bool) []Drift {
	var drifts []Drift
	for i, one := range exemptions {
		if used[i] {
			continue
		}
		drift := Drift{Service: one.Service, Leaf: one.Leaf, YANGPort: noPort, File: exemptionsFile}
		if strings.TrimSpace(one.Reason) == "" {
			drift.Reason = ReasonUnreasoned
			drift.Detail = "the exemption gives no reason, so nobody can judge it later; write why the leaf has no default, or remove the entry"
		} else {
			drift.Reason = ReasonStaleExemption
			drift.Detail = "the exemption excuses nothing: the leaf has a default, the schema has no such service, or an earlier entry covers it; remove the entry"
		}
		drifts = append(drifts, drift)
	}
	return drifts
}
