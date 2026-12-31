// Design: docs/architecture/api/commands.md -- a value a word of the command names is authorized in the place the usage shows
// Related: path_value_authz_test.go -- anchoredTo, builtinDispatcher, and a value no word of the command names

package server_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// valuePlace answers the index of the word of words that the value of def is typed
// behind: the word that is its name, or the one the model anchors it to. It is -1
// for a leaf whose value follows the command.
func valuePlace(words []string, defs []command.ArgDef, def *command.ArgDef) int {
	for i, word := range words {
		if strings.EqualFold(def.Name(), word) {
			return i
		}
		if i+1 < len(words) && anchoredTo(defs, def.Name(), word) {
			return i
		}
	}
	return -1
}

// sampleValues answers two values def accepts, the first for the entry that denies
// and the second for the control. ok is false when no sample fits the leaf.
func sampleValues(def *command.ArgDef) (denied, allowed string, ok bool) {
	for _, pair := range [][2]string{
		{"zzdenied", "zzallowed"},
		{"7", "8"},
		{"192.0.2.0/24", "198.51.100.0/24"},
		{"192.0.2.9", "198.51.100.9"},
		{"ipv4/unicast", "ipv6/unicast"},
		{"env=denied", "env=allowed"},
		{"task-1", "task-2"},
		{strings.Repeat("a", 16), strings.Repeat("b", 16)},
		{strings.Repeat("a", 64), strings.Repeat("b", 64)},
		{"QUJD", "REVG"},
	} {
		if command.ValidateArgString(pair[0], def) != nil {
			continue
		}
		if command.ValidateArgString(pair[1], def) != nil {
			continue
		}
		return pair[0], pair[1], true
	}
	return "", "", false
}

// valueCommand is one command with a mandatory leaf whose value the usage shows
// between the words of the command or behind the last one, and the parts every line
// of the test is built from.
type valueCommand struct {
	path string
	leaf string
	// front is the words up to the value, every earlier value in its place, and
	// back the words after it.
	front, back string
	// options are the values typed after the command, each behind its leaf's name.
	options string
	// bare is the words of the command with no value of leaf.
	bare string
	// denied and allowed are two values of leaf.
	denied, allowed string
	// last is true when the value follows the last word of the command, where the
	// matcher reads a word as the value unless a keyword-only pair comes first.
	last bool
	// keywordOnly is true when no bare word fills leaf.
	keywordOnly bool
}

// valueCommands answers every such leaf of every builtin of d, the selector and the
// commands no profile entry can allow by default left out.
func valueCommands(t *testing.T, d *plugindispatch.Dispatcher) []valueCommand {
	t.Helper()
	var out []valueCommand
	for _, cmd := range d.Commands() {
		if cmd.RequireExplicitAuthz {
			continue
		}
		words := strings.Fields(cmd.Name)
		for i := range cmd.ArgDefs {
			leaf := &cmd.ArgDefs[i]
			if !leaf.Mandatory() || leaf.Kind() == command.ArgFlag || leaf.PositionalOnly() {
				continue
			}
			if leaf.Name() == pathValueSelector {
				continue
			}
			place := valuePlace(words, cmd.ArgDefs, leaf)
			if place < 0 {
				continue
			}
			denied, allowed, ok := sampleValues(leaf)
			if !ok {
				t.Errorf("no sample value fits the leaf %q of %q: add one to sampleValues", leaf.Name(), cmd.Name)
				continue
			}
			shape := valueCommand{path: cmd.Name, leaf: leaf.Name(), denied: denied, allowed: allowed,
				last: place == len(words)-1, keywordOnly: leaf.KeywordOnly()}

			// Each other mandatory value stands in its own place.
			between := make(map[int]string)
			onlyKeywords := true
			var options []string
			for j := range cmd.ArgDefs {
				other := &cmd.ArgDefs[j]
				if j == i {
					continue
				}
				assert.False(t, other.Rest(), "%q takes a free text beside the leaf %q: a repeated keyword would begin the text", cmd.Name, leaf.Name())
				if !other.Mandatory() {
					continue
				}
				value, _, fits := sampleValues(other)
				if !fits {
					t.Errorf("no sample value fits the leaf %q of %q: add one to sampleValues", other.Name(), cmd.Name)
					continue
				}
				if at := valuePlace(words, cmd.ArgDefs, other); at >= 0 {
					between[at] = value
					continue
				}
				onlyKeywords = onlyKeywords && other.KeywordOnly()
				options = append(options, other.Name()+" "+value)
			}
			if shape.last && (len(options) == 0 || !onlyKeywords) {
				// The word after the command is always the value there.
				continue
			}
			var front, back, bare []string
			for at, word := range words {
				head := []string{word}
				if value, held := between[at]; held {
					head = append(head, value)
				}
				bare = append(bare, head...)
				if at <= place {
					front = append(front, head...)
					continue
				}
				back = append(back, head...)
			}
			shape.front, shape.back = strings.Join(front, " "), strings.Join(back, " ")
			shape.bare, shape.options = strings.Join(bare, " "), strings.Join(options, " ")
			out = append(out, shape)
		}
	}
	return out
}

// inPlace answers the line the usage shows, with value in its place.
func (c *valueCommand) inPlace(value string) string {
	return joinWords(c.front, value, c.back, c.options)
}

