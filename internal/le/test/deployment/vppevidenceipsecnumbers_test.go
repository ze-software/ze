package testdeployment

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// numbersTestOutput is what the probe writes when VPP does what the Facts say, with the
// answer of changed replaced by value. An empty changed changes nothing.
func numbersTestOutput(changed string, value int64) string {
	var tb textbuf.Buffer
	tb.Str("=== RUN   " + vppNumbersTest + "\n")
	for _, group := range vppIPsecNumberGroups {
		for _, answer := range group.answers {
			said := answer.want
			if answer.name == changed {
				said = value
			}
			tb.Str(vppNumbersPrefix).Byte(' ').Str(answer.name).Byte('=').Int(said).Byte('\n')
		}
	}
	return tb.Str("--- PASS: " + vppNumbersTest + "\n").String()
}

// VALIDATES: an answer that differs from the Facts fails the check of its group alone, and
// names what VPP answered and what was expected. This runs for every question.
// PREVENTS: a question that the probe asks and that no check judges.
func TestJudgeVPPNumbersJudgesEachAnswer(t *testing.T) {
	passed := judgeVPPNumbers(numbersTestOutput("", 0))
	if len(passed) != len(vppIPsecNumberGroups) || !vppChecksPass(passed) {
		t.Fatalf("the answers of the Facts do not pass: %+v", passed)
	}
	for at, group := range vppIPsecNumberGroups {
		for _, answer := range group.answers {
			t.Run(answer.name, func(t *testing.T) {
				for i, check := range judgeVPPNumbers(numbersTestOutput(answer.name, 77)) {
					if i != at {
						if check.Verdict != VPPProofPass {
							t.Errorf("the check %s fails too: %s", check.Check, check.Detail)
						}
						continue
					}
					if check.Verdict != VPPProofFail {
						t.Errorf("the check %s passes", check.Check)
					}
					wantFault(t, check.Detail, "VPP answers 77 to "+answer.asked)
					wantFault(t, check.Detail, "("+answer.name+")")
				}
			})
		}
	}
}

// VALIDATES: an output without every answer, or that nobody can read, fails.
// PREVENTS: a probe that was skipped or ended early, and passes.
func TestJudgeVPPNumbersRefusesAnUnreadOutput(t *testing.T) {
	good := numbersTestOutput("", 0)
	const bind = vppNumbersPrefix + " bind=0\n"
	if strings.Count(good, bind) != 1 {
		t.Fatalf("the output does not hold %q once", bind)
	}
	for _, test := range []struct{ name, output, want string }{
		{"no output", "", "wrote no answer"},
		{"skipped", "--- SKIP: " + vppNumbersTest + "\n" + good, "was skipped"},
		{"a missing answer", strings.Replace(good, bind, "", 1), "did not ask for the bind of the SPD 2000000001 (bind)"},
		{"no value", strings.Replace(good, bind, vppNumbersPrefix+" bind\n", 1), "without a value"},
		{"no number", strings.Replace(good, bind, vppNumbersPrefix+" bind=yes\n", 1), "without a number"},
		{"an answer twice", good + bind, "answered twice for bind"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var faults []string
			for _, check := range judgeVPPNumbers(test.output) {
				if check.Verdict != VPPProofPass {
					faults = append(faults, check.Detail)
				}
			}
			if len(faults) != 1 {
				t.Fatalf("%d checks fail, want 1: %q", len(faults), faults)
			}
			wantFault(t, faults[0], test.want)
		})
	}
}

// VALIDATES: each question has a name of its own, so no answer stands for two.
// PREVENTS: a group that is judged by the answer of another one.
func TestVPPNumberQuestionsHaveTheirOwnNames(t *testing.T) {
	seen := make(map[string]string)
	for _, group := range vppIPsecNumberGroups {
		for _, answer := range group.answers {
			if other, twice := seen[answer.name]; twice {
				t.Errorf("%s is asked in %s and in %s", answer.name, other, group.check)
			}
			seen[answer.name] = group.check
		}
	}
}
