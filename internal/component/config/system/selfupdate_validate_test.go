//go:build ze_distro

// Design: docs/architecture/appliance/self-update.md -- pre-upgrade config validation staging gate

package system

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/updatesig"
)

func makeFakeZeConfigValidatorScript(release string, exitCode int, output string) []byte {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("if [ \"$1\" = \"version\" ]; then\n")
	b.WriteString("  printf 'ze ")
	b.WriteString(release)
	b.WriteString(" (built test)\\n'\n")
	b.WriteString("  exit 0\n")
	b.WriteString("fi\n")
	b.WriteString("printf '%s\\n' '")
	b.WriteString(strings.ReplaceAll(output, "'", "'\\''"))
	b.WriteString("' >&2\n")
	b.WriteString("exit ")
	if exitCode == 0 {
		b.WriteString("0\n")
	} else {
		b.WriteString("1\n")
	}
	return []byte(b.String())
}

func makeRecordingValidatorScript(recordDir string) []byte {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("if [ \"$1\" = \"version\" ]; then\n")
	b.WriteString("  printf 'ze 26.21.31 (built test)\\n'\n")
	b.WriteString("  exit 0\n")
	b.WriteString("fi\n")
	b.WriteString("printf '%s\\n' \"$@\" >'")
	b.WriteString(filepath.Join(recordDir, "args"))
	b.WriteString("'\n")
	b.WriteString("pwd >'")
	b.WriteString(filepath.Join(recordDir, "pwd"))
	b.WriteString("'\n")
	b.WriteString("printf '%s' \"${ZE_VERSION-unset}\" >'")
	b.WriteString(filepath.Join(recordDir, "ze_version"))
	b.WriteString("'\n")
	b.WriteString("cat >'")
	b.WriteString(filepath.Join(recordDir, "stdin"))
	b.WriteString("'\n")
	b.WriteString("exit 0\n")
	return []byte(b.String())
}

func assertNoStagingDirs(t *testing.T, zeHome string) {
	t.Helper()
	entries, err := os.ReadDir(zeHome)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), stagingDirPrefix) {
			t.Errorf("staging directory %q was not removed", entry.Name())
		}
	}
}

func findUpdateConfigWarning() (report.Issue, bool) {
	warnings := report.Warnings()
	for i := range warnings {
		w := &warnings[i]
		if w.Source == selfUpdateSource && w.Code == codeUpdateConfigIncompatible && w.Subject == selfUpdateSubject {
			return *w, true
		}
	}
	return report.Issue{}, false
}

// VALIDATES: AC-2 -- stageVersionDirectory refuses a release whose config
// validate --local exits non-zero, returns errConfigIncompatible wrapped in
// *opererr.Error, raises doctor-update-config-incompatible, deletes stagingDir,
// and never creates the version directory.
// PREVENTS: publishing and restarting into a release that refuses the router's
// active configuration.
func TestStageVersionDirectoryBlocksIncompatibleConfig(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	prefix, target := newTestPrefix(t)
	zeHome := installlayout.ZeHome(prefix)
	configDir := t.TempDir()
	cfgPath := filepath.Join(configDir, "router.conf")
	if err := os.WriteFile(cfgPath, []byte("system {\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, BackendOptions{
		ConfigFilePath: cfgPath,
		ConfigDir:      configDir,
	})
	su.targetPath = target
	su.setPrefix(prefix)

	refusingZe := makeFakeZeConfigValidatorScript("26.21.31", 1, "line 31: unknown field in md5: ip")
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, refusingZe)
	tmpPath := filepath.Join(zeHome, archiveTempPrefix+"incompatible-test")
	if err := os.WriteFile(tmpPath, archiveBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := su.stageVersionDirectory(context.Background(), tmpPath, "26.21.31")
	if err == nil {
		t.Fatalf("stageVersionDirectory succeeded for refusing validator; want error for %s", updateResultConfigIncompatible)
	}
	if !errors.Is(err, errConfigIncompatible) {
		t.Errorf("error %v does not wrap errConfigIncompatible", err)
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("error type %T is not *opererr.Error", err)
	}
	if !strings.Contains(opErr.Why(), "running version unchanged") {
		t.Errorf("opererr Why = %q, want running version unchanged", opErr.Why())
	}
	if opErr.Fix() != fixUpdateConfigIncompatible {
		t.Errorf("opererr Fix = %q, want %q", opErr.Fix(), fixUpdateConfigIncompatible)
	}

	warning, found := findUpdateConfigWarning()
	if !found {
		t.Fatalf("expected %s warning on report bus, got %+v", codeUpdateConfigIncompatible, report.Warnings())
	}
	if !strings.Contains(warning.Message, "26.21.31") {
		t.Errorf("warning message %q missing target release 26.21.31", warning.Message)
	}
	if warning.Fix != fixUpdateConfigIncompatible {
		t.Errorf("warning fix = %q, want %q", warning.Fix, fixUpdateConfigIncompatible)
	}

	wantDir := installlayout.VersionDir(prefix, "26.21.31")
	if _, statErr := os.Lstat(wantDir); statErr == nil {
		t.Fatalf("target version directory %q was created despite incompatible config", wantDir)
	}
	assertNoStagingDirs(t, zeHome)
}

