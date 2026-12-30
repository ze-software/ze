package grmarker

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// testStore keeps the real live-directory owner alongside its path. Damaging
// its private record exercises the same integrity checks as daemon startup.
type testStore struct {
	storage.RestartMarkerStorage
	store storage.Storage
	dir   string
}

func newUnreservedStore(t *testing.T) testStore {
	t.Helper()
	dir := t.TempDir()
	source, err := storage.Create(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, source.Close()) })
	owner, err := storage.RestartMarkerFor(source)
	require.NoError(t, err)
	return testStore{owner, source, dir}
}

func newTestStore(t *testing.T) testStore {
	t.Helper()
	store := newUnreservedStore(t)
	require.NoError(t, store.ReserveRestartMarker())
	return store
}

// PrepareRestartMarker publishes a default-table window which ends at expiry,
// with no retained routes.
func (s testStore) PrepareRestartMarker(expiry time.Time, recoveryID string) error {
	routesFailure, err := s.PrepareRestartMarkerTables(time.Unix(expiry.Unix()-1, 0),
		map[uint32]uint32{networkinstance.DefaultTableID: 1}, nil, recoveryID)
	return errors.Join(err, routesFailure)
}

// ConsumeRestartMarker answers the default table's deadline, zero when it has none.
func (s testStore) ConsumeRestartMarker(now time.Time) (time.Time, error) {
	grant, err := s.ConsumeRestartMarkerTables(now)
	return grant.Deadlines[networkinstance.DefaultTableID], errors.Join(err, grant.RoutesFailure)
}

func (s testStore) requireMissingFiles(t *testing.T) {
	t.Helper()
	for _, name := range []string{"database.gr-state", "database.gr-stage", "database.gr-routes"} {
		_, err := os.Lstat(filepath.Join(s.dir, name))
		require.ErrorIs(t, err, fs.ErrNotExist, name)
	}
}

// makeGRCapValue returns a 2-byte GR capability value with the given restart-time.
// R-bit is 0.
func makeGRCapValue(restartTime int) []byte {
	return []byte{byte(restartTime >> 8), byte(restartTime & 0xFF)}
}

// --- Phase 1: Marker read/write ---

// VALIDATES: A local restart grant carries the exact expiry through durable publication.
// PREVENTS: Exporting a portable key that grants another router restart authority.
func TestWriteGRMarker(t *testing.T) {
	store := newTestStore(t)
	expiry := time.Now().Add(120 * time.Second)

	require.NoError(t, store.PrepareRestartMarker(expiry, ""))
	_, keyErr := store.store.ReadKey("meta/bgp/gr-marker")
	require.ErrorIs(t, keyErr, fs.ErrNotExist)
	got, err := store.ConsumeRestartMarker(time.Now())
	require.NoError(t, err)
	require.Equal(t, expiry.Unix(), got.Unix())
}

// VALIDATES: Valid marker read, returns expiry deadline.
// PREVENTS: Valid marker ignored on startup.
func TestReadGRMarkerValid(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	expiry := now.Add(120 * time.Second)

	// Write marker directly.
	if err := store.PrepareRestartMarker(expiry, ""); err != nil {
		t.Fatalf("prepare restart marker: %v", err)
	}

	got, err := store.ConsumeRestartMarker(now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Unix() != expiry.Unix() {
		t.Errorf("expiry = %v, want %v", got.Unix(), expiry.Unix())
	}
}

// VALIDATES: Expired marker returns no-restart.
// PREVENTS: a stale marker that grants a window, and with it F=1 and the retained routes.
func TestReadGRMarkerExpired(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	expiry := now.Add(-10 * time.Second) // 10 seconds in the past

	if err := store.PrepareRestartMarker(expiry, ""); err != nil {
		t.Fatalf("prepare restart marker: %v", err)
	}

	expiration, err := store.ConsumeRestartMarker(now)
	if err != nil || !expiration.IsZero() {
		t.Fatalf("expired marker returned %v, %v", expiration, err)
	}
}

// VALIDATES: Missing marker returns no-restart.
// PREVENTS: Panic on missing marker.
func TestReadGRMarkerMissing(t *testing.T) {
	store := newUnreservedStore(t)
	store.requireMissingFiles(t)

	expiration, err := store.ConsumeRestartMarker(time.Now())
	if err != nil || !expiration.IsZero() {
		t.Fatalf("absent marker returned %v, %v", expiration, err)
	}
	store.requireMissingFiles(t)
}

// VALIDATES: Corrupt marker returns no-restart (not crash).
// PREVENTS: Advertising a restart after the host-local record has been damaged.
func TestReadGRMarkerCorrupt(t *testing.T) {
	store := newTestStore(t)

	tests := []struct {
		name string
		data []byte
	}{
		{"empty", []byte{}},
		{"short", []byte{0x01, 0x02, 0x03}},
		{"oversized", make([]byte, 16384)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(store.dir, "database.gr-state"), tt.data, 0o600); err != nil {
				t.Fatalf("damage local restart record: %v", err)
			}
			expiration, err := store.ConsumeRestartMarker(time.Unix(0, 0))
			if err == nil || !expiration.IsZero() {
				t.Fatalf("corrupt marker returned %v, %v", expiration, err)
			}
		})
	}
}

