package archive_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/core/redact"
)

// --- FormatFilename tests ---

// TestFormatFilename verifies token substitution in filename format.
//
// VALIDATES: Token substitution produces correct filename with .conf extension.
// PREVENTS: Malformed archive filenames breaking retrieval.
func TestFormatFilename(t *testing.T) {
	sys := system.SystemConfig{Host: "router1", Domain: "dc1.example.com"}
	ts := time.Date(2026, 3, 9, 14, 30, 45, 0, time.UTC)

	name := archive.FormatFilename("{name}-{host}-{date}-{time}", "myconfig.conf", &sys, "backup", ts)
	assert.Equal(t, "myconfig-router1-20260309-143045.conf", name)
}

// TestFormatFilename_Default verifies default format when none specified.
//
// VALIDATES: Empty format string uses default "{name}-{host}-{date}-{time}".
// PREVENTS: Empty filename when format is omitted from config.
func TestFormatFilename_Default(t *testing.T) {
	sys := system.SystemConfig{Host: "host1"}
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	name := archive.FormatFilename("", "config.conf", &sys, "test", ts)
	assert.Equal(t, "config-host1-20260101-000000.conf", name)
}

// TestFormatFilename_AllTokens verifies all 6 tokens are substituted.
//
// VALIDATES: All tokens ({name}, {host}, {domain}, {date}, {time}, {archive}) work.
// PREVENTS: Token left unsubstituted in filename.
func TestFormatFilename_AllTokens(t *testing.T) {
	sys := system.SystemConfig{Host: "r1", Domain: "lab.net"}
	ts := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

	name := archive.FormatFilename(
		"{name}_{host}_{domain}_{date}_{time}_{archive}",
		"test.conf", &sys, "offsite", ts,
	)
	assert.Equal(t, "test_r1_lab.net_20260310_120000_offsite.conf", name)
}

// TestFormatFilename_NoExtension verifies basename extraction without extension.
//
// VALIDATES: Basename extraction works with no file extension.
// PREVENTS: Extension logic breaking on extensionless filenames.
func TestFormatFilename_NoExtension(t *testing.T) {
	sys := system.SystemConfig{Host: "host"}
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	name := archive.FormatFilename("{name}-{host}", "config", &sys, "test", ts)
	assert.Equal(t, "config-host.conf", name)
}

// --- ToFile tests ---

// TestToFile verifies file:// upload creates archive copy.
//
// VALIDATES: file:// scheme creates a copy with correct name in target directory.
// PREVENTS: File archive silently failing or writing to wrong location.
func TestToFile(t *testing.T) {
	content := []byte("bgp { local-as 65000; }")
	destDir := t.TempDir()

	err := archive.ToFile(content, destDir, "test-router1-20260309-143045.conf")
	require.NoError(t, err)

	expectedPath := filepath.Join(destDir, "test-router1-20260309-143045.conf")
	data, readErr := os.ReadFile(expectedPath)
	require.NoError(t, readErr)
	assert.Equal(t, content, data)
}

// TestToFile_CreatesSubdir verifies MkdirAll creates missing subdirectories.
//
// VALIDATES: ToFile creates missing parent directories.
// PREVENTS: Failure when archive directory doesn't pre-exist.
func TestToFile_CreatesSubdir(t *testing.T) {
	base := t.TempDir()
	subDir := filepath.Join(base, "deep", "nested", "dir")

	err := archive.ToFile([]byte("data"), subDir, "test.conf")
	require.NoError(t, err)

	data, readErr := os.ReadFile(filepath.Join(subDir, "test.conf"))
	require.NoError(t, readErr)
	assert.Equal(t, []byte("data"), data)
}

// TestToFile_PermissionError verifies error on unwritable path.
//
// VALIDATES: Unwritable destination directory produces clear error.
// PREVENTS: Silent failure or panic on permission errors.
func TestToFile_PermissionError(t *testing.T) {
	destDir := t.TempDir()
	err := archive.ToFile([]byte("data"), destDir, ".")
	assert.Error(t, err)
}

// --- ToHTTP tests ---

// TestToHTTP verifies HTTP POST upload.
//
// VALIDATES: HTTP archive sends config as POST with text/plain Content-Type.
// PREVENTS: Wrong HTTP method, content type, or body.
func TestToHTTP(t *testing.T) {
	var receivedBody string
	var receivedContentType string
	var receivedMethod string
	var receivedFilename string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedMethod = r.Method
		receivedContentType = r.Header.Get("Content-Type")
		receivedFilename = r.Header.Get("X-Archive-Filename")
		data, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			t.Fatalf("failed to read request body: %v", readErr)
		}
		receivedBody = string(data)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	content := []byte("bgp { local-as 65000; }")
	err := archive.ToHTTP(content, &archive.ArchiveConfig{
		Name:          "backup",
		Location:      server.URL,
		SourceAddress: "auto",
		Timeout:       5 * time.Second,
	}, "test-router1-20260309-143045.conf")
	require.NoError(t, err)

	assert.Equal(t, "POST", receivedMethod)
	assert.Equal(t, "text/plain", receivedContentType)
	assert.Equal(t, string(content), receivedBody)
	assert.Equal(t, "test-router1-20260309-143045.conf", receivedFilename)
}

// TestToHTTP_ServerError verifies error handling on non-2xx response.
//
// VALIDATES: Non-2xx HTTP responses produce an error.
// PREVENTS: Silent acceptance of failed uploads.
func TestToHTTP_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	err := archive.ToHTTP([]byte("data"), &archive.ArchiveConfig{
		Name:          "backup",
		Location:      server.URL,
		SourceAddress: "auto",
		Timeout:       5 * time.Second,
	}, "test.conf")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

// TestToHTTP_Unreachable verifies error on connection failure.
//
// VALIDATES: Unreachable HTTPS server produces timeout/connection error.
// PREVENTS: Hanging on unreachable servers.
func TestToHTTP_Unreachable(t *testing.T) {
	err := archive.ToHTTP([]byte("data"), &archive.ArchiveConfig{
		Name:          "backup",
		Location:      "https://192.0.2.1:9999/archive",
		SourceAddress: "auto",
		Timeout:       100 * time.Millisecond,
	}, "test.conf")
	assert.Error(t, err)
}

