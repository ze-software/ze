package config

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/version"
)

func TestScanStampRelease(t *testing.T) {
	raw := []byte("# ze-schema: 26.22.21\nset bgp router-id 1.2.3.4\n")
	if got := ScanStampRelease(raw); got != "26.22.21" {
		t.Errorf("ScanStampRelease = %q, want %q", got, "26.22.21")
	}
}

func TestScanStampReleaseMissing(t *testing.T) {
	raw := []byte("set bgp router-id 1.2.3.4\n")
	if got := ScanStampRelease(raw); got != "" {
		t.Errorf("ScanStampRelease = %q, want empty", got)
	}
}

func TestScanStampReleaseEmpty(t *testing.T) {
	if got := ScanStampRelease(nil); got != "" {
		t.Errorf("ScanStampRelease(nil) = %q, want empty", got)
	}
	if got := ScanStampRelease([]byte{}); got != "" {
		t.Errorf("ScanStampRelease([]) = %q, want empty", got)
	}
}

func TestScanStampReleaseInvalid(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"wrong prefix", "# ze-stamp: 26.22.21\nset bgp\n"},
		{"comment only", "# this is a comment\nset bgp\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ScanStampRelease([]byte(tc.input)); got != "" {
				t.Errorf("ScanStampRelease = %q, want empty", got)
			}
		})
	}
}

func TestFormatSchemaStamp(t *testing.T) {
	got := FormatSchemaStamp()
	want := "# ze-schema: " + version.Release() + "\n"
	if got != want {
		t.Errorf("FormatSchemaStamp() = %q, want %q", got, want)
	}
}

func TestScanStampReleaseOldIntegerFormat(t *testing.T) {
	raw := []byte("# ze-schema: 1\nset bgp\n")
	got := ScanStampRelease(raw)
	if got != "1" {
		t.Errorf("ScanStampRelease on old format = %q, want %q", got, "1")
	}
}

func TestScanStampReleaseNoNewline(t *testing.T) {
	raw := []byte("# ze-schema: 26.27.31")
	if got := ScanStampRelease(raw); got != "26.27.31" {
		t.Errorf("ScanStampRelease = %q, want %q", got, "26.27.31")
	}
}

func TestRecoverConfigFindsCompatibleRollback(t *testing.T) {
	version.Stamp("26.22.21", "2026-05-26")
	defer version.Stamp("dev", "unknown")

	for _, reject := range []bool{false, true} {
		name := "publish"
		if reject {
			name = "publication failure"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config.conf")
			store, err := storage.Create(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close() //nolint:errcheck // test cleanup
			futureConfig := "# ze-schema: 99.01.41\nset unknown-future-leaf value\n"
			if err := store.WriteFile(configPath, []byte(futureConfig), 0o600); err != nil {
				t.Fatal(err)
			}
			compatibleConfig := "# ze-schema: 26.22.21\nset bgp router-id 1.2.3.4\nset bgp session asn local 65000\n"
			if err := store.WriteVersion(configPath, []byte(compatibleConfig), time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)); err != nil {
				t.Fatal(err)
			}
			result, recoverErr := RecoverConfig(store, configPath, []byte(futureConfig), nil, nil, func(content []byte) error {
				if reject {
					return errors.New("publication refused")
				}
				return store.WriteFile(configPath, content, 0o600)
			})
			if reject {
				if recoverErr == nil || result != nil {
					t.Fatal("failed publication reported successful recovery")
				}
			} else if recoverErr != nil || result == nil {
				t.Fatalf("compatible rollback was not recovered: %v", recoverErr)
			}
			written, readErr := store.ReadFile(configPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			wantRelease := "26.22.21"
			if reject {
				wantRelease = "99.01.41"
			}
			if got := ScanStampRelease(written); got != wantRelease {
				t.Fatalf("published release=%q want %q", got, wantRelease)
			}
			versions, listErr := store.ListVersions(configPath)
			if listErr != nil {
				t.Fatal(listErr)
			}
			foundBackup := false
			for _, entry := range versions {
				backup, readErr := store.ReadVersion(configPath, entry.Stamp)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if string(backup) == futureConfig {
					foundBackup = true
				}
			}
			if !foundBackup {
				t.Fatal("unsupported config was not preserved in history")
			}
		})
	}
}

