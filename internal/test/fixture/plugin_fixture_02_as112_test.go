// Design: docs/architecture/api/process-protocol.md -- external dispatch retains the completed document and command failure.

package fixture

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestAS112HealthDispatchResult(t *testing.T) {
	const target = "127.0.0.2:53"
	const reason = "as112 healthcheck: 127.0.0.2:53 did not answer 10.in-addr.arpa. SOA"
	probeErr := errors.New(reason)
	healthy := json.RawMessage(`{"healthy":true,"target":"127.0.0.2:53"}`)
	unhealthy := json.RawMessage(`{"healthy":false,"target":"127.0.0.2:53"}`)
	done := &rpc.ExecuteCommandRecordAnswer{Count: 1}
	aborted := &rpc.ExecuteCommandRecordAnswer{Count: 1, Message: reason}

	cases := []struct {
		name     string
		status   string
		document json.RawMessage
		metadata *rpc.ExecuteCommandRecordAnswer
		err      error
		healthy  bool
		valid    bool
	}{
		{"healthy", rpc.VerdictDone, healthy, done, nil, true, true},
		{"DNS query failed", rpc.VerdictAborted, unhealthy, aborted, probeErr, false, true},
		{"missing healthy field", rpc.VerdictAborted, json.RawMessage(`{"target":"127.0.0.2:53"}`), aborted, probeErr, false, false},
		{"ignored explicit target", rpc.VerdictAborted, json.RawMessage(`{"healthy":false,"target":"127.0.0.1:53"}`), aborted, probeErr, false, false},
		{"unrelated transport failure", rpc.VerdictAborted, unhealthy, aborted, errors.New("connection lost at " + target), false, false},
		{"generic failure naming target", rpc.VerdictAborted, unhealthy, &rpc.ExecuteCommandRecordAnswer{Count: 1, Message: target}, errors.New(target), false, false},
		{"missing command error", rpc.VerdictAborted, unhealthy, aborted, nil, false, false},
		{"no terminator", rpc.VerdictAborted, unhealthy, nil, probeErr, false, false},
		{"error only", rpc.VerdictError, nil, &rpc.ExecuteCommandRecordAnswer{DocumentAbsent: true, Message: reason}, probeErr, false, false},
		{"wrong count", rpc.VerdictAborted, unhealthy, &rpc.ExecuteCommandRecordAnswer{Count: 2, Message: reason}, probeErr, false, false},
		{"unsuccessful probe reported done", rpc.VerdictDone, unhealthy, done, nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := sdk.DispatchResult{Status: tc.status, Data: tc.document, RecordAnswer: tc.metadata}
			got, err := checkAS112Health02(result, tc.err, target)
			if (err == nil) != tc.valid || got != tc.healthy {
				t.Fatalf("got healthy=%t, error=%v; want healthy=%t, valid=%t", got, err, tc.healthy, tc.valid)
			}
		})
	}
}
