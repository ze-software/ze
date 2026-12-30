// Design: docs/architecture/storage-backends.md -- ZGR3 per-table restart marker.
package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// TestRestartMarkerServesEachSet verifies ZGR3 per-table restart deadlines,
// table and restart-time boundaries, unknown-version WARN cold-start, the
// deadline of table 254 beside VRF tables, and atomic staging exchange.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-27 -- ZGR3 stores per-table
// restart windows (0..16781310 seconds) for default table 254 and VRF tables
// 1000..1999 inside the fixed 8192-byte atomic file, rejects out-of-range
// tables and longer restart windows, and cold-starts with a WARN log on unknown
// versions (including ZGR1 and future ZGR4).
// PREVENTS: Cross-VRF restart-window bleed, overflow of the 12-bit RFC 4724
// restart timer, or panicking/honoring an incompatible marker version across
// upgrades.
func TestRestartMarkerServesEachSet(t *testing.T) {
	require.Equal(t, restartVRFTableFirst, iprule.VRFTables.First)
	require.Equal(t, restartVRFTableLast, iprule.VRFTables.Last)

	t.Run("per-table boundaries and atomic exchange", func(t *testing.T) {
		dir := t.TempDir()
		live := newTreeStorage(t, dir)
		marker, err := RestartMarkerFor(live)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())

		activePath := filepath.Join(dir, restartMarkerName)
		stagePath := filepath.Join(dir, restartStageName)
		beforeActive, err := os.Stat(activePath)
		require.NoError(t, err)
		beforeStage, err := os.Stat(stagePath)
		require.NoError(t, err)
		require.Equal(t, int64(restartRecordSize), beforeActive.Size())

		restartAt := time.Unix(1800000000, 0)
		tables := map[uint32]uint32{
			networkinstance.DefaultTableID: 0,                       // explicit zero = no window for default
			1000:                           120,                     // first VRF table
			1999:                           MaxRestartWindowSeconds, // last VRF table, the longest window
		}
		require.NoError(t, armTables(marker, restartAt, tables, ""))

		afterActive, err := os.Stat(activePath)
		require.NoError(t, err)
		afterStage, err := os.Stat(stagePath)
		require.NoError(t, err)
		require.True(t, os.SameFile(beforeStage, afterActive), "atomic publish must exchange staging into active")
		require.True(t, os.SameFile(beforeActive, afterStage), "atomic publish must retain old active as stage")
		require.Equal(t, int64(restartRecordSize), afterActive.Size())

		raw, err := os.ReadFile(activePath)
		require.NoError(t, err)
		require.Len(t, raw, restartRecordSize)
		require.Equal(t, "ZGR3", string(raw[:4]))

		require.NoError(t, live.Close())
		reopened, err := Open(dir)
		require.NoError(t, err)
		defer func() { require.NoError(t, reopened.Close()) }()

		marker, err = RestartMarkerFor(reopened)
		require.NoError(t, err)
		// Consume 10s after restart: tables 1000 and 1999 are active, table 254 (0) is absent.
		got, err := marker.ConsumeRestartMarkerTables(restartAt.Add(10 * time.Second))
		require.NoError(t, err)
		require.Equal(t, map[uint32]time.Time{
			1000: restartAt.Add(120 * time.Second),
			1999: restartAt.Add(time.Duration(MaxRestartWindowSeconds) * time.Second),
		}, got.Deadlines)

		// Second consume grants nothing.
		again, err := marker.ConsumeRestartMarkerTables(restartAt)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, again)
	})

	t.Run("independent expiry per table", func(t *testing.T) {
		dir := t.TempDir()
		live := newTreeStorage(t, dir)
		marker, err := RestartMarkerFor(live)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())

		restartAt := time.Unix(1800000000, 0)
		require.NoError(t, armTables(marker, restartAt, map[uint32]uint32{
			networkinstance.DefaultTableID: 60,
			1000:                           120,
			1999:                           4095,
		}, ""))

		// At +125s, default (60s) and table 1000 (120s) expired; table 1999 (4095s) remains valid.
		got, err := marker.ConsumeRestartMarkerTables(restartAt.Add(125 * time.Second))
		require.NoError(t, err)
		require.Equal(t, map[uint32]time.Time{
			1999: restartAt.Add(4095 * time.Second),
		}, got.Deadlines)
	})

	t.Run("invalid table IDs and restart times refused without mutating disk", func(t *testing.T) {
		dir := t.TempDir()
		live := newTreeStorage(t, dir)
		marker, err := RestartMarkerFor(live)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())

		restartAt := time.Unix(1800000000, 0)
		require.NoError(t, armTables(marker, restartAt, map[uint32]uint32{
			networkinstance.DefaultTableID: 90,
		}, ""))

		for _, badTime := range []uint32{MaxRestartWindowSeconds + 1, math.MaxUint32} {
			err = armTables(marker, restartAt, map[uint32]uint32{1000: badTime}, "")
			require.Error(t, err, "restart time %d must be refused", badTime)
		}
		for _, badTable := range []uint32{0, 253, 255, 999, 2000} {
			err = armTables(marker, restartAt, map[uint32]uint32{badTable: 60}, "")
			require.Error(t, err, "table %d must be refused", badTable)
		}
		err = armTables(marker, time.Unix(0, 0), map[uint32]uint32{254: 60}, "")
		require.Error(t, err, "zero restart timestamp must be refused")

		// Previous valid publication remained intact.
		got, err := marker.ConsumeRestartMarkerTables(restartAt)
		require.NoError(t, err)
		require.Equal(t, map[uint32]time.Time{
			networkinstance.DefaultTableID: restartAt.Add(90 * time.Second),
		}, got.Deadlines)
	})

	t.Run("decode mirror guard refuses on-disk window above the maximum", func(t *testing.T) {
		dir := t.TempDir()
		live := newTreeStorage(t, dir)
		marker, err := RestartMarkerFor(live)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())

		root, err := recoveryIdentity(storeOf(t, live).tree.root)
		require.NoError(t, err)
		rec := restartMarkerRecord{
			mode:      markerLocal,
			sequence:  1,
			tree:      root,
			restartAt: 1800000000,
		}
		rec.tables[1] = MaxRestartWindowSeconds + 1
		encoded := rec.encode()
		require.NoError(t, os.WriteFile(filepath.Join(dir, restartMarkerName), encoded[:], 0o600))

		got, err := marker.ConsumeRestartMarkerTables(time.Unix(1800000000, 0))
		require.ErrorIs(t, err, ErrCorrupt)
		require.Empty(t, got)
	})

	t.Run("unknown versions ZGR1 and ZGR4 log WARN and cold-start", func(t *testing.T) {
		for _, version := range []string{"ZGR1", "ZGR4"} {
			t.Run(version, func(t *testing.T) {
				dir := t.TempDir()
				live := newTreeStorage(t, dir)
				marker, err := RestartMarkerFor(live)
				require.NoError(t, err)
				require.NoError(t, marker.ReserveRestartMarker())

				// Craft a checksum-valid 8192-byte record with an older/future magic.
				var foreign [restartRecordSize]byte
				copy(foreign[:4], version)
				foreign[4] = byte(markerLocal)
				binary.BigEndian.PutUint64(foreign[8:16], 7)
				binary.BigEndian.PutUint64(foreign[32:40], uint64(1800000120))
				sum := sha256.Sum256(foreign[:restartSumOffset])
				copy(foreign[restartSumOffset:], sum[:])
				require.NoError(t, os.WriteFile(filepath.Join(dir, restartMarkerName), foreign[:], 0o600))

				var logBuf bytes.Buffer
				logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
				st := storeOf(t, live)
				deadlines, err := st.consumeRestartMarkerTables(time.Unix(1800000000, 0), logger)
				require.NoError(t, err, "unknown version must cold-start without error")
				require.Empty(t, deadlines, "unknown version must grant no restart deadlines")
				require.Contains(t, logBuf.String(), "level=WARN")
				require.Contains(t, logBuf.String(), version)

				again, err := marker.ConsumeRestartMarkerTables(time.Unix(1800000000, 0))
				require.NoError(t, err)
				require.Empty(t, again)

				// Reservation replaces the foreign pair with a running ZGR3 one.
				require.NoError(t, marker.ReserveRestartMarker())
				raw, err := os.ReadFile(filepath.Join(dir, restartMarkerName))
				require.NoError(t, err)
				require.Equal(t, "ZGR3", string(raw[:4]))
			})
		}
	})

	t.Run("table 254 keeps a deadline of its own beside the VRF tables", func(t *testing.T) {
		dir := t.TempDir()
		live := newTreeStorage(t, dir)
		marker, err := RestartMarkerFor(live)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())

		now := time.Unix(1800000000, 0)
		expiry := now.Add(90 * time.Second)
		require.NoError(t, armTables(marker, now, map[uint32]uint32{networkinstance.DefaultTableID: 90}, ""))
		gotTables, err := marker.ConsumeRestartMarkerTables(now)
		require.NoError(t, err)
		require.Equal(t, map[uint32]time.Time{networkinstance.DefaultTableID: expiry}, gotTables.Deadlines)

		// Armed for VRF table 1000 only: table 254 has no deadline.
		require.NoError(t, armTables(marker, now, map[uint32]uint32{1000: 120}, ""))
		gotDefault, err := marker.ConsumeRestartMarkerTables(now)
		require.NoError(t, err)
		require.True(t, gotDefault.Deadlines[networkinstance.DefaultTableID].IsZero())

		// Armed for both table 254 and VRF table 1000: table 254 has its own deadline.
		require.NoError(t, armTables(marker, now, map[uint32]uint32{
			networkinstance.DefaultTableID: 75,
			1000:                           180,
		}, ""))
		gotDefault, err = marker.ConsumeRestartMarkerTables(now)
		require.NoError(t, err)
		require.Equal(t, now.Add(75*time.Second).Unix(), gotDefault.Deadlines[networkinstance.DefaultTableID].Unix())
	})

	t.Run("atomic staging failure keeps prior ZGR3 tables intact", func(t *testing.T) {
		dir := t.TempDir()
		live := newTreeStorage(t, dir)
		marker, err := RestartMarkerFor(live)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())

		restartAt := time.Unix(1800000000, 0)
		require.NoError(t, armTables(marker, restartAt, map[uint32]uint32{
			networkinstance.DefaultTableID: 120,
			1000:                           240,
		}, ""))

		tree := storeOf(t, live).tree
		tree.restartWriteAt = func(file *os.File, data []byte, offset int64) (int, error) {
			tree.restartWriteAt = nil
			n, writeErr := file.WriteAt(data[:len(data)/2], offset)
			return n, errors.Join(writeErr, syscall.EIO)
		}
		require.ErrorIs(t, armTables(marker, restartAt.Add(time.Minute), map[uint32]uint32{
			1999: 300,
		}, ""), syscall.EIO)

		got, err := marker.ConsumeRestartMarkerTables(restartAt)
		require.NoError(t, err)
		require.Equal(t, map[uint32]time.Time{
			networkinstance.DefaultTableID: restartAt.Add(120 * time.Second),
			1000:                           restartAt.Add(240 * time.Second),
		}, got.Deadlines)
	})

	t.Run("memory store serves per-table deadlines", func(t *testing.T) {
		mem := CreateMemory()
		defer func() { require.NoError(t, mem.Close()) }()
		marker, err := RestartMarkerFor(mem)
		require.NoError(t, err)
		require.NoError(t, marker.ReserveRestartMarker())

		restartAt := time.Unix(1800000000, 0)
		require.NoError(t, armTables(marker, restartAt, map[uint32]uint32{
			networkinstance.DefaultTableID: 60,
			1999:                           4095,
		}, ""))
		got, err := marker.ConsumeRestartMarkerTables(restartAt)
		require.NoError(t, err)
		require.Equal(t, map[uint32]time.Time{
			networkinstance.DefaultTableID: restartAt.Add(60 * time.Second),
			1999:                           restartAt.Add(4095 * time.Second),
		}, got.Deadlines)
		again, err := marker.ConsumeRestartMarkerTables(restartAt)
		require.NoError(t, err)
		require.Equal(t, RestartGrant{RanBefore: true}, again)
	})
}
