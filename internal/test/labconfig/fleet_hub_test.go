//go:build ze_bgp

// Design: docs/architecture/testing/runner-architecture.md -- browser fleet hub fixture.

package labconfig_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	webtesting "github.com/ze-software/ze/internal/component/web/testing"
	"github.com/ze-software/ze/internal/test/labconfig"
	"github.com/ze-software/ze/pkg/fleet"
)

var fleetHubTestPorts = labconfig.FleetHubPorts{SSH: 10301, Plugin: 10302, Managed: 10303}

// TestFleetHubDeclaresTheDeviceItsConfigDials reads both configurations through
// the production extractor: the hub accepts the client the device dials as.
//
// VALIDATES: one declared client edge-01 with label site=lon, on a listener of
// its own, and a device whose name and secret the hub accepts.
// PREVENTS: a hub and a device that never connect, which a browser case would
// report as a timeout.
func TestFleetHubDeclaresTheDeviceItsConfigDials(t *testing.T) {
	body, err := labconfig.FleetHub(context.Background(), fleetHubTestPorts, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := config.ParseTreeWithYANG(string(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	hub, err := config.ExtractHubConfig(tree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hub.Servers) != 2 {
		t.Fatalf("hub declares %d servers, want the plugin transport and the managed listener", len(hub.Servers))
	}
	// The plugin acceptor binds the first block, so it MUST declare no client.
	if len(hub.Servers[0].Clients) != 0 {
		t.Error("the plugin transport declares a managed client")
	}
	if got := int(hub.Servers[0].Port); got != fleetHubTestPorts.Plugin {
		t.Errorf("plugin port = %d, want %d", got, fleetHubTestPorts.Plugin)
	}
	managed := &hub.Servers[1]
	if got := int(managed.Port); got != fleetHubTestPorts.Managed {
		t.Errorf("managed port = %d, want %d", got, fleetHubTestPorts.Managed)
	}
	if got := managed.ClientLabels[labconfig.FleetDeviceName]["site"]; got != "lon" {
		t.Errorf("label site = %q, want lon", got)
	}

	for name, served := range map[string][]byte{"served": labconfig.FleetDeviceServed(), "boot": labconfig.FleetDeviceBoot()} {
		deviceTree, err := config.ParseTreeWithYANG(string(served), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		device, err := config.ExtractHubConfig(deviceTree)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(device.Clients) != 1 {
			t.Fatalf("%s: the device dials %d hubs, want 1", name, len(device.Clients))
		}
		secret, declared := managed.Clients[device.Clients[0].Name]
		if !declared {
			t.Fatalf("%s: the hub declares no client %q", name, device.Clients[0].Name)
		}
		if secret != device.Clients[0].Secret {
			t.Errorf("%s: the hub and the device hold different secrets", name)
		}
	}
}

// TestFleetDeviceServedVersionIsFixed pins the version hash of the served
// configuration. A browser test states this hash, so a change of the bytes
// MUST change both.
//
// VALIDATES: the served bytes, and that the boot configuration differs, so the
// device applies one and acknowledges it.
// PREVENTS: a port or another value of one run entering the served bytes.
func TestFleetDeviceServedVersionIsFixed(t *testing.T) {
	if got := fleet.VersionHash(labconfig.FleetDeviceServed()); got != "ee39efc45ceaeb27" {
		t.Errorf("version of the served configuration = %s, want ee39efc45ceaeb27", got)
	}
	if fleet.VersionHash(labconfig.FleetDeviceServed()) == fleet.VersionHash(labconfig.FleetDeviceBoot()) {
		t.Error("the device boots on the served configuration, so it has nothing to apply")
	}
}

// TestFleetHubAuthorizationFollowsTheDeclaredUsers checks that only a case with
// option=auth gives the hub an authorization policy.
//
// VALIDATES: no policy without users, a policy with one, and a refused role.
// PREVENTS: the --insecure-web account denied the fleet commands by a policy no
// case declared.
func TestFleetHubAuthorizationFollowsTheDeclaredUsers(t *testing.T) {
	reader := []webtesting.WBAuthUser{{Name: "noc", Password: "reader-fixture", Role: "read-only"}}
	for name, users := range map[string][]webtesting.WBAuthUser{"open": nil, "auth": reader} {
		body, err := labconfig.FleetHub(context.Background(), fleetHubTestPorts, users)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tree, err := config.ParseTreeWithYANG(string(body), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		policy, err := infra.ExtractAuthzStore(tree)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, want := policy != nil, len(users) > 0; got != want {
			t.Errorf("%s: the hub has an authorization policy: %t, want %t", name, got, want)
		}
	}
	unknown := []webtesting.WBAuthUser{{Name: "noc", Password: "reader-fixture", Role: "unsupported"}}
	if _, err := labconfig.FleetHub(context.Background(), fleetHubTestPorts, unknown); err == nil {
		t.Error("an unknown role produced a hub configuration")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := labconfig.FleetHub(ctx, fleetHubTestPorts, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled composition answered %v", err)
	}
}
