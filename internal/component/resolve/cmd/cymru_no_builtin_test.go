// Design: docs/architecture/resolve.md -- daemon resolve cymru refuses when system asn-lookup zone is absent
// Related: resolve.go -- handleCymruASNName, ASNameNotConfigured

package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/resolve"
	"github.com/ze-software/ze/internal/component/resolve/cymru"
)

// VALIDATES: spec-no-built-in-servers AC-22 -- resolve cymru asn-name refuses
// with the exact `set system asn-lookup zone asn.cymru.com` fix when no zone
// is configured.
// PREVENTS: daemon resolve cymru contacting Team Cymru or omitting the fix.
func TestResolveCymruRefusesWithoutZone(t *testing.T) {
	saved := resolvers
	t.Cleanup(func() { SetResolvers(saved) })

	for _, tc := range []struct {
		name string
		res  *resolve.Resolvers
	}{
		{"nil resolvers", nil},
		{"zero resolvers", &resolve.Resolvers{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SetResolvers(tc.res)
			resp, err := handleCymruASNName(nil, commandtest.Args("65001"))
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, ASNameNotConfigured)
			assert.Contains(t, resp.Error, "set system asn-lookup zone "+cymru.KnownZone)
		})
	}
}
