// Design: docs/architecture/l2tp/subscriber-session-model.md -- registry tests
// Related: registry.go -- SetAcctSessionID, Add

package subscriber

import "testing"

// TestRegistryKeepsIssuedAcctSessionID checks that SetAcctSessionID is the one
// writer of AcctSessionID.
// VALIDATES: AC-3, AC-29, R-17 -- a new entry stores no id whatever its copy
// carries; a recorded id survives an Add of a copy carrying another value or
// none, and LookupByAcctSessionID finds it; a cleared id does not come back
// through an Add of a copy read before the clear.
// PREVENTS: a transport's Get, modify, Add dropping the issued id, or restoring
// a retired one.
func TestRegistryKeepsIssuedAcctSessionID(t *testing.T) {
	r := NewRegistry()
	const id = "pppoe-fixture"
	r.Add(&Session{ID: id, AccessType: AccessPPPoE, AcctSessionID: "carried-by-the-copy"})
	if got, _ := r.Get(id); got.AcctSessionID != "" {
		t.Fatalf("new entry AcctSessionID = %q, want none", got.AcctSessionID)
	}
	if !r.SetAcctSessionID(id, "5-1-tag-1") {
		t.Fatal("SetAcctSessionID refused an entry the registry holds")
	}
	held, _ := r.Get(id)
	r.Add(&Session{ID: id, AccessType: AccessPPPoE})
	r.Add(&Session{ID: id, AccessType: AccessPPPoE, AcctSessionID: "another"})
	if got, _ := r.Get(id); got.AcctSessionID != "5-1-tag-1" {
		t.Fatalf("after rebuilt Adds AcctSessionID = %q, want the recorded 5-1-tag-1", got.AcctSessionID)
	}
	if found, ok := r.LookupByAcctSessionID("5-1-tag-1"); !ok || found.ID != id {
		t.Fatalf("LookupByAcctSessionID(5-1-tag-1) = %+v, %v, want %s", found, ok, id)
	}
	if _, ok := r.LookupByAcctSessionID("another"); ok {
		t.Fatal("an id a copy carried selected the entry")
	}

	if !r.SetAcctSessionID(id, "") {
		t.Fatal("SetAcctSessionID refused to clear an entry the registry holds")
	}
	r.Add(&held)
	if got, _ := r.Get(id); got.AcctSessionID != "" {
		t.Fatalf("a copy read before the clear restored AcctSessionID %q", got.AcctSessionID)
	}
	if _, ok := r.LookupByAcctSessionID("5-1-tag-1"); ok {
		t.Fatal("a cleared id still selects the entry")
	}
}

// TestRegistrySetAcctSessionIDOnGoneEntry checks the absent-entry answer.
// VALIDATES: AC-29 -- SetAcctSessionID for an ID the registry does not hold
// answers false, creates no entry, and leaves the id unselectable.
// PREVENTS: an accountant recreating the entry of a session that already ended.
func TestRegistrySetAcctSessionIDOnGoneEntry(t *testing.T) {
	r := NewRegistry()
	if r.SetAcctSessionID("pppoe-gone", "5-1-tag-9") {
		t.Fatal("SetAcctSessionID answered true for an absent entry")
	}
	if _, ok := r.Get("pppoe-gone"); ok {
		t.Fatal("SetAcctSessionID created an entry")
	}
	if _, ok := r.LookupByAcctSessionID("5-1-tag-9"); ok {
		t.Fatal("an id recorded for no entry selects one")
	}
}
