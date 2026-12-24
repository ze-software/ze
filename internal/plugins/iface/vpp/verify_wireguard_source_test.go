// Design: docs/architecture/iface/README.md -- unit tests for the VPP WireGuard source address validator
// Related: verify_wireguard_source.go -- verifyWireguardSourceTree

package ifacevpp

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// wireguardPeerTree adds a peer with that endpoint to an entry.
func wireguardPeerTree(entry *config.Tree, name, endpoint string) *config.Tree {
	peer := config.NewTree()
	peer.GetOrCreateContainer("endpoint").Set("ip", endpoint)
	entry.AddListEntry("peer", name, peer)
	return peer
}

// TestVerifyWireguardSource covers the source address of a WireGuard interface
// on VPP, through the validators that a commit runs.
//
// VALIDATES: under backend vpp an interface with no usable source-address, and
// an enabled peer whose endpoint is of the other family, are refused with the
// command that fixes them; the kernel backend needs none.
// PREVENTS: a commit that Ze accepts and whose tunnels never come up, because
// VPP sends their handshakes from 0.0.0.0.
// MUTATION: red when init does not register verifyWireguardSourceTree.
func TestVerifyWireguardSource(t *testing.T) {
	const setSource = "set interface wireguard wg0 source-address "
	tests := []struct {
		name    string
		backend string
		change  func(entry *config.Tree)
		problem string // "" when the config is accepted
		fix     string
	}{
		{"an IPv4 source and endpoint", "vpp", func(e *config.Tree) { wireguardPeerTree(e, "a", "198.51.100.2") }, "", ""},
		{"an IPv4 endpoint in IPv6 form", "vpp", func(e *config.Tree) { wireguardPeerTree(e, "a", "::ffff:198.51.100.2") }, "", ""},
		{"an IPv6 source and endpoint", "vpp", func(e *config.Tree) {
			e.Set("source-address", "2001:db8::1")
			wireguardPeerTree(e, "a", "2001:db8::2")
		}, "", ""},
		{"no source", "vpp", func(e *config.Tree) { e.Delete("source-address") }, "no source-address", setSource},
		{"an inactive source", "vpp", func(e *config.Tree) { e.SetLeafInactive("source-address", true) }, "no source-address", setSource},
		{"no source on the kernel", "kernel", func(e *config.Tree) { e.Delete("source-address") }, "", ""},
		{"the unspecified address", "vpp", func(e *config.Tree) { e.Set("source-address", "0.0.0.0") }, "unspecified", setSource},
		{"a multicast address", "vpp", func(e *config.Tree) { e.Set("source-address", "ff02::1") }, "multicast", setSource},
		{"an IPv4 source in IPv6 form", "vpp", func(e *config.Tree) { e.Set("source-address", "::ffff:192.0.2.1") }, "IPv6 form", setSource},
		{"an endpoint of the other family", "vpp", func(e *config.Tree) {
			wireguardPeerTree(e, "a", "198.51.100.2")
			wireguardPeerTree(e, "b", "2001:db8::2")
		}, "peer b has endpoint 2001:db8::2", "delete interface wireguard wg0 peer b"},
		{"a disabled peer of the other family", "vpp", func(e *config.Tree) {
			wireguardPeerTree(e, "b", "2001:db8::2").Set("disable", "true")
		}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := wireguardCandidateTree(tt.backend, []string{"wg0"}, "true")
			tt.change(tree.GetContainer("interface").GetList("wireguard")["wg0"])
			_, err := config.ValidateCustomSections(tree)
			if tt.problem == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("got %v, want a refusal", err)
			}
			if !strings.Contains(refusal.Problem(), "wireguard wg0") {
				t.Errorf("the problem %q does not name the interface", refusal.Problem())
			}
			if !strings.Contains(refusal.Problem(), tt.problem) {
				t.Errorf("the problem is %q, want %q in it", refusal.Problem(), tt.problem)
			}
			if !strings.HasPrefix(refusal.Fix(), tt.fix) {
				t.Errorf("the fix is %q, want %q", refusal.Fix(), tt.fix)
			}
		})
	}
}
