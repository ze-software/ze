// Design: docs/guide/graceful-restart.md -- Peer Restarts
// Related: plugin_fixture_gr_retention.go -- GR retention decision helpers under test

package fixture

import (
	"encoding/json"
	"testing"
)

func makeGRStatusResult(t *testing.T, body map[string]any) commandResult13 {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal status body: %v", err)
	}
	return commandResult13{status: statusDone, raw: raw}
}

// VALIDATES: checkGRRetainedStatus requires routes-in, per-peer in count,
// stale-routes, and a gr-state row with matching restart-time.
// PREVENTS: a GR retention test passing with routes-in=0 beside a gr-state row
// or with routes retained but unmarked as stale.
func TestCheckGRRetainedStatus(t *testing.T) {
	valid := makeGRStatusResult(t, map[string]any{
		"running":      true,
		"routes-in":    3,
		"stale-routes": 3,
		"route-counts": []any{
			map[string]any{"address": "127.0.0.1", "in": 3, "out": 0},
		},
		"gr-state": []any{
			map[string]any{
				"address":      "127.0.0.1",
				"restart-time": 120,
			},
		},
	})
	if err := checkGRRetainedStatus(valid, "127.0.0.1", 3, 120); err != nil {
		t.Fatalf("valid retained status should pass: %v", err)
	}

	for _, bad := range []struct {
		name string
		body map[string]any
	}{
		{
			name: "zero routes-in beside gr-state row",
			body: map[string]any{
				"routes-in":    0,
				"stale-routes": 0,
				"route-counts": []any{map[string]any{"address": "127.0.0.1", "in": 0}},
				"gr-state":     []any{map[string]any{"address": "127.0.0.1", "restart-time": 120}},
			},
		},
		{
			name: "missing gr-state row",
			body: map[string]any{
				"routes-in":    3,
				"stale-routes": 3,
				"route-counts": []any{map[string]any{"address": "127.0.0.1", "in": 3}},
			},
		},
		{
			name: "routes retained but not marked stale",
			body: map[string]any{
				"routes-in":    3,
				"stale-routes": 0,
				"route-counts": []any{map[string]any{"address": "127.0.0.1", "in": 3}},
				"gr-state":     []any{map[string]any{"address": "127.0.0.1", "restart-time": 120}},
			},
		},
		{
			name: "wrong restart-time",
			body: map[string]any{
				"routes-in":    3,
				"stale-routes": 3,
				"route-counts": []any{map[string]any{"address": "127.0.0.1", "in": 3}},
				"gr-state":     []any{map[string]any{"address": "127.0.0.1", "restart-time": 60}},
			},
		},
	} {
		if err := checkGRRetainedStatus(makeGRStatusResult(t, bad.body), "127.0.0.1", 3, 120); err == nil {
			t.Errorf("case %q: expected error, got nil", bad.name)
		}
	}
}

// VALIDATES: checkGRRouteStale requires exactly one route row carrying
// stale=true and stale-level=1.
// PREVENTS: accepting a fresh route or missing route as GR-stale.
func TestCheckGRRouteStale(t *testing.T) {
	prefix := grRetentionPrefixes[0]
	valid := map[string]any{
		"routes": []any{
			map[string]any{"prefix": prefix, "attributes": map[string]any{"stale": true, "stale-level": float64(1)}},
		},
	}
	if err := checkGRRouteStale(valid, prefix, 1); err != nil {
		t.Fatalf("valid stale route should pass: %v", err)
	}
	for _, bad := range []struct {
		name    string
		payload map[string]any
	}{
		{"empty routes", map[string]any{"routes": []any{}}},
		{"fresh route", map[string]any{"routes": []any{map[string]any{"prefix": prefix, "attributes": map[string]any{}}}}},
		{"wrong stale level", map[string]any{"routes": []any{map[string]any{"prefix": prefix, "attributes": map[string]any{"stale": true, "stale-level": float64(2)}}}}},
		{"missing stale bool", map[string]any{"routes": []any{map[string]any{"prefix": prefix, "attributes": map[string]any{"stale-level": float64(1)}}}}},
	} {
		if err := checkGRRouteStale(bad.payload, prefix, 1); err == nil {
			t.Errorf("case %q: expected error, got nil", bad.name)
		}
	}
}

// VALIDATES: checkGRNotificationClearedStatus accepts zero routes and absent
// gr-state, and rejects any retained route or gr-state row after NOTIFICATION.
// PREVENTS: false green on RFC 4724 Section 4 negative test when GR mistakenly
// retains routes after a NOTIFICATION close.
func TestCheckGRNotificationClearedStatus(t *testing.T) {
	clean := makeGRStatusResult(t, map[string]any{
		"running":      true,
		"routes-in":    0,
		"stale-routes": 0,
		"route-counts": []any{},
	})
	if err := checkGRNotificationClearedStatus(clean, "127.0.0.1"); err != nil {
		t.Fatalf("clean cleared status should pass: %v", err)
	}
	for _, bad := range []struct {
		name string
		body map[string]any
	}{
		{
			name: "retained routes",
			body: map[string]any{"routes-in": 3, "stale-routes": 3, "route-counts": []any{map[string]any{"address": "127.0.0.1", "in": 3}}},
		},
		{
			name: "gr-state row present",
			body: map[string]any{
				"routes-in":    0,
				"stale-routes": 0,
				"gr-state":     []any{map[string]any{"address": "127.0.0.1", "restart-time": 120}},
			},
		},
	} {
		if err := checkGRNotificationClearedStatus(makeGRStatusResult(t, bad.body), "127.0.0.1"); err == nil {
			t.Errorf("case %q: expected error, got nil", bad.name)
		}
	}
}
