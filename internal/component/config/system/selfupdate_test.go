//go:build ze_distro

package system

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/updatesig"
	"github.com/ze-software/ze/pkg/zefs"
)

type tarTestEntry struct {
	hdr  tar.Header
	body []byte
}

func computeSHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func makeFakeZeScript(release string) []byte {
	return []byte("#!/bin/sh\nprintf 'ze " + release + " (built test)\\n'\n")
}

// buildTestArchive encodes entries into a deterministic .tar.gz buffer.
func buildTestArchive(t *testing.T, entries []tarTestEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for i := range entries {
		entry := &entries[i]
		hdr := entry.hdr
		if hdr.Typeflag == 0 {
			hdr.Typeflag = tar.TypeReg
		}
		if hdr.Typeflag == tar.TypeReg {
			hdr.Size = int64(len(entry.body))
		}
		if err := tw.WriteHeader(&hdr); err != nil {
			t.Fatalf("write tar header %s: %v", hdr.Name, err)
		}
		if hdr.Typeflag == tar.TypeReg && len(entry.body) > 0 {
			if _, err := tw.Write(entry.body); err != nil {
				t.Fatalf("write tar body %s: %v", hdr.Name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip writer: %v", err)
	}
	return buf.Bytes()
}

// makeTestReleaseArchive builds a valid Ze release .tar.gz matching AC-13:
// launcher at usr/local/bin/ze, LICENSE, README.md, and executable ze last.
func makeTestReleaseArchive(t *testing.T, release string, launcherBody, zeBody []byte) []byte {
	t.Helper()
	if launcherBody == nil {
		launcherBody = []byte("#!/bin/sh\n# archive launcher for " + release + "\n")
	}
	if zeBody == nil {
		zeBody = makeFakeZeScript(release)
	}
	verPrefix := "usr/local/lib/ze/" + release + "/"
	return buildTestArchive(t, []tarTestEntry{
		{
			hdr:  tar.Header{Name: "usr/local/bin/ze", Mode: 0o755, Typeflag: tar.TypeReg},
			body: launcherBody,
		},
		{
			hdr:  tar.Header{Name: verPrefix + "LICENSE", Mode: 0o644, Typeflag: tar.TypeReg},
			body: []byte("BSD-3-Clause test license\n"),
		},
		{
			hdr:  tar.Header{Name: verPrefix + "README.md", Mode: 0o644, Typeflag: tar.TypeReg},
			body: []byte("Ze release " + release + "\n"),
		},
		{
			hdr:  tar.Header{Name: verPrefix + "ze", Mode: 0o755, Typeflag: tar.TypeReg},
			body: zeBody,
		},
	})
}

// newTestPrefix creates a versioned scratch installation prefix with
// <prefix>/bin/ze (launcher) and <prefix>/lib/ze/26.01.41/ze (running binary).
func newTestPrefix(t *testing.T) (prefix, runningBin string) {
	t.Helper()
	prefix = t.TempDir()
	launcher := installlayout.LauncherPath(prefix)
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n# original installed launcher\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	verDir := installlayout.VersionDir(prefix, "26.01.41")
	if err := os.MkdirAll(verDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runningBin = filepath.Join(verDir, installlayout.BinaryName)
	if err := os.WriteFile(runningBin, makeFakeZeScript("26.01.41"), 0o755); err != nil {
		t.Fatal(err)
	}
	return prefix, runningBin
}

func newTestBinary(t *testing.T) string {
	t.Helper()
	_, runningBin := newTestPrefix(t)
	return runningBin
}

func newSignedTestServer(t *testing.T, manifest updatesig.BinaryManifest, archiveContent []byte) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(manifest); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		if _, err := w.Write(archiveContent); err != nil {
			return
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func newRawTestServer(t *testing.T, rawManifest, binaryContent []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	binaryHits := &atomic.Int32{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(rawManifest)
			return
		}
		binaryHits.Add(1)
		_, _ = w.Write(binaryContent)
	}))
	t.Cleanup(ts.Close)
	return ts, binaryHits
}

func mustNewSelfUpdater(t *testing.T, url string, cfg SelfUpdateConfig, opts BackendOptions) *selfUpdater {
	t.Helper()
	su, err := newSelfUpdater(url, "auto", 86400, cfg, opts)
	if err != nil {
		t.Fatalf("newSelfUpdater: %v", err)
	}
	return su
}

func newTestUpdater(t *testing.T, serverURL, target string, cfg SelfUpdateConfig) *selfUpdater {
	t.Helper()
	su := mustNewSelfUpdater(t, serverURL+"/version.json", cfg, BackendOptions{})
	su.running = "26.01.41"
	su.flavor = updatesig.FlavorDistro
	su.targetPath = target
	if prefix, _, ok := installlayout.PrefixFromBinary(target); ok {
		su.setPrefix(prefix)
	}
	su.restartFunc = func(string, []string) error { return nil }
	su.restartDrainDelay = 0
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }
	su.identityFunc = func() string { return "test-device-1" }
	su.identity = "test-device-1"
	return su
}

func TestSelfUpdateFullCycle(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	prefix, target := newTestPrefix(t)
	origRunning, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	newZe := makeFakeZeScript("26.21.31")
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, newZe)
	newHash := computeSHA256(archiveBytes)

	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  newHash,
		Size:    int64(len(archiveBytes)),
	}, false)
	ts := newSignedTestServer(t, manifest, archiveBytes)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		Spread:      0,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.check(context.Background())

	st := su.extendedStatus()
	if st.DownloadStatus != statusStaged {
		t.Errorf("expected status staged, got %q (last error %q)", st.DownloadStatus, st.LastError)
	}
	if st.StagedVersion != "26.21.31" {
		t.Errorf("expected staged version 26.21.31, got %q", st.StagedVersion)
	}
	if st.SigningKeyFingerprint != pub.Fingerprint() {
		t.Errorf("SigningKeyFingerprint = %q, want %q", st.SigningKeyFingerprint, pub.Fingerprint())
	}

	if fileExists(target + ".prev") {
		t.Error(".prev backup must never be created on versioned installs")
	}

	afterRunning, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterRunning, origRunning) {
		t.Error("running version binary must remain untouched")
	}

	installedBin := filepath.Join(installlayout.VersionDir(prefix, "26.21.31"), installlayout.BinaryName)
	staged, err := os.ReadFile(installedBin)
	if err != nil {
		t.Fatalf("read installed version binary %s: %v", installedBin, err)
	}
	if !bytes.Equal(staged, newZe) {
		t.Error("installed version binary content mismatch")
	}

	events := su.History()
	if len(events) != 1 || events[0].Result != updateResultSuccess {
		t.Errorf("expected 1 success event, got %v", events)
	}
}

func TestSelfUpdateChecksumMismatch(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	prefix, target := newTestPrefix(t)
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, nil)

	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  strings.Repeat("0", 64),
		Size:    int64(len(archiveBytes)),
	}, false)
	ts := newSignedTestServer(t, manifest, archiveBytes)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		Spread:      0,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.check(context.Background())

	st := su.extendedStatus()
	if !strings.Contains(st.DownloadStatus, "checksum mismatch") {
		t.Errorf("expected checksum mismatch error, got %q", st.DownloadStatus)
	}

	events := su.History()
	if len(events) != 1 || events[0].Result != updateResultFailedChecksum {
		t.Errorf("expected failed-checksum event, got %v", events)
	}

	// Verify no temp archive files left in Ze home
	entries, _ := os.ReadDir(installlayout.ZeHome(prefix))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), archiveTempPrefix) {
			t.Errorf("temp archive not cleaned up: %s", e.Name())
		}
	}
}

func TestSelfUpdateServerPaused(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
	}, true)
	ts := newSignedTestServer(t, manifest, nil)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		Spread:      0,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.check(context.Background())

	st := su.extendedStatus()
	if st.DownloadStatus != "paused by server" {
		t.Errorf("expected paused by server, got %q (last error %q)", st.DownloadStatus, st.LastError)
	}
	if !st.ServerPaused {
		t.Error("expected ServerPaused=true")
	}
}

func TestSelfUpdateSpreadDeterministic(t *testing.T) {
	su1 := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{Spread: 3600}, BackendOptions{})
	su1.identityFunc = func() string { return "device-A" }

	su2 := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{Spread: 3600}, BackendOptions{})
	su2.identityFunc = func() string { return "device-A" }

	su3 := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{Spread: 3600}, BackendOptions{})
	su3.identityFunc = func() string { return "device-B" }

	d1 := su1.computeSpreadDelay("26.21.31")
	d2 := su2.computeSpreadDelay("26.21.31")
	d3 := su3.computeSpreadDelay("26.21.31")

	if d1 != d2 {
		t.Errorf("same device+version should produce same delay: %v vs %v", d1, d2)
	}
	if d1 == d3 {
		t.Log("different devices happened to get same delay (unlikely but possible)")
	}
	if d1 >= 3600*time.Second {
		t.Errorf("delay should be < spread: %v", d1)
	}
}

