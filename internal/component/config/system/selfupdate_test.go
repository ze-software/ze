//go:build ze_distro

package system

import (
	"bytes"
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
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/updatesig"
	"github.com/ze-software/ze/pkg/zefs"
)

func computeSHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func newTestBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "ze-test")
	if err := os.WriteFile(target, []byte("old binary content for testing"), 0o755); err != nil {
		t.Fatal(err)
	}
	return target
}

func newSignedTestServer(t *testing.T, manifest updatesig.BinaryManifest, binaryContent []byte) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(manifest); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		if _, err := w.Write(binaryContent); err != nil {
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

func newTestUpdater(t *testing.T, serverURL, target string, cfg SelfUpdateConfig) *selfUpdater {
	t.Helper()
	su := newSelfUpdater(serverURL+"/version.json", 86400, cfg, nil)
	su.running = "26.01.01"
	su.flavor = updatesig.FlavorDistro
	su.targetPath = target
	su.restartFunc = func(string) error { return nil }
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }
	su.identityFunc = func() string { return "test-device-1" }
	su.identity = "test-device-1"
	return su
}

func TestSelfUpdateFullCycle(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	newBinary := []byte("new binary content v2")
	newHash := computeSHA256(newBinary)

	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.20",
		SHA256:  newHash,
		Size:    int64(len(newBinary)),
	}, false)
	ts := newSignedTestServer(t, manifest, newBinary)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		Spread:      0,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.check(context.Background())

	st := su.extendedStatus()
	if st.DownloadStatus != "staged" {
		t.Errorf("expected status staged, got %q (last error %q)", st.DownloadStatus, st.LastError)
	}
	if st.StagedVersion != "26.05.20" {
		t.Errorf("expected staged version 26.05.20, got %q", st.StagedVersion)
	}
	if st.SigningKeyFingerprint != pub.Fingerprint() {
		t.Errorf("SigningKeyFingerprint = %q, want %q", st.SigningKeyFingerprint, pub.Fingerprint())
	}

	prevPath := target + ".prev"
	if !fileExists(prevPath) {
		t.Error(".prev backup not created")
	}

	staged, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(staged, newBinary) {
		t.Error("staged binary content mismatch")
	}

	events := su.History()
	if len(events) != 1 || events[0].Result != "success" {
		t.Errorf("expected 1 success event, got %v", events)
	}
}

func TestSelfUpdateChecksumMismatch(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	newBinary := []byte("new binary content")

	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.20",
		SHA256:  strings.Repeat("0", 64),
		Size:    int64(len(newBinary)),
	}, false)
	ts := newSignedTestServer(t, manifest, newBinary)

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
	if len(events) != 1 || events[0].Result != "failed-checksum" {
		t.Errorf("expected failed-checksum event, got %v", events)
	}

	// Verify no temp files left
	dir := filepath.Dir(target)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".update.") {
			t.Errorf("temp file not cleaned up: %s", e.Name())
		}
	}
}

func TestSelfUpdateServerPaused(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.20",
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
	su1 := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{Spread: 3600}, nil)
	su1.identityFunc = func() string { return "device-A" }

	su2 := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{Spread: 3600}, nil)
	su2.identityFunc = func() string { return "device-A" }

	su3 := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{Spread: 3600}, nil)
	su3.identityFunc = func() string { return "device-B" }

	d1 := su1.computeSpreadDelay("26.05.20")
	d2 := su2.computeSpreadDelay("26.05.20")
	d3 := su3.computeSpreadDelay("26.05.20")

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
	newBinary := []byte("new binary v2")
	newHash := computeSHA256(newBinary)

	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.20",
		SHA256:  newHash,
		Size:    int64(len(newBinary)),
	}, false)
	ts := newSignedTestServer(t, manifest, newBinary)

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
	if st.DownloadStatus != "waiting for maintenance window" {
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
	if st2.DownloadStatus != "staged" {
		t.Errorf("expected staged (inside window), got %q (last error %q)", st2.DownloadStatus, st2.LastError)
	}
}

