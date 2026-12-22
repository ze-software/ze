package cli

import (
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/test/labconfig"
)

// peerScenarioDir holds the scenarios of the lab that runs Teraplane.
const peerScenarioDir = "test/interop/scenarios"

// peerDaemon answers the router other than Ze that reads the scenario file at
// path, under the repository root, and false for every other file. It names
// only a router whose config opens on a root Ze has too: the sweep's own shape
// rule tells the others apart.
func peerDaemon(root, path string) (string, bool) {
	if filepath.Base(path) != labconfig.TeraplaneConfigFile {
		return "", false
	}
	if filepath.Dir(filepath.Dir(filepath.Clean(path))) != filepath.Join(root, filepath.FromSlash(peerScenarioDir)) {
		return "", false
	}
	return "Teraplane", true
}

// TestPeerDaemonNamesOnlyAnotherRoutersFile asks who reads each file.
//
// VALIDATES: the Teraplane file of an interop scenario is Teraplane's, while
// the ze.conf beside it and a file of the same name anywhere else are not.
// PREVENTS: the config sweep leaving out a Ze config.
func TestPeerDaemonNamesOnlyAnotherRoutersFile(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	cases := []struct {
		path string
		want string
	}{
		{"test/interop/scenarios/bgp-ebgp-teraplane/teraplane.conf", "Teraplane"},
		{"test/interop/scenarios/bgp-ebgp-teraplane/ze.conf", ""},
		{"test/interop/scenarios/teraplane.conf", ""},
		{"demos/terminal/lab/teraplane.conf", ""},
	}
	for _, tc := range cases {
		got, ok := peerDaemon(root, filepath.Join(root, filepath.FromSlash(tc.path)))
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("peerDaemon(%q) = %q, %v; want %q", tc.path, got, ok, tc.want)
		}
	}
}