func TestSelfUpdateMaintenanceWindow(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, nil)
	newHash := computeSHA256(archiveBytes)

	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  newHash,
		Size:    int64(len(archiveBytes)),
	}, false)
	ts := newSignedTestServer(t, manifest, archiveBytes)

	// Outside window: 12:00, window is 02:00-06:00
	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:        true,
		Spread:           0,
		MaintenanceStart: "02:00",
		MaintenanceEnd:   "06:00",
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	su.check(context.Background())

	st := su.extendedStatus()
	if st.DownloadStatus != statusWaitingMaintenance {
		t.Errorf("expected waiting for maintenance window, got %q (last error %q)", st.DownloadStatus, st.LastError)
	}

	// Inside window: 03:00
	target2 := newTestBinary(t)
	su2 := newTestUpdater(t, ts.URL, target2, SelfUpdateConfig{
		AutoApply:        true,
		Spread:           0,
		MaintenanceStart: "02:00",
		MaintenanceEnd:   "06:00",
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	su2.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 3, 0, 0, 0, time.UTC) }

	su2.check(context.Background())

	st2 := su2.extendedStatus()
	if st2.DownloadStatus != statusStaged {
		t.Errorf("expected staged (inside window), got %q (last error %q)", st2.DownloadStatus, st2.LastError)
	}
}

func TestSelfUpdateMaintenanceWindowMidnight(t *testing.T) {
	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{
		MaintenanceStart: "22:00",
		MaintenanceEnd:   "06:00",
	}, BackendOptions{})

	// 23:00 should be in window
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 23, 0, 0, 0, time.UTC) }
	if !su.inMaintenanceWindow() {
		t.Error("23:00 should be inside 22:00-06:00 window")
	}

	// 03:00 should be in window
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 22, 3, 0, 0, 0, time.UTC) }
	if !su.inMaintenanceWindow() {
		t.Error("03:00 should be inside 22:00-06:00 window")
	}

	// 12:00 should be outside window
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }
	if su.inMaintenanceWindow() {
		t.Error("12:00 should be outside 22:00-06:00 window")
	}

	// 21:59 should be outside window
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 21, 59, 0, 0, time.UTC) }
	if su.inMaintenanceWindow() {
		t.Error("21:59 should be outside 22:00-06:00 window")
	}

	// 06:00 should be outside window (end is exclusive)
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 22, 6, 0, 0, 0, time.UTC) }
	if su.inMaintenanceWindow() {
		t.Error("06:00 should be outside 22:00-06:00 window (end exclusive)")
	}
}

func TestSelfUpdateMinimumVersion(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version:        "26.21.31",
		MinimumVersion: "26.09.71",
	}, false)
	ts := newSignedTestServer(t, manifest, nil)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		Spread:      0,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.check(context.Background())

	st := su.extendedStatus()
	if !strings.Contains(st.DownloadStatus, "upgrade requires intermediate") {
		t.Errorf("expected minimum version error, got %q (last error %q)", st.DownloadStatus, st.LastError)
	}

	events := su.History()
	if len(events) != 1 || events[0].Result != "blocked-minimum-version" {
		t.Errorf("expected blocked-minimum-version event, got %v", events)
	}
}

func TestSelfUpdateDiskSpaceCheck(t *testing.T) {
	prefix, target := newTestPrefix(t)

	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.targetPath = target
	su.setPrefix(prefix)

	// Should not error for reasonable size (disk is not full)
	err := su.checkDiskSpace(1024)
	if err != nil {
		t.Errorf("unexpected error for small size: %v", err)
	}
}

func TestSelfUpdateAtomicRename(t *testing.T) {
	prefix, target := newTestPrefix(t)
	origRunning, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}

	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.targetPath = target
	su.setPrefix(prefix)

	newZe := makeFakeZeScript("26.21.31")
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, newZe)
	tmpPath := filepath.Join(installlayout.ZeHome(prefix), archiveTempPrefix+"atomic-test")
	if err := os.WriteFile(tmpPath, archiveBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	installedDir, err := su.stageVersionDirectory(context.Background(), tmpPath, "26.21.31")
	if err != nil {
		t.Fatalf("stageVersionDirectory failed: %v", err)
	}
	wantDir := installlayout.VersionDir(prefix, "26.21.31")
	if installedDir != wantDir {
		t.Fatalf("installedDir = %q, want %q", installedDir, wantDir)
	}

	// Verify installed version directory has the new binary
	data, err := os.ReadFile(filepath.Join(wantDir, installlayout.BinaryName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, newZe) {
		t.Error("installed version binary content mismatch after stage")
	}

	// Verify running version is untouched and no .prev exists
	runningData, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(runningData, origRunning) {
		t.Error("running version binary was modified during stage")
	}
	if fileExists(target + ".prev") {
		t.Error(".prev must not be created on versioned installs")
	}
}

func TestSelfUpdateRollback(t *testing.T) {
	prefix, target := newTestPrefix(t)

	restarted := false
	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.running = "26.21.31"
	su.targetPath = target
	su.setPrefix(prefix)
	su.restartFunc = func(string, []string) error { restarted = true; return nil }

	err := su.Rollback()
	if err == nil {
		t.Fatal("Rollback must refuse on versioned installs and return the three commands")
	}
	if restarted {
		t.Error("restart must not be called when Rollback refuses")
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	for _, cmd := range []string{
		"sudo systemctl stop ze.service",
		"ze uninstall version 26.21.31",
		"sudo systemctl start ze.service",
	} {
		if !strings.Contains(opErr.Error(), cmd) {
			t.Errorf("Rollback error missing %q:\n%s", cmd, opErr.Error())
		}
	}
}

func TestSelfUpdateRollbackNoPrev(t *testing.T) {
	prefix, target := newTestPrefix(t)

	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.running = "26.01.41"
	su.targetPath = target
	su.setPrefix(prefix)
	su.restartFunc = func(string, []string) error { return nil }

	err := su.Rollback()
	if err == nil {
		t.Fatal("expected refusal from Rollback")
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	if !strings.Contains(opErr.Error(), "ze uninstall version 26.01.41") {
		t.Errorf("Rollback refusal did not name ze uninstall version 26.01.41: %v", err)
	}
}

func TestSelfUpdateHistory(t *testing.T) {
	dir := t.TempDir()
	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.targetPath = filepath.Join(dir, "ze-test")
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	// Record more than 20 events
	for i := range 25 {
		su.recordEvent("26.01.41", "26.05."+string(rune('A'+i)), "success")
	}

	events := su.History()
	if len(events) != historyMaxEvents {
		t.Errorf("expected %d events, got %d", historyMaxEvents, len(events))
	}
}

// VALIDATES: AC-3 -- an unsigned manifest lacking statement/signature/sha256 is
// refused in auto-apply mode with failed-signature recorded in history.
// PREVENTS: auto-apply downloading or installing an unsigned manifest.
func TestSelfUpdateNoSha256AutoApply(t *testing.T) {
	pub, _ := testSigningKeyPair(t)
	target := newTestBinary(t)
	ts, hits := newRawTestServer(t, []byte(`{"version":"26.21.31"}`), []byte("unsigned binary"))

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		Spread:      0,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.check(context.Background())

	if hits.Load() != 0 {
		t.Fatalf("binary endpoint hit %d times on unsigned manifest, want 0", hits.Load())
	}
	st := su.extendedStatus()
	if !strings.Contains(st.LastError, "sent no signature") {
		t.Errorf("expected unsigned manifest error, got %q", st.LastError)
	}
	events := su.History()
	if len(events) != 1 || events[0].Result != updateResultFail {
		t.Errorf("expected failed-signature event, got %v", events)
	}
}

// VALIDATES: AC-3 -- manual download refuses an unsigned manifest lacking
// statement/signature/sha256; the legacy unverified fallback is deleted.
// PREVENTS: manual commands bypassing signature and digest verification.
func TestSelfUpdateManualNoSha256(t *testing.T) {
	pub, _ := testSigningKeyPair(t)
	target := newTestBinary(t)
	ts, hits := newRawTestServer(t, []byte(`{"version":"26.21.31"}`), []byte("new binary no hash"))

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		TrustedKeys: []string{pub.AuthorizedKey()},
	})

	_, err := su.manualDownload(context.Background())
	if err == nil {
		t.Fatal("manualDownload accepted unsigned manifest without signature/sha256")
	}
	if hits.Load() != 0 {
		t.Fatalf("binary endpoint hit %d times on unsigned manifest, want 0", hits.Load())
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	if !strings.Contains(opErr.Problem(), "sent no signature") {
		t.Errorf("problem = %q, want unsigned refusal", opErr.Problem())
	}
	if !strings.Contains(opErr.Fix(), "ze appliance sign binary") {
		t.Errorf("fix = %q, want signing command", opErr.Fix())
	}
}

func TestSelfUpdateManualBypassesPause(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	newBinary := []byte("new binary paused server")
	newHash := computeSHA256(newBinary)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  newHash,
		Size:    int64(len(newBinary)),
	}, true)
	ts := newSignedTestServer(t, manifest, newBinary)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		TrustedKeys: []string{pub.AuthorizedKey()},
	})

	ver, err := su.manualDownload(context.Background())
	if err != nil {
		t.Fatalf("manualDownload with pause failed: %v", err)
	}
	if ver != "26.21.31" {
		t.Errorf("expected version 26.21.31, got %q", ver)
	}
	if got := su.extendedStatus().SigningKeyFingerprint; got != pub.Fingerprint() {
		t.Errorf("SigningKeyFingerprint = %q, want %q", got, pub.Fingerprint())
	}
}

