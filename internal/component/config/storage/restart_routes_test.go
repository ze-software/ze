// Design: docs/architecture/storage-backends.md -- retained routes follow the restart marker.
package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

const routesTestWindow uint32 = 120

var (
	routesTestStart = time.Unix(1800000000, 0)
	routesTestBytes = []byte("opaque retained routes of every table")
)

// prepareRoutes arms one restart of the default table that names routes.
func prepareRoutes(t *testing.T, marker RestartMarkerStorage, routes []byte, recoveryID string) {
	t.Helper()
	routesFailure, err := marker.PrepareRestartMarkerTables(routesTestStart, map[uint32]uint32{
		networkinstance.DefaultTableID: routesTestWindow,
	}, routes, recoveryID)
	require.NoError(t, err)
	require.NoError(t, routesFailure)
}

// newRoutesStore opens a live tree whose restart pair is reserved. It answers
// the store, its marker owner and the path of the retained-routes file.
func newRoutesStore(t *testing.T) (Storage, RestartMarkerStorage, string) {
	t.Helper()
	dir := t.TempDir()
	live := newTreeStorage(t, dir)
	marker, err := RestartMarkerFor(live)
	require.NoError(t, err)
	require.NoError(t, marker.ReserveRestartMarker())
	return live, marker, filepath.Join(dir, restartRoutesName)
}