// TestToHTTP_RefusesRedirect verifies the upload follows no redirect.
//
// VALIDATES: when the configured server answers the POST with a redirect, the
// upload is refused with an error that names the status, the Location the
// server answered with (resolved and redacted), and the `set` command that
// configures it; the target never receives a request. The cases cover the two
// statuses on which Go's default client re-sends the body (307, 308), the
// three on which it re-sends a body-less GET whose 2xx then reads as a
// successful upload (301, 302, 303), a target on the same host, and a target
// whose URL carries a password. TestToHTTP covers the 2xx answer.
// PREVENTS: the whole config, with its reversible $9$ secrets, reaching a host
// or a scheme the operator never configured, because a compromised endpoint or
// anyone able to inject a redirect named it.
func TestToHTTP_RefusesRedirect(t *testing.T) {
	content := []byte("system { authentication { user admin { password $9$secret; } } }")

	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		io.Copy(io.Discard, r.Body) //nolint:errcheck // the request is the evidence, not its body
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	targetHost := strings.TrimPrefix(target.URL, "http://")

	tests := []struct {
		name     string
		status   int
		location string // the Location header; a leading "/" names a path on the origin
	}{
		{"307 to another host", http.StatusTemporaryRedirect, target.URL + "/configs"},
		{"308 to another host", http.StatusPermanentRedirect, target.URL + "/configs"},
		{"301 to another host", http.StatusMovedPermanently, target.URL + "/configs"},
		{"302 to another host", http.StatusFound, target.URL + "/configs"},
		{"303 to another host", http.StatusSeeOther, target.URL + "/configs"},
		{"307 to the same host", http.StatusTemporaryRedirect, "/moved"},
		{"308 to a URL with a password", http.StatusPermanentRedirect, "http://admin:s3cret@" + targetHost + "/configs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			targetHits.Store(0)
			var movedHits atomic.Int32
			var originBody atomic.Value
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/moved" {
					movedHits.Add(1)
					w.WriteHeader(http.StatusOK)
					return
				}
				data, readErr := io.ReadAll(r.Body)
				if readErr != nil {
					t.Errorf("origin read body: %v", readErr)
				}
				originBody.Store(string(data))
				w.Header().Set("Location", tt.location)
				w.WriteHeader(tt.status)
			}))
			defer origin.Close()

			wantTarget := tt.location
			if strings.HasPrefix(tt.location, "/") {
				wantTarget = origin.URL + tt.location
			}
			wantTarget = archive.RedactURL(wantTarget)

			err := archive.ToHTTP(content, &archive.ArchiveConfig{
				Name:          "backup",
				Location:      origin.URL + "/upload",
				SourceAddress: "auto",
				Timeout:       5 * time.Second,
			}, "test.conf")
			require.Error(t, err, "a redirect must refuse the upload, never follow it")

			assert.Equal(t, string(content), originBody.Load(), "the configured server received the upload")
			assert.Zero(t, targetHits.Load(), "the redirect target must receive no request")
			assert.Zero(t, movedHits.Load(), "a same-host redirect must not be followed either")

			msg := err.Error()
			assert.Contains(t, msg, "redirect")
			assert.Contains(t, msg, strconv.Itoa(tt.status))
			assert.Contains(t, msg, wantTarget)
			assert.Contains(t, msg, "set system archive backup location "+wantTarget)
			assert.NotContains(t, msg, "s3cret", "the Location the server named is redacted")
		})
	}
}

// --- NewNotifier tests ---

// TestNewNotifier verifies the constructor creates a working notifier.
//
// VALIDATES: NewNotifier creates a notifier that writes to file:// locations.
// PREVENTS: Constructor returning a non-functional notifier.
func TestNewNotifier(t *testing.T) {
	destDir := t.TempDir()
	sys := system.SystemConfig{Host: "myhost"}
	configs := []archive.ArchiveConfig{
		{
			Name:     "test-backup",
			Location: "file://" + destDir,
			Filename: "{name}-{host}-{date}-{time}",
			Timeout:  30 * time.Second,
			Trigger:  archive.TriggerCommit,
		},
	}

	notifier := archive.NewNotifier("test.conf", configs, &sys, nil)
	errs := notifier([]byte("system host myhost\n"))
	assert.Empty(t, errs)

	entries, readErr := os.ReadDir(destDir)
	require.NoError(t, readErr)
	assert.Len(t, entries, 1)
	assert.Contains(t, entries[0].Name(), "test-myhost-")
}

// TestNewNotifier_EventEmission verifies event emitter is called on successful archive.
//
// VALIDATES: AC-12 -- archive event emitted for plugin subscribers.
// PREVENTS: Event emission being silently skipped.
func TestNewNotifier_EventEmission(t *testing.T) {
	destDir := t.TempDir()
	sys := system.SystemConfig{Host: "evhost"}
	configs := []archive.ArchiveConfig{
		{
			Name:     "ev-test",
			Location: "file://" + destDir,
			Filename: "{archive}",
			Timeout:  5 * time.Second,
			Trigger:  archive.TriggerCommit,
		},
	}

	var emittedName, emittedFilename string
	var emittedContent []byte
	eventFn := func(name, filename string, content []byte) {
		emittedName = name
		emittedFilename = filename
		emittedContent = content
	}

	notifier := archive.NewNotifier("test.conf", configs, &sys, eventFn)
	errs := notifier([]byte("system host evhost\n"))
	assert.Empty(t, errs)
	assert.Equal(t, "ev-test", emittedName)
	assert.Equal(t, "ev-test.conf", emittedFilename)
	assert.Equal(t, []byte("system host evhost\n"), emittedContent)
}

// --- ExtractConfigs tests ---

// TestExtractConfigs verifies named block extraction from config tree.
//
// VALIDATES: Named archive blocks are extracted with all fields from system.archive.
// PREVENTS: Config-driven archive locations being inaccessible.
func TestExtractConfigs(t *testing.T) {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")
	entry := config.NewTree()
	entry.Set("location", "file:///backups")
	entry.Set("trigger", "commit")
	entry.Set("filename", "{name}-{host}")
	entry.Set("timeout", "10s")
	entry.Set("on-change", "true")
	sys.AddListEntry("archive", "local-backup", entry)

	configs, err := archive.ExtractConfigs(tree)
	require.NoError(t, err)
	require.Len(t, configs, 1)

	ac := configs[0]
	assert.Equal(t, "local-backup", ac.Name)
	assert.Equal(t, "file:///backups", ac.Location)
	assert.Equal(t, "{name}-{host}", ac.Filename)
	assert.Equal(t, 10*time.Second, ac.Timeout)
	assert.Equal(t, "commit", ac.Trigger)
	assert.True(t, ac.OnChange)
}

// TestExtractConfigs_Defaults verifies default values for optional fields.
//
// VALIDATES: Missing optional fields get correct defaults.
// PREVENTS: Zero-value defaults causing unexpected behavior.
func TestExtractConfigs_Defaults(t *testing.T) {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")
	entry := config.NewTree()
	entry.Set("location", "file:///backups")
	sys.AddListEntry("archive", "minimal", entry)

	configs, err := archive.ExtractConfigs(tree)
	require.NoError(t, err)
	require.Len(t, configs, 1)

	ac := configs[0]
	assert.Equal(t, "minimal", ac.Name)
	assert.Equal(t, "file:///backups", ac.Location)
	assert.Equal(t, archive.DefaultFilenameFormat, ac.Filename)
	assert.Equal(t, 30*time.Second, ac.Timeout)
	assert.Equal(t, "manual", ac.Trigger)
	assert.False(t, ac.OnChange)
}

// TestExtractConfigs_MultipleBlocks verifies multiple named blocks extraction.
//
// VALIDATES: Multiple named archive blocks are all extracted correctly.
// PREVENTS: Only first or last block being returned.
func TestExtractConfigs_MultipleBlocks(t *testing.T) {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")

	e1 := config.NewTree()
	e1.Set("location", "file:///local")
	e1.Set("trigger", "commit")
	sys.AddListEntry("archive", "local", e1)

	e2 := config.NewTree()
	e2.Set("location", "https://server/archive")
	e2.Set("trigger", "daily")
	e2.Set("on-change", "true")
	sys.AddListEntry("archive", "offsite", e2)

	configs, err := archive.ExtractConfigs(tree)
	require.NoError(t, err)
	require.Len(t, configs, 2)

	assert.Equal(t, "local", configs[0].Name)
	assert.Equal(t, "file:///local", configs[0].Location)
	assert.Equal(t, "commit", configs[0].Trigger)

	assert.Equal(t, "offsite", configs[1].Name)
	assert.Equal(t, "https://server/archive", configs[1].Location)
	assert.Equal(t, "daily", configs[1].Trigger)
	assert.True(t, configs[1].OnChange)
}

