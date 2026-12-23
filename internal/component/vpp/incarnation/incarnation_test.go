package incarnation

import (
	"errors"
	"testing"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

var (
	errTestGeneration = errors.New("no connection generation")
	errTestRetain     = errors.New("no process identity")
)

// failingSource is a connection whose process cannot be identified. A lease
// itself needs a live VPP peer, so only package vpp can make one.
type failingSource struct {
	generationErr error
	asked         uint64
}

func (s *failingSource) ConnectionGeneration() (uint64, error) {
	if s.generationErr != nil {
		return 0, s.generationErr
	}
	return 7, nil
}

func (s *failingSource) RetainProcessForGeneration(generation uint64) (*vppcomp.ProcessLease, error) {
	s.asked = generation
	return nil, errTestRetain
}

// VALIDATES: a VPP process that cannot be identified is reported by Record and
// is never "the same" afterwards.
// PREVENTS: a backend that trusts indexes from an earlier VPP process because
// the comparison failed.
func TestTrackerDoesNotTrustAnUnidentifiedProcess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source *failingSource
		want   error
	}{
		{"the connection has no generation", &failingSource{generationErr: errTestGeneration}, errTestGeneration},
		{"the process has no identity", &failingSource{}, errTestRetain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tracker Tracker
			if tracker.Same(tc.source) {
				t.Error("Same before any Record = true, want false")
			}
			if err := tracker.Record(tc.source); !errors.Is(err, tc.want) {
				t.Errorf("Record = %v, want %v", err, tc.want)
			}
			if tracker.Same(tc.source) {
				t.Error("Same after a failed Record = true, want false")
			}
		})
	}
}

// VALIDATES: Record identifies the process of the generation the source is on.
// PREVENTS: a lease on the process of another connection.
func TestTrackerRecordAsksForTheCurrentGeneration(t *testing.T) {
	var tracker Tracker
	source := &failingSource{}
	if err := tracker.Record(source); !errors.Is(err, errTestRetain) {
		t.Fatalf("Record = %v, want %v", err, errTestRetain)
	}
	if source.asked != 7 {
		t.Errorf("Record asked for generation %d, want 7", source.asked)
	}
}

// VALIDATES: Close is safe with nothing remembered, and more than once.
// PREVENTS: a backend that panics when it stops before it met a VPP.
func TestTrackerCloseIsIdempotent(t *testing.T) {
	var tracker Tracker
	for range 2 {
		if err := tracker.Close(); err != nil {
			t.Errorf("Close = %v, want nil", err)
		}
	}
}
