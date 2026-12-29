//go:build ze_bgp

// Design: docs/guide/command-reference.md -- what `ze config validate` refuses
// Related: cmd_validate.go -- runValidation

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestValidateRefusesAPeerNoCommitAccepts validates peers with no remote AS, at each
// place a peer is configured.
//
// VALIDATES: each is one error, with the set command that completes the peer from
// the root, its group and its network instance included.
// PREVENTS: a configuration that validate calls valid and every commit refuses.
func TestValidateRefusesAPeerNoCommitAccepts(t *testing.T) {
	// Network instances are of Linux, and the kernel of this machine is not the subject.
	t.Cleanup(kernelcap.SnapshotForTest())
	kernelcap.ResetForTest()
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	const peer = "peer paris { connection { local ip 192.0.2.1; remote ip 192.0.2.3; } session { family { ipv4/unicast { prefix { maximum 1000 } } } } }"
	for _, tc := range []struct{ name, conf, fix string }{
		{"alone", "bgp { router-id 192.0.2.1; session { asn { local 65000 } } " + peer + " }", "set bgp peer paris session asn remote <value>"},
		{"in a group", "bgp { router-id 192.0.2.1; session { asn { local 65000 } } group transit { " + peer + " } }", "set bgp group transit peer paris session asn remote <value>"},
		{"in a network instance alone", "interface { backend kernel; dummy d0 { } } network { instance red { table 1001; interface [ d0 ]; bgp { router-id 192.0.2.1; session { asn { local 65000 } } " + peer + " } } }", "set network instance red bgp peer paris session asn remote <value>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runValidation(tc.conf, "missing.conf")
			assert.False(t, result.Valid)
			var errors []diagnostic.Diagnostic
			for i := range result.Diagnostics {
				if result.Diagnostics[i].Severity == diagnostic.SeverityError {
					errors = append(errors, result.Diagnostics[i])
				}
			}
			require.Len(t, errors, 1, "%+v", result.Diagnostics)
			assert.Contains(t, errors[0].Message, "peer paris has no session asn remote")
			assert.Equal(t, tc.fix, errors[0].Fix)
		})
	}
}
