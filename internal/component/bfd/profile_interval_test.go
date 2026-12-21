// Design: docs/architecture/bfd.md -- timer arithmetic in microseconds.
// Related: config.go -- profileConfig.applyTo supplies the session intervals.

package bfd

import (
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
)

// VALIDATES: parse three distinct profile intervals through the YANG schema
// and check the microseconds a client session receives.
// PREVENTS: a stale key silently selecting a default, a TX/RX swap or a
// conversion to milliseconds that discards the remainder.
func TestProfileIntervalsReachSessionInMicroseconds(t *testing.T) {
	cfg, err := parseBFDConfigText(t, `bfd {
	profile access {
		desired-min-tx 80001;
		required-min-rx 90002;
		echo { desired-min-echo-tx 40003; }
	}
}`)
	if err != nil {
		t.Fatalf("parse BFD profile: %v", err)
	}

	profile := cfg.profiles["access"]
	var req api.SessionRequest
	profile.applyTo(&req)
	if req.DesiredMinTxInterval != 80_001 {
		t.Errorf("Control TX interval = %d, want 80001", req.DesiredMinTxInterval)
	}
	if req.RequiredMinRxInterval != 90_002 {
		t.Errorf("Control RX interval = %d, want 90002", req.RequiredMinRxInterval)
	}
	if req.DesiredMinEchoTxInterval != 40_003 {
		t.Errorf("Echo TX interval = %d, want 40003", req.DesiredMinEchoTxInterval)
	}
}
