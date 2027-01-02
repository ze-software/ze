package testfunctional

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

type fleetWebRecorder struct {
	commands []exaBGPCommand
	failures map[string]exaBGPExecution
}

func (r *fleetWebRecorder) Run(_ context.Context, command exaBGPCommand) exaBGPExecution {
	r.commands = append(r.commands, command)
	if result, ok := r.failures[command.Stage]; ok {
		return result
	}
	if command.Artifact != "" {
		if err := os.MkdirAll(filepath.Dir(command.Artifact), 0o750); err != nil {
			return exaBGPExecution{Error: err.Error(), Code: 1}
		}
		if err := os.WriteFile(command.Artifact, []byte("binary\n"), 0o750); err != nil { //nolint:gosec // test fixture executable
			return exaBGPExecution{Error: err.Error(), Code: 1}
		}
	}
	return exaBGPExecution{Stdout: command.Stage + " pass\n"}
}

func setFleetWebScope(t *testing.T, root string, pkgs, tags []string) {
	t.Helper()
	pkgPath := filepath.Join(t.TempDir(), "scope-packages.txt")
	if err := repochanged.WriteScopePackages(pkgPath, root, pkgs); err != nil {
		t.Fatal(err)
	}
	tagPath := filepath.Join(t.TempDir(), "scope-tags.txt")
	if err := os.WriteFile(tagPath, []byte(strings.Join(tags, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZE_VERIFY_SCOPE_PACKAGES", pkgPath)
	t.Setenv("ZE_VERIFY_SCOPE_TAGS", tagPath)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

func TestRunFleetWebBuildsSampleAndRealAndRunsBoth(t *testing.T) {
	root := exaBGPFixture(t)
	setFleetWebScope(t, root, []string{"./internal/component/web/fleetui"}, nil)
	recorder := &fleetWebRecorder{}

	report, code := runFleetWeb(t.Context(), root, recorder)
	if code != 0 || report.Code != 0 || report.Skipped {
		t.Fatalf("runFleetWeb code=%d report=%#v", code, report)
	}
	if len(recorder.commands) != 7 {
		t.Fatalf("ran %d commands, want 7 (3 builds + 4 runs)", len(recorder.commands))
	}

	buildSample := recorder.commands[1]
	buildReal := recorder.commands[2]
	if buildSample.Stage != "build-ze-sample" || !strings.Contains(strings.Join(buildSample.Arguments, " "), fleetUISampleTag) {
		t.Fatalf("build-ze-sample args missing sample tag: %#v", buildSample.Arguments)
	}
	if !strings.Contains(strings.Join(buildReal.Arguments, " "), fleetUITag) {
		t.Fatalf("build-ze-real args missing %s: %#v", fleetUITag, buildReal.Arguments)
	}
	if strings.Contains(strings.Join(buildReal.Arguments, " "), fleetUISampleTag) {
		t.Fatalf("build-ze-real args unexpectedly included %s: %#v", fleetUISampleTag, buildReal.Arguments)
	}

	sampleRun := recorder.commands[3]
	narrowRun := recorder.commands[4]
	realRun := recorder.commands[5]
	realGoRun := recorder.commands[6]
	if sampleRun.Stage != fleetWebStageSamp || !strings.Contains(strings.Join(sampleRun.Environment, "\n"), "ZE_BIN="+buildSample.Artifact) {
		t.Fatalf("sample-web did not target sample ze: stage=%s env=%v", sampleRun.Stage, sampleRun.Environment)
	}
	if narrowRun.Stage != fleetWebStageNK || !strings.Contains(strings.Join(narrowRun.Arguments, " "), fleetNarrowTest) {
		t.Fatalf("sample-narrow-keyboard missing %s: %#v", fleetNarrowTest, narrowRun.Arguments)
	}
	if realRun.Stage != fleetWebStageReal || !strings.Contains(strings.Join(realRun.Environment, "\n"), "ZE_BIN="+buildReal.Artifact) {
		t.Fatalf("real-web did not target real ze: stage=%s env=%v", realRun.Stage, realRun.Environment)
	}
	realGoArgs := strings.Join(realGoRun.Arguments, " ")
	if realGoRun.Stage != fleetWebStageRealGo || !strings.Contains(realGoArgs, "-race") || !strings.Contains(realGoArgs, fleetUITag) || !strings.Contains(realGoArgs, fleetHubGoPkg) || !strings.Contains(realGoArgs, "TestDevicesCard") {
		t.Fatalf("real-hub-go args unexpected: stage=%s args=%v", realGoRun.Stage, realGoRun.Arguments)
	}
	// PREVENTS: go refusing the stage before any test runs, because -race needs cgo.
	// A process reads the last value of a name, and the caller's own may come first.
	cgo := ""
	for _, variable := range realGoRun.Environment {
		if value, found := strings.CutPrefix(variable, "CGO_ENABLED="); found {
			cgo = value
		}
	}
	if cgo != "1" {
		t.Fatalf("real-hub-go runs -race with CGO_ENABLED=%q, want 1: env=%v", cgo, realGoRun.Environment)
	}
	if strings.Contains(realGoArgs, fleetUISampleTag) {
		t.Fatalf("real-hub-go args unexpectedly included %s: %v", fleetUISampleTag, realGoRun.Arguments)
	}
	for _, clean := range report.Cleanup {
		if !clean.Removed || clean.Error != "" {
			t.Fatalf("expected cleanup removed, got %#v", clean)
		}
		if _, err := os.Stat(clean.Path); !os.IsNotExist(err) {
			t.Fatalf("throwaway dir %s survived cleanup", clean.Path)
		}
	}
}

func TestRunFleetWebSkipsUnrelatedPackageScope(t *testing.T) {
	root := exaBGPFixture(t)
	setFleetWebScope(t, root, []string{"./internal/component/bgp"}, []string{"ze_bgp"})
	recorder := &fleetWebRecorder{}

	report, code := runFleetWeb(t.Context(), root, recorder)
	if code != 0 || !report.Skipped {
		t.Fatalf("expected clean skip on unrelated package, got code=%d skipped=%v report=%#v", code, report.Skipped, report)
	}
	if len(recorder.commands) != 0 {
		t.Fatalf("expected 0 commands on skipped scope, got %d", len(recorder.commands))
	}
	if !strings.Contains(report.Text(), "skipped") {
		t.Fatalf("skip text %q missing skipped", report.Text())
	}
}

func TestRunFleetWebFailureNamesCaseAndRerunCommand(t *testing.T) {
	root := exaBGPFixture(t)
	setFleetWebScope(t, root, []string{"./internal/component/web/fleetui"}, nil)
	recorder := &fleetWebRecorder{
		failures: map[string]exaBGPExecution{
			fleetWebStageSamp: {
				Stdout: "12.0s  1/14 FAIL 88 test/web/fleet-device-columns.wb\n",
				Code:   1,
			},
			fleetWebStageNK: {
				Stdout: "--- FAIL: TestFleetPagesNarrowAndKeyboard (1.2s)\n",
				Code:   1,
			},
			fleetWebStageReal: {
				Stdout: "9.1s 1/6 FAIL 91 test/web/fleet-sign-out.wb\n",
				Code:   1,
			},
		},
	}

	report, code := runFleetWeb(t.Context(), root, recorder)
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	text := report.Text()
	for _, want := range []string{
		"test/web/fleet-device-columns.wb",
		"env ZE_TAGS=ze_fleet_ui,ze_fleet_ui_sample ./le test web -v -p fleet-device-columns",
		fleetNarrowTest,
		"go test -tags 'integration ze_fleet_ui ze_fleet_ui_sample' ./internal/component/web/testing -run TestFleetPagesNarrowAndKeyboard",
		"test/web/fleet-sign-out.wb",
		"env ZE_TAGS=ze_fleet_ui ./le test web -v -p fleet-sign-out",
		"./le test functional fleet-web",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("failure report missing %q:\n%s", want, text)
		}
	}
}

func TestRunFleetWebRealBuildHubGoFailureNamesRerun(t *testing.T) {
	root := exaBGPFixture(t)
	setFleetWebScope(t, root, []string{"./cmd/ze/hub"}, nil)
	recorder := &fleetWebRecorder{
		failures: map[string]exaBGPExecution{
			fleetWebStageRealGo: {
				Stdout: "=== RUN   TestDevicesCardAgreesWithFleetHealth\n--- FAIL: TestDevicesCardAgreesWithFleetHealth (1.2s)\nFAIL\n",
				Code:   1,
			},
		},
	}

	report, code := runFleetWeb(t.Context(), root, recorder)
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	text := report.Text()
	for _, want := range []string{
		fleetWebStageRealGo,
		"TestDevicesCardAgreesWithFleetHealth",
		"-race",
		fleetUITag,
		fleetHubGoPkg,
		"./le test functional fleet-web",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("failure report missing %q:\n%s", want, text)
		}
	}
}

func TestExtractFailedWebCasesIgnoresPassAndSkipLines(t *testing.T) {
	output := strings.Join([]string{
		"-        18/23  SKIP  92  test/web/fleet-saved-filter.wb  -- does not satisfy option",
		"5.0s     8/23  PASS  82  test/web/fleet-device-console.wb",
		`VERIFY STEP: {"file":"test/web/fleet-device-console.wb","step":1,"line":8,"kind":"action","assert":"open","status":"pass"}`,
		"\x1b[31m8.0s     10/23  FAIL  84  test/web/fleet-estate-live.wb\x1b[0m",
		`VERIFY STEP: {"file":"test/web/fleet-dashboard-history.wb","step":15,"line":29,"kind":"action","assert":"click","status":"fail"}`,
		"120.0s   5/23  TIME  79  test/web/fleet-dashboard-history.wb",
	}, "\n")

	got := extractFailedWebCases(output)
	want := []string{
		"test/web/fleet-estate-live.wb",
		"test/web/fleet-dashboard-history.wb",
	}
	if len(got) != len(want) {
		t.Fatalf("extractFailedWebCases = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("extractFailedWebCases[%d] = %q, want %q (all=%#v)", i, got[i], want[i], got)
		}
	}
}
