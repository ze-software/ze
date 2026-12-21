package lintversion

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// buildInfo is what `golangci-lint version --debug` prints first: the
// binary's debug.BuildInfo, one tab-separated line per module, then the
// version line.
func buildInfo(lines ...string) string {
	return "go\tgo1.27.2\npath\t" + Package + "\n" + strings.Join(lines, "\n") +
		"\nbuild\tCGO_ENABLED=0\ngolangci-lint has version (devel) built with go1.27.2 from (unknown, modified: ?, mod sum: \"\") on (unknown)\n"
}

// VALIDATES: Installed reads the linter's release from the build information
// of both builds le meets: a build from Ze's vendor tree, where the linter is
// a `dep` of the Ze module, and an `@version` install, where it is the `mod`.
// A replacement's own version wins over the one it replaces.
// PREVENTS: reading Ze's own version (what `version --short` prints for a
// vendor build) as the linter's.
func TestInstalledReadsTheLinterModule(t *testing.T) {
	for _, tc := range []struct {
		name   string
		output string
		want   string
	}{
		{"vendor build", buildInfo("mod\tgithub.com/ze-software/ze\t(devel)\t", "dep\t"+Module+"\tv2.15.0\t"), "v2.15.0"},
		{"version install", buildInfo("mod\t"+Module+"\tv2.14.0\th1:abc=", "dep\tgolang.org/x/tools\tv0.40.0\th1:def="), "v2.14.0"},
		{"replaced", buildInfo("dep\t"+Module+"\tv2.14.0", "=>\texample.com/fork\tv2.15.0\th1:abc="), "v2.15.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Installed(tc.output)
			if err != nil {
				t.Fatalf("Installed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Installed = %q, want %q", got, tc.want)
			}
		})
	}
}

// VALIDATES: output that names no release of the linter is refused, never
// read as a version.
// PREVENTS: a `(devel)` build, a directory replacement or an unrelated
// program passing as some release.
func TestInstalledRefusesOutputWithNoRelease(t *testing.T) {
	for _, tc := range []struct {
		name   string
		output string
	}{
		{"no module line", buildInfo("mod\tgithub.com/ze-software/ze\t(devel)\t")},
		{"devel build", buildInfo("mod\t" + Module + "\t(devel)\t")},
		{"directory replacement", buildInfo("dep\t"+Module+"\tv2.15.0", "=>\t../golangci-lint\t\t")},
		{"version line only", "golangci-lint has version 2.15.0 built with go1.27.2\n"},
		{"empty", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := Installed(tc.output); err == nil {
				t.Fatalf("Installed = %q, want a refusal", got)
			}
		})
	}
}

// answer is an Ask that prints output, or fails with err.
func answer(output string, err error) Ask {
	return func(context.Context, string, []string) (string, error) { return output, err }
}

// VALIDATES: Check passes the pinned release and refuses any other, naming
// the installed release, the pinned one and CI's install line run in the
// checkout, in the operator-error form.
// PREVENTS: a linter of another release linting, so its "0 issues" reads as
// clean on code CI's lint stage refuses (v2.14.0 against v2.15.0).
func TestCheckRefusesAnotherRelease(t *testing.T) {
	const root = "/home/dev/ze"
	if refusal := Check(t.Context(), answer(buildInfo("dep\t"+Module+"\t"+Pinned), nil), "/bin/golangci-lint", nil, root); refusal != nil {
		t.Fatalf("the pinned release was refused: %v", refusal)
	}
	refusal := Check(t.Context(), answer(buildInfo("dep\t"+Module+"\tv2.14.0"), nil), "/bin/golangci-lint", nil, root)
	if refusal == nil {
		t.Fatal("v2.14.0 passed against the pinned " + Pinned)
	}
	for _, want := range []string{"/bin/golangci-lint", "v2.14.0", Pinned} {
		if !strings.Contains(refusal.Problem(), want) {
			t.Errorf("problem %q does not name %q", refusal.Problem(), want)
		}
	}
	if !strings.Contains(refusal.Why(), "GitHub CI") {
		t.Errorf("why %q does not say the findings differ from CI's", refusal.Why())
	}
	if want := "cd " + root + " && " + InstallLine; refusal.Fix() != want {
		t.Errorf("fix = %q, want %q", refusal.Fix(), want)
	}
	if !strings.HasSuffix(refusal.Error(), "fix: cd "+root+" && "+InstallLine) {
		t.Errorf("the rendered refusal does not end with its fix:\n%s", refusal.Error())
	}
}

// VALIDATES: a linter that cannot say which release it is is refused as
// loudly as one of the wrong release, with the cause kept as evidence.
// PREVENTS: a failed version question read as a pass.
func TestCheckRefusesALinterThatCannotSay(t *testing.T) {
	failed := errors.New("exit status 3: unknown flag: --debug")
	for _, tc := range []struct {
		name string
		ask  Ask
	}{
		{"ask failed", answer("", failed)},
		{"no release in the output", answer("golangci-lint has version 2.15.0\n", nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal := Check(t.Context(), tc.ask, "/bin/golangci-lint", nil, "/ze")
			if refusal == nil {
				t.Fatal("a linter that did not say its release passed")
			}
			if !strings.Contains(refusal.Problem(), "did not say which release") {
				t.Errorf("problem = %q", refusal.Problem())
			}
			if refusal.Unwrap() == nil {
				t.Error("the refusal dropped its cause")
			}
			if !strings.Contains(Line(refusal), refusal.Problem()) {
				t.Errorf("Line(%q) does not carry the problem", Line(refusal))
			}
		})
	}
}
