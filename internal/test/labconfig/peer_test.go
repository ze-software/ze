package labconfig

import (
	"path/filepath"
	"testing"
)

// TestPeerDaemonNamesOnlyAnotherRoutersFile asks who reads each file.
//
// VALIDATES: the Teraplane file of an interop scenario is Teraplane's, while
// the ze.conf beside it and a file of the same name anywhere else are not.
// PREVENTS: the config sweep leaving out a Ze config.
func TestPeerDaemonNamesOnlyAnotherRoutersFile(t *testing.T) {
	root := filepath.Join("..", "..", "..")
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
		got, ok := PeerDaemon(root, filepath.Join(root, filepath.FromSlash(tc.path)))
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("PeerDaemon(%q) = %q, %v; want %q", tc.path, got, ok, tc.want)
		}
	}
}
