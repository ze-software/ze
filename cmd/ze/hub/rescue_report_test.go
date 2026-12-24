// Design: docs/architecture/hub-architecture.md -- starting from an earlier accepted configuration.
// Related: rescue_report.go -- buildRescueReport, emitRescueReport, checkConfigRescue, rescueLoginWarning.

package hub

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestRescueReportHidesTheValue verifies that every operator surface for an
// active earlier configuration names the refused setting, line, running version
// timestamp, no-change notice, and fix command, uses "earlier configuration",
// never uses the word "rescue" outside doctor-config-rescue, and never leaks a
// secret refused value.
//
// VALIDATES: AC-6
// PREVENTS: secret leakage or missing recovery metadata on any rescue notice surface.
func TestRescueReportHidesTheValue(t *testing.T) {
	orig := ActiveRescue()
	t.Cleanup(func() { SetActiveRescue(orig) })

	const secret = "s3cr3t-bgp-md5-password" // secret-scan: allow
	stamp := time.Date(2026, 12, 20, 18, 4, 11, 0, time.UTC)
	mark := BuildRescueMark(RescueRequest{
		ConfigPath: "/etc/ze/router.conf",
		Reason:     RescueReasonLoadConfig,
		Cause: &yang.ValidationError{
			Path:       "bgp/peer/md5/password",
			Message:    "bad value " + secret,
			Got:        secret,
			LineNumber: 14,
		},
	})
	state := (&RescueState{
		Mark:         mark,
		RunningData:  []byte("system { host good; }\n"),
		RunningStamp: stamp,
	}).WithReportDetails(storage.ConfigSourceFile, nil, 0)
	SetActiveRescue(state)

	var logBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	var termBuf bytes.Buffer
	report := buildRescueReport(state)
	emitRescueReport(report, state, log, &termBuf)

	diags := checkConfigRescue(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("doctor findings: got %d, want 1", len(diags))
	}
	loginWarn, ok := rescueLoginWarning()
	if !ok {
		t.Fatal("rescueLoginWarning returned ok=false while activeRescue is set")
	}

	surfaces := []struct {
		name string
		text string
	}{
		{"terminal", termBuf.String()},
		{"log", logBuf.String()},
		{"doctor", diags[0].Code + "\n" + diags[0].Message + "\n" + diags[0].Fix},
		{"login", loginWarn.Message + "\n" + loginWarn.Command},
	}
	wantAll := []string{
		"earlier configuration",
		"/etc/ze/router.conf",
		"line 14",
		"bgp/peer/md5/password",
		"2026-12-20 18:04:11",
		"No change made",
		"is in force",
		"ze signal reload",
	}
	for _, s := range surfaces {
		if strings.Contains(s.text, secret) {
			t.Errorf("%s leaked secret value: %s", s.name, s.text)
		}
		withoutCode := strings.ReplaceAll(s.text, codeDoctorConfigRescue, "")
		if strings.Contains(strings.ToLower(withoutCode), "rescue") {
			t.Errorf("%s contains forbidden word 'rescue': %s", s.name, s.text)
		}
		for _, want := range wantAll {
			if !strings.Contains(s.text, want) {
				t.Errorf("%s missing %q: %s", s.name, want, s.text)
			}
		}
	}
	if !strings.Contains(termBuf.String(), "ze config validate /etc/ze/router.conf") {
		t.Errorf("terminal missing validate hint: %s", termBuf.String())
	}
	if !strings.Contains(logBuf.String(), "code="+codeDoctorConfigRescue) {
		t.Errorf("log missing doctor code: %s", logBuf.String())
	}
	if diags[0].Code != codeDoctorConfigRescue {
		t.Errorf("doctor code: got %q, want %q", diags[0].Code, codeDoctorConfigRescue)
	}
	if diags[0].Severity != diagnostic.SeverityError {
		t.Errorf("doctor severity: got %v, want SeverityError", diags[0].Severity)
	}

	// Clearing activeRescue clears doctor finding and login warning together.
	SetActiveRescue(nil)
	if got := checkConfigRescue(diagnostic.DoctorCheckContext{}); len(got) != 0 {
		t.Errorf("doctor findings after clear: got %d, want 0", len(got))
	}
	if _, ok := rescueLoginWarning(); ok {
		t.Error("rescueLoginWarning returned ok=true after activeRescue cleared")
	}
}

