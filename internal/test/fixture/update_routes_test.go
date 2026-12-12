package fixture

import (
	"encoding/json"
	"slices"
	"testing"
)

// decodeUpdateObject decodes the update object of a parsed UPDATE event.
func decodeUpdateObject(t *testing.T, text string) map[string]any {
	t.Helper()
	var update map[string]any
	if err := json.Unmarshal([]byte(text), &update); err != nil {
		t.Fatalf("decode %s: %v", text, err)
	}
	return update
}

// TestReadUpdateRoutesSortsEntriesByAction
// VALIDATES: the observers that judge import verdicts read an add entry as a
// route the import chain accepted and a del entry, a denial's withdrawal
// included, as a withdrawal, across families and path-id objects.
// PREVENTS: the withdrawal an ingress denial now delivers for the rejected
// prefix (reactor enqueueFilteredIngress) being counted as its acceptance, which
// ended filter-irr-readmit before the readmitter's ROUTE-REFRESH.
func TestReadUpdateRoutesSortsEntriesByAction(t *testing.T) {
	update := decodeUpdateObject(t, `{"nlri":{`+
		`"ipv4/unicast":[{"action":"del","nlri":["10.0.0.0/24","10.9.0.0/24"]},{"action":"add","nlri":["10.1.0.0/24"]}],`+
		`"ipv6/unicast":[{"action":"add","nlri":[{"prefix":"2001:db8::/32","path-id":1}]}]}}`)

	judged := readUpdateRoutes(update)
	if judged.defect != nil {
		t.Fatalf("defect on a well-formed update: %v", judged.defect)
	}
	announced := slices.Sorted(slices.Values(judged.announced))
	if !slices.Equal(announced, []string{"10.1.0.0/24", "2001:db8::/32"}) {
		t.Fatalf("announced = %v, want 10.1.0.0/24 and 2001:db8::/32", judged.announced)
	}
	if !slices.Equal(judged.withdrawn, []string{"10.0.0.0/24", "10.9.0.0/24"}) {
		t.Fatalf("withdrawn = %v, want 10.0.0.0/24 and 10.9.0.0/24", judged.withdrawn)
	}
}

// TestReadUpdateRoutesWithdrawalOnlyAnnouncesNothing
// VALIDATES: an update that only withdraws (the denial of the rejected
// prefix) announces nothing, so the observers pass over it.
// PREVENTS: a withdrawal read as "the IRR filter accepted a route before its
// list resolved".
func TestReadUpdateRoutesWithdrawalOnlyAnnouncesNothing(t *testing.T) {
	judged := readUpdateRoutes(decodeUpdateObject(t, `{"nlri":{"ipv4/unicast":[{"action":"del","nlri":["10.0.0.0/24"]}]}}`))
	if judged.defect != nil {
		t.Fatalf("defect on a withdrawal: %v", judged.defect)
	}
	if len(judged.announced) != 0 {
		t.Fatalf("a withdrawal announced %v", judged.announced)
	}
	if !slices.Equal(judged.withdrawn, []string{"10.0.0.0/24"}) {
		t.Fatalf("withdrawn = %v, want 10.0.0.0/24", judged.withdrawn)
	}
}

// TestReadUpdateRoutesRefusesAnUnknownAction
// VALIDATES: an entry whose action is neither add nor del is a defect.
// PREVENTS: an entry the observer cannot classify being skipped, so an
// acceptance under a renamed action passes as nothing.
func TestReadUpdateRoutesRefusesAnUnknownAction(t *testing.T) {
	judged := readUpdateRoutes(decodeUpdateObject(t, `{"nlri":{"ipv4/unicast":[{"action":"replace","nlri":["10.0.0.0/24"]}]}}`))
	if judged.defect == nil {
		t.Fatalf("an unknown action was accepted: announced=%v withdrawn=%v", judged.announced, judged.withdrawn)
	}
}
