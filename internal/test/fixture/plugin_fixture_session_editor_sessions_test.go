// VALIDATES: the session editor script steps that hold two users' editors
// open at once (`open`, `@<name>`), the `hold` step that proves a daemon value
// stays, and the driver's no-daemon argument.
// PREVENTS: a script that types into an editor nobody opened, a script that
// leaves an SSH client running, a hold that passes on a value that left, and
// a hold that never reads past its deadline.

package fixture

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestParseSessionEditorScriptSessions holds the grammar of a script that
// drives more than one editor: `open <name> user <user>` starts a named
// editor, `@<name>` addresses it, a line with no `@` addresses the editor the
// driver opened, and a named editor can be opened again after its kill. The
// method parses one script to its exact steps, then refuses a table of scripts.
func TestParseSessionEditorScriptSessions(t *testing.T) {
	steps, err := parseSessionEditorScript(strings.NewReader(
		"open bob user bob\n@bob send set bgp router-id 9.9.9.9\nsend commit now\nwait LIVE\n" +
			"@bob wait discarded by admin\n@bob key tab\n@bob input show\n@bob kill\n" +
			"open bob user robert\n@bob kill\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []sessionEditorStep{
		{verb: sessionEditorOpen, text: "bob", session: "bob"},
		{verb: sessionEditorSend, text: "set bgp router-id 9.9.9.9", session: "bob"},
		{verb: sessionEditorSend, text: "commit now"},
		{verb: sessionEditorWait, text: "LIVE"},
		{verb: sessionEditorWait, text: "discarded by admin", session: "bob"},
		{verb: sessionEditorKey, text: "tab", session: "bob"},
		{verb: sessionEditorInput, text: "show", session: "bob"},
		{verb: sessionEditorKill, session: "bob"},
		{verb: sessionEditorOpen, text: "robert", session: "bob"},
		{verb: sessionEditorKill, session: "bob"},
	}
	if len(steps) != len(want) {
		t.Fatalf("steps = %+v, want %+v", steps, want)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("step %d = %+v, want %+v", i, steps[i], want[i])
		}
	}

	refused := []struct {
		name   string
		script string
		names  string
	}{
		{"address before open", "@bob send x\n", "line 1"},
		{"address after its kill", "open bob user bob\n@bob kill\n@bob send x\n", "line 3"},
		{"open twice", "open bob user bob\nopen bob user bob\n", "line 2"},
		{"open without user", "open bob\n", "line 1"},
		{"open with another word", "open bob as bob\n", "line 1"},
		{"open with a path user", "open bob user ../bob\n", "line 1"},
		{"open with an upper-case name", "open Bob user bob\n", "line 1"},
		{"open addressed", "open bob user bob\n@bob open carol user carol\n", "line 2"},
		{"empty session name", "@ send x\n", "line 1"},
		{"daemon step addressed", "open bob user bob\ncli show bgp\n@bob has 1.2.3.4\n", "line 3"},
		{"cli addressed", "open bob user bob\n@bob cli show bgp\n", "line 2"},
		{"stop addressed", "open bob user bob\n@bob stop\n", "line 2"},
		{"kill with text addressed", "open bob user bob\n@bob kill now\n", "line 2"},
		{"left open", "open bob user bob\n@bob send x\n", `session "bob" open`},
		{"stop while open", "open bob user bob\nkill\nstop\n", "line 3"},
		{"unknown verb addressed", "open bob user bob\n@bob type x\n", "line 2"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseSessionEditorScript(strings.NewReader(tc.script))
			if err == nil {
				t.Fatalf("script %q parsed, want refusal", tc.script)
			}
			if !strings.Contains(err.Error(), tc.names) {
				t.Fatalf("error %q does not name %q", err, tc.names)
			}
		})
	}
}

