// Design: docs/contributing/terminal-demos.md -- a plain SSH login opens at the operational prompt
// Related: validate_showcase_topics.go -- showcaseDashboardSession
// Related: validate_runtime.go -- cliDashboardSession

package siteterminaldemo

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// VALIDATES: each dashboard check opens the dashboard from the operational
// prompt its login draws.
// PREVENTS: an `exit` typed first, which left the editor when a login opened
// there and ends the session now that it opens operational.
// Method: the options the recorder parses from each session, whose ready
// pattern must take the operational prompt and refuse the editor's.
// MUTATION: `flagCommand, cliExitCommand` ahead of `monitor bgp` in either
// session turns its subtest red.
func TestDashboardSessionsStartAtTheOperationalPrompt(t *testing.T) {
	for name, arguments := range map[string][]string{
		"showcase":      showcaseDashboardSession(),
		"cli-dashboard": cliDashboardSession(),
	} {
		t.Run(name, func(t *testing.T) {
			options, err := parsePTYOptions(arguments)
			if err != nil {
				t.Fatal(err)
			}
			if options.commands[0] != "monitor bgp" {
				t.Errorf("the first command is %q, want monitor bgp", options.commands[0])
			}
			if !options.ready.MatchString("ze> ") {
				t.Errorf("the ready pattern %q refuses the operational prompt", options.ready)
			}
			if options.ready.MatchString("ze# ") {
				t.Errorf("the ready pattern %q takes the editor's prompt", options.ready)
			}
		})
	}
}

// VALIDATES: each hostname wait of the commit-confirmed chapter matches the row
// the editor draws for `show system`, and only for the hostname it names.
// PREVENTS: a wait anchored on the side walls of the editor box, which the CLI
// no longer draws (Model.View, internal/component/cli/model_render.go): the
// first hostname wait timed out on a screen that showed the hostname.
// Method: the recorder's screen after an editor frame written by hand from what
// Model.View renders (the content rows at the left edge, then the mode rule),
// matched against every hostname wait of the two tape fragments.
// MUTATION: `│` after `(?m)^` in any of those waits turns this red.
func TestCommitConfirmedHostWaitsMatchTheEditorRow(t *testing.T) {
	hosts := []string{commitConfirmedOriginalHost, commitConfirmedTrialHost, "edge-confirmed"}
	screens := make(map[string]string, len(hosts))
	for _, host := range hosts {
		screen := newTerminalScreen(36, 137)
		screen.settle("\x1b[1;1Hhost " + host + "\x1b[33;1H" + strings.Repeat("─", 130) + " config\x1b[36;1Hze# ")
		screens[host] = screen.text()
	}
	var waited []string
	for _, fragment := range []string{"configure.tape", "show.tape"} {
		tape, err := parseTape(filepath.Join(repoDemoRoot, "topics", demoCommitConfirmed, fragment), repoDemoRoot)
		if err != nil {
			t.Fatal(err)
		}
		for _, action := range tape.actions {
			if action.name != tapeWaitCommand {
				continue
			}
			pattern := action.pattern.String()
			if !strings.Contains(pattern, "host edge-") {
				continue
			}
			// The compare view waits for the change line, a different row.
			if strings.Contains(pattern, "system host") {
				continue
			}
			matched := 0
			for _, host := range hosts {
				named := strings.Contains(pattern, host)
				if action.pattern.MatchString(screens[host]) != named {
					t.Errorf("%s: wait /%s/ on a screen showing host %s: matched %t, want %t",
						action.where, pattern, host, !named, named)
				}
				if named {
					matched++
					waited = append(waited, host)
				}
			}
			if matched != 1 {
				t.Errorf("%s: wait /%s/ names %d known hostnames, want one", action.where, pattern, matched)
			}
		}
	}
	for _, host := range hosts {
		if !slices.Contains(waited, host) {
			t.Errorf("no wait of the chapter names host %s", host)
		}
	}
}