// VALIDATES: AC-1, AC-8 -- stageVersionDirectory clears a prior
// doctor-update-config-incompatible warning and publishes the release when
// validation exits 0.
// PREVENTS: stale incompatible-config warnings lingering after the operator
// fixes the configuration and retries the update.
func TestStageVersionDirectoryClearsWarningOnPass(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	report.RaiseWarningFix(
		selfUpdateSource,
		codeUpdateConfigIncompatible,
		selfUpdateSubject,
		"prior refusal",
		fixUpdateConfigIncompatible,
	)

	prefix, target := newTestPrefix(t)
	zeHome := installlayout.ZeHome(prefix)
	configDir := t.TempDir()
	cfgPath := filepath.Join(configDir, "router.conf")
	if err := os.WriteFile(cfgPath, []byte("system {\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, BackendOptions{
		ConfigFilePath: cfgPath,
		ConfigDir:      configDir,
	})
	su.targetPath = target
	su.setPrefix(prefix)

	passingZe := makeFakeZeConfigValidatorScript("26.21.31", 0, "")
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, passingZe)
	tmpPath := filepath.Join(zeHome, archiveTempPrefix+"pass-test")
	if err := os.WriteFile(tmpPath, archiveBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	destDir, err := su.stageVersionDirectory(context.Background(), tmpPath, "26.21.31")
	if err != nil {
		t.Fatalf("stageVersionDirectory returned unexpected error: %v", err)
	}
	wantDir := installlayout.VersionDir(prefix, "26.21.31")
	if destDir != wantDir {
		t.Errorf("destDir = %q, want %q", destDir, wantDir)
	}
	if _, found := findUpdateConfigWarning(); found {
		t.Fatalf("expected %s warning to be cleared on successful validation", codeUpdateConfigIncompatible)
	}
}

// VALIDATES: AC-3 -- defaultValidateStagedConfig reads stored config bytes
// read-only, pipes them via stdin to `config validate --local -`, sets cmd.Dir
// to configDir, and strips ZE_VERSION from the subprocess environment.
// PREVENTS: store lock contention or inherited ZE_VERSION altering staged
// validation.
func TestDefaultValidateStagedConfigStoredStdin(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Setenv("ZE_VERSION", "26.01.41")

	recordDir := t.TempDir()
	configDir := t.TempDir()
	wantBytes := []byte("system {\n  host { name \"edge-1\"; }\n}\n")
	binPath := filepath.Join(t.TempDir(), "ze")
	if err := os.WriteFile(binPath, makeRecordingValidatorScript(recordDir), 0o755); err != nil { //nolint:gosec // test executable
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, BackendOptions{
		ReadConfigBytes: func() ([]byte, error) { return wantBytes, nil },
		ConfigDir:       configDir,
	})
	if err := su.defaultValidateStagedConfig(context.Background(), binPath, "26.21.31"); err != nil {
		t.Fatalf("defaultValidateStagedConfig failed: %v", err)
	}

	gotArgs, err := os.ReadFile(filepath.Join(recordDir, "args")) //nolint:gosec // test scratch file
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(gotArgs)); got != "config\nvalidate\n--local\n-" {
		t.Errorf("args = %q, want config/validate/--local/-", got)
	}

	gotStdin, err := os.ReadFile(filepath.Join(recordDir, "stdin")) //nolint:gosec // test scratch file
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotStdin, wantBytes) {
		t.Errorf("stdin = %q, want %q", gotStdin, wantBytes)
	}

	gotPwd, err := os.ReadFile(filepath.Join(recordDir, "pwd")) //nolint:gosec // test scratch file
	if err != nil {
		t.Fatal(err)
	}
	resolvedConfigDir, _ := filepath.EvalSymlinks(configDir)
	resolvedPwd, _ := filepath.EvalSymlinks(strings.TrimSpace(string(gotPwd)))
	if resolvedPwd != resolvedConfigDir {
		t.Errorf("cmd.Dir = %q, want %q", resolvedPwd, resolvedConfigDir)
	}

	gotZeVer, err := os.ReadFile(filepath.Join(recordDir, "ze_version")) //nolint:gosec // test scratch file
	if err != nil {
		t.Fatal(err)
	}
	if string(gotZeVer) != "unset" {
		t.Errorf("ZE_VERSION inside staged validator = %q, want unset", gotZeVer)
	}
}

