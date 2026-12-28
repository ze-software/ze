// Design: docs/architecture/api/process-protocol.md -- the network instance of a dispatched command
// Related: command.go -- commandInstance

package dispatch

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: a plugin's command runs in the network instance the calling plugin
// stamped on its request, when the command answers in one. The words of the line
// win over the stamp.
// PREVENTS: bgp-rr and bgp-rs of a named instance replaying the routes of the
// default one, because the stamp reached the builtin commands alone.
func TestCommandInstance(t *testing.T) {
	const answers = "request test-instance answers"
	command.RegisterInstanceCommand(answers)

	for _, tc := range []struct {
		name, command string
		ctx           *CommandContext
		want          string
	}{
		{"no context", answers, nil, ""},
		{"no instance", answers, &CommandContext{}, ""},
		{"stamped", answers, &CommandContext{NetworkInstance: "red"}, "red"},
		{"typed", answers, &CommandContext{Instance: "blue"}, "blue"},
		{"typed wins", answers, &CommandContext{Instance: "blue", NetworkInstance: "red"}, "blue"},
		{"command answers in none", "request test-instance bare", &CommandContext{NetworkInstance: "red"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, commandInstance(tc.ctx, tc.command))
		})
	}
}
