// VALIDATES: AC-3..AC-9, AC-11, AC-18, AC-22, D-8, and hold-time boundaries.
// JudgeCase, JudgeRunningSet, ValidateHoldTime, RunCase skip gates, and
// InjectSeparateProcessConfig classify every failure class and boundary cleanly.
// PREVENTS: silent passes on recovered panics, stderr crash signatures, or
// absent plugins. Also prevents wrong process modes, missing or dead PIDs, and
// unclean stops. Also prevents out-of-range hold times, duplicate bus endpoint
// keys, and separate-process runs for RunsInProcessOnly plugins.
package testsmoke

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSmokeVerdictFailsOnCrashRecord(t *testing.T) {
	t.Run("recovered-panic-record", func(t *testing.T) {
		crashDir := t.TempDir()
		crashPath := filepath.Join(crashDir, "crash-20261207-120000.000000001-recovered.log")
		report := "=== Ze Crash Report ===\n\n=== Panic ===\nBUG: fakecrash mode-b recovered callback panic\n\n=== Recovered Panic ===\nOrigin: fakecrash callback\n"
		if err := os.WriteFile(crashPath, []byte(report), 0o600); err != nil {
			t.Fatalf("write crash file: %v", err)
		}

		verdict := JudgeCase(CaseEvidence{
			PluginName:      "fakecrash",
			ProcessMode:     ProcessModeInternal,
			CrashDir:        crashDir,
			StartedVerified: true,
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true, want false")
		}
		if verdict.Class != FailureCrashRecord {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureCrashRecord)
		}
		if !strings.Contains(verdict.Match, "BUG: fakecrash mode-b recovered callback panic") {
			t.Errorf("JudgeCase.Match = %q, want panic value", verdict.Match)
		}
		if verdict.EvidencePath != crashPath {
			t.Errorf("JudgeCase.EvidencePath = %q, want %q", verdict.EvidencePath, crashPath)
		}
	})

	t.Run("clean-armed-pending-file-passes", func(t *testing.T) {
		crashDir := t.TempDir()
		pendingDir := filepath.Join(crashDir, pendingDirName)
		if err := os.MkdirAll(pendingDir, 0o700); err != nil {
			t.Fatalf("mkdir pending: %v", err)
		}
		armed := "=== Ze Crash Report ===\nPID: 1234\n" + runtimeOutputMarker
		if err := os.WriteFile(filepath.Join(pendingDir, "run-1234.log"), []byte(armed), 0o600); err != nil {
			t.Fatalf("write armed pending file: %v", err)
		}

		verdict := JudgeCase(CaseEvidence{
			PluginName:      "fakecrash",
			ProcessMode:     ProcessModeInternal,
			CrashDir:        crashDir,
			StartedVerified: true,
		})
		if !verdict.Passed {
			t.Fatalf("clean armed .pending file caused false failure: %+v", verdict)
		}
	})

	t.Run("non-empty-pending-runtime-output-fails", func(t *testing.T) {
		crashDir := t.TempDir()
		pendingDir := filepath.Join(crashDir, pendingDirName)
		if err := os.MkdirAll(pendingDir, 0o700); err != nil {
			t.Fatalf("mkdir pending: %v", err)
		}
		pendingPath := filepath.Join(pendingDir, "run-1234.log")
		content := "=== Ze Crash Report ===\nPID: 1234\n" + runtimeOutputMarker + "fatal error: concurrent map writes\n"
		if err := os.WriteFile(pendingPath, []byte(content), 0o600); err != nil {
			t.Fatalf("write pending crash file: %v", err)
		}

		verdict := JudgeCase(CaseEvidence{
			PluginName:      "fakecrash",
			ProcessMode:     ProcessModeExternal,
			CrashDir:        crashDir,
			StartedVerified: true,
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true for .pending runtime crash, want false")
		}
		if verdict.Class != FailureCrashRecord {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureCrashRecord)
		}
		if verdict.EvidencePath != pendingPath {
			t.Errorf("JudgeCase.EvidencePath = %q, want %q", verdict.EvidencePath, pendingPath)
		}
	})
}