// TestParseSessionEditorScriptSessionAfterDefaultKill holds that a kill of
// the driver's own editor leaves a named editor usable: the two are separate
// SSH clients. The method parses a script that types into bob after the
// unaddressed kill.
func TestParseSessionEditorScriptSessionAfterDefaultKill(t *testing.T) {
	steps, err := parseSessionEditorScript(strings.NewReader("open bob user bob\nkill\n@bob send show\n@bob kill\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if steps[2] != (sessionEditorStep{verb: sessionEditorSend, text: "show", session: "bob"}) {
		t.Fatalf("step 3 = %+v, want a send to bob", steps[2])
	}
}

// TestParseSessionEditorScriptSessionsBound holds the bound on the SSH
// clients one script keeps open. The method opens one session more than the
// bound and expects the refusal on that line.
func TestParseSessionEditorScriptSessionsBound(t *testing.T) {
	var script strings.Builder
	for i := range sessionEditorSessionsMax + 1 {
		script.WriteString("open s")
		script.WriteRune(rune('a' + i))
		script.WriteString(" user bob\n")
	}
	_, err := parseSessionEditorScript(strings.NewReader(script.String()))
	if err == nil {
		t.Fatal("a script holding one session over the bound parsed")
	}
	if !strings.Contains(err.Error(), "line 9") {
		t.Fatalf("error %q does not name line 9", err)
	}
}

// TestParseSessionEditorScriptHold holds the grammar of the hold step:
// `hold <seconds> has <text>` and `hold <seconds> lacks <text>` read the
// command the last cli line named. The method parses both forms to their exact
// steps, then refuses a table of malformed holds.
func TestParseSessionEditorScriptHold(t *testing.T) {
	steps, err := parseSessionEditorScript(strings.NewReader(
		"cli show bgp\nhold 12 has router-id 5.6.7.8\nhold 1 lacks 1.2.3.4\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []sessionEditorStep{
		{verb: sessionEditorCLI, text: "show bgp"},
		{verb: sessionEditorHoldHas, text: "router-id 5.6.7.8", hold: 12 * time.Second},
		{verb: sessionEditorHoldLacks, text: "1.2.3.4", hold: time.Second},
	}
	if len(steps) != len(want) {
		t.Fatalf("steps = %+v, want %+v", steps, want)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("step %d = %+v, want %+v", i, steps[i], want[i])
		}
	}

	refused := map[string]string{
		"hold before cli":      "hold 5 has x\n",
		"hold without seconds": "cli show bgp\nhold has x\n",
		"hold of zero seconds": "cli show bgp\nhold 0 has x\n",
		"hold over the bound":  "cli show bgp\nhold 121 has x\n",
		"hold without a kind":  "cli show bgp\nhold 5 x\n",
		"hold without a text":  "cli show bgp\nhold 5 has\n",
		"hold with only count": "cli show bgp\nhold 5\n",
		"hold after stop":      "cli show bgp\nkill\nstop\nhold 5 has x\n",
	}
	for name, script := range refused {
		t.Run(name, func(t *testing.T) {
			if _, err := parseSessionEditorScript(strings.NewReader(script)); err == nil {
				t.Fatalf("script %q parsed, want refusal", script)
			}
		})
	}
}

// TestSessionEditorHoldRead holds what a hold proves: every read inside the
// duration agrees, one read is made after the duration has passed, and the
// first read that disagrees or fails ends the hold with an error. The method
// drives sessionEditorHoldRead with a scripted reader in place of `ze cli`.
func TestSessionEditorHoldRead(t *testing.T) {
	const duration, interval = 60 * time.Millisecond, 10 * time.Millisecond

	start := time.Now()
	var last time.Duration
	reads := 0
	err := sessionEditorHoldRead(t.Context(), "show bgp", "5.6.7.8", true, duration, interval, func() (string, error) {
		reads++
		last = time.Since(start)
		return "router-id 5.6.7.8", nil
	})
	if err != nil {
		t.Fatalf("a value that stayed failed its hold: %v", err)
	}
	if last < duration {
		t.Fatalf("the last of %d reads was made %s into a hold of %s, want one after it", reads, last, duration)
	}
	if reads < 2 {
		t.Fatalf("the hold made %d read, want reads inside the duration and one after it", reads)
	}

	reads = 0
	err = sessionEditorHoldRead(t.Context(), "show bgp", "5.6.7.8", true, duration, interval, func() (string, error) {
		reads++
		if reads > 2 {
			return "router-id 1.2.3.4", nil
		}
		return "router-id 5.6.7.8", nil
	})
	if err == nil {
		t.Fatal("a value that left inside the hold passed it")
	}
	if !strings.Contains(err.Error(), `lost "5.6.7.8"`) {
		t.Fatalf("error %q does not say the value was lost", err)
	}

	err = sessionEditorHoldRead(t.Context(), "show bgp", "9.9.9.9", false, duration, interval, func() (string, error) {
		return "router-id 9.9.9.9", nil
	})
	if err == nil {
		t.Fatal("a text that must stay absent was present, and the hold passed")
	}
	if !strings.Contains(err.Error(), `gained "9.9.9.9"`) {
		t.Fatalf("error %q does not say the text appeared", err)
	}

	unread := errors.New("connection refused")
	err = sessionEditorHoldRead(t.Context(), "show bgp", "5.6.7.8", true, duration, interval, func() (string, error) {
		return "", unread
	})
	if !errors.Is(err, unread) {
		t.Fatalf("a read that failed did not fail the hold with its cause: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = sessionEditorHoldRead(ctx, "show bgp", "5.6.7.8", true, time.Hour, time.Hour, func() (string, error) {
		return "router-id 5.6.7.8", nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a hold cut short by its context did not say so: %v", err)
	}
}

// TestSessionEditorArgs holds the driver's trailing no-daemon argument: it
// follows the three positional arguments or a `user <name>` pair, and every
// other use of the word is refused. The method is a table of argument lists.
func TestSessionEditorArgs(t *testing.T) {
	cases := []struct {
		args    []string
		user    string
		daemon  bool
		refused bool
	}{
		{args: []string{"2222", "c.conf", "s.script"}, user: "admin", daemon: true},
		{args: []string{"2222", "c.conf", "s.script", "no-daemon"}, user: "admin"},
		{args: []string{"2222", "c.conf", "s.script", "user", "bob"}, user: "bob", daemon: true},
		{args: []string{"2222", "c.conf", "s.script", "user", "bob", "no-daemon"}, user: "bob"},
		{args: []string{"2222", "c.conf", "no-daemon"}, user: "admin", daemon: true},
		{args: []string{"2222", "c.conf", "s.script", "no-daemon", "user", "bob"}, refused: true},
		{args: []string{"2222", "c.conf", "s.script", "user", "no-daemon"}, refused: true},
		{args: []string{"2222", "c.conf", "s.script", "daemon"}, refused: true},
	}
	for _, tc := range cases {
		user, daemon, err := sessionEditorArgs(tc.args)
		if tc.refused {
			if err == nil {
				t.Errorf("%q: answered %q, want refused", tc.args, user)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.args, err)
			continue
		}
		if user != tc.user {
			t.Errorf("%q: user %q, want %q", tc.args, user, tc.user)
		}
		if daemon != tc.daemon {
			t.Errorf("%q: daemon %v, want %v", tc.args, daemon, tc.daemon)
		}
	}
}
