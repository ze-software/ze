package leroot

import "testing"

// TestPassThroughAsksForHelpReadsTheLastWord pins the one reading of a help
// question to a pass-through area's program.
// VALIDATES: a last word `help`, `-h`, `-help` or `--help` asks for help, and no other
// line does, a help word before other words and a help word as part of a
// longer word included.
// PREVENTS: the pretool hook and a runner's admission (harnesstool) reading
// the same line two ways, which let `./le test bgp help` through the hook as
// help and then queue it for a job slot as a suite run.
func TestPassThroughAsksForHelpReadsTheLastWord(t *testing.T) {
	asks := [][]string{{"help"}, {"-h"}, {"--help"}, {"-help"}, {"plugin", "help"}, {"plugin", "-a", "--help"}}
	for _, words := range asks {
		if !PassThroughAsksForHelp(words) {
			t.Errorf("PassThroughAsksForHelp(%q) = false, want true", words)
		}
	}
	runs := [][]string{nil, {}, {"plugin"}, {"help", "-a"}, {"plugin", "helper"}, {"plugin", "--helpers"}}
	for _, words := range runs {
		if PassThroughAsksForHelp(words) {
			t.Errorf("PassThroughAsksForHelp(%q) = true, want false", words)
		}
	}
}