func TestSmokeVerdictFailsOnCrashSignature(t *testing.T) {
	cases := []struct {
		name      string
		stderr    string
		wantMatch string
	}{
		{
			name:      "goroutine-panic",
			stderr:    "info line\npanic: BUG: fakecrash mode-a unrecovered goroutine panic\ngoroutine 42 [running]:\n",
			wantMatch: "panic: BUG: fakecrash mode-a unrecovered goroutine panic",
		},
		{
			name:      "data-race",
			stderr:    "==================\nWARNING: DATA RACE\nWrite at 0x00c000123456 by goroutine 18:\n",
			wantMatch: "WARNING: DATA RACE",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verdict := JudgeCase(CaseEvidence{
				PluginName:      "fakecrash",
				ProcessMode:     ProcessModeExternal,
				CrashDir:        t.TempDir(),
				Stderr:          tc.stderr,
				StderrPath:      "/tmp/example/daemon.stderr.log",
				StartedVerified: true,
			})
			if verdict.Passed {
				t.Fatalf("JudgeCase.Passed = true, want false")
			}
			if verdict.Class != FailureCrashSignature {
				t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureCrashSignature)
			}
			if verdict.Match != tc.wantMatch {
				t.Errorf("JudgeCase.Match = %q, want %q", verdict.Match, tc.wantMatch)
			}
			if verdict.EvidencePath != "/tmp/example/daemon.stderr.log" {
				t.Errorf("JudgeCase.EvidencePath = %q, want stderr path", verdict.EvidencePath)
			}
		})
	}
}

func TestSmokeVerdictFailsOnUncleanStop(t *testing.T) {
	t.Run("nonzero-daemon-exit", func(t *testing.T) {
		verdict := JudgeCase(CaseEvidence{
			PluginName:      "fakecrash",
			ProcessMode:     ProcessModeInternal,
			CrashDir:        t.TempDir(),
			StartedVerified: true,
			DaemonExitCode:  2,
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true, want false")
		}
		if verdict.Class != FailureUncleanStop {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureUncleanStop)
		}
		if !strings.Contains(verdict.Detail, "2") {
			t.Errorf("JudgeCase.Detail = %q, want exit code 2", verdict.Detail)
		}
	})

	t.Run("stop-timeout", func(t *testing.T) {
		verdict := JudgeCase(CaseEvidence{
			PluginName:      "fakecrash",
			ProcessMode:     ProcessModeExternal,
			CrashDir:        t.TempDir(),
			StartedVerified: true,
			StopTimedOut:    true,
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true, want false")
		}
		if verdict.Class != FailureStopTimeout {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureStopTimeout)
		}
	})

	t.Run("internal-plugin-nonzero-stop-log", func(t *testing.T) {
		verdict := JudgeCase(CaseEvidence{
			PluginName:      "fakecrash",
			ProcessMode:     ProcessModeInternal,
			CrashDir:        t.TempDir(),
			StartedVerified: true,
			Stderr:          `level=WARN msg="internal plugin exited with a non-zero status; read its log lines above for the cause" plugin=fakecrash exit-code=1`,
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true, want false")
		}
		if verdict.Class != FailureUncleanStop {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureUncleanStop)
		}
	})

	t.Run("mid-hold-exit", func(t *testing.T) {
		verdict := JudgeCase(CaseEvidence{
			PluginName:          "fakecrash",
			ProcessMode:         ProcessModeExternal,
			CrashDir:            t.TempDir(),
			StartedVerified:     true,
			PostHoldCheckClass:  FailureAbsentPlugin,
			PostHoldCheckDetail: "plugin fakecrash is absent from show system subsystem list",
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true, want false")
		}
		if verdict.Class != FailureMidHoldExit {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureMidHoldExit)
		}
		if !strings.Contains(verdict.Detail, "fakecrash") {
			t.Errorf("JudgeCase.Detail = %q, want plugin name", verdict.Detail)
		}
	})
}

func TestSmokeVerdictFailsOnAbsentPlugin(t *testing.T) {
	t.Run("never-reached-running", func(t *testing.T) {
		verdict := JudgeCase(CaseEvidence{
			PluginName:         "fakecrash",
			ProcessMode:        ProcessModeInternal,
			CrashDir:           t.TempDir(),
			StartedVerified:    false,
			StartupCheckClass:  FailureAbsentPlugin,
			StartupCheckDetail: "plugin fakecrash is absent from show system subsystem list",
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true, want false")
		}
		if verdict.Class != FailureAbsentPlugin {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureAbsentPlugin)
		}
	})

	t.Run("startup-refusal-distinguished-from-absent", func(t *testing.T) {
		verdict := JudgeCase(CaseEvidence{
			PluginName:              "fakecrash",
			ProcessMode:             ProcessModeInternal,
			CrashDir:                t.TempDir(),
			DaemonExitedBeforeReady: true,
			Stderr:                  `level=ERROR msg="deliverConfigRPC failed" plugin=fakecrash error="fakecrash: simulated configuration refusal"`,
		})
		if verdict.Passed {
			t.Fatalf("JudgeCase.Passed = true, want false")
		}
		if verdict.Class != FailureStartupRefusal {
			t.Fatalf("JudgeCase.Class = %s, want %s", verdict.Class, FailureStartupRefusal)
		}
	})
}