// VALIDATES: Restart authority is consumed before its expiry is returned.
// PREVENTS: Stale restart on next cold start.
func TestRemoveGRMarker(t *testing.T) {
	store := newTestStore(t)
	expiry := time.Now().Add(120 * time.Second)

	if err := store.PrepareRestartMarker(expiry, ""); err != nil {
		t.Fatalf("prepare restart marker: %v", err)
	}

	got, err := store.ConsumeRestartMarker(time.Now())
	require.NoError(t, err)
	require.Equal(t, expiry.Unix(), got.Unix())
	next, err := store.ConsumeRestartMarker(time.Now())
	require.NoError(t, err)
	require.True(t, next.IsZero(), "consumption must durably disarm the next boot")
}

// VALIDATES: Consuming an unarmed record returns no restart window.
// PREVENTS: Crash on cold start (no marker to remove).
func TestRemoveGRMarkerMissing(t *testing.T) {
	store := newUnreservedStore(t)
	store.requireMissingFiles(t)

	// Should not error when marker doesn't exist.
	got, err := store.ConsumeRestartMarker(time.Now())
	require.True(t, got.IsZero())
	if err != nil {
		t.Fatalf("Remove on missing marker: %v", err)
	}
	store.requireMissingFiles(t)
}

// --- Phase 2: Max restart-time extraction ---

// VALIDATES: Max computed from multiple InjectedCapabilities.
// PREVENTS: Using wrong peer's restart-time.
func TestMaxRestartTime(t *testing.T) {
	tests := []struct {
		name    string
		caps    []plugin.InjectedCapability
		want    int
		enabled bool
	}{
		{
			name:    "single peer 120s",
			enabled: true,
			caps: []plugin.InjectedCapability{
				{Code: grCapCode, Value: makeGRCapValue(120)},
			},
			want: 120,
		},
		{
			name:    "two peers, take max",
			enabled: true,
			caps: []plugin.InjectedCapability{
				{Code: grCapCode, Value: makeGRCapValue(120)},
				{Code: grCapCode, Value: makeGRCapValue(300)},
			},
			want: 300,
		},
		{
			name:    "max restart-time 4095",
			enabled: true,
			caps: []plugin.InjectedCapability{
				{Code: grCapCode, Value: makeGRCapValue(4095)},
			},
			want: 4095,
		},
		{
			name:    "zero restart-time",
			enabled: true,
			caps: []plugin.InjectedCapability{
				{Code: grCapCode, Value: makeGRCapValue(0)},
			},
			want: 0,
		},
		{
			name: "no code-64 caps",
			caps: []plugin.InjectedCapability{
				{Code: 77, Value: nil}, // link-local-nexthop, not GR
			},
			want: 0,
		},
		{
			name: "empty caps",
			caps: nil,
			want: 0,
		},
		{
			name: "short value ignored",
			caps: []plugin.InjectedCapability{
				{Code: grCapCode, Value: []byte{0x01}}, // only 1 byte
			},
			want: 0,
		},
		{
			name:    "mixed codes",
			enabled: true,
			caps: []plugin.InjectedCapability{
				{Code: 2, Value: []byte{0x00, 0x01, 0x00, 0x01}}, // multiprotocol
				{Code: grCapCode, Value: makeGRCapValue(240)},
				{Code: 65, Value: []byte{0x00, 0x00, 0xFF, 0xFD}}, // ASN4
			},
			want: 240,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, owner := RestartWindow(tt.caps)
			require.Equal(t, tt.enabled, owner != nil)
			if got != tt.want {
				t.Errorf("MaxRestartTime = %d, want %d", got, tt.want)
			}
		})
	}
}

