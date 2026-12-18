// Design: docs/architecture/plugin/rib-storage-design.md -- pipeline command refusals
package rib

import (
	"strings"
	"testing"
)

// TestPipelineParseErrorsReachCommandVerdict drives both the route and best
// pipelines on `show rib bgp`: an invalid pipeline must be refused, not
// returned as successful data.
// VALIDATES: spec-refuse-instead-of-defaulting AC-13, pipeline parse-error row.
// PREVENTS: a parser diagnostic hidden in an error-shaped payload with status done.
func TestPipelineParseErrorsReachCommandVerdict(t *testing.T) {
	for _, tc := range []struct {
		name string
		base []string
	}{
		{"request bgp rib query-routes", nil},
		{"show rib bgp | best", []string{pipeOpBest}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRIBManager(t)
			for _, bad := range []struct {
				args []string
				want string
			}{
				{[]string{"unrecognized-stage"}, "unknown keyword: unrecognized-stage"},
				{[]string{"peer"}, "unknown keyword: peer"},
				{[]string{"limit"}, "limit requires <key> <value>"},
			} {
				words := append(append([]string(nil), tc.base...), bad.args...)
				status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(words...)...)
				if status != statusError {
					t.Errorf("%v: status = %q, want error", words, status)
				}
				if err == nil {
					t.Errorf("%v: no refusal reason; data = %#v", words, data)
					continue
				}
				if !strings.Contains(err.Error(), bad.want) {
					t.Errorf("%v: reason = %q, want %q", words, err, bad.want)
				}
				if data != "" {
					t.Errorf("%v: refusal carries successful data %#v", words, data)
				}
			}
			validWords := append(append([]string(nil), tc.base...), "count")
			status, _, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(validWords...)...)
			if status != statusDone || err != nil {
				t.Errorf("valid count: status = %q, error = %v", status, err)
			}
		})
	}
}