func TestSmokeStartedCheckReadsRunningSet(t *testing.T) {
	alwaysLive := func(int) bool { return true }
	alwaysDead := func(int) bool { return false }

	cases := []struct {
		name         string
		rows         []SubsystemRow
		plugin       string
		expectedMode string
		liveCheck    func(int) bool
		wantClass    FailureClass
	}{
		{
			name: "matches-by-name-not-index-internal",
			rows: []SubsystemRow{
				{Name: "other", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal},
				{Name: "target", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal, PID: 0},
			},
			plugin:       "target",
			expectedMode: ProcessModeInternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureNone,
		},
		{
			name: "matches-by-name-external-live-pid",
			rows: []SubsystemRow{
				{Name: "other", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal},
				{Name: "target", Stage: "Running", Running: true, ProcessMode: ProcessModeExternal, PID: 4242},
			},
			plugin:       "target",
			expectedMode: ProcessModeExternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureNone,
		},
		{
			name: "missing-row",
			rows: []SubsystemRow{
				{Name: "other", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal},
			},
			plugin:       "target",
			expectedMode: ProcessModeInternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureAbsentPlugin,
		},
		{
			name: "wrong-stage",
			rows: []SubsystemRow{
				{Name: "target", Stage: "Config", Running: true, ProcessMode: ProcessModeInternal},
			},
			plugin:       "target",
			expectedMode: ProcessModeInternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureAbsentPlugin,
		},
		{
			name: "running-false",
			rows: []SubsystemRow{
				{Name: "target", Stage: "Running", Running: false, ProcessMode: ProcessModeInternal},
			},
			plugin:       "target",
			expectedMode: ProcessModeInternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureAbsentPlugin,
		},
		{
			name: "wrong-process-mode",
			rows: []SubsystemRow{
				{Name: "target", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal},
			},
			plugin:       "target",
			expectedMode: ProcessModeExternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureWrongProcessMode,
		},
		{
			name: "external-zero-pid",
			rows: []SubsystemRow{
				{Name: "target", Stage: "Running", Running: true, ProcessMode: ProcessModeExternal, PID: 0},
			},
			plugin:       "target",
			expectedMode: ProcessModeExternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureMissingPID,
		},
		{
			name: "external-dead-pid",
			rows: []SubsystemRow{
				{Name: "target", Stage: "Running", Running: true, ProcessMode: ProcessModeExternal, PID: 999999},
			},
			plugin:       "target",
			expectedMode: ProcessModeExternal,
			liveCheck:    alwaysDead,
			wantClass:    FailureMissingPID,
		},
		{
			name: "internal-leaked-pid",
			rows: []SubsystemRow{
				{Name: "target", Stage: "Running", Running: true, ProcessMode: ProcessModeInternal, PID: 1234},
			},
			plugin:       "target",
			expectedMode: ProcessModeInternal,
			liveCheck:    alwaysLive,
			wantClass:    FailureWrongProcessMode,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotClass, detail := JudgeRunningSet(tc.rows, tc.plugin, tc.expectedMode, tc.liveCheck)
			if gotClass != tc.wantClass {
				t.Fatalf("JudgeRunningSet() = (%s, %q), want %s", gotClass, detail, tc.wantClass)
			}
		})
	}
}

func TestSmokeHoldTimeValidation(t *testing.T) {
	budget := 60 * time.Second
	stop := 10 * time.Second

	cases := []struct {
		name    string
		hold    time.Duration
		budget  time.Duration
		stop    time.Duration
		wantErr bool
	}{
		{name: "zero-invalid", hold: 0, budget: budget, stop: stop, wantErr: true},
		{name: "negative-invalid", hold: -1 * time.Second, budget: budget, stop: stop, wantErr: true},
		{name: "sub-second-invalid", hold: 999 * time.Millisecond, budget: budget, stop: stop, wantErr: true},
		{name: "min-valid-1s", hold: 1 * time.Second, budget: budget, stop: stop, wantErr: false},
		{name: "max-valid-budget-minus-stop", hold: budget - stop, budget: budget, stop: stop, wantErr: false},
		{name: "above-max-invalid", hold: budget - stop + time.Second, budget: budget, stop: stop, wantErr: true},
		{name: "budget-not-above-stop-invalid", hold: 1 * time.Second, budget: stop, stop: stop, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateHoldTime(tc.hold, tc.budget, tc.stop)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ValidateHoldTime(%s, %s, %s) = nil, want error", tc.hold, tc.budget, tc.stop)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateHoldTime(%s, %s, %s) unexpected error: %v", tc.hold, tc.budget, tc.stop, err)
			}
		})
	}
}

