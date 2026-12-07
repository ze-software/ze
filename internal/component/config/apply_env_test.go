package config

import (
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/version"
)

// resetEnvCache clears the env registry cache before a test run and re-clears
// after. Tests use t.Setenv for pre-existing OS env, but ApplyEnvConfig reads
// the cache -- ResetCache forces re-population from os.Environ().
func resetEnvCache(t *testing.T) {
	t.Helper()
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

// TestApplyEnvConfigDaemonPID verifies `environment { daemon { pid "/x"; } }`
// lands as env var `ze.pid.file`.
//
// VALIDATES: AC-10, AC-11 (pid-file.ci, pid-file-config.ci wiring).
// PREVENTS: PID file YANG leaf becoming a no-op if loader skips plumbing.
func TestApplyEnvConfigDaemonPID(t *testing.T) {
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"daemon": {"pid": "/tmp-safe/ze.pid"},
	})

	if got := env.Get("ze.pid.file"); got != "/tmp-safe/ze.pid" {
		t.Errorf("ze.pid.file = %q, want /tmp-safe/ze.pid", got)
	}
}

// TestApplyEnvConfigDaemonUser verifies `environment { daemon { user "u"; } }`
// lands as env var `ze.user` (same mechanism as privilege/drop.go consumes).
//
// VALIDATES: AC-12.
func TestApplyEnvConfigDaemonUser(t *testing.T) {
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"daemon": {"user": "zeuser"},
	})

	if got := env.Get("ze.user"); got != "zeuser" {
		t.Errorf("ze.user = %q, want zeuser", got)
	}
}

// TestApplyEnvConfigPprof verifies `environment { pprof ":6060"; }` (top-level
// leaf under environment) lands as env var `ze.pprof`.
//
// VALIDATES: AC-14.
func TestApplyEnvConfigPprof(t *testing.T) {
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"": {"pprof": ":6060"},
	})

	if got := env.Get("ze.pprof"); got != ":6060" {
		t.Errorf("ze.pprof = %q, want :6060", got)
	}
}

// TestApplyEnvConfigFlightRecorder verifies `ze.flight-recorder` registers a
// default of true and `environment { flight-recorder false|true; }` (top-level
// leaf under environment) plumbs into `ze.flight-recorder`.
//
// VALIDATES: environment/flight-recorder default true and false/true overrides.
func TestApplyEnvConfigFlightRecorder(t *testing.T) {
	resetEnvCache(t)

	foundDefault := false
	for _, entry := range env.Entries() {
		if entry.Key == "ze.flight-recorder" {
			if entry.Default != configTrue {
				t.Fatalf("ze.flight-recorder registered Default = %q, want %q", entry.Default, configTrue)
			}
			foundDefault = true
			break
		}
	}
	if !foundDefault {
		t.Fatal("ze.flight-recorder must be registered in env.Entries()")
	}
	if got := env.Get("ze.flight-recorder"); got != "" {
		t.Fatalf("ze.flight-recorder = %q when unset, want empty", got)
	}
	if !env.GetBool("ze.flight-recorder", true) {
		t.Fatal("ze.flight-recorder must default to true when unset")
	}

	ApplyEnvConfig(map[string]map[string]string{
		"": {"flight-recorder": "false"},
	})

	if got := env.Get("ze.flight-recorder"); got != configFalse {
		t.Errorf("ze.flight-recorder = %q, want %q", got, configFalse)
	}
	if env.GetBool("ze.flight-recorder", true) {
		t.Errorf("env.GetBool(ze.flight-recorder, true) = true after false config, want false")
	}

	resetEnvCache(t)
	t.Setenv("ze.flight-recorder", "")
	env.ResetCache()

	ApplyEnvConfig(map[string]map[string]string{
		"": {"flight-recorder": "true"},
	})

	if got := env.Get("ze.flight-recorder"); got != configTrue {
		t.Errorf("ze.flight-recorder = %q, want %q", got, configTrue)
	}
	if !env.GetBool("ze.flight-recorder", false) {
		t.Errorf("env.GetBool(ze.flight-recorder, false) = false after true config, want true")
	}
}