// TestRescueKeepsOnlyAWholeVersion verifies that stored-configuration notices
// print the rollback command when the earlier version runs whole, and replace
// it with the left-out block or feature explanation and the two ways out when
// a service block or data-plane feature is excluded.
//
// VALIDATES: AC-6, AC-7 (c)
// PREVENTS: recommending an online rollback that a strict reload refuses.
func TestRescueKeepsOnlyAWholeVersion(t *testing.T) {
	stamp := time.Date(2026, 12, 20, 18, 4, 11, 0, time.UTC)
	mark := RescueMark{
		ConfigPath:  "/var/lib/ze/ze.conf",
		Reason:      RescueReasonLoadConfig,
		SettingPath: "order",
		Line:        14,
	}

	t.Run("whole version", func(t *testing.T) {
		state := (&RescueState{
			Mark:         mark,
			RunningData:  []byte("system { host good; }\n"),
			RunningStamp: stamp,
		}).WithReportDetails(storage.ConfigSourceStored, nil, 2)
		report := buildRescueReport(state)
		for _, want := range []string{
			"the stored configuration ze.conf",
			"ze config cat file/active/ze.conf",
			"To keep what runs: ze config rollback 2 ze.conf",
			"ze config import --name ze.conf <file>",
		} {
			if !strings.Contains(report.TerminalNotice, want) {
				t.Errorf("whole notice missing %q:\n%s", want, report.TerminalNotice)
			}
		}
		if strings.Contains(report.TerminalNotice, "stop Ze") {
			t.Errorf("whole notice should not instruct stopping Ze:\n%s", report.TerminalNotice)
		}
	})

	t.Run("excluded service block", func(t *testing.T) {
		leftOut := []RescueLeftOut{{Service: "looking glass", Display: "environment looking-glass"}}
		state := (&RescueState{
			Mark:         mark,
			RunningData:  []byte("system { host good; }\n"),
			RunningStamp: stamp,
		}).WithReportDetails(storage.ConfigSourceStored, leftOut, 2)
		report := buildRescueReport(state)
		if strings.Contains(report.TerminalNotice, "To keep what runs:") {
			t.Errorf("excluded notice must replace keep-what-runs line:\n%s", report.TerminalNotice)
		}
		for _, want := range []string{
			"looking glass (environment looking-glass)",
			"so a rollback to it is refused",
			"correct that block and import the version",
			"stop Ze and run: ze config rollback 2 ze.conf",
		} {
			if !strings.Contains(report.TerminalNotice, want) {
				t.Errorf("excluded notice missing %q:\n%s", want, report.TerminalNotice)
			}
		}
		if !strings.Contains(report.DoctorMessage, "looking glass (environment looking-glass)") {
			t.Errorf("doctor message missing left-out block: %s", report.DoctorMessage)
		}
	})

	t.Run("excluded data-plane feature", func(t *testing.T) {
		leftOut := collectRescueLeftOut(nil, []zeconfig.ExcludedDataPlane{{Problem: "nftables flowtable offload"}})
		state := (&RescueState{
			Mark:         mark,
			RunningData:  []byte("system { host good; }\n"),
			RunningStamp: stamp,
		}).WithReportDetails(storage.ConfigSourceStored, leftOut, 3)
		report := buildRescueReport(state)
		if strings.Contains(report.TerminalNotice, "To keep what runs:") {
			t.Errorf("data-plane notice must replace keep-what-runs line:\n%s", report.TerminalNotice)
		}
		for _, want := range []string{
			"nftables flowtable offload",
			"so a rollback to it is refused",
			"stop Ze and run: ze config rollback 3 ze.conf",
		} {
			if !strings.Contains(report.TerminalNotice, want) {
				t.Errorf("data-plane notice missing %q:\n%s", want, report.TerminalNotice)
			}
		}
	})
}