// TestRecoverConfigAnswersTheRollbacksOwnStamp checks the downgrade path a
// schema evolution depends on.
//
// VALIDATES: a binary older than its config file recovers a rollback stamped by
// an earlier release than its own. RecoverConfig publishes that rollback
// re-stamped with this binary's release, and LoadConfigResult.StampRelease
// still holds the rollback's own stamp: the release the hub passes to
// applyEvolutions after a recovery (cmd/ze/hub/main.go, Phase 1b).
// PREVENTS: a recovered rollback skipping every evolution it is owed, because
// the only stamp left to read says this binary's release. The rollback is
// stamped earlier than the binary, unlike in
// TestRecoverConfigFindsCompatibleRollback, so the two stamps differ and a
// StampRelease scanned from the published bytes turns this red.
func TestRecoverConfigAnswersTheRollbacksOwnStamp(t *testing.T) {
	const binaryRelease = "26.22.21"
	const rollbackRelease = "26.18.51"
	version.Stamp(binaryRelease, "2026-05-26")
	defer version.Stamp("dev", "unknown")

	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.conf")
	store, err := storage.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	future := []byte("# ze-schema: 99.01.41\nset unknown-future-leaf value\n")
	if err := store.WriteFile(configPath, future, 0o600); err != nil {
		t.Fatal(err)
	}
	rollback := []byte("# ze-schema: " + rollbackRelease + "\nset bgp router-id 1.2.3.4\nset bgp session asn local 65000\n")
	if err := store.WriteVersion(configPath, rollback, time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)); err != nil {
		t.Fatal(err)
	}

	var published []byte
	result, recoverErr := RecoverConfig(store, configPath, future, nil, nil, func(content []byte) error {
		published = content
		return nil
	})
	if recoverErr != nil || result == nil {
		t.Fatalf("the %s rollback was not recovered: %v", rollbackRelease, recoverErr)
	}
	if got := ScanStampRelease(published); got != binaryRelease {
		t.Fatalf("published stamp %q, want this binary's %q", got, binaryRelease)
	}
	if result.StampRelease != rollbackRelease {
		t.Fatalf("recovered StampRelease %q, want the rollback's own %q", result.StampRelease, rollbackRelease)
	}
}

// TestLoadConfigAnswersTheStampItParsed checks where StampRelease is set.
//
// VALIDATES: LoadConfig and ReadConfig answer, in StampRelease, the release of
// the `# ze-schema:` stamp on the content they parsed, and "" for content that
// carries no stamp.
// PREVENTS: a loader that drops the stamp, so every stamped file looks
// unstamped to schema evolution and an evolution limited to stamped files
// never runs; or one that invents a stamp for a hand-written file.
func TestLoadConfigAnswersTheStampItParsed(t *testing.T) {
	const body = "set bgp router-id 1.2.3.4\nset bgp session asn local 65000\n"
	loaders := []struct {
		name string
		load func(input, configPath string, cliPlugins []string) (*LoadConfigResult, error)
	}{
		{"LoadConfig", LoadConfig},
		{"ReadConfig", ReadConfig},
	}
	inputs := []struct {
		name  string
		input string
		want  string
	}{
		{"stamped", "# ze-schema: 26.18.51\n" + body, "26.18.51"},
		{"unstamped", body, ""},
	}
	for _, loader := range loaders {
		for _, in := range inputs {
			t.Run(loader.name+"/"+in.name, func(t *testing.T) {
				result, err := loader.load(in.input, "test.conf", nil)
				if err != nil {
					t.Fatalf("%s: %v", loader.name, err)
				}
				if result.StampRelease != in.want {
					t.Fatalf("StampRelease %q, want %q", result.StampRelease, in.want)
				}
			})
		}
	}
}