// TestExtractConfigs_NoSystem verifies nil return when no system block exists.
//
// VALIDATES: Missing system block returns nil.
// PREVENTS: Panic on configs without system block.
func TestExtractConfigs_NoSystem(t *testing.T) {
	tree := config.NewTree()
	configs, err := archive.ExtractConfigs(tree)
	require.NoError(t, err)
	assert.Nil(t, configs)
}

// TestExtractConfigs_InvalidTimeoutRefused verifies an invalid timeout is an
// error naming the entry, never the 30s default.
//
// VALIDATES: a timeout that is not a Go duration, and one that is not above
// zero, each make ExtractConfigs fail with the entry name and the value.
// PREVENTS: `timeout "5 minutes"` running every upload with a silent 30s.
func TestExtractConfigs_InvalidTimeoutRefused(t *testing.T) {
	for _, value := range []string{"5 minutes", "0s", "-1s"} {
		t.Run(value, func(t *testing.T) {
			tree := config.NewTree()
			sys := tree.GetOrCreateContainer("system")
			entry := config.NewTree()
			entry.Set("location", "https://server/archive")
			entry.Set("timeout", value)
			sys.AddListEntry("archive", "offsite", entry)

			configs, err := archive.ExtractConfigs(tree)
			require.Error(t, err)
			assert.Nil(t, configs)
			assert.Contains(t, err.Error(), "archive offsite")
			assert.Contains(t, err.Error(), value)
		})
	}
}

// --- FilterByTrigger tests ---

// TestCommitTriggerFilter verifies only commit-triggered blocks are selected.
//
// VALIDATES: FilterByTrigger("commit") returns only commit blocks.
// PREVENTS: Manual/daily/hourly blocks firing on editor commit.
func TestCommitTriggerFilter(t *testing.T) {
	configs := []archive.ArchiveConfig{
		{Name: "a", Trigger: "commit"},
		{Name: "b", Trigger: "manual"},
		{Name: "c", Trigger: "daily"},
		{Name: "d", Trigger: "commit"},
	}

	filtered := archive.FilterByTrigger(configs, "commit")
	require.Len(t, filtered, 2)
	assert.Equal(t, "a", filtered[0].Name)
	assert.Equal(t, "d", filtered[1].Name)
}

// --- ChangeTracker tests ---

// TestChangeTracker verifies hash-based change detection for unchanged content.
//
// VALIDATES: Same content reports no change on second call.
// PREVENTS: Unnecessary archives when config hasn't changed.
func TestChangeTracker(t *testing.T) {
	ct := archive.NewChangeTracker()
	content := []byte("bgp { local-as 65000; }")

	// First call: always changed (boot)
	assert.True(t, ct.HasChanged("test", content))
	// Second call: same content, not changed
	assert.False(t, ct.HasChanged("test", content))
}

// TestChangeTracker_Changed verifies different content is detected.
//
// VALIDATES: Different content is detected as changed.
// PREVENTS: Stale hash causing missed archives after config edit.
func TestChangeTracker_Changed(t *testing.T) {
	ct := archive.NewChangeTracker()

	ct.HasChanged("test", []byte("version 1"))
	assert.True(t, ct.HasChanged("test", []byte("version 2")))
}

// TestChangeTracker_Boot verifies first check always reports changed.
//
// VALIDATES: First HasChanged call for a name always returns true.
// PREVENTS: Boot archive being skipped due to empty baseline.
func TestChangeTracker_Boot(t *testing.T) {
	ct := archive.NewChangeTracker()
	assert.True(t, ct.HasChanged("new-archive", []byte("any content")))
}

// TestChangeTracker_IndependentNames verifies per-name tracking.
//
// VALIDATES: Different archive names have independent change tracking.
// PREVENTS: One archive's hash affecting another's change detection.
func TestChangeTracker_IndependentNames(t *testing.T) {
	ct := archive.NewChangeTracker()
	content := []byte("same content")

	ct.HasChanged("a", content)
	ct.HasChanged("b", content)

	// Both should report not changed for same content
	assert.False(t, ct.HasChanged("a", content))
	assert.False(t, ct.HasChanged("b", content))

	// New name should report changed
	assert.True(t, ct.HasChanged("c", content))
}

// --- ArchiveMatcher tests ---

// TestArchiveMatcher checks which names the matcher accepts for one block.
//
// VALIDATES: a name matches only when it is the whole format with {date} as 8
// digits, {time} as 6 digits and every other token as its literal value.
// PREVENTS: pruning a file that only shares a prefix, a suffix or a shape with
// this block's archive copies.
func TestArchiveMatcher(t *testing.T) {
	sys := system.SystemConfig{Host: "router1", Domain: "example.net"}
	tests := []struct {
		format string
		file   string
		want   bool
	}{
		{"{name}-{host}-{date}-{time}", "ze-router1-20261007-120001.conf", true},
		{"{name}-{host}-{date}-{time}", "ze-router1-2026107-120001.conf", false},
		{"{name}-{host}-{date}-{time}", "ze-router1-20261007-1200011.conf", false},
		{"{name}-{host}-{date}-{time}", "ze-router1-2026100a-120001.conf", false},
		{"{name}-{host}-{date}-{time}", "ze-router1-20261007-120001.conf.bak", false},
		{"{name}-{host}-{date}-{time}", "old-ze-router1-20261007-120001.conf", false},
		{"{name}-{host}-{date}-{time}", "ze-router2-20261007-120001.conf", false},
		{"{date}-{name}", "20261007-ze.conf", true},
		{"{date}-{name}", "foo.conf", false},
		{"{date}-{name}", "20261007-other.conf", false},
		{"{host}.{domain}-{date}", "router1.example.net-20261007.conf", true},
		{"{host}.{domain}-{date}", "router1Xexample.net-20261007.conf", false},
		{"{time}-{archive}", "120001-backup.conf", true},
		{"{time}-{archive}", "120001-offsite.conf", false},
		{"", "ze-router1-20261007-120001.conf", true},
	}
	for _, tt := range tests {
		matcher := matcherFor(t, tt.format, &sys, "backup")
		assert.Equal(t, tt.want, matcher.MatchString(tt.file), "format %q file %q", tt.format, tt.file)
	}
}

// TestArchiveMatcher_NoTimeTokens checks a format that names one fixed file.
//
// VALIDATES: the matcher accepts exactly that file, so pruning never removes
// it and never touches anything else in the directory.
// PREVENTS: a format without {date} or {time} widening to other files.
func TestArchiveMatcher_NoTimeTokens(t *testing.T) {
	sys := system.SystemConfig{Host: "r1"}
	matcher := matcherFor(t, "{name}-{host}", &sys, "backup")
	assert.True(t, matcher.MatchString("ze-r1.conf"))
	assert.False(t, matcher.MatchString("ze-r1.conf.conf"))
	assert.False(t, matcher.MatchString("ze-r1-20261007.conf"))

	dir := t.TempDir()
	for _, name := range []string{"ze-r1.conf", "foo.conf"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600))
	}
	require.NoError(t, archive.PruneFileArchives("file://"+dir, 1, matcher))
	assert.ElementsMatch(t, []string{"ze-r1.conf", "foo.conf"}, dirNames(t, dir))
}