// VALIDATES: AC-4 -- defaultValidateStagedConfig forwards every --plugin flag
// before `config validate --local` and passes the explicit config file path.
// PREVENTS: staged validation missing external plugin schemas that the running
// daemon was launched with.
func TestDefaultValidateStagedConfigForwardsPlugins(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	recordDir := t.TempDir()
	configDir := t.TempDir()
	cfgPath := filepath.Join(configDir, "router.conf")
	binPath := filepath.Join(t.TempDir(), "ze")
	if err := os.WriteFile(binPath, makeRecordingValidatorScript(recordDir), 0o755); err != nil { //nolint:gosec // test executable
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, BackendOptions{
		ConfigFilePath: cfgPath,
		ConfigDir:      configDir,
		CLIPlugins:     []string{"/opt/ext-a", "/opt/ext-b"},
	})
	if err := su.defaultValidateStagedConfig(context.Background(), binPath, "26.21.31"); err != nil {
		t.Fatalf("defaultValidateStagedConfig failed: %v", err)
	}

	gotArgs, err := os.ReadFile(filepath.Join(recordDir, "args")) //nolint:gosec // test scratch file
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := strings.Join([]string{"--plugin", "/opt/ext-a", "--plugin", "/opt/ext-b", "config", "validate", "--local", cfgPath}, "\n")
	if got := strings.TrimSpace(string(gotArgs)); got != wantArgs {
		t.Errorf("args = %q, want %q", got, wantArgs)
	}
}

