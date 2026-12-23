// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: register_server_zone.go -- the registration this file judges

package ntp

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the NTP client: a server address that names a member of a
// named instance is refused with the path an operator types, the feature and the
// fix, also for a server that is not the first and for an address in brackets,
// which the client accepts. The server name is quoted when a command needs it.
// The zone of another interface, an address with no zone, a host name, a disabled
// client and a config with no NTP block are accepted.
// PREVENTS: a router whose clock is never synchronized, because its queries leave
// by another routing table.
//
// MUTATION: remove the registration, and every refused row is accepted. Return
// after the first server, and "second server" is accepted. Write server.Key
// without QuoteCommandWord, and "quoted name" has another path. Remove the check
// of enabled, and "disabled" is refused.
func TestServerZone(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}

	const enabled = "set environment ntp enabled true\n"
	const server = "set environment ntp server "
	for _, tc := range []struct{ name, lines, path string }{
		{"member", enabled + server + "a address fe80::1%eth0", "environment ntp server a address"},
		{"second server", enabled + server + "a address 192.0.2.1\n" + server + "b address fe80::1%eth0", "environment ntp server b address"},
		{"brackets", enabled + server + `a address "[fe80::1%eth0]"`, "environment ntp server a address"},
		{"quoted name", enabled + server + `"clock one" address fe80::1%eth0`, `environment ntp server "clock one" address`},
		{"another interface", enabled + server + "a address fe80::1%eth2", ""},
		{"no zone", enabled + server + "a address 2001:db8::1", ""},
		{"host name", enabled + server + "a address ntp.example.net", ""},
		{"disabled", "set environment ntp enabled false\n" + server + "a address fe80::1%eth0", ""},
		{"no server", enabled, ""},
		{"no section", "", ""},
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
			if tc.path == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("got %v, want an operator refusal", err)
			}
			if want := tc.path + `: interface "eth0" belongs to network instance red`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "a link-local connection to an NTP server works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
}
