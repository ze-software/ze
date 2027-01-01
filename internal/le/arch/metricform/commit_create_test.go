// VALIDATES: `./le commit create` runs the check over the commit it prepares
// (the wiring row of plan/release/fixes/spec-metrics-one-form-1-interfaces.md):
// a commit that adds a metric in the old way is refused with the page of the
// form, and the same commit with an old name is not. This external test package
// imports the commit code, which the check itself must not do.
// PREVENTS: a check that exists as a command and that no commit runs.
package archmetricform_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/le/arch/metricform"
	"github.com/ze-software/ze/internal/le/commit"
	"github.com/ze-software/ze/internal/le/spec/design/designtest"
)

const carriedFile = "internal/plugins/fresh/metrics.go"

// createWith prepares a commit, in a checkout of its own, that adds a file
// which registers name in the old way.
func createWith(t *testing.T, name string) error {
	t.Helper()
	root := t.TempDir()
	write := func(file, content string) {
		full := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The module file and the gates make this a Ze checkout for the commit
	// code. The two command packages are what it compares for a commit with
	// product Go.
	write("go.mod", "module fixture\n")
	write("feature-gates.txt", "")
	write("internal/component/command/register.go", "package command\n\n// Register declares a command.\nfunc Register(name string) {}\n")
	write("internal/component/command/registry/register.go", "package registry\n\n// RegisterFixture declares a root command.\nfunc RegisterFixture(name string) {}\n")
	write("docs/plugin-development/metric-names.tsv",
		"old name\tnew name\tstates and options\texists for\taction\tnote\tchild\nze_old_total\tnew\t-\tobject\trename\t-\t1\n")
	if err := designtest.InitRepository(root); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "the parent"}} {
		if err := designtest.Git(root, args...); err != nil {
			t.Fatal(err)
		}
	}
	write(carriedFile, "package fresh\n\nfunc bind(reg registry) {\n\treg.Counter(\""+name+"\", \"help\")\n}\n\ntype registry interface {\n\tCounter(name, help string)\n}\n")
	_, err := commit.Create(root, &commit.Options{Subject: "a new metric", Files: []string{carriedFile}, NoTest: "a fixture", DryRun: true})
	return err
}

func TestCommitCreateRefusesAMetricOutsideTheForm(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "metric-form-fixture")

	err := createWith(t, "ze_new_total")
	if err == nil {
		t.Fatal("a commit that adds a metric in the old way was admitted")
	}
	for _, want := range []string{
		"./le arch metric-form check refused what this commit adds",
		carriedFile + ":4: ze_new_total is registered in the old way",
		`fix: declare a subject, as "Naming Policy" in docs/plugin-development/metrics.md says`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q:\n%v", want, err)
		}
	}

	if err := createWith(t, "ze_old_total"); err != nil && strings.Contains(err.Error(), "metric-form") {
		t.Errorf("a registration of an old name was refused:\n%v", err)
	}
}