// --- Phase 3: R-bit injection ---

// VALIDATES: 0x80 OR'd into byte 0 of copied code-64 Value.
// PREVENTS: R-bit not set, peers don't know we restarted.
//
// RFC requirement: RFC4724-4.1-4 positive -- SetRBit, the edit restartFlagsFor
// (reactor/peer_gr_flags.go) applies to the code-64 capability after a restart, sets the
// Restart State bit (0x80 of the first octet) and keeps the Restart Time 120. Whether Ze restarted
// is not decided here: reactor/rfc4724_restart_state_test.go proves that through the OPEN.
// RFC requirement: RFC4724-4.2-6 negative -- the "unless it has restarted" exception at the edit:
// SetRBit, the restarted path's edit, does set R, so the R-clear outcome without a restart comes
// from skipping the edit, not from an edit that never sets the bit.
func TestSetRBitOnCapability(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: makeGRCapValue(120), Plugin: "gr", PeerAddr: "1.1.1.1"},
	}

	result := SetRBit(caps)

	if len(result) != 1 {
		t.Fatalf("SetRBit returned %d caps, want 1", len(result))
	}

	// Check R-bit is set.
	if result[0].Value[0]&0x80 == 0 {
		t.Errorf("R-bit not set: byte 0 = 0x%02x", result[0].Value[0])
	}

	// Check restart-time preserved.
	rt := (int(result[0].Value[0])&0x0F)<<8 | int(result[0].Value[1])
	if rt != 120 {
		t.Errorf("restart-time = %d, want 120", rt)
	}
}

// VALIDATES: Non-code-64 capabilities unchanged.
// PREVENTS: R-bit applied to wrong capability type.
func TestSetRBitNoGRCap(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: 2, Value: []byte{0x00, 0x01, 0x00, 0x01}},  // multiprotocol
		{Code: 65, Value: []byte{0x00, 0x00, 0xFF, 0xFD}}, // ASN4
	}

	result := SetRBit(caps)

	if len(result) != 2 {
		t.Fatalf("SetRBit returned %d caps, want 2", len(result))
	}
	for i, c := range result {
		if c.Code == grCapCode {
			t.Errorf("cap %d unexpectedly has code 64", i)
		}
	}
}

// VALIDATES: Code-64 with Value < 2 bytes: no panic, no modification.
// PREVENTS: Index out of bounds on malformed capability.
func TestSetRBitShortValue(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: []byte{0x01}}, // only 1 byte
		{Code: grCapCode, Value: nil},          // nil value
	}

	result := SetRBit(caps)

	if len(result) != 2 {
		t.Fatalf("SetRBit returned %d caps, want 2", len(result))
	}
	// Short values should be returned unchanged (no panic).
	if len(result[0].Value) != 1 || result[0].Value[0] != 0x01 {
		t.Errorf("short value modified: %v", result[0].Value)
	}
	if result[1].Value != nil {
		t.Errorf("nil value modified: %v", result[1].Value)
	}
}

// VALIDATES: Original InjectedCapability.Value unchanged after R-bit set on copy.
// PREVENTS: Shared slice corruption affecting subsequent OPEN messages.
func TestSetRBitOriginalUnmodified(t *testing.T) {
	original := makeGRCapValue(120)
	originalCopy := make([]byte, len(original))
	copy(originalCopy, original)

	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: original},
	}

	_ = SetRBit(caps)

	// Original must be unchanged.
	for i := range original {
		if original[i] != originalCopy[i] {
			t.Errorf("original byte %d changed: 0x%02x, was 0x%02x", i, original[i], originalCopy[i])
		}
	}
}