// TestApplyEnvConfigBGPOpenwait verifies `environment { bgp { openwait 60; } }`
// lands as env var `ze.bgp.openwait`.
//
// VALIDATES: AC-9.
func TestApplyEnvConfigBGPOpenwait(t *testing.T) {
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"bgp": {"openwait": "60"},
	})

	if got := env.Get("ze.bgp.openwait"); got != "60" {
		t.Errorf("ze.bgp.openwait = %q, want 60", got)
	}
}

// TestApplyEnvConfigBGPAnnounceDelay verifies `environment { bgp { announce-delay 5s; } }`
// lands as env var `ze.bgp.announce.delay`.
//
// VALIDATES: AC-13.
func TestApplyEnvConfigBGPAnnounceDelay(t *testing.T) {
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"bgp": {"announce-delay": "5s"},
	})

	if got := env.Get("ze.bgp.announce.delay"); got != "5s" {
		t.Errorf("ze.bgp.announce.delay = %q, want 5s", got)
	}
}

// TestApplyEnvConfigExabgpACK verifies `environment { exabgp { api { ack false; } } }`
// lands as OS env var `exabgp.api.ack` so the exabgp bridge subprocess can read it.
//
// VALIDATES: AC-19.
func TestApplyEnvConfigExabgpACK(t *testing.T) {
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"exabgp.api": {"ack": "false"},
	})

	if got := env.Get("exabgp.api.ack"); got != "false" {
		t.Errorf("exabgp.api.ack = %q, want false", got)
	}
}

// TestApplyEnvConfigCLIFormat verifies `environment { cli { format { default json; } } }`
// lands as env var `ze.cli.format`.
func TestApplyEnvConfigCLIFormat(t *testing.T) {
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"cli.format": {"default": "json"},
	})

	if got := env.Get("ze.cli.format"); got != "json" {
		t.Errorf("ze.cli.format = %q, want json", got)
	}
}

// TestTranscriptEnvPlumbing verifies `environment { cli { transcript enabled; } }`
// lands as env var `ze.cli.transcript`.
func TestTranscriptEnvPlumbing(t *testing.T) {
	env.MustRegister(env.EnvEntry{Key: "ze.cli.transcript", Type: "bool", Default: "false", Description: "test"})
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"cli": {"transcript": "enabled"},
	})

	if got := env.Get("ze.cli.transcript"); got != "enabled" {
		t.Errorf("ze.cli.transcript = %q, want enabled", got)
	}
}

// TestApplyEnvConfigOSWins verifies a pre-existing OS env var is NOT
// overwritten by a config-file value (same rule as slogutil.ApplyLogConfig).
//
// VALIDATES: config.md "OS env > config > default" priority.
func TestApplyEnvConfigOSWins(t *testing.T) {
	t.Setenv("ze.bgp.openwait", "180")
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"bgp": {"openwait": "60"},
	})

	if got := env.Get("ze.bgp.openwait"); got != "180" {
		t.Errorf("ze.bgp.openwait = %q, want 180 (OS env wins)", got)
	}
}

// TestEnvPlumbingTableSectionsExtracted verifies every envPlumbingTable
// section can be produced by ExtractEnvironment. Without this check a new
// plumbing entry using a section string like "foo.bar" that ExtractEnvironment
// does not emit (missing from extractSections, or deeper than one level of
// nesting) would silently never fire.
//
// VALIDATES: the soft coupling between ExtractEnvironment and envPlumbingTable.
func TestEnvPlumbingTableSectionsExtracted(t *testing.T) {
	listed := make(map[string]bool, len(extractSections))
	for _, s := range extractSections {
		listed[s] = true
	}
	for _, p := range envPlumbingTable {
		switch {
		case p.section == "":
			// Top-level leaves under environment/; ExtractEnvironment always emits.
		case listed[p.section]:
			// Direct section.
		default:
			// Must be "<listed>.<direct-child>" (one level of nesting).
			parent, _, ok := splitSectionDot(p.section)
			if !ok || !listed[parent] {
				t.Errorf("envPlumbingTable entry %+v uses section %q that ExtractEnvironment cannot produce "+
					"(parent must be \"\" or in extractSections, nesting max 1 level)",
					p, p.section)
			}
		}
	}
}