func TestSelfUpdateDownloadURLValidation(t *testing.T) {
	su := mustNewSelfUpdater(t, "https://update.example.com/version.json", SelfUpdateConfig{}, BackendOptions{})

	// HTTPS download URL should be accepted
	_, err := su.resolveDownloadURL("https://cdn.example.com/ze")
	if err != nil {
		t.Errorf("HTTPS should be accepted: %v", err)
	}

	// HTTP non-localhost should be rejected
	_, err = su.resolveDownloadURL("http://evil.com/ze")
	if err == nil {
		t.Error("HTTP non-localhost should be rejected")
	}

	// HTTP localhost should be accepted
	_, err = su.resolveDownloadURL("http://127.0.0.1:8080/ze")
	if err != nil {
		t.Errorf("HTTP localhost should be accepted: %v", err)
	}

	// A host that merely BEGINS with a loopback spelling is not loopback. The
	// rule compared it by prefix until 2026-09-03, so an update host serving a
	// manifest could name either of these and have the binary fetched over
	// plain HTTP from a host it chose.
	for _, lookalike := range []string{
		"http://127.0.0.1.example.com/ze",
		"http://localhost.example.com/ze",
	} {
		if _, err := su.resolveDownloadURL(lookalike); err == nil {
			t.Errorf("%q was accepted as loopback", lookalike)
		}
	}

	// Empty URL should derive from config
	url, err := su.resolveDownloadURL("")
	if err != nil {
		t.Errorf("empty URL derivation failed: %v", err)
	}
	if !strings.HasPrefix(url, "https://update.example.com/") {
		t.Errorf("derived URL unexpected: %q", url)
	}
}

func TestSelfUpdateHeldTempSkipsRedownload(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	newBinary := []byte("new binary held")
	newHash := computeSHA256(newBinary)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  newHash,
		Size:    int64(len(newBinary)),
	}, false)

	downloadCount := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(manifest); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		downloadCount++
		if _, err := w.Write(newBinary); err != nil {
			return
		}
	}))
	t.Cleanup(ts.Close)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:        true,
		Spread:           0,
		MaintenanceStart: "02:00",
		MaintenanceEnd:   "06:00",
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	// Time outside window: download but don't stage
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	su.check(context.Background())
	if downloadCount != 1 {
		t.Fatalf("expected 1 download, got %d (last error %q)", downloadCount, su.Status().LastError)
	}

	// Second check with same version: should not re-download
	su.check(context.Background())
	if downloadCount != 1 {
		t.Errorf("expected no re-download, got %d downloads", downloadCount)
	}

	st := su.extendedStatus()
	if st.DownloadStatus != "waiting for maintenance window" {
		t.Errorf("expected waiting for maintenance window, got %q", st.DownloadStatus)
	}
}

func TestSelfUpdateHeldTempDiscardedOnNewVersion(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)

	newArchive := makeTestReleaseArchive(t, "26.21.31", nil, nil)
	manifest1 := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  computeSHA256(newArchive),
		Size:    int64(len(newArchive)),
	}, false)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(manifest1)
			return
		}
		_, _ = w.Write(newArchive)
	}))
	t.Cleanup(ts.Close)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:        true,
		Spread:           0,
		MaintenanceStart: "02:00",
		MaintenanceEnd:   "06:00",
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	// First check: downloads v20, held outside window
	su.check(context.Background())

	su.mu.RLock()
	heldTemp := su.verifiedTempPath
	su.mu.RUnlock()
	if heldTemp == "" {
		t.Fatalf("expected held temp path (last error %q)", su.Status().LastError)
	}
	if !fileExists(heldTemp) {
		t.Fatal("held temp file should exist")
	}

	// Server publishes v21
	newArchive2 := makeTestReleaseArchive(t, "26.21.41", nil, nil)
	manifest2 := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.41",
		SHA256:  computeSHA256(newArchive2),
		Size:    int64(len(newArchive2)),
	}, false)
	ts.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(manifest2)
			return
		}
		_, _ = w.Write(newArchive2)
	})

	su.check(context.Background())

	// Old temp should be gone
	if fileExists(heldTemp) {
		t.Error("old temp file should have been deleted")
	}
}

// VALIDATES: AC-3 -- auto-apply check refuses an unsigned manifest before any
// binary request is sent, leaves the running binary untouched, records
// failed-signature in history, and raises doctor-update-signature-invalid.
// PREVENTS: automatic self-update accepting unsigned server responses.
func TestCheckRefusesUnsignedManifest(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	pub, _ := testSigningKeyPair(t)
	target := newTestBinary(t)
	origBytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}

	ts, hits := newRawTestServer(t, []byte(`{"version":"26.21.31","sha256":"`+strings.Repeat("a", 64)+`","size":100}`), []byte("evil binary"))
	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		Spread:      0,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.check(context.Background())

	if hits.Load() != 0 {
		t.Fatalf("binary download attempted %d times on unsigned manifest, want 0", hits.Load())
	}
	gotBytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origBytes, gotBytes) {
		t.Fatal("running binary was modified despite unsigned manifest")
	}
	st := su.extendedStatus()
	if !strings.Contains(st.LastError, ts.URL) || !strings.Contains(st.LastError, "ze appliance sign binary") {
		t.Errorf("LastError = %q, want server URL and signing command", st.LastError)
	}
	events := su.History()
	if len(events) != 1 || events[0].Result != updateResultFail {
		t.Fatalf("History = %+v, want 1 failed-signature event", events)
	}
	var raised bool
	for _, w := range report.Warnings() {
		if w.Code == codeUpdateSignatureInvalid {
			raised = true
		}
	}
	if !raised {
		t.Fatalf("expected %s warning on report bus", codeUpdateSignatureInvalid)
	}
}

// VALIDATES: AC-3, AC-4, AC-5, AC-6, AC-9, AC-11 -- manualDownload and
// manualApply share one verification path and refuse unsigned manifests,
// unknown keys (naming fingerprint), tampered statements, wrong namespaces,
// wrong arch/flavor, and empty trusted key sets before downloading any binary.
// PREVENTS: manual update commands diverging from automatic verification.
func TestManualPathsShareVerification(t *testing.T) {
	trustedPub, trustedPriv := testSigningKeyPair(t)
	untrustedPub, untrustedPriv := testSigningKeyPair(t)
	payload := []byte("signed binary payload")
	baseStmt := updatesig.BinaryStatement{
		Format:  updatesig.FormatBinary,
		Version: "26.21.31",
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Flavor:  updatesig.FlavorDistro,
		SHA256:  computeSHA256(payload),
		Size:    int64(len(payload)),
		Issued:  time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC),
	}

	mustRawManifest := func(t *testing.T, m updatesig.BinaryManifest) []byte {
		t.Helper()
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	// Tamper one byte in statement after signing (AC-5).
	rawStmt, err := json.Marshal(baseStmt)
	if err != nil {
		t.Fatal(err)
	}
	validSig, err := updatesig.Sign(rawStmt, updatesig.NamespaceBinary, trustedPriv)
	if err != nil {
		t.Fatal(err)
	}
	tamperedStmt := append([]byte(nil), rawStmt...)
	tamperedStmt[len(tamperedStmt)-2] ^= 0x01

	// Sign under image namespace instead of binary namespace (AC-6).
	imageNSSig, err := updatesig.Sign(rawStmt, updatesig.NamespaceImage, trustedPriv)
	if err != nil {
		t.Fatal(err)
	}

	wrongArchStmt := baseStmt
	if runtime.GOARCH == "amd64" {
		wrongArchStmt.Arch = "arm64"
	} else {
		wrongArchStmt.Arch = "amd64"
	}

	wrongFlavorStmt := baseStmt
	wrongFlavorStmt.Flavor = updatesig.FlavorAppliance

	cases := []struct {
		name             string
		rawManifest      []byte
		trustedKeys      []string
		wantProblemSub   string
		wantFixSub       string
		wantHistoryEvent string
	}{
		{
			name:             "unsigned manifest (AC-3)",
			rawManifest:      []byte(`{"version":"26.21.31"}`),
			trustedKeys:      []string{trustedPub.AuthorizedKey()},
			wantProblemSub:   "sent no signature",
			wantFixSub:       "ze appliance sign binary",
			wantHistoryEvent: updateResultFail,
		},
		{
			name:             "unknown signing key (AC-4)",
			rawManifest:      mustRawManifest(t, makeSignedManifest(t, untrustedPriv, baseStmt, false)),
			trustedKeys:      []string{trustedPub.AuthorizedKey()},
			wantProblemSub:   untrustedPub.Fingerprint(),
			wantFixSub:       "set system update-check trusted-key",
			wantHistoryEvent: updateResultFail,
		},
		{
			name: "tampered statement byte (AC-5)",
			rawManifest: mustRawManifest(t, updatesig.BinaryManifest{
				Statement: base64.StdEncoding.EncodeToString(tamperedStmt),
				Signature: string(validSig),
			}),
			trustedKeys:      []string{trustedPub.AuthorizedKey()},
			wantProblemSub:   "signature verification failed",
			wantFixSub:       "ze appliance sign binary",
			wantHistoryEvent: updateResultFail,
		},
		{
			name: "image namespace signature (AC-6)",
			rawManifest: mustRawManifest(t, updatesig.BinaryManifest{
				Statement: base64.StdEncoding.EncodeToString(rawStmt),
				Signature: string(imageNSSig),
			}),
			trustedKeys:      []string{trustedPub.AuthorizedKey()},
			wantProblemSub:   updatesig.NamespaceImage,
			wantFixSub:       "ze appliance sign binary",
			wantHistoryEvent: updateResultFail,
		},
		{
			name:           "wrong arch (AC-9)",
			rawManifest:    mustRawManifest(t, makeSignedManifest(t, trustedPriv, wrongArchStmt, false)),
			trustedKeys:    []string{trustedPub.AuthorizedKey()},
			wantProblemSub: wrongArchStmt.Arch,
			wantFixSub:     runtime.GOARCH,
		},
		{
			name:           "wrong flavor (AC-9)",
			rawManifest:    mustRawManifest(t, makeSignedManifest(t, trustedPriv, wrongFlavorStmt, false)),
			trustedKeys:    []string{trustedPub.AuthorizedKey()},
			wantProblemSub: updatesig.FlavorAppliance,
			wantFixSub:     updatesig.FlavorDistro,
		},
		{
			name:             "no trusted keys (AC-11)",
			rawManifest:      mustRawManifest(t, makeSignedManifest(t, trustedPriv, baseStmt, false)),
			trustedKeys:      nil,
			wantProblemSub:   "no update key is trusted",
			wantFixSub:       "set system update-check trusted-key",
			wantHistoryEvent: updateResultFail,
		},
	}

	prevRelease := releaseUpdateKeys
	releaseUpdateKeys = func() []updatesig.PublicKey { return nil }
	t.Cleanup(func() { releaseUpdateKeys = prevRelease })

	for _, tc := range cases {
		for _, mode := range []string{"manualDownload", "manualApply"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				target := newTestBinary(t)
				origBytes, readErr := os.ReadFile(target)
				if readErr != nil {
					t.Fatal(readErr)
				}
				ts, hits := newRawTestServer(t, tc.rawManifest, payload)
				su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
					TrustedKeys: tc.trustedKeys,
				})

				var callErr error
				if mode == "manualDownload" {
					_, callErr = su.manualDownload(context.Background())
				} else {
					_, callErr = su.manualApply(context.Background())
				}
				if callErr == nil {
					t.Fatalf("%s accepted %s", mode, tc.name)
				}
				if hits.Load() != 0 {
					t.Fatalf("%s requested binary %d times before verification failed, want 0", mode, hits.Load())
				}
				var opErr *opererr.Error
				if !errors.As(callErr, &opErr) {
					t.Fatalf("%s error is not *opererr.Error: %T %v", mode, callErr, callErr)
				}
				if !strings.Contains(opErr.Problem(), tc.wantProblemSub) {
					t.Errorf("problem = %q, want substring %q", opErr.Problem(), tc.wantProblemSub)
				}
				if !strings.Contains(opErr.Fix(), tc.wantFixSub) {
					t.Errorf("fix = %q, want substring %q", opErr.Fix(), tc.wantFixSub)
				}
				afterBytes, readErr := os.ReadFile(target)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if !bytes.Equal(origBytes, afterBytes) {
					t.Fatal("running binary was modified on refusal")
				}
				if tc.wantHistoryEvent != "" {
					events := su.History()
					if len(events) != 1 || events[0].Result != tc.wantHistoryEvent {
						t.Errorf("History = %+v, want [%s]", events, tc.wantHistoryEvent)
					}
				}
			})
		}
	}
}