// VALIDATES: Mixed capabilities: only code-64 gets R-bit, others pass through.
// PREVENTS: Off-by-one in capability filtering.
func TestSetRBitMixed(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: 2, Value: []byte{0x00, 0x01, 0x00, 0x01}},
		{Code: grCapCode, Value: makeGRCapValue(120)},
		{Code: 65, Value: []byte{0x00, 0x00, 0xFF, 0xFD}},
	}

	result := SetRBit(caps)

	if len(result) != 3 {
		t.Fatalf("SetRBit returned %d caps, want 3", len(result))
	}

	// Code 2 unchanged.
	if result[0].Value[0] != 0x00 {
		t.Errorf("code-2 cap modified")
	}
	// Code 64 has R-bit.
	if result[1].Value[0]&0x80 == 0 {
		t.Errorf("code-64 R-bit not set")
	}
	// Code 65 unchanged.
	if result[2].Value[0] != 0x00 {
		t.Errorf("code-65 cap modified")
	}
}

// --- Write/Read round-trip ---

// VALIDATES: Write then Read produces the same expiry timestamp.
// PREVENTS: Endianness mismatch between Write and Read.
func TestWriteReadRoundTrip(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	expiry := now.Add(120 * time.Second)

	if err := store.PrepareRestartMarker(expiry, ""); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got, err := store.ConsumeRestartMarker(now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Unix() != expiry.Unix() {
		t.Errorf("round-trip expiry = %d, want %d", got.Unix(), expiry.Unix())
	}
}

// --- Boundary time tests ---

// VALIDATES: Read correctly handles timestamps near the reference time.
// PREVENTS: Off-by-one in time comparison (Before vs BeforeOrEqual).
//
// The reference time is fixed and passed to Read, so the verdict does not
// depend on how long the store write and read take. With the wall clock read
// inside Read, a store write that took 9s on a loaded machine turned the
// "1s in future" case into an expired marker.
func TestReadGRMarkerTimeBoundary(t *testing.T) {
	// A whole second, because the marker stores whole UNIX seconds.
	now := time.Unix(1_700_000_000, 0)

	tests := []struct {
		name   string
		offset time.Duration
		wantOK bool
	}{
		{"1s in future", 1 * time.Second, true},
		{"1s in past", -1 * time.Second, false},
		// At exact expiry, now.Before(expiry) is false -> expired.
		{"at expiry", 0, false},
		{"2s in future", 2 * time.Second, true},
		{"10s in past", -10 * time.Second, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newTestStore(t)
			expiry := now.Add(tt.offset)
			if err := store.PrepareRestartMarker(expiry, ""); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			got, err := store.ConsumeRestartMarker(now)
			if err != nil {
				t.Fatal(err)
			}
			if ok := !got.IsZero(); ok != tt.wantOK {
				t.Errorf("Read ok = %v, want %v (offset %v)", ok, tt.wantOK, tt.offset)
			}
		})
	}
}

// --- SetRBit edge cases ---

// VALIDATES: SetRBit is idempotent -- calling it on caps that already have R=1.
// PREVENTS: Double-OR corrupting the value.
func TestSetRBitIdempotent(t *testing.T) {
	// Input already has R=1 (0x80 | restart-time high nibble).
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: []byte{0x80, 0x78}}, // R=1, restart-time=120
	}

	result := SetRBit(caps)

	if result[0].Value[0] != 0x80 {
		t.Errorf("byte 0 = 0x%02x, want 0x80", result[0].Value[0])
	}
	rt := (int(result[0].Value[0])&0x0F)<<8 | int(result[0].Value[1])
	if rt != 120 {
		t.Errorf("restart-time = %d, want 120", rt)
	}
}

// VALIDATES: SetRBit with nil input returns empty slice (no panic).
// PREVENTS: Nil pointer dereference on empty capability list.
func TestSetRBitNilInput(t *testing.T) {
	result := SetRBit(nil)
	if len(result) != 0 {
		t.Errorf("SetRBit(nil) returned %d caps, want 0", len(result))
	}
}

// VALIDATES: RestartWindow masks off R-bit when already set in input.
// PREVENTS: R-bit (0x80) corrupting restart-time extraction.
func TestMaxRestartTimeWithRBitSet(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: []byte{0x80, 0x78}}, // R=1, restart-time=120
	}
	got, owner := RestartWindow(caps)
	require.NotNil(t, owner)
	if got != 120 {
		t.Errorf("MaxRestartTime with R=1 = %d, want 120", got)
	}
}

// --- SetRBit edits a copy ---

