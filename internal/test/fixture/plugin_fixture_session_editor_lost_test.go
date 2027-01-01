package fixture

import (
	"context"
	"os"
	"strings"
	"testing"
)

// fakeZeEnding is a `ze` whose interactive form draws its first frame and runs
// client, and whose `ze cli -c` runs probe, both shell fragments.
func fakeZeEnding(client, probe string) string {
	return "#!/bin/sh\nif [ \"$1 $2\" = 'cli -c' ]; then\n" + probe + "\nfi\n" +
		"printf '\\033[?1049hready screen line\\n'\n" + client + "\n"
}

// TestSessionEditorLost drives a program that ends, or does not, beside a daemon
// that is gone, answers, or takes the question and never answers it.
//
// VALIDATES: `lost` passes when the program ended, whatever its status, and no
// daemon answers. It fails, naming the cause, in each other case.
// PREVENTS: a .ci that kills its daemon and reads a client which left earlier, with
// the daemon still there, as one that lost it.
func TestSessionEditorLost(t *testing.T) {
	const (
		ends  = "IFS= read -r typed; exit 3"
		stays = "while IFS= read -r ignored; do :; done"
		gone  = "exit 1"
	)
	steps, err := parseSessionEditorScript(strings.NewReader("wait ready screen\nsend leave\nlost\n"))
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		client, probe string
		// fault is a part of the failure, and empty when the step has to pass.
		fault string
		// expires is a case that fails at the bound of the step, so it gets a
		// short one. The others get the real bound, which a loaded machine meets.
		expires bool
	}{
		"the daemon is gone":       {client: ends, probe: gone},
		"status 0":                 {client: "IFS= read -r typed; exit 0", probe: gone},
		"the daemon answers":       {client: ends, probe: "echo built; exit 0", fault: "the client ended while its daemon still answers"},
		"the daemon never answers": {client: ends, probe: "exec sleep 30", fault: "the client ended, and the daemon may still run", expires: true},
		"the client stays":         {client: stays, probe: gone, fault: "the client was still running after", expires: true},
	} {
		t.Run(name, func(t *testing.T) {
			installFakeZe(t, fakeZeEnding(tc.client, tc.probe))
			script := sessionEditorScript{config: "a.conf", choice: sessionEditorClientChoice{client: sessionEditorClientZeCLI}}
			if tc.expires {
				requireMentions(t, runBoundedScript(t, script, steps), "step 3", tc.fault)
				return
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*sessionEditorWaitBound)
			defer cancel()
			script.env = os.Environ()
			script.waitBound = sessionEditorWaitBound
			err := script.run(ctx, steps)
			if tc.fault == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("the step passed, want a failure")
			}
			requireMentions(t, err, "step 3", tc.fault)
		})
	}
}

// TestParseSessionEditorScriptLost holds where the step may stand.
//
// VALIDATES: `lost` takes no text, ends its editor as `exited` does, and can close a
// named session.
// PREVENTS: a script that types into a program that is gone.
func TestParseSessionEditorScriptLost(t *testing.T) {
	for name, script := range map[string]string{
		"alone":         "lost\n",
		"named session": "open b user bob\n@b lost\nkill\n",
	} {
		if _, err := parseSessionEditorScript(strings.NewReader(script)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, script := range map[string]string{
		"with text":         "lost now\n",
		"send after lost":   "lost\nsend x\n",
		"kill after lost":   "lost\nkill\n",
		"exited after lost": "lost\nexited\n",
		"lost after kill":   "kill\nlost\n",
	} {
		if _, err := parseSessionEditorScript(strings.NewReader(script)); err == nil {
			t.Errorf("%s: parsed, want a refusal", name)
		}
	}
}