// VALIDATES: AC-7 and download-body boundary tests -- downloadArchive stops at
// signed size+1 and refuses an oversized body, while a truncated (size-1) body
// fails checksum verification and removes its temp archive file.
// PREVENTS: an update server streaming an oversized payload past the signed size.
func TestDownloadStopsAtSignedSize(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	exactPayload := []byte("exactly-twenty-bytes")
	stmt := updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  computeSHA256(exactPayload),
		Size:    int64(len(exactPayload)),
	}
	manifest := makeSignedManifest(t, priv, stmt, false)

	t.Run("size plus one refused", func(t *testing.T) {
		prefix, target := newTestPrefix(t)
		oversized := append(append([]byte(nil), exactPayload...), 'X')
		ts := newSignedTestServer(t, manifest, oversized)
		su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
			TrustedKeys: []string{pub.AuthorizedKey()},
		})
		_, err := su.manualDownload(context.Background())
		if err == nil {
			t.Fatal("manualDownload accepted body longer than signed size")
		}
		if !strings.Contains(err.Error(), "exceeds signed size") {
			t.Errorf("error = %v, want exceeds signed size", err)
		}
		entries, _ := os.ReadDir(installlayout.ZeHome(prefix))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), archiveTempPrefix) {
				t.Errorf("temp file left behind after size overflow: %s", e.Name())
			}
		}
	})

	t.Run("size minus one fails checksum", func(t *testing.T) {
		prefix, target := newTestPrefix(t)
		truncated := exactPayload[:len(exactPayload)-1]
		ts := newSignedTestServer(t, manifest, truncated)
		su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
			TrustedKeys: []string{pub.AuthorizedKey()},
		})
		_, err := su.manualDownload(context.Background())
		if err == nil {
			t.Fatal("manualDownload accepted truncated body")
		}
		if !strings.Contains(err.Error(), "checksum mismatch") {
			t.Errorf("error = %v, want checksum mismatch", err)
		}
		entries, _ := os.ReadDir(installlayout.ZeHome(prefix))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), archiveTempPrefix) {
				t.Errorf("temp file left behind after truncated download: %s", e.Name())
			}
		}
	})
}

// VALIDATES: AC-12, AC-46 -- attemptStage re-hashes the held archive before
// unpacking; if modified on disk during the maintenance-window wait, staging is
// refused with checksum mismatch, the tampered file is removed, failed-checksum
// is recorded, no version directory is created, and the running version stays
// untouched.
// PREVENTS: a held archive replaced on disk before the maintenance window opens
// from being unpacked into a version directory.
func TestStageRehashesHeldFile(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	prefix, target := newTestPrefix(t)
	origBytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, nil)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  computeSHA256(archiveBytes),
		Size:    int64(len(archiveBytes)),
	}, false)
	ts := newSignedTestServer(t, manifest, archiveBytes)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:        true,
		Spread:           0,
		MaintenanceStart: "02:00",
		MaintenanceEnd:   "06:00",
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	// Download outside window so the archive is held on disk.
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }
	su.check(context.Background())

	su.mu.RLock()
	heldTemp := su.verifiedTempPath
	su.mu.RUnlock()
	if heldTemp == "" {
		t.Fatalf("expected held temp file (status %q, last error %q)", su.extendedStatus().DownloadStatus, su.Status().LastError)
	}

	// Tamper with the held archive before the maintenance window opens.
	if err := os.WriteFile(heldTemp, []byte("tampered archive during wait"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Open the maintenance window and trigger check again.
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 3, 0, 0, 0, time.UTC) }
	su.check(context.Background())

	st := su.extendedStatus()
	if !strings.Contains(st.DownloadStatus, "checksum mismatch") {
		t.Errorf("DownloadStatus = %q, want checksum mismatch", st.DownloadStatus)
	}
	if fileExists(heldTemp) {
		t.Errorf("tampered held file %s was not removed", heldTemp)
	}
	if fileExists(installlayout.VersionDir(prefix, "26.21.31")) {
		t.Error("version directory should not be created when re-hash refuses staging")
	}
	afterBytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origBytes, afterBytes) {
		t.Fatal("running binary was modified despite tampered held file")
	}
	events := su.History()
	if len(events) != 1 || events[0].Result != updateResultFailedChecksum {
		t.Fatalf("History = %+v, want 1 failed-checksum event", events)
	}
}

// VALIDATES: AC-8 -- manualDownload and manualApply refuse equal or older
// signed releases (including YY.WW.DR release-within-a-day ordering) with an operator
// error reporting "not newer" and the rollback fix, while accepting a strictly
// newer release of the same day.
// PREVENTS: replay of a validly signed older release downgrading the router.
func TestDowngradeRefusedByCompareReleases(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	payload := []byte("signed release payload")

	refusedCases := []struct {
		name    string
		running string
		remote  string
	}{
		{"equal release", "26.20.71", "26.20.71"},
		{"older day release", "26.20.71", "26.14.31"},
		{"older release of the same day", "26.20.79", "26.20.72"},
		{"dev running build", "dev", "26.21.31"},
	}
	for _, tc := range refusedCases {
		t.Run(tc.name, func(t *testing.T) {
			target := newTestBinary(t)
			manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
				Version: tc.remote,
				SHA256:  computeSHA256(payload),
				Size:    int64(len(payload)),
			}, false)
			ts := newSignedTestServer(t, manifest, payload)
			su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
				TrustedKeys: []string{pub.AuthorizedKey()},
			})
			su.running = tc.running

			_, err := su.manualDownload(context.Background())
			if err == nil {
				t.Fatalf("manualDownload accepted non-newer version %q over running %q", tc.remote, tc.running)
			}
			var opErr *opererr.Error
			if !errors.As(err, &opErr) {
				t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
			}
			if !strings.Contains(opErr.Problem(), "not newer") {
				t.Errorf("problem = %q, want 'not newer'", opErr.Problem())
			}
			if opErr.Fix() != fixRollback {
				t.Errorf("fix = %q, want %q", opErr.Fix(), fixRollback)
			}
		})
	}

	// Positive polarity: release 26.20.79 > 26.20.72 of the same day succeeds.
	t.Run("newer release of the same day accepted", func(t *testing.T) {
		target := newTestBinary(t)
		manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
			Version: "26.20.79",
			SHA256:  computeSHA256(payload),
			Size:    int64(len(payload)),
		}, false)
		ts := newSignedTestServer(t, manifest, payload)
		su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
			TrustedKeys: []string{pub.AuthorizedKey()},
		})
		su.running = "26.20.72"

		ver, err := su.manualDownload(context.Background())
		if err != nil {
			t.Fatalf("manualDownload refused newer release of the same day: %v", err)
		}
		if ver != "26.20.79" {
			t.Errorf("ver = %q, want 26.20.79", ver)
		}
	})
}

