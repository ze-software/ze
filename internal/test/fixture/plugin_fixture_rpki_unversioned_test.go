// Design: docs/architecture/plugin/rib-storage-design.md -- Validation eligibility
// Related: plugin_fixture_rpki_unversioned.go -- decision helpers under test

package fixture

import "testing"

// VALIDATES: checkUnversionedDroppedAnswer accepts only status=ok with
// dropped=true and no early=true, rejecting today's pre-fix early=true answer.
// PREVENTS: a vacuous observer that ignores dropped or accepts early=true.
func TestCheckUnversionedDroppedAnswer(t *testing.T) {
	if err := checkUnversionedDroppedAnswer(map[string]any{"status": "ok", "dropped": true}); err != nil {
		t.Fatalf("expected valid dropped answer to pass, got: %v", err)
	}
	for _, bad := range []struct {
		name   string
		answer map[string]any
	}{
		{"nil", nil},
		{"pre-fix early", map[string]any{"status": "ok", "early": true}},
		{"both early and dropped", map[string]any{"status": "ok", "early": true, "dropped": true}},
		{"bare ok without dropped", map[string]any{"status": "ok"}},
		{"dropped false", map[string]any{"status": "ok", "dropped": false}},
		{"wrong status", map[string]any{"status": statusError, "dropped": true}},
	} {
		if err := checkUnversionedDroppedAnswer(bad.answer); err == nil {
			t.Errorf("case %q: expected error, got nil", bad.name)
		}
	}
}

// VALIDATES: checkUnversionedAppliedAnswer accepts bare status=ok and refuses
// dropped=true or early=true.
// PREVENTS: accepting a fresh verdict that was unexpectedly dropped or buffered.
func TestCheckUnversionedAppliedAnswer(t *testing.T) {
	if err := checkUnversionedAppliedAnswer(map[string]any{"status": "ok"}); err != nil {
		t.Fatalf("expected applied answer to pass, got: %v", err)
	}
	for _, bad := range []struct {
		name   string
		answer map[string]any
	}{
		{"nil", nil},
		{"dropped", map[string]any{"status": "ok", "dropped": true}},
		{"early", map[string]any{"status": "ok", "early": true}},
		{"wrong status", map[string]any{"status": statusError}},
	} {
		if err := checkUnversionedAppliedAnswer(bad.answer); err == nil {
			t.Errorf("case %q: expected error, got nil", bad.name)
		}
	}
}

// VALIDATES: checkPrefixNotInstalled and checkPrefixInstalledWithState
// distinguish a pending route from one prematurely installed as Valid.
// PREVENTS: false green when a re-announced route is already promoted as Valid.
func TestCheckPrefixPendingAndInstalledState(t *testing.T) {
	emptyRIB := map[string]any{"routes": []any{}}
	validRIB := map[string]any{
		"routes": []any{
			map[string]any{"attributes": map[string]any{"address": "127.0.0.1", "key": "ipv4/unicast:10.0.1.0/24", "validation-state": float64(1)}},
		},
	}
	notFoundRIB := map[string]any{
		"routes": []any{
			map[string]any{"attributes": map[string]any{"address": "127.0.0.1", "key": "ipv4/unicast:10.0.1.0/24", "validation-state": float64(2)}},
		},
	}

	if err := checkPrefixNotInstalled(emptyRIB); err != nil {
		t.Fatalf("empty RIB should satisfy not-installed: %v", err)
	}
	if err := checkPrefixNotInstalled(validRIB); err == nil {
		t.Error("RIB holding Valid route must fail not-installed check")
	}
	if err := checkPrefixInstalledWithState(notFoundRIB, 2); err != nil {
		t.Fatalf("NotFound route should pass state=2 check: %v", err)
	}
	if err := checkPrefixInstalledWithState(validRIB, 1); err != nil {
		t.Fatalf("Valid route should pass state=1 check: %v", err)
	}
	if err := checkPrefixInstalledWithState(validRIB, 2); err == nil {
		t.Error("Valid route (state=1) must fail state=2 check")
	}
	if err := checkPrefixInstalledWithState(emptyRIB, 2); err == nil {
		t.Error("empty RIB must fail installed check")
	}
}
