// Design: docs/features/interfaces.md -- the saved clock survives a clean NTP stop.
// Related: register.go -- final save failure is a failed shutdown after cleanup.

package ntp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/zefs"
)

// ntpStopStore implements stateClient to capture the final-save key and supply
// its storage outcome. No other storage operation is reached by a final save.
type ntpStopStore struct {
	cause error
	keys  []string
}

func (*ntpStopStore) StateGet(context.Context, string) ([]byte, bool, error) {
	return nil, false, nil
}

func (s *ntpStopStore) StatePut(_ context.Context, key string, _ []byte) error {
	s.keys = append(s.keys, key)
	return s.cause
}

// TestNTPFinalSaveFailureStillStopsWorker preserves the write cause and recovery
// while proving the worker is stopped on both the failed and successful rail.
func TestNTPFinalSaveFailureStillStopsWorker(t *testing.T) {
	cause := errors.New("managed store is read-only")
	for _, current := range []struct {
		name  string
		cause error
	}{
		{name: "write refused", cause: cause},
		{name: "write accepted"},
	} {
		t.Run(current.name, func(t *testing.T) {
			store := &ntpStopStore{cause: current.cause}
			worker := newSyncWorker(ntpConfig{}, nil)
			worker.state = store
			worker.session.trust(testNow, time.Now()) // the final save needs a time Ze trusts
			// A completed worker still requires the stop signal and join protocol.
			// This fixture starts no synchronization or clock adjustment loop.
			close(worker.done)
			refusal := finishNTPWorker(worker)
			if current.cause == nil {
				if refusal != nil {
					t.Fatalf("successful shutdown refused: %v", refusal)
				}
			} else {
				if refusal == nil || !errors.Is(refusal, cause) {
					t.Fatalf("shutdown refusal=%v, want original managed-store cause", refusal)
				}
				if refusal.Fix() != "ze show doctor" {
					t.Errorf("shutdown recovery=%q, want ze show doctor", refusal.Fix())
				}
			}
			select {
			case <-worker.stop:
			default:
				t.Error("shutdown did not stop the worker")
			}
			if len(store.keys) != 1 {
				t.Fatalf("managed-store writes=%v, want 1", store.keys)
			}
			if store.keys[0] != zefs.KeyNTPLastTime.Pattern {
				t.Errorf("saved key=%q, want NTP last-time key", store.keys[0])
			}
		})
	}
	if refusal := finishNTPWorker(nil); refusal != nil {
		t.Errorf("no worker needs no final save: %v", refusal)
	}
}
