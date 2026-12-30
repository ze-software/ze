// Design: docs/architecture/hub-architecture.md -- the retained routes of the named network instances
// Related: register.go -- applyStartupGRMarkers

package plugin

import (
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// restartHandle is a reactor that holds what a start learned and keeps the
// Forwarding State input of each instance it is given.
type restartHandle struct {
	registry.BGPReactorHandle
	start     *retainedroutes.Start
	preserved map[string]bool
}

func (h *restartHandle) RestartStart() *retainedroutes.Start { return h.start }
func (h *restartHandle) SetInstanceRestartMarker(instance string, _ time.Time, preserved bool) {
	h.preserved[instance] = preserved
}

// VALIDATES: AC-17 (a) to (c), (e), (f), AC-9, AC-23 (b), (c): the recorded
// routes of a named instance are put back when BGP is configured, only while its
// device, its name and its table are those of the last run. A route that
// redirects into it, from another instance or from the default table, follows
// it. What is lost is missing in the instance that advertised it.
// PREVENTS: a stale winner over a table the kernel emptied, and a redirect that
// is kept because the redirect itself is still there.
func TestNamedInstanceSeedNeedsItsDeviceAndTable(t *testing.T) {
	const plain, imported, leaked = "198.51.100.0/24", "192.0.2.0/24", "203.0.113.0/24"
	withBGP := func(delay string) map[string]any {
		return map[string]any{"update-delay": map[string]any{"max-delay": delay}}
	}
	config := func(name, table, delay string) map[string]any {
		return map[string]any{
			"plane": map[string]any{},
			"bgp":   withBGP("60"),
			"network": map[string]any{"instance": map[string]any{
				name:    map[string]any{"table": table, "bgp": withBGP(delay)},
				"green": map[string]any{"table": "1002"},
			}},
		}
	}
	both := map[uint32]uint32{ni.DefaultTableID: 120, 1001: 120}
	everything := []string{"1001 " + plain, "1002 " + imported, "254 " + plain, "254 " + leaked}
	intoBlue := []string{" " + leaked, "blue " + plain, "green " + imported}

	for _, tc := range []struct {
		name     string
		start    map[string]any
		windows  map[uint32]uint32
		outlived []string
		put      []string
		missing  []string
		forwards map[string]bool
	}{
		{
			name: "untouched", start: config("blue", "1001", "60"), windows: both, outlived: []string{"blue", "green"},
			put: everything, forwards: map[string]bool{"blue": true},
		},
		{
			name: "device made again", start: config("blue", "1001", "60"), windows: both, outlived: []string{"green"},
			put: []string{"254 " + plain}, missing: intoBlue, forwards: map[string]bool{"blue": false},
		},
		{
			name: "another name", start: config("red", "1001", "60"), windows: both, outlived: []string{"green"},
			put: []string{"254 " + plain}, missing: intoBlue, forwards: map[string]bool{"red": false},
		},
		{
			name: "another table", start: config("blue", "1003", "60"), windows: both, outlived: []string{"green"},
			put: []string{"254 " + plain}, missing: intoBlue, forwards: map[string]bool{},
		},
		{
			name: "the window of blue ended", start: config("blue", "1001", "60"),
			windows: map[uint32]uint32{ni.DefaultTableID: 120}, outlived: []string{"blue", "green"},
			put: everything, forwards: map[string]bool{},
		},
		{
			name: "max-delay 0 in blue", start: config("blue", "1001", "0"), windows: both, outlived: []string{"blue", "green"},
			put: []string{"1002 " + imported, "254 " + plain, "254 " + leaked}, forwards: map[string]bool{"blue": true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(retainedroutes.ReplaceBootIdentityForTest(func() (string, error) { return "one-boot", nil }))
			snapshot := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(snapshot) })
			require.NoError(t, registry.Register(registry.Registration{
				Name: "test-plane", Description: "a forwarding plane that keeps and holds every route",
				RunEngine:   func(net.Conn) int { return 0 },
				CLIHandler:  func([]string) int { return 0 },
				ConfigRoots: []string{"plane"}, ProgramsFIB: true,
				ForwardingStateFamilies: []family.Family{family.IPv4Unicast, family.IPv6Unicast},
				PreservesForwardingState: func(tree map[string]any) bool {
					_, written := tree["plane"]
					return written
				},
				HoldsForwardingState: func(routes []registry.ForwardingRoute) ([]bool, error) {
					return slices.Repeat([]bool{true}, len(routes)), nil
				},
			}))
			t.Cleanup(registry.SetRuntimeLoadedPlugins(func() []string { return []string{"test-plane"} }))
			t.Cleanup(ni.RegisterInstanceForwardingPreserved(func(instance string) bool { return slices.Contains(tc.outlived, instance) }))

			// The stop: one route of each kind, recorded from tables of its own.
			before := locrib.NewTableSet()
			insert := func(table uint32, prefix string, path locrib.Path) {
				rib, err := before.Table(table)
				require.NoError(t, err)
				path.Source, path.IsBGP = retainedroutes.Source, true
				rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(prefix), path)
			}
			gateway := netip.MustParseAddr("192.0.2.1")
			insert(ni.DefaultTableID, plain, locrib.Path{NextHop: gateway})
			insert(ni.DefaultTableID, leaked, locrib.Path{NextHopTableID: 1001})
			insert(1001, plain, locrib.Path{NextHop: gateway})
			insert(1002, imported, locrib.Path{NextHopTableID: 1001, Instance: 3})
			raw, err := retainedroutes.Record(config("blue", "1001", "60"), before)
			require.NoError(t, err)
			store := storage.CreateMemory()
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			owner, err := storage.RestartMarkerFor(store)
			require.NoError(t, err)
			require.NoError(t, owner.ReserveRestartMarker())
			failure, err := owner.PrepareRestartMarkerTables(time.Now(), tc.windows, raw, "")
			require.NoError(t, err)
			require.NoError(t, failure)

			// The start.
			stop := retainedroutes.BeforeStart(registry.BeforeStartInput{Config: tc.start, Store: store})
			t.Cleanup(stop)
			handle := &restartHandle{start: retainedroutes.TakeStart(), preserved: make(map[string]bool)}
			require.NotNil(t, handle.start)
			assert.Equal(t, []string{"254 " + plain}, putBackPrefixes(), "a route that needs a named instance waits for BGP's configuration")
			assert.Empty(t, handle.start.Missing())

			instances := collectStartupInstanceTables(tc.start, nil)
			applyStartupGRMarkers(handle, instances)
			assert.Equal(t, tc.put, putBackPrefixes())
			var missing []string
			for _, prefix := range handle.start.Missing() {
				missing = append(missing, prefix.Instance+" "+prefix.Prefix.String())
			}
			slices.Sort(missing)
			assert.Equal(t, tc.missing, missing)
			assert.Equal(t, tc.forwards, handle.preserved)
		})
	}
}

// putBackPrefixes answers the table and the prefix of each stale candidate in
// the Loc-RIBs of the process.
func putBackPrefixes() []string {
	var found []string
	for _, rib := range locrib.DefaultTables().Tables() {
		rib.Iterate(family.IPv4Unicast, func(prefix netip.Prefix, group locrib.PathGroup) bool {
			for i := range group.Paths {
				if group.Paths[i].Stale {
					found = append(found, tableName(rib.TableID())+" "+prefix.String())
				}
			}
			return true
		})
	}
	slices.Sort(found)
	return found
}

func tableName(table uint32) string {
	return map[uint32]string{ni.DefaultTableID: "254", 1001: "1001", 1002: "1002", 1003: "1003"}[table]
}
