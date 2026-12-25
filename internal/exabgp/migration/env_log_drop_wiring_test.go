// Design: docs/architecture/exabgp-bridge.md -- ExaBGP logging compatibility dropped

package migration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-14 -- ze exabgp migrate --env emits unsupported comments for
// ExaBGP [exabgp.log] settings without generating environment/log or system/log
// blocks, while preserving api.ack and api.version migration.
// PREVENTS: Reintroducing ExaBGP log-topic or log-env compatibility mappings.
func TestMigrateEnvDropsExaBGPLogCompatibility(t *testing.T) {
	input := `
[exabgp.log]
packets = true
level = debug
destination = 192.0.2.100:514

[exabgp.api]
ack = false
version = 6
`
	entries, err := ParseExaBGPEnv(input)
	require.NoError(t, err)

	output := MapEnvToZe(entries)

	assert.Contains(t, output, "# log.packets = true -- no longer supported")
	assert.Contains(t, output, "# log.level = debug -- no longer supported")
	assert.Contains(t, output, "# log.destination = 192.0.2.100:514 -- no longer supported")
	assert.NotContains(t, output, "bgp.wire")
	assert.NotContains(t, output, "environment {\n    log {")
	assert.NotContains(t, output, "system {\n    log {")
	assert.Contains(t, output, "ack false;")
	assert.Contains(t, output, "version 6;")
}