func TestRecoverConfigSkipsWhenStampCompatible(t *testing.T) {
	version.Stamp("26.22.21", "2026-05-26")
	defer version.Stamp("dev", "unknown")

	currentData := []byte("# ze-schema: 26.22.21\nset bgp router-id 1.2.3.4\n")
	result, err := RecoverConfig(nil, "/nonexistent", currentData, nil, nil, nil)
	if err != nil || result != nil {
		t.Errorf("RecoverConfig should skip when stamp <= binary release: %v", err)
	}
}

func TestRecoverConfigNoStamp(t *testing.T) {
	version.Stamp("26.22.21", "2026-05-26")
	defer version.Stamp("dev", "unknown")

	currentData := []byte("set bgp router-id 1.2.3.4\n")
	result, err := RecoverConfig(nil, "/nonexistent", currentData, nil, nil, nil)
	if err != nil || result != nil {
		t.Errorf("RecoverConfig should skip when there is no stamp: %v", err)
	}
}

// TestRecoverConfigWithDevDatedAndCounterStamps verifies RecoverConfig handles
// non-release dev-YY.WW.DR stamps and YY.WW.DR same-day release stamps.
//
// VALIDATES: spec-release-build AC-5, AC-6, and AC-7 (Q-9) in config recovery.
// PREVENTS: a dev-YY.WW.DR config stamp triggering false recovery on a release
// binary or a same-day release config failing to compare in order.
func TestRecoverConfigWithDevDatedAndCounterStamps(t *testing.T) {
	t.Cleanup(func() { version.Stamp("dev", "unknown") })

	// Release binary accepts a config stamped by a non-release dev-YY.WW.DR build
	// without entering recovery (dev sorts oldest).
	version.Stamp("26.40.21", "2026-09-29")
	devStamped := []byte("# ze-schema: dev-26.49.41\nset bgp router-id 1.2.3.4\n")
	if res, err := RecoverConfig(nil, "/nonexistent", devStamped, nil, nil, nil); err != nil || res != nil {
		t.Error("RecoverConfig should not trigger for a dev-YY.WW.DR stamped config on a release binary")
	}

	// Release 9 binary 26.40.19 accepts release 2 config 26.40.12 of the same day without recovery.
	version.Stamp("26.40.19", "2026-09-28")
	olderCounter := []byte("# ze-schema: 26.40.12\nset bgp router-id 1.2.3.4\n")
	if res, err := RecoverConfig(nil, "/nonexistent", olderCounter, nil, nil, nil); err != nil || res != nil {
		t.Error("RecoverConfig should not trigger when stamp 26.40.12 < binary 26.40.19")
	}

	// Dev-dated binary recovers an unstamped rollback when active config is a
	// future release.
	version.Stamp("dev-26.49.41", "2026-12-03")
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.conf")
	store, err := storage.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	futureConfig := []byte("# ze-schema: 99.53.41\nset unknown-future-leaf value\n")
	if err := store.WriteFile(configPath, futureConfig, 0o600); err != nil {
		t.Fatal(err)
	}
	devRollback := []byte("# ze-schema: dev-26.49.41\nset bgp router-id 1.2.3.4\nset bgp session asn local 65000\n")
	if err := store.WriteVersion(configPath, devRollback, time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	var published []byte
	res, recoverErr := RecoverConfig(store, configPath, futureConfig, nil, nil, func(content []byte) error {
		published = content
		return nil
	})
	if recoverErr != nil || res == nil {
		t.Fatalf("dev-26.49.41 binary did not recover compatible dev-26.49.41 rollback: %v", recoverErr)
	}
	if got := ScanStampRelease(published); got != "dev-26.49.41" {
		t.Errorf("published stamp = %q, want dev-26.49.41", got)
	}
}
