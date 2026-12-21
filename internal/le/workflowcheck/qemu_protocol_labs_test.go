// Design: docs/architecture/testing/qemu-integration.md -- a guest that compiles nothing
// Related: workflowcheck_test.go -- workflowSource, readFile, repoRoot
// Related: qemu_nightly_own_system_test.go -- the steps that boot Ze's image

package workflowcheck

import (
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// workflowStep is the part of one workflow step the FRR lab test reads.
type workflowStep struct {
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
}

// TestQEMUNightlyFRRLabsRunATestBuiltOnTheHost pins the LDP and IS-IS steps to
// a test binary an earlier step built.
//
// VALIDATES: for each lab, a step before the guest boots compiles the package's
// tests for the guest, the lab runs that same file on the one test the package
// declares, the guest installs no Go, and the lab keeps its own time limit.
// PREVENTS: a compile in the guest inside the lab's limit, which stopped the
// LDP lab at 2m30s before its test answered (2026-12-21), and a -test.run
// pattern that selects nothing, which a test binary answers with success.
// METHOD: parse the protocol-labs steps of qemu-nightly.yml as YAML, so a
// comment never counts as a command.
func TestQEMUNightlyFRRLabsRunATestBuiltOnTheHost(t *testing.T) {
	var workflow struct {
		Jobs map[string]struct {
			Steps []workflowStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(workflowSource(t, "qemu-nightly.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	steps := workflow.Jobs["protocol-labs"].Steps

	for _, lab := range []struct{ step, plugin, test, limit string }{
		{step: "LDP against FRR", plugin: "ldp", test: "TestLDPInteropFRR", limit: "150s"},
		{step: "IS-IS against FRR", plugin: "isis", test: "TestISISInteropFRR", limit: "180s"},
	} {
		t.Run(lab.plugin, func(t *testing.T) {
			directory := "internal/plugins/" + lab.plugin
			binary := "tmp/qemu/linux-amd64/" + lab.plugin + ".test"
			build := "CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -tags integration -o " + binary + " ./" + directory

			built, guest := -1, -1
			for i, step := range steps {
				if strings.Contains(step.Run, build) {
					built = i
				}
				if step.Name == lab.step {
					guest = i
				}
			}
			if guest < 0 {
				t.Fatalf("protocol-labs has no step %q", lab.step)
			}
			if built < 0 {
				t.Fatalf("no protocol-labs step runs %q", build)
			}
			if built > guest {
				t.Errorf("step %d builds %s after step %d boots the guest", built, binary, guest)
			}

			run := steps[guest].Run
			for _, want := range []string{
				"./le test qemu run", " timeout " + lab.limit + " ", " without-go ",
				"cd " + directory + " && /workspace/" + binary + " ",
				"-test.timeout " + lab.limit, `-test.run "^` + lab.test + `$"`,
			} {
				if !strings.Contains(run, want) {
					t.Errorf("step %q lacks %q:\n%s", lab.step, want, run)
				}
			}
			if strings.Contains(run, "go test") {
				t.Errorf("step %q compiles its test in the guest:\n%s", lab.step, run)
			}

			source := readFile(t, filepath.Join(repoRoot(t), directory, "frr_interop_integration_linux_test.go"))
			if !strings.Contains(source, "func "+lab.test+"(t *testing.T)") {
				t.Errorf("%s declares no %s, so the lab would run nothing", directory, lab.test)
			}
		})
	}
}