// TestArchiveMatcher_PrunesRealFilenames prunes files FormatFilename names at
// real timestamps, beside foreign .conf files that are older than all of them.
//
// VALIDATES: commit-revisions removes the oldest archive copy for the default
// format and for {date} or {time} at the start, middle and end of the format.
// PREVENTS: a format starting with a time token matching every .conf file in
// the directory, and a matcher that matches no real archive name.
func TestArchiveMatcher_PrunesRealFilenames(t *testing.T) {
	sys := system.SystemConfig{Host: "r1", Domain: "example.net"}
	tests := []struct {
		name   string
		format string
	}{
		{"default format", ""},
		{"default format spelled out", archive.DefaultFilenameFormat},
		{"date then time", "{archive}-{date}-{time}"},
		{"time before date", "{name}-{time}-{date}"},
		{"date only, last", "{host}.{domain}-{date}"},
		{"time only, last", "{name}{time}"},
		{"date first", "{date}-{time}-{name}"},
		{"time first", "{time}-{archive}"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			foreign := writeForeignConfs(t, dir)
			written := writeArchiveCopies(t, dir, tt.format, &sys, "backup")

			require.NoError(t, archive.PruneFileArchives("file://"+dir, 2, matcherFor(t, tt.format, &sys, "backup")))

			want := append([]string{written[1], written[2]}, foreign...)
			assert.ElementsMatch(t, want, dirNames(t, dir))
		})
	}
}

// TestArchiveMatcher_DateFirstSparesOtherFiles prunes a format that starts
// with {date} in a directory holding an operator file and another block's copies.
//
// VALIDATES: only this block's copies are counted and removed.
// PREVENTS: an empty filename prefix that counts and deletes every .conf file.
func TestArchiveMatcher_DateFirstSparesOtherFiles(t *testing.T) {
	sys := system.SystemConfig{Host: "r1"}
	dir := t.TempDir()
	foreign := writeForeignConfs(t, dir)
	other := writeArchiveCopies(t, dir, "{date}-{archive}", &sys, "offsite")
	own := writeArchiveCopies(t, dir, "{date}-{name}", &sys, "backup")

	require.NoError(t, archive.PruneFileArchives("file://"+dir, 1, matcherFor(t, "{date}-{name}", &sys, "backup")))

	want := append(append([]string{own[2]}, other...), foreign...)
	assert.ElementsMatch(t, want, dirNames(t, dir))
}

// TestArchiveMatcher_SharedDirectory prunes two blocks that write to one
// directory with one format that holds {archive}.
//
// VALIDATES: each block counts and prunes only its own copies.
// PREVENTS: one block's pruning removing the other block's archives.
func TestArchiveMatcher_SharedDirectory(t *testing.T) {
	sys := system.SystemConfig{Host: "r1"}
	format := "{date}-{time}-{archive}"
	dir := t.TempDir()
	local := writeArchiveCopies(t, dir, format, &sys, "local")
	offsite := writeArchiveCopies(t, dir, format, &sys, "offsite")

	require.NoError(t, archive.PruneFileArchives("file://"+dir, 2, matcherFor(t, format, &sys, "local")))
	assert.ElementsMatch(t, append([]string{local[1], local[2]}, offsite...), dirNames(t, dir))

	require.NoError(t, archive.PruneFileArchives("file://"+dir, 2, matcherFor(t, format, &sys, "offsite")))
	assert.ElementsMatch(t, []string{local[1], local[2], offsite[1], offsite[2]}, dirNames(t, dir))
}

// archiveStamps are three real write times, oldest first, crossing midnight.
var archiveStamps = []time.Time{
	time.Date(2026, 10, 5, 23, 59, 58, 0, time.UTC),
	time.Date(2026, 10, 6, 9, 15, 0, 0, time.UTC),
	time.Date(2026, 10, 7, 12, 0, 1, 0, time.UTC),
}

// writeArchiveCopies writes one archive copy per archiveStamps entry, named by
// FormatFilename and dated by its stamp, and returns the names oldest first.
func writeArchiveCopies(t *testing.T, dir, format string, sys *system.SystemConfig, archiveName string) []string {
	t.Helper()
	var written []string
	for _, ts := range archiveStamps {
		name := archive.FormatFilename(format, "ze.conf", sys, archiveName, ts)
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(name), 0o600))
		require.NoError(t, os.Chtimes(path, ts, ts))
		written = append(written, name)
	}
	return written
}

// writeForeignConfs writes .conf files no archive block wrote, older than every
// archive copy, so a matcher that admits them would prune them first.
func writeForeignConfs(t *testing.T, dir string) []string {
	t.Helper()
	names := []string{"foo.conf", "other-backup.conf", "20260101.conf"}
	old := archiveStamps[0].Add(-time.Hour)
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
		require.NoError(t, os.Chtimes(path, old, old))
	}
	return names
}

// dirNames lists the entry names in dir.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// matcherFor builds the matcher of one archive block for ze.conf.
func matcherFor(t *testing.T, format string, sys *system.SystemConfig, archiveName string) *regexp.Regexp {
	t.Helper()
	matcher, err := archive.ArchiveMatcher(format, "ze.conf", sys, archiveName)
	require.NoError(t, err)
	return matcher
}

// TestArchiveMatcher_InvalidUTF8 builds a matcher from a host name that is not
// valid UTF-8, directly and through a notifier commit with commit-revisions set.
//
// VALIDATES: the matcher reports an error, and the notifier returns it as the
// block's error after writing the copy, without pruning.
// PREVENTS: a panic in the daemon's archive path from regexp.MustCompile, which
// refuses a pattern that is not valid UTF-8.
//
// A filesystem that refuses a name that is not valid UTF-8 (APFS answers
// "illegal byte sequence") fails the copy before the matcher runs. There the
// notifier MUST return that write error as the block's error, with no copy
// written and nothing pruned; a probe file decides which outcome the host owes.
func TestArchiveMatcher_InvalidUTF8(t *testing.T) {
	sys := system.SystemConfig{Host: "r\xff1", CommitRevisions: 1}
	_, err := archive.ArchiveMatcher(archive.DefaultFilenameFormat, "ze.conf", &sys, "backup")
	require.Error(t, err)

	dir := t.TempDir()
	foreign := writeForeignConfs(t, dir)
	configs := []archive.ArchiveConfig{{Name: "backup", Location: "file://" + dir, Filename: "{date}-{host}", Trigger: archive.TriggerCommit}}
	errs := archive.NewNotifier("ze.conf", configs, &sys, nil)([]byte("system host r1\n"))
	require.Len(t, errs, 1)

	probeErr := os.WriteFile(filepath.Join(t.TempDir(), sys.Host), nil, 0o600)
	if probeErr == nil {
		assert.ErrorContains(t, errs[0], "archive backup: archive filename matcher")
		assert.Len(t, dirNames(t, dir), len(foreign)+1)
		return
	}
	assert.ErrorContains(t, errs[0], "archive backup: archive to file")
	var refusal *os.PathError
	require.ErrorAs(t, probeErr, &refusal)
	assert.ErrorContains(t, errs[0], refusal.Err.Error())
	assert.Len(t, dirNames(t, dir), len(foreign))
}

