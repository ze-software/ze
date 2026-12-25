// Design: docs/architecture/config/yang-config-design.md -- Shared consumer reader and source identity tests

package policygroup

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"testing"
	"time"
)

type fakeStateStore struct {
	data    map[string][]byte
	errFor  map[string]error
	onRead  func(key string)
	readsOf map[string]int
}

func newFakeStateStore() *fakeStateStore {
	return &fakeStateStore{
		data:    make(map[string][]byte),
		errFor:  make(map[string]error),
		readsOf: make(map[string]int),
	}
}

func (s *fakeStateStore) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	s.readsOf[key]++
	if s.onRead != nil {
		s.onRead(key)
	}
	if err, ok := s.errFor[key]; ok {
		return nil, false, err
	}
	val, ok := s.data[key]
	if !ok {
		return nil, false, nil
	}
	return slices.Clone(val), true, nil
}

func (s *fakeStateStore) putDataset(t *testing.T, group string, src SourceIdentity, gen uint32, v4 []netip.Prefix) (Pointer, []byte) {
	t.Helper()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	d := mustTestDataset(t, DatasetInput{
		Group:       group,
		SourceKind:  src.Kind,
		SourceKey:   src.CanonicalKey(),
		IPv4:        v4,
		FetchedAt:   now,
		ValidatedAt: now,
	})
	raw := encodeTestDataset(t, d)
	rawDigest := DatasetDigest(raw)
	digest := hex.EncodeToString(rawDigest[:])
	ptr := Pointer{
		Group:       group,
		Source:      src,
		Digest:      digest,
		Generation:  gen,
		FetchedAt:   now,
		ValidatedAt: now,
		LastOutcome: "updated",
	}
	ptrBytes, err := EncodePointer(&ptr)
	if err != nil {
		t.Fatal(err)
	}
	s.data[ptr.DatasetKey()] = raw
	s.data[PointerKey(group)] = ptrBytes
	var genBuf [4]byte
	binary.BigEndian.PutUint32(genBuf[:], gen)
	s.data[GenerationKey()] = genBuf[:]
	return ptr, raw
}

