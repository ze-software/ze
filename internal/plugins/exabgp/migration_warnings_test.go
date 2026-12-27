// Design: docs/exabgp/exabgp-migration.md -- parser warnings printed on local and daemon migration routes.
// Related: migration_bytes.go -- migrationConfigBytes shared byte producer.

package exabgp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigrationConfigBytesPrintsParserWarnings proves that non-fatal parser
// warnings (such as a nested block inside a freeform node) are surfaced as
// `warning: ...` lines alongside converter warnings on both the local CLI byte
// producer and the daemon `show exabgp migration config` route, and that a
// clean freeform block emits no parser warning.
//
// VALIDATES: AC-7 (parser warnings printed on local and daemon routes, plus
// clean freeform survivor).
// PREVENTS: ParseExaBGPConfig silently discarding parser warnings so operators
// never learn a freeform nested block was skipped during `ze exabgp migrate`.
func TestMigrationConfigBytesPrintsParserWarnings(t *testing.T) {
	const withNestedFreeform = `neighbor 192.0.2.1 {
	router-id 192.0.2.2;
	local-address 192.0.2.2;
	local-as 65001;
	peer-as 65002;
	family {
		ipv4 unicast;
		nested {
			ignored-key 1;
		}
	}
}
`
	const cleanFreeform = `neighbor 192.0.2.1 {
	router-id 192.0.2.2;
	local-address 192.0.2.2;
	local-as 65001;
	peer-as 65002;
	family {
		ipv4 unicast;
	}
}
`

	t.Run("local-route-prints-parser-and-converter-warnings", func(t *testing.T) {
		answer := migrationConfigBytes([]byte(withNestedFreeform), "nested.conf", false, false)
		require.Equal(t, exitOK, answer.Code, answer.Diagnostic)
		assert.Contains(t, answer.Diagnostic, "warning: line 8: freeform 'family' contains nested block 'nested'")
		// Converter warnings (RFC 8212 and bus RIB notices) stay present alongside parser warnings.
		assert.Contains(t, answer.Diagnostic, "warning: bus: added rib { to disable; from enable; }")
		assert.Contains(t, answer.Diagnostic, "RFC 8212")
	})

	t.Run("daemon-route-prints-parser-and-converter-warnings", func(t *testing.T) {
		answer := suppliedMigrationAnswer(t, context.Background(), "config", suppliedMigrationTokens(withNestedFreeform))
		require.Equal(t, exitOK, answer.Code, answer.Diagnostic)
		assert.Contains(t, answer.Diagnostic, "warning: line 8: freeform 'family' contains nested block 'nested'")
		assert.Contains(t, answer.Diagnostic, "warning: bus: added rib { to disable; from enable; }")
		assert.Contains(t, answer.Diagnostic, "RFC 8212")
	})

	t.Run("clean-freeform-emits-no-parser-warning", func(t *testing.T) {
		local := migrationConfigBytes([]byte(cleanFreeform), "clean.conf", false, false)
		require.Equal(t, exitOK, local.Code, local.Diagnostic)
		assert.NotContains(t, local.Diagnostic, "freeform")
		assert.NotContains(t, local.Diagnostic, "nested block")

		remote := suppliedMigrationAnswer(t, context.Background(), "config", suppliedMigrationTokens(cleanFreeform))
		require.Equal(t, exitOK, remote.Code, remote.Diagnostic)
		assert.NotContains(t, remote.Diagnostic, "freeform")
		assert.NotContains(t, remote.Diagnostic, "nested block")
	})
}