// VALIDATES: D-2 -- configuring trusted-key replaces compiled-in release keys
// rather than adding to them: a release-key signature verifies when trusted-key
// is empty, is refused with UnknownKeyError once an operator trusted-key is
// configured, and the operator-signed manifest verifies under that key.
// PREVENTS: additive trust letting a release key remain trusted after an
// operator pins their own feed or revokes a compromised release key.
func TestConfiguredKeyReplacesReleaseKeys(t *testing.T) {
	releasePub, releasePriv := testSigningKeyPair(t)
	operatorPub, operatorPriv := testSigningKeyPair(t)

	prevRelease := releaseUpdateKeys
	releaseUpdateKeys = func() []updatesig.PublicKey { return []updatesig.PublicKey{releasePub} }
	t.Cleanup(func() { releaseUpdateKeys = prevRelease })

	payload := []byte("signed binary payload")
	stmt := updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  computeSHA256(payload),
		Size:    int64(len(payload)),
	}
	releaseManifest := makeSignedManifest(t, releasePriv, stmt, false)
	operatorManifest := makeSignedManifest(t, operatorPriv, stmt, false)

	// With no trusted-key configured, compiled-in release key is accepted.
	tsRel := newSignedTestServer(t, releaseManifest, payload)
	suDefault := newTestUpdater(t, tsRel.URL, newTestBinary(t), SelfUpdateConfig{})
	if ver, err := suDefault.manualDownload(context.Background()); err != nil || ver != "26.21.31" {
		t.Fatalf("release-signed manifest failed with default release keys: ver=%q err=%v", ver, err)
	}

	// Once an operator trusted-key is configured, the release key is refused.
	suPinned := newTestUpdater(t, tsRel.URL, newTestBinary(t), SelfUpdateConfig{
		TrustedKeys: []string{operatorPub.AuthorizedKey()},
	})
	_, err := suPinned.manualDownload(context.Background())
	if err == nil {
		t.Fatal("release-signed manifest was accepted even though operator trusted-key was configured")
	}
	if !strings.Contains(err.Error(), releasePub.Fingerprint()) {
		t.Errorf("refusal did not name release key fingerprint %s: %v", releasePub.Fingerprint(), err)
	}

	// Operator-signed manifest is accepted under the configured operator key.
	tsOp := newSignedTestServer(t, operatorManifest, payload)
	suOp := newTestUpdater(t, tsOp.URL, newTestBinary(t), SelfUpdateConfig{
		TrustedKeys: []string{operatorPub.AuthorizedKey()},
	})
	if ver, err := suOp.manualDownload(context.Background()); err != nil || ver != "26.21.31" {
		t.Fatalf("operator-signed manifest failed under configured trusted-key: ver=%q err=%v", ver, err)
	}
}

func TestSelfUpdateStaleCleanup(t *testing.T) {
	prefix, target := newTestPrefix(t)
	zeHome := installlayout.ZeHome(prefix)

	// Create stale dot-prefixed temp archive and staging directory inside Ze home
	staleArchive := filepath.Join(zeHome, archiveTempPrefix+"abc123")
	staleStageDir := filepath.Join(zeHome, stagingDirPrefix+"26.21.31-xyz")
	if err := os.WriteFile(staleArchive, []byte("stale-archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(staleStageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleStageDir, "ze"), []byte("partial"), 0o755); err != nil {
		t.Fatal(err)
	}

	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.targetPath = target
	su.setPrefix(prefix)
	su.cleanStaleTempFiles()

	if fileExists(staleArchive) {
		t.Error("stale temp archive not cleaned")
	}
	if fileExists(staleStageDir) {
		t.Error("stale staging dir not cleaned")
	}
	if !fileExists(target) {
		t.Error("running version binary must not be removed by stale cleanup")
	}
}

// newHistoryStore registers a fresh owned tree as the process-wide statestore.
// The test MUST finish its state operations before cleanup closes the owner.
func newHistoryStore(t *testing.T) {
	t.Helper()
	bs, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("storage.Create: %v", err)
	}
	statestore.SetStore(bs)
	t.Cleanup(func() {
		statestore.SetStore(nil)
		if cerr := bs.Close(); cerr != nil {
			t.Errorf("close store: %v", cerr)
		}
	})
}

// VALIDATES: update history survives a new updater over the shared store.
func TestSelfUpdateHistoryPersist(t *testing.T) {
	newHistoryStore(t)
	target := filepath.Join(t.TempDir(), "ze-test")

	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.targetPath = target
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	su.recordEvent("26.01.41", "26.21.31", "success")
	su.recordEvent("26.21.31", "26.21.41", "failed-checksum")

	// New updater loads from the persisted zefs store.
	su2 := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su2.targetPath = target
	su2.loadHistory()

	events := su2.History()
	if len(events) != 2 {
		t.Fatalf("expected 2 persisted events, got %d", len(events))
	}
	if events[0].Result != "success" {
		t.Errorf("first event result: %q", events[0].Result)
	}
	if events[1].Result != "failed-checksum" {
		t.Errorf("second event result: %q", events[1].Result)
	}
}

// VALIDATES: a corrupt update-history blob in the zefs store yields empty history
// without error (best-effort restore, no crash).
func TestSelfUpdateHistoryPersistCorrupt(t *testing.T) {
	newHistoryStore(t)
	target := filepath.Join(t.TempDir(), "ze-test")

	// Corrupt blob under the update-history key in the registered store.
	if _, err := statestore.Put(zefs.KeyConfigUpdateHistory.Pattern, []byte("not json{{{")); err != nil {
		t.Fatal(err)
	}

	su := mustNewSelfUpdater(t, "http://localhost/version.json", SelfUpdateConfig{}, BackendOptions{})
	su.targetPath = target
	su.loadHistory()

	events := su.History()
	if len(events) != 0 {
		t.Errorf("corrupt blob should yield empty history, got %d events", len(events))
	}
}

func TestSelfUpdateConfigValidation(t *testing.T) {
	// immediate + time = error
	err := validateSelfUpdateConfig(SelfUpdateConfig{
		RestartImmediate: true,
		RestartTime:      "03:00",
	})
	if err == nil {
		t.Error("immediate+time should be rejected")
	}
	if !strings.Contains(err.Error(), "mutually exclusive") {
		t.Errorf("unexpected error: %v", err)
	}

	// Malformed time
	err = validateSelfUpdateConfig(SelfUpdateConfig{RestartTime: "25:00"})
	if err == nil {
		t.Error("25:00 should be rejected")
	}

	err = validateSelfUpdateConfig(SelfUpdateConfig{RestartTime: "abc"})
	if err == nil {
		t.Error("abc should be rejected")
	}

	// Valid configs
	err = validateSelfUpdateConfig(SelfUpdateConfig{RestartTime: "03:00"})
	if err != nil {
		t.Errorf("03:00 should be valid: %v", err)
	}

	err = validateSelfUpdateConfig(SelfUpdateConfig{RestartImmediate: true})
	if err != nil {
		t.Errorf("immediate alone should be valid: %v", err)
	}

	err = validateSelfUpdateConfig(SelfUpdateConfig{})
	if err != nil {
		t.Errorf("empty config should be valid: %v", err)
	}

	// Malformed maintenance window
	err = validateSelfUpdateConfig(SelfUpdateConfig{MaintenanceStart: "99:99"})
	if err == nil {
		t.Error("99:99 should be rejected")
	}
}

func TestParseHHMM(t *testing.T) {
	tests := []struct {
		input string
		valid bool
		h, m  int
	}{
		{"00:00", true, 0, 0},
		{"23:59", true, 23, 59},
		{"12:30", true, 12, 30},
		{"24:00", false, 0, 0},
		{"12:60", false, 0, 0},
		{"abc", false, 0, 0},
		{"1:00", false, 0, 0},
		{"", false, 0, 0},
	}

	for _, tt := range tests {
		result, err := parseHHMM(tt.input)
		if tt.valid {
			if err != nil {
				t.Errorf("parseHHMM(%q) unexpected error: %v", tt.input, err)
			}
			if result.hour != tt.h || result.minute != tt.m {
				t.Errorf("parseHHMM(%q) = %d:%d, want %d:%d", tt.input, result.hour, result.minute, tt.h, tt.m)
			}
		} else if err == nil {
			t.Errorf("parseHHMM(%q) expected error", tt.input)
		}
	}
}

// updateFiles answers as an update server does: /version.json with manifest,
// any other path with binary.
func updateFiles(manifest updatesig.BinaryManifest, binary []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version.json" {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(manifest); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		w.Write(binary) //nolint:errcheck // test
	}
}

// redirectingUpdateServer starts the configured TLS update server. It answers
// as updateFiles does, except for path, which it redirects to the same path
// on redirectTo.
func redirectingUpdateServer(t *testing.T, manifest updatesig.BinaryManifest, binary []byte, path, redirectTo string) *httptest.Server {
	t.Helper()
	files := updateFiles(manifest, binary)
	origin, _ := newCountingServer(t, true, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path {
			http.Redirect(w, r, redirectTo+r.URL.Path, http.StatusFound)
			return
		}
		files(w, r)
	})
	return origin
}

