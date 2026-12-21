// VALIDATES: `./le commit push` prints the last push check's verdict on a
// push-check= line before its script= line, in each of its states, and refuses
// nothing for it.
// PREVENTS: a push prepared with no word on whether the cheap CI gates were
// run on the commit it publishes.
package commit

import (
	"strings"
	"testing"
	"time"

	pushrecord "github.com/ze-software/ze/internal/le/push/record"
)

func TestPushCheckLineComesBeforeTheScript(t *testing.T) {
	prepared := pushPrepared{
		Script: "tmp/commit-x-push.sh", Target: "abc", Remote: "origin", Branch: "refs/heads/main",
		Applicable: true, PushCheck: "CLEAN at abc",
	}
	text := prepared.Text()
	check := strings.Index(text, "push-check=CLEAN at abc\n")
	script := strings.Index(text, "script=")
	if check < 0 {
		t.Fatalf("no push-check= line:\n%s", text)
	}
	if check > script {
		t.Errorf("the push-check= line follows the script= line:\n%s", text)
	}
}

func TestPushCheckLineStates(t *testing.T) {
	const target = "6666666666666666666666666666666666666666"
	root := t.TempDir()
	outside := pushCheckLine(root, &pushPrepared{Target: target})
	if !strings.HasPrefix(outside, "NOT-APPLICABLE") {
		t.Errorf("outside the Ze checkout: %q, want NOT-APPLICABLE", outside)
	}
	prepared := &pushPrepared{Target: target, Applicable: true}
	if line := pushCheckLine(root, prepared); !strings.HasPrefix(line, "NOT RUN on 666666666666") ||
		!strings.Contains(line, pushrecord.Command) {
		t.Errorf("no record: %q, want NOT RUN naming %s", line, pushrecord.Command)
	}
	record, err := pushrecord.New(target, target, true, pushrecord.VerdictRed, 40, 3, 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := pushrecord.Write(root, record); err != nil {
		t.Fatal(err)
	}
	if line := pushCheckLine(root, prepared); !strings.HasPrefix(line, "RED at 666666666666 (3 stage(s)") {
		t.Errorf("a red record at the target: %q, want RED with 3 stages", line)
	}
}

// TestPushCheckLineNamesAJudgedAncestor proves a push of a commit made while
// the check ran is told its ancestor was judged, by name, and not that the
// pushed commit was.
func TestPushCheckLineNamesAJudgedAncestor(t *testing.T) {
	root := newCommitRepository(t)
	start := revParse(t, root, "HEAD")
	target := commitOwed(t, root, "landed during the check", nil, nil)
	record, err := pushrecord.New(start, target, true, pushrecord.VerdictClean, 40, 0, 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := pushrecord.Write(root, record); err != nil {
		t.Fatal(err)
	}
	line := pushCheckLine(root, &pushPrepared{Target: target, Applicable: true})
	want := "NOT RUN on " + target[:12] + ", only on its ancestor " + start[:12] + ": CLEAN (HEAD moved to " + target[:12]
	if !strings.HasPrefix(line, want) {
		t.Errorf("line %q, want it to open %q", line, want)
	}
}
