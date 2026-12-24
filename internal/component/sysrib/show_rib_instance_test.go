// Design: docs/architecture/rib/unified-locrib.md -- show rib rpf reads the table of the instance a line names
// Related: show_rib_children.go -- nhResolvers.showRIBRPF

package sysrib

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-vrf-4a AC-7: `show network instance red rib rpf` looks the
// address up in the table of red, in both placements of the system RIB, and the
// bare command in the main table. A table with no route answers a miss.
// PREVENTS: the lookup of an instance answered from the main table, which holds
// a route to the same address.
//
// MUTATION: remove `lookup.instance = instance` from routeViewCommandHandler, or
// read `set.main` in place of `set.of(table)` in nhResolvers.showRIBRPF.
func TestShowRIBRPFAnswersInstanceTable(t *testing.T) {
	for name, forked := range map[string]bool{"internal": false, "forked": true} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			t.Cleanup(cancel)
			f := &tablesFixture{set: locrib.NewTableSet(), bus: newTestEventBus(), source: redistevents.RegisterProtocol("static")}
			s := newSysRIB()
			f.client = openTablesSysRIB(t, ctx, f.set, forked, s, f.bus)
			require.NoError(t, f.client.Start(ctx))
			waitForCurrentSysRIB(t, f.client)
			f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "main0"})
			f.insert(t, redTable, "192.0.2.0/25", locrib.Path{Interface: "red0"})
			f.await(t, mainTable, "192.0.2.0/24", overDevice("main0"))
			f.await(t, redTable, "192.0.2.0/25", overDevice("red0"))

			handler := routeViewCommandHandler(ctx, s, f.client)
			for _, tc := range []struct {
				instance sdk.CommandInstance
				prefix   string
			}{
				{sdk.CommandInstance{}, "192.0.2.0/24"},
				{sdk.CommandInstance{Name: "red", TableID: redTable}, "192.0.2.0/25"},
				{sdk.CommandInstance{Name: "blue", TableID: blueTable}, ""},
			} {
				status, data, err := handler(tc.instance, "", cmdShowRIBRPF, rpfWords("ipv4/unicast", "192.0.2.1"), "", nil)
				require.NoError(t, err, "instance %q", tc.instance.Name)
				require.Equal(t, "done", status)
				answer, ok := data.(*rpfAnswer)
				require.True(t, ok, "show rib rpf answered %T", data)
				if tc.prefix == "" {
					assert.False(t, answer.Found, "instance %q", tc.instance.Name)
					assert.Nil(t, answer.MatchedPrefix)
					continue
				}
				require.True(t, answer.Found, "instance %q", tc.instance.Name)
				assert.Equal(t, tc.prefix, answer.MatchedPrefix.String(), "instance %q", tc.instance.Name)
			}
		})
	}
}
