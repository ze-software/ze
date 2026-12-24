package archive_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

func makeTestTree() *config.Tree {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")
	sys.Set("host", "testhost")
	return tree
}

func makeReadConfig(content []byte) func() ([]byte, *config.Tree, error) {
	return func() ([]byte, *config.Tree, error) {
		return content, makeTestTree(), nil
	}
}

// TestScheduler_BootFire verifies all time-based archives fire on boot.
//
// VALIDATES: AC-9 -- daemon boot with trigger daily fires immediately.
// PREVENTS: Boot archive being skipped.
func TestScheduler_BootFire(t *testing.T) {
	destDir := t.TempDir()
	configs := []archive.ArchiveConfig{
		{
			Name:     "daily-backup",
			Location: "file://" + destDir,
			Filename: "{archive}-boot",
			Timeout:  5 * time.Second,
			Trigger:  archive.TriggerDaily,
		},
	}

	content := []byte("system host testhost\n")
	s := archive.NewScheduler(configs, "test.conf", makeReadConfig(content), nil)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	s.Run(ctx)

	entries, err := os.ReadDir(destDir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Contains(t, entries[0].Name(), "daily-backup-boot")
}

// TestScheduler_FiltersNonTimeBased verifies manual and commit triggers are ignored.
//
// VALIDATES: Scheduler only handles daily/hourly triggers.
// PREVENTS: Manual/commit blocks firing on schedule.
func TestScheduler_FiltersNonTimeBased(t *testing.T) {
	destDir := t.TempDir()
	configs := []archive.ArchiveConfig{
		{Name: "manual", Location: "file://" + destDir, Trigger: archive.TriggerManual, Timeout: 5 * time.Second},
		{Name: "commit", Location: "file://" + destDir, Trigger: archive.TriggerCommit, Timeout: 5 * time.Second},
	}

	content := []byte("system host testhost\n")
	s := archive.NewScheduler(configs, "test.conf", makeReadConfig(content), nil)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	s.Run(ctx)

	entries, err := os.ReadDir(destDir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

// TestScheduler_OnChangeSkipsUnchanged verifies on-change skips when config unchanged.
//
// VALIDATES: AC-7 -- on-change set, config unchanged, archive skipped.
// PREVENTS: Unnecessary archives when config is stable.
func TestScheduler_OnChangeSkipsUnchanged(t *testing.T) {
	destDir := t.TempDir()
	configs := []archive.ArchiveConfig{
		{
			Name:     "hourly-check",
			Location: "file://" + destDir,
			Filename: "{archive}-{time}",
			Timeout:  5 * time.Second,
			Trigger:  archive.TriggerHourly,
			OnChange: true,
		},
	}

	content := []byte("system host testhost\n")
	readConfig := makeReadConfig(content)

	s := archive.NewScheduler(configs, "test.conf", readConfig, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	s.Run(ctx)

	entries, err := os.ReadDir(destDir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "boot fire creates one file, interval skips because unchanged")
}

// TestScheduler_EventEmission verifies event emitter is called on archive.
//
// VALIDATES: AC-12 -- archive triggers emit config/archive event.
// PREVENTS: Plugin subscribers missing archive notifications.
func TestScheduler_EventEmission(t *testing.T) {
	destDir := t.TempDir()
	configs := []archive.ArchiveConfig{
		{
			Name:     "with-event",
			Location: "file://" + destDir,
			Filename: "{archive}",
			Timeout:  5 * time.Second,
			Trigger:  archive.TriggerDaily,
		},
	}

	var eventCount atomic.Int32
	eventFn := func(name, filename string, content []byte) {
		eventCount.Add(1)
	}

	content := []byte("system host testhost\n")
	s := archive.NewScheduler(configs, "test.conf", makeReadConfig(content), eventFn)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	s.Run(ctx)

	assert.Equal(t, int32(1), eventCount.Load(), "event emitted once on boot")
}

// TestScheduler_EmptyConfigs verifies scheduler returns immediately with no configs.
//
// VALIDATES: No-op when no time-based archives are configured.
// PREVENTS: Goroutine leak or block when no configs match.
func TestScheduler_EmptyConfigs(t *testing.T) {
	s := archive.NewScheduler(nil, "test.conf", nil, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("scheduler did not return with empty configs")
	}
}

// warnCapture records every Warn and Error record logged through the default
// logger, each as its message under "msg" and its attributes by key. Safe for
// concurrent use.
type warnCapture struct {
	mu      sync.Mutex
	records []map[string]string
}

func (c *warnCapture) Enabled(context.Context, slog.Level) bool { return true }

func (c *warnCapture) Handle(_ context.Context, r slog.Record) error { //nolint:gocritic // slog.Handler interface mandates Record by value
	if r.Level < slog.LevelWarn {
		return nil
	}
	attrs := map[string]string{"msg": r.Message}
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.String()
		return true
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, attrs)
	return nil
}

func (c *warnCapture) WithAttrs([]slog.Attr) slog.Handler { return c }

func (c *warnCapture) WithGroup(string) slog.Handler { return c }

func (c *warnCapture) logged() []map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]string(nil), c.records...)
}

