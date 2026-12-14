// Design: docs/architecture/api/commands.md -- the local routes refuse an undeclared flag by name
// Related: invocation_flags.go -- restOfLineAt places a rest-of-line leaf after the flags a path declares

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/registry"
)

// flagDeclaringRestPath declares flags and an optional rest-of-line leaf,
// flagDeclaringRestLeaf, as `show bgp decode` declares its message.
const (
	flagDeclaringRestPath = "show flagrestdeclared"
	flagDeclaringRestLeaf = "message"
)

// TestRestOfLineOnAFlagDeclaringPathStartsAfterItsFlags asks whether, on a
// path that declares flags, the words a rest-of-line leaf takes start at the
// first word that is no flag, so an undeclared flag typed ahead of the text
// is still refused by name.
//
// VALIDATES: RefuseUndeclaredFlags refuses `--json` typed before the text of
// a flag-declaring path's rest-of-line leaf, alone, after a declared switch,
// and after a declared flag and its value, with the command's help as the fix
// and no pipe named in its place; it passes the declared flags, and a flag-shaped word typed after
// the text's first word, which is that text.
// PREVENTS: `ze bgp decode --json <hex>` reaching the decoder's own flag
// parser, which answered exit 2 and "flag provided but not defined", because
// the leaf was placed at the first word and every flag before the text was
// taken as the message.
func TestRestOfLineOnAFlagDeclaringPathStartsAfterItsFlags(t *testing.T) {
	message := mustArgDef(NewStringArg(flagDeclaringRestLeaf, nil, nil, ArgOptions{Rest: true}))
	replaced := ReplaceArgDefSourceForTest(func(path string) ([]ArgDef, error) {
		if path == flagDeclaringRestPath {
			return []ArgDef{message}, nil
		}
		return nil, nil
	})
	t.Cleanup(func() { ReplaceArgDefSourceForTest(replaced) })
	prior := registry.CommandFlags(flagDeclaringRestPath)
	t.Cleanup(func() { registry.RegisterCommandFlags(flagDeclaringRestPath, prior) })
	registry.RegisterCommandFlags(flagDeclaringRestPath, []registry.FlagSpec{
		{Name: "--keepalive", Description: "read the message as a KEEPALIVE"},
		storePathFlag,
	})

	for _, args := range [][]string{
		{"--json", "ffff"},
		{"--keepalive", "--json", "ffff"},
		{"--path", "/tmp/store", "--json", "ffff"},
	} {
		refusal := RefuseUndeclaredFlags(flagDeclaringRestPath, args)
		require.NotNil(t, refusal, "%s %q passed an undeclared flag", flagDeclaringRestPath, args)
		assert.Equal(t, `unexpected flag "--json"`, refusal.Problem(), "%q", args)
		assert.Equal(t, `show command help "`+flagDeclaringRestPath+`"`, refusal.Fix(), "%q", args)
		assert.NotContains(t, refusal.Fix(), "| json", "%q", args)
	}

	for _, args := range [][]string{
		{"--keepalive", "ffff"},
		{"--path", "/tmp/store", "ffff"},
		{"ffff", "--json"},
	} {
		assert.Nil(t, RefuseUndeclaredFlags(flagDeclaringRestPath, args), "%s %q", flagDeclaringRestPath, args)
	}
}