// TestNewNotifier_Prunes commits once through a notifier with commit-revisions
// 2 and a format that starts with {date}, beside two older copies.
//
// VALIDATES: the editor-commit path prunes to the cap and leaves the .conf
// files no archive block wrote.
// PREVENTS: pruning wired on the scheduler paths but not on the notifier.
func TestNewNotifier_Prunes(t *testing.T) {
	sys := system.SystemConfig{Host: "r1", CommitRevisions: 2}
	dir := t.TempDir()
	foreign := writeForeignConfs(t, dir)
	copies := writeArchiveCopies(t, dir, "{date}-{time}-{host}", &sys, "backup")
	configs := []archive.ArchiveConfig{{Name: "backup", Location: "file://" + dir, Filename: "{date}-{time}-{host}", Trigger: archive.TriggerCommit}}

	errs := archive.NewNotifier("ze.conf", configs, &sys, nil)([]byte("system host r1\n"))
	require.Empty(t, errs)

	names := dirNames(t, dir)
	assert.Len(t, names, len(foreign)+2)
	assert.Subset(t, names, append([]string{copies[2]}, foreign...))
	assert.NotContains(t, names, copies[0])
	assert.NotContains(t, names, copies[1])
}

// --- PruneFileArchives tests ---

// TestPruneFileArchives_EqualTimesByName prunes copies restored in batches of
// five, as a copy without preserved times leaves them: each batch shares one
// modification time, and the batches holding the newest names were restored
// first.
//
// VALIDATES: within one modification time the copies go by name, so with
// {date} before {time} the chronologically older copy goes first.
// PREVENTS: the order sort.Slice leaves equal elements in deciding which copy
// is deleted; on this input it puts the newest name of the oldest batch first.
func TestPruneFileArchives_EqualTimesByName(t *testing.T) {
	sys := system.SystemConfig{Host: "r1"}
	dir := t.TempDir()
	base := time.Date(2026, 10, 7, 13, 0, 0, 0, time.UTC)
	var names []string
	for i := range 40 { // past the 12 entries below which sort.Slice is stable
		name := archive.FormatFilename(archive.DefaultFilenameFormat, "ze.conf", &sys, "backup", base.Add(time.Duration(i)*time.Hour))
		restored := base.Add(time.Duration((39-i)/5) * time.Minute)
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(name), 0o600))
		require.NoError(t, os.Chtimes(path, restored, restored))
		names = append(names, name)
	}

	require.NoError(t, archive.PruneFileArchives("file://"+dir, 38, r1Matcher(t)))
	assert.ElementsMatch(t, append(append([]string{}, names[:35]...), names[37:]...), dirNames(t, dir))
}

// TestPruneFileArchives_ReportsFailures prunes a directory that does not exist
// and, when the test does not run as root (root removes entries from a
// read-only directory), a directory whose entries cannot be removed.
//
// VALIDATES: both failures come back as an error, and nothing is removed.
// PREVENTS: commit-revisions silently keeping more files than the cap.
func TestPruneFileArchives_ReportsFailures(t *testing.T) {
	require.Error(t, archive.PruneFileArchives("file://"+filepath.Join(t.TempDir(), "absent"), 1, r1Matcher(t)))

	if os.Geteuid() != 0 {
		sys := system.SystemConfig{Host: "r1"}
		dir := t.TempDir()
		copies := writeArchiveCopies(t, dir, archive.DefaultFilenameFormat, &sys, "backup")
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { // so TempDir can remove it
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Log(err)
			}
		})

		require.Error(t, archive.PruneFileArchives("file://"+dir, 1, r1Matcher(t)))
		assert.ElementsMatch(t, copies, dirNames(t, dir))
	}
}

// r1Matcher matches the default-format archive copies of ze.conf on host r1.
func r1Matcher(t *testing.T) *regexp.Regexp {
	t.Helper()
	return matcherFor(t, archive.DefaultFilenameFormat, &system.SystemConfig{Host: "r1"}, "backup")
}

func TestPruneFileArchives_KeepsNewest(t *testing.T) {
	dir := t.TempDir()
	location := "file://" + dir

	for i, name := range []string{
		"ze-r1-20260101-000000.conf",
		"ze-r1-20260102-000000.conf",
		"ze-r1-20260103-000000.conf",
		"ze-r1-20260104-000000.conf",
	} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("v"+string(rune('1'+i))), 0o600))
		ts := time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)
		require.NoError(t, os.Chtimes(path, ts, ts))
	}

	require.NoError(t, archive.PruneFileArchives(location, 2, r1Matcher(t)))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2)
	assert.Equal(t, "ze-r1-20260103-000000.conf", entries[0].Name())
	assert.Equal(t, "ze-r1-20260104-000000.conf", entries[1].Name())
}

func TestPruneFileArchives_IgnoresNonMatchingFiles(t *testing.T) {
	dir := t.TempDir()
	location := "file://" + dir

	require.NoError(t, os.WriteFile(filepath.Join(dir, "ze-r1-20260101-000000.conf"), []byte("a"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other-backup.conf"), []byte("b"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ze-r1-20260102-000000.conf"), []byte("c"), 0o600))

	ts1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ts2 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(dir, "ze-r1-20260101-000000.conf"), ts1, ts1))
	require.NoError(t, os.Chtimes(filepath.Join(dir, "ze-r1-20260102-000000.conf"), ts2, ts2))

	require.NoError(t, archive.PruneFileArchives(location, 1, r1Matcher(t)))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2)
	names := []string{entries[0].Name(), entries[1].Name()}
	assert.Contains(t, names, "other-backup.conf")
	assert.Contains(t, names, "ze-r1-20260102-000000.conf")
}

func TestPruneFileArchives_UnderLimit(t *testing.T) {
	dir := t.TempDir()
	location := "file://" + dir

	require.NoError(t, os.WriteFile(filepath.Join(dir, "ze-r1-20260101-000000.conf"), []byte("a"), 0o600))

	require.NoError(t, archive.PruneFileArchives(location, 5, r1Matcher(t)))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestPruneFileArchives_NonFileScheme(t *testing.T) {
	require.NoError(t, archive.PruneFileArchives("https://example.com/archive", 1, r1Matcher(t)))
}

func TestPruneFileArchives_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, archive.PruneFileArchives("file://"+dir, 1, r1Matcher(t)))
}

// --- RedactURL tests ---

// TestRedactURL_WithCredentials verifies all userinfo is replaced with <redacted>.
//
// VALIDATES: URLs with embedded user:pass or bare secrets are sanitized via redact.URL.
// PREVENTS: Password or bare-token credential leak in error/log output.
func TestRedactURL_WithCredentials(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{"https with userinfo", "https://admin:s3cret@host.example.com/archive", "https://<redacted>@host.example.com/archive"},
		{"http with userinfo", "http://user:pass@10.0.0.1:8080/path", "http://<redacted>@10.0.0.1:8080/path"},
		{"user only no password", "https://baresecret@host.example.com/path", "https://<redacted>@host.example.com/path"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := archive.RedactURL(tt.url)
			assert.Equal(t, tt.want, got)
			assert.NotContains(t, got, "xxxxx")
			assert.NotContains(t, got, "baresecret")
		})
	}
}

// TestRedactURL_WithoutCredentials verifies URLs without credentials pass through unchanged.
//
// VALIDATES: URLs without credentials are not modified.
// PREVENTS: Unnecessary URL mutation breaking error message clarity.
func TestRedactURL_WithoutCredentials(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{"https no auth", "https://host.example.com/archive"},
		{"file scheme", "file:///backups/configs"},
		{"http with port", "http://10.0.0.1:8080/path"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := archive.RedactURL(tt.url)
			assert.Equal(t, tt.url, got)
		})
	}
}

// TestRedactURL_InvalidURL verifies fail-closed redaction on parse failure.
//
// VALIDATES: RedactURL fails closed to <redacted> on unparseable input.
// PREVENTS: Unparseable URL echoing embedded credentials or panicking.
func TestRedactURL_InvalidURL(t *testing.T) {
	raw := "://bad"
	got := archive.RedactURL(raw)
	assert.Equal(t, redact.Placeholder, got)
}

