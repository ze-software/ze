// Design: docs/guide/config-archive.md -- archive outbound source-address tests
// Related: archive.go -- ToHTTP, parseArchiveSource, archiveHTTPClientForSource
// Related: scheduler.go -- skipUnusableArchiveSource

package archive_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
)

// TestArchiveToHTTPSourceBinding verifies ToHTTP binds the configured source
// address and refuses missing, unspecified, and listener values before sending
// any request.
//
// VALIDATES: AC-4, AC-28 -- ToHTTP binds 127.0.0.2 and rejects unstated,
// 0.0.0.0, and listener values with zero requests sent.
// PREVENTS: HTTP(S) archive uploads falling back to OS-chosen source addresses.
func TestArchiveToHTTPSourceBinding(t *testing.T) {
	var hits atomic.Int32
	var seen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		seen.Store(r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	for _, rawSrc := range []string{"", "0.0.0.0", "listener"} {
		err := archive.ToHTTP([]byte("system { host r1; }\n"), &archive.ArchiveConfig{
			Name:          "offsite",
			Location:      srv.URL + "/upload",
			SourceAddress: rawSrc,
			Timeout:       5 * time.Second,
		}, "r1.conf")
		require.Error(t, err, "source %q must be refused", rawSrc)
	}
	assert.Zero(t, hits.Load(), "refused sources must send zero requests")

	err := archive.ToHTTP([]byte("system { host r1; }\n"), &archive.ArchiveConfig{
		Name:          "offsite",
		Location:      srv.URL + "/upload",
		SourceAddress: "127.0.0.2",
		Timeout:       5 * time.Second,
	}, "r1.conf")
	require.NoError(t, err)
	assert.Equal(t, int32(1), hits.Load())
	remote, _ := seen.Load().(string)
	assert.Contains(t, remote, "127.0.0.2:")
}

// TestArchiveSchedulerSkipsUnusableSourceAndKeepsHealthy verifies AC-16 and
// AC-27: a file:// archive without source-address succeeds alongside an HTTP
// archive with a valid source while an HTTP archive lacking source-address is
// skipped without sending any request.
//
// VALIDATES: AC-16, AC-27 -- file:// needs no source-address; unusable HTTP
// archive is skipped while healthy siblings upload.
// PREVENTS: one archive lacking source-address blocking sibling uploads or
// requiring source-address on file:// destinations.
func TestArchiveSchedulerSkipsUnusableSourceAndKeepsHealthy(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	configs := []archive.ArchiveConfig{
		{
			Name:     "local",
			Location: "file://" + dir,
			Trigger:  archive.TriggerDaily,
		},
		{
			Name:     "unconfigured-source",
			Location: srv.URL + "/bad",
			Trigger:  archive.TriggerDaily,
		},
		{
			Name:          "healthy-http",
			Location:      srv.URL + "/good",
			SourceAddress: "127.0.0.2",
			Timeout:       5 * time.Second,
			Trigger:       archive.TriggerDaily,
		},
	}

	raw := []byte("system { host r1; }\n")
	sched := archive.NewSnapshotScheduler(configs, filepath.Join(dir, "ze.conf"), raw, config.NewTree(), nil)
	sched.FireAllForTest(t.Context())

	assert.Equal(t, int32(1), hits.Load(), "only healthy-http must receive an upload")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "file:// archive must succeed with no source-address")
}