// TestApplyEnvConfigReactorTuning verifies that the promoted reactor tuning
// YANG leaves plumb through to their corresponding env var keys.
func TestApplyEnvConfigReactorTuning(t *testing.T) {
	tests := []struct {
		option string
		value  string
		envKey string
	}{
		{"forward-queue-size", "128", "ze.fwd.chan.size"},
		{"forward-batch-limit", "512", "ze.fwd.batch.limit"},
		{"forward-pool-max-bytes", "67108864", "ze.fwd.pool.maxbytes"},
		{"forward-pool-headroom", "1048576", "ze.fwd.pool.headroom"},
		{"forward-teardown-grace", "10s", "ze.fwd.teardown.grace"},
		{"read-buffer-size", "131072", "ze.buf.read.size"},
		{"write-buffer-size", "32768", "ze.buf.write.size"},
	}
	for _, tt := range tests {
		t.Run(tt.option, func(t *testing.T) {
			resetEnvCache(t)
			ApplyEnvConfig(map[string]map[string]string{
				"reactor": {tt.option: tt.value},
			})
			if got := env.Get(tt.envKey); got != tt.value {
				t.Errorf("%s = %q, want %q", tt.envKey, got, tt.value)
			}
		})
	}
}

// TestApplyEnvConfigReactorTuningOSWins verifies that OS env vars override
// YANG reactor tuning leaves (same rule as all other plumbed values).
func TestApplyEnvConfigReactorTuningOSWins(t *testing.T) {
	t.Setenv("ze.fwd.chan.size", "999")
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"reactor": {"forward-queue-size": "128"},
	})

	if got := env.Get("ze.fwd.chan.size"); got != "999" {
		t.Errorf("ze.fwd.chan.size = %q, want 999 (OS env wins)", got)
	}
}

// splitSectionDot splits "a.b" into ("a", "b", true). Returns (_, _, false)
// if the input has no dot.
func splitSectionDot(s string) (parent, child string, ok bool) {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

// TestApplyEnvConfigHideVersion verifies `environment { hide-version true; }`
// (a top-level leaf under environment) lands as env var `ze.hide-version`, and
// that the predicate both HTTP servers consult then answers true.
//
// VALIDATES: spec-mgmt-version-header-suppress, the config-tree to
// server-settings boundary: one leaf, one env key, one predicate.
// PREVENTS: the leaf becoming a no-op because the plumbing row names a key
// nothing reads, which no header test would catch.
func TestApplyEnvConfigHideVersion(t *testing.T) {
	// ApplyEnvConfig writes through to the OS environment, so the key is pinned
	// here and restored by t.Setenv: neither this test's result nor any later
	// test in this binary then depends on the order they run in.
	t.Setenv(version.EnvKeyHideVersion, "")
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"": {"hide-version": "true"},
	})

	if got := env.Get(version.EnvKeyHideVersion); got != "true" {
		t.Errorf("%s = %q, want true", version.EnvKeyHideVersion, got)
	}
	if !version.HTTPHeaderHidden() {
		t.Error("HTTPHeaderHidden() = false, want true after the leaf is plumbed")
	}
}

// TestApplyEnvConfigHideVersionAbsent verifies that a configuration which writes
// no hide-version leaf leaves the banner on, which is the documented default.
//
// VALIDATES: spec-mgmt-version-header-suppress AC-3 at the config boundary.
// PREVENTS: the opt-in hardening turning itself on for an operator who never
// asked for it.
func TestApplyEnvConfigHideVersionAbsent(t *testing.T) {
	t.Setenv(version.EnvKeyHideVersion, "")
	resetEnvCache(t)

	ApplyEnvConfig(map[string]map[string]string{
		"": {"pprof": ":6060"},
	})

	if version.HTTPHeaderHidden() {
		t.Error("HTTPHeaderHidden() = true, want false when no leaf is written")
	}
}
