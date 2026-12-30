//go:build ze_bgp && ze_cos && ze_l2tp && ze_as112 && ze_geodns

// Design: docs/architecture/config/syntax.md -- child order in formatted config.
// Related: yang_definers_corpus_test.go -- repository-wide config parity.

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestSharedRootsKeepDefinitionOrder formats reversed declarations through
// the shipped schema and the same formatter the CLI uses.
//
// VALIDATES: owner's children print first in definition order, followed by
// augmented children. The service root prints in its own module's slot.
// PREVENTS: a disappearing child, alphabetic output, or an earlier augment
// taking the owner's slot in a root or list.
func TestSharedRootsKeepDefinitionOrder(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		inOrder []string
	}{
		{
			name: "environment",
			input: `environment {
    bgp { openwait 42; }
    api-server { token sample; }
    backup { directory /var/lib/ze/backups; }
    daemon { user zeuser; }
}`,
			inOrder: []string{"daemon user zeuser", "backup directory /var/lib/ze/backups", "api-server token ", "bgp openwait 42"},
		},
		{
			name: "interface",
			input: `interface {
    ethernet eth0 {
        class-of-service none;
        description uplink;
    }
    backend kernel;
}`,
			inOrder: []string{"backend kernel", "ethernet eth0 {", "description uplink", "class-of-service none"},
		},
		{
			name: "l2tp",
			input: `l2tp {
    shaper broadband;
    auth {
        local { user subscriber { password sample; } }
    }
    max-tunnels 8;
    enabled true;
}`,
			inOrder: []string{"enabled enable", "max-tunnels 8", "auth {", "local {", "shaper broadband"},
		},
		{
			name: "service",
			input: `service {
    geodns { enabled true; }
    as112 { enabled true; }
}
interface { backend kernel; }`,
			inOrder: []string{"interface backend kernel", "service {", "as112 enabled enable", "geodns enabled enable"},
		},
		{
			name: "system",
			input: `system {
    authorization { profile staff { run { default-action allow; } } }
    authentication { user operator { profile [ staff ]; } }
    domain example.net;
    host router;
}`,
			inOrder: []string{"host router", "domain example.net", "authentication {", "authorization {"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			printed, _, err := configFmtBytes("shared-roots.conf", []byte(tc.input))
			require.NoError(t, err)
			remaining := printed
			for _, child := range tc.inOrder {
				_, after, found := strings.Cut(remaining, child)
				require.True(t, found, "expected %q in definition order %v:\n%s", child, tc.inOrder, printed)
				remaining = after
			}
		})
	}
}

// TestSharedRootHelpIsTheOwners checks the exact short help on the schema
// nodes that editor navigation and completion read.
//
// VALIDATES: one root-wide summary per owner and a shared L2TP auth summary.
// PREVENTS: a feature-specific summary taking over a shared container.
func TestSharedRootHelpIsTheOwners(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	cases := []struct {
		path string
		help string
	}{
		{"environment", "Daemon runtime, CLI, and management service environment settings."},
		{"interface", "Network interface configuration."},
		{"l2tp", "L2TPv2 tunnel and subscriber settings (RFC 2661)."},
		{"l2tp/auth", "PPP authentication for L2TP subscriber sessions."},
		{"service", "Network services hosted by Ze."},
		{"system", "System-wide settings for identity, access control, DNS, and host management."},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			node, err := schema.LookupDeclared(tc.path)
			require.NoError(t, err)
			container, ok := node.(*config.ContainerNode)
			require.True(t, ok, "path %q held %T, want a container", tc.path, node)
			require.Equal(t, tc.help, container.ShortHelp)
		})
	}
}
