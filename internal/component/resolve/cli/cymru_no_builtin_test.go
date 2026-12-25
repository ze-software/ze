// Design: docs/architecture/resolve.md -- offline ze resolve cymru requires --zone
// Related: cmd_cymru.go -- cmdCymru

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// VALIDATES: spec-no-built-in-servers AC-11 -- offline ze resolve cymru refuses
// when --zone is omitted and prints the exact runnable command with --zone asn.cymru.com.
// PREVENTS: offline ze resolve cymru silently querying asn.cymru.com.
func TestCmdCymruRequiresZone(t *testing.T) {
	code, stdout, stderr := captureRun("cymru", "--dns-server", "192.0.2.53", "asn-name", "65001")
	assert.Equal(t, exitError, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "--zone is required")
	assert.Contains(t, stderr, "ze resolve cymru --zone asn.cymru.com --dns-server 192.0.2.53 asn-name 65001")
}

// VALIDATES: spec-no-built-in-servers AC-11 -- top-level `ze resolve --help`
// examples name explicit --zone, --url, and --server flags so every example
// in the help text is runnable without built-in servers.
// PREVENTS: `ze resolve --help` printing stale examples that fail when pasted.
func TestResolveHelpExamplesNameExplicitServers(t *testing.T) {
	code, _, stderr := captureRun("--help")
	assert.Equal(t, exitOK, code)
	assert.Contains(t, stderr, "ze resolve cymru --zone asn.cymru.com --dns-server 8.8.8.8 asn-name 13335")
	assert.Contains(t, stderr, "ze resolve peeringdb --url https://www.peeringdb.com max-prefix 13335")
	assert.Contains(t, stderr, "ze resolve irr --server whois.radb.net as-set AS-CLOUDFLARE")
}
