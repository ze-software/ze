// Design: docs/architecture/api/process-protocol.md
// Related: register_drain_protocol.go -- OSPFv3 state before and during shutdown

package fixture

import (
	"encoding/json"
	"testing"
)

// VALIDATES: the OSPFv3 shutdown observer signals readiness only when its
// single local cost-10 link can be re-originated at MaxLinkMetric.
// PREVENTS: sending SIGTERM inside MinLSInterval, or waiting for the newly
// drained LSA to age before accepting it during the two-second stop.
func TestOSPFv3DrainReadiness(t *testing.T) {
	for _, tc := range []struct {
		name     string
		row      string
		draining bool
		want     bool
	}{
		{"too young", `{"local-originated":true,"age":4,"decoded":{"links":[{"metric":10}]}}`, false, false},
		{"eligible", `{"local-originated":true,"age":5,"decoded":{"links":[{"metric":10}]}}`, false, true},
		{"wrong cost", `{"local-originated":true,"age":5,"decoded":{"links":[{"metric":11}]}}`, false, false},
		{"foreign", `{"age":5,"decoded":{"links":[{"metric":10}]}}`, false, false},
		{"two links", `{"local-originated":true,"age":5,"decoded":{"links":[{"metric":10},{"metric":10}]}}`, false, false},
		{"unchanged", `{"local-originated":true,"age":6,"decoded":{"links":[{"metric":10}]}}`, true, false},
		{"fresh drain", `{"local-originated":true,"age":0,"decoded":{"links":[{"metric":65535}]}}`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var answer ospfv3DatabaseEnvelope
			if err := json.Unmarshal([]byte(`{"databases":[{"lsas":[`+tc.row+`]}]}`), &answer); err != nil {
				t.Fatal(err)
			}
			got, detail := answer.drainState(tc.draining)
			if got != tc.want {
				t.Fatalf("matched %t, want %t (%s)", got, tc.want, detail)
			}
		})
	}
}