func TestSmokeSkipsSeparateProcessForInProcessOnly(t *testing.T) {
	t.Run("runs-in-process-only-skipped-external", func(t *testing.T) {
		res := RunCase(context.Background(), CaseSpec{
			Plugin: PluginEntry{
				Name:              "bgp-epe",
				PackagePath:       "github.com/ze-software/ze/internal/component/bgp/plugins/epe",
				PackageDir:        t.TempDir(),
				RunsInProcessOnly: true,
			},
			ProcessMode: ProcessModeExternal,
		}, CaseOptions{})

		if res.Status != CaseSkipped {
			t.Fatalf("RunCase.Status = %s, want %s", res.Status, CaseSkipped)
		}
		if !strings.Contains(res.SkipReason, "RunsInProcessOnly") {
			t.Errorf("RunCase.SkipReason = %q, want RunsInProcessOnly", res.SkipReason)
		}
	})

	t.Run("needs-linux-skipped-on-non-linux", func(t *testing.T) {
		pkgDir := t.TempDir()
		fixtureDir := filepath.Join(pkgDir, fixtureSubdir)
		if err := os.MkdirAll(fixtureDir, 0o750); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		fixturePath := filepath.Join(fixtureDir, fixtureFile)
		fixture := "option=needs-linux\ncmd=background:seq=1:exec=ze start running.conf:ready=Ze running.\n"
		if err := os.WriteFile(fixturePath, []byte(fixture), 0o600); err != nil {
			t.Fatalf("write fixture: %v", err)
		}

		res := RunCase(context.Background(), CaseSpec{
			Plugin: PluginEntry{
				Name:       "example-linux",
				PackageDir: pkgDir,
			},
			FixturePath: fixturePath,
			ProcessMode: ProcessModeInternal,
		}, CaseOptions{HostOS: "darwin"})

		if res.Status != CaseSkipped {
			t.Fatalf("RunCase.Status = %s, want %s", res.Status, CaseSkipped)
		}
		if !strings.Contains(res.SkipReason, "needs-linux") {
			t.Errorf("RunCase.SkipReason = %q, want needs-linux", res.SkipReason)
		}
	})
}