// TestToHTTP_RedactsCredentials verifies ToHTTP refuses URL userinfo
// immediately without opening a socket and redacts the secret.
//
// VALIDATES: AC-3 -- URL userinfo is refused immediately with <redacted>.
// PREVENTS: Opening a socket or leaking a URL password in upload errors.
func TestToHTTP_RedactsCredentials(t *testing.T) {
	start := time.Now()
	err := archive.ToHTTP([]byte("data"), &archive.ArchiveConfig{
		Name:          "backup",
		Location:      "https://admin:s3cret@192.0.2.1:9999/archive",
		SourceAddress: "auto",
		Timeout:       5 * time.Second,
	}, "test.conf")
	elapsed := time.Since(start)
	require.Error(t, err)
	assert.Less(t, elapsed, time.Second, "userinfo refusal must happen before dialing")
	assert.NotContains(t, err.Error(), "s3cret")
	assert.Contains(t, err.Error(), redact.Placeholder)
	assert.Contains(t, err.Error(), "set system archive backup location https://192.0.2.1:9999/archive")
}

// --- Credentials, hardened validation, Basic auth, and payload tests ---

// TestExtractConfigs_CredentialsAndLocationValidation verifies ExtractConfigs
// and ExtractArchiveEntries decode credentials and isolate invalid entries.
//
// VALIDATES: AC-1, AC-3, AC-4 -- Username and decoded $9$ Password are
// extracted; remote http://, URL userinfo, invalid credentials, and malformed
// timeouts are reported per entry while valid siblings remain usable in order.
// PREVENTS: Dropping valid sibling destinations or accepting unsafe URLs.
func TestExtractConfigs_CredentialsAndLocationValidation(t *testing.T) {
	encodedPass, err := secret.Encode("s3cr:et")
	require.NoError(t, err)

	schema, err := config.YANGSchema()
	require.NoError(t, err)

	cfg := `system {
	archive first {
		location "https://archive.example.com/first"
		username "backup-ops"
		password "` + encodedPass + `"
		trigger commit
	}
	archive bad-http {
		location "http://archive.example.com/clear"
	}
	archive bad-userinfo {
		location "https://u:supersecret@archive.example.com/configs"
	}
	archive bad-timeout {
		location "https://archive.example.com/bad-timeout"
		timeout "5 minutes"
	}
	archive second {
		location "http://127.0.0.1:8080/configs"
		trigger daily
	}
}
`
	tree, err := config.NewParser(schema).Parse(cfg)
	require.NoError(t, err)

	entries := archive.ExtractArchiveEntries(tree)
	require.Len(t, entries.Valid, 2)
	assert.Equal(t, "first", entries.Valid[0].Name)
	assert.Equal(t, "https://archive.example.com/first", entries.Valid[0].Location)
	assert.Equal(t, "backup-ops", entries.Valid[0].Username)
	assert.Equal(t, "s3cr:et", entries.Valid[0].Password)
	assert.Equal(t, "second", entries.Valid[1].Name)
	assert.Equal(t, "http://127.0.0.1:8080/configs", entries.Valid[1].Location)

	require.Len(t, entries.Invalid, 3)
	assert.Equal(t, "bad-http", entries.Invalid[0].Name)
	assert.Contains(t, entries.Invalid[0].Cause.Error(), "https://")
	assert.Equal(t, "bad-userinfo", entries.Invalid[1].Name)
	assert.NotContains(t, entries.Invalid[1].Cause.Error(), "supersecret")
	assert.Contains(t, entries.Invalid[1].Cause.Error(), redact.Placeholder)
	assert.Equal(t, "bad-timeout", entries.Invalid[2].Name)
	assert.Contains(t, entries.Invalid[2].Cause.Error(), "5 minutes")

	configs, extractErr := archive.ExtractConfigs(tree)
	require.Error(t, extractErr)
	assert.Len(t, configs, 2)
	assert.Contains(t, extractErr.Error(), "archive bad-http")
	assert.Contains(t, extractErr.Error(), "archive bad-userinfo")
	assert.Contains(t, extractErr.Error(), "archive bad-timeout")
	assert.NotContains(t, extractErr.Error(), "supersecret")
}

// TestToHTTP_BasicAuth verifies RFC 7617 Basic authentication header combinations.
//
// VALIDATES: AC-1 -- ToHTTP sends matching Authorization: Basic for
// username+password (including colon in password), username-only, and
// password-only, and omits Authorization when both are empty.
// PREVENTS: Missing or malformed Basic auth headers on archive uploads.
func TestToHTTP_BasicAuth(t *testing.T) {
	tests := []struct {
		name     string
		username string
		password string
		wantAuth bool
	}{
		{"username and password with colon", "backup", "s3cr:et", true},
		{"username only", "backup", "", true},
		{"password only", "", "s3cret-token", true},
		{"unauthenticated", "", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotAuthHeader string
			var gotUser, gotPass string
			var gotBasicOK bool

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuthHeader = r.Header.Get("Authorization")
				gotUser, gotPass, gotBasicOK = r.BasicAuth()
				io.Copy(io.Discard, r.Body) //nolint:errcheck // drain body
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			ac := &archive.ArchiveConfig{
				Name:          "offsite",
				Location:      srv.URL + "/upload",
				SourceAddress: "auto",
				Username:      tt.username,
				Password:      tt.password,
				Timeout:       5 * time.Second,
			}
			err := archive.ToHTTP([]byte("system host r1\n"), ac, "r1.conf")
			require.NoError(t, err)

			if !tt.wantAuth {
				assert.Empty(t, gotAuthHeader, "unauthenticated upload must omit Authorization")
				assert.False(t, gotBasicOK)
				return
			}
			assert.True(t, strings.HasPrefix(gotAuthHeader, "Basic "))
			require.True(t, gotBasicOK)
			assert.Equal(t, tt.username, gotUser)
			assert.Equal(t, tt.password, gotPass)
		})
	}
}

// TestToHTTP_TLSWithBasicAuth verifies HTTPS upload with Basic auth over TLS.
//
// VALIDATES: AC-1 -- ToHTTP over https:// delivers Authorization: Basic,
// X-Archive-Filename, Content-Type: text/plain, and config body.
// PREVENTS: TLS upload regressions when attaching Basic auth credentials.
func TestToHTTP_TLSWithBasicAuth(t *testing.T) {
	var gotUser, gotPass, gotFilename, gotCT, gotBody string
	var gotBasicOK bool

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, gotBasicOK = r.BasicAuth()
		gotFilename = r.Header.Get("X-Archive-Filename")
		gotCT = r.Header.Get("Content-Type")
		body, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			t.Errorf("read body: %v", readErr)
		}
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	archive.WithArchiveClientForTest(t, srv.Client())

	payload := []byte("system host tls-router\n")
	ac := &archive.ArchiveConfig{
		Name:          "tls-offsite",
		Location:      srv.URL + "/configs",
		SourceAddress: "auto",
		Username:      "tls-user",
		Password:      "tls:password",
		Timeout:       5 * time.Second,
	}
	err := archive.ToHTTP(payload, ac, "tls-router.conf")
	require.NoError(t, err)

	require.True(t, gotBasicOK)
	assert.Equal(t, "tls-user", gotUser)
	assert.Equal(t, "tls:password", gotPass)
	assert.Equal(t, "tls-router.conf", gotFilename)
	assert.Equal(t, "text/plain", gotCT)
	assert.Equal(t, string(payload), gotBody)
}

