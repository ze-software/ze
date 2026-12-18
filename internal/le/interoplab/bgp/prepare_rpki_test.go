// Design: docs/architecture/testing/interop.md -- Container Addresses
// Related: prepare.go -- scenarioPeers, the rpki-server peer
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
	_ "github.com/ze-software/ze/internal/le/mock/rpki" // registers the command under test
)

// VALIDATES: the RPKI cache peer of a scenario carrying rpki-server starts a
// command le registers, with the scenario's own arguments after it.
// PREVENTS: a rename of the mock server's command leaving the container's
// command behind: `le test rpki` became `le mock rpki`, the container exited
// with status 2, and rpki-frr failed on a cache Ze had no route to.
//
// The test is external because the mock's package imports this one.
func TestRPKICachePeerRunsARegisteredCommand(t *testing.T) {
	source := t.TempDir()
	for name, content := range map[string]string{
		"ze.conf":     "ospf {\n\trouter-id 172.30.0.2\n}\n",
		"rpki-server": "--port 3323 --valid-asn 65001\n",
	} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prepared, err := bgp.PrepareScenarioForTest(t.TempDir(), t.TempDir(), "fixture", interoplab.PrepareContext{
		Source: interoplab.ScenarioSource{Name: "rpki-fixture", Directory: source},
		Network: interoplab.Network{
			Name: "lab",
			IPv4: netip.MustParsePrefix("172.30.44.0/24"),
			IPv6: netip.MustParsePrefix("fd00:1e:2c::/64"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cleanupErr := prepared.Cleanup(); cleanupErr != nil {
			t.Error(cleanupErr)
		}
	})
	at := slices.IndexFunc(prepared.Peers, func(peer interoplab.PeerConfig) bool { return peer.Name == bgp.PeerRPKIForTest })
	if at < 0 {
		t.Fatalf("no %s peer prepared: %+v", bgp.PeerRPKIForTest, prepared.Peers)
	}
	command := prepared.Peers[at].Command
	flags := slices.IndexFunc(command, func(word string) bool { return strings.HasPrefix(word, "--") })
	if flags < 0 {
		t.Fatalf("the cache command %v carries no flag", command)
	}
	if name := strings.Join(command[:flags], " "); !leroot.Owns(name) {
		t.Errorf("the cache container runs `le %s`, which le does not register", name)
	}
	if got, want := command[flags:], []string{"--bind", "0.0.0.0", "--port", "3323", "--valid-asn", "65001"}; !slices.Equal(got, want) {
		t.Errorf("the cache arguments are %v, want %v", got, want)
	}
}
