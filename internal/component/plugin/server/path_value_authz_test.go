// Design: docs/architecture/api/commands.md -- only a command's selector may be typed between its words with nothing naming it
// Related: usage_model_test.go -- the same model, read for the line each command is typed as

package server_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	// pathValueOperator is the user the profile of this file is assigned to, and
	// the name of that profile.
	pathValueOperator = "scoped"
	// pathValueSelector is the YANG leaf whose value the dispatcher moves to its
	// place before it authorizes a line.
	pathValueSelector = "selector"
)

// builtinDispatcher answers a dispatcher loaded as the daemon loads its builtins:
// every linked registration, at the path and with the leaves the linked YANG
// declares.
func builtinDispatcher(t *testing.T) *plugindispatch.Dispatcher {
	t.Helper()
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	d := plugindispatch.NewDispatcher()
	require.NoError(t, plugindispatch.LoadBuiltins(d, yang.WireMethodToPath(loader),
		yang.PathToDescription(loader), yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)))
	return d
}

// dispatchDenied dispatches line as a user whose one profile allows every command
// but the ones deny begins, and answers how many times the command at path ran. An
// empty deny leaves every command allowed. The handler of the command at path is
// replaced by one that counts its calls, so no plugin restarts and no cache is
// cleared.
func dispatchDenied(t *testing.T, path, deny, line string) (int, error) {
	t.Helper()
	d := builtinDispatcher(t)

	ran := 0
	cmd := d.Lookup(path)
	require.NotNil(t, cmd, "no builtin serves %q", path)
	cmd.Handler = func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		ran++
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	edit := authz.Section{Default: authz.Allow}
	if deny != "" {
		edit.Entries = []authz.Entry{{Number: 10, Action: authz.Deny, Match: deny}}
	}
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: pathValueOperator, Run: edit, Edit: edit})
	store.AssignProfiles(pathValueOperator, []string{pathValueOperator})
	d.SetAuthorizer(authz.StoreAuthorizer{Store: store})

	_, err := d.Dispatch(&plugindispatch.CommandContext{Username: pathValueOperator}, line)
	return ran, err
}

// TestDenyEntryIsNotPassedByAValueInsideTheCommand asks whether a profile that
// denies a command refuses it when the command's value is typed between its words.
//
// Method: the daemon's own commands, leaves and profile store. Each command is
// first dispatched as its usage shows it, without the entry and with it, so the
// entry is known to work. The same value is then typed at every place between two
// words of the command.
//
// VALIDATES: the command runs for none of those lines, and each is refused as a
// line that names no command.
// PREVENTS: `request bgp-rib plugin restart` restarting bgp-rib for a user whose
// profile denies `request plugin restart`, because the entry is compared with the
// text of the line.
// MUTATION: let command.ImplicitInvocationArg answer a leaf not named selector;
// every in-path line runs its command.
func TestDenyEntryIsNotPassedByAValueInsideTheCommand(t *testing.T) {
	for _, test := range []struct{ path, value string }{
		{"request plugin restart", "bgp-rib"},
		{"request config archive", "offsite"},
		{"clear dns cache record", "www.example.com"},
	} {
		t.Run(test.path, func(t *testing.T) {
			usual := test.path + " " + test.value
			ran, err := dispatchDenied(t, test.path, "", usual)
			require.NoError(t, err, usual)
			require.Equal(t, 1, ran, "the command must run where no entry denies it")
			ran, err = dispatchDenied(t, test.path, test.path, usual)
			require.ErrorIs(t, err, plugindispatch.ErrUnauthorized, usual)
			require.Zero(t, ran, usual)

			words := strings.Fields(test.path)
			for at := 1; at < len(words); at++ {
				line := strings.Join(slices.Insert(slices.Clone(words), at, test.value), " ")
				t.Run(line, func(t *testing.T) {
					ran, err := dispatchDenied(t, test.path, test.path, line)
					assert.Zero(t, ran, "the profile denies %q and the command ran", test.path)
					assert.ErrorIs(t, err, plugindispatch.ErrUnknownCommand)
				})
			}
		})
	}
}

// TestOnlyTheSelectorIsGuessedInsideACommand asks, for every command the linked
// YANG declares, which leaf a value typed between two of its words fills when the
// line does not name the leaf.
//
// Method: type a probe at every place between two words of each command and read
// the leaf the matcher binds it to. A leaf the word in front names, and a leaf the
// model anchors to that word, are not guesses. The probes take the shape of a
// name, a family, a prefix and a number, because a leaf with a pattern takes only
// its own shape.
//
// VALIDATES: the only leaf filled by guess is the one named selector, whose value
// the dispatcher moves to its place before it authorizes the line.
// PREVENTS: a command whose value passes a deny entry on the command's own words,
// whichever package declares it.
// MUTATION: let command.ImplicitInvocationArg answer a leaf not named selector.
func TestOnlyTheSelectorIsGuessedInsideACommand(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	declared := yang.PathToArgDefs(loader)
	require.NotEmpty(t, declared, "no command declares an argument")

	selectors := 0
	for path, defs := range declared {
		words := strings.Fields(path)
		for at := 1; at < len(words); at++ {
			for _, probe := range []string{"zzprobe", "ipv4/unicast", "192.0.2.0/24", "7"} {
				line := slices.Insert(slices.Clone(words), at, probe)
				_, bound, matched := command.MatchInvocationPath(line, path, defs)
				if !matched {
					continue
				}
				for name := range bound {
					if name == pathValueSelector {
						selectors++
						continue
					}
					if strings.EqualFold(name, words[at-1]) {
						continue
					}
					assert.True(t, anchoredTo(defs, name, words[at-1]),
						"%q fills the leaf %q of %q by guess", strings.Join(line, " "), name, path)
				}
			}
		}
	}
	assert.NotZero(t, selectors, "no probe reached a selector, so this walk judged nothing")
}

// anchoredTo reports whether the model anchors the leaf name of defs to word.
func anchoredTo(defs []command.ArgDef, name, word string) bool {
	for i := range defs {
		if defs[i].Name() != name {
			continue
		}
		if strings.EqualFold(defs[i].Anchor(), word) {
			return true
		}
	}
	return false
}
