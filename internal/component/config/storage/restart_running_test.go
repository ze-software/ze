// Design: docs/architecture/storage-backends.md -- the restart record also says that BGP ran.
package storage

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// writeActiveRecord puts record under the active name, as a former run left it.
func writeActiveRecord(t *testing.T, dir string, record *restartMarkerRecord) {
	t.Helper()
	encoded := record.encode()
	require.NoError(t, os.WriteFile(filepath.Join(dir, restartMarkerName), encoded[:], 0o600))
}

// requireRunning checks the active record on disk: running, bound to the live
// tree, with nothing a start could be granted.
func requireRunning(t *testing.T, live Storage, dir string) {
	t.Helper()
	folder, err := os.Open(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, folder.Close()) }()
	record, err := readActiveRestart(folder)
	require.NoError(t, err)
	root, err := recoveryIdentity(storeOf(t, live).tree.root)
	require.NoError(t, err)
	require.Equal(t, restartMarkerRecord{mode: markerRunning, sequence: record.sequence, tree: root}, record)
}

// formerRecords answers one record of each mode that names the tree of live, and
// a cold one, which names none.
func formerRecords(t *testing.T, live Storage) map[string]*restartMarkerRecord {
	t.Helper()
	root, err := recoveryIdentity(storeOf(t, live).tree.root)
	require.NoError(t, err)
	slot, ok := restartTableSlot(networkinstance.DefaultTableID)
	require.True(t, ok)
	records := map[string]*restartMarkerRecord{
		"cold":            {},
		"running":         {mode: markerRunning, tree: root},
		"planned":         {mode: markerLocal, tree: root, restartAt: routesTestStart.Unix()},
		"restored":        {mode: markerRestored, tree: root, restartAt: routesTestStart.Unix()},
		"pending restore": {mode: markerPendingRestore, tree: root, restartAt: routesTestStart.Unix()},
	}
	for _, name := range []string{"planned", "restored", "pending restore"} {
		records[name].tables[slot] = routesTestWindow
		records[name].nameRoutes(routesTestBytes)
	}
	records["restored"].recovery[0] = 1
	records["pending restore"].recovery[0] = 1
	return records
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-13, AC-14 (i): a start
// that reads the record learns whether BGP ran before, separately from the
// grant, and leaves a running record.
// PREVENTS: a restart taken for a first start because its window ended or
// because its consumption could not be saved, and a permission used twice.
func TestConsumeLeavesRecordRunning(t *testing.T) {
	granted := map[uint32]time.Time{
		networkinstance.DefaultTableID: routesTestStart.Add(time.Duration(routesTestWindow) * time.Second),
	}
	for _, tc := range []struct {
		name, record string
		after        time.Duration
		want         RestartGrant
	}{
		{"cold, left by an older ze", "cold", 0, RestartGrant{}},
		{"running", "running", 0, RestartGrant{RanBefore: true}},
		{"planned", "planned", 0, RestartGrant{RanBefore: true, Deadlines: granted, Routes: routesTestBytes}},
		{"planned, expired", "planned", time.Hour, RestartGrant{RanBefore: true}},
		{"restored", "restored", 0, RestartGrant{RanBefore: true, Deadlines: granted, Routes: routesTestBytes}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			live, marker, path := newRoutesStore(t)
			dir := filepath.Dir(path)
			writeActiveRecord(t, dir, formerRecords(t, live)[tc.record])
			require.NoError(t, os.WriteFile(path, routesTestBytes, 0o600))

			got, err := marker.ConsumeRestartMarkerTables(routesTestStart.Add(tc.after))
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			requireRunning(t, live, dir)
			require.NoFileExists(t, path)

			again, err := marker.ConsumeRestartMarkerTables(routesTestStart)
			require.NoError(t, err)
			require.Equal(t, RestartGrant{RanBefore: true}, again)
		})
	}

	t.Run("pending restore stays", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		active := filepath.Join(filepath.Dir(path), restartMarkerName)
		writeActiveRecord(t, filepath.Dir(path), formerRecords(t, live)["pending restore"])
		require.NoError(t, os.WriteFile(path, routesTestBytes, 0o600))
		before, err := os.ReadFile(active)
		require.NoError(t, err)
		got, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, got)
		after, err := os.ReadFile(active)
		require.NoError(t, err)
		require.Equal(t, before, after)
		require.FileExists(t, path)
	})

	t.Run("a publication that fails grants nothing, now or later in the run", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		for range 2 {
			FailNextRestartWriteForTest(t, live)
			got, err := marker.ConsumeRestartMarkerTables(routesTestStart)
			require.ErrorIs(t, err, syscall.EIO)
			require.Equal(t, RestartGrant{RanBefore: true}, got)
			require.NoFileExists(t, path)
		}
		// The planned record is still on disk with an open window.
		got, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, got)
		requireRunning(t, live, filepath.Dir(path))
	})

	t.Run("the reservation finishes a failed consumption", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		FailNextRestartWriteForTest(t, live)
		_, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.ErrorIs(t, err, syscall.EIO)
		require.NoError(t, marker.ReserveRestartMarker())
		requireRunning(t, live, filepath.Dir(path))
	})

	t.Run("nothing can be published beside a record that can be read", func(t *testing.T) {
		_, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		require.NoError(t, os.Remove(filepath.Join(filepath.Dir(path), restartStageName)))
		got, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.Error(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, got)
		require.NoFileExists(t, path)
	})

	t.Run("memory store", func(t *testing.T) {
		mem := CreateMemory()
		t.Cleanup(func() { require.NoError(t, mem.Close()) })
		marker, err := RestartMarkerFor(mem)
		require.NoError(t, err)
		first, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{}, first)
		require.NoError(t, marker.ReserveRestartMarker())
		second, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, second)
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-15 (a), (b), (c): the
// reservation runs at every declaration of a capability, also between an accepted
// restart and the stop, and leaves an intact pair as it is.
// PREVENTS: a planned restart or a restore losing its permission to a declaration,
// and a damaged pair repaired into one that forgets that BGP ran.
func TestReservationNeverReplacesIntactRecord(t *testing.T) {
	for _, name := range []string{"cold", "running", "planned", "restored", "pending restore"} {
		t.Run(name, func(t *testing.T) {
			live, marker, path := newRoutesStore(t)
			dir := filepath.Dir(path)
			writeActiveRecord(t, dir, formerRecords(t, live)[name])
			read := func() [2][]byte {
				var pair [2][]byte
				for i, file := range []string{restartMarkerName, restartStageName} {
					raw, err := os.ReadFile(filepath.Join(dir, file))
					require.NoError(t, err)
					pair[i] = raw
				}
				return pair
			}
			before := read()
			require.NoError(t, marker.ReserveRestartMarker())
			require.Equal(t, before, read())
		})
	}
	for name, damage := range map[string]func(t *testing.T, active string){
		"missing": func(t *testing.T, active string) {
			t.Helper()
			require.NoError(t, os.Remove(active))
		},
		"damaged": func(t *testing.T, active string) {
			t.Helper()
			require.NoError(t, os.Truncate(active, 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			live, marker, path := newRoutesStore(t)
			prepareRoutes(t, marker, routesTestBytes, "")
			damage(t, filepath.Join(filepath.Dir(path), restartMarkerName))
			require.NoError(t, marker.ReserveRestartMarker())
			requireRunning(t, live, filepath.Dir(path))
			require.NoFileExists(t, path)
		})
	}
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-14: the fact that BGP ran
// is durable once the reservation returns, outlives a run that wrote nothing at
// its end, and belongs to one database on one router.
// PREVENTS: a crash taken for a first start, and a backup or a copied database
// that makes another router claim a restart.
func TestUnfinishedRunFactLifecycle(t *testing.T) {
	live, _, path := newRoutesStore(t)
	dir := filepath.Dir(path)
	artifact := filepath.Join(t.TempDir(), "saved.zefs")
	_, err := Backup(live, artifact, false)
	require.NoError(t, err)

	// Two runs end with no word to the store.
	var marker RestartMarkerStorage
	for range 2 {
		require.NoError(t, live.Close())
		live, err = Open(dir)
		require.NoError(t, err)
		marker, err = RestartMarkerFor(live)
		require.NoError(t, err)
		got, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, got)
	}
	require.NoError(t, live.Close())

	recipient := t.TempDir()
	restored, err := RestoreBlob(artifact, recipient)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, restored.Close()) })
	require.NoFileExists(t, filepath.Join(recipient, restartMarkerName))
	marker, err = RestartMarkerFor(restored)
	require.NoError(t, err)
	got, err := marker.ConsumeRestartMarkerTables(routesTestStart)
	require.NoError(t, err)
	require.Equal(t, RestartGrant{}, got)

	// The same files beside another database.
	raw, err := os.ReadFile(filepath.Join(dir, restartMarkerName))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(recipient, restartMarkerName), raw, 0o600))
	got, err = marker.ConsumeRestartMarkerTables(routesTestStart)
	require.ErrorContains(t, err, "another database")
	require.Equal(t, RestartGrant{}, got)
	after, err := os.ReadFile(filepath.Join(recipient, restartMarkerName))
	require.NoError(t, err)
	require.Equal(t, raw, after, "a record of another database is left alone")

	t.Run("a failed creation is returned", func(t *testing.T) {
		fresh := newTreeStorage(t, t.TempDir())
		marker, err := RestartMarkerFor(fresh)
		require.NoError(t, err)
		tree := storeOf(t, fresh).tree
		tree.sync = func(*os.File) error { return syscall.EIO }
		t.Cleanup(func() { tree.sync = nil })
		require.ErrorIs(t, marker.ReserveRestartMarker(), syscall.EIO)
	})
}