// VALIDATES: SetRBit sets R on the copy it returns and leaves the caller's caps with R=0.
// PREVENTS: an R bit leaking into the payload a caller uses when it skips SetRBit.
// NOTE: whether Ze restarted is not decided here. The production gate is
// Reactor.owesRestartState (reactor/restart_start.go), whose answer restartFlagsFor takes
// (reactor/peer_gr_flags.go); reactor/rfc4724_restart_state_test.go drives it through the OPEN.
//
// RFC requirement: RFC4724-4.2-6 positive -- the caps handed to SetRBit keep R=0 after the call:
// SetRBit edits a copy, so the configured payload carries R clear.
// RFC requirement: RFC4724-4.1-4 negative -- R is set only on the copy SetRBit returns, never on
// the configured payload itself.
func TestSetRBitTimeGatePattern(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: makeGRCapValue(120)},
	}

	result := SetRBit(caps)

	require.Equal(t, []byte{0x80, 0x78}, result[0].Value, "R set on the copy, Restart Time 120 kept")
	require.Equal(t, []byte{0x00, 0x78}, caps[0].Value, "the caller's payload keeps R clear")
}

// makeGRCapValueWithFamilies builds a code-64 value carrying a restart time
// and one <AFI, SAFI, Flags> tuple per family, with every Flags octet clear:
// the shape parseGRCapValue produces
// (internal/component/bgp/plugins/gr/gr_capability.go).
func makeGRCapValueWithFamilies(restartTime int, families ...[2]int) []byte {
	value := []byte{byte(restartTime >> 8), byte(restartTime)}
	for _, f := range families {
		value = append(value, byte(f[0]>>8), byte(f[0]), byte(f[1]), 0x00)
	}
	return value
}

// VALIDATES: SetFBit sets the Forwarding State bit on each address-family tuple of
// a code-64 capability whose family the forwarding plane keeps, here all of them,
// and changes nothing else in the value.
// PREVENTS: Ze telling a peer it preserved no forwarding state after a restart
// that preserved it, which RFC 4724 Section 4.2 answers by having the peer
// "immediately remove all the stale routes" for that family.
func TestSetFBitOnEveryFamilyTuple(t *testing.T) {
	// restart-time 300, ipv4/unicast and ipv6/unicast.
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: makeGRCapValueWithFamilies(300, [2]int{1, 1}, [2]int{2, 1}), Plugin: "gr"},
	}

	result := SetFBit(caps, everyFamily)

	want := []byte{0x01, 0x2c, 0x00, 0x01, 0x01, 0x80, 0x00, 0x02, 0x01, 0x80}
	if !bytes.Equal(result[0].Value, want) {
		t.Errorf("SetFBit value = % x, want % x", result[0].Value, want)
	}
}

// VALIDATES: the Restart Flags and Restart Time pair is untouched, so SetFBit
// and SetRBit compose in either order.
// PREVENTS: the F bit walk writing over byte 0, which carries the R bit.
func TestSetFBitLeavesRestartFlagsAlone(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: makeGRCapValueWithFamilies(120, [2]int{1, 1})},
	}

	both := SetFBit(SetRBit(caps), everyFamily)
	reversed := SetRBit(SetFBit(caps, everyFamily))

	if !bytes.Equal(both[0].Value, reversed[0].Value) {
		t.Fatalf("order changed the value: % x vs % x", both[0].Value, reversed[0].Value)
	}
	if both[0].Value[0]&rBitMask == 0 {
		t.Errorf("R bit lost: byte 0 = 0x%02x", both[0].Value[0])
	}
	if rt := (int(both[0].Value[0])&0x0F)<<8 | int(both[0].Value[1]); rt != 120 {
		t.Errorf("restart-time = %d, want 120", rt)
	}
	if both[0].Value[5]&fBitMask == 0 {
		t.Errorf("F bit not set: flags = 0x%02x", both[0].Value[5])
	}
}

// VALIDATES: a capability that names no family is returned unchanged.
// PREVENTS: writing past the Restart Time pair on the empty-container form,
// which RFC 4724 Section 3 reads as a speaker that preserves nothing.
func TestSetFBitNoFamilyTuple(t *testing.T) {
	caps := []plugin.InjectedCapability{
		{Code: grCapCode, Value: []byte{0x00, 0x78}},
	}

	result := SetFBit(caps, everyFamily)

	if !bytes.Equal(result[0].Value, []byte{0x00, 0x78}) {
		t.Errorf("SetFBit value = % x, want 00 78", result[0].Value)
	}
}

