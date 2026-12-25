// Design: docs/architecture/config/environment.md -- automatic CLI flag derivation and collision checks

package env

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-2 -- CLIFlagName derives canonical GNU --<kebab> flags and
// MustRegister panics on derived CLI flag collisions or reserved flag collisions.
// PREVENTS: Two EnvEntry keys silently claiming one CLI flag or shadowing --help.
func TestCLIFlagDerivationCollisionPanics(t *testing.T) {
	assert.Equal(t, "--config-dir", CLIFlagName("ze.config.dir"))
	assert.Equal(t, "--config-file", CLIFlagName("ze.config.file"))
	assert.Equal(t, "--log-source-address", CLIFlagName("ze.log.source-address"))
	assert.Equal(t, "--exabgp-api-ack", CLIFlagName("exabgp.api.ack"))
	assert.Empty(t, CLIFlagName("ze.log.<subsystem>"))

	const (
		keyA      = "ze.test.wiring.flag.alpha"
		keyB      = "ze.test.wiring.flag.beta"
		keyHelp   = "ze.test.wiring.flag.reserved"
		sharedArg = "--test-wiring-shared"
	)

	t.Cleanup(func() {
		for _, k := range []string{keyA, keyB, keyHelp} {
			if e, ok := registered[k]; ok {
				for _, f := range entryCLIFlags(e) {
					delete(cliFlags, f)
				}
			}
			delete(registered, k)
			delete(spellings, normalize(k))
		}
	})

	MustRegister(EnvEntry{
		Key:         keyA,
		Type:        TypeString,
		Description: "Phase 1 wiring test key A",
		CLIAliases:  []string{sharedArg},
	})

	require.Panics(t, func() {
		MustRegister(EnvEntry{
			Key:         keyB,
			Type:        TypeString,
			Description: "Phase 1 wiring test key B colliding via CLIAliases",
			CLIAliases:  []string{sharedArg},
		})
	}, "MustRegister must panic when two distinct entries claim the same CLI flag")

	require.Panics(t, func() {
		MustRegister(EnvEntry{
			Key:         keyHelp,
			Type:        TypeString,
			Description: "Phase 1 wiring test key colliding with reserved --help",
			CLIAliases:  []string{"--help"},
		})
	}, "MustRegister must panic when an entry collides with a reserved universal flag")
}