// TestToHTTP_RedirectDoesNotForwardAuth verifies 307 and 308 redirects never
// receive requests or Authorization headers.
//
// VALIDATES: AC-1 -- archiveClient refuses redirects with credentials set and
// sends zero requests and zero Authorization headers to the redirect target.
// PREVENTS: Leaking Basic auth credentials to a redirect target.
func TestToHTTP_RedirectDoesNotForwardAuth(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var targetHits atomic.Int32
			var targetSawAuth atomic.Bool
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				targetHits.Add(1)
				if r.Header.Get("Authorization") != "" {
					targetSawAuth.Store(true)
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer target.Close()

			var originSawAuth atomic.Bool
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u, p, ok := r.BasicAuth()
				if ok && u == "backup" && p == "s3cret" {
					originSawAuth.Store(true)
				}
				w.Header().Set("Location", target.URL+"/steal")
				w.WriteHeader(status)
			}))
			defer origin.Close()

			ac := &archive.ArchiveConfig{
				Name:          "offsite",
				Location:      origin.URL + "/upload",
				SourceAddress: "auto",
				Username:      "backup",
				Password:      "s3cret",
				Timeout:       5 * time.Second,
			}
			err := archive.ToHTTP([]byte("system host r1\n"), ac, "r1.conf")
			require.Error(t, err)
			assert.True(t, originSawAuth.Load(), "configured server received Basic auth")
			assert.Zero(t, targetHits.Load(), "redirect target must receive zero requests")
			assert.False(t, targetSawAuth.Load(), "redirect target must never see Authorization")
		})
	}
}

// TestToHTTP_RefusesRemoteHTTPAndUserinfo verifies direct ToHTTP calls refuse
// remote plain HTTP, empty-host HTTPS, and URL userinfo before dialing.
//
// VALIDATES: AC-3, AC-4 -- defense-in-depth validation in ToHTTP refuses
// remote http:// and userinfo URLs with credentials redacted.
// PREVENTS: Direct callers bypassing config validation to leak configs or secrets.
func TestToHTTP_RefusesRemoteHTTPAndUserinfo(t *testing.T) {
	tests := []struct {
		name      string
		location  string
		secret    string
		wantInErr string
	}{
		{"remote plain http", "http://archive.example.com/configs", "", "https://"},
		{"remote ip plain http", "http://192.0.2.1/configs", "", "127.0.0.1"},
		{"userinfo password", "https://user:topsecret@archive.example.com/configs", "topsecret", redact.Placeholder},
		{"userinfo bare secret", "https://baresecret@archive.example.com/configs", "baresecret", redact.Placeholder},
		{"https missing host", "https:///configs", "", "no host"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ac := &archive.ArchiveConfig{
				Name:     "offsite",
				Location: tt.location,
				Timeout:  5 * time.Second,
			}
			err := archive.ToHTTP([]byte("system host r1\n"), ac, "r1.conf")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantInErr)
			if tt.secret != "" {
				assert.NotContains(t, err.Error(), tt.secret)
			}
		})
	}
}

// TestArchiveRedirectTargetRedacted verifies redirect targets holding
// user:pass or bare-token userinfo are redacted in uploader errors and fixes.
//
// VALIDATES: core redact.URL removes all userinfo (including bare secrets)
// from server-supplied redirect Location headers.
// PREVENTS: Redirect Location credentials leaking into errors or fix lines.
func TestArchiveRedirectTargetRedacted(t *testing.T) {
	tests := []struct {
		name     string
		location string
		leaks    []string
	}{
		{"user and password", "https://alice:topsecret@target.example.com/configs", []string{"alice", "topsecret"}},
		{"bare secret", "https://baresecret@target.example.com/configs", []string{"baresecret"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", tt.location)
				w.WriteHeader(http.StatusPermanentRedirect)
			}))
			defer origin.Close()

			ac := &archive.ArchiveConfig{
				Name:          "offsite",
				Location:      origin.URL + "/upload",
				SourceAddress: "auto",
				Timeout:       5 * time.Second,
			}
			err := archive.ToHTTP([]byte("system host r1\n"), ac, "r1.conf")
			require.Error(t, err)
			msg := err.Error()
			assert.Contains(t, msg, "https://"+redact.Placeholder+"@target.example.com/configs")
			for _, leak := range tt.leaks {
				assert.NotContains(t, msg, leak)
			}
		})
	}
}

// TestLoadConfigForStartExcludesInvalidArchiveBlock proves AC-5: startup
// isolates invalid system/archive[*] entries individually while preserving
// valid sibling entries.
//
// VALIDATES: AC-5 -- remote http://, userinfo location, invalid username, and
// invalid password archive entries are excluded into ExcludedBlocks with
// redacted causes while a healthy sibling stays in the running tree.
// PREVENTS: A legacy invalid archive block blocking ze start on upgrade.
func TestLoadConfigForStartExcludesInvalidArchiveBlock(t *testing.T) {
	badPassEncoded, err := secret.Encode("bad\tsecretpass")
	require.NoError(t, err)
	goodPassEncoded, err := secret.Encode("good:pass")
	require.NoError(t, err)

	cfg := `system {
	host edge-01
	archive healthy {
		location "https://archive.example.com/configs"
		source-address auto
		username "backup"
		password "` + goodPassEncoded + `"
		trigger commit
	}
	archive legacy-http {
		location "http://archive.example.com/configs"
		source-address auto
	}
	archive legacy-userinfo {
		location "https://admin:urlsecret99@archive.example.com/configs"
		source-address auto
	}
	archive bad-user {
		location "https://archive.example.com/u"
		source-address auto
		username "bad:user"
	}
	archive bad-pass {
		location "https://archive.example.com/p"
		source-address auto
		password "` + badPassEncoded + `"
	}
}
`
	res, err := config.LoadConfigForStart(cfg, filepath.Join(t.TempDir(), "ze.conf"), nil)
	require.NoError(t, err, "LoadConfigForStart must succeed when only archive blocks fail")

	require.Len(t, res.ExcludedBlocks, 4)
	byPath := make(map[string]config.ExcludedBlock, len(res.ExcludedBlocks))
	for _, blk := range res.ExcludedBlocks {
		byPath[blk.Path] = blk
		assert.NotContains(t, blk.Cause.Error(), "urlsecret99")
		assert.NotContains(t, blk.Cause.Error(), "bad\tsecretpass")
		assert.NotContains(t, blk.Cause.Error(), "secretpass")
	}

	require.Contains(t, byPath, "system/archive[legacy-http]")
	assert.Equal(t, "config archive legacy-http", byPath["system/archive[legacy-http]"].Service)
	assert.Contains(t, byPath["system/archive[legacy-http]"].Cause.Error(), "https://")

	require.Contains(t, byPath, "system/archive[legacy-userinfo]")
	assert.Equal(t, "config archive legacy-userinfo", byPath["system/archive[legacy-userinfo]"].Service)
	assert.Contains(t, byPath["system/archive[legacy-userinfo]"].Cause.Error(), redact.Placeholder)

	require.Contains(t, byPath, "system/archive[bad-user]")
	assert.Contains(t, byPath["system/archive[bad-user]"].Cause.Error(), "colon")

	require.Contains(t, byPath, "system/archive[bad-pass]")
	assert.Contains(t, byPath["system/archive[bad-pass]"].Cause.Error(), "control character")

	entries := archive.ExtractArchiveEntries(res.Tree)
	assert.Empty(t, entries.Invalid)
	require.Len(t, entries.Valid, 1)
	assert.Equal(t, "healthy", entries.Valid[0].Name)
	assert.Equal(t, "backup", entries.Valid[0].Username)
	assert.Equal(t, "good:pass", entries.Valid[0].Password)
}