// VALIDATES: R-2 -- defaultValidateStagedConfig terminates a hung staged
// validator on context deadline expiry and aborts staging with
// errConfigIncompatible.
// PREVENTS: a misbehaving external plugin in declare mode stalling self-update
// indefinitely.
func TestDefaultValidateStagedConfigTimeout(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	prefix, target := newTestPrefix(t)
	zeHome := installlayout.ZeHome(prefix)
	configDir := t.TempDir()
	cfgPath := filepath.Join(configDir, "router.conf")
	if err := os.WriteFile(cfgPath, []byte("system {\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	hangingZe := []byte("#!/bin/sh\nif [ \"$1\" = \"version\" ]; then\n  printf 'ze 26.21.31 (built test)\\n'\n  exit 0\nfi\nexec sleep 30\n")
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, hangingZe)
	tmpPath := filepath.Join(zeHome, archiveTempPrefix+"timeout-test")
	if err := os.WriteFile(tmpPath, archiveBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	su := newSelfUpdater("http://localhost/version.json", 86400, SelfUpdateConfig{}, BackendOptions{
		ConfigFilePath: cfgPath,
		ConfigDir:      configDir,
	})
	su.targetPath = target
	su.setPrefix(prefix)

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()

	_, err := su.stageVersionDirectory(ctx, tmpPath, "26.21.31")
	if err == nil {
		t.Fatal("stageVersionDirectory succeeded despite validation timeout")
	}
	if !errors.Is(err, errConfigIncompatible) {
		t.Errorf("error %v does not wrap errConfigIncompatible", err)
	}
	if !strings.Contains(err.Error(), configValidateTimeoutMsg) {
		t.Errorf("error %q missing timeout summary %q", err.Error(), configValidateTimeoutMsg)
	}
	assertNoStagingDirs(t, zeHome)
}

// VALIDATES: AC-6 -- refusal diagnostics redact credential URLs, quoted
// secrets, keyword values, password hashes, and PEM keys, and bound summary
// length cleanly.
// PREVENTS: secret values leaking into doctor findings, update logs, or
// operator error messages.
func TestStagedConfigValidationRedactsSecrets(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		urlSecret    = "hunter2urlpass"
		quotedSecret = "superquotedsecret"
		tokenSecret  = "tokensecret99"
		hashSecret   = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"
		pemSecret    = "MIIEsecretkeybody"
	)

	raw := strings.Join([]string{
		"line 4: bad url https://alice:" + urlSecret + "@repo.example/feed.json,",
		"line 7: invalid password \"" + quotedSecret + "\"",
		"line 9: token=" + tokenSecret,
		"line 12: bad hash " + hashSecret,
		"-----BEGIN OPENSSH PRIVATE KEY-----\n" + pemSecret + "\n-----END OPENSSH PRIVATE KEY-----", // secret-scan: allow
		"line 15: can't parse block " + strings.Repeat("x", 900),
	}, "\n")

	summary := summarizeConfigRefusal(raw, nil, nil)
	for _, secret := range []string{urlSecret, "alice", quotedSecret, tokenSecret, hashSecret, pemSecret} {
		if strings.Contains(summary, secret) {
			t.Errorf("redacted summary leaked secret %q: %s", secret, summary)
		}
	}
	if !strings.Contains(summary, redact.Placeholder) {
		t.Errorf("redacted summary missing %s placeholder: %s", redact.Placeholder, summary)
	}
	if !strings.Contains(summary, "can't parse block") {
		t.Errorf("contraction broke refusal summary: %s", summary)
	}
	if len(summary) > configIncompatibleMaxSummaryLen {
		t.Errorf("summary length %d exceeds bound %d", len(summary), configIncompatibleMaxSummaryLen)
	}
}

// VALIDATES: R-4 -- attemptStage and manualApply record
// failed-config-incompatible in update history when stageVersionDirectory
// returns errConfigIncompatible.
// PREVENTS: config-validation refusals being misrecorded as generic
// failed-stage events.
func TestAttemptStageAndManualApplyRecordConfigIncompatible(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	pub, priv := testSigningKeyPair(t)
	prefix, target := newTestPrefix(t)
	zeHome := installlayout.ZeHome(prefix)
	configDir := t.TempDir()
	cfgPath := filepath.Join(configDir, "router.conf")
	if err := os.WriteFile(cfgPath, []byte("system {\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	refusingZe := makeFakeZeConfigValidatorScript("26.21.31", 1, "line 10: invalid syntax")
	archiveBytes := makeTestReleaseArchive(t, "26.21.31", nil, refusingZe)
	manifest := makeSignedManifest(t, priv, updatesig.BinaryStatement{
		Version: "26.21.31",
		SHA256:  computeSHA256(archiveBytes),
		Size:    int64(len(archiveBytes)),
	}, false)
	ts := newSignedTestServer(t, manifest, archiveBytes)

	su := newTestUpdater(t, ts.URL, target, SelfUpdateConfig{
		AutoApply:   true,
		TrustedKeys: []string{pub.AuthorizedKey()},
	})
	su.configAuthority = updateConfigAuthority{
		configFilePath: cfgPath,
		configDir:      configDir,
	}

	// Exercise attemptStage via su.check.
	su.check(context.Background())
	hist := su.History()
	if len(hist) != 1 || hist[0].Result != updateResultConfigIncompatible {
		t.Fatalf("attemptStage history = %+v, want single %s event", hist, updateResultConfigIncompatible)
	}

	// Exercise manualApply.
	_, err := su.manualApply(context.Background())
	if err == nil {
		t.Fatal("manualApply succeeded despite incompatible config")
	}
	if !errors.Is(err, errConfigIncompatible) {
		t.Errorf("manualApply error %v does not wrap errConfigIncompatible", err)
	}
	hist = su.History()
	if len(hist) != 2 || hist[1].Result != updateResultConfigIncompatible {
		t.Fatalf("manualApply history = %+v, want second %s event", hist, updateResultConfigIncompatible)
	}
	assertNoStagingDirs(t, zeHome)
}

// VALIDATES: AC-2 -- doctor-update-config-incompatible is registered in the
// diagnostic code registry.
// PREVENTS: show diagnostic doctor-update-config-incompatible failing to find
// metadata.
func TestDoctorUpdateConfigIncompatibleRegistered(t *testing.T) {
	meta := diagnostic.Lookup(codeUpdateConfigIncompatible)
	if meta == nil {
		t.Fatalf("diagnostic code %q is not registered", codeUpdateConfigIncompatible)
	}
	if meta.Title == "" || meta.Description == "" {
		t.Errorf("diagnostic code %q missing title or description: %+v", codeUpdateConfigIncompatible, meta)
	}
}
