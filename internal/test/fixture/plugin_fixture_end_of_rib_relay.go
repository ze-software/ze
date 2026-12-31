// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures that a .ci drives
// Overview: plugin_fixture_end_of_rib_table.go -- endOfRIBFollowsTable, the driver these scenes are for
// Related: plugin_fixture_gr_restart_defers.go -- grDeferNextHops, the driver that makes the next hops resolvable
package fixture

import (
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	eorTableRIB = "bgp-rib"

	// The two plugins that relay the routes of one neighbor to another.
	eorTableRouteServer = "bgp-rs"
	eorTableReflector   = "bgp-rr"
)

// eorTableRouteServerScene has two route-server clients in two autonomous systems.
func eorTableRouteServerScene(port string) eorTableScene {
	return eorTableScene{
		config:  eorTableRelayConfig(port, eorTableRouteServer, "rs-client true;", 65001, 65002),
		sender:  eorTableRouteServer,
		owner:   eorTableRouteServer,
		firstAS: 65001, secondAS: 65002,
	}
}

// eorTableReflectorScene has two route-reflector clients in the autonomous system of
// Ze, so the first one sends a LOCAL_PREF of 100 (RFC 4271 Section 5.1.5).
func eorTableReflectorScene(port string) eorTableScene {
	return eorTableScene{
		config: eorTableRelayConfig(port, eorTableReflector,
			"route-reflector-client true; cluster-id 10.0.0.1;", 65000, 65000),
		sender:  eorTableReflector,
		owner:   eorTableReflector,
		firstAS: 65000, secondAS: 65000,
		internalAttrs: []byte{0x40, 5, 4, 0, 0, 0, 100},
	}
}

// eorTableRelayConfig answers a configuration in which relay is the only plugin that may
// send an UPDATE to a neighbor. bgp-rib still selects the routes, which
// eorTableAwaitSelected waits for, and bgp-adj-rib-in stores what relay replays. client
// is what makes a session one of relay's clients.
func eorTableRelayConfig(port, relay, client string, firstAS, secondAS int64) string {
	const sendsNoUpdate = " send { message bgp:update { to none; } } }\n"
	var config textbuf.Buffer
	config.Str("system { authentication { user ").Str(resolveRIRUser).Str(" { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; } } }\n")
	config.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	config.Str("bus {\nendpoint rib { internal rib; }\nendpoint gr { internal bgp-gr; }\n")
	config.Str("endpoint ").Str(relay).Str(" { internal ").Str(relay).Str("; }\n")
	config.Str("endpoint bgp-rib { internal bgp-rib;").Str(sendsNoUpdate)
	config.Str("endpoint adj-rib-in { internal bgp-adj-rib-in;").Str(sendsNoUpdate)
	config.Str("endpoint next-hops { external { run \"le test fixture ").Str(grDeferNextHops).Str("\"; } encoding json; }\n}\n")
	config.Str("bgp {\nfilter { import { final accept; } export { final accept; } }\n")
	for _, neighbor := range []struct {
		name, address string
		asn           int64
	}{
		{pipeFirst, roleIncomingSource, firstAS},
		{irrPeerSecond, roleIncomingDest, secondAS},
	} {
		config.Str("peer ").Str(neighbor.name).Str(" {\n")
		config.Str("connection { local { ip 127.0.0.1; port ").Str(port).Str("; } remote { ip ").Str(neighbor.address).Str("; connect false; } }\n")
		config.Str("session { asn { local 65000; remote ").Int(neighbor.asn).Str("; } router-id 1.2.3.4; ").Str(client).Str("\n")
		config.Str("family { ipv4/unicast { prefix { maximum 10000; } } }\n")
		config.Str("capability { graceful-restart { short-lived { restart-time 120; } } } }\n")
		config.Str("behavior { group-updates disable; }\n}\n")
	}
	return config.Str("}\n").String()
}