// captureWarns makes the default logger a warnCapture and clears the report
// bus for the test, restoring both when it ends. The test MUST NOT run in
// parallel: the default logger and the bus are process-wide.
func captureWarns(t *testing.T) *warnCapture {
	t.Helper()
	capture := &warnCapture{}
	previous := slog.Default()
	slog.SetDefault(slog.New(capture))
	report.ResetForTest()
	t.Cleanup(func() {
		slog.SetDefault(previous)
		report.ResetForTest()
	})
	return capture
}

// runBootOnce runs a scheduler over configs until its boot archive is done:
// the timeout is far below the hourly tick, so only the boot run fires.
func runBootOnce(configs []archive.ArchiveConfig, readConfig func() ([]byte, *config.Tree, error)) {
	s := archive.NewScheduler(configs, "test.conf", readConfig, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	s.Run(ctx)
}

// requireScheduledFailure checks that the run logged one Warn and raised one
// error event, both naming the scheduled-failure doctor code, the subject and
// the fix, the Warn with a why, and that both report the problem the failed
// step owes.
func requireScheduledFailure(t *testing.T, capture *warnCapture, problem, subject, fix string) {
	t.Helper()
	records := capture.logged()
	require.Len(t, records, 1, "one failed step logs one Warn")
	record := records[0]
	assert.Equal(t, problem, record["msg"])
	assert.Equal(t, archive.CodeDoctorArchiveScheduledFailed, record["code"],
		"the Warn names the doctor code ze show diagnostic describes")
	assert.NotEmpty(t, record["why"], "the Warn says why the failure matters")
	assert.Equal(t, fix, record["fix"], "the Warn names the command that fixes it")
	assert.Equal(t, subject, record["subject"])
	assert.NotEmpty(t, record["error"], "the Warn carries the error as evidence")

	events := report.Errors(0)
	require.Len(t, events, 1, "a scheduled failure is an event on the report bus too")
	assert.Equal(t, "archive", events[0].Source)
	assert.Equal(t, archive.CodeDoctorArchiveScheduledFailed, events[0].Code)
	assert.Equal(t, subject, events[0].Subject)
	assert.Equal(t, fix, events[0].Fix)
	assert.Contains(t, events[0].Message, problem)
}

// TestSchedulerFailuresNameTheirDoctorCode proves every step of a scheduled
// archive that can fail is reported under a doctor code, with why it matters
// and the command that fixes it, in the log and on the report bus.
//
// VALIDATES: ai/rules/user-facing-errors.md -- a Warn names a doctor code a
// doctor check declares (the recent-events check, through the event code
// register.go registers), and a transient problem is raised on the bus.
// METHOD: a boot run of the scheduler over a config reader that fails, over a
// location whose scheme no uploader takes, and over a filename the prune
// matcher refuses (a host name that is not valid UTF-8, as
// TestArchiveMatcher_InvalidUTF8 builds), with the default logger and the
// report bus captured.
// PREVENTS: a scheduled archive failing with a log line no doctor code
// explains, which `ze show errors` and `show doctor` never list.
func TestSchedulerFailuresNameTheirDoctorCode(t *testing.T) {
	assert.Contains(t, diagnostic.EventCodes(), archive.CodeDoctorArchiveScheduledFailed,
		"register.go declares the code for the recent-events check")

	t.Run("read", func(t *testing.T) {
		capture := captureWarns(t)
		configs := []archive.ArchiveConfig{{Name: "nightly", Location: "file://" + t.TempDir(), Timeout: 5 * time.Second, Trigger: archive.TriggerDaily}}
		runBootOnce(configs, func() ([]byte, *config.Tree, error) {
			return nil, nil, errors.New("injected read failure")
		})
		requireScheduledFailure(t, capture,
			"archive scheduler: the config could not be read, so no scheduled archive was written",
			"config", "ze config validate test.conf")
	})

	t.Run("write", func(t *testing.T) {
		capture := captureWarns(t)
		configs := []archive.ArchiveConfig{{Name: "offsite", Location: "ftp://archive.example/ze", Timeout: 5 * time.Second, Trigger: archive.TriggerHourly}}
		runBootOnce(configs, makeReadConfig([]byte("system host testhost\n")))
		requireScheduledFailure(t, capture,
			"archive scheduler: the boot archive could not be written",
			"offsite", "ze config archive offsite")
	})

	t.Run("prune", func(t *testing.T) {
		capture := captureWarns(t)
		host := "r\xff1"
		configs := []archive.ArchiveConfig{{Name: "local", Location: "file://" + t.TempDir(), Filename: "{host}", Timeout: 5 * time.Second, Trigger: archive.TriggerDaily}}
		runBootOnce(configs, func() ([]byte, *config.Tree, error) {
			tree := config.NewTree()
			sys := tree.GetOrCreateContainer("system")
			sys.Set("host", host)
			sys.Set("commit-revisions", "1")
			return []byte("system host testhost\n"), tree, nil
		})
		// A filesystem that refuses a name that is not valid UTF-8 (APFS) fails
		// the write before the prune runs, and the write's failure is then the
		// one owed; a probe file decides which outcome the host owes.
		problem := "archive scheduler: the boot archive was written, but older copies could not be removed"
		if os.WriteFile(filepath.Join(t.TempDir(), host), nil, 0o600) != nil {
			problem = "archive scheduler: the boot archive could not be written"
		}
		requireScheduledFailure(t, capture, problem, "local", "ze config archive local")
	})
}

// TestReadConfigFromPath_FileNotFound verifies error on missing file.
//
// VALIDATES: ReadConfigFromPath returns error for missing config.
// PREVENTS: Panic on missing config file.
func TestReadConfigFromPath_FileNotFound(t *testing.T) {
	readFn := archive.ReadConfigFromPath(filepath.Join(t.TempDir(), "missing.conf"))
	_, _, err := readFn()
	assert.Error(t, err)
}

// TestArchiveContentAcrossTriggers_Scheduler verifies scheduled (boot and
// hourly/daily) archives encode secrets once before dispatch, match file/POST/
// event bytes, skip unchanged plaintext sources on-change, retry after a failed
// delivery, keep successful delivery recorded when pruning fails, and support
// immutable accepted snapshots.
//
// VALIDATES: AC-1 -- scheduled triggers never leak plaintext secrets, keep
// file/POST/event payloads identical, track on-change by source digest after
// delivery success, and retry failed deliveries on the next tick.
// PREVENTS: Plaintext leakage on scheduled runs, false on-change drift from
// fresh $9$ salts, and suppressed retries after transient upload failure.
func TestArchiveContentAcrossTriggers_Scheduler(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	storedPass, err := secret.Encode("stored-sched-pass")
	require.NoError(t, err)
	const plainPass = "plaintext-sched-pass"

	rawConfig := []byte(`system {
	host sched-r1
	archive plain-dst {
		location "https://archive.example.com/plain"
		username "ops"
		password "` + plainPass + `"
	}
	archive enc-dst {
		location "https://archive.example.com/enc"
		username "ops"
		password "` + storedPass + `"
	}
}
`)
	tree, err := config.NewParser(schema).Parse(string(rawConfig))
	require.NoError(t, err)

	t.Run("boot and hourly parity plus on-change skip for plaintext source", func(t *testing.T) {
		destDir := t.TempDir()
		var httpHits atomic.Int32
		var mu sync.Mutex
		var httpBodies [][]byte

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpHits.Add(1)
			body, readErr := io.ReadAll(r.Body)
			if readErr != nil {
				t.Errorf("read HTTP body: %v", readErr)
			}
			mu.Lock()
			httpBodies = append(httpBodies, body)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		var eventMu sync.Mutex
		var events [][]byte
		eventFn := func(_, _ string, content []byte) {
			eventMu.Lock()
			events = append(events, append([]byte(nil), content...))
			eventMu.Unlock()
		}

		configs := []archive.ArchiveConfig{
			{Name: "local", Location: "file://" + destDir, Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerHourly, OnChange: true},
			{Name: "http", Location: srv.URL + "/upload", SourceAddress: "auto", Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerHourly, OnChange: true},
		}

		s := archive.NewScheduler(configs, "ze.conf", func() ([]byte, *config.Tree, error) {
			return rawConfig, tree, nil
		}, eventFn)

		ctx := context.Background()
		s.FireAllForTest(ctx)

		fileBytes, readErr := os.ReadFile(filepath.Join(destDir, "local.conf"))
		require.NoError(t, readErr)
		require.Equal(t, int32(1), httpHits.Load())
		require.Len(t, events, 2)

		assert.Equal(t, fileBytes, httpBodies[0], "file and HTTP POST must match")
		assert.Equal(t, fileBytes, events[0], "file event must match delivered bytes")
		assert.Equal(t, httpBodies[0], events[1], "HTTP event must match delivered bytes")
		assert.NotContains(t, string(fileBytes), plainPass)
		assert.Contains(t, string(fileBytes), storedPass)

		reparsed, parseErr := config.NewParser(schema).Parse(string(fileBytes))
		require.NoError(t, parseErr)
		extracted := archive.ExtractArchiveEntries(reparsed)
		require.Len(t, extracted.Valid, 2)
		assert.Equal(t, plainPass, extracted.Valid[0].Password)
		assert.Equal(t, "stored-sched-pass", extracted.Valid[1].Password)

		// Next hourly tick with identical plaintext source bytes MUST skip
		// despite re-encoding plaintext producing a different $9$ salt.
		s.FireByTriggerForTest(ctx, archive.TriggerHourly)
		assert.Equal(t, int32(1), httpHits.Load(), "unchanged plaintext source must not re-upload on-change")
		assert.Len(t, events, 2)
	})

	t.Run("failed delivery retries on next tick and emits no event on failure", func(t *testing.T) {
		capture := captureWarns(t)
		var failNext atomic.Bool
		failNext.Store(true)
		var httpHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpHits.Add(1)
			io.Copy(io.Discard, r.Body) //nolint:errcheck // drain body
			if failNext.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		var eventHits atomic.Int32
		eventFn := func(_, _ string, _ []byte) { eventHits.Add(1) }

		configs := []archive.ArchiveConfig{
			{Name: "http", Location: srv.URL + "/upload", SourceAddress: "auto", Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerHourly, OnChange: true},
		}
		s := archive.NewScheduler(configs, "ze.conf", func() ([]byte, *config.Tree, error) {
			return rawConfig, tree, nil
		}, eventFn)

		ctx := context.Background()
		s.FireAllForTest(ctx)
		assert.Equal(t, int32(1), httpHits.Load())
		assert.Zero(t, eventHits.Load(), "failed delivery must not emit archive event")
		assert.Len(t, capture.logged(), 1)

		// Server recovers; next tick with unchanged source MUST retry because
		// boot failed and did not record the source digest.
		failNext.Store(false)
		s.FireByTriggerForTest(ctx, archive.TriggerHourly)
		assert.Equal(t, int32(2), httpHits.Load(), "next tick must retry after failed delivery")
		assert.Equal(t, int32(1), eventHits.Load())

		// Subsequent tick with unchanged source MUST skip now that delivery succeeded.
		s.FireByTriggerForTest(ctx, archive.TriggerHourly)
		assert.Equal(t, int32(2), httpHits.Load(), "recorded success must suppress duplicate upload")
	})

	t.Run("pruning error keeps successful delivery recorded", func(t *testing.T) {
		capture := captureWarns(t)
		destDir := t.TempDir()
		oldTS := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for i, name := range []string{"local-20260101-000000.conf", "local-20260102-000000.conf"} {
			p := filepath.Join(destDir, name)
			require.NoError(t, os.WriteFile(p, []byte("old"), 0o600))
			ts := oldTS.Add(time.Duration(i) * 24 * time.Hour)
			require.NoError(t, os.Chtimes(p, ts, ts))
		}

		var eventHits atomic.Int32
		configs := []archive.ArchiveConfig{
			{Name: "local", Location: "file://" + destDir, Filename: "{archive}-{date}-{time}", Timeout: 5 * time.Second, Trigger: archive.TriggerHourly, OnChange: true},
		}
		s := archive.NewScheduler(configs, "ze.conf", func() ([]byte, *config.Tree, error) {
			pruneTree := config.NewTree()
			sys := pruneTree.GetOrCreateContainer("system")
			sys.Set("host", "sched-r1")
			sys.Set("commit-revisions", "1")
			return rawConfig, pruneTree, nil
		}, func(_, _ string, _ []byte) {
			eventHits.Add(1)
			// Remove directory after delivery succeeds so pruneAfterWrite fails
			// deterministically under every UID (including root).
			require.NoError(t, os.RemoveAll(destDir))
		})

		ctx := context.Background()
		s.FireAllForTest(ctx)
		require.NoError(t, os.MkdirAll(destDir, 0o700))
		assert.Equal(t, int32(1), eventHits.Load(), "delivery succeeded before prune failed")
		requireScheduledFailure(t, capture,
			"archive scheduler: the boot archive was written, but older copies could not be removed",
			"local", "ze config archive local")

		// Unchanged source on next tick MUST NOT duplicate the delivery.
		s.FireByTriggerForTest(ctx, archive.TriggerHourly)
		assert.Equal(t, int32(1), eventHits.Load(), "prune failure must leave successful delivery recorded")
	})

	t.Run("prepare failure reports scheduled error with zero deliveries or events", func(t *testing.T) {
		capture := captureWarns(t)
		destDir := t.TempDir()
		var eventHits atomic.Int32
		configs := []archive.ArchiveConfig{
			{Name: "local", Location: "file://" + destDir, Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerHourly},
		}
		s := archive.NewScheduler(configs, "ze.conf", makeReadConfig([]byte("invalid-root { broken")), func(_, _ string, _ []byte) {
			eventHits.Add(1)
		})

		s.FireAllForTest(context.Background())
		entries, readErr := os.ReadDir(destDir)
		require.NoError(t, readErr)
		assert.Empty(t, entries)
		assert.Zero(t, eventHits.Load())
		requireScheduledFailure(t, capture,
			"archive scheduler: the config could not be prepared, so no scheduled archive was written",
			"config", "ze config validate ze.conf")
	})

	t.Run("snapshot scheduler delivers immutable prepared bytes and skips unchanged", func(t *testing.T) {
		prepared, prepErr := archive.PrepareTreeContent(tree, config.FormatHierarchical, nil)
		require.NoError(t, prepErr)
		assert.NotContains(t, string(prepared), plainPass)

		var httpHits atomic.Int32
		var gotBody []byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpHits.Add(1)
			body, readErr := io.ReadAll(r.Body)
			if readErr != nil {
				t.Errorf("read body: %v", readErr)
			}
			gotBody = body
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		var eventBody []byte
		configs := []archive.ArchiveConfig{
			{Name: "http", Location: srv.URL + "/upload", SourceAddress: "auto", Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerHourly, OnChange: true},
		}
		s := archive.NewSnapshotScheduler(configs, "ze.conf", prepared, tree, func(_, _ string, content []byte) {
			eventBody = append([]byte(nil), content...)
		})

		ctx := context.Background()
		s.FireAllForTest(ctx)
		require.Equal(t, int32(1), httpHits.Load())
		assert.Equal(t, prepared, gotBody)
		assert.Equal(t, prepared, eventBody)

		s.FireByTriggerForTest(ctx, archive.TriggerHourly)
		assert.Equal(t, int32(1), httpHits.Load(), "snapshot on-change must skip unchanged snapshot")
	})
}
