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
	record, err := pushrecord.New(target, true, pushrecord.VerdictRed, 40, 3, 0, time.Now())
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
