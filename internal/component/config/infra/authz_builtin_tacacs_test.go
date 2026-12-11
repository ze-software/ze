//go:build ze_tacacs

package infra_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
)

// VALIDATES: a TACACS+ privilege mapping that names only built-in profiles,
// with no profile defined and no local user assigned one, builds a store, and
// the session the mapping resolves is judged by the built-in profile.
// PREVENTS: a TACACS+-only box mapping level 1 to read-only and getting no
// store, so every TACACS+ session runs every command.
func TestExtractAuthzStoreBuiltinProfileNamedByTacacsMapping(t *testing.T) {
	tree, err := config.ParseTreeWithYANG(`
system {
    authentication {
        tacacs-profile 15 {
            profile [ admin ]
        }
        tacacs-profile 1 {
            profile [ read-only ]
        }
    }
}
`, nil)
	require.NoError(t, err)
	store, err := infra.ExtractAuthzStore(tree)
	require.NoError(t, err)
	require.NotNil(t, store, "a TACACS+ mapping naming a built-in profile puts authorization in use")

	readOnly := []string{"read-only"}
	assert.Equal(t, authz.Allow, store.AuthorizeWithProfiles("tac-noc", readOnly, "show version", true))
	assert.Equal(t, authz.Deny, store.AuthorizeWithProfiles("tac-noc", readOnly, "clear interface counters all", false))
	admin := []string{"admin"}
	assert.Equal(t, authz.Allow, store.AuthorizeWithProfiles("tac-chief", admin, "clear interface counters all", false))
}
