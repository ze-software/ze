// Design: docs/architecture/storage-backends.md -- a restart belongs to this router's live store.
package bgpconfig

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
)

// armDefaultTable publishes a restart whose default-table window ends at
// expiry. It retains no routes.
func armDefaultTable(t *testing.T, owner storage.RestartMarkerStorage, expiry time.Time) {
	t.Helper()
	routesFailure, err := owner.PrepareRestartMarkerTables(time.Unix(expiry.Unix()-1, 0),
		map[uint32]uint32{networkinstance.DefaultTableID: 1}, nil, "")
	require.NoError(t, err)
	require.NoError(t, routesFailure)
}

// AC-48. A copied legacy data key cannot make a router claim a restart.
// A later local grant sets one restart window and can be consumed just once.
func TestBGPStartupRequiresLocalRestartPermission(t *testing.T) {
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	now := time.Now().Truncate(time.Second)
	expiration := now.Add(time.Hour)
	data := make([]byte, 8)
	binary.BigEndian.PutUint64(data, uint64(expiration.Unix())) //nolint:gosec // A future test timestamp is positive.
	require.NoError(t, store.WriteKey("meta/bgp/gr-marker", data))
	cfg := new(reactor.Config)
	readGRMarker(reactor.New(cfg), store, nil)
	require.True(t, cfg.RestartUntil.IsZero(), "a backup's legacy marker cannot arm the receiving router")
	owner, err := storage.RestartMarkerFor(store)
	require.NoError(t, err)
	require.NoError(t, owner.ReserveRestartMarker())
	armDefaultTable(t, owner, expiration)
	cfg = new(reactor.Config)
	readGRMarker(reactor.New(cfg), store, nil)
	require.Equal(t, expiration.Unix(), cfg.RestartUntil.Unix())
	cfg = new(reactor.Config)
	readGRMarker(reactor.New(cfg), store, nil)
	require.True(t, cfg.RestartUntil.IsZero())
}

// A disabled daemon has no marker precondition. Enabling a peer's GR declaration
// reserves a real pair before the first request. A refused reserve or prepare
// names the failing store, and a subsequent accepted reservation clears the fault.
func TestBGPGRReservationTracksCapabilities(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	dir := t.TempDir()
	store, err := storage.Create(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	caps := []plugin.InjectedCapability{{Code: 64, Value: []byte{0, 120}, PeerAddr: "192.0.2.4", Plugin: "branch-gr"}}
	reserveGRMarker(nil, store)
	require.NoFileExists(t, filepath.Join(dir, "database.gr-state"))
	require.NoError(t, prepareGRMarker(nil, nil, ""))
	require.Error(t, prepareGRMarker(caps, store, ""), "a missing reservation refuses a graceful command")
	// A zero-second advertisement enables GR, so its storage is reserved
	// even though no OPEN can fall within its restart window.
	reserveGRMarker([]plugin.InjectedCapability{{Code: 64, Value: []byte{0, 0}}}, store)
	require.FileExists(t, filepath.Join(dir, "database.gr-state"))
	reserveGRMarker(caps, nil)
	var failed bool
	for _, issue := range report.Warnings() {
		if issue.Code == reactor.CodeDoctorBGPGRMarker {
			failed = true
			require.Equal(t, "ze request plugin restart branch-gr", issue.Fix)
		}
	}
	require.True(t, failed)
	reserveGRMarker(caps, store)
	for _, issue := range report.Warnings() {
		require.NotEqual(t, grReservationSubject, issue.Subject)
	}
	require.FileExists(t, filepath.Join(dir, "database.gr-state"))
	require.Error(t, prepareGRMarker(caps, store, "invalid restore identity"))
	require.NoError(t, prepareGRMarker(caps, store, ""))
	owner, err := storage.RestartMarkerFor(store)
	require.NoError(t, err)
	before := time.Now()
	grant, err := owner.ConsumeRestartMarkerTables(before)
	require.NoError(t, err)
	require.WithinDuration(t, before.Add(120*time.Second), grant.Deadlines[networkinstance.DefaultTableID], 2*time.Second)
}

// Damage to the live record must leave the reactor cold, with a recoverable
// diagnostic on the same path that consumes a valid restart.
func TestBGPGRMarkerDamagedLocalRecordStartsCold(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	dir := t.TempDir()
	store, err := storage.Create(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	owner, err := storage.RestartMarkerFor(store)
	require.NoError(t, err)
	require.NoError(t, owner.ReserveRestartMarker())
	armDefaultTable(t, owner, time.Now().Add(time.Minute))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "database.gr-state"), []byte("broken"), 0o600))
	cfg := new(reactor.Config)
	readGRMarker(reactor.New(cfg), store, nil)
	require.True(t, cfg.RestartUntil.IsZero())
	for _, issue := range report.Errors(0) {
		if issue.Code == reactor.CodeDoctorBGPGRMarker {
			require.Contains(t, issue.Message, "consume")
			require.Equal(t, grStartupFix, issue.Fix)
			return
		}
	}
	t.Fatal("missing startup diagnostic for corrupt local GR marker")
}

// TestBGPGRMarkerVRFOnlyUsesZGR3Tables verifies AC-50 and Phase 14 ZGR3
// preparation: a router running BGP in a named network instance only (no
// top-level `bgp` capability) reserves and prepares its VRF table via
// PrepareRestartMarkerTables without arming table 254.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-50 & ZGR3 multi-instance GR marker.
// PREVENTS: request restart failing or arming table 254 on a BGP-in-VRF-only router.
func TestBGPGRMarkerVRFOnlyUsesZGR3Tables(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	prevReg := networkinstance.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(prevReg) })
	reg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth1"}},
	})
	require.NoError(t, err)
	networkinstance.SetRegistry(reg)

	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	vrfCaps := []plugin.InjectedCapability{
		{NetworkInstance: "red", Code: 64, Value: []byte{0, 90}, PeerAddr: "192.0.2.2", Plugin: "bgp-gr"},
	}
	reserveGRMarker(vrfCaps, store)
	require.NoError(t, prepareGRMarker(vrfCaps, store, ""))

	owner, err := storage.RestartMarkerFor(store)
	require.NoError(t, err)
	now := time.Now()
	grant, err := owner.ConsumeRestartMarkerTables(now)
	require.NoError(t, err)
	require.NotContains(t, grant.Deadlines, networkinstance.DefaultTableID, "table 254 must not be armed for VRF-only GR")
	require.Contains(t, grant.Deadlines, uint32(1001))
	require.WithinDuration(t, now.Add(90*time.Second), grant.Deadlines[1001], 2*time.Second)
}
