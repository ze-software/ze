package infra_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
)

// builtinUsersConfig assigns the built-in profiles to two local users and
// holds the authorization block the caller passes, which may be empty.
func builtinUsersConfig(authorization string) string {
	return `
system {
    authentication {
        user noc {
            password "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012"
            profile [ read-only ]
        }
        user chief {
            password "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012"
            profile [ admin ]
        }
        user visitor {
            password "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012"
        }
    }
` + authorization + `
}
`
}

// extractBuiltinStore parses input through the YANG parser, validates it as
// commit does, and extracts the store the daemon would run with.
func extractBuiltinStore(t *testing.T, input string) *authz.Store {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(input, nil)
	require.NoError(t, err)
	require.NoError(t, infra.ValidateAuthzConfig(tree))
	store, err := infra.ExtractAuthzStore(tree)
	require.NoError(t, err)
	require.NotNil(t, store, "a configuration naming a built-in profile puts authorization in use")
	return store
}

// VALIDATES: a configuration that names the built-in read-only and admin
// profiles without defining them builds a store: read-only allows a show and
// refuses a mutating command and a config change, admin allows all three, and
// a user with no profile is denied, as for any configured authorization.
// PREVENTS: the guide's built-in profiles existing only in tests, so a user
// naming one is either refused at commit or, with no store built, allowed
// every command.
func TestExtractAuthzStoreInstallsBuiltinProfiles(t *testing.T) {
	store := extractBuiltinStore(t, builtinUsersConfig(""))

	assert.Equal(t, authz.Allow, store.Authorize("noc", "show version", true))
	assert.Equal(t, authz.Deny, store.Authorize("noc", "clear interface counters all", false))
	assert.Equal(t, authz.Deny, store.Authorize("noc", "config set", false))
	assert.Equal(t, authz.Allow, store.Authorize("chief", "show version", true))
	assert.Equal(t, authz.Allow, store.Authorize("chief", "clear interface counters all", false))
	assert.Equal(t, authz.Allow, store.Authorize("chief", "config set", false))
	assert.Equal(t, authz.Deny, store.Authorize("visitor", "show version", true),
		"naming a profile puts authorization in use, so an unassigned user is denied")
}

// VALIDATES: an operator profile named read-only replaces the built-in one in
// the extracted store, while admin stays built-in.
// PREVENTS: the built-in definition winning over the operator's, which would
// refuse commands the operator's read-only allows.
func TestExtractAuthzStoreOperatorProfileReplacesBuiltin(t *testing.T) {
	store := extractBuiltinStore(t, builtinUsersConfig(`
    authorization {
        profile read-only {
            run {
                default-action deny
                entry 10 {
                    action allow
                    match "show bgp"
                }
            }
            edit {
                default-action allow
            }
        }
    }
`))

	assert.Equal(t, authz.Allow, store.Authorize("noc", "clear interface counters all", false),
		"the operator's read-only allows edits")
	assert.Equal(t, authz.Deny, store.Authorize("noc", "show version", true),
		"the operator's read-only denies an unlisted show")
	assert.Equal(t, authz.Allow, store.Authorize("noc", "show bgp summary", true))
	assert.Equal(t, authz.Allow, store.Authorize("chief", "clear interface counters all", false),
		"admin stays the built-in one")
}

// VALIDATES: a configuration that neither defines nor names a profile still
// builds no store.
// PREVENTS: the built-in profiles putting authorization in use on every box,
// which would deny every user written without a profile.
func TestExtractAuthzStoreWithoutProfileStaysUnconfigured(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(`
system {
    authentication {
        user visitor {
            password "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012"
        }
    }
}
`, nil)
	require.NoError(t, err)
	store, err := infra.ExtractAuthzStore(tree)
	require.NoError(t, err)
	assert.Nil(t, store)
}
