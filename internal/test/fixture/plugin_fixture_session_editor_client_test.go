package fixture

import (
	"slices"
	"testing"
)

// TestSessionEditorClient proves which program a driver line opens.
//
// VALIDATES: a line with no client runs `ze config edit`, `client ze-cli`,
// `client ze-ssh` and `client go-ssh` run those programs, go-ssh gets the address
// and the user of the line, and an option of ze goes before the verb.
// PREVENTS: a .ci that asks for a client that is not Ze's and silently tests a Ze
// client, or that sets an option which never reaches ze.
func TestSessionEditorClient(t *testing.T) {
	const target = "192.0.2.1:2222"
	env := []string{"ZE_SSH_USERNAME=alice"}
	for name, tc := range map[string]struct {
		extra []string
		want  []string
	}{
		"default": {want: []string{"ze", "config", "edit", "a.conf"}},
		"user":    {extra: []string{"user", "alice"}, want: []string{"ze", "config", "edit", "a.conf"}},
		"ze cli":  {extra: []string{"client", "ze-cli"}, want: []string{"ze", "cli"}},
		"ze ssh":  {extra: []string{"client", "ze-ssh"}, want: []string{"ze", "ssh"}},
		"ze cli with options": {
			extra: []string{"user", "alice", "client", "ze-cli", "--system-ssh-heartbeat-loss-limit", "20"},
			want:  []string{"ze", "--system-ssh-heartbeat-loss-limit", "20", "cli"},
		},
		"go-ssh": {
			extra: []string{"user", "alice", "client", "go-ssh"},
			want:  []string{"le", "test", "fixture", "plugin/go-ssh-terminal", target, "alice"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			choice, rest, err := sessionEditorClientArg(append([]string{target, "a.conf", "a.script"}, tc.extra...))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := sessionEditorArgs(rest); err != nil {
				t.Fatalf("the arguments before the client: %v", err)
			}
			got, err := sessionEditorScript{port: rest[0], config: rest[1], choice: choice}.command(env)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("command = %q, want %q", got, tc.want)
			}
		})
	}

	for name, extra := range map[string][]string{
		"an unknown client":         {"client", "putty"},
		"a client with no name":     {"client"},
		"go-ssh with options of ze": {"client", "go-ssh", "--system-ssh-heartbeat-loss-limit", "20"},
	} {
		if _, _, err := sessionEditorClientArg(append([]string{target, "a.conf", "a.script"}, extra...)); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}