func TestSmokeInjectSeparateProcessConfig(t *testing.T) {
	t.Run("appends-bus-block-when-absent", func(t *testing.T) {
		base := "system {\n\thostname test;\n}\n"
		got, err := InjectSeparateProcessConfig(base, "static")
		if err != nil {
			t.Fatalf("InjectSeparateProcessConfig error: %v", err)
		}
		for _, want := range []string{"bus {", "endpoint static {", "internal static;", "process separate;"} {
			if !strings.Contains(got, want) {
				t.Errorf("injected config missing %q:\n%s", want, got)
			}
		}
	})

	t.Run("updates-existing-endpoint-without-duplicate", func(t *testing.T) {
		base := "bus {\n\tendpoint fakecrash {\n\t\tinternal fakecrash;\n\t}\n}\n"
		got, err := InjectSeparateProcessConfig(base, "fakecrash")
		if err != nil {
			t.Fatalf("InjectSeparateProcessConfig error: %v", err)
		}
		if count := strings.Count(got, "endpoint fakecrash"); count != 1 {
			t.Errorf("endpoint fakecrash appeared %d times, want 1:\n%s", count, got)
		}
		if !strings.Contains(got, "process separate;") {
			t.Errorf("injected config missing process separate;:\n%s", got)
		}
	})

	t.Run("replaces-in-daemon-with-separate", func(t *testing.T) {
		base := "bus {\n\tendpoint my-alias {\n\t\tinternal ddos-flowspec;\n\t\tprocess in-daemon;\n\t}\n}\n"
		got, err := InjectSeparateProcessConfig(base, "ddos-flowspec")
		if err != nil {
			t.Fatalf("InjectSeparateProcessConfig error: %v", err)
		}
		if strings.Contains(got, "in-daemon") {
			t.Errorf("injected config still contains in-daemon:\n%s", got)
		}
		if !strings.Contains(got, "process separate;") {
			t.Errorf("injected config missing process separate;:\n%s", got)
		}
		if count := strings.Count(got, "endpoint "); count != 1 {
			t.Errorf("endpoint count = %d, want 1:\n%s", count, got)
		}
		epName, epErr := ExtractEndpointName(got, "ddos-flowspec")
		if epErr != nil {
			t.Fatalf("ExtractEndpointName error: %v", epErr)
		}
		if epName != "my-alias" {
			t.Errorf("ExtractEndpointName = %q, want my-alias", epName)
		}
	})

	t.Run("inserts-endpoint-into-existing-bus-block", func(t *testing.T) {
		base := "bus {\n\tendpoint other {\n\t\tinternal other;\n\t}\n}\n"
		got, err := InjectSeparateProcessConfig(base, "static")
		if err != nil {
			t.Fatalf("InjectSeparateProcessConfig error: %v", err)
		}
		if count := strings.Count(got, "bus {"); count != 1 {
			t.Errorf("bus block count = %d, want 1:\n%s", count, got)
		}
		if !strings.Contains(got, "endpoint static {") || !strings.Contains(got, "process separate;") {
			t.Errorf("injected config missing static separate endpoint:\n%s", got)
		}
	})

	t.Run("ignores-commented-bus-block", func(t *testing.T) {
		base := "# bus { endpoint static { internal static; } }\nsystem {\n\thostname test;\n}\n"
		got, err := InjectSeparateProcessConfig(base, "static")
		if err != nil {
			t.Fatalf("InjectSeparateProcessConfig error: %v", err)
		}
		if !strings.Contains(got, "\nbus {\n\tendpoint static {") {
			t.Errorf("expected real bus block appended past comment:\n%s", got)
		}
	})

	t.Run("idempotent-when-already-separate", func(t *testing.T) {
		base := "bus {\n\tendpoint fakecrash {\n\t\tinternal fakecrash;\n\t\tprocess separate;\n\t}\n}\n"
		got, err := InjectSeparateProcessConfig(base, "fakecrash")
		if err != nil {
			t.Fatalf("InjectSeparateProcessConfig error: %v", err)
		}
		if got != base {
			t.Errorf("idempotent injection modified config:\ngot:\n%s\nwant:\n%s", got, base)
		}
	})

	t.Run("rejects-unbalanced-braces", func(t *testing.T) {
		if _, err := InjectSeparateProcessConfig("bus {\n\tendpoint bad {\n", "bad"); err == nil {
			t.Fatalf("expected error on unbalanced braces, got nil")
		}
	})
}

func TestSmokePollRunningSetPreservesPriorDetailOnTimeout(t *testing.T) {
	t.Run("keeps-earlier-diagnostic-when-final-poll-times-out", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		daemonDone := make(chan struct{})

		attempts := 0
		ok, class, detail, exited := pollRunningSetWith(ctx, daemonDone, func(_ context.Context) (FailureClass, string) {
			attempts++
			if attempts == 1 {
				return FailureWrongProcessMode, `plugin alpha process-mode is "internal", want "external"`
			}
			cancel()
			return FailureAbsentPlugin, "query show system subsystem list failed: context deadline exceeded"
		})

		if ok {
			t.Fatalf("pollRunningSetWith ok = true, want false")
		}
		if exited {
			t.Fatalf("pollRunningSetWith exited = true, want false")
		}
		if class != FailureWrongProcessMode {
			t.Errorf("pollRunningSetWith class = %s, want %s", class, FailureWrongProcessMode)
		}
		wantDetail := `plugin alpha process-mode is "internal", want "external"`
		if detail != wantDetail {
			t.Errorf("pollRunningSetWith detail = %q, want %q", detail, wantDetail)
		}
	})

	t.Run("records-timeout-detail-when-no-prior-attempt-exists", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		daemonDone := make(chan struct{})

		ok, class, detail, exited := pollRunningSetWith(ctx, daemonDone, func(_ context.Context) (FailureClass, string) {
			cancel()
			return FailureAbsentPlugin, "query show system subsystem list failed: context deadline exceeded"
		})

		if ok {
			t.Fatalf("pollRunningSetWith ok = true, want false")
		}
		if exited {
			t.Fatalf("pollRunningSetWith exited = true, want false")
		}
		if class != FailureAbsentPlugin {
			t.Errorf("pollRunningSetWith class = %s, want %s", class, FailureAbsentPlugin)
		}
		if !strings.Contains(detail, "context deadline exceeded") {
			t.Errorf("pollRunningSetWith detail = %q, want context deadline exceeded", detail)
		}
	})
}
