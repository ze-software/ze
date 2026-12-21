// Related: probes.go -- probeGolangCI, the golangci-lint release probe
//
// VALIDATES: `./le setup` counts a golangci-lint of another release than the
// pinned one as not installed, and install mode builds the pinned one from
// the vendor tree, as GitHub CI does.
// PREVENTS: the presence-only probe that left a v2.14.0 linter on a
// development server for seven weeks, printing "0 issues" on code CI's
// v2.15.0 lint stage refused.
package setup

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/go/lintversion"
)

// golangciRow answers the golangci-lint row of the required table.
func golangciRow(t *testing.T) Tool {
	t.Helper()
	for _, tool := range requiredTools() {
		if tool.Name == toolGolangCI {
			return tool
		}
	}
	t.Fatal("the required table holds no golangci-lint row")
	return Tool{}
}

// golangciVersionLine is the probe's question to the binary the fake PATH
// finds.
const golangciVersionLine = "/test/bin/golangci-lint " + lintversion.Subcommand + " " + lintversion.BuildFlag

// golangciInstallLine is the install the row runs: CI's, from vendor/.
const golangciInstallLine = "go install -mod=vendor " + lintversion.Package

// golangciShell is a Shell whose golangci-lint is installed (the release it
// prints) and whose vendored install replaces it with the pinned release. ran
// records every command line.
func golangciShell(installed *string, ran *[]string) *Shell {
	return &Shell{
		Look: func(name string) (string, bool) {
			return "/test/bin/" + name, name == toolGo || name == toolGolangCI
		},
		Exec: func(_ context.Context, cmd Cmd) Result {
			line := strings.Join(cmd.Argv, " ")
			*ran = append(*ran, line)
			switch line {
			case golangciVersionLine:
				return Result{Argv: cmd.Argv, Out: "go\tgo1.27.2\nmod\tgithub.com/ze-software/ze\t(devel)\t\ndep\t" +
					lintversion.Module + "\t" + *installed + "\t\n"}
			case golangciInstallLine:
				*installed = lintversion.Pinned
				return Result{Argv: cmd.Argv}
			}
			return Result{Argv: cmd.Argv, Code: 1, Err: "unexpected command: " + line}
		},
		Euid: func() int { return 1000 },
		Tty:  func() bool { return false },
	}
}

// TestAGolangCIOfAnotherReleaseIsNotPresent is the probe half: the pinned
// release is present, any other is not, and so is a binary that cannot say.
func TestAGolangCIOfAnotherReleaseIsNotPresent(t *testing.T) {
	tool := golangciRow(t)
	for _, tc := range []struct {
		release string
		present bool
	}{
		{lintversion.Pinned, true},
		{"v2.14.0", false},
		{"(devel)", false},
	} {
		installed := tc.release
		var ran []string
		setup := &Setup{Root: t.TempDir(), Shell: golangciShell(&installed, &ran)}
		if got := setup.Probe(tool); got != tc.present {
			t.Errorf("golangci-lint %s: present = %t, want %t", tc.release, got, tc.present)
		}
		if !slices.Contains(ran, golangciVersionLine) {
			t.Errorf("golangci-lint %s: the probe never asked the binary its release: %v", tc.release, ran)
		}
	}
}

// TestAGolangCIOfAnotherReleaseIsReinstalledFromVendor is the install half:
// install mode replaces a v2.14.0 linter with CI's vendored build and reports
// it installed.
func TestAGolangCIOfAnotherReleaseIsReinstalledFromVendor(t *testing.T) {
	installed := "v2.14.0"
	var ran []string
	setup := &Setup{Root: t.TempDir(), Shell: golangciShell(&installed, &ran)}
	report := &Report{}

	outcome := setup.visitTool(report, golangciRow(t), ManagerApt, setup.NewInstaller(ManagerApt, report))

	if outcome.State != StateInstalled {
		t.Fatalf("outcome = %+v, want installed\nran: %v", outcome, ran)
	}
	if !slices.Contains(ran, golangciInstallLine) {
		t.Fatalf("the reinstall was not CI's vendored build %q: %v", golangciInstallLine, ran)
	}
	if installed != lintversion.Pinned {
		t.Fatalf("the linter left is %s, want %s", installed, lintversion.Pinned)
	}
}
