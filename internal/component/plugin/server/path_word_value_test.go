// Design: docs/architecture/api/commands.md -- a word that names a command is no value its neighbor's leaf refuses
// Related: path_value_place_test.go -- the same commands under a deny entry

package server_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestACommandWordIsNotReadAsAValueItsLeafRefuses asks which command a line names
// when one command spells a word that a longer one can only read as a bad value.
//
// Method: the daemon's own `request config artifact save` and `request config
// artifact review`, whose `artifact` leaf takes 64 hexadecimal digits. `save` takes
// a value named review, so `save review <id>` holds the words of both.
//
// VALIDATES: the pairs after `save` may come in any order; an artifact in its
// place still reaches review; a bad artifact that no command spells is refused for
// its value, and not as an unknown command.
// PREVENTS: `request config artifact save review <id> ...` refused with a fix that
// names `request config artifact review`.
// MUTATION: answer false from takesPathWord; the first line runs no command.
func TestACommandWordIsNotReadAsAValueItsLeafRefuses(t *testing.T) {
	const (
		save   = "request config artifact save"
		review = "request config artifact review"
	)
	id, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	edit := " name edge text " + other + " base " + other

	d := builtinDispatcher(t)
	var ran []string
	for _, path := range []string{save, review} {
		cmd := d.Lookup(path)
		require.NotNil(t, cmd, "no builtin serves %q", path)
		cmd.Handler = func(_ *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
			artifact, _ := args.Keyed("artifact")
			ran = append(ran, path+" "+artifact)
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}
	}

	for _, test := range []struct{ line, want string }{
		{save + " review " + other + edit + " artifact " + id, save + " " + id},
		{save + edit + " artifact " + id + " review " + other, save + " " + id},
		{"request config artifact " + id + " save review " + other + edit, save + " " + id},
		{"request config artifact " + id + " review" + edit, review + " " + id},
	} {
		ran = nil
		_, err := d.Dispatch(&plugindispatch.CommandContext{}, test.line)
		assert.NoError(t, err, test.line)
		assert.Equal(t, []string{test.want}, ran, test.line)
	}

	ran = nil
	_, err := d.Dispatch(&plugindispatch.CommandContext{}, "request config artifact notanid review"+edit)
	require.ErrorContains(t, err, "notanid")
	assert.NotErrorIs(t, err, plugindispatch.ErrUnknownCommand)
	assert.Empty(t, ran)
}