// spellings answers every other line that gives value to the leaf.
func (c *valueCommand) spellings(value string) []string {
	if c.last {
		return []string{joinWords(c.bare, c.options, value)}
	}
	lines := []string{
		joinWords(c.bare, c.leaf, value, c.options),
		joinWords(c.bare, c.options, c.leaf, value),
	}
	if c.keywordOnly {
		return lines
	}
	return append(lines, joinWords(c.bare, value, c.options), joinWords(c.bare, c.options, value))
}

// joinWords joins the parts of a line that are not empty.
func joinWords(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " ")
}

// denyOne answers an authorizer whose one profile allows every command but the ones
// entry begins.
func denyOne(entry string) authz.StoreAuthorizer {
	edit := authz.Section{Default: authz.Allow, Entries: []authz.Entry{{Number: 10, Action: authz.Deny, Match: entry}}}
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: pathValueOperator, Run: edit, Edit: edit})
	store.AssignProfiles(pathValueOperator, []string{pathValueOperator})
	return authz.StoreAuthorizer{Store: store}
}

// TestDenyEntryCoversAPathValueWhereverItIsTyped asks whether a profile entry that
// names a value standing between the words of a command covers the command however
// the value is typed.
//
// Method: every builtin of the daemon that declares such a mandatory value, with the
// leaves of the linked YANG and the real profile store. The one entry denies the
// command's words up to the value, the value included. The denied value and another
// one are then typed in place and after the command: behind the leaf's name and
// bare, before and after the other values. The handler of each command is replaced by
// one that records the value it reads, so nothing on the host changes.
//
// VALIDATES: every line that gives the denied value is refused and runs nothing;
// the same line with the other value runs once, and its handler reads that value.
// PREVENTS: `update fleet divergence name adopt edge-01 version V` adopting the
// configuration of edge-01 for a user whose profile denies `update fleet divergence
// name edge-01`, and `request config artifact set artifact <id> ...` changing an
// artifact the profile denies.
// MUTATION: return nil at the top of placePathValues; the denied value runs its
// command on every line that types it after the command.
func TestDenyEntryCoversAPathValueWhereverItIsTyped(t *testing.T) {
	d := builtinDispatcher(t)
	commands := valueCommands(t, d)

	walked := make(map[string]bool, len(commands))
	for i := range commands {
		c := &commands[i]
		walked[c.path] = true
		t.Run(c.path+"/"+c.leaf, func(t *testing.T) {
			var read []string
			d.Lookup(c.path).Handler = func(_ *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
				value, _ := args.Keyed(c.leaf)
				read = append(read, value)
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}
			d.SetAuthorizer(denyOne(joinWords(c.front, c.denied)))
			dispatch := func(line string) ([]string, error) {
				read = nil
				_, err := d.Dispatch(&plugindispatch.CommandContext{Username: pathValueOperator}, line)
				return read, err
			}

			refused := append([]string{c.inPlace(c.denied)}, c.spellings(c.denied)...)
			for _, line := range refused {
				ran, err := dispatch(line)
				assert.ErrorIs(t, err, plugindispatch.ErrUnauthorized, line)
				assert.Empty(t, ran, "the profile denies the value and the command ran: %s", line)
			}
			streamingOnly := plugindispatch.StreamingOnlyRefusal(c.path, c.path) != nil
			served := append([]string{c.inPlace(c.allowed)}, c.spellings(c.allowed)...)
			for _, line := range served {
				ran, err := dispatch(line)
				if streamingOnly {
					var streamErr *plugindispatch.StreamingOnlyError
					assert.ErrorAs(t, err, &streamErr, line)
					sl, readErr := d.ReadStreamLine(line, command.StreamRenderingEngine)
					require.NoError(t, readErr, line)
					mCmd, mArgs, mSel, mOK := d.MatchBuiltinTokens(sl.Words())
					require.True(t, mOK, line)
					mVal, vErr := command.ValidateCommandArgs(mCmd.Name, mArgs, mCmd.ArgDefs, mSel)
					require.NoError(t, vErr, line)
					gotVal, _ := mVal.Value(c.leaf)
					assert.Equal(t, c.allowed, gotVal, line)
					continue
				}
				assert.NoError(t, err, line)
				assert.Equal(t, []string{c.allowed}, ran, line)
			}
		})
	}

	// The commands the defect was read on, so a walk that loses them is a red.
	for _, path := range []string{
		"update fleet divergence name adopt",
		"request fleet divergence name revert",
		"request config artifact set",
		"show config artifact transfer read",
		// The dispatcher holds interface-addr-add under its lexicographically
		// smallest path (yang.WireMethodToPath), which is the bridge form since
		// create interface name <name> address became an alias of it.
		"create interface bridge name address",
		"delete interface name unit",
		"update data key",
	} {
		assert.True(t, walked[path], "the walk did not reach %q", path)
	}
}

// TestAnOptionalPathValueStaysWhereItIsTyped pins the value placePathValues leaves
// alone: one the command runs without.
//
// VALIDATES: an entry on the command's own words covers the line that types the
// optional value after them, and not the line that types it between them.
// PREVENTS: `delete agent skill agent all`, the form the installed stub names, read as
// `delete agent all skill`, which `deny delete agent skill` would not match.
// MUTATION: drop the Mandatory check of placePathValues; the first line runs.
func TestAnOptionalPathValueStaysWhereItIsTyped(t *testing.T) {
	const path = "delete agent skill"
	ran, err := dispatchDenied(t, path, path, path+" agent all")
	require.ErrorIs(t, err, plugindispatch.ErrUnauthorized)
	assert.Zero(t, ran)

	ran, err = dispatchDenied(t, path, path, "delete agent all skill")
	require.NoError(t, err)
	assert.Equal(t, 1, ran)
}
