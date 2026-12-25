//go:build ze_web

// Design: docs/architecture/resolve.md -- web-only mode constructs no outside resolution clients
// Related: service_web.go -- newWebOnlyResolvers, runWebOnly, webOnlyDispatcher
// Related: main_system.go -- cymruOriginAdapter, liveCymruASNResolver

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	resolvecmd "github.com/ze-software/ze/internal/component/resolve/cmd"
	"github.com/ze-software/ze/internal/component/resolve/cymru"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	zeweb "github.com/ze-software/ze/internal/component/web"
)

// VALIDATES: spec-no-built-in-servers AC-31 -- web-only mode builds no IRR,
// PeeringDB, or Team Cymru client; AS decoration returns bare AS numbers with
// zero queries, `| origin` refuses with the zone fix, and `resolve irr` /
// `resolve peeringdb` / `resolve cymru` refuse with their configuration fixes.
// PREVENTS: runWebOnly silently constructing clients against built-in outside servers.
func TestWebOnlyBuildsNoOutsideClient(t *testing.T) {
	res, unwatch := newWebOnlyResolvers()
	t.Cleanup(func() {
		unwatch()
		res.Close()
	})

	assert.Nil(t, res.IRR, "web-only must construct no IRR client")
	assert.Nil(t, res.PeeringDB, "web-only must construct no PeeringDB client")
	assert.Nil(t, res.Cymru, "web-only must construct no Cymru client")

	irrClient, _, _ := res.IRRClient()
	assert.Nil(t, irrClient)
	pdbClient, _, _ := res.PeeringDBClient()
	assert.Nil(t, pdbClient)
	cymruClient, zone := res.CymruClient()
	assert.Nil(t, cymruClient)
	assert.Empty(t, zone)

	// Web ASN decoration shows bare AS numbers with zero queries.
	dec := zeweb.NewASNNameDecoratorFromCymru(liveCymruASNResolver{resolvers: res})
	name, err := dec.Decorate("65001")
	require.NoError(t, err)
	assert.Empty(t, name)

	// | origin refuses cleanly with the exact set fix.
	originErr := (cymruOriginAdapter{resolvers: res}).CheckOrigin()
	require.Error(t, originErr)
	assert.Contains(t, originErr.Error(), "set system asn-lookup zone "+cymru.KnownZone)

	// Daemon commands in web-only mode refuse without contacting any server.
	resolvecmd.SetResolvers(res)
	t.Cleanup(func() { resolvecmd.SetResolvers(nil) })

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(srv.Stop)

	dispatch := webOnlyDispatcher(srv)
	caller := plugin.CallerIdentity{Username: "admin"}

	for _, tc := range []struct {
		cmd     string
		wantFix string
	}{
		{"resolve irr expand AS-EXAMPLE", "set system irr server " + irr.SuggestedWhoisServer},
		{"resolve peeringdb as-set 65001", "set system peeringdb url " + peeringdb.KnownURL},
		{"resolve cymru asn-name 65001", "set system asn-lookup zone " + cymru.KnownZone},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			resp, dispErr := dispatch(t.Context(), caller, tc.cmd)
			require.NoError(t, dispErr)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, tc.wantFix)
		})
	}
}
