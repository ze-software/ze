// Design: docs/architecture/config/yang-config-design.md -- closed blocks in startup validation
// Related: register.go -- the registrations these tests reach through the loaders

package infra_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/core/opererr"
)

// uncomparableProfiles are two profiles no command can be compared with whole,
// in a configuration with no bgp block.
var uncomparableProfiles = []struct{ name, entry, problem, fix string }{
	{
		"pattern that does not compile",
		`action deny; match "^request (peer"; regex true;`,
		`authorization profile "noc", edit entry 10: "^request (peer" is not a regular expression Ze can read (missing closing ))`,
		`set system authorization profile noc edit entry 10 match "<a regular expression>"`,
	},
	{
		"no match",
		`action deny;`,
		`authorization profile "noc", edit entry 10 has no match`,
		`set system authorization profile noc edit entry 10 match "<command>"`,
	},
}

func uncomparableConfig(entry string) string {
	return `system { authorization {
	profile noc { edit { default-action allow; entry 5 { action allow; match "request reload"; } entry 10 { ` + entry + ` } } }
	profile ops { edit { default-action allow; } }
} }`
}

// TestLoadersRefuseAnEntryNothingCanBeComparedWith asks whether a configuration
// with such an entry is refused where the daemon reads one while it runs.
//
// VALIDATES: LoadConfig (a pushed configuration that declares no external plugin)
// and LoadReloadConfig refuse it with no bgp block, naming the entry and the
// command that corrects it.
// PREVENTS: a deny entry accepted with no word said, as each loader did.
// MUTATION: drop the RegisterEntryTreeValidator call of register.go; both
// loaders accept both rows.
func TestLoadersRefuseAnEntryNothingCanBeComparedWith(t *testing.T) {
	for _, test := range uncomparableProfiles {
		t.Run(test.name, func(t *testing.T) {
			input := uncomparableConfig(test.entry)
			_, loadErr := config.LoadConfig(input, "test.conf", nil)
			_, reloadErr := config.LoadReloadConfig(input, "test.conf", nil, nil)
			for _, err := range []error{loadErr, reloadErr} {
				require.ErrorIs(t, err, config.ErrCustomValidation)
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "the refusal must be an operator error")
				assert.Equal(t, test.problem, refusal.Problem())
				assert.Equal(t, test.fix, refusal.Fix())
			}
		})
	}
}

// TestStartKeepsAProfileWhateverItsName asks whether a start keeps a refused
// profile whose name holds the characters a configuration path is written with.
//
// Method: the operator's name is any string, so each row writes one or two such
// profiles, each with one deny entry that has no match, beside a profile that
// allows everything. `a` is the start of the path of `a]/b`.
//
// VALIDATES: the load succeeds, records one kept block for each profile under its
// whole name with its own refusal alone, leaves the profile in the tree, and the
// store built from it denies.
// PREVENTS: a name read as a path, which removed the profile `a][b` from the tree,
// so the user's next profile decided, and stopped the start for `a[b` and `a]`.
// MUTATION: answer matchServiceBlock(blockPath) from matchTreeFailure; the start
// fails or the profile leaves the tree. Drop the closedList check of
// excludedAncestor; the refusal of `a]/b` is reported under `a` as well.
func TestStartKeepsAProfileWhateverItsName(t *testing.T) {
	for _, names := range [][]string{{"a][b"}, {"a[b"}, {"a]"}, {"a", "a]/b"}} {
		t.Run(strings.Join(names, " and "), func(t *testing.T) {
			var input strings.Builder
			input.WriteString("system { authorization {\nprofile ops { edit { default-action allow; } }\n")
			for _, name := range names {
				input.WriteString(`profile "`)
				input.WriteString(name)
				input.WriteString("\" { edit { default-action allow; entry 10 { action deny; } } }\n")
			}
			input.WriteString("} }")

			result, err := config.ReadConfigForStart(input.String(), "test.conf", nil)
			require.NoError(t, err)
			store, err := infra.ExtractAuthzStore(result.Tree)
			require.NoError(t, err)

			reported := make(map[string]string)
			for _, block := range result.ExcludedBlocks {
				assert.NotEmpty(t, block.KeptEffect)
				reported[block.Service] = block.Cause.Error()
			}
			require.Len(t, result.ExcludedBlocks, len(names))
			for _, name := range names {
				cause := reported["authorization profile "+name]
				assert.Contains(t, cause, `authorization profile "`+name+`", edit entry 10 has no match`)
				assert.Equal(t, 1, strings.Count(cause, "has no match"), "the refusal of one profile alone")
				assert.Equal(t, authz.Deny, store.AuthorizeWithProfiles("op", []string{name, "ops"}, "request reload", false))
			}
		})
	}
}

// TestStartKeepsARefusedProfile asks what a start does with such a profile.
//
// VALIDATES: the load succeeds and records one kept block. The profile stays in
// the tree, the store built from it denies what reaches the broken entry, and
// the entry in front of it and the other profile keep deciding.
// PREVENTS: a start that exits over one entry, and one that drops the profile, so
// a second profile of the same user allows what the first denied.
// MUTATION: register the path with RegisterServiceBlock in register.go; the
// profile leaves the tree.
func TestStartKeepsARefusedProfile(t *testing.T) {
	for _, test := range uncomparableProfiles {
		t.Run(test.name, func(t *testing.T) {
			result, err := config.ReadConfigForStart(uncomparableConfig(test.entry), "test.conf", nil)
			require.NoError(t, err)
			require.Len(t, result.ExcludedBlocks, 1)
			block := result.ExcludedBlocks[0]
			assert.Equal(t, "system/authorization/profile[noc]", block.Path)
			assert.Equal(t, "authorization profile noc", block.Service)
			assert.Contains(t, block.KeptEffect, "denies every command that reaches it")
			assert.ErrorContains(t, block.Cause, test.problem)

			store, err := infra.ExtractAuthzStore(result.Tree)
			require.NoError(t, err)
			both := []string{"noc", "ops"}
			assert.Equal(t, authz.Allow, store.AuthorizeWithProfiles("op", both, "request reload", false), "the entry in front decides")
			assert.Equal(t, authz.Deny, store.AuthorizeWithProfiles("op", both, "request peer edge1 disable", false))
			assert.Equal(t, authz.Allow, store.AuthorizeWithProfiles("op", []string{"ops"}, "request peer edge1 disable", false))
		})
	}
}
