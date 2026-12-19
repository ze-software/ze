// Design: docs/architecture/irr-owner.md -- the stored binding of an AS number
package store

import (
	"strings"
	"testing"
	"time"
)

// VALIDATES: the stored binding says PeeringDB did not answer in one member
// that a confirmed binding leaves out, and a value stored before the member
// existed reads as answered.
// PREVENTS: every binding stored by an older Ze reading as unconfirmed, or the
// mark being lost between the owner and a consumer.
// METHOD: decode a value with no member; encode both kinds, look for the
// member, and decode them back.
func TestBindingUnconfirmedMember(t *testing.T) {
	old, err := DecodeBinding([]byte(`{"as-set":"AS-X","peeringdb-url":"https://www.peeringdb.com","discovered-at":"2026-11-15T10:00:00Z"}`))
	if err != nil {
		t.Fatalf("a binding stored before the member existed: %v", err)
	}
	if old.Unconfirmed {
		t.Error("a binding stored before the member existed reads as unconfirmed")
	}
	for _, unconfirmed := range []bool{false, true} {
		value, err := EncodeBinding(Binding{ASSet: "AS65001", DiscoveredAt: time.Unix(1_700_000_000, 0), Unconfirmed: unconfirmed})
		if err != nil {
			t.Fatal(err)
		}
		if written := strings.Contains(string(value), `"unconfirmed"`); written != unconfirmed {
			t.Errorf("unconfirmed %v stored as %s", unconfirmed, value)
		}
		back, err := DecodeBinding(value)
		if err != nil {
			t.Fatal(err)
		}
		if back.Unconfirmed != unconfirmed {
			t.Errorf("unconfirmed %v reads back as %v", unconfirmed, back.Unconfirmed)
		}
	}
}