func TestSelfUpdateMaintenanceWindowMidnight(t *testing.T) {
	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{
		MaintenanceStart: "22:00",
		MaintenanceEnd:   "06:00",
	}, nil)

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
		Version:        "26.05.20",
		MinimumVersion: "26.03.01",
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
	dir := t.TempDir()
	target := filepath.Join(dir, "ze-test")
	if err := os.WriteFile(target, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
	su.targetPath = target

	// Should not error for reasonable size (disk is not full)
	err := su.checkDiskSpace(1024)
	if err != nil {
		t.Errorf("unexpected error for small size: %v", err)
	}
}

func TestSelfUpdateAtomicRename(t *testing.T) {
	target := newTestBinary(t)

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
	su.targetPath = target

	// Create a temp file to stage
	dir := filepath.Dir(target)
	newContent := []byte("new binary for atomic test")
	tmpPath := filepath.Join(dir, "ze-test.update.test123")
	if err := os.WriteFile(tmpPath, newContent, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := su.stageBinary(tmpPath); err != nil {
		t.Fatalf("stageBinary failed: %v", err)
	}

	// Verify target has new content
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, newContent) {
		t.Error("target content mismatch after stage")
	}

	// Verify .prev exists with old content
	prevData, err := os.ReadFile(target + ".prev")
	if err != nil {
		t.Fatal(".prev not created")
	}
	if string(prevData) != "old binary content for testing" {
		t.Error(".prev content mismatch")
	}
}

func TestSelfUpdateRollback(t *testing.T) {
	target := newTestBinary(t)

	// Create .prev
	prevContent := []byte("previous version binary")
	if err := os.WriteFile(target+".prev", prevContent, 0o755); err != nil {
		t.Fatal(err)
	}

	restarted := false
	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
	su.targetPath = target
	su.restartFunc = func(string) error { restarted = true; return nil }

	if err := su.Rollback(); err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}

	if !restarted {
		t.Error("restart not called after rollback")
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, prevContent) {
		t.Error("target should have .prev content after rollback")
	}

	if fileExists(target + ".prev") {
		t.Error(".prev should not exist after rollback (renamed to target)")
	}
}

func TestSelfUpdateRollbackNoPrev(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ze-test")
	if err := os.WriteFile(target, []byte("current"), 0o755); err != nil {
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
	su.targetPath = target
	su.restartFunc = func(string) error { return nil }

	err := su.Rollback()
	if err == nil {
		t.Fatal("expected error when no .prev")
	}
	if !strings.Contains(err.Error(), "no previous version") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSelfUpdateHistory(t *testing.T) {
	dir := t.TempDir()
	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
	su.targetPath = filepath.Join(dir, "ze-test")
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	// Record more than 20 events
	for i := range 25 {
		su.recordEvent("26.01.01", "26.05."+string(rune('A'+i)), "success")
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
	ts, hits := newRawTestServer(t, []byte(`{"version":"26.05.20"}`), []byte("unsigned binary"))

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
	ts, hits := newRawTestServer(t, []byte(`{"version":"26.05.20"}`), []byte("new binary no hash"))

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
		Version: "26.05.20",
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
	if ver != "26.05.20" {
		t.Errorf("expected version 26.05.20, got %q", ver)
	}
	if got := su.extendedStatus().SigningKeyFingerprint; got != pub.Fingerprint() {
		t.Errorf("SigningKeyFingerprint = %q, want %q", got, pub.Fingerprint())
	}
}

func TestSelfUpdateDownloadURLValidation(t *testing.T) {
	su := newSelfUpdater("https://update.example.com/version.json", 86400, SelfUpdateConfig{}, nil)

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
		Version: "26.05.20",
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
	dir := t.TempDir()
	target := filepath.Join(dir, "ze-test")
	if err := os.WriteFile(target, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}

	newBinary := []byte("binary v20")
	manifest1 := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.20",
		SHA256:  computeSHA256(newBinary),
		Size:    int64(len(newBinary)),
	}, false)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(manifest1)
			return
		}
		_, _ = w.Write(newBinary)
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
	newBinary2 := []byte("binary v21")
	manifest2 := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.21",
		SHA256:  computeSHA256(newBinary2),
		Size:    int64(len(newBinary2)),
	}, false)
	ts.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "version.json") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(manifest2)
			return
		}
		_, _ = w.Write(newBinary2)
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

	ts, hits := newRawTestServer(t, []byte(`{"version":"26.05.20","sha256":"`+strings.Repeat("a", 64)+`","size":100}`), []byte("evil binary"))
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
		Version: "26.05.20",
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
			rawManifest:      []byte(`{"version":"26.05.20"}`),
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