// VALIDATES: AC-10 of the self-update manifest authenticity spec, for the
// self-updater: a redirect of the manifest or of the binary to another host,
// or from https to http, is refused naming the redirect target and the fix,
// and the target receives no request, on the automatic check and on
// `update system firmware download` alike.
// PREVENTS: an update fetched from a server nobody configured, or over plain
// http, because the configured server answered with a redirect; the request
// carries the userinfo of the configured url.
// METHOD: the configured server is TLS and redirects one path; the target
// counts its requests and answers as a valid update server, so a followed
// redirect is a count above zero, not a failure that could pass for the
// refusal. The updater's client keeps its redirect policy and only takes the
// transport that trusts the test certificate.
func TestRedirectLeavingOriginRefused(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	binary := []byte("new binary from the configured server")
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  computeSHA256(binary),
		Size:    int64(len(binary)),
	}, false)
	binaryPath := "/" + runtime.GOOS + "/" + runtime.GOARCH

	tests := []struct {
		name      string
		path      string // the request the configured server redirects
		targetTLS bool
		problem   string // what the problem line names first
		left      func(origin *httptest.Server) string
		fix       func(origin, target *httptest.Server) string
	}{
		{
			name: "manifest to another host", path: "/version.json", targetTLS: true,
			problem: "the update manifest at ",
			left:    func(origin *httptest.Server) string { return "host " + origin.Listener.Addr().String() },
			fix: func(_, target *httptest.Server) string {
				return "set system update-check url " + target.URL + "/version.json"
			},
		},
		{
			name: "manifest to http", path: "/version.json",
			problem: "the update manifest at ",
			left:    func(*httptest.Server) string { return "scheme https" },
			fix: func(origin, _ *httptest.Server) string {
				return "serve the manifest at " + origin.URL + "/version.json over https, with no redirect"
			},
		},
		{
			name: "binary to another host", path: binaryPath, targetTLS: true,
			problem: "the update binary at ",
			left:    func(origin *httptest.Server) string { return "host " + origin.Listener.Addr().String() },
			fix: func(origin, target *httptest.Server) string {
				return `publish "download-url": "` + target.URL + binaryPath + `" in the manifest at ` +
					origin.URL + "/version.json"
			},
		},
		{
			name: "binary to http", path: binaryPath,
			problem: "the update binary at ",
			left:    func(*httptest.Server) string { return "scheme https" },
			fix: func(origin, _ *httptest.Server) string {
				return "serve the binary at " + origin.URL + binaryPath + " over https, with no redirect"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target, targetHits := newCountingServer(t, tt.targetTLS, updateFiles(manifest, binary))
			origin := redirectingUpdateServer(t, manifest, binary, tt.path, target.URL)
			fix := tt.fix(origin, target)

			su := newTestUpdater(t, origin.URL, newTestBinary(t), SelfUpdateConfig{
				AutoApply:   true,
				TrustedKeys: []string{pub.AuthorizedKey()},
			})
			su.client.Transport = origin.Client().Transport

			// The automatic check reports a manifest failure as the last
			// error and a binary failure as the download status.
			su.check(context.Background())
			st := su.extendedStatus()
			if !strings.Contains(st.LastError+st.DownloadStatus, "fix: "+fix) {
				t.Errorf("check does not report the refusal and its fix:\nlast error: %q\ndownload status: %q",
					st.LastError, st.DownloadStatus)
			}
			if st.StagedVersion != "" {
				t.Errorf("check staged %q through a refused redirect", st.StagedVersion)
			}

			_, err := su.manualDownload(context.Background())
			if err == nil {
				t.Fatal("manual download followed a redirect that leaves the configured origin")
			}
			if targetHits.Load() != 0 {
				t.Fatalf("redirect target received %d requests, want 0", targetHits.Load())
			}
			if !strings.Contains(err.Error(), tt.problem+origin.URL+tt.path) {
				t.Errorf("refusal does not name the redirected request %s: %v", origin.URL+tt.path, err)
			}
			requireUpdateRedirectRefusal(t, err, target.URL+tt.path, tt.left(origin), fix)
		})
	}
}

