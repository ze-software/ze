// Design: docs/functional-tests.md -- smoke selftest driving zetest-only fakecrash
// Related: build.go -- single race-enabled DUT build; runner.go -- live case execution
// Related: selftest_test.go -- TestSmokeSelftestEveryModeRed
package testsmoke

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/sessionpath"
)

const (
	fakecrashPluginName = "fakecrash"
	fakecrashEnvVar     = "ZE_TEST_FAKECRASH_MODE"
	fakecrashModeBValue = "BUG: fakecrash mode-b recovered callback panic"

	selftestHoldTime   = 4 * time.Second
	selftestCaseBudget = 30 * time.Second
	selftestStopBound  = 10 * time.Second
)

type selftestModeSpec struct {
	mode          string
	wantPass      bool
	wantClass     FailureClass
	wantAltClass  FailureClass
	wantSubstring string
}

var selftestMatrix = []selftestModeSpec{
	{
		mode:          "mode-a",
		wantClass:     FailureCrashSignature,
		wantSubstring: "panic:",
	},
	{
		mode:          "mode-b",
		wantClass:     FailureCrashRecord,
		wantSubstring: fakecrashModeBValue,
	},
	{
		mode:         "mode-c",
		wantClass:    FailureAbsentPlugin,
		wantAltClass: FailureStartupRefusal,
	},
	{
		mode:          "mode-d",
		wantClass:     FailureCrashSignature,
		wantSubstring: "DATA RACE",
	},
	{
		mode:      "refuse",
		wantClass: FailureStartupRefusal,
	},
	{
		mode:      "mid-hold-exit",
		wantClass: FailureMidHoldExit,
	},
	{
		mode:      "unclean-stop",
		wantClass: FailureUncleanStop,
	},
	{
		mode:     "clean",
		wantPass: true,
	},
}

// RunSelftest compiles one race-enabled `ze` binary with the `zetest` tag. It
// drives `internal/test/plugins/fakecrash/testdata/smoke.ci` through every
// fault mode and clean mode in both `internal` and `external` process modes.
func RunSelftest(ctx context.Context, root string) (SelftestReport, error) {
	return runSelftestWithBin(ctx, root, "")
}

func runSelftestWithBin(ctx context.Context, root, prebuiltZe string) (SelftestReport, error) {
	if strings.TrimSpace(root) == "" {
		return SelftestReport{}, opererr.New(
			"cannot run smoke selftest with an empty checkout root",
			"selftest locates internal/test/plugins/fakecrash/testdata/smoke.ci relative to the repository root",
			"run ./le test smoke selftest from inside the Ze repository checkout",
		)
	}

	scratchParent := sessionpath.EnsureScratchRoot(root)
	runDir, err := os.MkdirTemp(scratchParent, "smoke-selftest-*")
	if err != nil {
		return SelftestReport{}, opererr.Wrap(err,
			"cannot create smoke selftest scratch directory",
			"selftest requires an isolated scratch root for the race-enabled ze binary and per-case crash dirs",
			"check free space and permissions under tmp/session/ and retry ./le test smoke selftest",
		)
	}
	defer func() { _ = os.RemoveAll(runDir) }()

	zeBin := prebuiltZe
	if zeBin == "" {
		built, buildErr := BuildRaceDUT(ctx, root, filepath.Join(runDir, "dut"))
		if buildErr != nil {
			return SelftestReport{}, buildErr
		}
		zeBin = built
	}

	pkgDir := filepath.Join(root, "internal", "test", "plugins", fakecrashPluginName)
	fixturePath := filepath.Join(pkgDir, fixtureSubdir, fixtureFile)
	entry := PluginEntry{
		Name:        fakecrashPluginName,
		PackagePath: modulePath + "/internal/test/plugins/" + fakecrashPluginName,
		PackageDir:  pkgDir,
	}

	casesScratch := filepath.Join(runDir, "cases")
	if mkErr := os.MkdirAll(casesScratch, 0o750); mkErr != nil {
		return SelftestReport{}, mkErr
	}

	processModes := []string{ProcessModeInternal, ProcessModeExternal}
	report := SelftestReport{
		Passed: true,
		Cases:  make([]SelftestCaseResult, 0, len(selftestMatrix)*len(processModes)),
	}

	for _, modeSpec := range selftestMatrix {
		for _, procMode := range processModes {
			caseResult := RunCase(ctx, CaseSpec{
				Plugin:      entry,
				FixturePath: fixturePath,
				ProcessMode: procMode,
			}, CaseOptions{
				Root:       root,
				ZeBin:      zeBin,
				ScratchDir: casesScratch,
				HoldTime:   selftestHoldTime,
				CaseBudget: selftestCaseBudget,
				StopBound:  selftestStopBound,
				ExtraEnv:   []string{fakecrashEnvVar + "=" + modeSpec.mode},
			})

			evaluated := evaluateSelftestCase(modeSpec, procMode, caseResult)
			if !evaluated.Passed {
				report.Passed = false
			}
			report.Cases = append(report.Cases, evaluated)
		}
	}

	return report, nil
}

func evaluateSelftestCase(spec selftestModeSpec, procMode string, got CaseResult) SelftestCaseResult {
	res := SelftestCaseResult{
		Mode:            spec.mode,
		ProcessMode:     procMode,
		ExpectedFailure: spec.wantClass.String(),
		ActualFailure:   got.Verdict.Class.String(),
	}

	if spec.wantPass {
		if got.Status == CasePassed {
			res.Passed = true
			res.Detail = "clean case passed"
			return res
		}
		res.Passed = false
		res.Detail = "expected clean pass, got " + got.Status.String() + " (" + got.Verdict.Class.String() + "): " + got.Verdict.Detail
		return res
	}

	if got.Status != CaseFailed {
		res.Detail = "expected failure " + spec.wantClass.String() + ", got " + got.Status.String()
		return res
	}

	classOK := got.Verdict.Class == spec.wantClass
	if !classOK {
		if spec.wantAltClass != FailureNone {
			classOK = got.Verdict.Class == spec.wantAltClass
		}
	}
	if !classOK {
		var tb textbuf.Buffer
		tb.Str("expected failure class ").Str(spec.wantClass.String()).
			Str(", got ").Str(got.Verdict.Class.String()).
			Str(" (").Str(got.Verdict.Detail).Byte(')')
		res.Detail = tb.String()
		return res
	}

	if spec.wantSubstring != "" {
		matchedText := got.Verdict.Match + "\n" + got.Verdict.Detail
		if !strings.Contains(matchedText, spec.wantSubstring) {
			var tb textbuf.Buffer
			tb.Str("failure class ").Str(got.Verdict.Class.String()).
				Str(" matched but verdict did not quote ").Quoted(spec.wantSubstring).
				Str(": ").Str(got.Verdict.Detail)
			res.Detail = tb.String()
			return res
		}
	}

	res.Discriminated = true
	res.Passed = true
	res.Detail = got.Verdict.Class.String() + ": " + got.Verdict.Detail
	return res
}
