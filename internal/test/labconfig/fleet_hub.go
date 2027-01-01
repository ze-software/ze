// Design: docs/architecture/testing/runner-architecture.md -- browser fleet hub fixture.
// Related: web_auth.go -- webAuthConfig, the identities of a case with option=auth

package labconfig

import (
	"context"

	webtesting "github.com/ze-software/ze/internal/component/web/testing"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// FleetHubName is the instance name of the browser fleet hub.
	FleetHubName = "fleet-hub"
	// FleetDeviceName is the one client that hub declares, and the instance
	// name of the managed ze that runs beside it.
	FleetDeviceName = "edge-01"

	fleetDeviceSecret    = "fleet-hub-browser-test-device-secret-01" // #nosec G101 -- a fixture secret two test daemons agree on, reachable only inside one browser case.
	fleetHubSecret       = "fleet-hub-browser-test-fleet-secret-001" // #nosec G101 -- a fixture secret of one test daemon, reachable only inside one browser case.
	fleetHubPluginSecret = "fleet-hub-browser-test-plugin-secret-01" // #nosec G101 -- a fixture secret of one test daemon, reachable only inside one browser case.
)

// The router-ids that tell the device's two configurations apart.
const (
	fleetDeviceBootRouterID          = "1.1.1.1"
	fleetDeviceServedRouterID        = "2.2.2.2"
	fleetDeviceServedUpdatedRouterID = "2.2.2.3"
)

// FleetHubPorts are the loopback ports the fleet hub listens on beside its web
// port. Each one MUST be distinct: the plugin acceptor binds the first server
// block of the hub and the managed listener the second.
type FleetHubPorts struct {
	SSH     int
	Plugin  int
	Managed int
}

// FleetHub renders the configuration of the browser fleet hub: SSH for the
// harness's own queries, the plugin transport, and one managed listener that
// declares FleetDeviceName with the label site=lon. users are the identities of
// option=auth. With none, the hub has no authorization policy, so the account
// of --insecure-web may read the fleet commands.
func FleetHub(ctx context.Context, ports FleetHubPorts, users []webtesting.WBAuthUser) ([]byte, error) {
	identities, err := webAuthConfig(ctx, users)
	if err != nil {
		return nil, err
	}
	var body textbuf.Buffer
	body.Str("environment {\n    ssh {\n        enabled true\n        server main {\n")
	body.Str("            ip 127.0.0.1;\n            port ").Int(int64(ports.SSH)).Str(";\n        }\n    }\n}\n")
	body.Str("bus {\n    hub {\n")
	body.Str("        server local { ip 127.0.0.1; port ").Int(int64(ports.Plugin)).
		Str("; secret \"").Str(fleetHubPluginSecret).Str("\"; }\n")
	body.Str("        server remote-fleet { ip 127.0.0.1; port ").Int(int64(ports.Managed)).
		Str("; secret \"").Str(fleetHubSecret).Str("\";\n")
	body.Str("            client ").Str(FleetDeviceName).Str(" { secret \"").Str(fleetDeviceSecret).
		Str("\"; label site { value lon; } }\n")
	body.Str("        }\n    }\n}\n")
	body.Str("bgp {\n    session { asn { local 65000; } }\n    router-id 10.0.0.1\n}\n")
	return append(identities, body.String()...), nil
}

// FleetDeviceServed is the configuration the hub serves its device. Its bytes
// are the same in every run, so a browser test can state the version hash the
// fleet pages show for it. The port it names is therefore a fixed one nothing
// listens on: the harness gives the device the hub's real address through
// ze.managed.server, which replaces the address of every configuration the
// device applies.
func FleetDeviceServed() []byte { return fleetDeviceConfig(fleetDeviceServedRouterID) }

// FleetDeviceServedUpdated is a subsequent revision of edge-01's configuration
// used to trigger a live config-push task on an already running fleet hub.
func FleetDeviceServedUpdated() []byte { return fleetDeviceConfig(fleetDeviceServedUpdatedRouterID) }

// FleetDeviceServedInvalid is an invalid configuration that the hub serves to
// edge-01 so the device refuses verification and opens a config-rejected alarm.
func FleetDeviceServedInvalid() []byte { return fleetDeviceConfig("not-an-ip") }

// FleetDeviceServedWithRelay answers a served device configuration for edge-01
// granting command relay under the built-in read-only profile without BGP.
func FleetDeviceServedWithRelay() []byte {
	var body textbuf.Buffer
	body.Str("bus {\n    hub {\n        client ").Str(FleetDeviceName).
		Str(" { address 127.0.0.1; port 1791; secret \"").Str(fleetDeviceSecret).
		Str("\"; source-address auto; relay-profile read-only; }\n    }\n}\n")
	return []byte(body.String())
}

// FleetDeviceBoot is the configuration the device starts on. It differs from
// the served one, so the device has a configuration to apply and acknowledge.
func FleetDeviceBoot() []byte { return fleetDeviceConfig(fleetDeviceBootRouterID) }

func fleetDeviceConfig(routerID string) []byte {
	var body textbuf.Buffer
	body.Str("bus {\n    hub {\n        client ").Str(FleetDeviceName).
		Str(" { address 127.0.0.1; port 1791; secret \"").Str(fleetDeviceSecret).
		Str("\"; source-address auto; }\n    }\n}\n")
	body.Str("bgp {\n    router-id ").Str(routerID).Str("\n    session { asn { local 65000; } }\n}\n")
	return []byte(body.String())
}