// VALIDATES: a redirect of the manifest and of the archive within the scheme
// and host of the configured url is still followed, and the update stages.
// PREVENTS: a redirect policy that refuses every redirect, which would break
// an update server that moves its files on the same host.
func TestRedirectWithinOriginFollowed(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	newZe := makeFakeZeScript("26.21.31")
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, newZe)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  computeSHA256(archiveBytes),
		Size:    int64(len(archiveBytes)),
	}, false)
	// The configured url is under /old, so the archive path derived from it
	// is too, and the server moved both.
	oldArchivePath := "/old/" + runtime.GOOS + "/" + runtime.GOARCH
	files := updateFiles(manifest, archiveBytes)
	origin, _ := newCountingServer(t, true, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old/version.json":
			http.Redirect(w, r, "/version.json", http.StatusFound)
		case oldArchivePath:
			http.Redirect(w, r, "/files/ze.tar.gz", http.StatusFound)
		default:
			files(w, r)
		}
	})

	prefix, target := newTestPrefix(t)
	su := newTestUpdater(t, origin.URL+"/old", target, SelfUpdateConfig{
		AutoApply:   true,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.client.Transport = origin.Client().Transport
	su.check(context.Background())

	st := su.extendedStatus()
	if st.DownloadStatus != statusStaged {
		t.Fatalf("download status = %q, want %q (last error %q)", st.DownloadStatus, statusStaged, st.LastError)
	}
	installedBin := filepath.Join(installlayout.VersionDir(prefix, "26.21.31"), installlayout.BinaryName)
	staged, err := os.ReadFile(installedBin)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(staged, newZe) {
		t.Error("staged version binary is not the one behind the same-origin redirect")
	}
}

type failingWriteStore struct {
	statestore.Storage
	writeErr error
}

func (s *failingWriteStore) WriteKey(string, []byte) error {
	return s.writeErr
}

// VALIDATES: AC-2 -- doctor-update-history-persist-failed is registered in both
// diagnostic metadata (ze show diagnostic) and diagnostic.EventCodes (the
// recent-events doctor check).
// PREVENTS: a self-update history persistence Warn log carrying a code that
// doctor-coverage refuses or that ze show doctor / ze show diagnostic cannot
// report.
func TestSelfUpdateHistoryDoctorCodeRegistered(t *testing.T) {
	meta := diagnostic.Lookup(codeUpdateHistoryPersistFailed)
	if meta == nil {
		t.Fatalf("diagnostic.Lookup(%q) = nil, want registered CodeMeta", codeUpdateHistoryPersistFailed)
	}
	if meta.Code != codeUpdateHistoryPersistFailed {
		t.Errorf("CodeMeta.Code = %q, want %q", meta.Code, codeUpdateHistoryPersistFailed)
	}
	if meta.Title == "" || meta.Description == "" {
		t.Errorf("CodeMeta for %q has empty title or description: %+v", codeUpdateHistoryPersistFailed, meta)
	}
	if !slices.Contains(diagnostic.EventCodes(), codeUpdateHistoryPersistFailed) {
		t.Errorf("diagnostic.EventCodes() does not contain %q", codeUpdateHistoryPersistFailed)
	}
}

// VALIDATES: AC-2 -- when statestore.Put fails during selfUpdater.recordEvent,
// saveHistory logs at Warn with code=doctor-update-history-persist-failed,
// names meta/config/update-history and the fix (ze show data check), raises one
// bounded transient event on internal/core/report, keeps the event in memory,
// and leaks neither the configured update URL nor its credentials.
// PREVENTS: silent loss of update history persistence errors at default WARN
// log level or credential leakage into logs and the report bus.
func TestSelfUpdateSaveHistoryFailureWarnsAndRaisesEvent(t *testing.T) {
	const (
		wantFix  = "ze show data check"
		wantHost = "updates.example.test"
	)

	prevStore := statestore.Store()
	statestore.SetStore(&failingWriteStore{writeErr: errors.New("disk full: read-only filesystem")})
	t.Cleanup(func() { statestore.SetStore(prevStore) })

	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	su := mustNewSelfUpdater(t, withUserinfo("https://"+wantHost+"/version.json"), SelfUpdateConfig{}, BackendOptions{})
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	logged := captureStderr(t, func() {
		su.recordEvent("26.01.41", "26.21.31", "success")
	})

	events := su.History()
	if len(events) != 1 || events[0].Result != "success" {
		t.Fatalf("in-memory history = %+v, want 1 success event kept despite persist failure", events)
	}

	if !strings.Contains(logged, "level=WARN") {
		t.Errorf("stderr log missing level=WARN:\n%s", logged)
	}
	if !strings.Contains(logged, "code="+codeUpdateHistoryPersistFailed) {
		t.Errorf("stderr log missing code=%s:\n%s", codeUpdateHistoryPersistFailed, logged)
	}
	if !strings.Contains(logged, zefs.KeyConfigUpdateHistory.Pattern) {
		t.Errorf("stderr log missing key %q:\n%s", zefs.KeyConfigUpdateHistory.Pattern, logged)
	}
	if !strings.Contains(logged, wantFix) {
		t.Errorf("stderr log missing fix %q:\n%s", wantFix, logged)
	}
	if !strings.Contains(logged, "disk full") {
		t.Errorf("stderr log missing underlying store error:\n%s", logged)
	}
	requireNoCredential(t, "self-update history warn log", logged)
	if strings.Contains(logged, wantHost) {
		t.Errorf("self-update history warn log leaked update URL host %q:\n%s", wantHost, logged)
	}

	var matched []report.Issue
	for _, issue := range report.Errors(0) {
		if issue.Code == codeUpdateHistoryPersistFailed {
			matched = append(matched, issue)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("report.Errors count for %q = %d, want 1 (all=%+v)", codeUpdateHistoryPersistFailed, len(matched), report.Errors(0))
	}
	got := matched[0]
	if got.Fix != wantFix {
		t.Errorf("report issue Fix = %q, want %q", got.Fix, wantFix)
	}
	if !strings.Contains(got.Subject, zefs.KeyConfigUpdateHistory.Pattern) && !strings.Contains(got.Message, zefs.KeyConfigUpdateHistory.Pattern) {
		t.Errorf("report issue neither Subject (%q) nor Message (%q) names %q", got.Subject, got.Message, zefs.KeyConfigUpdateHistory.Pattern)
	}
	requireNoCredential(t, "report issue message", got.Message)
	requireNoCredential(t, "report issue subject", got.Subject)
	requireNoCredential(t, "report issue fix", got.Fix)
	if strings.Contains(got.Message, wantHost) || strings.Contains(got.Subject, wantHost) {
		t.Errorf("report issue leaked update URL host %q: subject=%q message=%q", wantHost, got.Subject, got.Message)
	}

	// Repeated failure inside the 1-minute deduplication window must not add a
	// second report-bus entry while still keeping the new event in memory.
	_ = captureStderr(t, func() {
		su.recordEvent("26.21.31", "26.21.41", "success")
	})
	if len(su.History()) != 2 {
		t.Errorf("in-memory history len = %d, want 2 after second event", len(su.History()))
	}
	afterCount := 0
	for _, issue := range report.Errors(0) {
		if issue.Code == codeUpdateHistoryPersistFailed {
			afterCount++
		}
	}
	if afterCount != 1 {
		t.Errorf("report.Errors count after immediate retry = %d, want 1 (deduplicated)", afterCount)
	}
}

// VALIDATES: AC-23 and Q-6 (a) -- self-update downloads a signed release
// .tar.gz archive, unpacks <prefix>/lib/ze/<new>/ (ze, LICENSE, README.md)
// beside the running version, leaves every file of the running version and the
// installed launcher at <prefix>/bin/ze untouched, creates no .prev file, and
// restarts through <prefix>/bin/ze with ZE_VERSION removed from the environment.
// Also validates that an unwritable Ze home stops after verification, records
// history, and returns an operator error naming the Ze home, owner, and fix.
// PREVENTS: in-place replacement of a running version, daemon overwriting the
// root-owned launcher, or restarting pinned to the old ZE_VERSION.
func TestUpdateInstallsVersionDirectory(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	prefix, runningBin := newTestPrefix(t)
	launcherPath := installlayout.LauncherPath(prefix)

	origRunning, err := os.ReadFile(runningBin)
	if err != nil {
		t.Fatal(err)
	}
	origLauncher, err := os.ReadFile(launcherPath)
	if err != nil {
		t.Fatal(err)
	}

	const newVer = "26.49.41"
	newZe := makeFakeZeScript(newVer)
	newerLauncher := []byte("#!/bin/sh\n# newer launcher shipped in release archive\n")
	archiveBytes := makeTestReleaseArchive(t, newVer, newerLauncher, newZe)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: newVer,
		SHA256:  computeSHA256(archiveBytes),
		Size:    int64(len(archiveBytes)),
	}, false)
	ts := newSignedTestServer(t, manifest, archiveBytes)

	t.Setenv("ZE_VERSION", "26.01.41")
	t.Cleanup(env.ResetCache)
	t.Setenv("ze.log", "")
	if err := env.SetFromConfig("ze.log", "err"); err != nil {
		t.Fatal(err)
	}

	var gotRestartPath string
	var gotRestartEnv []string
	restartCalls := 0

	su := newTestUpdater(t, ts.URL, runningBin, SelfUpdateConfig{
		AutoApply:        true,
		RestartImmediate: true,
		Spread:           0,
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	su.restartFunc = func(path string, environ []string) error {
		restartCalls++
		gotRestartPath = path
		gotRestartEnv = append([]string(nil), environ...)
		return nil
	}

	su.check(context.Background())

	st := su.extendedStatus()
	if st.DownloadStatus != statusStaged {
		t.Fatalf("DownloadStatus = %q, want %q (LastError=%q)", st.DownloadStatus, statusStaged, st.LastError)
	}
	if st.StagedVersion != newVer {
		t.Errorf("StagedVersion = %q, want %q", st.StagedVersion, newVer)
	}
	wantDir := installlayout.VersionDir(prefix, newVer)
	if st.StagedPath != wantDir {
		t.Errorf("StagedPath = %q, want %q", st.StagedPath, wantDir)
	}

	// Verify the new version directory contains ze, LICENSE, and README.md.
	gotZe, err := os.ReadFile(filepath.Join(wantDir, installlayout.BinaryName))
	if err != nil {
		t.Fatalf("read installed ze: %v", err)
	}
	if !bytes.Equal(gotZe, newZe) {
		t.Error("installed ze bytes do not match archive member")
	}
	for _, extra := range []string{"LICENSE", "README.md"} {
		if !fileExists(filepath.Join(wantDir, extra)) {
			t.Errorf("installed version directory missing %s", extra)
		}
	}

	// Running version and installed launcher must be untouched (AC-23, Q-6 (a)).
	afterRunning, err := os.ReadFile(runningBin)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterRunning, origRunning) {
		t.Error("running version binary was modified during update")
	}
	afterLauncher, err := os.ReadFile(launcherPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterLauncher, origLauncher) {
		t.Error("installed launcher was overwritten by daemon; daemon must skip launcher member")
	}
	if fileExists(runningBin + ".prev") {
		t.Error(".prev file must never be created")
	}

	// Restart must invoke the prefix launcher with ZE_VERSION removed.
	if restartCalls != 1 {
		t.Fatalf("restartCalls = %d, want 1", restartCalls)
	}
	if gotRestartPath != launcherPath {
		t.Errorf("restart path = %q, want launcher %q", gotRestartPath, launcherPath)
	}
	for _, entry := range gotRestartEnv {
		if strings.HasPrefix(entry, envPrefixZeVersion) {
			t.Errorf("restart environment still carries %q; ZE_VERSION must be stripped", entry)
		}
		if strings.HasPrefix(entry, "ze.log=") {
			t.Errorf("restart environment carries %q, which the configuration wrote: the new Ze takes it for the operator's", entry)
		}
	}

	events := su.History()
	if len(events) != 1 || events[0].Result != updateResultSuccess || events[0].ToVersion != newVer {
		t.Errorf("History = %+v, want 1 success event for %s", events, newVer)
	}

	// Unwritable Ze home stops after verification and names the directory, owner, and fixes.
	t.Run("unwritable ze home refused after verification", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root bypasses directory permission checks")
		}
		roPrefix, roRunning := newTestPrefix(t)
		roHome := installlayout.ZeHome(roPrefix)
		if err := os.Chmod(roHome, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roHome, 0o755) })

		roUpdater := newTestUpdater(t, ts.URL, roRunning, SelfUpdateConfig{
			AutoApply:   true,
			Spread:      0,
			TrustedKeys: []string{pub.AuthorizedKey()},
		})
		_, err := roUpdater.manualApply(context.Background())
		if err == nil {
			t.Fatal("manualApply succeeded on unwritable Ze home")
		}
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
		}
		msg := opErr.Error()
		for _, wantSub := range []string{roHome, fixInstallSystemd, "ze doctor"} {
			if !strings.Contains(msg, wantSub) {
				t.Errorf("unwritable Ze home error missing %q:\n%s", wantSub, msg)
			}
		}
		if fileExists(installlayout.VersionDir(roPrefix, newVer)) {
			t.Error("version directory must not exist on unwritable Ze home")
		}
		hist := roUpdater.History()
		if len(hist) != 1 || hist[0].Result != updateResultFailedDownload {
			t.Errorf("History = %+v, want 1 failed-download event", hist)
		}
	})
}

