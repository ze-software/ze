//go:build ze_core

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestAISectionGuess removed with the aiSectionGuess feature it
// covered. The self-correcting wrong-guess hint was reverted as redundant with
// the usage signpost and wrong-altitude (a per-command special case instead of
// the generic suggest.Command engine). No source defect; the feature is gone.

// TestHelpRefusesAFlagSubject verifies `ze help` refuses a flag where it reads
// its subject: the retired `ze help --ai` alias is refused rather than read as
// `ze help ai`, and rather than answered with the usage page and exit 0.
//
// VALIDATES: the `--ai` alias is removed outright (ai/rules/cli.md: a retired
// spelling is replaced, never aliased), and a dash-leading word asks a
// question that starts no work.
// PREVENTS: `ze help --ai` printing the reference, or printing the usage page
// and exiting 0 as though it had been understood.
func TestHelpRefusesAFlagSubject(t *testing.T) {
	for _, args := range [][]string{{"--ai"}, {"--ai", "--api"}, {"--json"}} {
		assert.Equal(t, 1, dispatchHelp(args), "ze help %v", args)
	}
	assert.Equal(t, 0, dispatchHelp([]string{"--help"}), "ze help --help prints the help page")
}
