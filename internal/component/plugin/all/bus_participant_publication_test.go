// Design: docs/architecture/config/yang-config-design.md -- participant graft publication.

package all

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// TestEmptyModulePublicationKeepsParticipantTargets checks publication after
// a Stage 1 declaration adds targets but supplies no schema modules.
func TestEmptyModulePublicationKeepsParticipantTargets(t *testing.T) {
	for _, tc := range []struct {
		name              string
		announce          bool
		wantParticipant   bool
		wantSameSchemaSet bool
	}{
		{name: "unchanged targets", wantSameSchemaSet: true},
		{name: "stage 1 added a target", announce: true, wantParticipant: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(configyang.ResetBusParticipantTargetsForTest())
			t.Cleanup(configyang.ResetPublishedModulesForTest())
			before, err := configyang.DefaultLoader()
			require.NoError(t, err)
			beforeTarget := before.ModuleRoot("ze-system-conf").Child("system").Child("conntrack")
			require.True(t, beforeTarget.Valid())
			require.False(t, beforeTarget.Child("bus").Valid())
			if tc.announce {
				configyang.SetBusParticipantTargetsProvider(func() []string { return []string{"/system/conntrack"} })
			}

			require.NoError(t, config.PublishExternalModules(nil))
			after, err := configyang.DefaultLoader()
			require.NoError(t, err)
			afterTarget := after.ModuleRoot("ze-system-conf").Child("system").Child("conntrack")
			require.True(t, afterTarget.Valid())
			assert.Equal(t, tc.wantParticipant, afterTarget.Child("bus").Valid())
			assert.Equal(t, tc.wantSameSchemaSet, before == after)
			assert.False(t, beforeTarget.Child("bus").Valid(), "the old linked value remains read-only")
		})
	}
}
