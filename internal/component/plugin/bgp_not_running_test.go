// Design: docs/architecture/cli/error-surface.md -- the operator error a command answers on a daemon that runs no BGP

package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBGPNotRunningNamesTheProblemTheWhyAndTheFix pins the text every BGP
// command answers on a daemon that runs no BGP.
//
// VALIDATES: the refusal says that BGP is not running, why and what the command
// cannot do as a result, and ends with the command that opens the config.
// PREVENTS: an answer that names an internal part of Ze ("reactor not
// available"), which tells the operator nothing to do.
func TestBGPNotRunningNamesTheProblemTheWhyAndTheFix(t *testing.T) {
	assert.Equal(t, "BGP is not running on this router\n"+
		"Ze starts BGP only when the running configuration has a bgp block, so there are no peers to show."+
		" Add a bgp block and commit it\n"+
		"fix: ze config edit", BGPNotRunning("there are no peers to show").Error())
}

// TestBGPNotRunningRefusesAnEmptyConsequence covers the defect no caller may
// ship: a why that stops at "so".
//
// VALIDATES: an empty consequence panics as a Ze defect.
// PREVENTS: an operator reading "has a bgp block, so . Add a bgp block".
func TestBGPNotRunningRefusesAnEmptyConsequence(t *testing.T) {
	assert.PanicsWithValue(t, "BUG: plugin.BGPNotRunning called with an empty consequence", func() {
		_ = BGPNotRunning("")
	})
}