func requireDefaultGrant(t *testing.T, grant RestartGrant) {
	t.Helper()
	require.Equal(t, map[uint32]time.Time{
		networkinstance.DefaultTableID: routesTestStart.Add(time.Duration(routesTestWindow) * time.Second),
	}, grant.Deadlines)
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-7 and AC-8 -- the
// retained routes come back once, whole, with a grant of this tree, and
// follow the marker through a restore.
// PREVENTS: routes of another run, another tree or a damaged file reaching BGP,
// and a routes file that outlives the record that named it.
func TestRestartRoutesFollowMarker(t *testing.T) {
	t.Run("returned once with the grant", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")

		info, err := os.Stat(path)
		require.NoError(t, err)
		require.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), restartMarkerName))
		require.NoError(t, err)
		digest := sha256.Sum256(routesTestBytes)
		require.Equal(t, digest[:], raw[4076:4108])
		require.Equal(t, uint64(len(routesTestBytes)), binary.BigEndian.Uint64(raw[4108:4116]))
		keys, err := live.ListKeys("")
		require.NoError(t, err)
		require.NotContains(t, keys, restartRoutesName)
		require.NotEmpty(t, StoreOwnedPath(filepath.Dir(path), path))

		require.NoError(t, live.Close())
		reopened, err := Open(filepath.Dir(path))
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, reopened.Close()) })
		marker, err = RestartMarkerFor(reopened)
		require.NoError(t, err)
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		requireDefaultGrant(t, grant)
		require.NoError(t, grant.RoutesFailure)
		require.Equal(t, routesTestBytes, grant.Routes)
		require.NoFileExists(t, path)

		again, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, again)
	})

	t.Run("returned until the longest window ends", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			after  time.Duration
			routes []byte
		}{
			{"one window left", 90 * time.Second, routesTestBytes},
			{"every window ended", 120 * time.Second, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, marker, path := newRoutesStore(t)
				routesFailure, err := marker.PrepareRestartMarkerTables(routesTestStart, map[uint32]uint32{
					networkinstance.DefaultTableID: 60,
					1000:                           120,
				}, routesTestBytes, "")
				require.NoError(t, err)
				require.NoError(t, routesFailure)
				grant, err := marker.ConsumeRestartMarkerTables(routesTestStart.Add(tc.after))
				require.NoError(t, err)
				require.NotContains(t, grant.Deadlines, networkinstance.DefaultTableID)
				require.Equal(t, tc.routes, grant.Routes)
				require.NoError(t, grant.RoutesFailure)
				require.NoFileExists(t, path)
			})
		}
	})

	// Boundary: the recorded length is the exact length of the file.
	t.Run("damaged or untrusted file", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			damage func(t *testing.T, path string)
			want   error
		}{
			{"one byte short", func(t *testing.T, path string) {
				require.NoError(t, os.Truncate(path, int64(len(routesTestBytes)-1)))
			}, ErrCorrupt},
			{"one byte long", func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(path, append(bytes.Clone(routesTestBytes), 0), 0o600))
			}, ErrCorrupt},
			{"altered", func(t *testing.T, path string) {
				altered := bytes.Clone(routesTestBytes)
				altered[0] ^= 1
				require.NoError(t, os.WriteFile(path, altered, 0o600))
			}, ErrCorrupt},
			{"missing", func(t *testing.T, path string) {
				require.NoError(t, os.Remove(path))
			}, fs.ErrNotExist},
			{"readable by others", func(t *testing.T, path string) {
				require.NoError(t, os.Chmod(path, 0o644))
			}, ErrPermissions},
			{"second link", func(t *testing.T, path string) {
				require.NoError(t, os.Link(path, filepath.Join(filepath.Dir(path), "other")))
			}, ErrPermissions},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, marker, path := newRoutesStore(t)
				prepareRoutes(t, marker, routesTestBytes, "")
				tc.damage(t, path)
				grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
				require.NoError(t, err, "the restart grant does not depend on its routes")
				requireDefaultGrant(t, grant)
				require.Nil(t, grant.Routes)
				require.ErrorIs(t, grant.RoutesFailure, tc.want)
				require.NoFileExists(t, path)
			})
		}
	})

	t.Run("another tree", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		require.NoError(t, live.Close())
		dir := filepath.Dir(path)
		require.NoError(t, os.Rename(filepath.Join(dir, treeName), filepath.Join(dir, "previous")))
		require.NoError(t, os.Mkdir(filepath.Join(dir, treeName), 0o700))
		other, err := Open(dir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, other.Close()) })
		marker, err = RestartMarkerFor(other)
		require.NoError(t, err)
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.ErrorContains(t, err, "another database")
		require.Equal(t, RestartGrant{}, grant)
		require.NoFileExists(t, path)
	})

	t.Run("file that no record names", func(t *testing.T) {
		consume := func(marker RestartMarkerStorage) error {
			grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
			if grant.Routes != nil {
				return errors.New("a file that no record names was returned")
			}
			return errors.Join(err, grant.RoutesFailure)
		}
		for _, tc := range []struct {
			name     string
			reserved bool
			use      func(marker RestartMarkerStorage) error
		}{
			{"consumed running record", true, consume},
			{"consumed missing pair", false, consume},
			{"reserved again", true, RestartMarkerStorage.ReserveRestartMarker},
			{"reserved first", false, RestartMarkerStorage.ReserveRestartMarker},
			{"prepared without routes", true, func(marker RestartMarkerStorage) error {
				return armTables(marker, routesTestStart, map[uint32]uint32{networkinstance.DefaultTableID: 60}, "")
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				marker, err := RestartMarkerFor(newTreeStorage(t, dir))
				require.NoError(t, err)
				if tc.reserved {
					require.NoError(t, marker.ReserveRestartMarker())
				}
				path := filepath.Join(dir, restartRoutesName)
				require.NoError(t, os.WriteFile(path, routesTestBytes, 0o600))
				require.NoError(t, tc.use(marker))
				require.NoFileExists(t, path)
			})
		}
	})

	t.Run("reservation keeps a planned restart whole", func(t *testing.T) {
		_, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		require.NoError(t, marker.ReserveRestartMarker())
		require.FileExists(t, path)
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		requireDefaultGrant(t, grant)
		require.Equal(t, routesTestBytes, grant.Routes)
	})

	t.Run("failed routes write still publishes the marker", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, []byte("routes of an earlier preparation"), "")
		tree := storeOf(t, live).tree
		tree.sync = func(file *os.File) error {
			if strings.HasPrefix(filepath.Base(file.Name()), stagePrefix) {
				return syscall.ENOSPC
			}
			return file.Sync()
		}
		routesFailure, err := marker.PrepareRestartMarkerTables(routesTestStart, map[uint32]uint32{
			networkinstance.DefaultTableID: routesTestWindow,
		}, routesTestBytes, "")
		tree.sync = nil
		require.NoError(t, err)
		require.ErrorIs(t, routesFailure, syscall.ENOSPC)
		require.NoFileExists(t, path)
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		requireDefaultGrant(t, grant)
		require.Nil(t, grant.Routes)
		require.NoError(t, grant.RoutesFailure, "the record names no file")
	})

	t.Run("refused marker leaves no file", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		FailNextRestartWriteForTest(t, live)
		_, err := marker.PrepareRestartMarkerTables(routesTestStart, map[uint32]uint32{
			networkinstance.DefaultTableID: routesTestWindow,
		}, routesTestBytes, "")
		require.ErrorIs(t, err, syscall.EIO)
		require.NoFileExists(t, path)
	})

	t.Run("consumption that cannot be saved", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		FailNextRestartWriteForTest(t, live)
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.ErrorIs(t, err, syscall.EIO)
		require.Equal(t, RestartGrant{RanBefore: true}, grant)
		require.NoFileExists(t, path)
	})

	t.Run("accepted restore keeps them", func(t *testing.T) {
		source, dir, artifact := daemonRecoveryFixture(t)
		owner, err := NewDaemonRecovery(source)
		require.NoError(t, err)
		marker, err := RestartMarkerFor(owner.Borrow())
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())
		_, err = RecoveryFor(owner.Borrow()).StagePath(t.Context(), artifact, func(id string) error {
			prepareRoutes(t, marker, routesTestBytes, id)
			return nil
		})
		require.NoError(t, err)
		before, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, before, "the old tree used routes bound to a restore")
		require.FileExists(t, filepath.Join(dir, restartRoutesName), "a pending restore keeps its routes")

		closed, err := owner.Close()
		require.NoError(t, err)
		require.NoError(t, closed.Apply())
		restored, err := Open(dir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, restored.Close()) })
		marker, err = RestartMarkerFor(restored)
		require.NoError(t, err)
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		requireDefaultGrant(t, grant)
		require.Equal(t, routesTestBytes, grant.Routes)
		require.NoFileExists(t, filepath.Join(dir, restartRoutesName))
	})

	t.Run("independent replacement discards them", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		require.NoError(t, live.Close())
		replaced, err := ReplacePopulated(filepath.Dir(path), func(s Storage) error {
			return s.WriteKey("file/active/ze.conf", []byte("new"))
		})
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, replaced.Close()) })
		require.NoFileExists(t, path)
	})

	t.Run("backup omits them", func(t *testing.T) {
		live, marker, _ := newRoutesStore(t)
		prepareRoutes(t, marker, routesTestBytes, "")
		artifact := filepath.Join(t.TempDir(), "saved.zefs")
		_, err := Backup(live, artifact, false)
		require.NoError(t, err)
		saved, err := os.ReadFile(artifact)
		require.NoError(t, err)
		require.False(t, bytes.Contains(saved, routesTestBytes), "the backup carries the retained routes")
		recipient := t.TempDir()
		target, err := RestoreBlob(artifact, recipient)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, target.Close()) })
		require.NoFileExists(t, filepath.Join(recipient, restartRoutesName))
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, routesTestBytes, grant.Routes, "the donor keeps its own routes")
	})

	t.Run("memory store", func(t *testing.T) {
		mem := CreateMemory()
		t.Cleanup(func() { require.NoError(t, mem.Close()) })
		marker, err := RestartMarkerFor(mem)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())
		routes := bytes.Clone(routesTestBytes)
		prepareRoutes(t, marker, routes, "")
		routes[0] ^= 1
		grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		requireDefaultGrant(t, grant)
		require.Equal(t, routesTestBytes, grant.Routes, "the store keeps its own copy")
		again, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, again)
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-21 (a) and (b) -- each
// table carries a window of up to 16,781,310 seconds, in a record that keeps
// both inodes allocated in advance.
// PREVENTS: a long window cut to 16 bits, and a record of 8192 bytes losing
// the marker on a full disk.
func TestRestartRecordCarriesLongWindows(t *testing.T) {
	const windowMax uint32 = 16_781_310
	require.Equal(t, windowMax, MaxRestartWindowSeconds)

	t.Run("largest window", func(t *testing.T) {
		live, marker, path := newRoutesStore(t)
		dir := filepath.Dir(path)
		stageBefore, err := os.Stat(filepath.Join(dir, restartStageName))
		require.NoError(t, err)
		require.NoError(t, armTables(marker, routesTestStart, map[uint32]uint32{
			networkinstance.DefaultTableID: windowMax,
			1999:                           windowMax,
		}, ""))
		active, err := os.Stat(filepath.Join(dir, restartMarkerName))
		require.NoError(t, err)
		require.True(t, os.SameFile(stageBefore, active), "publication must reuse the allocated inode")
		require.Equal(t, int64(8192), active.Size())
		raw, err := os.ReadFile(filepath.Join(dir, restartMarkerName))
		require.NoError(t, err)
		require.Equal(t, "ZGR3", string(raw[:4]))
		require.Equal(t, windowMax, binary.BigEndian.Uint32(raw[72:76]))
		require.Equal(t, windowMax, binary.BigEndian.Uint32(raw[4072:4076]))
		require.Equal(t, make([]byte, 8160-4076), raw[4076:8160], "no routes file is named")

		require.NoError(t, live.Close())
		reopened, err := Open(dir)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, reopened.Close()) })
		marker, err = RestartMarkerFor(reopened)
		require.NoError(t, err)
		deadline := routesTestStart.Add(time.Duration(windowMax) * time.Second)
		grant, err := marker.ConsumeRestartMarkerTables(deadline.Add(-time.Second))
		require.NoError(t, err)
		require.Equal(t, map[uint32]time.Time{
			networkinstance.DefaultTableID: deadline,
			1999:                           deadline,
		}, grant.Deadlines)
	})

	for name, tableID := range map[string]uint32{
		"one second more in the default table": networkinstance.DefaultTableID,
		"one second more in the last table":    1999,
	} {
		t.Run(name, func(t *testing.T) {
			live, marker, path := newRoutesStore(t)
			prepareRoutes(t, marker, routesTestBytes, "")
			require.Error(t, armTables(marker, routesTestStart, map[uint32]uint32{tableID: windowMax + 1}, ""))
			grant, err := marker.ConsumeRestartMarkerTables(routesTestStart)
			require.NoError(t, err)
			requireDefaultGrant(t, grant)
			require.Equal(t, routesTestBytes, grant.Routes, "a refused preparation changed the earlier one")

			root, err := recoveryIdentity(storeOf(t, live).tree.root)
			require.NoError(t, err)
			record := restartMarkerRecord{mode: markerLocal, tree: root, restartAt: routesTestStart.Unix()}
			slot, ok := restartTableSlot(tableID)
			require.True(t, ok)
			record.tables[slot] = windowMax + 1
			encoded := record.encode()
			require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(path), restartMarkerName), encoded[:], 0o600))
			grant, err = marker.ConsumeRestartMarkerTables(routesTestStart)
			require.ErrorIs(t, err, ErrCorrupt)
			require.Equal(t, RestartGrant{}, grant)
		})
	}

	t.Run("inconsistent file name", func(t *testing.T) {
		for name, change := range map[string]func(*restartMarkerRecord){
			"length without digest": func(r *restartMarkerRecord) { r.routesLength = 1 },
			"digest without length": func(r *restartMarkerRecord) { r.routesDigest[0] = 1 },
			"cold record": func(r *restartMarkerRecord) {
				*r = restartMarkerRecord{routesLength: 1}
				r.routesDigest[0] = 1
			},
		} {
			t.Run(name, func(t *testing.T) {
				live, marker, path := newRoutesStore(t)
				root, err := recoveryIdentity(storeOf(t, live).tree.root)
				require.NoError(t, err)
				record := restartMarkerRecord{mode: markerLocal, tree: root, restartAt: routesTestStart.Unix()}
				change(&record)
				encoded := record.encode()
				require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(path), restartMarkerName), encoded[:], 0o600))
				_, err = marker.ConsumeRestartMarkerTables(routesTestStart)
				require.ErrorIs(t, err, ErrCorrupt)
			})
		}
	})
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-21 (c) and (d) -- the
// version is judged before the size, so an intact record of another version is
// reported as that, starts cold, and is replaced by the next reservation.
// PREVENTS: a ZGR2 record of 4096 bytes reported as damage to repair.
func TestOtherRecordVersionStartsColdAndIsReplaced(t *testing.T) {
	foreign := func(version string, size int) []byte {
		data := make([]byte, size)
		copy(data, version)
		data[4] = byte(markerLocal)
		binary.BigEndian.PutUint64(data[32:40], uint64(routesTestStart.Unix()))
		sum := sha256.Sum256(data[:size-sha256.Size])
		copy(data[size-sha256.Size:], sum[:])
		return data
	}
	for _, tc := range []struct {
		name, version string
		size          int
	}{
		{"ZGR2", "ZGR2", 4096},
		{"later version", "ZGR4", 8192},
		{"later and longer version", "ZGR4", 12288},
	} {
		t.Run(tc.name, func(t *testing.T) {
			live, marker, path := newRoutesStore(t)
			dir := filepath.Dir(path)
			for _, name := range []string{restartMarkerName, restartStageName} {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), foreign(tc.version, tc.size), 0o600))
			}
			require.NoError(t, os.WriteFile(path, routesTestBytes, 0o600))

			var logged bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn}))
			grant, err := storeOf(t, live).consumeRestartMarkerTables(routesTestStart, log)
			require.NoError(t, err)
			require.Equal(t, RestartGrant{}, grant)
			require.Contains(t, logged.String(), "level=WARN")
			require.Contains(t, logged.String(), "code=doctor-store-integrity")
			require.Contains(t, logged.String(), "version="+tc.version)
			require.NoFileExists(t, path)

			require.NoError(t, marker.ReserveRestartMarker())
			for _, name := range []string{restartMarkerName, restartStageName} {
				raw, err := os.ReadFile(filepath.Join(dir, name))
				require.NoError(t, err)
				require.Len(t, raw, 8192)
				require.Equal(t, "ZGR3", string(raw[:4]))
			}
			prepareRoutes(t, marker, routesTestBytes, "")
			grant, err = marker.ConsumeRestartMarkerTables(routesTestStart)
			require.NoError(t, err)
			requireDefaultGrant(t, grant)
			require.Equal(t, routesTestBytes, grant.Routes)
		})
	}

	t.Run("altered record is damage", func(t *testing.T) {
		_, marker, path := newRoutesStore(t)
		data := foreign("ZGR2", 4096)
		data[100] ^= 1
		require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(path), restartMarkerName), data, 0o600))
		_, err := marker.ConsumeRestartMarkerTables(routesTestStart)
		require.ErrorIs(t, err, ErrCorrupt)
	})
}