// VALIDATES: AC-7 and download-body boundary tests -- downloadBinary stops at
// signed size+1 and refuses an oversized body, while a truncated (size-1) body
// fails checksum verification and removes its temp file.
// PREVENTS: an update server streaming an oversized payload past the signed size.
func TestDownloadStopsAtSignedSize(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	exactPayload := []byte("exactly-twenty-bytes")
	stmt := updatesig.BinaryStatement{
		Version: "26.05.20",
		SHA256:  computeSHA256(exactPayload),
		Size:    int64(len(exactPayload)),
	}
	manifest := makeSignedManifest(t, priv, stmt, false)

	t.Run("size plus one refused", func(t *testing.T) {
		target := newTestBinary(t)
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
		entries, _ := os.ReadDir(filepath.Dir(target))
		for _, e := range entries {
			if strings.Contains(e.Name(), ".update.") {
				t.Errorf("temp file left behind after size overflow: %s", e.Name())
			}
		}
	})

	t.Run("size minus one fails checksum", func(t *testing.T) {
		target := newTestBinary(t)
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
		entries, _ := os.ReadDir(filepath.Dir(target))
		for _, e := range entries {
			if strings.Contains(e.Name(), ".update.") {
				t.Errorf("temp file left behind after truncated download: %s", e.Name())
			}
		}
	})
}

