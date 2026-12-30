// VALIDATES: the loop-only and unexplained-sleep detectors draw what each
// fixture declares, and a whole scan reports, refuses and explains both.
// PREVENTS: a detector that works over one source and is never wired into the
// scan or the ratchet.

package testsensitivity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

func TestEveryTimingCaseDrawsWhatItDeclares(t *testing.T) {
	for _, detector := range []struct {
		name  string
		cases []assertCase
		count func(string) (int, error)
	}{
		{"loop-only", loopCases, countLoopOnly},
		{"unexplained-sleep", sleepCases, countSleeps},
	} {
		reported, quiet := 0, 0
		for _, testCase := range detector.cases {
			got, err := detector.count(testCase.src)
			if err != nil {
				t.Fatalf("%s case %q: %v", detector.name, testCase.name, err)
			}
			if got != testCase.want {
				t.Errorf("%s case %q drew %d findings, want %d", detector.name, testCase.name, got, testCase.want)
			}
			if testCase.want > 0 {
				reported++
				continue
			}
			quiet++
		}
		if reported < 3 || quiet < 3 {
			t.Errorf("%s holds %d reported and %d quiet fixtures; both polarities make a silent gate meaningful", detector.name, reported, quiet)
		}
	}
}

// VALIDATES: the page that explains each sleep kind lists the declared kinds, in
// the declared order.
// PREVENTS: a kind the page names and the check refuses, or the reverse.
func TestThePageExplainsTheDeclaredSleepKinds(t *testing.T) {
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("locate the checkout: %v", err)
	}
	page, err := os.ReadFile(filepath.Join(tree, "docs", "architecture", "testing", "ci-format.md"))
	if err != nil {
		t.Fatalf("read the page: %v", err)
	}
	_, section, found := strings.Cut(string(page), "\n## Sleeps and their justification markers\n")
	if !found {
		t.Fatal("the page has no section on the sleep kinds")
	}
	section, _, _ = strings.Cut(section, "\n## ")

	var kinds []string
	for line := range strings.SplitSeq(section, "\n") {
		row, isRow := strings.CutPrefix(line, "| `")
		if !isRow {
			continue
		}
		kind, _, _ := strings.Cut(row, "`")
		kinds = append(kinds, kind)
	}
	if got, want := strings.Join(kinds, " "), strings.Join(GoSleepKinds(), " "); got != want {
		t.Errorf("the page explains %q, want %q", got, want)
	}
}

func TestAScanReportsAndRefusesALoopOnlyTestAndASleep(t *testing.T) {
	dir := t.TempDir()
	for _, root := range testRoots {
		if err := os.MkdirAll(filepath.Join(dir, root), 0o750); err != nil {
			t.Fatalf("create %s: %v", root, err)
		}
	}
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("locate the checkout: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(tree, "feature-gates.txt"))
	if err != nil {
		t.Fatalf("read the feature manifest: %v", err)
	}
	for name, body := range map[string]string{
		"feature-gates.txt": string(manifest),
		"go.mod":            "module " + loopFixtureModule + "\n",
		"internal/x_test.go": "package x\n\nimport (\n\t\"testing\"\n\t\"time\"\n\n\t\"example.test/registry\"\n)\n\n" +
			"func TestLoop(t *testing.T) {\n\tfor _, r := range registry.All() {\n\t\tif r == \"\" {\n\t\t\tt.Error(\"x\")\n\t\t}\n\t}\n}\n\n" +
			"func TestSleep(t *testing.T) {\n\ttime.Sleep(time.Second)\n\tt.Fatal(\"x\")\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	result, err := Scan(dir, WorkingTree)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.LoopOnly) != 1 || result.LoopOnly[0].Test != "TestLoop" {
		t.Errorf("loop-only findings = %+v, want TestLoop alone", result.LoopOnly)
	}
	if len(result.Sleeps) != 1 || result.Sleeps[0].Test != "TestSleep" || result.Sleeps[0].Line != 19 {
		t.Errorf("sleep findings = %+v, want TestSleep at line 19", result.Sleeps)
	}

	refused := Judge(result, Baseline{})
	if refused.Result.Valid {
		t.Error("a loop-only test and an unexplained sleep above the floor passed the ratchet")
	}
	for _, want := range []string{
		"loop-only count 1 exceeds baseline 0", "internal/x_test.go:10 TestLoop",
		"unexplained-sleep count 1 exceeds baseline 0", "// sleep(<kind>): <reason>",
	} {
		if !strings.Contains(refused.breach(), want) {
			t.Errorf("the breach has no %q:\n%s", want, refused.breach())
		}
	}
	accepted := Judge(result, Baseline{LoopOnly: 1, Sleeps: 1})
	if !accepted.Result.Valid {
		t.Errorf("counts on their floors failed the ratchet:\n%s", accepted.breach())
	}
	if !strings.Contains(accepted.Text(), "loop-only 1/1, unexplained-sleep 1/1") {
		t.Errorf("the passing verdict is %q", accepted.Text())
	}
}
