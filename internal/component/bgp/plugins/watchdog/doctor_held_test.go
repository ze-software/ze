// Design: docs/architecture/doctor-and-health-checks.md -- what the bgp-watchdog-routes finding says of the peer Ze does not start
// Related: doctor.go -- watchdogRouteConfigFindings, peerHeldText
// Related: config.go -- peerUpdateLayers, removeCopyText, removeRouteText

package watchdog

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
)

// VALIDATES: a duplicate or unknown-family finding ends with the peer Ze does
// not start and the update block that holds the copy to remove, for a route
// written at the bgp level, in a group and in a peer. The peers named are the
// peers BGP leaves down. An unreadable NLRI, which holds no peer, does not
// say that.
// PREVENTS: a finding that names a copy the operator must keep, and a finding
// that calls a peer down when the whole configuration is refused.
func TestDoctorWatchdogFindingNamesTheHeldPeerAndTheCopy(t *testing.T) {
	const (
		prefix = "198.51.100.0/24"
		remote = `"connection":{"remote":{"ip":"` + heldPeerAddr + `"}}`
	)
	route := heldBlock("ipv4/unicast", prefix)
	unknown := heldBlock("bogus/unicast", prefix)

	for name, tt := range map[string]struct {
		bgp  string
		ends []string
	}{
		"duplicate in the peer": {
			bgp:  `"peer":{"edge":{` + remote + `,"update":{"u1":` + route + `,"u2":` + route + `}}}`,
			ends: []string{"Ze does not start peer edge: remove one copy of that route from the update block of bgp peer edge, and commit."},
		},
		"peer repeats the bgp level": {
			bgp:  `"update":{"u1":` + route + `},"peer":{"edge":{` + remote + `,"update":{"u1":` + route + `}}}`,
			ends: []string{"Ze does not start peer edge: remove one copy of that route from the update block of bgp peer edge, and commit."},
		},
		"group repeats the bgp level": {
			bgp:  `"update":{"u1":` + route + `},"group":{"transit":{"update":{"u1":` + route + `},"peer":{"edge":{` + remote + `}}}}`,
			ends: []string{"Ze does not start peer edge: remove one copy of that route from the update block of bgp group transit, and commit."},
		},
		"unknown family at the bgp level reaches both peers": {
			bgp: `"update":{"u1":` + unknown + `},"peer":{"core":{"connection":{"remote":{"ip":"10.0.0.1"}}},"edge":{` + remote + `}}`,
			ends: []string{
				"Ze does not start peer core: remove that route from the update block at the bgp level, and commit.",
				"Ze does not start peer edge: remove that route from the update block at the bgp level, and commit.",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := `{"bgp":{` + tt.bgp + `}}`
			subtree, ok := configjson.ParseBGPSubtree(data)
			require.True(t, ok)

			findings := watchdogRouteConfigFindings(subtree)
			require.Len(t, findings, len(tt.ends))
			cfg, err := readWatchdogConfig(data)
			require.NoError(t, err)
			require.Len(t, cfg.held, len(tt.ends))
			for i, end := range tt.ends {
				assert.Truef(t, strings.HasSuffix(findings[i].Message, ". "+end), "message %q must end with %q", findings[i].Message, end)
				assert.Contains(t, end, "Ze does not start peer "+cfg.held[i].name+":")
				assert.Equal(t, codeDoctorBGPWatchdogRouteDropped, findings[i].Code)
				assert.Equal(t, fixConfigValidate, findings[i].Fix)
			}
		})
	}

	t.Run("unreadable NLRI holds no peer", func(t *testing.T) {
		subtree, ok := configjson.ParseBGPSubtree(`{"bgp":{"peer":{"edge":{` + remote +
			`,"update":{"u1":` + heldBlock("ipv4/unicast", "not-a-prefix") + `}}}}}`)
		require.True(t, ok)
		findings := watchdogRouteConfigFindings(subtree)
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Message, "has invalid NLRI")
		assert.NotContains(t, findings[0].Message, "Ze does not start")
	})
}
