// Design: docs/guide/graceful-restart.md -- startup reads the marker before enabling its restart window.
package bgpconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/report"
)

type doctorGRMarkerStore struct {
	storage.RestartMarkerStorage
	readErr, removeErr error
}

func (s doctorGRMarkerStore) ConsumeRestartMarkerTables(time.Time) (storage.RestartGrant, error) {
	if s.readErr != nil && !errors.Is(s.readErr, fs.ErrNotExist) {
		return storage.RestartGrant{}, fmt.Errorf("read: %w", s.readErr)
	}
	if s.removeErr != nil && !errors.Is(s.removeErr, fs.ErrNotExist) {
		return storage.RestartGrant{}, fmt.Errorf("disarm: %w", s.removeErr)
	}
	return storage.RestartGrant{}, nil
}

// VALIDATES: AC-48. An ordinary cold boot with an absent marker is healthy.
// The same startup path reports which storage operation actually failed.
// PREVENTS: silently treating a read permission failure as an ordinary boot,
// or concealing a failed cleanup that leaves the marker for the next start.
func TestBGPGRMarkerStartupReportsStorageFailure(t *testing.T) {
	for _, tc := range []struct {
		name          string
		store         doctorGRMarkerStore
		wantOperation string
	}{
		{name: "cold boot", store: doctorGRMarkerStore{readErr: fs.ErrNotExist, removeErr: fs.ErrNotExist}},
		{name: "read", store: doctorGRMarkerStore{readErr: fs.ErrPermission}, wantOperation: "read"},
		{name: "remove", store: doctorGRMarkerStore{readErr: fs.ErrNotExist, removeErr: fs.ErrPermission}, wantOperation: "disarm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			consumeGRMarker(reactor.New(&reactor.Config{}), tc.store, nil)
			var issues []report.Issue
			for _, issue := range report.Errors(0) {
				if issue.Code == "doctor-bgp-gr-marker" {
					issues = append(issues, issue)
				}
			}
			if tc.wantOperation == "" {
				assert.Empty(t, issues)
				return
			}
			require.Len(t, issues, 1)
			assert.Contains(t, strings.ToLower(issues[0].Message), tc.wantOperation)
			assert.Contains(t, issues[0].Message, fs.ErrPermission.Error())
			assert.Equal(t, "ze show errors", issues[0].Fix)
		})
	}
}