// TestArchiveContentAcrossTriggers verifies secret-aware preparation and
// identical payload delivery across file, HTTP POST, and archive events for
// hierarchical, set, and set-with-metadata inputs.
//
// VALIDATES: AC-1 -- plaintext passwords are $9$-encoded before fan-out,
// existing $9$ spellings, comments, and session metadata are preserved, file,
// HTTP POST, and event receive byte-identical restorable payloads, and
// preparation errors abort with zero writes, posts, or events.
// PREVENTS: Plaintext secrets leaking into archived files, HTTP bodies, or events.
func TestArchiveContentAcrossTriggers(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	storedPass, err := secret.Encode("already-encoded-pass")
	require.NoError(t, err)
	const plainPass = "plaintext-archive-secret"
	const prevPass = "previous-meta-secret"

	formats := []struct {
		name         string
		format       config.ConfigFormat
		raw          string
		wantContains []string
	}{
		{
			name:   "hierarchical",
			format: config.FormatHierarchical,
			raw: `# router backup comment
system {
	host edge-01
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
`,
			wantContains: []string{"# router backup comment", storedPass},
		},
		{
			name:   "set",
			format: config.FormatSet,
			raw: `comment head "set header comment"
set system host edge-01
set system archive plain-dst location https://archive.example.com/plain
set system archive plain-dst username ops
set system archive plain-dst password ` + plainPass + `
set system archive enc-dst location https://archive.example.com/enc
set system archive enc-dst username ops
set system archive enc-dst password ` + storedPass + `
`,
			wantContains: []string{"comment head \"set header comment\"", storedPass},
		},
		{
			name:   "set-with-metadata",
			format: config.FormatSetMeta,
			raw: `comment head "meta header comment"
#alice @local %2026-12-03T01:00:00Z set system host edge-01
#alice @local %2026-12-03T01:00:00Z set system archive plain-dst location https://archive.example.com/plain
#alice @local %2026-12-03T01:00:00Z set system archive plain-dst username ops
#alice @local %2026-12-03T01:00:00Z ^` + prevPass + ` set system archive plain-dst password ` + plainPass + `
#alice @local %2026-12-03T01:00:00Z set system archive enc-dst location https://archive.example.com/enc
#alice @local %2026-12-03T01:00:00Z set system archive enc-dst username ops
#alice @local %2026-12-03T01:00:00Z set system archive enc-dst password ` + storedPass + `
`,
			wantContains: []string{"comment head \"meta header comment\"", "#alice @local %2026-12-03T01:00:00Z", storedPass},
		},
	}

	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			destDir := t.TempDir()
			var httpBody []byte
			var httpHits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				httpHits.Add(1)
				data, readErr := io.ReadAll(r.Body)
				if readErr != nil {
					t.Errorf("read HTTP body: %v", readErr)
				}
				httpBody = data
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			var events [][]byte
			eventFn := func(_, _ string, content []byte) {
				events = append(events, append([]byte(nil), content...))
			}

			sys := system.SystemConfig{Host: "edge-01"}
			configs := []archive.ArchiveConfig{
				{Name: "local", Location: "file://" + destDir, Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerCommit},
				{Name: "http", Location: srv.URL + "/upload", SourceAddress: "auto", Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerCommit},
			}

			errs := archive.NewNotifier("ze.conf", configs, &sys, eventFn)([]byte(tc.raw))
			require.Empty(t, errs)

			fileBytes, readErr := os.ReadFile(filepath.Join(destDir, "local.conf"))
			require.NoError(t, readErr)
			require.Equal(t, int32(1), httpHits.Load())
			require.Len(t, events, 2)

			assert.Equal(t, fileBytes, httpBody, "file and HTTP POST must carry identical bytes")
			assert.Equal(t, fileBytes, events[0], "file archive event must match delivered bytes")
			assert.Equal(t, httpBody, events[1], "HTTP archive event must match delivered bytes")

			rendered := string(fileBytes)
			assert.Equal(t, tc.format, config.DetectFormat(rendered))
			assert.NotContains(t, rendered, plainPass)
			assert.NotContains(t, rendered, prevPass)
			for _, want := range tc.wantContains {
				assert.Contains(t, rendered, want)
			}

			var reparsed *config.Tree
			switch tc.format {
			case config.FormatHierarchical:
				reparsed, err = config.NewParser(schema).Parse(rendered)
			case config.FormatSet:
				reparsed, err = config.NewSetParser(schema).Parse(rendered)
			case config.FormatSetMeta:
				var reparsedMeta *config.MetaTree
				reparsed, reparsedMeta, err = config.NewSetParser(schema).ParseWithMeta(rendered)
				require.NotNil(t, reparsedMeta)
			}
			require.NoError(t, err)

			extracted := archive.ExtractArchiveEntries(reparsed)
			assert.Empty(t, extracted.Invalid)
			require.Len(t, extracted.Valid, 2)
			assert.Equal(t, plainPass, extracted.Valid[0].Password)
			assert.Equal(t, "already-encoded-pass", extracted.Valid[1].Password)
		})
	}

	t.Run("prepare failure aborts before any delivery or event", func(t *testing.T) {
		destDir := t.TempDir()
		var httpHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			httpHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		var eventHits atomic.Int32
		eventFn := func(_, _ string, _ []byte) { eventHits.Add(1) }

		sys := system.SystemConfig{Host: "edge-01"}
		configs := []archive.ArchiveConfig{
			{Name: "local", Location: "file://" + destDir, Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerCommit},
			{Name: "http", Location: srv.URL + "/upload", SourceAddress: "auto", Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerCommit},
		}

		errs := archive.NewNotifier("ze.conf", configs, &sys, eventFn)([]byte("not-a-valid-keyword { broken"))
		require.Len(t, errs, 1)
		assert.Empty(t, dirNames(t, destDir))
		assert.Zero(t, httpHits.Load())
		assert.Zero(t, eventHits.Load())
	})

	t.Run("PrepareTreeContent and NewPreparedNotifier preserve encoded snapshot", func(t *testing.T) {
		raw := "system {\n\thost snap-01\n\tarchive dst {\n\t\tlocation \"https://archive.example.com/s\"\n\t\tpassword \"" + plainPass + "\"\n\t}\n}\n"
		tree, parseErr := config.NewParser(schema).Parse(raw)
		require.NoError(t, parseErr)

		prepared, prepErr := archive.PrepareTreeContent(tree, config.FormatHierarchical, nil)
		require.NoError(t, prepErr)
		assert.NotContains(t, string(prepared), plainPass)

		destDir := t.TempDir()
		var emitted []byte
		sys := system.SystemConfig{Host: "snap-01"}
		configs := []archive.ArchiveConfig{
			{Name: "local", Location: "file://" + destDir, Filename: "{archive}", Timeout: 5 * time.Second, Trigger: archive.TriggerManual},
		}
		errs := archive.NewPreparedNotifier("ze.conf", configs, &sys, func(_, _ string, content []byte) {
			emitted = append([]byte(nil), content...)
		})(prepared)
		require.Empty(t, errs)

		written, readErr := os.ReadFile(filepath.Join(destDir, "local.conf"))
		require.NoError(t, readErr)
		assert.Equal(t, prepared, written)
		assert.Equal(t, prepared, emitted)
	})
}