// VALIDATES: AC-12 -- attemptStage re-hashes the held file before staging; if
// modified on disk during the maintenance-window wait, staging is refused with
// checksum mismatch, the tampered file is removed, failed-checksum is recorded,
// and both the running binary and .prev stay untouched.
// PREVENTS: a held binary replaced on disk before the maintenance window opens
// from being renamed onto the running binary.
func TestStageRehashesHeldFile(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	target := newTestBinary(t)
	origBytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	newBinary := []byte("legitimate signed binary v20")
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.20",
		SHA256:  computeSHA256(newBinary),
		Size:    int64(len(newBinary)),
	}, false)
	ts := newSignedTestServer(t, manifest, newBinary)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:        true,
		Spread:           0,
		MaintenanceStart: "02:00",
		MaintenanceEnd:   "06:00",
		TrustedKeys:      []string{pub.AuthorizedKey()},
	})
	// Download outside window so the binary is held on disk.
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }
	su.check(context.Background())

	su.mu.RLock()
	heldTemp := su.verifiedTempPath
	su.mu.RUnlock()
	if heldTemp == "" {
		t.Fatalf("expected held temp file (status %q, last error %q)", su.extendedStatus().DownloadStatus, su.Status().LastError)
	}

	// Tamper with the held file before the maintenance window opens.
	if err := os.WriteFile(heldTemp, []byte("tampered binary during wait"), 0o755); err != nil {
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
	if fileExists(target + ".prev") {
		t.Error(".prev should not be created when re-hash refuses staging")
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
// signed releases (including YY.MM.DD.N day-counter ordering) with an operator
// error reporting "not newer" and the rollback fix, while accepting a strictly
// newer day-counter release.
// PREVENTS: replay of a validly signed older release downgrading the router.
func TestDowngradeRefusedByCompareReleases(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	payload := []byte("signed release payload")

	refusedCases := []struct {
		name    string
		running string
		remote  string
	}{
		{"equal release", "26.05.17", "26.05.17"},
		{"older calendar release", "26.05.17", "26.04.01"},
		{"older day counter", "26.05.17.10", "26.05.17.2"},
		{"dev running build", "dev", "26.05.20"},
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

	// Positive polarity: numerical day counter 26.05.17.10 > 26.05.17.2 succeeds.
	t.Run("newer day counter accepted", func(t *testing.T) {
		target := newTestBinary(t)
		manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
			Version: "26.05.17.10",
			SHA256:  computeSHA256(payload),
			Size:    int64(len(payload)),
		}, false)
		ts := newSignedTestServer(t, manifest, payload)
		su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
			TrustedKeys: []string{pub.AuthorizedKey()},
		})
		su.running = "26.05.17.2"

		ver, err := su.manualDownload(context.Background())
		if err != nil {
			t.Fatalf("manualDownload refused newer day-counter release: %v", err)
		}
		if ver != "26.05.17.10" {
			t.Errorf("ver = %q, want 26.05.17.10", ver)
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
		Version: "26.05.20",
		SHA256:  computeSHA256(payload),
		Size:    int64(len(payload)),
	}
	releaseManifest := makeSignedManifest(t, releasePriv, stmt, false)
	operatorManifest := makeSignedManifest(t, operatorPriv, stmt, false)

	// With no trusted-key configured, compiled-in release key is accepted.
	tsRel := newSignedTestServer(t, releaseManifest, payload)
	suDefault := newTestUpdater(t, tsRel.URL, newTestBinary(t), SelfUpdateConfig{})
	if ver, err := suDefault.manualDownload(context.Background()); err != nil || ver != "26.05.20" {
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
	if ver, err := suOp.manualDownload(context.Background()); err != nil || ver != "26.05.20" {
		t.Fatalf("operator-signed manifest failed under configured trusted-key: ver=%q err=%v", ver, err)
	}
}

func TestSelfUpdateStaleCleanup(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ze-test")
	if err := os.WriteFile(target, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Create stale temp files
	stale1 := filepath.Join(dir, "ze-test.update.abc123")
	stale2 := filepath.Join(dir, "ze-test.update.def456")
	if err := os.WriteFile(stale1, []byte("stale1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale2, []byte("stale2"), 0o644); err != nil {
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
	su.targetPath = target
	su.cleanStaleTempFiles()

	if fileExists(stale1) {
		t.Error("stale1 not cleaned")
	}
	if fileExists(stale2) {
		t.Error("stale2 not cleaned")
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

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
	su.targetPath = target
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	su.recordEvent("26.01.01", "26.05.20", "success")
	su.recordEvent("26.05.20", "26.05.21", "failed-checksum")

	// New updater loads from the persisted zefs store.
	su2 := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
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

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, nil)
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
		Version: "26.05.20",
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

// VALIDATES: a redirect of the manifest and of the binary within the scheme
// and host of the configured url is still followed, and the update stages.
// PREVENTS: a redirect policy that refuses every redirect, which would break
// an update server that moves its files on the same host.
func TestRedirectWithinOriginFollowed(t *testing.T) {
	pub, priv := testSigningKeyPair(t)
	binary := []byte("new binary behind a same-origin redirect")
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.05.20",
		SHA256:  computeSHA256(binary),
		Size:    int64(len(binary)),
	}, false)
	// The configured url is under /old, so the binary path derived from it
	// is too, and the server moved both.
	oldBinaryPath := "/old/" + runtime.GOOS + "/" + runtime.GOARCH
	files := updateFiles(manifest, binary)
	origin, _ := newCountingServer(t, true, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old/version.json":
			http.Redirect(w, r, "/version.json", http.StatusFound)
		case oldBinaryPath:
			http.Redirect(w, r, "/files/ze", http.StatusFound)
		default:
			files(w, r)
		}
	})

	target := newTestBinary(t)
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
	staged, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(staged, binary) {
		t.Error("staged binary is not the one behind the same-origin redirect")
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

	su := newSelfUpdater(withUserinfo("https://"+wantHost+"/version.json"), 86400, SelfUpdateConfig{}, nil)
	su.nowFunc = func() time.Time { return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC) }

	logged := captureStderr(t, func() {
		su.recordEvent("26.01.01", "26.05.20", "success")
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
		su.recordEvent("26.05.20", "26.05.21", "success")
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