// VALIDATES: a capability other than code 64 and code 71 is returned byte for byte.
// PREVENTS: the F bit reaching a capability whose octets mean something else.
func TestSetFBitLeavesOtherCapabilitiesAlone(t *testing.T) {
	multiprotocol := []byte{0x00, 0x01, 0x00, 0x01}
	caps := []plugin.InjectedCapability{{Code: 1, Value: multiprotocol}}

	result := SetFBit(caps, everyFamily)

	if !bytes.Equal(result[0].Value, multiprotocol) {
		t.Errorf("SetFBit changed code 1: % x", result[0].Value)
	}
}

// VALIDATES: the caller's slices are never written through.
// PREVENTS: one peer's OPEN editing the payload every other peer shares, which
// the capability injector hands out by reference.
func TestSetFBitOriginalUnmodified(t *testing.T) {
	original := makeGRCapValueWithFamilies(120, [2]int{1, 1})
	caps := []plugin.InjectedCapability{{Code: grCapCode, Value: original}}

	SetFBit(caps, everyFamily)

	if original[5] != 0x00 {
		t.Errorf("original flags octet modified: 0x%02x", original[5])
	}
}

// everyFamily is a forwarding plane that keeps the routes of every family.
func everyFamily(family.Family) bool { return true }

// Goal: the window of a restart is the time a neighbor can keep the routes of ze.
// Method: declare code 64 and code 71 to one or two peers and compare the seconds.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-12 (f), (g): the largest sum
// of Restart Time and Long-Lived Stale Time for one family of one peer. RFC 9494
// Section 4.2: "limited by the sum of the Restart Time [...] and the Long-Lived
// Stale Time".
// PREVENTS: a grant that ends while the neighbors still keep the routes, and one
// that adds up the times of two peers or of two families.
func TestRestartWindowCountsLongLivedStaleTime(t *testing.T) {
	ipv4, ipv6 := [2]int{1, 1}, [2]int{2, 1}
	gr := func(peer string, seconds int, families ...[2]int) plugin.InjectedCapability {
		return plugin.InjectedCapability{Code: 64, Value: makeGRCapValueWithFamilies(seconds, families...), PeerAddr: peer}
	}
	llgr := func(peer string, seconds int, fam [2]int) plugin.InjectedCapability {
		return plugin.InjectedCapability{Code: 71, PeerAddr: peer, Value: []byte{
			byte(fam[0] >> 8), byte(fam[0]), byte(fam[1]), 0, byte(seconds >> 16), byte(seconds >> 8), byte(seconds),
		}}
	}
	for _, tt := range []struct {
		name string
		caps []plugin.InjectedCapability
		want int
	}{
		{"one family in both", []plugin.InjectedCapability{gr("a", 5, ipv4), llgr("a", 3600, ipv4)}, 3605},
		{"code 71 declared first", []plugin.InjectedCapability{llgr("a", 3600, ipv4), gr("a", 5, ipv4)}, 3605},
		{"code 64 lists no family", []plugin.InjectedCapability{gr("a", 0), llgr("a", 3600, ipv4)}, 3600},
		{"two families are not added", []plugin.InjectedCapability{gr("a", 100, ipv4), llgr("a", 50, ipv4), llgr("a", 120, ipv6)}, 150},
		{"two peers are not added", []plugin.InjectedCapability{gr("a", 100, ipv4), gr("b", 5, ipv4), llgr("b", 60, ipv4)}, 100},
		{"the longest each field holds", []plugin.InjectedCapability{gr("a", 4095, ipv4), llgr("a", 16777215, ipv4)}, 16781310},
		{"both are zero", []plugin.InjectedCapability{gr("a", 0, ipv4), llgr("a", 0, ipv4)}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, declaration := RestartWindow(tt.caps)
			require.Equal(t, tt.want, got)
			require.NotNil(t, declaration)
			require.Equal(t, uint8(64), declaration.Code)
		})
	}
	got, declaration := RestartWindow([]plugin.InjectedCapability{llgr("a", 3600, ipv4)})
	require.Zero(t, got, "code 71 without code 64 is ignored (RFC 9494 Section 4.5)")
	require.Nil(t, declaration)
}
