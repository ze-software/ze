package infra

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
)

// VALIDATES: an entry that grants the plugin debug session is a known one.
// PREVENTS: Ze telling the operator that this entry grants nothing, because no
// command is registered under its name.
// MUTATION: drop plugin.AdHocSessionCommand from matchesConfigPermission.
func TestDebugSessionEntryIsKnown(t *testing.T) {
	for match, known := range map[string]bool{
		plugin.AdHocSessionCommand: true,
		"plugin":                   true,
		"plugin protocols":         false,
	} {
		if got := matchesConfigPermission(match); got != known {
			t.Errorf("matchesConfigPermission(%q) = %v, want %v", match, got, known)
		}
	}
}