// VALIDATES: AC-46 -- self-update refuses archives carrying a member outside
// the version directory (traversal, absolute path, wrong release), a symlink or
// hardlink, a device node or FIFO, a setuid or setgid mode bit, a missing ze
// binary, or a ze binary reporting the wrong version; removes the staging
// directory before any directory takes a version name; records failed-stage in
// history; and leaves the running version untouched.
// PREVENTS: malicious or malformed release archives writing outside the version
// directory or planting unsafe special files and privilege-escalation bits.
func TestUpdateRefusesUnsafeArchive(t *testing.T) {
	const newVer = "26.49.41"
	verPrefix := "usr/local/lib/ze/" + newVer + "/"
	validZeEntry := tarTestEntry{
		hdr:  tar.Header{Name: verPrefix + "ze", Mode: 0o755, Typeflag: tar.TypeReg},
		body: makeFakeZeScript(newVer),
	}

	cases := []struct {
		name    string
		entries []tarTestEntry
		wantSub string
	}{
		{
			name: "path traversal member",
			entries: []tarTestEntry{
				validZeEntry,
				{
					hdr:  tar.Header{Name: verPrefix + "../../etc/evil", Mode: 0o644, Typeflag: tar.TypeReg},
					body: []byte("pwn"),
				},
			},
			wantSub: "traversal",
		},
		{
			name: "absolute path member",
			entries: []tarTestEntry{
				validZeEntry,
				{
					hdr:  tar.Header{Name: "/etc/evil", Mode: 0o644, Typeflag: tar.TypeReg},
					body: []byte("pwn"),
				},
			},
			wantSub: "absolute",
		},
		{
			name: "member outside version directory",
			entries: []tarTestEntry{
				validZeEntry,
				{
					hdr:  tar.Header{Name: "usr/local/lib/ze/99.01.41/ze", Mode: 0o755, Typeflag: tar.TypeReg},
					body: []byte("wrong-release"),
				},
			},
			wantSub: "outside the version directory",
		},
		{
			name: "escaping symlink",
			entries: []tarTestEntry{
				validZeEntry,
				{
					hdr: tar.Header{
						Name:     verPrefix + "escape",
						Typeflag: tar.TypeSymlink,
						Linkname: "/etc/passwd",
						Mode:     0o777,
					},
				},
			},
			wantSub: "link",
		},
		{
			name: "hardlink",
			entries: []tarTestEntry{
				validZeEntry,
				{
					hdr: tar.Header{
						Name:     verPrefix + "hard",
						Typeflag: tar.TypeLink,
						Linkname: "/etc/passwd",
						Mode:     0o644,
					},
				},
			},
			wantSub: "link",
		},
		{
			name: "character device node",
			entries: []tarTestEntry{
				validZeEntry,
				{
					hdr: tar.Header{
						Name:     verPrefix + "devnull",
						Typeflag: tar.TypeChar,
						Devmajor: 1,
						Devminor: 3,
						Mode:     0o666,
					},
				},
			},
			wantSub: "special file",
		},
		{
			name: "FIFO node",
			entries: []tarTestEntry{
				validZeEntry,
				{
					hdr: tar.Header{
						Name:     verPrefix + "pipe",
						Typeflag: tar.TypeFifo,
						Mode:     0o644,
					},
				},
			},
			wantSub: "special file",
		},
		{
			name: "setuid bit",
			entries: []tarTestEntry{
				{
					hdr:  tar.Header{Name: verPrefix + "ze", Mode: 0o4755, Typeflag: tar.TypeReg},
					body: makeFakeZeScript(newVer),
				},
			},
			wantSub: "setuid",
		},
		{
			name: "setgid bit",
			entries: []tarTestEntry{
				{
					hdr:  tar.Header{Name: verPrefix + "ze", Mode: 0o2755, Typeflag: tar.TypeReg},
					body: makeFakeZeScript(newVer),
				},
			},
			wantSub: "setgid",
		},
		{
			name: "missing ze executable",
			entries: []tarTestEntry{
				{
					hdr:  tar.Header{Name: verPrefix + "LICENSE", Mode: 0o644, Typeflag: tar.TypeReg},
					body: []byte("license only\n"),
				},
			},
			wantSub: "executable ze",
		},
		{
			name: "unpacked ze reports wrong version",
			entries: []tarTestEntry{
				{
					hdr:  tar.Header{Name: verPrefix + "ze", Mode: 0o755, Typeflag: tar.TypeReg},
					body: makeFakeZeScript("26.01.51"),
				},
			},
			wantSub: "expected " + newVer,
		},
	}

	pub, priv := testSigningKeyPair(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prefix, runningBin := newTestPrefix(t)
			origRunning, err := os.ReadFile(runningBin)
			if err != nil {
				t.Fatal(err)
			}

			archiveBytes := buildTestArchive(t, tc.entries)
			manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
				Version: newVer,
				SHA256:  computeSHA256(archiveBytes),
				Size:    int64(len(archiveBytes)),
			}, false)
			ts := newSignedTestServer(t, manifest, archiveBytes)

			su := newTestUpdater(t, ts.URL, runningBin, SelfUpdateConfig{
				AutoApply:   true,
				Spread:      0,
				TrustedKeys: []string{pub.AuthorizedKey()},
			})
			su.check(context.Background())

			st := su.extendedStatus()
			if st.StagedVersion != "" {
				t.Fatalf("unsafe archive staged version %q, want empty", st.StagedVersion)
			}
			if !strings.Contains(strings.ToLower(st.DownloadStatus), strings.ToLower(tc.wantSub)) {
				t.Errorf("DownloadStatus = %q, want substring %q", st.DownloadStatus, tc.wantSub)
			}
			if fileExists(installlayout.VersionDir(prefix, newVer)) {
				t.Errorf("version directory %s must not exist after unsafe archive refusal", newVer)
			}

			entries, err := os.ReadDir(installlayout.ZeHome(prefix))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), stagingDirPrefix) {
					t.Errorf("staging directory %s was not cleaned up", e.Name())
				}
				if strings.HasPrefix(e.Name(), archiveTempPrefix) {
					t.Errorf("held archive %s was not cleaned up", e.Name())
				}
			}

			afterRunning, err := os.ReadFile(runningBin)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(afterRunning, origRunning) {
				t.Error("running version binary was modified on unsafe archive")
			}

			events := su.History()
			if len(events) != 1 || events[0].Result != updateResultFailedStage {
				t.Errorf("History = %+v, want 1 %s event", events, updateResultFailedStage)
			}
		})
	}
}

// VALIDATES: AC-46 -- a held release archive modified on disk between download
// and the maintenance window opening is refused on re-hash before unpacking,
// removed from disk, recorded as failed-checksum, and never creates a version
// directory or staging directory.
// PREVENTS: TOCTOU modification of a held archive during a maintenance-window wait.
func TestUpdateRehashesHeldArchive(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	prefix, runningBin := newTestPrefix(t)
	const newVer = "26.49.41"
	archiveBytes := makeTestReleaseArchive(t, newVer, nil, nil)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: newVer,
		SHA256:  computeSHA256(archiveBytes),
		Size:    int64(len(archiveBytes)),
	}, false)
	ts := newSignedTestServer(t, manifest, archiveBytes)

	su := newTestUpdater(t, ts.URL, runningBin, SelfUpdateConfig{
		AutoApply:        true,
		Spread:           0,
		MaintenanceStart: "02:00",
		MaintenanceEnd:   "06:00",
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	su.nowFunc = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }
	su.check(context.Background())

	su.mu.RLock()
	heldArchive := su.verifiedTempPath
	su.mu.RUnlock()
	if heldArchive == "" {
		t.Fatalf("expected held archive path (status=%q)", su.extendedStatus().DownloadStatus)
	}
	if !strings.HasPrefix(filepath.Base(heldArchive), archiveTempPrefix) {
		t.Errorf("held archive %q must be dot-prefixed inside Ze home", heldArchive)
	}

	// Replace the held archive with a different valid archive before the window opens.
	tampered := makeTestReleaseArchive(t, newVer, nil, makeFakeZeScript(newVer))
	tampered = append(tampered, 0x00)
	if err := os.WriteFile(heldArchive, tampered, 0o600); err != nil {
		t.Fatal(err)
	}

	su.nowFunc = func() time.Time { return time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC) }
	su.check(context.Background())

	if fileExists(heldArchive) {
		t.Errorf("tampered held archive %s was not removed", heldArchive)
	}
	if fileExists(installlayout.VersionDir(prefix, newVer)) {
		t.Errorf("version directory %s must not be created from tampered held archive", newVer)
	}
	events := su.History()
	if len(events) != 1 || events[0].Result != updateResultFailedChecksum {
		t.Fatalf("History = %+v, want 1 %s event", events, updateResultFailedChecksum)
	}
}

// VALIDATES: AC-47 -- Rollback() refuses in-place rollback with an *opererr.Error
// naming all three commands of the decided rollback path (stop, uninstall
// version <running>, start), does not restart, and no .prev file exists at any
// point during an update or rollback.
// PREVENTS: legacy .prev rollback surviving beside versioned installs.
func TestRollbackAnswersTheThreeCommands(t *testing.T) {
	prefix, runningBin := newTestPrefix(t)
	restarted := false

	su := newTestUpdater(t, "http://127.0.0.1", runningBin, SelfUpdateConfig{})
	su.running = "26.49.41"
	su.restartFunc = func(string, []string) error {
		restarted = true
		return nil
	}

	err := su.Rollback()
	if err == nil {
		t.Fatal("Rollback() = nil, want operator refusal")
	}
	if restarted {
		t.Error("Rollback() must not invoke restartFunc")
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("Rollback() error = %T (%v), want *opererr.Error", err, err)
	}

	full := opErr.Error()
	for _, wantCmd := range []string{
		"sudo systemctl stop ze.service",
		"ze uninstall version 26.49.41",
		"sudo systemctl start ze.service",
	} {
		if !strings.Contains(full, wantCmd) {
			t.Errorf("Rollback() error missing command %q:\n%s", wantCmd, full)
		}
	}

	if fileExists(runningBin + ".prev") {
		t.Error(".prev file must not exist")
	}
	if fileExists(filepath.Join(installlayout.ZeHome(prefix), ".prev")) {
		t.Error(".prev file must not exist in Ze home")
	}
}
