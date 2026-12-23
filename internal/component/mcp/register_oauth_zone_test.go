// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: register_oauth_zone.go -- the registration this file judges

package mcp

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/mcp/yang"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the authorization server of MCP: a URL whose address names
// a member of a named instance is refused with the path an operator types, the
// feature and the fix. The zone of another interface, an address with no zone, a
// host name, another auth-mode and a config with no MCP block are accepted.
// PREVENTS: an MCP server that never starts, because the keys of its
// authorization server are on a link of another routing table.
//
// MUTATION: remove the registration, and "member" is accepted. Remove the
// comparison with AuthOAuth, and "another mode" is refused.
func TestAuthorizationServerZone(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}

	const leaf = "environment mcp oauth authorization-server"
	const oauth = "set environment mcp auth-mode oauth\n"
	for _, tc := range []struct {
		name, lines string
		refused     bool
	}{
		{"member", oauth + "set " + leaf + " https://[fe80::1%25eth0]:8443/issuer", true},
		{"another interface", oauth + "set " + leaf + " https://[fe80::1%25eth2]:8443/issuer", false},
		{"no zone", oauth + "set " + leaf + " https://[2001:db8::1]/issuer", false},
		{"host name", oauth + "set " + leaf + " https://login.example.net/issuer", false},
		{"another mode", "set environment mcp auth-mode secret-list\nset " + leaf + " https://[fe80::1%25eth0]/issuer", false},
		{"no server", oauth, false},
		{"no section", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.NewSetParser(schema).Parse(tc.lines)
			if err != nil {
				t.Fatalf("parse %s: %v", tc.lines, err)
			}
			root := tree.ToPluginMap()
			root["interface"] = map[string]any{"ethernet": map[string]any{
				"eth0": map[string]any{}, "eth2": map[string]any{},
			}}
			err = ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("got %v, want an operator refusal", err)
			}
			if want := leaf + `: interface "eth0" belongs to network instance red`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "a link-local connection to the authorization server of MCP works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
}
