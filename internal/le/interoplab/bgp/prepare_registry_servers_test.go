// Design: docs/architecture/testing/interop.md -- the IRR and PeeringDB servers Ze asks.
// Related: prepare_registry_servers.go -- addRegistryServers
package bgp_test

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/bgp"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	_ "github.com/ze-software/ze/internal/le/mock/irr"       // registers a command under test
	_ "github.com/ze-software/ze/internal/le/mock/peeringdb" // registers a command under test
)

func prepareRegistryFixture(t *testing.T, files map[string]string) (interoplab.PreparedScenario, error) {
	t.Helper()
	source := t.TempDir()
	files["ze.conf"] = "ospf {\n\trouter-id 172.30.0.2\n}\n"
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return bgp.PrepareScenarioForTest(t.TempDir(), t.TempDir(), "fixture", interoplab.PrepareContext{
		Source: interoplab.ScenarioSource{Name: "registry-fixture", Directory: source},
		Network: interoplab.Network{
			Name: "lab",
			IPv4: netip.MustParsePrefix("172.30.44.0/24"),
			IPv6: netip.MustParsePrefix("fd00:1e:2c::/64"),
		},
	})
}

// VALIDATES: irr-server and peeringdb-server each start a command le registers,
// reachable from Ze's container and listening before Ze starts.
// PREVENTS: a renamed mock, or one that answers on loopback alone, failing a
// scenario as an unreachable registry.
func TestRegistryServersRunRegisteredCommands(t *testing.T) {
	prepared, err := prepareRegistryFixture(t, map[string]string{"irr-server": "--port 4343\n", "peeringdb-server": "--port 4344\n"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cleanupErr := prepared.Cleanup(); cleanupErr != nil {
			t.Error(cleanupErr)
		}
	})
	index := func(name string) int {
		return slices.IndexFunc(prepared.Peers, func(peer interoplab.PeerConfig) bool { return peer.Name == name })
	}
	for _, server := range []struct {
		name, port string
		host       uint8
	}{{bgp.PeerIRRForTest, "4343", 16}, {bgp.PeerPeeringDBForTest, "4344", 17}} {
		at := index(server.name)
		if at < 0 {
			t.Fatalf("no %s peer prepared: %+v", server.name, prepared.Peers)
		}
		if at > index("ze") {
			t.Errorf("%s starts after Ze", server.name)
		}
		peer := prepared.Peers[at]
		if peer.Host != server.host {
			t.Errorf("%s is host %d, want %d", server.name, peer.Host, server.host)
		}
		if name := strings.Join(peer.Command[:2], " "); !leroot.Owns(name) {
			t.Errorf("the container runs `le %s`, which le does not register", name)
		}
		if want := []string{"--bind", "0.0.0.0", "--port", server.port}; !slices.Equal(peer.Command[2:], want) {
			t.Errorf("%s arguments are %v, want %v", server.name, peer.Command[2:], want)
		}
		if peer.Ready == nil {
			t.Fatalf("%s has no readiness probe", server.name)
		}
		if want := []string{":" + server.port + " "}; !slices.Equal(peer.Ready.Contains, want) {
			t.Errorf("%s is ready on %q, want %q", server.name, peer.Ready.Contains, want)
		}
	}
}

// VALIDATES: a server file that names no port is refused.
// PREVENTS: a mock on a random port that Ze's configuration cannot name.
func TestRegistryServersNeedAPort(t *testing.T) {
	for _, arguments := range []string{"--delay-first 1s\n", "--port\n"} {
		if _, err := prepareRegistryFixture(t, map[string]string{"irr-server": arguments}); err == nil {
			t.Errorf("irr-server %q was accepted", arguments)
		}
	}
}