// VALIDATES: ErrNotStored is returned only when no active data exists (missing or
// tombstoned), whereas corrupt pointers, corrupt datasets, missing datasets behind
// an unchanged pointer, and transport failures return distinct non-ErrNotStored errors.
// PREVENTS: a consumer mistaking a damaged stored copy for an unfetched group.
func TestReaderNotStoredVersusUnusable(t *testing.T) {
	ctx := context.Background()
	store := newFakeStateStore()
	src := SourceIdentity{Kind: "feed", URL: "https://lists.example.net/drop.txt"}

	// Empty store: generation 0, pointer ErrNotStored.
	gen, err := ReadGeneration(ctx, store)
	if err != nil || gen != 0 {
		t.Fatalf("empty ReadGeneration = %d, %v, want 0, nil", gen, err)
	}
	if _, err := ReadPointer(ctx, store, "drop"); !errors.Is(err, ErrNotStored) {
		t.Fatalf("missing pointer = %v, want ErrNotStored", err)
	}
	if _, err := ReadGroup(ctx, store, "drop", src); !errors.Is(err, ErrNotStored) {
		t.Fatalf("missing group = %v, want ErrNotStored", err)
	}

	// Malformed generation counter -> ErrGenerationMalformed.
	store.data[GenerationKey()] = []byte{1, 2}
	if _, err := ReadGeneration(ctx, store); !errors.Is(err, ErrGenerationMalformed) {
		t.Fatalf("short generation = %v, want ErrGenerationMalformed", err)
	}

	// Removed tombstone: ReadPointerRaw returns tombstone, ReadPointer returns ErrNotStored.
	tombstone := Pointer{Group: "cleared", Source: src, Generation: 3, Removed: true}
	tombBytes, err := EncodePointer(&tombstone)
	if err != nil {
		t.Fatal(err)
	}
	store.data[PointerKey("cleared")] = tombBytes
	rawPtr, err := ReadPointerRaw(ctx, store, "cleared")
	if err != nil || !rawPtr.Removed || rawPtr.Generation != 3 {
		t.Fatalf("ReadPointerRaw tombstone = %+v, %v", rawPtr, err)
	}
	if _, err := ReadPointer(ctx, store, "cleared"); !errors.Is(err, ErrNotStored) {
		t.Fatalf("ReadPointer tombstone = %v, want ErrNotStored", err)
	}

	// Corrupt pointer JSON -> ErrPointerMalformed (not ErrNotStored).
	store.data[PointerKey("corrupt-ptr")] = []byte("{not-json")
	_, err = ReadPointer(ctx, store, "corrupt-ptr")
	if !errors.Is(err, ErrPointerMalformed) || errors.Is(err, ErrNotStored) {
		t.Fatalf("corrupt pointer = %v, want ErrPointerMalformed", err)
	}

	// Pointer naming a different group than its key -> ErrPointerMalformed.
	wrongGroupPtr, err := EncodePointer(&Pointer{Group: "other", Source: src, Digest: testZeroDigest, Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	store.data[PointerKey("wrong-key")] = wrongGroupPtr
	if _, err := ReadPointer(ctx, store, "wrong-key"); !errors.Is(err, ErrPointerMalformed) {
		t.Fatalf("mismatched pointer key = %v, want ErrPointerMalformed", err)
	}

	// Pointer present, dataset missing -> ErrDatasetNotPointed (not ErrNotStored).
	ptr, raw := store.putDataset(t, "drop", src, 5, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")})
	delete(store.data, ptr.DatasetKey())
	_, err = ReadDataset(ctx, store, "drop", &ptr)
	if !errors.Is(err, ErrDatasetNotPointed) || errors.Is(err, ErrNotStored) {
		t.Fatalf("missing dataset behind unchanged pointer = %v, want ErrDatasetNotPointed", err)
	}

	// Corrupt dataset bytes -> ErrDatasetDigest (not ErrNotStored).
	corruptRaw := slices.Clone(raw)
	corruptRaw[len(corruptRaw)-1] ^= 0xff
	store.data[ptr.DatasetKey()] = corruptRaw
	_, err = ReadDataset(ctx, store, "drop", &ptr)
	if !errors.Is(err, ErrDatasetDigest) || errors.Is(err, ErrNotStored) {
		t.Fatalf("corrupt dataset = %v, want ErrDatasetDigest", err)
	}

	// State transport error propagates.
	ioErr := errors.New("rpc timeout")
	store.errFor[PointerKey("drop")] = ioErr
	if _, err := ReadPointer(ctx, store, "drop"); !errors.Is(err, ioErr) {
		t.Fatalf("transport error = %v, want %v", err, ioErr)
	}

	// Removed pointer carrying a digest is refused by EncodePointer and DecodePointer.
	badTomb := Pointer{Group: "bad", Source: src, Generation: 1, Removed: true, Digest: testZeroDigest}
	if _, err := EncodePointer(&badTomb); !errors.Is(err, ErrPointerMalformed) {
		t.Fatalf("EncodePointer removed with digest = %v, want ErrPointerMalformed", err)
	}
}

// VALIDATES: ReadDataset follows a pointer that flipped after the initial pointer
// read deleted the old dataset, returns ErrNotStored if cleared in between, and
// bounds re-reads to one retry.
// PREVENTS: transient false read errors when the owner replaces a dataset concurrently.
func TestReaderFollowsMovedPointer(t *testing.T) {
	ctx := context.Background()
	store := newFakeStateStore()
	src := SourceIdentity{Kind: "feed", URL: "https://lists.example.net/drop.txt"}

	oldPtr, _ := store.putDataset(t, "drop", src, 1, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")})
	newPrefixes := []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}

	// Simulate owner flipping pointer to gen 2 and deleting old dataset right before dataset read.
	delete(store.data, oldPtr.DatasetKey())
	newPtr, _ := store.putDataset(t, "drop", src, 2, newPrefixes)

	stored, err := ReadDataset(ctx, store, "drop", &oldPtr)
	if err != nil {
		t.Fatalf("ReadDataset following moved pointer failed: %v", err)
	}
	if stored.Pointer.Generation != newPtr.Generation || stored.Pointer.Digest != newPtr.Digest {
		t.Fatalf("returned pointer = %+v, want %+v", stored.Pointer, newPtr)
	}
	if !slices.Equal(stored.Dataset.IPv4(), newPrefixes) {
		t.Fatalf("returned prefixes = %v, want %v", stored.Dataset.IPv4(), newPrefixes)
	}

	// If pointer was tombstoned while dataset disappeared, return ErrNotStored.
	delete(store.data, newPtr.DatasetKey())
	tombBytes, err := EncodePointer(&Pointer{Group: "drop", Source: src, Generation: 3, Removed: true})
	if err != nil {
		t.Fatal(err)
	}
	store.data[PointerKey("drop")] = tombBytes
	if _, err := ReadDataset(ctx, store, "drop", &newPtr); !errors.Is(err, ErrNotStored) {
		t.Fatalf("ReadDataset after clear = %v, want ErrNotStored", err)
	}

	// If pointer moved again and the new dataset is also missing, fail with ErrDatasetNotPointed.
	movedPtr, _ := store.putDataset(t, "drop", src, 4, newPrefixes)
	delete(store.data, movedPtr.DatasetKey())
	if _, err := ReadDataset(ctx, store, "drop", &oldPtr); !errors.Is(err, ErrDatasetNotPointed) {
		t.Fatalf("ReadDataset double-missing = %v, want ErrDatasetNotPointed", err)
	}
}

// VALIDATES: ReadPointerForSource and ReadGroup treat a stored pointer from a
// different source identity as ErrNotStored, including after a concurrent flip.
// PREVENTS: enforcing an old URL or DNS target's members after the source changed (AC-27).
func TestReaderSourceMismatchIsNotStored(t *testing.T) {
	ctx := context.Background()
	store := newFakeStateStore()
	srcA := SourceIdentity{Kind: "feed", URL: "https://lists.example.net/a.txt"}
	srcB := SourceIdentity{Kind: "feed", URL: "https://lists.example.net/b.txt"}
	srcDNS1 := SourceIdentity{Kind: "resolver", DNSNames: []string{"a.example", "b.example"}}
	srcDNS2 := SourceIdentity{Kind: "resolver", DNSNames: []string{"a.example", "c.example"}}

	ptrA, _ := store.putDataset(t, "drop", srcA, 1, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")})
	if _, err := ReadPointerForSource(ctx, store, "drop", srcA); err != nil {
		t.Fatalf("matching source failed: %v", err)
	}
	if _, err := ReadPointerForSource(ctx, store, "drop", srcB); !errors.Is(err, ErrNotStored) {
		t.Fatalf("different URL = %v, want ErrNotStored", err)
	}
	if _, err := ReadGroup(ctx, store, "drop", srcDNS1); !errors.Is(err, ErrNotStored) {
		t.Fatalf("different source kind = %v, want ErrNotStored", err)
	}

	// DNS names mismatch.
	store.putDataset(t, "partners", srcDNS1, 2, []netip.Prefix{netip.MustParsePrefix("198.51.100.1/32")})
	if _, err := ReadGroup(ctx, store, "partners", srcDNS1); err != nil {
		t.Fatalf("matching DNS source failed: %v", err)
	}
	if _, err := ReadGroup(ctx, store, "partners", srcDNS2); !errors.Is(err, ErrNotStored) {
		t.Fatalf("different DNS names = %v, want ErrNotStored", err)
	}

	// Concurrent flip during ReadGroup to a different source -> ErrNotStored.
	store.putDataset(t, "flip", srcA, 3, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")})
	flipOldPtr, err := ReadPointer(ctx, store, "flip")
	if err != nil {
		t.Fatal(err)
	}
	flipped := false
	store.onRead = func(key string) {
		if !flipped && key == flipOldPtr.DatasetKey() {
			flipped = true
			delete(store.data, flipOldPtr.DatasetKey())
			store.putDataset(t, "flip", srcB, 4, []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")})
		}
	}
	if _, err := ReadGroup(ctx, store, "flip", srcA); !errors.Is(err, ErrNotStored) {
		t.Fatalf("ReadGroup across source change = %v, want ErrNotStored (old ptr %s)", err, ptrA.Digest)
	}
}

// VALIDATES: SourceIdentityFromNode, IsSourced, RegisteredSourceNodes, and
// DatasetNotice encode/decode enforce their contracts cleanly.
// PREVENTS: source identity lookup leaking literals into core or accepting gen 0 notices.
func TestSourceIdentityAndNotice(t *testing.T) {
	// Snapshot and restore global source registry so this test does not pollute siblings.
	sources.Lock()
	savedNodes := slices.Clone(sources.nodes)
	savedByNode := make(map[string]registeredSource, len(sources.byNode))
	maps.Copy(savedByNode, sources.byNode)
	sources.Unlock()
	t.Cleanup(func() {
		sources.Lock()
		sources.nodes = savedNodes
		sources.byNode = savedByNode
		sources.Unlock()
	})

	err := RegisterSourceWithIdentity("test-feed",
		func(_ string, _ map[string]any) ([]netip.Prefix, error) {
			return []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, nil
		},
		func(group map[string]any) (SourceIdentity, error) {
			u, _ := group["test-feed"].(string)
			return SourceIdentity{Kind: "test-feed", URL: u}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	nodes := RegisteredSourceNodes()
	if !slices.Contains(nodes, "test-feed") {
		t.Fatalf("RegisteredSourceNodes = %v, missing test-feed", nodes)
	}

	// Placeholder and cidr groups are not sourced.
	if node, sourced, err := IsSourced("empty", map[string]any{}); err != nil || sourced || node != "" {
		t.Fatalf("empty IsSourced = %q, %t, %v", node, sourced, err)
	}
	if node, sourced, err := IsSourced("static", map[string]any{"cidr": "10.0.0.0/8"}); err != nil || sourced || node != "cidr" {
		t.Fatalf("cidr IsSourced = %q, %t, %v", node, sourced, err)
	}
	if _, hasID, err := SourceIdentityFromNode("static", map[string]any{"cidr": "10.0.0.0/8"}); err != nil || hasID {
		t.Fatalf("cidr SourceIdentityFromNode = %t, %v", hasID, err)
	}

	// Registered source with identity extractor returns canonical SourceIdentity.
	feedGroup := map[string]any{"test-feed": "https://lists.example.net/list.txt"}
	if node, sourced, err := IsSourced("f", feedGroup); err != nil || !sourced || node != "test-feed" {
		t.Fatalf("feed IsSourced = %q, %t, %v", node, sourced, err)
	}
	id, hasID, err := SourceIdentityFromNode("f", feedGroup)
	if err != nil || !hasID || !id.Valid() || id.CanonicalKey() != "test-feed:https://lists.example.net/list.txt" {
		t.Fatalf("SourceIdentityFromNode = %+v, %t, %v", id, hasID, err)
	}

	// Registered source without identity extractor returns error.
	if _, _, err := SourceIdentityFromNode("r", map[string]any{"fixture-src": "live"}); err == nil {
		t.Fatal("expected error for source without registered identity extractor")
	}

	// Notice round-trip and refusals.
	notice := DatasetNotice{Group: "drop-list", Generation: 7, Digest: testZeroDigest}
	encoded, err := EncodeDatasetNotice(notice)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeDatasetNotice(encoded)
	if err != nil || decoded != notice {
		t.Fatalf("notice round-trip = %+v, %v, want %+v", decoded, err, notice)
	}
	if _, err := EncodeDatasetNotice(DatasetNotice{Group: "drop-list", Generation: 0}); err == nil {
		t.Fatal("expected refusal for generation 0 notice")
	}
	if _, err := DecodeDatasetNotice(`{"group":"../bad","generation":1}`); err == nil {
		t.Fatal("expected refusal for invalid group name in notice")
	}
	if _, err := DecodeDatasetNotice(`{"group":"drop-list","generation":0}`); err == nil {
		t.Fatal("expected refusal for generation 0 in decoded notice")
	}
}
