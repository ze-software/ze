package contract

import (
	"strings"
	"testing"
)

// TestParseCommitMonitored proves the grammar of `commit monitored <seconds>
// [force]` and the messages built from it.
//
// VALIDATES: spec-commit-monitored AC-7, for the part that needs no heartbeat
// setting: whole numbers from 1 to 3600 parse, every other value is refused
// with that range, `force` may follow, and the table marks the subcommand as one
// that needs a heartbeat.
// PREVENTS: a monitored commit that parses as another action, a refusal that
// does not name the range, and a forced form that points at another commit.
func TestParseCommitMonitored(t *testing.T) {
	accepted := map[string]CommitRequest{
		"monitored 1":          {Action: CommitMonitored, Seconds: 1},
		"monitored 60":         {Action: CommitMonitored, Seconds: 60},
		"monitored 3600":       {Action: CommitMonitored, Seconds: 3600},
		"monitored 3600 force": {Action: CommitMonitored, Seconds: 3600, Force: true},
	}
	for input, want := range accepted {
		got, err := ParseCommit(strings.Fields(input))
		if err != nil {
			t.Errorf("ParseCommit(%q): %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("ParseCommit(%q) = %+v, want %+v", input, got, want)
		}
	}

	refused := map[string][]string{
		"monitored":             {"from 1 to 3600"},
		"monitored 0":           {"0", "from 1 to 3600"},
		"monitored -5":          {"-5", "from 1 to 3600"},
		"monitored 3601":        {"3601", "from 1 to 3600"},
		"monitored 1.5":         {`"1.5"`, "from 1 to 3600"},
		"monitored force":       {`"force"`, "from 1 to 3600"},
		"monitored 60 later":    {`"later"`, "force"},
		"monitored 60 force it": {`"it"`, "force"},
	}
	for input, want := range refused {
		got, err := ParseCommit(strings.Fields(input))
		if err == nil {
			t.Errorf("ParseCommit(%q) = %+v, want an error", input, got)
			continue
		}
		for _, text := range append(want, "commit monitored <seconds>") {
			if !strings.Contains(err.Error(), text) {
				t.Errorf("ParseCommit(%q) error %q does not name %q", input, err, text)
			}
		}
	}

	rows := 0
	for _, sub := range CommitSubcommands() {
		if sub.NeedsHeartbeat != (sub.Action == CommitMonitored) {
			t.Errorf("%s: NeedsHeartbeat = %v", sub.Keyword, sub.NeedsHeartbeat)
		}
		if sub.Action == CommitMonitored {
			rows++
		}
	}
	if rows != 1 {
		t.Errorf("the grammar holds %d rows for CommitMonitored, want 1", rows)
	}

	request := CommitRequest{Action: CommitMonitored, Seconds: 90}
	if got := ForcedCommand(request); got != "commit monitored 90 force" {
		t.Errorf("ForcedCommand = %q", got)
	}
	if got := NothingToCommit(request); got != "no changes to commit: no monitored commit was opened" {
		t.Errorf("NothingToCommit = %q", got)
	}
}

// TestNoHeartbeatNamesTheCommitThatWorks proves the one refusal every editor
// gives to `commit monitored` without a heartbeat.
//
// VALIDATES: AC-5: the text says that the session has no heartbeat and that
// nothing was applied, and the fix names `ze cli` and the commit that works here.
// PREVENTS: a fix that names a commit the same session refuses.
func TestNoHeartbeatNamesTheCommitThatWorks(t *testing.T) {
	for works, want := range map[CommitAction]string{
		CommitConfirmed: "'commit confirmed <seconds>' here",
		CommitNow:       "'commit now' here",
	} {
		refusal := NoHeartbeat(works)
		if got := refusal.Problem(); got != "this session has no heartbeat, so Ze cannot monitor the commit" {
			t.Errorf("problem = %q", got)
		}
		if got := refusal.Why(); !strings.Contains(got, "Nothing was applied") {
			t.Errorf("why = %q, want it to say that nothing was applied", got)
		}
		for _, text := range []string{"'ze cli'", want} {
			if got := refusal.Fix(); !strings.Contains(got, text) {
				t.Errorf("fix = %q, want it to name %q", got, text)
			}
		}
	}
}
