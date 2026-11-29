// Design: docs/architecture/l2tp/subscriber-session-model.md -- registry tests

package subscriber

import (
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/subscriberid"
)

func TestRegistryAddRemoveCount(t *testing.T) {
	r := NewRegistry()

	s1 := &Session{ID: "pppoe-1", AccessType: AccessPPPoE}
	s2 := &Session{ID: "l2tp-1", AccessType: AccessL2TP}
	s3 := &Session{ID: "l2tp-2", AccessType: AccessL2TP}

	r.Add(s1)
	r.Add(s2)
	r.Add(s3)

	c := r.Count()
	if c.Total != 3 {
		t.Fatalf("total: got %d, want 3", c.Total)
	}
	if c.PPPoE != 1 {
		t.Fatalf("pppoe: got %d, want 1", c.PPPoE)
	}
	if c.L2TP != 2 {
		t.Fatalf("l2tp: got %d, want 2", c.L2TP)
	}

	all := r.All()
	if len(all) != 3 {
		t.Fatalf("all: got %d, want 3", len(all))
	}

	pppoe := r.ByAccessType(AccessPPPoE)
	if len(pppoe) != 1 {
		t.Fatalf("by-pppoe: got %d, want 1", len(pppoe))
	}

	got, ok := r.Get("pppoe-1")
	if !ok {
		t.Fatal("get pppoe-1: not found")
	}
	if got.AccessType != AccessPPPoE {
		t.Fatalf("get pppoe-1: access type = %s, want pppoe", got.AccessType)
	}

	r.Remove("l2tp-1")
	c = r.Count()
	if c.Total != 2 {
		t.Fatalf("after remove: total = %d, want 2", c.Total)
	}
	if c.L2TP != 1 {
		t.Fatalf("after remove: l2tp = %d, want 1", c.L2TP)
	}

	_, ok = r.Get("l2tp-1")
	if ok {
		t.Fatal("get l2tp-1 after remove: should not be found")
	}
}

func TestRegistryAddReplacesExisting(t *testing.T) {
	r := NewRegistry()
	r.Add(&Session{ID: "s1", Username: "alice"})
	r.Add(&Session{ID: "s1", Username: "bob"})

	got, ok := r.Get("s1")
	if !ok {
		t.Fatal("get s1: not found")
	}
	if got.Username != "bob" {
		t.Fatalf("username: got %q, want bob", got.Username)
	}
	c := r.Count()
	if c.Total != 1 {
		t.Fatalf("total after replace: got %d, want 1", c.Total)
	}
}

func TestRegistryLookupByAcctSessionID(t *testing.T) {
	r := NewRegistry()
	r.Add(&Session{ID: "s1", AcctSessionID: "acct-123"})
	r.Add(&Session{ID: "s2", AcctSessionID: "acct-456"})

	got, ok := r.LookupByAcctSessionID("acct-456")
	if !ok {
		t.Fatal("lookup acct-456: not found")
	}
	if got.ID != "s2" {
		t.Fatalf("lookup acct-456: got ID %q, want s2", got.ID)
	}

	_, ok = r.LookupByAcctSessionID("acct-999")
	if ok {
		t.Fatal("lookup acct-999: should not be found")
	}

	_, ok = r.LookupByAcctSessionID("")
	if ok {
		t.Fatal("lookup empty: should not be found")
	}
}

func TestRegistrySnapshotIsolation(t *testing.T) {
	r := NewRegistry()
	r.Add(&Session{ID: "s1", Username: "alice"})

	got, _ := r.Get("s1")
	got.Username = "mutated"

	orig, _ := r.Get("s1")
	if orig.Username != "alice" {
		t.Fatalf("snapshot mutation leaked: got %q, want alice", orig.Username)
	}
}

func TestRegistryConcurrent(t *testing.T) {
	r := NewRegistry()
	var wg sync.WaitGroup

	for i := range 100 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			id := "s" + string(rune('A'+n%26))
			r.Add(&Session{ID: id, AccessType: AccessPPPoE})
			r.Get(id)
			r.All()
			r.Count()
			r.ByAccessType(AccessPPPoE)
			r.Remove(id)
		}(i)
	}
	wg.Wait()
}

// VALIDATES: A-2 / AC-11 -- the canonical ID builders of the two transports,
// subscriberid.L2TPBirth.String for an L2TP session and SessionID with
// AccessPPPoE for a PPPoE one, never produce the same string, so the registry
// keeps one entry per session even when their numeric PPP labels are equal.
// The PPPoE side covers the boundary Linux indexes and session IDs; the L2TP
// side covers random births and births whose hexadecimal digits are all
// decimal, the ones that look most like a PPPoE number.
// PREVENTS: a canonical key that drops its access namespace or the full
// access index, under which two transports' sessions overwrite each other.
func TestSubscriberIDBuildersNeverCollide(t *testing.T) {
	ids := make(map[string]AccessType)
	record := func(id string, access AccessType) {
		t.Helper()
		if previous, seen := ids[id]; seen {
			t.Fatalf("ID %q built for %s and %s", id, previous, access)
		}
		ids[id] = access
	}

	births := []string{
		"l2tp-00000000000000000000000000000001",
		"l2tp-00000000000000000000000000000002",
		"l2tp-00000000000000000000000000065538",
		"l2tp-99999999999999999999999999999999",
	}
	for range 64 {
		birth, err := subscriberid.NewL2TPBirth()
		if err != nil {
			t.Fatal(err)
		}
		births = append(births, birth.String())
	}
	for _, text := range births {
		birth, err := subscriberid.ParseL2TPBirth(text)
		if err != nil {
			t.Fatalf("birth %q: %v", text, err)
		}
		record(birth.String(), AccessL2TP)
	}

	pppoeIDs := 0
	for _, ifIndex := range []uint64{1, 2, 65535, 65536, 65538, 2147483647} {
		for _, sid := range []uint16{1, 2, 7, 65534, 65535} {
			id := SessionID(AccessPPPoE, ifIndex, sid)
			if _, err := subscriberid.ParseL2TPBirth(id); err == nil {
				t.Fatalf("PPPoE ID %q parses as an L2TP birth", id)
			}
			record(id, AccessPPPoE)
			pppoeIDs++
		}
	}
	for id, access := range ids {
		if access != AccessL2TP {
			continue
		}
		if strings.HasPrefix(id, string(AccessPPPoE)+"-") {
			t.Fatalf("L2TP ID %q carries the PPPoE namespace", id)
		}
	}

	r := NewRegistry()
	for id, access := range ids {
		r.Add(&Session{ID: id, AccessType: access, TunnelID: 2, SessionID: 7})
	}
	c := r.Count()
	if c.Total != len(ids) {
		t.Fatalf("registry total = %d, want %d distinct sessions", c.Total, len(ids))
	}
	if c.PPPoE != pppoeIDs {
		t.Fatalf("registry PPPoE = %d, want %d", c.PPPoE, pppoeIDs)
	}
	if c.L2TP != len(births) {
		t.Fatalf("registry L2TP = %d, want %d", c.L2TP, len(births))
	}
	for id, access := range ids {
		got, ok := r.Get(id)
		if !ok {
			t.Fatalf("registry lost %q", id)
		}
		if got.AccessType != access {
			t.Fatalf("registry %q access = %s, want %s", id, got.AccessType, access)
		}
	}
}
